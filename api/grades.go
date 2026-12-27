package api

const (
	GradesPath   = "/api/grades"
	GradePending = "pending"
	GradeReset   = "reset"
)

// A grade supplies either a score (including zero) or a pending/reset action.
type Grade struct {
	Login  string `json:"login"`
	Task   string `json:"task"`
	Score  *int   `json:"score,omitempty"`
	Action string `json:"action,omitempty"`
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
