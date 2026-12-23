//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestPublicIntelligenceProbeHistoryUsesEntitlementAndVisibility(t *testing.T) {
	ctx := context.Background()
	db := integrationDB
	r := &scheduledTestResultRepository{db: db}
	id := func(query string, args ...any) int64 {
		t.Helper()
		var n int64
		require.NoError(t, db.QueryRowContext(ctx, query, args...).Scan(&n))
		return n
	}
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	group := id(`INSERT INTO groups(name,platform,is_exclusive) VALUES($1,'openai',true) RETURNING id`, uuid.NewString())
	account := id(`INSERT INTO accounts(name,platform,type) VALUES($1,'openai','oauth') RETURNING id`, uuid.NewString())
	accountIDs := []int64{account}
	for range 2 {
		accountIDs = append(accountIDs, id(`INSERT INTO accounts(name,platform,type) VALUES($1,'openai','oauth') RETURNING id`, uuid.NewString()))
	}
	user := id(`INSERT INTO users(email,password_hash) VALUES($1,'test') RETURNING id`, uuid.NewString()+`@test.invalid`)
	t.Cleanup(func() {
		exec(`DELETE FROM intelligence_probe_results WHERE group_id=$1`, group)
		exec(`DELETE FROM user_allowed_groups WHERE user_id=$1`, user)
		exec(`DELETE FROM users WHERE id=$1`, user)
		exec(`DELETE FROM accounts WHERE id=ANY($1)`, pq.Int64Array(accountIDs))
		exec(`DELETE FROM groups WHERE id=$1`, group)
	})
	for _, accountID := range accountIDs {
		exec(`INSERT INTO account_groups(account_id,group_id) VALUES($1,$2)`, accountID, group)
	}
	exec(`INSERT INTO user_allowed_groups(user_id,group_id) VALUES($1,$2)`, user, group)
	def := id(`SELECT id FROM scheduled_test_definitions WHERE key='pelican'`)
	plans := &scheduledTestPlanRepository{db: db}
	plan, err := plans.Create(ctx, &service.ScheduledTestPlan{
		Name: "Probe visibility test", GroupIDs: []int64{group}, GroupID: &group,
		TestDefinitionIDs: []int64{def}, TestDefinitionID: &def, TargetMode: "all_accounts",
		ModelID: "probe-model", ModelIDs: []string{"probe-model"}, Enabled: true, MaxResults: 20,
		ReasoningEffort: "high", CronExpression: "0 * * * *",
		Protection: service.ScheduledTestProtectionConfig{Intelligence: &service.IntelligencePolicy{Version: "probe-fixture"}},
	})
	require.NoError(t, err)
	t.Cleanup(func() { exec(`DELETE FROM scheduled_test_plans WHERE id=$1`, plan.ID) })
	now := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	record := func(i int, kind, model, status string, minute int, detail string) {
		t.Helper()
		started := now.Add(time.Duration(minute) * time.Minute)
		require.NoError(t, r.RecordIntelligenceProbe(ctx, service.IntelligenceProbeRecord{
			PlanID: plan.ID, AccountID: accountIDs[i], GroupID: group, Model: model,
			Kind: kind, Status: status, StartedAt: started, FinishedAt: started.Add(time.Second), Detail: []byte(detail),
		}))
	}
	for i := range 3 {
		require.NoError(t, r.RecordIntelligenceProbe(ctx, service.IntelligenceProbeRecord{
			PlanID: plan.ID, AccountID: accountIDs[i], GroupID: group, Model: "probe-model",
			Kind: "fingerprint", Status: "unknown", Reason: "insufficient samples",
			StartedAt:  now.Add(time.Duration(i) * time.Minute),
			FinishedAt: now.Add(time.Duration(i) * time.Minute).Add(time.Second),
		}))
	}
	settings := service.NewSettingService(NewSettingRepository(integrationEntClient), nil)
	require.NoError(t, settings.SetIntelligenceRoundsVisible(ctx, true))
	t.Cleanup(func() { exec(`DELETE FROM settings WHERE key=$1`, service.SettingKeyIntelligenceRoundsVisible) })
	rows, err := r.PublicIntelligenceProbes(ctx, user, group, "probe-model")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "2026-06-01", rows[0].Day)
	require.Equal(t, "fingerprint", rows[0].Kind)
	require.Equal(t, "pass", rows[0].Status)
	require.Equal(t, 3, rows[0].PassCount)
	require.Zero(t, rows[0].UnknownCount)
	require.Equal(t, &service.PublicIntelligenceFingerprint{InconclusiveCount: 3}, rows[0].Fingerprint)
	require.Nil(t, rows[0].Capability)
	admin, err := r.IntelligenceProbeResults(ctx, plan.ID)
	require.NoError(t, err)
	require.Len(t, admin, 3)
	require.Equal(t, "pass", admin[0].Status)
	require.Equal(t, "insufficient samples", admin[0].Reason)

	record(0, "fingerprint", "probe-model", "deviation", 4, "")
	record(0, "fingerprint", "another-model", "unknown", 5, "")
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "fail", rows[0].Status)
	require.Equal(t, 1, rows[0].FailCount)
	require.Equal(t, 2, rows[0].PassCount)
	require.Equal(t, &service.PublicIntelligenceFingerprint{InconclusiveCount: 2}, rows[0].Fingerprint)
	// One distinct account is below the public disclosure threshold.
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "another-model")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "unknown", rows[0].Status)
	require.Zero(t, rows[0].PassCount+rows[0].FailCount+rows[0].UnknownCount)
	require.Nil(t, rows[0].Fingerprint)
	require.Nil(t, rows[0].Capability)

	record(0, "fingerprint", "probe-model", "pass", 6, `{"status":"match","candidates":[{"model":"private-model"}]}`)
	record(1, "fingerprint", "probe-model", "match", 6, "")
	// Account zero has an inconclusive observation on a second model.
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "")
	require.NoError(t, err)
	require.Equal(t, &service.PublicIntelligenceFingerprint{MatchedCount: 1, InconclusiveCount: 2}, rows[0].Fingerprint)
	for i := range 3 {
		record(i, "capability", "probe-model", "unknown", 7+i, "")
	}
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "probe-model")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "capability", rows[0].Kind)
	require.Equal(t, "unknown", rows[0].Status)
	require.Equal(t, 3, rows[0].UnknownCount)
	require.Nil(t, rows[0].Capability)
	require.Equal(t, "pass", rows[1].Status)
	require.Equal(t, 3, rows[1].PassCount)
	require.Equal(t, &service.PublicIntelligenceFingerprint{MatchedCount: 2, InconclusiveCount: 1}, rows[1].Fingerprint)
	payload, err := json.Marshal(rows)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "private-model")
	// Exhaustion is a failed execution for admins but not a scored deviation.
	require.NoError(t, r.RecordIntelligenceProbe(ctx, service.IntelligenceProbeRecord{
		PlanID: plan.ID, AccountID: accountIDs[0], GroupID: group, Model: "probe-model",
		Kind: "fingerprint", Status: "fail", Detail: []byte(`{"execution_failed":true}`),
		StartedAt: now.Add(10 * time.Minute), FinishedAt: now.Add(11 * time.Minute),
	}))
	admin, err = r.IntelligenceProbeResults(ctx, plan.ID)
	require.NoError(t, err)
	require.Equal(t, "fail", admin[0].Status)
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "probe-model")
	require.NoError(t, err)
	require.Equal(t, "fingerprint", rows[0].Kind)
	require.Equal(t, "unknown", rows[0].Status)
	require.Equal(t, 2, rows[0].PassCount)
	require.Equal(t, 1, rows[0].UnknownCount)
	require.Zero(t, rows[0].FailCount)
	require.Equal(t, &service.PublicIntelligenceFingerprint{MatchedCount: 1, InconclusiveCount: 1}, rows[0].Fingerprint)

	const perfect = `{"answers":[{"key":"state-0","verdict":"pass","answer":"private-answer"},{"key":"instructions-0","verdict":"pass"},{"key":"candy-0","verdict":"pass"}]}`
	record(0, "capability", "probe-model", "pass", 12, perfect)
	record(1, "capability", "probe-model", "pass", 13, `{"answers":[{"key":"candy-a","verdict":"pass"},{"key":"state-a","verdict":"pass"},{"key":"instructions-a","verdict":"fail"}]}`)
	// Repeated observations do not satisfy the minimum number of accounts.
	// Neither do partial, duplicate, malformed or unscored answer sets.
	for minute, detail := range []string{
		`{"answers":[{"key":"state-0","verdict":"pass"}]}`,
		`{"answers":[{"key":"candy-1","verdict":"pass"},{"key":"state-1","verdict":"pass"},{"key":"state-2","verdict":"pass"}]}`,
		`{"answers":[{"key":"candy-1","verdict":"pass"},{"key":"state-1","verdict":"pass"},{"key":"instructions-1","verdict":"unknown"}]}`,
		`{"answers":"invalid"}`,
		`{"answers":[false,null,{}]}`,
		`{"execution_failed":true,` + perfect[1:],
	} {
		record(2, "capability", "probe-model", "fail", 14+minute, detail)
		rows, err = r.PublicIntelligenceProbes(ctx, user, group, "probe-model")
		require.NoError(t, err)
		require.Equal(t, 2, rows[0].PassCount)
		require.Nil(t, rows[0].Capability)
	}
	record(2, "capability", "probe-model", "fail", 21, `{"answers":[{"key":"instructions-b","verdict":"fail"},{"key":"candy-b","verdict":"fail"},{"key":"state-b","verdict":"pass"}]}`)
	record(2, "capability", "another-model", "pass", 22, perfect)
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "probe-model")
	require.NoError(t, err)
	require.Equal(t, 1, rows[0].FailCount)
	require.Equal(t, &service.PublicIntelligenceCapability{
		GradedCount: 3, CandyCorrect: 2, StateCorrect: 3, InstructionsCorrect: 1, PerfectCount: 1,
	}, rows[0].Capability)
	require.Nil(t, rows[0].Fingerprint)
	payload, err = json.Marshal(rows)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "private-answer")
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "")
	require.NoError(t, err)
	require.Equal(t, &service.PublicIntelligenceCapability{
		GradedCount: 3, CandyCorrect: 3, StateCorrect: 3, InstructionsCorrect: 2, PerfectCount: 2,
	}, rows[0].Capability)

	// Limit each type separately without dropping accounts on the same day.
	for i := 1; i <= 20; i++ {
		record(0, "fingerprint", "probe-model", "match", -i*24*60, "")
	}
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "probe-model")
	require.NoError(t, err)
	require.Len(t, rows, 21)
	require.Equal(t, "2026-05-13", rows[20].Day)
	require.Nil(t, rows[20].Fingerprint)
	rows, err = r.PublicIntelligenceProbes(ctx, 0, group, "probe-model")
	require.NoError(t, err)
	require.Empty(t, rows)
	require.NoError(t, settings.SetIntelligenceRoundsVisible(ctx, false))
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "probe-model")
	require.NoError(t, err)
	require.Empty(t, rows)
}
