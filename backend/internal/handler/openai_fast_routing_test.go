//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Use the real handler, scheduler and wire conversion. The paid account has
// higher scheduling priority so a missing tier in the context is observable.
func TestOpenAIFastRoutingHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const (
		standard = `{"model":"gpt-5.4","input":"hi"}`
		fast     = `{"model":"gpt-5.4","input":"hi","service_tier":"fast"}`
		chat     = `{"model":"gpt-5.4","messages":[{"role":"user","content":"hi"}],"service_tier":"priority"}`
		messages = `{"model":"gpt-5.4","messages":[{"role":"user","content":"hi"}],"max_tokens":32}`
	)
	for _, tc := range []struct {
		name, path, body, policy  string
		beta                      string
		force, paidOnly, failover bool
		ids                       []int64
		tiers                     []string
	}{
		{name: "normal request unaffected", path: "/v1/responses", body: standard, policy: service.OpenAIFastRoutingFreeOnly, ids: []int64{1}, tiers: []string{""}},
		{name: "only free when forced", path: "/v1/responses", body: standard, force: true, policy: service.OpenAIFastRoutingFreeOnly, ids: []int64{2}, tiers: []string{"priority"}},
		{name: "legacy behavior", path: "/v1/responses", body: fast, ids: []int64{1}, tiers: []string{"priority"}},
		{name: "failover downgrades only paid attempt", path: "/v1/responses", body: fast, policy: service.OpenAIFastRoutingPreferFree, failover: true, ids: []int64{2, 1}, tiers: []string{"priority", ""}},
		{name: "no eligible account", path: "/v1/responses", body: fast, policy: service.OpenAIFastRoutingFreeOnly, paidOnly: true},
		{name: "chat", path: "/v1/chat/completions", body: chat, policy: service.OpenAIFastRoutingFreeOnly, ids: []int64{2}, tiers: []string{"priority"}},
		{name: "messages beta", path: "/v1/messages", body: messages, beta: "other-beta, " + claude.BetaFastMode, policy: service.OpenAIFastRoutingPreferFree, ids: []int64{2}, tiers: []string{"priority"}},
		{name: "messages ordinary", path: "/v1/messages", body: messages, beta: "other-beta", policy: service.OpenAIFastRoutingFreeOnly, ids: []int64{1}, tiers: []string{""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := preContentAccounts(2)
			for i := range accounts {
				accounts[i].ID = int64(i + 1)
				accounts[i].Type = service.AccountTypeOAuth
				accounts[i].Concurrency = 0
				accounts[i].Credentials = map[string]any{"access_token": "token"}
			}
			accounts[1].Extra = map[string]any{service.OpenAIFreeFastCostEnabledKey: !tc.paidOnly}
			answers := []*http.Response{preContentSSEResponse(io.NopCloser(strings.NewReader(preContentHandlerSuccess)))}
			if tc.failover {
				answers = append([]*http.Response{astra403()}, answers...)
			}
			upstream := newAstraProCapturedUpstream(answers...)
			repo := openAIImagesSizeRoutingAccountRepo{openAIImagesFailoverAccountRepo{accounts: accounts}}
			h := newOpenAIResponsesFailoverTestHandler(t, upstream, repo)
			c, rec := newAstraProFailoverContext(t, tc.body)
			key := c.MustGet(string(middleware.ContextKeyAPIKey)).(*service.APIKey)
			group := key.Group
			group.Status, group.Hydrated = service.StatusActive, true
			group.AllowMessagesDispatch = true
			group.FreeOpenAIFast, group.ForceOpenAIFast, group.OpenAIFastRoutingPolicy = true, tc.force, tc.policy
			c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.Group, group))
			c.Request.URL.Path = tc.path
			switch tc.path {
			case "/v1/chat/completions":
				h.ChatCompletions(c)
			case "/v1/messages":
				c.Request.Header.Set("anthropic-beta", tc.beta)
				h.Messages(c)
			default:
				h.Responses(c)
			}
			_, ids, bodies := upstream.snapshot()
			require.Equal(t, tc.ids, ids, rec.Body.String())
			if tc.paidOnly {
				require.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
				return
			}
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			for i, body := range bodies {
				tier := gjson.GetBytes(body, "service_tier")
				require.Equal(t, tc.tiers[i] != "", tier.Exists())
				require.Equal(t, tc.tiers[i], tier.String())
			}
		})
	}
}

func TestOpenAIFastRoutingWebSocket(t *testing.T) {
	const fast = `{"type":"response.create","model":"gpt-5.6-sol","service_tier":"fast"}`
	t.Run("strict first frame skips paid account before connecting", func(t *testing.T) {
		repo := newWSGroupPricingAPIKeyRepoStub(1)
		repo.group.FreeOpenAIFast = true
		repo.group.OpenAIFastRoutingPolicy = service.OpenAIFastRoutingFreeOnly
		runOpenAIResponsesWebSocketUsageLogCase(t, openAIResponsesWSUsageLogCase{
			firstPayload:  fast,
			apiKeyService: newWSGroupPricingAPIKeyService(repo), apiKeyCredential: wsGroupPricingKey,
			firstFrameCloseExpected: true, closeStatus: coderws.StatusTryAgainLater, closeReason: "no available account",
		})
	})
	for _, mode := range []string{service.OpenAIWSIngressModeCtxPool, service.OpenAIWSIngressModePassthrough} {
		t.Run(mode+"/paid account downgrades later Fast request", func(t *testing.T) {
			repo := newWSGroupPricingAPIKeyRepoStub(1)
			repo.group.FreeOpenAIFast = true
			repo.group.OpenAIFastRoutingPolicy = service.OpenAIFastRoutingPreferFree
			got := runOpenAIResponsesWebSocketUsageLogCase(t, openAIResponsesWSUsageLogCase{
				firstPayload: wsGroupPricingFirst, secondPayload: fast, ingressMode: mode,
				apiKeyService: newWSGroupPricingAPIKeyService(repo), apiKeyCredential: wsGroupPricingKey,
			})
			require.Len(t, got.upstreamPayloads, 2)
			for _, body := range got.upstreamPayloads {
				require.False(t, gjson.GetBytes(body, "service_tier").Exists())
			}
		})
	}
}

func TestOpenAIWSReconnectOnlyOnEffectiveFastRoutingChanges(t *testing.T) {
	before := service.Group{ID: 1, Platform: service.PlatformOpenAI, FreeOpenAIFast: true}
	after := before
	after.OpenAIFastRoutingPolicy = service.OpenAIFastRoutingPreserve
	require.True(t, sameOpenAIWSConnectionPolicy(&before, &after))
	after.OpenAIFastRoutingPolicy = service.OpenAIFastRoutingFreeOnly
	require.False(t, sameOpenAIWSConnectionPolicy(&before, &after))
	before.OpenAIFastRoutingPolicy = service.OpenAIFastRoutingPreferFree
	require.False(t, sameOpenAIWSConnectionPolicy(&before, &after))
	before = after
	after.FreeOpenAIFast = false
	require.False(t, sameOpenAIWSConnectionPolicy(&before, &after))
	before.FreeOpenAIFast = false
	after.OpenAIFastRoutingPolicy = service.OpenAIFastRoutingPreferFree
	require.True(t, sameOpenAIWSConnectionPolicy(&before, &after))
}
