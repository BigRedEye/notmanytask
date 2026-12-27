package deadlines

import (
	"encoding/json"
	"fmt"
)

type TaskKind string

const (
	TaskKindRegular TaskKind = "regular"
	TaskKindCrashme TaskKind = "crashme"
)

type Task struct {
	Task  string
	Score int
	Kind  TaskKind
}

// Keep the legacy crashme field at the decoding boundary. A pointer
// distinguishes an explicit false from an omitted field.
type taskSpec struct {
	Task    string
	Score   int
	Kind    *TaskKind `json:",omitempty"`
	Crashme *bool
}

func (t *Task) fromSpec(spec taskSpec) error {
	kind := TaskKindRegular
	switch {
	case spec.Kind != nil && spec.Crashme != nil:
		return fmt.Errorf("task %q: cannot specify both kind and crashme", spec.Task)
	case spec.Kind != nil:
		kind = *spec.Kind
		if kind != TaskKindRegular && kind != TaskKindCrashme {
			return fmt.Errorf("task %q: unknown kind %q", spec.Task, kind)
		}
	case spec.Crashme != nil && *spec.Crashme:
		kind = TaskKindCrashme
	}
	*t = Task{Task: spec.Task, Score: spec.Score, Kind: kind}
	return nil
}

func (t *Task) UnmarshalYAML(unmarshal func(any) error) error {
	var spec taskSpec
	if err := unmarshal(&spec); err != nil {
		return err
	}
	return t.fromSpec(spec)
}

// The standings API uses the original boolean in both directions.
func (t Task) MarshalJSON() ([]byte, error) {
	crashme := t.Kind == TaskKindCrashme
	return json.Marshal(taskSpec{Task: t.Task, Score: t.Score, Crashme: &crashme})
}

func (t *Task) UnmarshalJSON(data []byte) error {
	var spec taskSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return err
	}
	return t.fromSpec(spec)
}
