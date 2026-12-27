package deadlines

import (
	"fmt"
	"math/big"
	"strconv"
)

// Use the decimal values of both weights and grades. Using binary floats
// directly can move an exact half mark below the rounding line.
func decimalRat(value float64) *big.Rat {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(value, 'g', -1, 64))
	return r
}

func (g ScoringGroup) Contribution(points float64) *big.Rat {
	share := new(big.Rat).Mul(decimalRat(points), decimalRat(g.Weight))
	return share.Quo(share, big.NewRat(int64(g.MaxScore), 1))
}

func (d *Deadlines) validateMark() error {
	if d.Scoring.MaxMark == 0 {
		return nil
	}
	if d.Scoring.MaxMark < 0 {
		return fmt.Errorf("scoring.maxMark must be positive")
	}

	// All auto tasks might be ungraded at once. Check that the remainder
	// still has positive weight, using the final group denominators.
	remaining := big.NewRat(int64(d.Scoring.MaxMark), 1)
	seen := make(map[string]TaskKind)
	for _, a := range d.Assignments {
		g := d.GetScoringGroup(&a)
		if g.Weight < 0 || g.MaxScore < 0 {
			return fmt.Errorf("scoring group %q has invalid weight or maxScore", g.Name)
		}
		for _, task := range a.Tasks {
			if prev, ok := seen[task.Task]; ok && (prev == TaskKindManual || task.Kind == TaskKindManual) {
				return fmt.Errorf("duplicate manual task %q", task.Task)
			}
			seen[task.Task] = task.Kind
			if task.Kind != TaskKindManual {
				continue
			}
			if g.MaxScore == 0 {
				return fmt.Errorf("manual task %q needs a positive group maxScore", task.Task)
			}
			if task.Default == TaskDefaultAuto {
				remaining.Sub(remaining, g.Contribution(float64(task.Score)))
			}
		}
	}
	if remaining.Sign() <= 0 {
		return fmt.Errorf("total weight of auto tasks must be less than scoring.maxMark")
	}
	return nil
}
