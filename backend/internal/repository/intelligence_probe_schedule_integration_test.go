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
	fingerprint := service.IntelligenceQuestion{ID: "fingerprint", Kind: "fingerprint", Name: "Fingerprint", Enabled: true}
	capability := service.IntelligenceQuestion{ID: "capability", Kind: "capability", Name: "Capability", Enabled: true}
	setSteps := func(steps ...service.IntelligenceQuestion) {
		t.Helper()
		answer := 21.0
		questions := []service.IntelligenceQuestion{{ID: "candy", Kind: "number", Name: "Candy", Prompt: "count", Answer: &answer, Enabled: true}}
		questions = append(questions, steps...)
		plan.Protection.Intelligence.Questions = append(questions, service.IntelligenceQuestion{ID: "pelican", Kind: "html", Name: "Pelican", Prompt: "draw", Enabled: true})
		updated, err := plans.Update(ctx, plan)
		require.NoError(t, err)
		plan = updated
	}

	checkDue(now, true)
	// A short-circuited round has no probe history. Neither inline step may
	// bypass the preceding question by winning an independent execution lease.
	setSteps(fingerprint, capability)
	checkDue(now, false)
	plan.IntelligenceProbeOnly, plan.IntelligenceProbesDue = true, true
	claim(plan, "inline probes only", false)
	setSteps(capability)
	checkDue(now, true) // Only fingerprint can run independently.
	claim(plan, "early regular inspection", false)
	plan.IntelligenceProbeOnly, plan.IntelligenceProbesDue = true, true
	claim(plan, "first", true)
	claim(plan, "concurrent", false)
	record("fingerprint")
	require.NoError(t, plans.ReleaseExecution(ctx, plan.ID, "plan", "first"))
	checkDue(now, false)
	setSteps(fingerprint)
	checkDue(now, true) // Capability is still due.
	plan.IntelligenceProbeOnly, plan.IntelligenceProbesDue = true, true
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
	checkDue(now.Add(12*time.Hour), false) // Fingerprint is inline even after its interval expires.
	checkDue(now.Add(24*time.Hour), true)
	plan = edited
	setSteps(fingerprint, capability)
	checkDue(now.Add(24*time.Hour), false)
	setSteps()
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
