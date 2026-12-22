//go:build integration

package repository

import (
	"context"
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
	record := func(i int, kind, model, status string, minute int) {
		t.Helper()
		started := now.Add(time.Duration(minute) * time.Minute)
		require.NoError(t, r.RecordIntelligenceProbe(ctx, service.IntelligenceProbeRecord{
			PlanID: plan.ID, AccountID: accountIDs[i], GroupID: group, Model: model,
			Kind: kind, Status: status, StartedAt: started, FinishedAt: started.Add(time.Second),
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
	require.Equal(t, "fingerprint", rows[0].Kind)
	require.Equal(t, "pass", rows[0].Status)
	require.Equal(t, 3, rows[0].PassCount)
	require.Zero(t, rows[0].UnknownCount)
	admin, err := r.IntelligenceProbeResults(ctx, plan.ID)
	require.NoError(t, err)
	require.Len(t, admin, 3)
	require.Equal(t, "pass", admin[0].Status)
	require.Equal(t, "insufficient samples", admin[0].Reason)

	record(0, "fingerprint", "probe-model", "deviation", 4)
	record(0, "fingerprint", "another-model", "unknown", 5)
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "fail", rows[0].Status)
	require.Equal(t, 1, rows[0].FailCount)
	require.Equal(t, 2, rows[0].PassCount)
	// One distinct account is below the public disclosure threshold.
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "another-model")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "unknown", rows[0].Status)
	require.Zero(t, rows[0].PassCount+rows[0].FailCount+rows[0].UnknownCount)

	record(0, "fingerprint", "probe-model", "pass", 6)
	for i := range 3 {
		record(i, "capability", "probe-model", "unknown", 7+i)
	}
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "probe-model")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "capability", rows[0].Kind)
	require.Equal(t, "unknown", rows[0].Status)
	require.Equal(t, 3, rows[0].UnknownCount)
	require.Equal(t, "pass", rows[1].Status)
	require.Equal(t, 3, rows[1].PassCount)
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
	require.NoError(t, settings.SetIntelligenceRoundsVisible(ctx, false))
	rows, err = r.PublicIntelligenceProbes(ctx, user, group, "probe-model")
	require.NoError(t, err)
	require.Empty(t, rows)
}
