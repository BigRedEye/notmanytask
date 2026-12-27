package scorer

import (
	"fmt"
	"math/big"

	"github.com/bigredeye/notmanytask/internal/deadlines"
	"github.com/bigredeye/notmanytask/internal/models"
)

// GradeItem is a homework subtotal or one manual task.
type GradeItem struct {
	Group        string
	Task         string
	Status       TaskStatus
	Score        *float64
	MaxScore     int
	Weight       float64
	Contribution *float64
}

// GradeBreakdown explains FinalMark. Accumulated is nil while a manual
// task is pending, even though the standings report a numeric zero.
type GradeBreakdown struct {
	MaxMark     int
	Items       []GradeItem
	Known       float64
	AutoWeight  float64
	Accumulated *float64
}

func (s *UserScores) GradePending() bool {
	return s.Breakdown != nil && s.Breakdown.Accumulated == nil
}

func (t *ScoredTask) scoreManual(task deadlines.Task, record *models.OverriddenScore) error {
	switch {
	case record == nil && task.Default == deadlines.TaskDefaultAuto:
		t.Status = TaskStatusAuto
	case record == nil || record.Status == models.PipelineStatusPending:
		t.Status = TaskStatusPending
	case record.Status == models.PipelineStatusSuccess && record.Score >= 0 && record.Score <= float64(task.Score):
		t.Status, t.Score = TaskStatusScored, record.Score
	default:
		return fmt.Errorf("invalid manual grade for task %q", task.Task)
	}
	return nil
}

// calculateGrade runs after scoring submissions and teacher records, before
// any display reordering. Only homework subtotals are integral.
func (s *UserScores) calculateGrade(d *deadlines.Deadlines) {
	type subtotal struct{ points, maxScore int }
	homework := make(map[*deadlines.ScoringGroup]subtotal)
	manualMax := make(map[*deadlines.ScoringGroup]int)
	var known, autoWeight big.Rat
	var pending bool
	grade := GradeBreakdown{MaxMark: d.Scoring.MaxMark}

	for i, assignment := range d.Assignments {
		g := d.GetScoringGroup(&assignment)
		if g.MaxScore <= 0 {
			continue
		}
		for j, task := range assignment.Tasks {
			t := &s.Groups[i].Tasks[j]
			if task.Kind != deadlines.TaskKindManual {
				hw := homework[g]
				hw.points += int(t.Score)
				hw.maxScore += t.MaxScore
				homework[g] = hw
				continue
			}

			manualMax[g] += t.MaxScore
			weight := g.Contribution(float64(t.MaxScore))
			item := GradeItem{Group: g.Name, Task: t.Task, Status: t.Status, MaxScore: t.MaxScore, Score: &t.Score}
			item.Weight, _ = weight.Float64()
			switch t.Status {
			case TaskStatusAuto:
				autoWeight.Add(&autoWeight, weight)
			case TaskStatusPending:
				pending = true
				item.Score = nil
			case TaskStatusScored:
				item.addContribution(g, &known)
			}
			grade.Items = append(grade.Items, item)
		}
	}

	for i := range d.Scoring.Groups {
		g := &d.Scoring.Groups[i]
		if hw, ok := homework[g]; ok {
			score := float64(hw.points)
			item := GradeItem{Group: g.Name, Status: TaskStatusScored, Score: &score, MaxScore: g.MaxScore, Weight: g.Weight}
			if manualMax[g] > 0 {
				// Manual tasks already have their own rows. Show homework
				// against the remaining points on the group's scale.
				item.MaxScore -= manualMax[g]
				if item.MaxScore <= 0 {
					// All homework in this group is extra credit.
					item.MaxScore = hw.maxScore
				}
				item.Weight, _ = g.Contribution(float64(item.MaxScore)).Float64()
			}
			item.addContribution(g, &known)
			grade.Items = append(grade.Items, item)
		}
	}

	if grade.MaxMark == 0 {
		// Legacy courses use the weighted sum without rounding or a cap.
		s.FinalMark, _ = known.Float64()
	} else {
		s.Breakdown = &grade
		s.FinalMark = grade.resolve(&known, &autoWeight, pending)
	}

	// Automatic scores are now known, including any fractional points.
	for i := range s.Groups {
		group := &s.Groups[i]
		for _, t := range group.Tasks {
			group.Score += t.Score
			group.MaxScore += t.MaxScore
		}
		s.Score += group.Score
		s.MaxScore += group.MaxScore
	}
}

func (item *GradeItem) addContribution(g *deadlines.ScoringGroup, known *big.Rat) {
	share := g.Contribution(*item.Score)
	known.Add(known, share)
	value, _ := share.Float64()
	item.Contribution = &value
}

func (grade *GradeBreakdown) resolve(known, autoWeight *big.Rat, pending bool) float64 {
	grade.Known, _ = known.Float64()
	grade.AutoWeight, _ = autoWeight.Float64()
	if pending {
		for i := range grade.Items {
			if grade.Items[i].Status == TaskStatusAuto {
				grade.Items[i].Score = nil
			}
		}
		return 0
	}

	// All automatic tasks get the same fraction of their maxima. The
	// denominator was validated when loading deadlines.
	maxMark := big.NewRat(int64(grade.MaxMark), 1)
	fraction := new(big.Rat).Quo(known, new(big.Rat).Sub(maxMark, autoWeight))
	accumulated := new(big.Rat).Mul(fraction, maxMark)
	raw, _ := accumulated.Float64()
	grade.Accumulated = &raw

	// Each automatic item points directly to its task's score. Extra credit
	// may take the raw average above the scale, but each task is capped.
	for i := range grade.Items {
		item := &grade.Items[i]
		if item.Status == TaskStatusAuto {
			points := new(big.Rat).Mul(fraction, big.NewRat(int64(item.MaxScore), 1))
			score, _ := points.Float64()
			*item.Score = min(float64(item.MaxScore), max(0, score))
			share := *item.Score * item.Weight / float64(item.MaxScore)
			item.Contribution = &share
		}
	}
	return float64(roundMark(accumulated, grade.MaxMark))
}

func roundMark(raw *big.Rat, maxMark int) int {
	if raw.Sign() <= 0 {
		return 0
	}
	if raw.Cmp(big.NewRat(int64(maxMark), 1)) >= 0 {
		return maxMark
	}
	rounded := new(big.Rat).Add(raw, big.NewRat(1, 2))
	return int(new(big.Int).Quo(rounded.Num(), rounded.Denom()).Int64())
}
