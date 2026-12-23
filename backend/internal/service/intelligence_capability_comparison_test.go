//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/stretchr/testify/require"
)

func TestIntelligenceCapabilityComparisonScope(t *testing.T) {
	plan := &ScheduledTestPlan{ID: 1, ModelID: "alias", ReasoningEffort: "high",
		Protection: ScheduledTestProtectionConfig{Intelligence: &IntelligencePolicy{Version: "v1"}}}
	account := func(id int64, target string) *Account {
		return &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, ChannelTagID: &id,
			Credentials: map[string]any{"model_mapping": map[string]any{"alias": target, "other": target}}}
	}
	a, b := account(1, "gpt-5.4"), account(2, "gpt-5.4")
	first := newCapabilitySample("round", "workflow", plan, a, "alias")
	second := newCapabilitySample("round", "workflow", plan, b, "alias")
	require.NotNil(t, first)
	require.Equal(t, first.ID, second.ID)
	require.Equal(t, first.seed, second.seed)
	require.NotEqual(t, first.ChannelTagID, second.ChannelTagID)
	*b.ChannelTagID = 50
	require.EqualValues(t, 2, second.ChannelTagID)
	require.Nil(t, newCapabilitySample("", "workflow", plan, a, "alias"))
	require.Nil(t, newCapabilitySample("round", "workflow", plan, a, "unsupported"))

	chat := account(3, "gpt-5.4")
	chat.Extra = map[string]any{openai_compat.ExtraKeyResponsesSupported: false}
	low := *plan
	low.ReasoningEffort = "low"
	for _, sample := range []*capabilitySample{
		newCapabilitySample("next", "workflow", plan, a, "alias"),
		newCapabilitySample("round", "independent", plan, a, "alias"),
		newCapabilitySample("round", "workflow", plan, chat, "alias"),
		newCapabilitySample("round", "workflow", plan, a, "other"),
		newCapabilitySample("round", "workflow", plan, account(4, "gpt-5.3"), "alias"),
		newCapabilitySample("round", "workflow", &low, a, "alias"),
	} {
		require.NotNil(t, sample)
		require.NotEqual(t, first.ID, sample.ID)
		require.NotEqual(t, first.seed, sample.seed)
	}
}

func TestIntelligenceCapabilityComparisonUsesGradedProtocol(t *testing.T) {
	plan := &ScheduledTestPlan{ID: 1, ModelID: "alias",
		Protection: ScheduledTestProtectionConfig{Intelligence: &IntelligencePolicy{Version: "v1"}}}
	sample := func(platform, protocol string) *capabilitySample {
		t.Helper()
		account := &Account{Platform: platform, Type: AccountTypeAPIKey, Credentials: map[string]any{
			"api_protocol": protocol, "model_mapping": map[string]any{"alias": "deepseek-v4-flash"},
		}}
		s := newCapabilitySample("round", "workflow", plan, account, plan.ModelID)
		require.NotNil(t, s)
		return s
	}
	for _, platform := range []string{PlatformDeepseek, PlatformOllamaCloud} {
		adaptive := sample(platform, APIProtocolAdaptive)
		chat := sample(platform, APIProtocolChatCompletions)
		require.Equal(t, chat.ID, adaptive.ID)
		require.Equal(t, chat.seed, adaptive.seed)
		require.NotEqual(t, chat.ID, sample(platform, APIProtocolAnthropic).ID)
	}
	for _, platform := range []string{PlatformOpenCodeGo, PlatformCommandCode} {
		chat := sample(platform, APIProtocolChatCompletions)
		anthropic := sample(platform, APIProtocolAnthropic)
		require.NotEqual(t, chat.ID, anthropic.ID)
		// The provider catalog chooses a different route from the static rules.
		ctx := context.WithValue(context.Background(), capabilitySampleKey{}, chat)
		for _, changed := range []bool{false, true} {
			n := 0
			record := runIntelligenceProbe(ctx, plan.ModelID, "capability", func(_ context.Context, prompt, _ string, _ int) *ScheduledTestResult {
				n++
				protocol := APIProtocolAnthropic
				if changed && n == 2 {
					protocol = APIProtocolChatCompletions
				}
				return &ScheduledTestResult{Status: "success", upstreamProtocol: protocol, ResponseText: answerWorkflowCapability(t, prompt)}
			})
			require.Equal(t, 3, n)
			require.Equal(t, "pass", record.Status)
			var detail capabilityProbeDetail
			require.NoError(t, json.Unmarshal(record.Detail, &detail))
			if changed {
				require.Nil(t, detail.Comparison)
			} else {
				require.NotNil(t, detail.Comparison)
				require.Equal(t, anthropic.ID, detail.Comparison.ID)
				require.Equal(t, anthropic.seed, chat.seed)
			}
			require.Equal(t, APIProtocolChatCompletions, chat.Protocol)
		}
	}
}

func TestIntelligenceCapabilityComparisonPreservesWorkflow(t *testing.T) {
	plan := &ScheduledTestPlan{ID: 1, ModelID: "gpt-5.4", Protection: ScheduledTestProtectionConfig{
		Intelligence: &IntelligencePolicy{Version: "v1", AutoIsolate: true, Questions: []IntelligenceQuestion{
			{ID: "capability", Kind: "capability", Enabled: true},
		}},
	}}
	runner := &ScheduledTestRunnerService{automaticRetryBaseDelay: time.Nanosecond}
	var original []string
	for i, tc := range []struct {
		mode, verdict string
		calls         int
	}{
		{"all_wrong", "confirmed", 3}, {"passing", "pass", 3}, {"retry", "pass", 4},
		{"deferred", "unknown", 1}, {"request_error", "unknown", 4}, {"changed_mapping", "confirmed", 3},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			a := &Account{ID: int64(i + 1), Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
			sample := newCapabilitySample("round", "workflow", plan, a, plan.ModelID)
			require.NotNil(t, sample)
			ctx := context.WithValue(context.Background(), capabilitySampleKey{}, sample)
			var prompts []string
			result := runner.runIntelligence(ctx, plan, &ScheduledTestResult{AccountID: &a.ID}, "",
				func(_ context.Context, prompt, kind string, _ int) *ScheduledTestResult {
					require.Equal(t, "capability", kind)
					prompts = append(prompts, prompt)
					r := &ScheduledTestResult{Status: "success", UpstreamModel: plan.ModelID, ResponseText: "incorrect"}
					switch tc.mode {
					case "deferred":
						r.Status = "failed"
						r.ExecutionInfo = &ScheduledTestExecutionInfo{FailureKind: "quality_deferred"}
					case "request_error":
						r.Status = "failed"
					case "retry", "passing":
						r.ResponseText = answerWorkflowCapability(t, prompt)
						if tc.mode == "retry" && len(prompts) == 1 {
							r.Status = "failed"
						}
					case "changed_mapping":
						r.UpstreamModel = "different"
					}
					return r
				})
			require.Len(t, prompts, tc.calls)
			if i == 0 {
				original = prompts
			}
			if tc.mode == "retry" {
				require.Equal(t, original[0], prompts[0])
				prompts = prompts[1:]
			}
			if len(prompts) == 3 {
				require.Equal(t, original, prompts)
			}
			ev := result.ExecutionInfo.Intelligence
			require.Equal(t, tc.verdict, ev.FinalVerdict(""))
			require.Len(t, ev.Probes, 1)
			var detail capabilityProbeDetail
			require.NoError(t, json.Unmarshal(ev.Probes[0].Detail, &detail))
			if tc.mode == "changed_mapping" {
				require.Nil(t, detail.Comparison)
			} else {
				require.NotNil(t, detail.Comparison)
				require.Equal(t, sample.ID, detail.Comparison.ID)
			}
			require.Equal(t, tc.mode == "request_error", detail.ExecutionFailed)
			require.Equal(t, tc.mode == "deferred", detail.Deferred)
			if tc.verdict != "unknown" {
				require.Len(t, detail.Answers, 3)
			}
			public, err := json.Marshal(ev)
			require.NoError(t, err)
			require.NotContains(t, string(public), sample.ID)
			require.NotContains(t, string(public), original[0])
		})
	}
}
