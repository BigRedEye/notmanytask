package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bigredeye/notmanytask/api"
	"github.com/bigredeye/notmanytask/internal/deadlines"
	"github.com/bigredeye/notmanytask/internal/scorer"
)

func TestReadGrades(t *testing.T) {
	grades, err := readGrades(strings.NewReader("\uFEFFlogin,score\r\nalice,0\r\nbob,pending\r\n"), "exam")
	if err != nil || len(grades) != 2 || grades[0].Task != "exam" || grades[0].Score == nil || *grades[0].Score != 0 ||
		grades[1].Action != api.GradePending || grades[1].Score != nil {
		t.Fatalf("single task CSV: %+v, %v", grades, err)
	}
	grades, err = readGrades(strings.NewReader("login,task,score\nalice,exam,reset\n"), "")
	if err != nil || len(grades) != 1 || grades[0].Action != api.GradeReset || grades[0].Task != "exam" {
		t.Fatalf("multi-task CSV: %+v, %v", grades, err)
	}
	grades, err = readGrades(strings.NewReader("login,score\nalice,6.75\nbob,\"9,8\"\n"), "exam")
	if err != nil || len(grades) != 2 || *grades[0].Score != 6.75 || *grades[1].Score != 9.8 {
		t.Fatalf("fractional CSV: %+v, %v", grades, err)
	}
	for _, csv := range []string{
		"", "login,score\n", "user,score\nalice,5", "login,task,score\nalice,exam,5",
		"login,score\n,5", "login,score\nalice,5\nbob,", "login,score\nalice,auto",
		"login,score\nalice,7.501", "login,score\nalice,NaN", "login,score\nalice,1e1", "login,score\nalice,1,2",
	} {
		if got, err := readGrades(strings.NewReader(csv), "exam"); err == nil || got != nil {
			t.Errorf("accepted invalid CSV %q: %+v, %v", csv, got, err)
		}
	}
}

func TestDumpStandings(t *testing.T) {
	d := &deadlines.Deadlines{Assignments: []deadlines.TaskGroup{{Tasks: []deadlines.Task{
		{Task: "hw"}, {Task: "exam", Kind: deadlines.TaskKindManual},
	}}}}
	s := &scorer.Standings{Deadlines: d}
	var out bytes.Buffer
	if err := writeStandings(&out, s); err != nil || out.String() != "login\tname\tmark\thw\texam\texam:status\n" {
		t.Fatalf("empty standings: %q, %v", out.String(), err)
	}
	s.Users = []*scorer.UserScores{{Groups: []scorer.ScoredTaskGroup{{Tasks: []scorer.ScoredTask{{Task: "hw"}}}}}}
	out.Reset()
	if err := writeStandings(&out, s); err == nil || out.Len() != 0 {
		t.Fatalf("partial standings: %q, %v", out.String(), err)
	}
}
