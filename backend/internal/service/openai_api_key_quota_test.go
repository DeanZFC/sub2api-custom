//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/stretchr/testify/require"
)

func relayedCodexQuotaHeaders() http.Header {
	h := make(http.Header)
	h.Set("x-codex-primary-used-percent", "100")
	h.Set("x-codex-primary-window-minutes", "10080")
	h.Set("x-codex-primary-reset-after-seconds", "604800")
	return h
}

func TestOpenAIAPIKey429Fallback(t *testing.T) {
	const resetBody = `{"error":{"type":"usage_limit_reached","plan_type":"pro","resets_at":4102444800}}`
	for _, tc := range []struct {
		name        string
		body        string
		headers     http.Header
		settings    string
		credentials map[string]any
		wantSeconds int
	}{
		{name: "weekly window", headers: relayedCodexQuotaHeaders(), wantSeconds: 5},
		{name: "absolute reset", body: resetBody, wantSeconds: 5},
		{name: "relative reset", body: `{"error":{"type":"rate_limit_exceeded","resets_in_seconds":18000}}`, wantSeconds: 5},
		{name: "relayed OpenCode", body: `{"error":{"type":"GoUsageLimitError","message":"5-hour usage limit reached. Resets in 4hr 59min."}}`, wantSeconds: 5},
		{name: "configured", body: resetBody, settings: `{"enabled":true,"cooldown_seconds":12}`, wantSeconds: 12},
		{name: "disabled", headers: relayedCodexQuotaHeaders(), settings: `{"enabled":false,"cooldown_seconds":12}`},
		{name: "pool", headers: relayedCodexQuotaHeaders(), credentials: map[string]any{"pool_mode": true}},
		{name: "custom exclusions", body: resetBody, credentials: map[string]any{"custom_error_codes_enabled": true, "custom_error_codes": []any{float64(503)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := &Account{ID: 123, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: tc.credentials}
			repo := &openAIAccountTestRepo{}
			blocker := &runtimeBlockRecorder{}
			svc := NewRateLimitService(repo, nil, nil, nil, nil)
			svc.SetAccountRuntimeBlocker(blocker)
			if tc.settings != "" {
				settings := newMockSettingRepo()
				settings.data[SettingKeyRateLimit429CooldownSettings] = tc.settings
				svc.SetSettingService(NewSettingService(settings, &config.Config{}))
			}
			start := time.Now()
			require.False(t, svc.HandleUpstreamError(context.Background(), account, http.StatusTooManyRequests, tc.headers, []byte(tc.body)))
			require.Empty(t, repo.updatedExtra)
			require.Empty(t, repo.bulkUpdatedIDs)
			if tc.wantSeconds == 0 {
				require.Nil(t, repo.rateLimitedAt)
				require.Empty(t, blocker.accounts)
				return
			}
			duration := time.Duration(tc.wantSeconds) * time.Second
			require.Equal(t, account.ID, repo.rateLimitedID)
			require.NotNil(t, repo.rateLimitedAt)
			require.WithinRange(t, *repo.rateLimitedAt, start.Add(duration), time.Now().Add(duration))
			require.Equal(t, []time.Time{*repo.rateLimitedAt}, blocker.until)
			require.Equal(t, []string{"429_fallback"}, blocker.reasons)
		})
	}
}

func TestOpenAIAPIKey429ManualProbePreservesAccountState(t *testing.T) {
	for _, tc := range []struct {
		name, mode, path string
		extra            map[string]any
	}{
		{"responses", "", "/v1/responses", nil},
		{"chat", "", "/v1/chat/completions", map[string]any{openai_compat.ExtraKeyResponsesSupported: false}},
		{"compact", AccountTestModeCompact, "/v1/responses", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestContext()
			resp := newJSONResponse(http.StatusTooManyRequests, `{"error":{"type":"usage_limit_reached","resets_at":4102444800}}`)
			resp.Header = relayedCodexQuotaHeaders()
			upstream := &queuedHTTPUpstream{responses: []*http.Response{resp}}
			repo := &openAIAccountTestRepo{}
			svc := &AccountTestService{accountRepo: repo, httpUpstream: upstream, cfg: &config.Config{}}
			account := &Account{ID: 34, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusError, ErrorMessage: "prior error",
				Credentials: map[string]any{"api_key": "test-key", "base_url": "https://example.com/v1"}, Extra: tc.extra}
			require.ErrorContains(t, svc.testOpenAIAccountConnection(c, account, "gpt-5.4", "", tc.mode), "429")
			require.Len(t, upstream.requests, 1)
			require.Equal(t, tc.path, upstream.requests[0].URL.Path)
			require.Zero(t, repo.rateLimitedID)
			require.Zero(t, repo.clearedErrorID)
			require.Nil(t, account.RateLimitResetAt)
			require.Equal(t, StatusError, account.Status)
			require.Equal(t, "prior error", account.ErrorMessage)
			require.NotContains(t, repo.updatedExtra, "codex_usage_updated_at")
			if tc.mode == AccountTestModeCompact {
				require.Equal(t, http.StatusTooManyRequests, repo.updatedExtra["openai_compact_last_status"])
			}
		})
	}
}

func TestOpenAIAPIKeySuccessIgnoresRelayedQuota(t *testing.T) {
	for _, endpoint := range []string{"responses", "alpha/search"} {
		t.Run(endpoint, func(t *testing.T) {
			resp := newJSONResponse(http.StatusOK, `{"output":[],"usage":{"input_tokens":1,"output_tokens":1}}`)
			resp.Header = relayedCodexQuotaHeaders()
			resp.Header.Set("Content-Type", "application/json")
			svc := newOpenAIRejectedFieldTestService(&httpUpstreamRecorder{resp: resp})
			svc.accountRepo = &snapshotUpdateAccountRepo{}
			svc.codexSnapshotThrottle = newAccountWriteThrottle(time.Hour)
			account := newOpenAIRejectedFieldTestAccount()
			account.Extra["openai_passthrough"] = true
			body := []byte(`{"model":"gpt-5.4","input":"hello","stream":false}`)
			if endpoint == "alpha/search" {
				body = []byte(`{"model":"gpt-5.4","commands":{"search_query":[{"q":"news"}]}}`)
			}
			c := newOpenAIRejectedFieldTestContext(body)
			c.Request.URL.Path = "/v1/" + endpoint
			var result *OpenAIForwardResult
			var err error
			if endpoint == "alpha/search" {
				result, err = svc.ForwardAlphaSearch(context.Background(), c, account, body)
			} else {
				result, err = svc.Forward(context.Background(), c, account, body)
			}
			require.NoError(t, err)
			require.NotNil(t, result)
			// The throttle is claimed synchronously before a snapshot write is scheduled.
			require.True(t, svc.codexSnapshotThrottle.Allow(account.ID, time.Now()))
		})
	}
}
