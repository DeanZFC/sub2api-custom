package service

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestIntelligencePlatformCatalog(t *testing.T) {
	for _, platform := range domain.ConcretePlatformIDs() {
		t.Run(platform, func(t *testing.T) {
			group := &Group{ID: 1, Platform: platform, Status: StatusActive}
			account := Account{Platform: platform, Status: StatusActive, Type: AccountTypeAPIKey, Schedulable: true}
			if platform == PlatformOllamaCloud {
				account.Extra = map[string]any{"allowed_models": []any{"custom-text"}}
			}
			models := IntelligenceModelCandidates(group, []Account{account})
			if platform == PlatformTypeSafe {
				require.Empty(t, models)
				require.False(t, account.IntelligenceMonitoringEligible(time.Now()))
				return
			}
			require.NotEmpty(t, models)
			for _, model := range models {
				require.True(t, account.SupportsIntelligenceModel(model), model)
			}
			if domain.IsCNProviderPlatform(platform) || platform == PlatformCline || platform == PlatformCommandCode {
				require.NotContains(t, models, "claude-sonnet-4-6")
			}
			if platform == PlatformOllamaCloud {
				require.Equal(t, []string{"custom-text"}, models)
			}
		})
	}
	for _, platform := range []string{PlatformComposite, "unknown", ""} {
		require.False(t, SupportsIntelligenceMonitoring(platform))
	}
}

func TestIntelligenceModelCandidatesMatchResolvedAliases(t *testing.T) {
	group := &Group{ID: 3, Platform: PlatformGemini, Status: StatusActive,
		ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"public-1", "public-2", "no-match", "media-*", "gemini-2.5-flash-image"}}}
	account := Account{ID: 1, Platform: PlatformGemini, Type: AccountTypeAPIKey, Status: StatusQualityPaused, Schedulable: true,
		Credentials: map[string]any{"model_mapping": map[string]any{
			"public-*": "gemini-2.5-flash", "media-1": "google/gemini-3-pro-image", "media-2": "xai/grok-imagine-video",
			"gemini-2.5-flash-image": "gemini-2.5-flash", "hidden": "gemini-2.5-flash",
		}}}
	models := IntelligenceModelCandidates(group, []Account{account})
	require.Equal(t, []string{"public-1", "public-2"}, models)
	require.Equal(t, []string{"public-1", "public-2", "no-match"}, IntelligenceModelCandidates(group, nil))
	group.ModelAllowlist = GroupModelAllowlist{}
	account.Credentials = nil
	account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{
		Models: map[string]UpstreamModelMetadata{"gemini-new": {}, "gemini-new-image": {}},
	})
	models = IntelligenceModelCandidates(group, []Account{account})
	require.Contains(t, models, "gemini-new")
	require.NotContains(t, models, "gemini-new-image")
	require.NotContains(t, models, "gemini-2.5-flash-image")
}

func TestIntelligenceScopeNativeGroupMembership(t *testing.T) {
	first := &Group{ID: 1, Status: StatusActive, Platform: PlatformGemini}
	second := &Group{ID: 2, Status: StatusActive, Platform: PlatformGemini}
	newAccount := func(id int64, platform string, groups ...*Group) Account {
		return Account{ID: id, Platform: platform, Type: AccountTypeAPIKey, Status: StatusActive,
			Schedulable: true, Groups: groups, Credentials: map[string]any{"model_mapping": map[string]any{"demo": "gemini-2.5-flash"}}}
	}
	shared := newAccount(1, PlatformGemini, first, second)
	mixed := newAccount(2, PlatformAntigravity, first)
	mixed.Extra = map[string]any{"mixed_scheduling": true}
	mixed.Status = StatusQualityPaused
	synthetic := newAccount(3, PlatformGemini, first)
	synthetic.Extra = map[string]any{"synthetic_ui_test": true}
	disabled := newAccount(4, PlatformGemini, first)
	disabled.Schedulable = false
	expired := newAccount(5, PlatformGemini, first)
	past := time.Now().Add(-time.Hour)
	expired.AutoPauseOnExpired, expired.ExpiresAt = true, &past
	load := func(int64) ([]Account, error) {
		return []Account{shared, mixed, synthetic, disabled, expired,
			newAccount(6, PlatformOpenAI, first), newAccount(7, PlatformAntigravity, second),
			newAccount(8, PlatformGemini, second)}, nil
	}
	scope, err := BuildIntelligenceScope([]int64{1, 2}, []string{"demo", "other"}, []int64{8}, load)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2}, scope.AccountIDs)
	require.Equal(t, map[int64]int{1: 2, 2: 1}, scope.GroupCounts)
	require.Equal(t, 2, scope.Targets)
	require.Equal(t, []string{}, scope.ReasoningEfforts)
}

func TestIntelligenceTextOnlyModels(t *testing.T) {
	for _, model := range []string{"", "*", "models/gemini-3-flash-image-preview", "xai/grok-video-1.5",
		"google/imagen-4", "veo-3", "cogview-3", "tts-1", "text-embedding-3-small", "whisper-1", "grok-realtime"} {
		require.False(t, IsIntelligenceTextModel(model), model)
	}
	for _, model := range []string{"deepseek-v4-flash-vision-exp", "anthropic/claude-sonnet-4-6", "models/gemini-2.5-flash", "gpt-6.3-astra"} {
		require.True(t, IsIntelligenceTextModel(model), model)
	}
}
