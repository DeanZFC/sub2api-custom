package service

import (
	"context"
	"encoding/json"
	"time"
)

// IntelligenceProbeRecord is one workflow or independent diagnostic observation. Detail
// may contain safe admin evidence. Public projectors must explicitly redact it.
type IntelligenceProbeRecord struct {
	PlanID     int64           `json:"plan_id"`
	AccountID  int64           `json:"account_id"`
	GroupID    int64           `json:"group_id"`
	Model      string          `json:"model"`
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	Reason     string          `json:"reason,omitempty"`
	StartedAt  time.Time       `json:"started_at"`
	FinishedAt time.Time       `json:"finished_at"`
	Detail     json.RawMessage `json:"detail,omitempty"`
}

type IntelligenceProbeResultWriter interface {
	RecordIntelligenceProbe(context.Context, IntelligenceProbeRecord) error
}

// A missing history row makes the diagnostic probe due immediately.
type IntelligenceProbeLatestReader interface {
	LatestIntelligenceProbeAt(context.Context, int64, int64, int64, string, string) (time.Time, bool, error)
}

type IntelligenceProbeDueRepository interface {
	HasDueIntelligenceProbes(context.Context, int64, time.Time) (bool, error)
}

type IntelligenceProbeAdminResult struct {
	ID         int64           `json:"id"`
	AccountID  int64           `json:"account_id"`
	Account    string          `json:"account_name"`
	GroupID    int64           `json:"group_id"`
	Group      string          `json:"group_name"`
	Model      string          `json:"model"`
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	Reason     string          `json:"reason,omitempty"`
	StartedAt  time.Time       `json:"started_at"`
	FinishedAt time.Time       `json:"finished_at"`
	Detail     json.RawMessage `json:"detail,omitempty"`
}

type PublicIntelligenceProbe struct {
	Kind         string    `json:"kind"`
	Status       string    `json:"status"`
	StartedAt    time.Time `json:"started_at"`
	FinishedAt   time.Time `json:"finished_at"`
	PassCount    int       `json:"pass_count"`
	FailCount    int       `json:"fail_count"`
	UnknownCount int       `json:"unknown_count"`
}

type IntelligenceProbeResultsRepository interface {
	IntelligenceProbeResults(context.Context, int64) ([]IntelligenceProbeAdminResult, error)
	PublicIntelligenceProbes(context.Context, int64, int64, string) ([]PublicIntelligenceProbe, error)
}
