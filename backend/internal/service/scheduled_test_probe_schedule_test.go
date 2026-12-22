package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type probeSchedulePlanRepo struct {
	timePeriodDeferredPlanRepo
	probeDue, retestDue                    bool
	claimed, automatic, released, advanced bool
}

func (r *probeSchedulePlanRepo) HasDueIntelligenceProbes(context.Context, int64, time.Time) (bool, error) {
	return r.probeDue, nil
}

func (r *probeSchedulePlanRepo) DueIntelligenceTargets(context.Context, int64, time.Time) ([]IntelligenceTarget, error) {
	if r.retestDue {
		return []IntelligenceTarget{{AccountID: 62, Model: "model"}}, nil
	}
	return nil, nil
}

func (r *probeSchedulePlanRepo) ClaimExecution(_ context.Context, plan *ScheduledTestPlan, _, _ string, automatic bool) (bool, error) {
	r.claimed, r.automatic = true, automatic
	// Only let independent probes run. Combined runs are checked at admission.
	return plan.IntelligenceProbeOnly, nil
}

func (r *probeSchedulePlanRepo) RenewExecution(context.Context, int64, string, string) (bool, error) {
	return true, nil
}

func (r *probeSchedulePlanRepo) ReleaseExecution(context.Context, int64, string, string) error {
	r.released = true
	return nil
}

func (r *probeSchedulePlanRepo) UpdateAfterRun(context.Context, *ScheduledTestPlan, time.Time, time.Time) error {
	r.advanced = true
	return nil
}

func TestScheduledTestIndependentProbeAdmission(t *testing.T) {
	now := time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	future, past := now.Add(time.Hour), now.Add(-time.Hour)
	outside := &ScheduledTestSchedule{Timezone: "UTC", Periods: []ScheduledTestSchedulePeriod{{Start: "08:00", End: "10:00", IntervalMinutes: 60}}}
	for _, tc := range []struct {
		name                string
		next                *time.Time
		schedule            *ScheduledTestSchedule
		probeDue, retestDue bool
		want                string
	}{
		{name: "before regular inspection", next: &future, probeDue: true, want: "probe"},
		{name: "no regular deadline", probeDue: true, want: "probe"},
		{name: "overdue outside regular window", next: &past, schedule: outside, probeDue: true, want: "probe"},
		{name: "retest outside regular window", next: &future, schedule: outside, probeDue: true, retestDue: true, want: "probe"},
		{name: "with eligible retest", next: &future, probeDue: true, retestDue: true, want: "retest"},
		{name: "with regular inspection", next: &past, probeDue: true, want: "regular"},
		{name: "stale discovery", next: &future, want: "skip"},
		{name: "deferred retest leaves future deadline intact", next: &future, schedule: outside, retestDue: true, want: "skip"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := &ScheduledTestPlan{ID: 42, Enabled: true, CronExpression: "0 * * * *", Schedule: tc.schedule, NextRunAt: tc.next,
				Protection: ScheduledTestProtectionConfig{Intelligence: &IntelligencePolicy{FingerprintProbeEnabled: true, FingerprintIntervalHours: 24}}}
			repo := &probeSchedulePlanRepo{timePeriodDeferredPlanRepo: timePeriodDeferredPlanRepo{plan: plan}, probeDue: tc.probeDue, retestDue: tc.retestDue}
			runner := &ScheduledTestRunnerService{planRepo: repo}
			runner.runDuePlansAt(context.Background(), now)
			runner.activeRuns.Wait()
			require.Equal(t, tc.want != "skip", repo.claimed)
			require.Equal(t, tc.want != "skip", repo.automatic)
			require.Equal(t, tc.want == "retest", plan.IntelligenceRetest)
			require.Equal(t, tc.want == "probe", plan.IntelligenceProbeOnly)
			require.Equal(t, tc.want == "probe", repo.released)
			require.False(t, repo.advanced)
			require.Zero(t, repo.next)
		})
	}
}
