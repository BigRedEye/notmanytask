package api

import (
	"fmt"
	"regexp"
	"strconv"
)

const (
	GradesPath   = "/api/grades"
	GradePending = "pending"
	GradeReset   = "reset"
)

// GradeScore has at most two decimal places. Check the original text so
// that a value just past a hundredth cannot silently round to a valid one.
type GradeScore float64

var gradeScorePattern = regexp.MustCompile(`^-?[0-9]+(\.[0-9]{1,2})?$`)

func ParseGradeScore(text string) (GradeScore, error) {
	if !gradeScorePattern.MatchString(text) {
		return 0, fmt.Errorf("expected a score with at most two decimal places")
	}
	value, err := strconv.ParseFloat(text, 64)
	return GradeScore(value), err
}

func (s *GradeScore) UnmarshalJSON(data []byte) error {
	value, err := ParseGradeScore(string(data))
	if err == nil {
		*s = value
	}
	return err
}

// A grade supplies either a score (including zero) or a pending/reset action.
type Grade struct {
	Login  string      `json:"login"`
	Task   string      `json:"task"`
	Score  *GradeScore `json:"score,omitempty"`
	Action string      `json:"action,omitempty"`
}

type GradesRequest struct {
	Group  string  `json:"group"`
	DryRun bool    `json:"dry_run"`
	Grades []Grade `json:"grades"`
}

type GradeChange struct {
	Login  string `json:"login"`
	Task   string `json:"task"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type GradesResponse struct {
	Status
	Changes []GradeChange `json:"changes,omitempty"`
}
