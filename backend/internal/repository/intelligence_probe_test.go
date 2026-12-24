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

func TestPublicProbeProjectionOmitsPoolAndPrivateEvidence(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	now := time.Now().UTC().Truncate(time.Second)
	day := now.Format(time.DateOnly)
	mock.ExpectQuery(`(?s)WITH entitled AS.*`).WithArgs(int64(7), int64(8), "", "", false).WillReturnRows(
		sqlmock.NewRows([]string{"run_id", "day", "kind", "model", "status", "started_at", "finished_at", "original", "detail"}).
			AddRow("", day, "capability", "a", "unknown", now, now, "fail", []byte(`{"execution_failed":true}`)).
			AddRow("", day, "fingerprint", "a", "pass", now, now, "pass", []byte(`{"status":"match","used":3,"candidates":[{"model":"private","probability":0.89}],"account_id":42}`)).
			AddRow("", day, "fingerprint", "b", "unknown", now, now, "fail", []byte(`{"execution_failed":true,"status":"deviation"}`)),
	)
	rows, err := (&scheduledTestResultRepository{db: db}).PublicIntelligenceProbes(context.Background(), 7, 8, "")
	require.NoError(t, err)
	used, confidence := 3, 0.89
	require.Equal(t, []service.PublicIntelligenceProbe{
		{Day: day, Kind: "capability", Samples: []service.PublicIntelligenceProbeSample{
			{Model: "a", Status: "unknown", StartedAt: now, FinishedAt: now},
		}},
		{Day: day, Kind: "fingerprint", Samples: []service.PublicIntelligenceProbeSample{
			{Model: "a", Status: "pass", StartedAt: now, FinishedAt: now,
				Fingerprint: &service.PublicIntelligenceFingerprint{Conclusion: "match", Used: &used, Confidence: &confidence}},
			{Model: "b", Status: "unknown", StartedAt: now, FinishedAt: now},
		}},
	}, rows)
	encoded, err := json.Marshal(rows)
	require.NoError(t, err)
	for _, key := range []string{"account", "alias", "detail", "private", "candidates", "_count", "deviation", "execution_failed", "source_result_id"} {
		require.NotContains(t, string(encoded), key)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
