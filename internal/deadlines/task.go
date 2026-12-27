package deadlines

import "fmt"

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
	Default TaskDefault `yaml:",omitempty" json:",omitempty"`
}

// Omitted fields get defaults in normalize. An explicit empty string is invalid.
func (k *TaskKind) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		return fmt.Errorf("empty task kind")
	}
	*k = TaskKind(text)
	return nil
}

func (d *TaskDefault) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		return fmt.Errorf("empty task default")
	}
	*d = TaskDefault(text)
	return nil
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
