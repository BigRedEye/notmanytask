package deadlines

import (
	"encoding/json"
	"fmt"
)

type TaskKind string

const (
	TaskKindRegular TaskKind = "regular"
	TaskKindCrashme TaskKind = "crashme"
	TaskKindManual  TaskKind = "manual"
)

type TaskDefault string

const (
	TaskDefaultPending TaskDefault = "pending"
	TaskDefaultAuto    TaskDefault = "auto"
)

type Task struct {
	Task    string
	Score   int
	Kind    TaskKind
	Default TaskDefault `yaml:",omitempty"`
}

// Keep the legacy crashme field at the decoding boundary. A pointer
// distinguishes an explicit false from an omitted field.
type taskSpec struct {
	Task    string
	Score   int
	Kind    *TaskKind    `json:",omitempty"`
	Crashme *bool        `json:",omitempty"`
	Default *TaskDefault `json:",omitempty"`
}

func (t *Task) fromSpec(spec taskSpec) error {
	kind := TaskKindRegular
	switch {
	case spec.Kind != nil && spec.Crashme != nil:
		return fmt.Errorf("task %q: cannot specify both kind and crashme", spec.Task)
	case spec.Kind != nil:
		kind = *spec.Kind
		if kind == "" {
			return fmt.Errorf("task %q: empty kind", spec.Task)
		}
	case spec.Crashme != nil && *spec.Crashme:
		kind = TaskKindCrashme
	}
	*t = Task{Task: spec.Task, Score: spec.Score, Kind: kind}
	if spec.Default != nil {
		t.Default = *spec.Default
		if t.Default == "" {
			return fmt.Errorf("task %q: empty default", t.Task)
		}
	}
	return t.normalize()
}

func (t *Task) normalize() error {
	if t.Kind == "" {
		t.Kind = TaskKindRegular
	}
	switch t.Kind {
	case TaskKindRegular, TaskKindCrashme:
		if t.Default != "" {
			return fmt.Errorf("task %q: default is only supported for manual tasks", t.Task)
		}
	case TaskKindManual:
		if t.Task == "" || t.Score <= 0 {
			return fmt.Errorf("manual task %q needs a name and a positive score", t.Task)
		}
		if t.Default == "" {
			t.Default = TaskDefaultPending
		}
		if t.Default != TaskDefaultPending && t.Default != TaskDefaultAuto {
			return fmt.Errorf("task %q: unknown default %q", t.Task, t.Default)
		}
	default:
		return fmt.Errorf("task %q: unknown kind %q", t.Task, t.Kind)
	}
	return nil
}

func (t *Task) UnmarshalYAML(unmarshal func(any) error) error {
	var spec taskSpec
	if err := unmarshal(&spec); err != nil {
		return err
	}
	return t.fromSpec(spec)
}

// The standings API keeps the original boolean for existing task kinds.
func (t Task) MarshalJSON() ([]byte, error) {
	if t.Kind == TaskKindManual {
		return json.Marshal(taskSpec{Task: t.Task, Score: t.Score, Kind: &t.Kind, Default: &t.Default})
	}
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
