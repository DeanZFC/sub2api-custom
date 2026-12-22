//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func testIntelligenceProbeEditsPreservePause(t *testing.T, ctx context.Context, plans *scheduledTestPlanRepository, results *scheduledTestResultRepository, pelican int64) {
	p := genericRoutingPlan(pelican, 9)
	p.ModelID, p.ModelIDs = "model-a", []string{"model-a", "model-b"}
	p.Protection = service.ScheduledTestProtectionConfig{Intelligence: &service.IntelligencePolicy{
		AutoIsolate: true, PauseOnAny: true, CooldownMinutes: 30, RecoveryPasses: 2,
		FingerprintProbeEnabled: true, FingerprintIntervalHours: 24,
	}}
	plan, err := plans.Create(ctx, p)
	require.NoError(t, err)
	version := plan.Protection.Intelligence.Version
	started := time.Now().UTC().Truncate(time.Microsecond)
	finish := func(minute int, verdict string) {
		t.Helper()
		inputs := genericRoundInputs(plan, []int64{62}, started.Add(time.Duration(minute)*time.Minute))
		inputs[0].OutputKind = "html"
		rows, err := results.BeginRun(ctx, plan, uuid.NewString(), inputs)
		require.NoError(t, err)
		r := rows[0]
		r.Status = "success"
		r.ExecutionInfo = &service.ScheduledTestExecutionInfo{Intelligence: &service.IntelligenceEvidence{
			PolicyVersion: version, AutoVerdict: verdict, Artwork: "not_selected",
		}}
		require.NoError(t, results.Update(ctx, r))
	}
	check := func(status string) {
		t.Helper()
		var actual string
		require.NoError(t, plans.db.QueryRowContext(ctx, `SELECT status FROM accounts WHERE id=62`).Scan(&actual))
		require.Equal(t, status, actual)
	}
	// Only model A failed. Losing pause_on_any would make the account active
	// even though the model hold itself is still present.
	finish(0, "confirmed")
	check("quality_paused")
	plan.Protection.Intelligence.FingerprintIntervalHours = 48
	plan, err = plans.Update(ctx, plan)
	require.NoError(t, err)
	check("quality_paused")
	require.Equal(t, version, plan.Protection.Intelligence.Version)
	finish(30, "pass")
	check("quality_paused")
	plan.Protection.Intelligence.CapabilityProbeEnabled = true
	plan.Protection.Intelligence.CapabilityIntervalHours = 72
	plan, err = plans.Update(ctx, plan)
	require.NoError(t, err)
	check("quality_paused")
	require.Equal(t, version, plan.Protection.Intelligence.Version)
	finish(35, "pass")
	check("active")
}

func testIntelligenceProbeSchedule(t *testing.T, ctx context.Context, plans *scheduledTestPlanRepository, results *scheduledTestResultRepository, pelican int64) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	next := now.Add(72 * time.Hour)
	p := genericRoutingPlan(pelican, 9) // Only account 62 belongs to this group.
	p.NextRunAt = &next
	p.Protection = service.ScheduledTestProtectionConfig{Intelligence: &service.IntelligencePolicy{
		FingerprintProbeEnabled: true, FingerprintIntervalHours: 6,
		CapabilityProbeEnabled: true, CapabilityIntervalHours: 24,
	}}
	plan, err := plans.Create(ctx, p)
	require.NoError(t, err)

	checkDue := func(at time.Time, want bool) {
		t.Helper()
		due, err := plans.HasDueIntelligenceProbes(ctx, plan.ID, at)
		require.NoError(t, err)
		require.Equal(t, want, due)
		discovered, err := plans.ListDue(ctx, at)
		require.NoError(t, err)
		require.Equal(t, want, len(discovered) == 1)
	}
	claim := func(p *service.ScheduledTestPlan, owner string, want bool) {
		t.Helper()
		ok, err := plans.ClaimExecution(ctx, p, "plan", owner, true)
		require.NoError(t, err)
		require.Equal(t, want, ok, owner)
	}
	record := func(kind string) {
		t.Helper()
		require.NoError(t, results.RecordIntelligenceProbe(ctx, service.IntelligenceProbeRecord{
			PlanID: plan.ID, AccountID: 62, GroupID: 9, Model: plan.ModelID,
			Kind: kind, Status: "pass", StartedAt: now.Add(-time.Second), FinishedAt: now,
		}))
	}

	checkDue(now, true)
	claim(plan, "early regular inspection", false)
	plan.IntelligenceProbeOnly, plan.IntelligenceProbesDue = true, true
	claim(plan, "first", true)
	claim(plan, "concurrent", false)
	record("fingerprint")
	require.NoError(t, plans.ReleaseExecution(ctx, plan.ID, "plan", "first"))
	checkDue(now, true) // Capability is still due.
	edited, err := plans.GetByID(ctx, plan.ID)
	require.NoError(t, err)
	edited.Protection.Intelligence.FingerprintIntervalHours = 12
	edited, err = plans.Update(ctx, edited)
	require.NoError(t, err)
	claim(plan, "stale probe settings", false)
	edited.IntelligenceProbeOnly, edited.IntelligenceProbesDue = true, true
	claim(edited, "second", true)
	record("capability")
	require.NoError(t, plans.ReleaseExecution(ctx, plan.ID, "plan", "second"))
	claim(edited, "stale discovery after completion", false)
	checkDue(now.Add(12*time.Hour-time.Microsecond), false)
	checkDue(now.Add(12*time.Hour), true)
	current, err := plans.GetByID(ctx, plan.ID)
	require.NoError(t, err)
	require.Nil(t, current.LastRunAt)
	require.True(t, next.Equal(*current.NextRunAt))

	current.Protection.Intelligence.FingerprintProbeEnabled = false
	current, err = plans.Update(ctx, current)
	require.NoError(t, err)
	checkDue(now.Add(24*time.Hour-time.Microsecond), false)
	checkDue(now.Add(24*time.Hour), true)
	current.Enabled = false
	_, err = plans.Update(ctx, current)
	require.NoError(t, err)
	checkDue(now.Add(24*time.Hour), false)
}
