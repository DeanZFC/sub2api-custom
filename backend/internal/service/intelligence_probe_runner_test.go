package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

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
