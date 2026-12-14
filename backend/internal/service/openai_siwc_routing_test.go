package service

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

const siwcRouteServer = `"tools":[{"type":"tool_search","execution":"server"}]`
const siwcRouteAgent = `{"type":"agent_message","author":"/root","recipient":"/root/worker","content":[{"type":"input_text","text":"read this"},{"type":"input_image","image_url":"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFgAI/6lOcqwAAAABJRU5ErkJggg=="}]}`

func TestSIWCInitialRoute(t *testing.T) {
	ctx := WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42)))
	owner := siwcTransportTestAccount()
	const prompt = `"input":"hello",` + siwcRouteServer
	const call = `{"type":"tool_search_call","execution":"server","status":"completed","call_id":"c1","arguments":{"query":"x"}}`
	const result = `{"type":"tool_search_output","execution":"server","status":"completed","call_id":"c1","tools":[]}`
	for _, tc := range []struct{ name, fields, code string }{
		{"server", prompt, "invalid_tools"},
		{"forced", `"input":"hello","tools":[{"type":"tool_search"},{"type":"function","name":"lookup"}],"tool_choice":{"type":"tool_search"}`, "invalid_tools"},
		{"supported static", `"input":"hello","tools":[{"type":"tool_search"},{"type":"function","name":"lookup"}]`, ""},
		{"client", `"input":"hello","tools":[{"type":"tool_search","execution":"client"}],"tool_choice":"tool_search"`, ""},
		{"unsupported execution", `"input":"hello","tools":[{"type":"tool_search","execution":"unknown"}]`, ""},
		{"other invalid", prompt + `,"background":true`, ""},
		{"bad history", `"input":[{"type":"mystery"}],` + siwcRouteServer, ""},
		{"bad choice", prompt + `,"tool_choice":{"type":"tool_search","malformed":true}`, ""},
		{"no declaration", `"input":"hello","tool_choice":"tool_search"`, ""},
		{"bad tools", `"input":"hello","tools":[{"type":"tool_search"},{"type":"custom"}]`, ""},
		{"duplicate input", prompt + `,"input":"other"`, ""},
		{"previous", prompt + `,"previous_response_id":"resp_1"`, ""},
		{"prewarm", prompt + `,"generate":false`, ""},
		{"reference", `"input":[{"role":"user","id":"a","content":"x"},{"type":"item_reference","id":"a"}],` + siwcRouteServer, ""},
		{"encrypted", `"input":[{"type":"reasoning","encrypted_content":"private"}],` + siwcRouteServer, ""},
		{"paired", `"input":[` + call + "," + result + `],` + siwcRouteServer, "tool_search_history"},
		{"orphan", `"input":[` + result + `],` + siwcRouteServer, ""},
		{"unknown agent", `"input":[{"type":"agent_message","content":" " }]`, ""},
		{"supported agent", `"input":[{"type":"agent_message","content":"hello"}]`, ""},
		{"opaque agent", `"input":[{"type":"agent_message","encrypted_content":"private"}]`, ""},
		{"inline attachment", `"input":[` + siwcRouteAgent + `]`, "opaque_history"},
		{"broken attachment", `"input":[` + strings.Replace(siwcRouteAgent, "data:image/png", "data:image/jpeg", 1) + `]`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, ws := range []bool{false, true} {
				body := `{"model":"gpt-5.1",` + tc.fields + `}`
				if ws {
					body = `{"type":"response.create",` + body[1:]
				}
				original := []byte(body)
				route := SIWCInitialRoute(ctx, owner, "gpt-5.1", original, ws)
				require.Equal(t, body, string(original))
				if tc.code == "" {
					require.Nil(t, route)
					continue
				}
				require.NotNil(t, route)
				require.Equal(t, tc.code, route.Code)
				require.NotContains(t, strings.ToLower(route.Message), "siwc")
				require.False(t, route.Allows(owner))
				require.Equal(t, tc.code != "opaque_history", route.Allows(passthroughLifecycleAccount()))
			}
		})
	}
}

func TestSIWCCompatibilitySelection(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run(strconv.FormatBool(advanced), func(t *testing.T) {
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			g, repo := strictFixture()
			ctx := WithSIWCResponses(context.WithValue(strictContext(g), ctxkey.UserID, int64(42)))
			owner := &repo.accounts[0]
			owner.Type = AccountTypeOAuth
			owner.Credentials["oauth_client"] = "siwc"
			repo.accounts[1].Extra = map[string]any{"openai_responses_supported": false}
			repo.accounts[2].Credentials["model_mapping"] = map[string]any{"gpt-5.1": "gpt-5.2"}
			for i := range repo.accounts {
				if repo.accounts[i].Extra == nil {
					repo.accounts[i].Extra = map[string]any{}
				}
				repo.accounts[i].Extra["openai_apikey_responses_websockets_v2_mode"] = OpenAIWSIngressModePassthrough
			}
			owner.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModePassthrough
			cfg := passthroughLifecycleConfig()
			cfg.Gateway.OpenAIWS.OAuthEnabled = true
			svc := &OpenAIGatewayService{cfg: cfg, accountRepo: repo, cache: &schedulerTestGatewayCache{}, concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}), rateLimitService: newOpenAIAdvancedSchedulerRateLimitService(strconv.FormatBool(advanced), "true")}
			require.Equal(t, advanced, svc.isOpenAIAdvancedSchedulerEnabled(ctx))
			route := SIWCInitialRoute(ctx, owner, "gpt-5.1", []byte(`{"input":"hello",`+siwcRouteServer+`}`), false)
			require.NotNil(t, route)
			for _, tr := range []OpenAIUpstreamTransport{OpenAIUpstreamTransportAny, OpenAIUpstreamTransportResponsesWebsocketV2Ingress} {
				for _, test := range []struct {
					ctx  context.Context
					want int64
				}{{ctx, 1}, {route.Context(ctx), 4}, {ctx, 1}} {
					sel, _, err := svc.SelectAccountWithSchedulerForCapability(test.ctx, &g.ID, "", "", "gpt-5.1", nil, tr, OpenAIEndpointCapabilityResponses, false, false, true, PlatformOpenAI)
					require.NoError(t, err)
					require.NotNil(t, sel)
					if sel.ReleaseFunc != nil {
						sel.ReleaseFunc()
					}
					require.Equal(t, test.want, sel.Account.ID)
				}
			}
		})
	}
}
