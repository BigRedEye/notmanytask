package deadlines

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	// Works on systems without tzdata: alpine images, Windows
	_ "time/tzdata"
)

type Date struct {
	time.Time
}

// FIXME(BigRedEye): Do not hardcode Moscow

const (
	defaultTimeZone = "Europe/Moscow"
	dateFormat      = "02-01-2006 15:04"
)

var defaultLoc *time.Location
var defaultLocOnce sync.Once

func getDefaultLocation() *time.Location {
	defaultLocOnce.Do(func() {
		var err error
		defaultLoc, err = time.LoadLocation(defaultTimeZone)
		if err != nil {
			panic(err)
		}
	})

	return defaultLoc
}

func (t *Date) String() string {
	return t.Format(dateFormat)
}

func (t *Date) UnmarshalText(buf []byte) error {
	tt, err := time.ParseInLocation(dateFormat, strings.TrimSpace(string(buf)), getDefaultLocation())
	if err != nil {
		return err
	}
	t.Time = tt
	return nil
}

func (t Date) MarshalText() ([]byte, error) {
	return []byte(t.String()), nil
}

func (t *Date) UnmarshalJSON(buf []byte) error {
	return t.UnmarshalText(buf[1 : len(buf)-1])
}

func (t Date) MarshalJSON() ([]byte, error) {
	text, err := t.MarshalText()
	if err != nil {
		return text, err
	}
	res := make([]byte, 0, len(text)+2)
	res = append(res, '"')
	res = append(res, text...)
	res = append(res, '"')
	return res, nil
}

type TaskGroup struct {
	Title string
	Group string

	Deadline Date
	Start    Date

	Tasks []Task
}

type Deadlines struct {
	Assignments []TaskGroup
	Scoring     Scoring

	policies map[string]ScoringPolicy `yaml:"-"`
	groups   map[string]*ScoringGroup `yaml:"-"`
}

func (d *Deadlines) BuildScoringGroups() error {
	d.policies = make(map[string]ScoringPolicy)
	for i := range d.Scoring.Policies {
		policy := &d.Scoring.Policies[i]
		d.policies[policy.Name] = policy.Policy
	}
	d.groups = make(map[string]*ScoringGroup)
	for i := range d.Scoring.Groups {
		group := &d.Scoring.Groups[i]
		if math.IsNaN(group.Weight) || math.IsInf(group.Weight, 0) {
			return fmt.Errorf("scoring group %q has invalid weight", group.Name)
		}
		if d.Scoring.MaxMark > 0 && d.groups[group.Name] != nil {
			return fmt.Errorf("duplicate scoring group %q", group.Name)
		}
		d.groups[group.Name] = group
	}

	maxScores := make(map[string]int)
	for i := range d.Assignments {
		assignment := &d.Assignments[i]
		if assignment.Title == "" {
			return fmt.Errorf("assignment #%d has no title (v2 uses `title:`, `group:` names a scoring group)", i+1)
		}
		group := d.GetScoringGroup(assignment)
		if group == nil {
			return fmt.Errorf("assignment %q refers to unknown scoring group %q", assignment.Title, assignment.Group)
		}
		for j := range assignment.Tasks {
			task := &assignment.Tasks[j]
			if err := task.normalize(); err != nil {
				return err
			}
			if task.Kind == TaskKindManual && d.Scoring.MaxMark <= 0 {
				return fmt.Errorf("manual task %q requires a positive scoring.maxMark", task.Task)
			}
			if group.MaxScore == 0 {
				maxScores[group.Name] += task.Score
			}
		}
	}

	for k, v := range maxScores {
		d.groups[k].MaxScore = v
	}

	return d.validateMark()
}

func (d *Deadlines) GetScoringGroup(group *TaskGroup) *ScoringGroup {
	scoringGroupName := group.Group
	if scoringGroupName == "" {
		scoringGroupName = d.Scoring.DefaultGroup
	}

	g, found := d.groups[scoringGroupName]
	if !found {
		return nil
	}
	return g
}

func (d *Deadlines) GetScoringPolicy(group *TaskGroup) ScoringPolicy {
	scoringGroup := d.GetScoringGroup(group)
	if scoringGroup == nil {
		return nil
	}

	policy, found := d.policies[scoringGroup.Policy]
	if !found {
		return nil
	}
	return policy
}

func (d *Deadlines) FindTask(name string) *Task {
	for _, assignment := range d.Assignments {
		for i := range assignment.Tasks {
			if assignment.Tasks[i].Task == name {
				return &assignment.Tasks[i]
			}
		}
	}
	return nil
}
