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
		record.StartedAt, record.FinishedAt, string(record.Detail),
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
	mock.ExpectQuery(`(?s)WITH entitled AS.*`).WithArgs(int64(7), int64(8), "m").WillReturnRows(
		sqlmock.NewRows([]string{"kind", "status", "started_at", "finished_at", "pass_count", "fail_count", "unknown_count"}).AddRow("capability", "unknown", now, now, 2, 0, 1),
	)
	rows, err := (&scheduledTestResultRepository{db: db}).PublicIntelligenceProbes(context.Background(), 7, 8, "m")
	require.NoError(t, err)
	require.Equal(t, []service.PublicIntelligenceProbe{{Kind: "capability", Status: "unknown", StartedAt: now, FinishedAt: now, PassCount: 2, UnknownCount: 1}}, rows)
	encoded, err := json.Marshal(rows)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "account_id")
	require.NotContains(t, string(encoded), "detail")
	require.NoError(t, mock.ExpectationsWereMet())
}
