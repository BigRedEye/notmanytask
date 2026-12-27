package deadlines

import (
	"strings"
	"testing"
)

const manualDeadlines = `
scoring:
  maxMark: 10
  defaultGroup: coursework
  groups:
  - {name: coursework, weight: 4}
  - {name: exam, weight: 6}
assignments:
- title: Mixed
  tasks:
  - {task: homework, score: 30}
  - {task: first, kind: manual, score: 10}
- title: Exam
  group: exam
  tasks:
  - {task: second, kind: manual, score: 10, default: auto}
`

func TestManualDeadlines(t *testing.T) {
	d, err := Parse([]byte(manualDeadlines), "v2")
	if err != nil {
		t.Fatal(err)
	}
	if d.FindTask("first").Default != TaskDefaultPending || d.FindTask("second").Default != TaskDefaultAuto {
		t.Fatalf("unexpected defaults: %+v", d.Assignments)
	}
	if d.Scoring.Groups[0].MaxScore != 40 || d.Scoring.Groups[1].MaxScore != 10 {
		t.Fatalf("manual tasks missing from denominators: %+v", d.Scoring.Groups)
	}
}

func TestInvalidManualDeadlines(t *testing.T) {
	for _, tc := range []struct{ from, to, message string }{
		{"maxMark: 10", "", "maxMark"},
		{"maxMark: 10", "maxMark: -1", "maxMark"},
		{"score: 30", "score: 30, default: auto", "homework"},
		{"score: 30", "score: 30, kind: crashme, default: pending", "homework"},
		{"default: auto", "default: average", "second"},
		{"default: auto", "default: ''", "empty task default"},
		{"first, kind: manual, score: 10", "first, kind: manual, score: 0", "first"},
		{"task: first", "task: homework", "duplicate"},
		{"task: second", "task: first", "duplicate"},
		{"weight: 6", "weight: 10", "auto"},
		{"weight: 6", "weight: 6, maxScore: 5", "auto"},
		{"weight: 6", "weight: -1", "weight"},
		{"weight: 6", "weight: .nan", "weight"},
		{"name: exam", "name: coursework", "duplicate"},
	} {
		body := strings.Replace(manualDeadlines, tc.from, tc.to, 1)
		if _, err := Parse([]byte(body), "v2"); err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("replace %q with %q: expected error containing %q, got %v", tc.from, tc.to, tc.message, err)
		}
	}
	// Each auto fits by itself. Together they consume all seven marks.
	body := strings.Replace(manualDeadlines, "maxMark: 10", "maxMark: 7", 1)
	body = strings.Replace(body, "task: first", "task: first, default: auto", 1)
	if _, err := Parse([]byte(body), "v2"); err == nil || !strings.Contains(err.Error(), "auto") {
		t.Fatalf("expected invalid combined auto weight, got %v", err)
	}
}

func TestNonFiniteLegacyWeight(t *testing.T) {
	for _, weight := range []string{".nan", ".inf", "-.inf"} {
		body := "scoring: {groups: [{name: homework, weight: " + weight + "}]}"
		if _, err := Parse([]byte(body), "v2"); err == nil || !strings.Contains(err.Error(), "weight") {
			t.Errorf("expected invalid weight %s, got %v", weight, err)
		}
	}
}

func TestManualTasksAcrossGroups(t *testing.T) {
	d, err := Parse([]byte(manualDeadlines), "v2")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateTaskKinds(deadlinesMap{"a": d, "b": d}); err != nil {
		t.Fatal(err)
	}
	other, err := Parse([]byte("- title: lab\n  tasks: [{task: first, score: 100}]"), "v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateTaskKinds(deadlinesMap{"a": d, "b": other}); err == nil {
		t.Fatal("a homework override could become a manual grade after a group change")
	}
}
