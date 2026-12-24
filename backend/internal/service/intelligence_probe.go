package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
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
	// Reporting is private to the writer. One observation can have many group
	// projections but has a single identity, tag snapshot and request total.
	ProbeID            *uuid.UUID `json:"-"`
	ChannelTagID       *int64     `json:"-"`
	RequestCount       int        `json:"-"`
	FailedRequestCount int        `json:"-"`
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
	ID           int64           `json:"id"`
	ComparisonID string          `json:"comparison_id,omitempty"`
	AccountID    int64           `json:"account_id"`
	Account      string          `json:"account_name"`
	GroupID      int64           `json:"group_id"`
	Group        string          `json:"group_name"`
	Model        string          `json:"model"`
	Kind         string          `json:"kind"`
	Status       string          `json:"status"`
	Reason       string          `json:"reason,omitempty"`
	StartedAt    time.Time       `json:"started_at"`
	FinishedAt   time.Time       `json:"finished_at"`
	Detail       json.RawMessage `json:"detail,omitempty"`
}

// PublicIntelligenceProbe groups samples for a single round or reporting day.
// Only selected observations contribute timestamps, verdicts or evidence.
type PublicIntelligenceProbe struct {
	RunID   string                          `json:"run_id,omitempty"`
	Day     string                          `json:"day"`
	Kind    string                          `json:"kind"`
	Samples []PublicIntelligenceProbeSample `json:"samples"`
}

type PublicIntelligenceProbeSample struct {
	Model       string                         `json:"model"`
	Status      string                         `json:"status"`
	StartedAt   time.Time                      `json:"started_at"`
	FinishedAt  time.Time                      `json:"finished_at"`
	Fingerprint *PublicIntelligenceFingerprint `json:"fingerprint,omitempty"`
	Capability  *PublicIntelligenceCapability  `json:"capability,omitempty"`
}

type IntelligenceProbeResultsRepository interface {
	IntelligenceProbeResults(context.Context, int64) ([]IntelligenceProbeAdminResult, error)
	PublicIntelligenceProbes(context.Context, int64, int64, string) ([]PublicIntelligenceProbe, error)
}
