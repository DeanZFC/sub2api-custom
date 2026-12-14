package service

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSIWCPublicPreflight(t *testing.T) {
	for _, tc := range []struct{ fields, code, param string }{
		{`"input":[` + strings.Repeat(`{"role":"user","content":"ok"},`, 26) + `{"type":"agent_message"}]`, "opaque_history", "input[26]"},
		{`"tools":[{"type":"tool_search"}]`, "invalid_tools", "tools"},
		{`"background":true`, "invalid_request", ""},
	} {
		s, dial, _, fallback := siwcHTTPFixture()
		_, rec, err := siwcSessionHTTP(s, siwcTransportTestAccount(), 12, "", `{"model":"gpt-5.1",`+tc.fields+`}`)
		require.Error(t, err)
		require.Equal(t, 400, rec.Code)
		require.Zero(t, dial.calls)
		require.Empty(t, fallback.requests)
		body := rec.Body.String()
		require.NotContains(t, strings.ToLower(body), "siwc")
		require.Equal(t, tc.param, gjson.Get(body, "error.param").Str)
		require.Equal(t, tc.code, gjson.Get(body, "error.code").Str)
		if tc.code == "opaque_history" {
			require.Equal(t, "input[26] has agent or encrypted history. Start a new thread with a text summary", gjson.Get(body, "error.message").Str)
		}
	}
}

func TestSIWCPublicPlanErrors(t *testing.T) {
	for _, tc := range []struct {
		code, public string
		status       int
	}{
		{"subscription_sharing_usage_limit_exceeded", "rate_limit_exceeded", 429},
		{"subscription_sharing_usage_unavailable", "service_unavailable", 503},
		{"subscription_sharing_user_not_eligible", "permission_denied", 403},
		{"chatpass_v2_scope_not_authorized", "permission_denied", 403},
		{"chatpass_v2_invalid_authorization_context", "permission_denied", 403},
	} {
		for _, transport := range []string{"http", "buffered", "stream", "bridge"} {
			t.Run(tc.code+"/"+transport, func(t *testing.T) {
				s, _, conn, fallback := siwcHTTPFixture()
				cooldown := &siwcCooldownRepo{}
				s.accountRepo = cooldown
				failure := fmt.Sprintf(`{"error":{"message":"SiWc unavailable","code":%q,"param":"S\u0049WC.route","type":"SIWC_error","details":{"internal":"private"}}}`, tc.code)
				frame := `{"type":"response.failed","response":` + failure + `}`
				if transport == "bridge" {
					conn.Send(frame)
				} else {
					s.cfg.Gateway.OpenAIWS.Enabled = false
					fallback.resp.Header.Set("X-Request-Id", "req_SiWc")
					fallback.resp.Header.Set("Retry-After", "42")
					if transport == "http" {
						fallback.resp.StatusCode = tc.status
						fallback.resp.Body = io.NopCloser(strings.NewReader(failure))
					} else {
						fallback.resp.Body = io.NopCloser(strings.NewReader("data: " + frame + "\n\n"))
					}
				}
				_, c, rec, err := siwcHTTPForward(s, siwcTransportTestAccount(), transport == "stream" || transport == "bridge")
				require.Error(t, err)
				require.Equal(t, tc.status, rec.Code)
				require.Equal(t, tc.public, gjson.Get(rec.Body.String(), "error.code").Str)
				require.Contains(t, c.GetString(OpsUpstreamErrorMessageKey), "SiWc")
				require.NotContains(t, strings.ToLower(rec.Body.String()), "siwc")
				require.NotContains(t, rec.Body.String(), "private")
				require.NotContains(t, rec.Body.String(), tc.code)
				if transport != "bridge" {
					require.Empty(t, rec.Header().Get("X-Request-Id"))
					require.Equal(t, "42", rec.Header().Get("Retry-After"))
					if tc.status == 429 {
						require.WithinDuration(t, time.Now().Add(42*time.Second), cooldown.deadline, 3*time.Second)
					}
				}
			})
		}
	}
}

func TestSIWCPublicStreamAfterOutput(t *testing.T) {
	s, _, _, fallback := siwcHTTPFixture()
	s.cfg.Gateway.OpenAIWS.Enabled = false
	cooldown := &siwcCooldownRepo{}
	s.accountRepo = cooldown
	fallback.resp.Header.Set("Retry-After", "24")
	fallback.resp.Body = io.NopCloser(strings.NewReader(
		": SIWC comment\n\nevent: keepalive\ndata: {\"route\":\"SiWc\"}\n\n" +
			"data: " + `{"type":"response.output_text.delta","delta":"hello"}` + "\n\n" +
			"event: response.failed\ndata: " + `{"type":"response.failed","response":{"id":"resp_1","error":{"code":"subscription_sharing_usage_limit_exceeded","message":"Sign in with ChatGPT","details":{"siwc_extra":"private"}}}}` + "\n\n"))
	_, c, rec, err := siwcHTTPForward(s, siwcTransportTestAccount(), true)
	require.Error(t, err)
	require.True(t, IsResponseCommitted(c))
	require.Equal(t, http.StatusOK, rec.Code)
	require.WithinDuration(t, time.Now().Add(24*time.Second), cooldown.deadline, 3*time.Second)
	body := rec.Body.String()
	require.Contains(t, body, "hello")
	require.Contains(t, body, "response.failed")
	require.Contains(t, body, "rate_limit_exceeded")
	for _, private := range []string{"siwc", "sign in with chatgpt", "subscription_sharing"} {
		require.NotContains(t, strings.ToLower(body), private)
	}
}

func TestSIWCPublicResponseMetadata(t *testing.T) {
	for _, mode := range []string{"json", "buffered", "stream", "no_terminal"} {
		t.Run(mode, func(t *testing.T) {
			s, _, _, fallback := siwcHTTPFixture()
			s.cfg.Gateway.OpenAIWS.Enabled = false
			s.responseHeaderFilter = responseheaders.CompileHeaderFilter(config.ResponseHeaderConfig{Enabled: true, AdditionalAllowed: []string{"X-SIWC-Mode"}})
			fallback.resp.Header.Set("X-SIWC-Mode", "internal")
			fallback.resp.Header.Set("X-Request-Id", "req_ok")
			fallback.resp.Header.Set("Www-Authenticate", "realm=siwc")
			frame := strings.Replace(siwcHTTPCompleted, `"model":`, `"metadata":{"sIwC_key":"hidden","provider":"s\u0069WC","n":9007199254740993},"model":`, 1)
			frame = strings.Replace(frame, "hello", "Explain SIWC", 1)
			content := "data: " + frame + "\n\n"
			switch mode {
			case "json":
				fallback.resp.Header.Set("Content-Type", "application/json")
				content = gjson.Get(frame, "response").Raw
			case "no_terminal":
				content = strings.Replace(content, "response.completed", "response.created", 1)
			}
			fallback.resp.Body = io.NopCloser(strings.NewReader(content))
			result, _, rec, err := siwcHTTPForward(s, siwcTransportTestAccount(), mode == "stream")
			require.NoError(t, err)
			require.Equal(t, "req_ok", rec.Header().Get("X-Request-Id"))
			require.Empty(t, rec.Header().Get("Www-Authenticate"))
			require.Empty(t, rec.Header().Get("X-SIWC-Mode"))
			body := rec.Body.String()
			require.Contains(t, body, "Explain SIWC")
			require.NotContains(t, strings.ToLower(strings.ReplaceAll(body, "Explain SIWC", "")), "siwc")
			require.NotContains(t, body, `s\u0069WC`)
			require.NotContains(t, body, "hidden")
			require.Contains(t, body, "9007199254740993")
			if mode != "no_terminal" {
				require.EqualValues(t, 12, result.Usage.InputTokens)
				require.Equal(t, "resp_local", result.ResponseID)
			}
		})
	}
}

func TestSIWCPublicPayloadCleansProviderFields(t *testing.T) {
	for _, frame := range []string{
		`{"type":"error","message":"SIWC","message":"invalid"}`,
		`{"type":"response.created","name":"SiWc","response":{"name":"siwc","metadata":{"name":"siwc"}}}`,
		`{"type":"response.failed","response":{"error":{"input":"SIWC","name":"SiWc","text":"siwc"}}}`,
	} {
		clean := siwcPublicPayload([]byte(frame))
		require.True(t, gjson.ValidBytes(clean))
		require.NotContains(t, strings.ToLower(string(clean)), "siwc")
	}
}

func TestSIWCPublicPayloadPreservesConversation(t *testing.T) {
	const conversation = `{"type":"response.output_text.delta","delta":"Explain SIWC"}`
	require.Equal(t, conversation, string(siwcPublicPayload([]byte(conversation))))
	const mixed = `{"type":"response.completed","response":{"output":[{"type":"message","metadata":{"route":"SIWC"},"content":[{"type":"output_text","text":"Explain SIWC"}]},{"type":"function_call","name":"siwc_info","arguments":"{\"key\":\"SIWC\"}"},{"type":"reasoning","encrypted_content":"sIwC"}]}}`
	raw := []byte(mixed)
	out := siwcPublicPayload(raw)
	require.Equal(t, mixed, string(raw))
	require.NotContains(t, strings.ToLower(gjson.GetBytes(out, "response.output.0.metadata").Raw), "siwc")
	for _, field := range []string{"response.output.0.content", "response.output.1", "response.output.2"} {
		require.JSONEq(t, gjson.Get(mixed, field).Raw, gjson.GetBytes(out, field).Raw)
	}
}

func TestSIWCUnsupportedInputHint(t *testing.T) {
	const message = "User subscription sharing currently supports only text, image, and file messages, item references, additional tools. Remove unsupported input items or use an API key instead."
	const failure = `{"error":{"type":"invalid_request_error","message":"` + message + `","param":"input","code":"unsupported_item"}}`
	s, _, _, fallback := siwcHTTPFixture()
	s.cfg.Gateway.OpenAIWS.Enabled = false
	fallback.resp.StatusCode = http.StatusBadRequest
	fallback.resp.Body = io.NopCloser(strings.NewReader(failure))
	_, c, rec, err := siwcHTTPForward(s, siwcTransportTestAccount(), false)
	require.Error(t, err)
	require.Equal(t, 400, rec.Code)
	require.Contains(t, c.GetString(OpsUpstreamErrorMessageKey), "currently supports only")
	for _, body := range []string{rec.Body.String(), string(siwcPublicPayload([]byte(failure)))} {
		require.Contains(t, gjson.Get(body, "error.message").Str, "Unsupported input item")
		require.NotContains(t, body, "subscription sharing")
		require.Equal(t, "unsupported_item", gjson.Get(body, "error.code").Str)
		require.Equal(t, "input", gjson.Get(body, "error.param").Str)
	}
}
