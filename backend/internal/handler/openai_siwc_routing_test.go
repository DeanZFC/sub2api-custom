//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const siwcRoutingFields = `"model":"public-alias","input":"hello","tools":[{"type":"tool_search","execution":"server"}],"tool_choice":{"type":"tool_search"}`

func siwcRoutingAccounts(compatible bool) []service.Account {
	accounts := solToolsTestAccounts(true, false, true, true)
	accounts[0].Type = service.AccountTypeOAuth
	accounts[0].Credentials["access_token"] = "test"
	accounts[0].Credentials["oauth_client"] = "siwc"
	accounts[2].Credentials["model_mapping"] = map[string]any{"public-alias": "gpt-5.1"}
	if !compatible {
		accounts = accounts[:3]
	}
	return accounts
}

func TestSIWCRoutingHTTP(t *testing.T) {
	for _, tc := range []struct {
		name           string
		available      bool
		extra          string
		wantSelections int
	}{
		{"native", true, "", 2},
		{"unavailable", false, "", 2},
		{"malformed", true, `,"input":[{"type":"item_reference","id":"remote"}]`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := newAstraProCapturedUpstream(&http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(solToolsTestResponse))})
			h, repo := newSolToolsFailoverHandler(t, siwcRoutingAccounts(tc.available), upstream)
			request := "{" + siwcRoutingFields + tc.extra + "}"
			c, rec := newAstraProFailoverContext(t, request)
			c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.UserID, int64(100)))
			h.Responses(c)
			urls, ids, bodies := upstream.snapshot()
			require.Equal(t, tc.wantSelections, repo.selectorCalls(), rec.Body.String())
			require.Empty(t, repo.errorIDs())
			require.Empty(t, repo.rateLimitedAccountIDs())
			if tc.available && tc.extra == "" {
				require.Equal(t, 200, rec.Code, rec.Body.String())
				require.Equal(t, []int64{4}, ids)
				require.Equal(t, []string{"https://upstream.example/v1/responses"}, urls)
				require.Equal(t, "gpt-6.1-sol", gjson.GetBytes(bodies[0], "model").Str)
				require.JSONEq(t, gjson.Get(request, "tools").Raw, gjson.GetBytes(bodies[0], "tools").Raw)
				require.JSONEq(t, gjson.Get(request, "tool_choice").Raw, gjson.GetBytes(bodies[0], "tool_choice").Raw)
				return
			}
			require.Equal(t, 400, rec.Code, rec.Body.String())
			require.Empty(t, ids)
			require.NotContains(t, strings.ToLower(rec.Body.String()), "siwc")
			if !tc.available {
				require.Equal(t, "invalid_tools", gjson.Get(rec.Body.String(), "error.code").Str)
				require.Equal(t, "tools", gjson.Get(rec.Body.String(), "error.param").Str)
			}
		})
	}
}

func TestSIWCRoutingSelectionRelease(t *testing.T) {
	ctx := service.WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42)))
	releases := 0
	selected := &service.AccountSelectionResult{Account: &siwcRoutingAccounts(true)[0], Acquired: true, ReleaseFunc: func() { releases++ }}
	body := []byte("{" + siwcRoutingFields + "}")
	for _, d := range []service.OpenAIAccountScheduleDecision{{StickySessionHit: true}, {StickyPreviousHit: true}} {
		require.Nil(t, initialSIWCCompatibilityRoute(ctx, selected, d, "public-alias", body, false))
	}
	require.Zero(t, releases)
	require.NotNil(t, initialSIWCCompatibilityRoute(ctx, selected, service.OpenAIAccountScheduleDecision{}, "public-alias", body, false))
	require.Equal(t, 1, releases)
	require.Nil(t, selected.ReleaseFunc)
}

func TestSIWCRoutingWebSocket(t *testing.T) {
	for _, available := range []bool{true, false} {
		t.Run(map[bool]string{true: "native", false: "unavailable"}[available], func(t *testing.T) {
			frames := make(chan []byte, 2)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := coderws.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()
				_, raw, err := conn.Read(r.Context())
				if err != nil {
					return
				}
				frames <- raw
				_ = conn.Write(r.Context(), coderws.MessageText, []byte(`{"type":"response.completed","response":`+solToolsTestResponse+`}`))
				_, _, _ = conn.Read(r.Context())
			}))
			defer upstream.Close()
			accounts := siwcRoutingAccounts(available)
			for i := range accounts {
				accounts[i].Concurrency = 1
				mapping := accounts[i].Credentials["model_mapping"].(map[string]any)
				mapping["gpt-6.1-sol"] = mapping["public-alias"]
				accounts[i].Credentials["base_url"] = upstream.URL
				accounts[i].Extra["openai_oauth_responses_websockets_v2_mode"] = service.OpenAIWSIngressModePassthrough
				accounts[i].Extra["openai_apikey_responses_websockets_v2_mode"] = service.OpenAIWSIngressModePassthrough
			}
			cfg := &config.Config{RunMode: config.RunModeSimple}
			cfg.Security.URLAllowlist.AllowInsecureHTTP = true
			cfg.Gateway.OpenAIWS.DialTimeoutSeconds = 3
			cfg.Gateway.OpenAIWS.WriteTimeoutSeconds = 3
			cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 3
			cfg.Gateway.OpenAIWS.Enabled = true
			cfg.Gateway.OpenAIWS.OAuthEnabled = true
			cfg.Gateway.OpenAIWS.APIKeyEnabled = true
			cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
			cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
			repo := &grokCredentialHandlerRepo{accounts: accounts}
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			defer billing.Stop()
			gateway := service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, cfg,
				nil, nil, nil, nil, billing, nil, nil, nil, nil, nil, nil, nil, nil, nil)
			concurrency := &concurrencyCacheMock{acquireUserSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil }, acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil }}
			h := &OpenAIGatewayHandler{gatewayService: gateway, billingCacheService: billing, concurrencyHelper: NewConcurrencyHelper(service.NewConcurrencyService(concurrency), SSEPingFormatNone, time.Second), cfg: cfg}
			group := int64(10)
			key := installWSFixtureKey(t, h, &service.APIKey{ID: 11, GroupID: &group, User: &service.User{ID: 42, Status: service.StatusActive}})

			router := gin.New()
			router.GET("/openai/v1/responses", func(c *gin.Context) {
				c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.UserID, int64(42)))
				c.Set(string(middleware.ContextKeyAPIKey), key)
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42, Concurrency: 1})
				h.ResponsesWebSocket(c)
			})
			server := httptest.NewServer(router)
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/openai/v1/responses", nil)
			require.NoError(t, err)
			defer client.CloseNow()
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create",`+strings.Replace(siwcRoutingFields, "public-alias", "gpt-6.1-sol", 1)+`}`)))
			_, reply, err := client.Read(ctx)
			if available {
				require.NoError(t, err)
				require.Equal(t, "response.completed", gjson.GetBytes(reply, "type").Str, string(reply))
				require.Len(t, frames, 1)
				frame := <-frames
				require.Equal(t, "gpt-6.1-sol", gjson.GetBytes(frame, "model").Str)
				require.Equal(t, "tool_search", gjson.GetBytes(frame, "tools.0.type").Str)
			} else {
				require.Equal(t, coderws.StatusPolicyViolation, coderws.CloseStatus(err), "%v %s", err, reply)
				require.ErrorContains(t, err, "tool_search")
				require.Empty(t, frames)
			}
			require.Equal(t, 2, repo.selectorCalls())
			require.Empty(t, repo.errorIDs())
		})
	}
}
