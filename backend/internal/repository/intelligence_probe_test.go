package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestRecordIntelligenceProbeValidatesIndependentTypes(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	r := &scheduledTestResultRepository{db: db}
	now := time.Now().UTC()
	record := service.IntelligenceProbeRecord{
		PlanID: 1, AccountID: 2, GroupID: 3, Model: "model",
		Kind: "fingerprint", Status: "unknown", StartedAt: now,
		FinishedAt: now.Add(time.Second), Detail: json.RawMessage(`{"candidates":[]}`),
	}
	mock.ExpectExec(`(?s)INSERT INTO intelligence_probe_results.*`).WithArgs(
		record.PlanID, record.AccountID, record.GroupID, record.Model, record.Kind, record.Status, record.Reason,
		record.StartedAt, record.FinishedAt, string(record.Detail), nil, nil, 0, 0,
	).WillReturnResult(sqlmock.NewResult(1, 1))
	require.NoError(t, r.RecordIntelligenceProbe(context.Background(), record))
	require.Error(t, r.RecordIntelligenceProbe(context.Background(), service.IntelligenceProbeRecord{Kind: "legacy"}))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPublicProbeProjectionOmitsIdentityAndDetail(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	now := time.Now().UTC()
	day := now.Format(time.DateOnly)
	mock.ExpectQuery(`(?s)WITH entitled AS.*`).WithArgs(int64(7), int64(8), "m").WillReturnRows(
		sqlmock.NewRows([]string{"day", "kind", "status", "started_at", "finished_at", "pass_count", "fail_count", "unknown_count", "matched_count", "capability"}).
			AddRow(day, "capability", "unknown", now, now, 2, 0, 1, nil, nil).
			AddRow(day, "fingerprint", "pass", now, now, 3, 0, 0, 1, nil).
			AddRow(day, "capability", "pass", now, now, 3, 0, 0, nil, []byte(`{"graded_count":3,"candy_correct":3,"state_correct":2,"instructions_correct":2,"perfect_count":1,"answers":[{"answer":"private"}]}`)),
	)
	rows, err := (&scheduledTestResultRepository{db: db}).PublicIntelligenceProbes(context.Background(), 7, 8, "m")
	require.NoError(t, err)
	require.Equal(t, []service.PublicIntelligenceProbe{
		{Day: day, Kind: "capability", Status: "unknown", StartedAt: now, FinishedAt: now, PassCount: 2, UnknownCount: 1},
		{Day: day, Kind: "fingerprint", Status: "pass", StartedAt: now, FinishedAt: now, PassCount: 3,
			Fingerprint: &service.PublicIntelligenceFingerprint{MatchedCount: 1, InconclusiveCount: 2}},
		{Day: day, Kind: "capability", Status: "pass", StartedAt: now, FinishedAt: now, PassCount: 3,
			Capability: &service.PublicIntelligenceCapability{GradedCount: 3, CandyCorrect: 3, StateCorrect: 2, InstructionsCorrect: 2, PerfectCount: 1}},
	}, rows)
	hidden, err := json.Marshal(rows[0])
	require.NoError(t, err)
	require.NotContains(t, string(hidden), `"fingerprint":`)
	require.NotContains(t, string(hidden), `"capability":`)
	encoded, err := json.Marshal(rows)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "account_id")
	require.NotContains(t, string(encoded), "detail")
	require.NotContains(t, string(encoded), "answer")
	require.NotContains(t, string(encoded), "private")
	require.NoError(t, mock.ExpectationsWereMet())
}
