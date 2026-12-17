//go:build unit

package service

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func intelligenceProbeContext() context.Context {
	plan := &ScheduledTestPlan{Protection: ScheduledTestProtectionConfig{Intelligence: &IntelligencePolicy{ModelDefaultEffort: true}}}
	return withAccountTestMaxOutputTokens(context.WithValue(context.Background(), scheduledTestPlanContextKey{}, plan), 4321)
}

func TestAccountTestIntelligenceNativeProtocols(t *testing.T) {
	type wire struct {
		path, tokenField, promptField, answer string
	}
	chat := wire{"/chat/completions", "max_tokens", "messages.0.content", `{"choices":[{"message":{"content":"21"},"finish_reason":"stop"}]}`}
	anthropic := wire{"/messages", "max_tokens", "messages.0.content.0.text", `{"content":[{"type":"text","text":"21"}],"stop_reason":"end_turn"}`}
	officialAnthropic := anthropic
	officialAnthropic.promptField = "messages.0.content"
	responses := wire{"/responses", "max_output_tokens", "input.0.content.0.text", `{"status":"completed","output":[{"content":[{"type":"output_text","text":"21"}]}]}`}
	gemini := wire{":streamGenerateContent", "generationConfig.maxOutputTokens", "contents.0.parts.0.text", `data:{"response":{"candidates":[{"content":{"parts":[{"thought":true,"text":"99"},{"text":"21"}]},"finishReason":"STOP"}]}}`}
	for _, tc := range []struct {
		platform, protocol, target string
		want                       wire
	}{
		{PlatformAnthropic, "", "claude-sonnet-4-6", officialAnthropic},
		{PlatformGemini, "", "gemini-2.5-flash", gemini},
		{PlatformAntigravity, "", "gemini-2.5-flash", gemini},
		{PlatformGrok, "", "grok-4.3", responses},
		{PlatformDeepseek, APIProtocolAdaptive, "deepseek-chat", chat},
		{PlatformKimi, APIProtocolResponses, "k3-256k", responses},
		{PlatformMiniMax, APIProtocolAnthropic, "minimax-m3", anthropic},
		{PlatformZhipu, APIProtocolAdaptive, "glm-4.7", chat},
		{PlatformOpenCodeGo, APIProtocolAdaptive, "muse-spark-1.3-contributior-free", responses},
		{PlatformOpenCodeGo, APIProtocolAdaptive, "minimax-m3", anthropic},
		{PlatformCommandCode, APIProtocolChatCompletions, "deepseek-v4-flash", chat},
		{PlatformCline, "", "anthropic/claude-sonnet-4-6", chat},
		{PlatformOllamaCloud, APIProtocolAdaptive, "qwen3", chat},
	} {
		t.Run(tc.platform+"/"+tc.target, func(t *testing.T) {
			a := &Account{
				ID: 7, Platform: tc.platform, Type: AccountTypeAPIKey,
				Status: StatusActive, Schedulable: true, Concurrency: 1,
				Credentials: map[string]any{
					"api_key": "test", "api_protocol": tc.protocol,
					"model_mapping": map[string]any{"public-*": tc.target, tc.target: "wrong-second-mapping"},
				},
			}
			if tc.platform == PlatformAntigravity {
				a.Credentials["base_url"] = "https://example.com"
			}
			svc, up := adaptiveCNAccountTestService(a, newJSONResponse(http.StatusOK, tc.want.answer))
			result, err := svc.RunTestBackgroundWithPrompt(intelligenceProbeContext(), a.ID, "public-alias", "Return 21")
			require.NoError(t, err)
			require.Equal(t, "success", result.Status, result.ErrorMessage)
			require.Equal(t, "21", result.ResponseText)
			require.Len(t, up.requests, 1)
			require.Len(t, result.ExecutionInfo.Attempts, 1)
			require.Equal(t, http.StatusOK, result.ExecutionInfo.Attempts[0].HTTPStatus)
			require.Equal(t, tc.target, result.ExecutionInfo.Attempts[0].UpstreamModel)
			require.True(t, strings.HasSuffix(up.lastReq.URL.Path, tc.want.path), up.lastReq.URL.Path)
			if tc.want == gemini {
				require.Contains(t, up.lastReq.URL.Path, "/"+tc.target+":")
				if tc.platform == PlatformAntigravity {
					require.Contains(t, up.lastReq.URL.Path, "/antigravity/")
				}
			} else {
				require.Equal(t, tc.target, gjson.GetBytes(up.lastBody, "model").String())
			}
			require.Equal(t, "Return 21", gjson.GetBytes(up.lastBody, tc.want.promptField).String())
			require.EqualValues(t, 4321, gjson.GetBytes(up.lastBody, tc.want.tokenField).Int())
		})
	}
}

func TestAccountTestIntelligenceIgnoresPartialGeminiAnswers(t *testing.T) {
	for _, body := range []string{
		`data: {"candidates":[{"content":{"parts":[{"text":"2"}]}}]}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"2"}]},"finishReason":"SAFETY"}]}`,
	} {
		c, _ := newTestContext()
		c.Request = c.Request.WithContext(intelligenceProbeContext())
		require.Error(t, (&AccountTestService{}).processGeminiStream(c, strings.NewReader(body)))
	}
	text, _, err := extractAntigravityTestContent([]byte(`{"response":{"candidates":[{"content":{"parts":[{"thought":true,"text":"99"},{"text":"21"}]},"finishReason":"STOP"}]}}`))
	require.NoError(t, err)
	require.Equal(t, "21", text)
}

func TestAccountTestIntelligenceDoesNotSuspendGrokOnError(t *testing.T) {
	a := &Account{ID: 7, Platform: PlatformGrok, Type: AccountTypeAPIKey}
	repo := &grokQuotaAccountRepo{mockAccountRepoForPlatform: &mockAccountRepoForPlatform{
		accountsByID: map[int64]*Account{a.ID: a},
	}}
	svc := &AccountTestService{accountRepo: repo}
	svc.observeGrokTestResponse(intelligenceProbeContext(), a, newJSONResponse(http.StatusForbidden, `{"error":{"message":"subscription required"}}`))
	require.Zero(t, repo.tempUnschedCalls)
	require.Zero(t, repo.rateLimitedCalls)
}

func TestAccountTestIntelligenceAntigravityOAuth(t *testing.T) {
	a := &Account{
		ID: 7, Platform: PlatformAntigravity, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{
			"access_token": "test", "project_id": "test-project",
			"model_mapping": map[string]any{"public-model": "gemini-3.8-flash-high"},
		},
	}
	answer := `data: {"response":{"candidates":[{"content":{"parts":[{"thought":true,"text":"99"},{"text":"21"}]},"finishReason":"STOP"}]}}`
	svc, up := adaptiveCNAccountTestService(a, newJSONResponse(http.StatusOK, answer))
	svc.antigravityGatewayService = &AntigravityGatewayService{
		tokenProvider: NewAntigravityTokenProvider(svc.accountRepo, nil, nil), httpUpstream: up,
	}
	result, err := svc.RunTestBackgroundWithPrompt(withAccountTestMaxOutputTokens(intelligenceProbeContext(), 0), a.ID, "public-model", "Return 21")
	require.NoError(t, err)
	require.Equal(t, "success", result.Status, result.ErrorMessage)
	require.Equal(t, "21", result.ResponseText)
	require.Len(t, up.requests, 1)
	require.Len(t, result.ExecutionInfo.Attempts, 1)
	require.Equal(t, "gemini-3.8-flash-high", result.ExecutionInfo.Attempts[0].UpstreamModel)
	require.Equal(t, "Return 21", gjson.GetBytes(up.lastBody, "request.contents.0.parts.0.text").String())
	require.EqualValues(t, scheduledTestCustomPromptMaxOutputTokens, gjson.GetBytes(up.lastBody, "request.generationConfig.maxOutputTokens").Int())
}

func TestAccountTestIntelligenceBedrockRejectsTruncation(t *testing.T) {
	a := &Account{
		ID: 7, Platform: PlatformAnthropic, Type: AccountTypeBedrock, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"api_key": "test", "auth_mode": "apikey"},
	}
	answer := `{"content":[{"type":"text","text":"2"}],"stop_reason":"max_tokens"}`
	svc, up := adaptiveCNAccountTestService(a, newJSONResponse(http.StatusOK, answer))
	result, err := svc.RunTestBackgroundWithPrompt(intelligenceProbeContext(), a.ID, "claude-sonnet-4-6", "Return 21")
	require.NoError(t, err)
	require.Equal(t, "failed", result.Status)
	require.Contains(t, result.ErrorMessage, "truncated")
	require.Len(t, up.requests, 1)
	require.Contains(t, up.lastReq.URL.Path, "anthropic.claude-sonnet-4-6")
}

func TestAccountTestIntelligenceRechecksGroupPlatform(t *testing.T) {
	a := &Account{
		ID: 7, Platform: PlatformAnthropic, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"access_token": "test", "model_mapping": map[string]any{"alias": "claude-sonnet-4-6"}},
		Groups:      []*Group{{ID: 1, Status: StatusActive, Platform: PlatformGemini}, {ID: 2, Status: StatusActive, Platform: PlatformAnthropic}},
	}
	svc, up := adaptiveCNAccountTestService(a, adaptiveCNAnthropicTestResponse())
	ctx := intelligenceProbeContext()
	plan := ctx.Value(scheduledTestPlanContextKey{}).(*ScheduledTestPlan)
	plan.GroupIDs = []int64{1}
	result, err := svc.RunTestBackgroundWithPrompt(ctx, a.ID, "alias", "Return 21")
	require.NoError(t, err)
	require.Equal(t, "failed", result.Status)
	require.Empty(t, up.requests)
	plan.GroupIDs = []int64{2}
	result, err = svc.RunTestBackgroundWithPrompt(ctx, a.ID, "alias", "Return 21")
	require.NoError(t, err)
	require.Equal(t, "success", result.Status, result.ErrorMessage)
	require.Equal(t, "claude-sonnet-4-6", gjson.GetBytes(up.lastBody, "model").String())
}
