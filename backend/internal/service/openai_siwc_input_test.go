package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestSIWCInputPreflight(t *testing.T) {
	for _, tc := range []struct{ name, items, code, path string }{
		{"call", `{"type":"tool_search_call","call_id":"secret"}`, "tool_search_history", "input[1]"},
		{"output", `{"type":"tool_search_output","tools":[]}`, "tool_search_history", "input[1]"},
		{"unknown", `{"type":"secret","id":"secret"}`, "unsupported_input", "input[1]"},
		{"unknown with cipher", `{"type":"secret","encrypted_content":"secret"}`, "opaque_history", "input[1]"},
		{"agent", `{"type":"agent_message","content":[{"type":"encrypted_content","encrypted_content":"secret"}]}`, "opaque_history", "input[1]"},
		{"part", `{"role":"user","content":[{"type":"input_text","text":"a"},{"type":"input_audio"}]}`, "invalid_content", "input[1].content[1]"},
		{"reference", `{"type":"item_reference","id":"secret"}`, "unresolved_reference", "input[1]"},
		{"unpaired", `{"type":"function_call_output","call_id":"secret","output":"secret"}`, "invalid_tool_pair", "input[1]"},
		{"wrong kind", `{"type":"function_call","name":"f","arguments":"{}","call_id":"secret"},{"type":"custom_tool_call_output","call_id":"secret","output":"ok"}`, "invalid_tool_pair", "input[2]"},
		{"duplicate result", `{"type":"custom_tool_call","call_id":"secret","input":"x","name":"f"},{"type":"custom_tool_call_output","call_id":"secret","output":"a"},{"type":"custom_tool_call_output","call_id":"secret","output":"b"}`, "invalid_tool_pair", "input[3]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, prefix := range []string{`{`, `{"type":"response.create",`} {
				body := prefix + `"input":[{"role":"system","content":"secret"},` + tc.items + `]}`
				original := []byte(body)
				sent, err := normalizeSIWCRequest(original, len(prefix) > 1, "")
				require.ErrorContains(t, err, tc.path)
				require.NotContains(t, strings.ToLower(err.Error()), "siwc")
				require.NotContains(t, err.Error(), "secret")
				require.Nil(t, sent)
				require.Equal(t, body, string(original))
				code, param := siwcErrorFields(err)
				require.Equal(t, tc.code, code)
				require.Equal(t, tc.path, param)
			}
		})
	}
}

func TestSIWCInputPreservesNativeHistory(t *testing.T) {
	const body = `{"model":"gpt-5.1","reasoning":{"effort":"high"},"input":[
		{"role":"system","content":[{"type":"text","text":"rules"}]},
		{"type":"input_text","text":"hi"},
		{"type":"reasoning","id":"rs_1","encrypted_content":"opaque","summary":[]},
		{"type":"function_call","name":"read","call_id":"call_A","arguments":{"id":9007199254740993}},
		{"type":"custom_tool_call","name":"query","call_id":"call_B","input":"a"},
		{"type":"custom_tool_call_output","call_id":"call_B","output":"answer"},
		{"type":"function_call_output","call_id":"call_A","output":[{"type":"input_text","text":"done"}]},
		{"type":"function_call_output","name":"delegate","output":"native"},
		{"type":"item_reference","id":"rs_1"},
		{"type":"compaction","id":"cmp_a","encrypted_content":"opaque"},
		{"type":"message","role":"user","content":[{"type":"input_file","filename":"f","file_data":"data:x"},{"type":"input_image","image_url":"data:x"}]}
	]}`
	out, err := normalizeSIWCRequest([]byte(body), false, "")
	require.NoError(t, err)
	require.Equal(t, "developer", gjson.GetBytes(out, "input.0.role").Str)
	require.Equal(t, "input_text", gjson.GetBytes(out, "input.0.content.0.type").Str)
	require.Equal(t, "hi", gjson.GetBytes(out, "input.1.content.0.text").Str)
	require.Equal(t, `{"id":9007199254740993}`, gjson.GetBytes(out, "input.3.arguments").Str)
	for _, path := range []string{"model", "reasoning", "input.2", "input.4", "input.5", "input.6", "input.7", "input.8", "input.9", "input.10"} {
		require.JSONEq(t, gjson.Get(body, path).Raw, gjson.GetBytes(out, path).Raw, path)
	}
}

func TestSIWCForwardRejectionAndDiagnostics(t *testing.T) {
	const cipher = `{"type":"reasoning","encrypted_content":"secret_cipher","summary":[]}`
	const rejection = `{"error":{"type":"invalid_request_error","param":"input","message":"unsupported input"}}`
	const failure = "data: " + `{"type":"response.failed","response":` + rejection + "}\n\n"
	for _, tc := range []struct {
		name, input, response string
		stream                bool
		status, sent          int
	}{
		{"local", `{"type":"secret_item","encrypted_content":"secret_cipher"}`, "", false, 0, 0},
		{"http", cipher, rejection, false, 400, 1},
		{"buffered", cipher, failure, false, 200, 1},
		{"stream", cipher, failure, true, 200, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			log := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(&logs), zap.InfoLevel)).With(zap.String("request_id", "req_test"))
			ctx := WithSIWCResponses(context.WithValue(logger.IntoContext(context.Background(), log), ctxkey.UserID, int64(42)))
			body := `{"model":"gpt-5.1","input":[{"role":"user","content":"secret_text"},` + tc.input + `],"tools":[{"type":"tool_search"},{"type":"function","name":"secret_tool","defer_loading":true}]`
			if tc.stream {
				body += `,"stream":true`
			}
			body += "}"
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", strings.NewReader(body))
			c.Request.Header.Set(responsesLiteHeader, "true")
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"req_upstream"}}, Body: io.NopCloser(strings.NewReader(tc.response))}}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream, toolCorrector: NewCodexToolCorrector()}
			_, err := svc.Forward(ctx, c, siwcTransportTestAccount(), []byte(body))
			require.Error(t, err)
			var failover *UpstreamFailoverError
			require.NotErrorAs(t, err, &failover)
			require.Len(t, upstream.requests, tc.sent)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.NotContains(t, rec.Body.String(), "secret")
			require.NotContains(t, strings.ToLower(rec.Body.String()), "siwc")
			require.NotContains(t, logs.String(), "secret")
			require.Contains(t, logs.String(), "req_test")
			require.Contains(t, logs.String(), `"encrypted_count":1`)
			if tc.sent == 0 {
				require.Contains(t, logs.String(), "siwc_opaque_history")
				require.Equal(t, "opaque_history", gjson.Get(rec.Body.String(), "error.code").Str)
				require.Equal(t, "input[1]", gjson.Get(rec.Body.String(), "error.param").Str)
				return
			}
			require.JSONEq(t, rejection, rec.Body.String())
			require.Equal(t, "req_upstream", rec.Header().Get("X-Request-Id"))
			require.JSONEq(t, cipher, gjson.GetBytes(upstream.lastBody, "input.1").Raw)
			require.Equal(t, "secret_tool", gjson.GetBytes(upstream.lastBody, "input.2.tools.0.name").Str)
			require.NotContains(t, string(upstream.lastBody), "tool_search")
		})
	}
}

func TestSIWCWebSocketFirstFrameRejection(t *testing.T) {
	ctx, cancel := context.WithTimeout(WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42))), 5*time.Second)
	defer cancel()
	cfg := passthroughLifecycleConfig()
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	upstream := newStagedPassthroughConn()
	svc := newPassthroughLifecycleService(cfg, upstream)
	server, serverErr := startPassthroughLifecycleServer(t, ctx, svc, siwcTransportTestAccount())
	defer server.Close()
	payload := `{"type":"response.create","model":"gpt-5.1","input":[` +
		strings.Repeat(`{"role":"user","content":"hello"},`, 26) +
		`{"type":"agent_message","encrypted_content":"secret"}]}`
	client := dialPassthroughLifecycleClientWithPayload(t, server, payload)
	defer client.CloseNow()

	// On the first frame the handler sends the close reason returned by the proxy.
	select {
	case err := <-serverErr:
		var rejected *OpenAIWSClientCloseError
		require.ErrorAs(t, err, &rejected)
		require.Equal(t, coderws.StatusPolicyViolation, rejected.StatusCode())
		require.Contains(t, rejected.Reason(), "input[26]")
		require.Contains(t, rejected.Reason(), "text summary")
		require.NotContains(t, strings.ToLower(rejected.Reason()), "siwc")
		require.NotContains(t, rejected.Reason(), "secret")
		require.Empty(t, upstream.writes)
	case <-ctx.Done():
		t.Fatal("first frame was not rejected")
	}
}

func TestSIWCTransportTextContinuation(t *testing.T) {
	ctx, cancel := context.WithTimeout(WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42))), 8*time.Second)
	defer cancel()
	cfg := passthroughLifecycleConfig()
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	upstream := newStagedPassthroughConn()
	svc := newPassthroughLifecycleService(cfg, upstream)
	server, _ := startPassthroughLifecycleServerWithHooks(t, ctx, svc, siwcTransportTestAccount(), func(c *gin.Context) *OpenAIWSIngressHooks {
		c.Request.Header.Set("session-id", "s")
		c.Request.Header.Set(openAIWSTurnMetadataHeader, `{"thread_id":"a","request_kind":"turn"}`)
		return nil
	})
	defer server.Close()
	const prefix = `{"type":"response.create","model":"gpt-5.1","input":[`
	first := `{"role":"user","content":"` + strings.Repeat("x", 4096) + `"}`
	client := dialPassthroughLifecycleClientWithPayload(t, server, prefix+first+"]}")
	defer client.CloseNow()
	wire := requirePassthroughUpstreamWrite(t, upstream, time.Second)
	require.JSONEq(t, first, gjson.GetBytes(wire, "input.0").Raw)
	upstream.Send(siwcTestCompleted)
	_, err := readPassthroughLifecycleFrame(t, client, time.Second)
	require.NoError(t, err)
	second := prefix + first + "," + siwcTestTextReply + "," + siwcTestFollowUp + "]}"
	require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(second)))
	wire = requirePassthroughUpstreamWrite(t, upstream, time.Second)
	require.Equal(t, "resp_1", gjson.GetBytes(wire, "previous_response_id").Str)
	require.JSONEq(t, "["+siwcTestFollowUp+"]", gjson.GetBytes(wire, "input").Raw)
	require.Less(t, len(wire), len(second)-1024)
	upstream.Send(strings.ReplaceAll(siwcTestCompleted, "_1", "_2"))
	_, err = readPassthroughLifecycleFrame(t, client, time.Second)
	require.NoError(t, err)
	bad := prefix + `{"type":"tool_search_call","call_id":"secret"}]}`
	require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(bad)))
	_, err = readPassthroughLifecycleFrame(t, client, time.Second)
	require.Equal(t, coderws.StatusPolicyViolation, coderws.CloseStatus(err))
	require.ErrorContains(t, err, "input[0]")
	require.NotContains(t, strings.ToLower(err.Error()), "siwc")
	require.NotContains(t, err.Error(), "secret")
	require.Empty(t, upstream.writes)
}

func TestSIWCExplicitContinuationScope(t *testing.T) {
	const next = `{"type":"response.create","previous_response_id":"resp_1","input":[{"type":"item_reference","id":"remote"},{"type":"function_call_output","call_id":"call_A","output":"ok"}]}`
	var h siwcWSHistory
	_, err := h.prepare([]byte(next))
	require.Error(t, err)
	h.observe([]byte(siwcTestCompleted))
	out, err := h.prepare([]byte(next))
	require.NoError(t, err)
	require.JSONEq(t, gjson.Get(next, "input").Raw, gjson.GetBytes(out, "input").Raw)
	for _, terminal := range []string{"response.incomplete", "response.failed", "response.cancelled", "error", "response.done"} {
		h.observe([]byte(siwcTestCompleted))
		h.observe([]byte(`{"type":"` + terminal + `","response":{"id":"resp_1"}}`))
		_, err = h.prepare([]byte(next))
		require.Error(t, err, terminal)
	}
}

func TestSIWCModelToolCapabilities(t *testing.T) {
	_, catalog, err := extractUpstreamModelCatalog([]byte(`{"models":[{"slug":"gpt-6.3-astra",
		"supports_search_tool":true,"use_responses_lite":true,"input_modalities":["text","audio"]}]}`), false)
	require.NoError(t, err)
	for _, siwc := range []bool{true, false} {
		a := siwcTransportTestAccount()
		if !siwc {
			delete(a.Credentials, "oauth_client")
		}
		a.Credentials["model_mapping"] = map[string]any{"public-model": "gpt-6.3-astra"}
		a.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: catalog})
		body, err := buildCodexModelsManifestForAccounts(PlatformOpenAI, []string{"public-model"}, []Account{*a}, nil, nil, true)
		require.NoError(t, err)
		manifest := gjson.ParseBytes(body).Get("models.0")
		require.Equal(t, "public-model", manifest.Get("slug").Str)
		require.True(t, manifest.Get("supports_search_tool").Bool())
		require.True(t, manifest.Get("use_responses_lite").Bool())
		require.Equal(t, !siwc, strings.Contains(manifest.Get("input_modalities").Raw, "audio"))
	}
}
