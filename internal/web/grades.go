package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/bigredeye/notmanytask/api"
	"github.com/bigredeye/notmanytask/internal/database"
	"github.com/bigredeye/notmanytask/internal/deadlines"
	"github.com/bigredeye/notmanytask/internal/models"
)

var errInvalidGrade = errors.New("invalid grade")

func (s apiService) grades(c *gin.Context) {
	var req api.GradesRequest
	// An unrecognised dry_run flag must never turn a preview into a write.
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || dec.Decode(new(any)) != io.EOF {
		c.JSON(http.StatusBadRequest, api.Status{Error: "invalid grades JSON"})
		return
	}
	d := s.server.deadlines.GroupDeadlines(req.Group)
	if req.Group == "" || d == nil || len(req.Grades) == 0 {
		c.JSON(http.StatusBadRequest, api.Status{Error: "expected a known group and at least one grade"})
		return
	}

	logins := make([]string, len(req.Grades))
	for i, grade := range req.Grades {
		logins[i] = grade.Login
	}
	var changes []api.GradeChange
	err := s.server.db.InTransaction(c.Request.Context(), func(tx *database.DataBase) error {
		records, err := tx.LockGradeRecords(req.Group, logins)
		if err != nil {
			return err
		}
		changes, err = previewGrades(d, req, records)
		if err != nil || req.DryRun {
			return err
		}
		for _, grade := range req.Grades {
			switch grade.Action {
			case api.GradeReset:
				err = tx.RemoveOverride(grade.Login, grade.Task)
			case api.GradePending:
				err = tx.AddOverride(grade.Login, grade.Task, 0, models.PipelineStatusPending)
			default:
				err = tx.AddOverride(grade.Login, grade.Task, float64(*grade.Score), models.PipelineStatusSuccess)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, errInvalidGrade) {
		c.JSON(http.StatusBadRequest, api.Status{Error: err.Error()})
		return
	}
	if err != nil {
		s.log.Error("Grade transaction failed", zap.Error(err))
		c.JSON(http.StatusInternalServerError, api.Status{Error: "grade transaction failed"})
		return
	}
	if !req.DryRun {
		s.server.cache.DeletePrefix("scores/" + req.Group + "/")
	}
	c.JSON(http.StatusOK, api.GradesResponse{Status: api.Status{Ok: true}, Changes: changes})
}

func previewGrades(d *deadlines.Deadlines, req api.GradesRequest, records map[string]map[string]models.OverriddenScore) ([]api.GradeChange, error) {
	type key struct{ login, task string }
	seen := make(map[key]bool)
	changes := make([]api.GradeChange, 0, len(req.Grades))
	for i, g := range req.Grades {
		invalid := func(reason string) error {
			return fmt.Errorf("%w #%d (%q, %q): %s", errInvalidGrade, i+1, g.Login, g.Task, reason)
		}
		if g.Login == "" || records[g.Login] == nil {
			return nil, invalid("student not found in group " + req.Group)
		}
		task := d.FindTask(g.Task)
		if task == nil || task.Kind != deadlines.TaskKindManual {
			return nil, invalid("expected a manual task")
		}
		k := key{g.Login, g.Task}
		if seen[k] {
			return nil, invalid("duplicate login and task")
		}
		seen[k] = true

		fallback := string(task.Default) + " (default)"
		change := api.GradeChange{Login: g.Login, Task: g.Task, Before: fallback}
		if old, ok := records[g.Login][g.Task]; ok {
			change.Before = old.Status
			if old.Status == models.PipelineStatusSuccess {
				change.Before = strconv.FormatFloat(old.Score, 'f', -1, 64)
			}
		}
		switch {
		case g.Action == "" && g.Score != nil:
			if *g.Score < 0 || *g.Score > api.GradeScore(task.Score) {
				return nil, invalid(fmt.Sprintf("score must be in 0..%d", task.Score))
			}
			change.After = strconv.FormatFloat(float64(*g.Score), 'f', -1, 64)
		case g.Action == api.GradePending && g.Score == nil:
			change.After = api.GradePending
		case g.Action == api.GradeReset && g.Score == nil:
			change.After = fallback
		default:
			return nil, invalid("supply a score or an action (pending or reset)")
		}
		changes = append(changes, change)
	}
	return changes, nil
}
