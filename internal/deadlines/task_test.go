package deadlines

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestTaskKinds(t *testing.T) {
	const assignment = "- title: intro\n  tasks: [{task: intro/gcd, score: 100%s}]\n"
	const scoring = `scoring:
  groups: [{name: weekly, weight: 10}]
  defaultGroup: weekly
assignments:
`
	cases := []struct {
		fields string
		want   TaskKind
	}{
		{"", TaskKindRegular},
		{", kind: regular", TaskKindRegular},
		{", crashme: false", TaskKindRegular},
		{", kind: crashme", TaskKindCrashme},
		{", crashme: true", TaskKindCrashme},
	}
	for format, prefix := range map[string]string{"v1": "", "v2": scoring} {
		for _, tc := range cases {
			d, err := Parse([]byte(prefix+fmt.Sprintf(assignment, tc.fields)), format)
			if err != nil {
				t.Fatalf("%s %q: %v", format, tc.fields, err)
			}
			want := Task{Task: "intro/gcd", Score: 100, Kind: tc.want}
			if got := d.Assignments[0].Tasks[0]; got != want {
				t.Errorf("%s %q: got %+v, want %+v", format, tc.fields, got, want)
			}
		}
		for _, fields := range []string{
			", kind: unknown",
			", kind: ''",
			", kind: crashme, crashme: true",
			", crashme: false, kind: regular",
			", kind: regular, crashme: true",
		} {
			_, err := Parse([]byte(prefix+fmt.Sprintf(assignment, fields)), format)
			if err == nil || !strings.Contains(err.Error(), "intro/gcd") {
				t.Errorf("%s %q: expected an error naming the task, got %v", format, fields, err)
			}
		}
	}
}

func TestStandingsTaskJSON(t *testing.T) {
	for _, kind := range []TaskKind{TaskKindRegular, TaskKindCrashme} {
		task := Task{Task: "intro/gcd", Score: 100, Kind: kind}
		want := fmt.Sprintf(`{"Task":"intro/gcd","Score":100,"Crashme":%t}`, kind == TaskKindCrashme)
		data, err := json.Marshal(task)
		if err != nil || string(data) != want {
			t.Fatalf("standings task: got %s, err %v, want %s", data, err, want)
		}
		var decoded Task
		if err := json.Unmarshal(data, &decoded); err != nil || decoded != task {
			t.Fatalf("decoded task: got %+v, err %v, want %+v", decoded, err, task)
		}
	}
}
