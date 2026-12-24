//go:build integration

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func newPublicProbePlan(t *testing.T) (*service.ScheduledTestPlan, int64, []int64) {
	t.Helper()
	ctx := context.Background()
	db := integrationDB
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
		ModelID: "model-a", ModelIDs: []string{"model-a", "model-b", "model-c"}, Enabled: true, MaxResults: 20,
		ReasoningEffort: "high", CronExpression: "0 * * * *",
		Protection: service.ScheduledTestProtectionConfig{Intelligence: &service.IntelligencePolicy{Version: "probe-fixture"}},
	})
	require.NoError(t, err)
	t.Cleanup(func() { exec(`DELETE FROM scheduled_test_plans WHERE id=$1`, plan.ID) })
	settings := service.NewSettingService(NewSettingRepository(integrationEntClient), nil)
	require.NoError(t, settings.SetIntelligenceRoundsVisible(ctx, true))
	t.Cleanup(func() { exec(`DELETE FROM settings WHERE key=$1`, service.SettingKeyIntelligenceRoundsVisible) })
	return plan, user, accountIDs
}

func TestPublicIntelligenceProbeHistoryUsesEntitlementAndVisibility(t *testing.T) {
	ctx := context.Background()
	r := &scheduledTestResultRepository{db: integrationDB}
	plan, user, accounts := newPublicProbePlan(t)
	group := plan.GroupIDs[0]
	now := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	record := func(i int, kind, model, status string, minute int, detail string) {
		t.Helper()
		started := now.Add(time.Duration(minute) * time.Minute)
		require.NoError(t, r.RecordIntelligenceProbe(ctx, service.IntelligenceProbeRecord{
			PlanID: plan.ID, AccountID: accounts[i], GroupID: group, Model: model, Kind: kind,
			Status: status, Reason: "private-reason", StartedAt: started, FinishedAt: started.Add(time.Second), Detail: []byte(detail),
		}))
	}
	history := func(model string) []service.PublicIntelligenceProbe {
		t.Helper()
		rows, err := r.PublicIntelligenceProbes(ctx, user, group, model)
		require.NoError(t, err)
		return rows
	}
	one := func(model string) service.PublicIntelligenceProbeSample {
		t.Helper()
		rows := history(model)
		require.Len(t, rows, 1)
		require.Equal(t, "2026-06-01", rows[0].Day)
		require.Len(t, rows[0].Samples, 1)
		return rows[0].Samples[0]
	}

	// Older verdicts still work with just one record and no diagnostic JSON.
	record(0, "fingerprint", "model-a", "unknown", 0, "")
	first := one("model-a")
	require.Equal(t, "pass", first.Status)
	require.Equal(t, &service.PublicIntelligenceFingerprint{Conclusion: "inconclusive"}, first.Fingerprint)
	require.Nil(t, first.Capability)
	record(0, "fingerprint", "model-a", "match", 1, "")
	require.Equal(t, "match", one("model-a").Fingerprint.Conclusion)
	// Tied retries use the later ID. An earlier pass cannot mask a newer deviation.
	record(0, "fingerprint", "model-a", "deviation", 1, "")
	retry := one("model-a")
	require.Equal(t, "fail", retry.Status)
	require.Equal(t, &service.PublicIntelligenceFingerprint{Conclusion: "deviation"}, retry.Fingerprint)
	record(0, "fingerprint", "model-a", "fail", 2, `{"execution_failed":true,"status":"deviation"}`)
	failed := one("model-a")
	require.Equal(t, "unknown", failed.Status)
	require.Nil(t, failed.Fingerprint)
	admin, err := r.IntelligenceProbeResults(ctx, plan.ID)
	require.NoError(t, err)
	require.Len(t, admin, 4)
	require.Equal(t, "fail", admin[0].Status)
	require.Equal(t, accounts[0], admin[0].AccountID)
	require.Equal(t, "private-reason", admin[0].Reason)

	// Without an artwork, prefer a passing sample. Its timestamps and evidence
	// must all belong to the same observation, even when another finished later.
	record(1, "fingerprint", "model-a", "pass", 5, `{"status":"match","used":3,"candidates":[{"model":"private-target","probability":0.89}]}`)
	record(2, "fingerprint", "model-a", "deviation", 7, "")
	selected := one("model-a")
	require.Equal(t, "pass", selected.Status)
	require.True(t, selected.StartedAt.Equal(now.Add(5*time.Minute)))
	require.True(t, selected.FinishedAt.Equal(selected.StartedAt.Add(time.Second)))
	require.Equal(t, "match", selected.Fingerprint.Conclusion)
	require.Equal(t, 0.89, *selected.Fingerprint.Confidence)

	const legacy = `{"comparison":{"mapped_model":"private-model"},"answers":[
	 {"key":"state-0","verdict":"pass","answer":"private-answer","prompt":"private-prompt"},
	 {"key":"instructions-0","verdict":"fail"},{"key":"candy-0","verdict":"pass"}]}`
	record(0, "capability", "model-c", "unknown", 8, `{"deferred":true,`+legacy[1:])
	deferred := one("model-c")
	require.Equal(t, "unknown", deferred.Status)
	require.Nil(t, deferred.Capability)
	record(0, "capability", "model-c", "fail", 9, `{"answers":"invalid"}`)
	require.Nil(t, one("model-c").Capability)
	record(0, "capability", "model-a", "pass", 10, legacy)
	record(0, "fingerprint", "model-c", "match", 11, "")
	for i := range accounts {
		// The time identifies which record was chosen without exposing a private ID.
		record(i, "fingerprint", "model-b", "match", 12+i, "")
		record(i, "capability", "model-b", "pass", 12+i, legacy)
	}
	all := history("")
	require.Len(t, all, 2)
	require.Equal(t, "capability", all[0].Kind)
	require.Equal(t, "fingerprint", all[1].Kind)
	require.Equal(t, all, history(""), "the draw should be stable on refresh")
	for _, row := range all {
		require.Len(t, row.Samples, 2)
		require.Equal(t, "model-a", row.Samples[0].Model)
		require.Equal(t, "model-b", row.Samples[1].Model)
	}
	require.Equal(t, selected, all[1].Samples[0])
	require.Equal(t, all[0].Samples[1].StartedAt, all[1].Samples[1].StartedAt, "the draw should agree across both kinds")
	require.Equal(t, &service.PublicIntelligenceCapability{Questions: []service.PublicIntelligenceQuestion{
		{Family: "state", Verdict: "pass"}, {Family: "instructions", Verdict: "fail"}, {Family: "candy", Verdict: "pass"},
	}}, all[0].Samples[0].Capability)
	filtered := history("model-b")
	require.Len(t, filtered, 2)
	for i := range all {
		require.Equal(t, all[i].Samples[1:], filtered[i].Samples)
	}
	third := history("model-c")
	require.Len(t, third, 2)
	require.Equal(t, "model-c", third[1].Samples[0].Model)
	require.Empty(t, history("unobserved"))
	payload, err := json.Marshal(all)
	require.NoError(t, err)
	for _, forbidden := range []string{"account", "private", "_count", "correct", "detail", "reason", "candidate", "comparison", "result_id", "plan_id", "probe_id", "channel_tag", "seed"} {
		require.NotContains(t, string(payload), forbidden)
	}

	// A passing model takes a slot before a failure, even if it sorts last.
	record(0, "capability", "model-a", "fail", 16, "")
	record(0, "capability", "model-c", "pass", 17, legacy)
	capped := history("")[0].Samples
	require.Len(t, capped, 2)
	require.Equal(t, "model-b", capped[0].Model)
	require.Equal(t, "model-c", capped[1].Model)
	require.Equal(t, "fail", history("model-a")[0].Samples[0].Status)

	// The twenty-day limit applies separately to each kind and after filtering.
	for i := 1; i <= 20; i++ {
		record(0, "fingerprint", "model-a", "match", -i*24*60, "")
	}
	record(0, "capability", "model-a", "pass", -21*24*60, legacy)
	record(0, "fingerprint", "model-b", "match", -22*24*60, "")
	days := history("")
	require.Len(t, days, 22)
	require.Equal(t, "2026-05-13", days[20].Day)
	require.Equal(t, "fingerprint", days[20].Kind)
	require.Equal(t, "2026-05-11", days[21].Day)
	require.Equal(t, "capability", days[21].Kind)
	modelB := history("model-b")
	require.Len(t, modelB, 3)
	require.Equal(t, "2026-05-10", modelB[2].Day)

	hidden, err := r.PublicIntelligenceProbes(ctx, 0, group, "")
	require.NoError(t, err)
	require.Empty(t, hidden)
	_, err = integrationDB.ExecContext(ctx, `UPDATE scheduled_test_plans SET enabled=false WHERE id=$1`, plan.ID)
	require.NoError(t, err)
	require.Empty(t, history(""))
	_, err = integrationDB.ExecContext(ctx, `UPDATE scheduled_test_plans SET enabled=true WHERE id=$1`, plan.ID)
	require.NoError(t, err)
	require.NotEmpty(t, history(""))
	settings := service.NewSettingService(NewSettingRepository(integrationEntClient), nil)
	require.NoError(t, settings.SetIntelligenceRoundsVisible(ctx, false))
	require.Empty(t, history("model-a"))
}

func TestPublicIntelligenceRoundProbesFollowPelicanSelection(t *testing.T) {
	ctx := context.Background()
	r := &scheduledTestResultRepository{db: integrationDB}
	plan, user, accounts := newPublicProbePlan(t)
	group := plan.GroupIDs[0]
	// Completion uses the later of the supplied time and the database clock.
	// Keep both rounds on the same reporting day even across midnight.
	var noon time.Time
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT date_trunc('day',now())+interval '1 day 12 hours'`).Scan(&noon))
	art := []string{"<svg>blue</svg>", "<svg>green</svg>"}
	roundHistory := func(model string) []service.PublicIntelligenceProbe {
		t.Helper()
		rows, err := r.PublicIntelligenceProbeRounds(ctx, user, group, model)
		require.NoError(t, err)
		return rows
	}
	launch := func(at time.Time, ids ...int64) string {
		t.Helper()
		run := uuid.NewString()
		var inputs []*service.ScheduledTestResult
		for _, account := range ids {
			inputs = append(inputs, &service.ScheduledTestResult{
				PlanID: plan.ID, AccountID: &account, GroupID: &group, TestDefinitionID: plan.TestDefinitionID,
				TargetMode: plan.TargetMode, ModelID: plan.ModelID, ReasoningEffort: plan.ReasoningEffort,
				OutputKind: "html", Status: "pending", StartedAt: at, FinishedAt: at,
			})
		}
		results, err := r.BeginRun(ctx, plan, run, inputs)
		require.NoError(t, err)
		for i, row := range results {
			start := at.Add(time.Duration(i) * time.Minute)
			row.Status, row.OutputHTML, row.FinishedAt = "success", art[i], start.Add(time.Minute)
			row.ExecutionInfo = &service.ScheduledTestExecutionInfo{Intelligence: &service.IntelligenceEvidence{
				PolicyVersion: plan.Protection.Intelligence.Version, AutoVerdict: "pass", Artwork: "default", Ordered: true,
				Checks: []service.IntelligenceCheck{{Key: "fingerprint", Status: "pass"}, {Key: "pelican", Status: "pass"}},
				Probes: []service.IntelligenceProbeRecord{{
					Kind: "fingerprint", Status: "pass", StartedAt: start, FinishedAt: start.Add(time.Second),
					Detail: json.RawMessage(`{"status":"match","used":3}`),
				}},
			}}
			require.NoError(t, r.Update(ctx, row))
			if i == 0 && len(results) > 1 {
				daily, err := r.PublicIntelligenceProbes(ctx, user, group, "")
				require.NoError(t, err)
				require.Empty(t, daily, "the first finished account must not be visible during an incomplete round")
				require.Empty(t, roundHistory(""))
			}
		}
		return run
	}
	probes := func(run, model string) []service.PublicIntelligenceProbe {
		t.Helper()
		rows, err := r.PublicIntelligenceRoundProbes(ctx, user, group, model, run)
		require.NoError(t, err)
		return rows
	}
	first := launch(noon, accounts[0], accounts[1])
	details, err := r.PublicIntelligenceRoundDetails(ctx, user, group, "", first)
	require.NoError(t, err)
	require.Len(t, details.Samples, 1)
	chosen := 0
	if details.Samples[0].OutputHTML == art[1] {
		chosen = 1
	}
	require.Equal(t, art[chosen], details.Samples[0].OutputHTML)
	selected := probes(first, "")
	require.Len(t, selected, 1)
	require.Len(t, selected[0].Samples, 1)
	require.True(t, selected[0].Samples[0].StartedAt.Equal(noon.Add(time.Duration(chosen)*time.Minute)))
	require.Equal(t, selected, probes(first, plan.ModelID))
	require.Empty(t, probes(first, "model-b"))
	require.Empty(t, probes(uuid.NewString(), ""))
	_, err = r.PublicIntelligenceRoundProbes(ctx, user, group, "", "")
	require.ErrorIs(t, err, sql.ErrNoRows)

	// The same account can be selected twice on one day. Only an exact
	// source_result_id can distinguish those observations.
	second := launch(noon.Add(time.Hour), accounts[chosen])
	require.Equal(t, selected, probes(first, ""))
	current := probes(second, "")
	require.Len(t, current, 1)
	require.True(t, current[0].Samples[0].StartedAt.Equal(noon.Add(time.Hour)))
	// Keep both runs, newest first, with the same sample chosen for each artwork.
	wantRounds := []service.PublicIntelligenceProbe{current[0], selected[0]}
	wantRounds[0].RunID, wantRounds[1].RunID = second, first
	require.Equal(t, wantRounds, roundHistory(""))
	require.Equal(t, wantRounds, roundHistory(plan.ModelID))
	require.Empty(t, roundHistory("model-b"))
	hiddenRounds, err := r.PublicIntelligenceProbeRounds(ctx, 0, group, "")
	require.NoError(t, err)
	require.Empty(t, hiddenRounds)

	independent := func(account int64, kind, status string, start time.Time) {
		t.Helper()
		require.NoError(t, r.RecordIntelligenceProbe(ctx, service.IntelligenceProbeRecord{
			PlanID: plan.ID, AccountID: account, GroupID: group, Model: plan.ModelID,
			Kind: kind, Status: status, StartedAt: start, FinishedAt: start.Add(time.Second),
		}))
	}
	// Independent evidence must belong to the right reporting day and roster.
	independent(accounts[chosen], "fingerprint", "deviation", noon.Add(2*time.Hour))
	independent(accounts[chosen], "capability", "pass", noon.Add(-24*time.Hour))
	require.Equal(t, selected, probes(first, ""))
	independent(accounts[1-chosen], "capability", "pass", noon)
	require.Equal(t, current, probes(second, ""), "another round's account cannot supply the answer")

	// The selected artwork account failed its independent check. The other
	// eligible account passed, so both the round and daily views must show it.
	independent(accounts[chosen], "capability", "fail", noon.Add(3*time.Hour))
	both := probes(first, "")
	require.Len(t, both, 2)
	require.Equal(t, selected[0], both[1])
	require.Equal(t, "capability", both[0].Kind)
	require.Len(t, both[0].Samples, 1)
	require.Equal(t, "pass", both[0].Samples[0].Status)
	require.True(t, both[0].Samples[0].StartedAt.Equal(noon))
	require.Equal(t, both, probes(first, plan.ModelID))
	require.Equal(t, "fail", probes(second, "")[0].Samples[0].Status, "no pass within this round")
	daily, err := r.PublicIntelligenceProbes(ctx, user, group, "")
	require.NoError(t, err)
	require.Len(t, daily, 3)
	require.Equal(t, both[0], daily[0])
	require.Equal(t, current[0], daily[1])
	// Only capability lacks linked results. Its two daily samples must remain
	// unassigned, even when their account also participated in a regular run.
	require.ElementsMatch(t, append(wantRounds, daily[0], daily[2]), roundHistory(""))

	// When both pass, use the artwork account again.
	independent(accounts[chosen], "capability", "pass", noon.Add(4*time.Hour))
	require.True(t, probes(first, "")[0].Samples[0].StartedAt.Equal(noon.Add(4*time.Hour)))

	// A diagnostic-only round has no public artwork. A failed probe still
	// belongs to that round and must not be replaced by another run's pass.
	third := launch(noon.Add(5*time.Hour), accounts[chosen])
	_, err = integrationDB.ExecContext(ctx, `UPDATE scheduled_test_results SET output_html='',
 execution_info='{"intelligence":{"ordered":true,"auto_verdict":"confirmed","checks":[{"key":"fingerprint","status":"fail"}]}}'
 WHERE run_id=$1`, third)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE intelligence_probe_results SET status='deviation',detail='{}'
 WHERE source_result_id IN (SELECT id FROM scheduled_test_results WHERE run_id=$1)`, third)
	require.NoError(t, err)
	afterFailure := roundHistory("")
	require.Len(t, afterFailure, 5)
	require.Equal(t, third, afterFailure[0].RunID)
	require.Len(t, afterFailure[0].Samples, 1)
	require.Equal(t, "fail", afterFailure[0].Samples[0].Status)
	require.Equal(t, wantRounds, afterFailure[1:3])

	// Simulate an older plan with independent fingerprint checks only.
	_, err = integrationDB.ExecContext(ctx, `DELETE FROM intelligence_probe_results WHERE plan_id=$1 AND source_result_id IS NOT NULL`, plan.ID)
	require.NoError(t, err)
	independent(accounts[1-chosen], "fingerprint", "match", noon.Add(time.Minute))
	fp := probes(first, "")[1].Samples[0]
	require.Equal(t, "pass", fp.Status)
	require.Equal(t, "match", fp.Fingerprint.Conclusion)
	require.True(t, fp.StartedAt.Equal(noon.Add(time.Minute)))
	require.Equal(t, "fail", probes(second, "")[1].Samples[0].Status)
	daily, err = r.PublicIntelligenceProbes(ctx, user, group, plan.ModelID)
	require.NoError(t, err)
	require.Equal(t, fp, daily[1].Samples[0])
	require.ElementsMatch(t, daily, roundHistory(plan.ModelID))

	hidden, err := r.PublicIntelligenceRoundProbes(ctx, 0, group, "", first)
	require.NoError(t, err)
	require.Empty(t, hidden)
	_, err = integrationDB.ExecContext(ctx, `UPDATE scheduled_test_results SET output_html='' WHERE run_id=$1`, first)
	require.NoError(t, err)
	require.Empty(t, probes(first, ""))
	require.NotEmpty(t, probes(second, ""))
	settings := service.NewSettingService(NewSettingRepository(integrationEntClient), nil)
	require.NoError(t, settings.SetIntelligenceRoundsVisible(ctx, false))
	require.Empty(t, probes(second, ""))
	require.Empty(t, roundHistory(""))
}
