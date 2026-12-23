package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestIntelligenceProbeReportingSnapshot(t *testing.T) {
	tag := int64(42)
	snapshot := snapshotIntelligenceProbe(&Account{ChannelTagID: &tag})
	tag = 73
	ctx := context.WithValue(context.Background(), intelligenceProbeSnapshotKey{}, snapshot)
	calls := 0
	run := func(context.Context, string, string, int) *ScheduledTestResult {
		calls++
		attempts := []ScheduledTestRequestAttempt{{HTTPStatus: 200}}
		if calls == 1 {
			attempts = append([]ScheduledTestRequestAttempt{
				{HTTPStatus: 502}, {FailureKind: "network"}, {HTTPStatus: 200, FailureKind: "output_limit"},
			}, attempts...)
		}
		return &ScheduledTestResult{Status: "success", ResponseText: "wrong",
			ExecutionInfo: &ScheduledTestExecutionInfo{Attempts: attempts}}
	}
	result := runIntelligenceProbe(ctx, "gpt-5.4", "capability", run)
	require.Equal(t, "fail", result.Status)
	require.NotNil(t, result.ProbeID)
	require.EqualValues(t, 42, *result.ChannelTagID)
	require.Equal(t, 6, result.RequestCount)
	require.Equal(t, 3, result.FailedRequestCount)
	raw, err := json.Marshal(result.IntelligenceProbeRecord)
	require.NoError(t, err)
	require.NotContains(t, string(raw), result.ProbeID.String())
	require.NotContains(t, string(raw), "channel_tag_id")
	require.NotContains(t, string(raw), "request_count")

	deferred := func(context.Context, string, string, int) *ScheduledTestResult {
		return &ScheduledTestResult{Status: "failed", ExecutionInfo: &ScheduledTestExecutionInfo{
			FailureKind: "quality_deferred", Attempts: []ScheduledTestRequestAttempt{{HTTPStatus: 503}},
		}}
	}
	retry := runIntelligenceProbe(ctx, "gpt-5.4", "fingerprint", deferred)
	require.NotNil(t, retry.ProbeID)
	require.NotEqual(t, *result.ProbeID, *retry.ProbeID)
	require.Equal(t, "unknown", retry.Status)
	require.Equal(t, 1, retry.RequestCount)
	require.Equal(t, 1, retry.FailedRequestCount)
	budget := runIntelligenceProbe(ctx, "gpt-5.4", "capability",
		func(context.Context, string, string, int) *ScheduledTestResult {
			return &ScheduledTestResult{Status: "failed", ExecutionInfo: &ScheduledTestExecutionInfo{FailureKind: "quality_deferred"}}
		})
	require.Equal(t, "unknown", budget.Status)
	require.Zero(t, budget.RequestCount)
	require.Zero(t, budget.FailedRequestCount)

	untagged := context.WithValue(context.Background(), intelligenceProbeSnapshotKey{}, snapshotIntelligenceProbe(&Account{}))
	noTag := runIntelligenceProbe(untagged, "gpt-5.4", "capability", run)
	require.NotNil(t, noTag.ProbeID)
	require.Nil(t, noTag.ChannelTagID)
	legacy := runIntelligenceProbe(context.Background(), "gpt-5.4", "capability", run)
	require.Nil(t, legacy.ProbeID)
	require.Nil(t, legacy.ChannelTagID)
}

func TestIntelligenceProbeSettingsAreIndependent(t *testing.T) {
	cfg := &IntelligencePolicy{FingerprintProbeEnabled: true, FingerprintIntervalHours: 24, CapabilityProbeEnabled: false, CapabilityIntervalHours: 168}
	fingerprintEnabled, fingerprintInterval := intelligenceProbeSettings(cfg, "fingerprint")
	capabilityEnabled, capabilityInterval := intelligenceProbeSettings(cfg, "capability")
	require.True(t, fingerprintEnabled)
	require.Equal(t, 24*time.Hour, fingerprintInterval)
	require.False(t, capabilityEnabled)
	require.Equal(t, 168*time.Hour, capabilityInterval)
	_, fingerprintDefault := intelligenceProbeSettings(&IntelligencePolicy{FingerprintProbeEnabled: true}, "fingerprint")
	_, capabilityDefault := intelligenceProbeSettings(&IntelligencePolicy{CapabilityProbeEnabled: true}, "capability")
	require.Equal(t, 24*time.Hour, fingerprintDefault)
	require.Equal(t, 168*time.Hour, capabilityDefault)
}

func TestIntelligenceWorkflowSuppressesOnlyMatchingIndependentProbes(t *testing.T) {
	fingerprint := IntelligenceQuestion{ID: "fingerprint", Kind: "fingerprint", Enabled: true}
	capability := IntelligenceQuestion{ID: "capability", Kind: "capability", Enabled: true}
	cfg := &IntelligencePolicy{FingerprintProbeEnabled: true, CapabilityProbeEnabled: true}
	check := func(wantFingerprint, wantCapability bool) {
		t.Helper()
		gotFingerprint, _ := intelligenceProbeSettings(cfg, "fingerprint")
		gotCapability, _ := intelligenceProbeSettings(cfg, "capability")
		require.Equal(t, wantFingerprint, gotFingerprint)
		require.Equal(t, wantCapability, gotCapability)
		require.Equal(t, wantFingerprint || wantCapability, policyHasIndependentProbes(cfg))
	}
	cfg.Questions = []IntelligenceQuestion{{ID: "candy", Kind: "number", Enabled: true}, fingerprint, capability}
	check(false, false)
	cfg.Questions = []IntelligenceQuestion{fingerprint}
	check(false, true)
	cfg.CapabilityProbeEnabled = false
	check(false, false)
	cfg.CapabilityProbeEnabled = true
	cfg.Questions = []IntelligenceQuestion{capability}
	check(true, false)
	cfg.Questions = nil
	check(true, true)
}

func TestIntelligenceProbeGroupRequiresPlanMembership(t *testing.T) {
	account := &Account{GroupIDs: []int64{11}}
	require.Equal(t, int64(11), intelligenceProbeGroupID(account, &ScheduledTestPlan{GroupIDs: []int64{11}}))
	require.Zero(t, intelligenceProbeGroupID(account, &ScheduledTestPlan{GroupIDs: []int64{22}}))
	require.Equal(t, int64(11), intelligenceProbeGroupID(account, &ScheduledTestPlan{GroupIDs: []int64{11, 22}}))
}

func TestIntelligenceProbeScoresAgainstMappedUpstreamModel(t *testing.T) {
	account := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"model_mapping": map[string]any{"public-alias": "gpt-6.2-astra"},
		},
	}
	require.Equal(t, "gpt-6.2-astra", account.intelligenceTargetModel("public-alias"))
	require.True(t, account.SupportsIntelligenceModel("public-alias"))
}
