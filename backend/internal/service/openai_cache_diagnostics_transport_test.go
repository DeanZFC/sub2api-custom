//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpenAICacheDiagnosticsHTTPWire(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const (
		responses        = "/v1/responses"
		chat             = "/v1/chat/completions"
		messages         = "/v1/messages"
		messagesRequest  = `{"model":"gpt-5.4","max_tokens":32,"system":"test instructions","messages":[{"role":"user","content":"hello"}],"stream":false}`
		responsesRequest = `{"model":"gpt-5.4","stream":false,"input":"hello"}`
		chatRequest      = `{"model":"gpt-5.4","stream":false,"messages":[{"role":"user","content":"hello"}]}`
		chatReply        = `{"id":"chatcmpl_test","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`
		responsesReply   = `{"id":"resp_test","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":2,"output_tokens":1}}`
	)
	reply := func(code int, mime, payload string) *http.Response {
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {mime}}, Body: io.NopCloser(strings.NewReader(payload))}
	}
	event := func() *http.Response {
		return reply(http.StatusOK, "text/event-stream", `data: {"type":"response.completed","response":`+responsesReply+"}\n\n")
	}
	compressed := codexCompressionEnabledAccount()
	compressed.Credentials = map[string]any{"access_token": "test", "chatgpt_account_id": "test"}
	compressed.Extra["openai_passthrough"] = true
	for _, tc := range []struct {
		name, path, request, outbound string
		account                       *Account
		replies                       []*http.Response
	}{
		{"retry replaces first body", responses, `{"model":"gpt-5.4","stream":false,"input":[{"id":"cmp_stale","type":"compaction","encrypted_content":"stale"},{"type":"message","role":"user","content":"hello"}]}`, responses, structuredInputRetryTestAccount(), []*http.Response{
			reply(400, "application/json", `{"error":{"code":"invalid_encrypted_content","type":"invalid_request_error","message":"bad encrypted content"}}`),
			reply(200, "application/json", responsesReply),
		}},
		{"Chat to Responses", chat, chatRequest, responses, structuredInputRetryTestAccount(), []*http.Response{event()}},
		{"Responses to Chat", responses, responsesRequest, chat, forceChatResponsesFallbackAccount(), []*http.Response{reply(200, "application/json", chatReply)}},
		{"Messages to Responses", messages, messagesRequest, responses, structuredInputRetryTestAccount(), []*http.Response{event()}},
		{"Messages to Chat", messages, messagesRequest, chat, forceChatMessagesFallbackAccount(), []*http.Response{reply(200, "application/json", chatReply)}},
		{"direct Chat", chat, chatRequest, chat, forceChatResponsesFallbackAccount(), []*http.Response{reply(200, "application/json", chatReply)}},
		{"compressed passthrough", responses, `{"model":"gpt-5.4","instructions":"guide","stream":true,"input":[{"role":"user","content":"hello"},{"type":"compaction_trigger"}]}`, responses, compressed, []*http.Response{event()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := []byte(tc.request)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(payload))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set("api_key", &APIKey{ID: 17})
			SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
			upstream := &httpUpstreamRecorder{responses: tc.replies}
			cfg := structuredInputRetryTestConfig()
			cfg.JWT.Secret = "test-secret"
			svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: upstream}
			var result *OpenAIForwardResult
			var err error
			switch tc.path {
			case chat:
				result, err = svc.ForwardAsChatCompletions(context.Background(), c, tc.account, payload, "", "")
			case messages:
				result, err = svc.ForwardAsAnthropic(context.Background(), c, tc.account, payload, "", "")
			default:
				result, err = svc.Forward(context.Background(), c, tc.account, payload)
			}
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Len(t, upstream.requests, len(tc.replies))
			require.True(t, strings.HasSuffix(upstream.lastReq.URL.Path, strings.TrimPrefix(tc.outbound, "/v1")))
			sent := upstream.lastBody
			if tc.account == compressed {
				require.Equal(t, "zstd", upstream.lastReq.Header.Get("Content-Encoding"))
				sent = decodeZstd(t, sent)
				require.True(t, result.CacheDiagnostics != nil && result.CacheDiagnostics.CompactionTrigger)
			}
			require.NotNil(t, result.CacheDiagnostics)
			require.NotEmpty(t, result.CacheDiagnostics.PrefixHash)
			require.Equal(t, svc.cacheDiagnosticsForKey(17, sent), result.CacheDiagnostics)
			if len(tc.replies) > 1 {
				require.NotEqual(t, svc.cacheDiagnosticsForKey(17, upstream.bodies[0]), result.CacheDiagnostics)
			}
			if tc.path != tc.outbound {
				require.NotEqual(t, svc.cacheDiagnosticsForKey(17, payload), result.CacheDiagnostics)
			}
		})
	}
}

func TestOpenAICacheDiagnosticsWSPassthroughPerTurn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	upstream := newStagedPassthroughConn()
	cfg := passthroughLifecycleConfig()
	cfg.JWT.Secret = "test-secret"
	svc := newPassthroughLifecycleService(cfg, upstream)
	results := make(chan *OpenAIForwardResult, 2)
	server, serverErr := startPassthroughLifecycleServerWithHooks(t, ctx, svc, passthroughLifecycleAccount(), func(c *gin.Context) *OpenAIWSIngressHooks {
		c.Set("api_key", &APIKey{ID: 19})
		return &OpenAIWSIngressHooks{AfterTurn: func(_ int, r *OpenAIForwardResult, _ error) { results <- r }}
	})
	defer server.Close()
	client := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-5.1","input":"first","prompt_cache_key":"key-a"}`)
	defer func() { _ = client.CloseNow() }()
	for turn := 1; turn <= 2; turn++ {
		if turn == 2 {
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","input":[{"type":"compaction_trigger"}]}`)))
		}
		sent := requirePassthroughUpstreamWrite(t, upstream, 3*time.Second)
		upstream.Send(fmt.Sprintf(`{"type":"response.completed","response":{"id":"resp_%d","model":"gpt-5.1","usage":{"input_tokens":12,"output_tokens":2}}}`, turn))
		_, err := readPassthroughLifecycleFrame(t, client, 3*time.Second)
		require.NoError(t, err)
		select {
		case result := <-results:
			require.NotNil(t, result)
			require.NotNil(t, result.CacheDiagnostics)
			require.Equal(t, svc.cacheDiagnosticsForKey(19, sent), result.CacheDiagnostics)
			require.Equal(t, turn == 2, result.CacheDiagnostics.CompactionTrigger)
			require.Equal(t, turn == 1, result.CacheDiagnostics.PromptCacheKeyHash != "")
		case <-ctx.Done():
			t.Fatal("missing turn result")
		}
	}
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case <-serverErr:
	case <-ctx.Done():
		t.Fatal("relay did not close")
	}
}

func TestOpenAICacheDiagnosticsWireEncoding(t *testing.T) {
	svc := diagnosticTestService()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("api_key", &APIKey{ID: 41})
	original := []byte(`{"model":"gpt-6.3-astra","input": [ {"role": "user", "content": "<hi>"} ]}`)
	req := newCodexUpstreamTestRequest(t, chatgptCodexURL, original)
	var wire openAITextWireBody
	wire.observe(req)
	require.Equal(t, svc.cacheDiagnosticsForRequest(c, original), wire.diagnostics(svc, c))
	wire.smartWS = true
	require.Equal(t, svc.cacheDiagnosticsForRequest(c, []byte(`{"input":[{"role":"user","content":"<hi>"}]}`)), wire.diagnostics(svc, c))
	require.Equal(t, svc.cacheDiagnosticsForRequest(c, []byte(`{"input":[{"role":"user","content":"\u003chi\u003e"}]}`)), svc.cacheDiagnosticsForWSJSON(c, json.RawMessage(original), true))
	wire.size++
	require.Nil(t, wire.diagnostics(svc, c), "reject a partial body")
	_, err := svc.doOpenAIUpstreamObserved(nil, "", nil, &wire)
	require.Error(t, err)
	require.Nil(t, wire.getBody, "no previous attempt on an unsuccessful retry")
	require.Equal(t, original, readRequestBody(t, req.Body), "diagnostics must leave the actual request readable")
}
