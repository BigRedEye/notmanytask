package scorer

import (
	"testing"
	"time"

	"github.com/bigredeye/notmanytask/internal/deadlines"
	"github.com/bigredeye/notmanytask/internal/models"
)

func TestTaskKindScoring(t *testing.T) {
	login, repo := "student", "https://gitlab/group/project"
	user := &models.User{GitlabUser: models.GitlabUser{GitlabLogin: &login, Repository: &repo}}
	pipelines := func(string) ([]models.Pipeline, error) {
		return []models.Pipeline{{Task: testTask, Status: models.PipelineStatusSuccess, StartedAt: testDeadline}}, nil
	}
	requests := func(string) ([]models.MergeRequest, error) {
		return []models.MergeRequest{merged(1, testDeadline, testRobot)}, nil
	}
	// A flag submitted half a week late earns half credit. Both the pipeline
	// and the merge request would earn full credit if either took precedence.
	late := []models.Flag{{Task: testTask, CreatedAt: testDeadline.Add(84 * time.Hour)}}
	override := []models.OverriddenScore{{GitlabLogin: login, Task: testTask, Score: 42, Status: models.PipelineStatusSuccess}}
	cases := []struct {
		kind      deadlines.TaskKind
		flags     []models.Flag
		overrides []models.OverriddenScore
		score     float64
		status    TaskStatus
	}{
		{deadlines.TaskKindRegular, nil, nil, 1000, TaskStatusSuccess},
		{deadlines.TaskKindCrashme, nil, nil, 0, TaskStatusAssigned},
		{deadlines.TaskKindRegular, late, nil, 500, TaskStatusSuccess},
		{deadlines.TaskKindCrashme, late, nil, 500, TaskStatusSuccess},
		{deadlines.TaskKindCrashme, late, override, 42, TaskStatusSuccess},
	}
	for name, mrs := range map[string]mergeRequestsProvider{"pipeline": nil, "merge request": requests} {
		s := makeMergeRequestScorer()
		if mrs == nil {
			s.mergeRequests = nil
		}
		for _, tc := range cases {
			d := makeWeekDeadlines()
			d.Assignments[0].Tasks[0].Kind = tc.kind
			if err := d.BuildScoringGroups(); err != nil {
				t.Fatal(err)
			}
			flags := func(string) ([]models.Flag, error) { return tc.flags, nil }
			scores, err := s.calcUserScoresImpl(d, user, pipelines, flags, mrs, tc.overrides)
			if err != nil {
				t.Fatal(err)
			}
			got := scores.Groups[0].Tasks[0]
			if got.Score != tc.score || got.Status != tc.status || got.Overridden != (tc.overrides != nil) {
				t.Errorf("%s, %+v: got %+v", name, tc, got)
			}
		}
	}
}

// Deadlines policies do not own pipeline statuses: any non-successful
// pipeline must score zero regardless of the policy and submit time.
func TestScorePipelineNonSuccess(t *testing.T) {
	scorer := Scorer{}
	policy := &deadlines.ExponentialScore{Multiplier: 5 * 24 * time.Hour, Threshold: 0.3}
	dl := &deadlines.Deadlines{}
	user := &models.User{}
	task := &deadlines.Task{Task: "rewrite-in-rust", Score: 9000}
	deadline := time.Date(1969, 7, 20, 23, 17, 0, 0, time.UTC)
	group := &deadlines.TaskGroup{Deadline: deadlines.Date{Time: deadline}}

	for _, status := range []models.PipelineStatus{
		models.PipelineStatusPending,
		models.PipelineStatusRunning,
		models.PipelineStatusFailed,
	} {
		pipeline := &models.Pipeline{Status: status, StartedAt: deadline.Add(-time.Hour)}
		if score := scorer.scorePipeline(policy, dl, user, task, group, pipeline); score != 0 {
			t.Errorf("scorePipeline(status=%s) = %g, expected 0", status, score)
		}
	}
}

func TestPipelineLessPicksEarliestSuccessLatestFailure(t *testing.T) {
	early := &models.Pipeline{Status: models.PipelineStatusSuccess, StartedAt: testDeadline}
	late := &models.Pipeline{Status: models.PipelineStatusSuccess, StartedAt: testDeadline.Add(time.Hour)}
	if !pipelineLess(early, late) || pipelineLess(late, early) {
		t.Fatal("earliest success must represent the task")
	}

	earlyFail := &models.Pipeline{Status: models.PipelineStatusFailed, StartedAt: testDeadline}
	lateFail := &models.Pipeline{Status: models.PipelineStatusFailed, StartedAt: testDeadline.Add(time.Hour)}
	if !pipelineLess(lateFail, earlyFail) || pipelineLess(earlyFail, lateFail) {
		t.Fatal("latest failure must represent the task")
	}

	if !pipelineLess(late, lateFail) {
		t.Fatal("any success beats any failure")
	}
}
