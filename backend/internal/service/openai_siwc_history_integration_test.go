package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSIWCHistoryForwardIntegration(t *testing.T) {
	const control = "X-Sub2API-Tool-History"
	const metadata = `{"thread_id":"thread-local","request_kind":"turn"}`
	repeated := strings.Repeat("tool result ", 6000)
	large := "begin " + strings.Repeat("x", siwcHistoryThreshold) + " end"
	input := siwcReductionFixture(repeated, repeated, large)
	input = append(input,
		map[string]any{"type": "function_call", "name": "read", "arguments": "{}", "call_id": "current"},
		map[string]any{"type": "function_call_output", "call_id": "current", "output": repeated},
	)
	for _, tc := range []struct {
		name        string
		header      []string
		excerpt, ws bool
	}{
		{name: "default"},
		{name: "explicit", header: []string{"excerpt"}, excerpt: true},
		{name: "duplicate header", header: []string{"excerpt", "excerpt"}},
		{name: "conflicting headers", header: []string{"excerpt", "off"}},
		{name: "WebSocket prewarm and continuation", header: []string{"excerpt"}, ws: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, dial, conn, fallback := siwcHTTPFixture()
			defer svc.CloseOpenAIWSPool()
			svc.cache = nil
			svc.cfg.Gateway.OpenAIWS.HTTPBridgeThresholdBytes = 2 * siwcHistoryThreshold
			account := siwcTransportTestAccount()
			account.Extra["openai_ws_force_http"] = !tc.ws

			forward := func(options map[string]any) {
				t.Helper()
				options["input"] = input
				options["model"] = "gpt-5.1"
				options["client_metadata"] = map[string]any{openAIWSTurnMetadataHeader: metadata}
				body, err := json.Marshal(options)
				require.NoError(t, err)
				ctx := siwcSessionTestContext()
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", bytes.NewReader(body))
				c.Request.Header.Set(openAIWSTurnMetadataHeader, metadata)
				for _, value := range tc.header {
					c.Request.Header.Add(control, value)
				}
				SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
				siwcSessionTestOwner(c, 12)
				_, err = svc.Forward(ctx, c, account, body)
				require.NoError(t, err, rec.Body.String())
				require.Equal(t, http.StatusOK, rec.Code)

				var headers http.Header
				var sent []byte
				if tc.ws {
					require.Equal(t, 1, dial.calls)
					require.Empty(t, fallback.requests)
					headers = dial.headers
					sent = requirePassthroughUpstreamWrite(t, conn, time.Second)
				} else {
					require.Zero(t, dial.calls)
					require.Len(t, fallback.requests, 1)
					headers, sent = fallback.lastReq.Header, fallback.lastBody
				}
				require.Empty(t, headers.Values(control))
				require.Empty(t, headers.Values(openAIWSTurnMetadataHeader))
				root := parseRawJSONView(sent)
				require.False(t, root.Get("client_metadata").Exists())
				if options["generate"] == false {
					require.Equal(t, gjson.False, root.Get("generate").Type)
				}
				if previous, ok := options["previous_response_id"].(string); ok {
					require.Equal(t, previous, root.Get("previous_response_id").Str)
				}
				items := root.Get("input").Array()
				require.Len(t, items, len(input))
				require.True(t, items[2].Get("output").Str == repeated)
				duplicate := items[4].Get("output").Str
				if tc.ws {
					require.True(t, duplicate == repeated)
				} else {
					require.Contains(t, duplicate, "identical to input[2].output")
				}
				text := items[6].Get("output").Str
				if tc.excerpt {
					require.LessOrEqual(t, len(text), siwcHistoryOutputLimit)
					require.Contains(t, text, "UTF-8 bytes omitted")
					require.True(t, strings.HasPrefix(text, "begin ") && strings.HasSuffix(text, " end"))
				} else {
					require.True(t, text == large, "unique old text must remain complete")
				}
				require.Equal(t, "next", items[8].Get("content").Str)
				require.Equal(t, "current", items[10].Get("call_id").Str)
				require.True(t, items[10].Get("output").Str == repeated)
			}
			if tc.ws {
				conn.Send(siwcWarmResponse)
				forward(map[string]any{"generate": false, "stream": true})
				conn.Send(siwcHTTPCompleted)
				forward(map[string]any{"previous_response_id": "resp_warm"})
			} else {
				forward(map[string]any{})
			}
		})
	}
}

func TestSIWCHistoryAgentMessageCannotStartNewTurn(t *testing.T) {
	repeated := strings.Repeat("tool result ", 6000)
	large := strings.Repeat("x", siwcHistoryThreshold)
	for _, pad := range []int{0, siwcInputLimit} {
		input := siwcReductionFixture(repeated, repeated, large)
		input = input[:len(input)-2]
		for i := 0; i < pad; i++ {
			input = append(input, map[string]any{"role": "developer", "content": "note"})
		}
		input = append(input, map[string]any{"role": "assistant", "status": "completed", "content": "Checking progress"})
		input = append(input, map[string]any{"type": "agent_message", "content": "still working"})
		body, err := json.Marshal(map[string]any{"model": "gpt-5.1", "input": input})
		require.NoError(t, err)
		ctx := siwcSessionTestContext()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", bytes.NewReader(body))
		c.Request.Header.Set("X-Sub2API-Tool-History", "excerpt")
		sent, err := prepareSIWCRequest(ctx, c, body, nil)
		require.NoError(t, err)
		items := parseRawJSONView(sent).Get("input").Array()
		require.Len(t, items, len(input))
		require.Equal(t, "user", items[len(items)-1].Get("role").Str)
		require.True(t, items[4].Get("output").Str == repeated, "pad=%d", pad)
		require.True(t, items[6].Get("output").Str == large, "pad=%d", pad)
	}
}
