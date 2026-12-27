package scorer

import (
	"math"
	"testing"

	"github.com/bigredeye/notmanytask/internal/deadlines"
	"github.com/bigredeye/notmanytask/internal/models"
)

const advanced = `
scoring:
  maxMark: 10
  defaultGroup: weekly
  groups:
  - {name: weekly, weight: 1}
  - {name: large, weight: 3, maxScore: 3000}
  - {name: bonus, weight: 1, maxScore: 1600}
  - {name: colloquiums, weight: 6}
assignments:
- {title: Week1, tasks: [{task: first, score: 2100}]}
- {title: Week2, tasks: [{task: second, score: 1000}]}
- {title: Projects, group: large, tasks: [{task: project, score: 3250}]}
- {title: Bonus, group: bonus, tasks: [{task: extra, score: 1600}]}
- title: Colloquiums
  group: colloquiums
  tasks:
    - {task: k1, score: 10, kind: manual}
    - {task: k2, score: 10, kind: manual, default: auto}
`

func gradeDeadlines(t *testing.T, body string) *deadlines.Deadlines {
	t.Helper()
	d, err := deadlines.Parse([]byte(body), "v2")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func scored(task string, points float64) models.OverriddenScore {
	return models.OverriddenScore{GitlabLogin: "student", Task: task, Score: points, Status: models.PipelineStatusSuccess}
}

func wantValue(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("missing value, want %g", want)
	}
	if math.IsNaN(*got) || math.Abs(*got-want) > 1e-12 {
		t.Errorf("got %g, want %g", *got, want)
	}
}

func courseScores(t *testing.T, d *deadlines.Deadlines, records ...models.OverriddenScore) *UserScores {
	t.Helper()
	login, repo := "student", "https://gitlab/group/project"
	user := &models.User{GitlabUser: models.GitlabUser{GitlabLogin: &login, Repository: &repo}, HasRetake: true}
	d.Scoring.RetakePenalty = 1
	// None of this submission evidence may affect either colloquium.
	pipelines := func(string) ([]models.Pipeline, error) {
		return []models.Pipeline{{Task: "k1", Status: models.PipelineStatusSuccess}}, nil
	}
	flags := func(string) ([]models.Flag, error) { return []models.Flag{{Task: "k2"}}, nil }
	requests := func(string) ([]models.MergeRequest, error) {
		mr := merged(1, testDeadline, testRobot)
		mr.Task = "k1"
		return []models.MergeRequest{mr}, nil
	}
	scores, err := makeMergeRequestScorer().calcUserScoresImpl(d, user, pipelines, flags, requests, records)
	if err != nil {
		t.Fatal(err)
	}
	return scores
}

func TestAdvancedCourseGrade(t *testing.T) {
	d := gradeDeadlines(t, advanced)
	homework := []models.OverriddenScore{scored("first", 1170), scored("second", 1000), scored("project", 2100), scored("extra", 640)}
	pending := models.OverriddenScore{GitlabLogin: "student", Task: "k2", Score: 9, Status: models.PipelineStatusPending}
	other := scored("k2", 10)
	other.GitlabLogin = "another"
	for _, tc := range []struct {
		name          string
		records       []models.OverriddenScore
		status        TaskStatus
		k2, raw, mark float64
	}{
		{"missing first", nil, TaskStatusAuto, 0, 0, 0},
		{"automatic", []models.OverriddenScore{scored("k1", 7), other}, TaskStatusAuto, 53.0 / 7, 53.0 / 7, 8},
		{"fractional first", []models.OverriddenScore{scored("k1", 6.75)}, TaskStatusAuto, 5.225 / 0.7, 5.225 / 0.7, 7},
		{"attended", []models.OverriddenScore{scored("k1", 7), pending}, TaskStatusPending, 0, 0, 0},
		{"lower score replaces auto", []models.OverriddenScore{scored("k1", 7), scored("k2", 7)}, TaskStatusScored, 7, 7.4, 7},
		{"explicit zero", []models.OverriddenScore{scored("k1", 7), scored("k2", 0)}, TaskStatusScored, 0, 5.3, 5},
		{"one point on first", []models.OverriddenScore{scored("k1", 1)}, TaskStatusAuto, 5, 5, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := courseScores(t, d, append(homework, tc.records...)...)
			b := s.Breakdown
			if b == nil || b.MaxMark != 10 || len(b.Items) != 5 || len(s.Groups) != 5 || s.MaxScore != 7970 {
				t.Fatalf("unexpected scores: %+v", s)
			}
			if s.FinalMark != tc.mark {
				t.Errorf("FinalMark = %g, want %g", s.FinalMark, tc.mark)
			}
			if b.Items[0].Weight != 3 || b.Items[1].Weight != 3 || b.Items[3].MaxScore != 3000 || b.Items[3].Weight != 3 {
				t.Fatalf("wrong colloquium weights or project scale: %+v", b.Items)
			}
			exams := s.Groups[4]
			k1, k2 := exams.Tasks[0], exams.Tasks[1]
			if k2.Status != tc.status || k1.TaskUrl != "" || k2.TaskUrl != "" || k1.PipelineUrl != "" {
				t.Fatalf("unexpected exam tasks: %+v", exams)
			}
			wantValue(t, &k2.Score, tc.k2)
			wantValue(t, &exams.Score, k1.Score+tc.k2)
			wantValue(t, &s.Score, 4910+k1.Score+tc.k2)
			wantValue(t, b.Items[2].Score, 2170)
			wantValue(t, b.Items[2].Contribution, 0.7)
			wantValue(t, b.Items[3].Contribution, 2.1)
			wantValue(t, b.Items[4].Contribution, 0.4)
			if k1.Status == TaskStatusPending || k2.Status == TaskStatusPending {
				if !s.GradePending() || b.Items[1].Score != nil || b.Items[1].Contribution != nil {
					t.Fatalf("unexpected resolved grade: %+v", b)
				}
				return
			}
			wantValue(t, b.Items[1].Score, tc.k2)
			wantValue(t, b.Items[1].Contribution, 0.3*tc.k2)
			wantValue(t, b.Accumulated, tc.raw)
		})
	}
}

func TestGradeRoundingAndExtraCredit(t *testing.T) {
	d := gradeDeadlines(t, advanced)
	for _, tc := range []struct {
		weekly, large, bonus, k1, k2 float64
		raw, mark                    float64
	}{
		// Adding the contributions in binary floating point gives 3.4999999999999996.
		{310, 1950, 880, 3, 0, 3.5, 4},
		{310, 1949, 880, 3, 0, 3.499, 3},
		{0, 500, 0, 6.71, 3.29, 3.5, 4},
		{0, 500, 0, 6.71, 3.28, 3.497, 3},
		{0, 3250, 0, 0, 0, 3.25, 3},
		{0, 0, 0, 0, 0, 0, 0},
		{3100, 3250, 1600, 10, 10, 11.25, 10},
	} {
		s := courseScores(t, d, scored("first", min(tc.weekly, 2100)), scored("second", max(0, tc.weekly-2100)),
			scored("project", tc.large), scored("extra", tc.bonus), scored("k1", tc.k1), scored("k2", tc.k2))
		wantValue(t, s.Breakdown.Accumulated, tc.raw)
		if s.GradePending() || s.FinalMark != tc.mark {
			t.Errorf("%+v: got %g", tc, s.FinalMark)
		}
	}
	// With automatic credit, 1.05 / 0.7 is exactly halfway to 2.
	s := courseScores(t, d, scored("first", 310), scored("project", 250), scored("extra", 160), scored("k1", 2))
	if s.FinalMark != 2 || s.Groups[4].Tasks[1].Score != 1.5 {
		t.Fatalf("incorrect rounding with automatic credit: %+v", s)
	}
	s = courseScores(t, d, scored("first", 2100), scored("second", 1000), scored("project", 3250), scored("extra", 1600), scored("k1", 10))
	wantValue(t, s.Breakdown.Accumulated, 8.25/0.7)
	if s.FinalMark != 10 || s.Groups[4].Tasks[1].Score != 10 {
		t.Fatalf("automatic score or mark above the scale: %+v", s)
	}
}

func TestInvalidRecordDoesNotRestoreAuto(t *testing.T) {
	d := gradeDeadlines(t, advanced)
	failed := scored("k2", 7)
	failed.Status = models.PipelineStatusFailed
	for _, invalid := range []models.OverriddenScore{scored("k2", -1), scored("k2", 11), failed} {
		var task ScoredTask
		if err := task.scoreManual(*d.FindTask("k2"), &invalid); err == nil {
			t.Errorf("accepted invalid manual grade: %+v", invalid)
		}
	}
}

func TestSimultaneousAutos(t *testing.T) {
	d := gradeDeadlines(t, `
scoring:
  maxMark: 10
  defaultGroup: all
  groups: [{name: all, weight: 10}]
assignments:
- title: Mixed
  tasks:
  - {task: a, kind: manual, default: auto, score: 20}
  - {task: hw, score: 50}
  - {task: b, kind: manual, default: auto, score: 30}
`)
	for _, points := range []int{30, 40} {
		s := courseScores(t, d, scored("hw", float64(points)))
		if s.Breakdown.AutoWeight != 5 || s.Breakdown.Known != float64(points)/10 || s.FinalMark != float64(points)/5 {
			t.Fatalf("unexpected grade: %+v", s)
		}
		items := s.Breakdown.Items
		if len(items) != 3 || items[0].Weight != 2 || items[1].Weight != 3 || items[2].Weight != 5 || items[2].MaxScore != 50 {
			t.Fatalf("wrong weights in mixed group: %+v", items)
		}
		wantValue(t, items[2].Score, float64(points))
		wantValue(t, items[2].Contribution, float64(points)/10)
		wantValue(t, &s.Groups[0].Tasks[0].Score, float64(points)*0.4)
		wantValue(t, &s.Groups[0].Tasks[2].Score, float64(points)*0.6)
	}
}

func TestMixedGroupExtraCredit(t *testing.T) {
	d := gradeDeadlines(t, `
scoring:
  maxMark: 10
  defaultGroup: all
  groups: [{name: all, weight: 10, maxScore: 100}]
assignments:
- {title: Practice, tasks: [{task: hw, score: 20}]}
- {title: Exam, tasks: [{task: exam, kind: manual, score: 100}]}
`)
	s := courseScores(t, d, scored("hw", 10), scored("exam", 70))
	hw := s.Breakdown.Items[1]
	if hw.MaxScore != 20 || hw.Weight != 2 || s.FinalMark != 8 {
		t.Fatalf("unexpected extra credit: %+v, mark %g", hw, s.FinalMark)
	}
	wantValue(t, hw.Contribution, 1)
}

func TestUnroundedLegacyGrade(t *testing.T) {
	d := gradeDeadlines(t, `
scoring:
  defaultGroup: all
  groups: [{name: all, weight: 10, maxScore: 200}]
assignments:
- {title: Intro, tasks: [{task: a, score: 100}]}
- {title: More, tasks: [{task: b, score: 125}]}
`)
	for _, points := range []int{0, 11, 125} {
		s := courseScores(t, d, scored("a", 100), scored("b", float64(points)))
		if s.Breakdown != nil || s.FinalMark != float64(100+points)/20 {
			t.Fatalf("unexpected legacy grade: %+v", s)
		}
	}
}

func TestEqualHomeworkTotalsTie(t *testing.T) {
	d := gradeDeadlines(t, `
scoring:
  defaultGroup: weekly
  groups: [{name: weekly, weight: 3, maxScore: 3100}]
assignments:
- {title: Intro, tasks: [{task: a, score: 100}]}
- {title: More, tasks: [{task: b, score: 300}]}
`)
	split := courseScores(t, d, scored("a", 100), scored("b", 200))
	together := courseScores(t, d, scored("b", 300))
	if split.FinalMark != together.FinalMark || split.FinalMark != 9.0/31 {
		t.Fatalf("same points in different weeks gave %g and %g", split.FinalMark, together.FinalMark)
	}
}
