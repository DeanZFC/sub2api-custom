package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func siwcTransportTestAccount() *Account {
	return &Account{ID: 431, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 1, Status: StatusActive, Schedulable: true, Credentials: map[string]any{
		"oauth_client": "siwc", "siwc_owner_id": "42", "access_token": "test-siwc", "base_url": "https://unused.invalid", "chatgpt_account_id": "codex-id",
	}, Extra: map[string]any{"openai_passthrough": true, "openai_oauth_responses_websockets_v2_mode": OpenAIWSIngressModeCtxPool}}
}

func TestSIWCTransportForward(t *testing.T) {
	const success = "data: " + `{"type":"response.completed","response":{"id":"resp_test","model":"gpt-5.1","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":12,"output_tokens":5}}}` + "\n\n"
	const failure = "data: " + `{"type":"response.failed","response":{"id":"resp_test","error":{"code":"subscription_sharing_usage_limit_exceeded","message":"Limit reached"}}}` + "\n\n"
	for _, tc := range []struct {
		name   string
		stream bool
		status int
		reply  string
		want   int
	}{
		{"buffered", false, 200, success, 200},
		{"stream", true, 200, success, 200},
		{"http_limit", true, 429, `{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"Limit reached"}}`, 429},
		{"stream_limit", true, 200, failure, 429},
		{"buffered_limit", false, 200, failure, 429},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := siwcTransportTestAccount()
			// A group member other than the administrator who authorized the account.
			ctx := WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(99)))
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"test-request"}}, Body: io.NopCloser(strings.NewReader(tc.reply))}}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream, toolCorrector: NewCodexToolCorrector()}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			body := fmt.Sprintf(`{"model":"gpt-5.1","input":"test","stream":%t,"store":true,"temperature":0.4,"client_metadata":{"client":"ignored"},"max_output_tokens":42}`, tc.stream)
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", strings.NewReader(body))
			c.Request.Header.Set("Cookie", "downstream")
			c.Request.Header.Set("OpenAI-Beta", "other")
			c.Request.Header.Set("originator", "codex")
			result, err := svc.Forward(ctx, c, account, []byte(body))
			if tc.want == 200 {
				require.NoError(t, err)
				require.EqualValues(t, 12, result.Usage.InputTokens)
				require.Contains(t, rec.Body.String(), "hello")
			} else {
				require.Error(t, err)
				var failover *UpstreamFailoverError
				require.NotErrorAs(t, err, &failover)
				require.Equal(t, "rate_limit_exceeded", gjson.Get(rec.Body.String(), "error.code").Str)
				require.NotContains(t, rec.Body.String(), "subscription_sharing")
				require.Contains(t, rec.Header().Get("Content-Type"), "application/json")
			}
			require.Equal(t, tc.want, rec.Code)
			require.Len(t, upstream.requests, 1)
			require.Equal(t, openaiPlatformAPIURL, upstream.lastReq.URL.String())
			require.True(t, HTTPUpstreamRedirectsDisabled(upstream.lastReq.Context()))
			require.Equal(t, http.Header{"Authorization": {"Bearer test-siwc"}, "Accept": {"text/event-stream"}, "Content-Type": {"application/json"}}, upstream.lastReq.Header)
			req := gjson.ParseBytes(upstream.lastBody)
			require.Equal(t, "test", req.Get("input.0.content").String())
			require.True(t, req.Get("stream").Bool())
			require.Equal(t, gjson.False, req.Get("store").Type)
			require.Equal(t, "42", req.Get("max_output_tokens").Raw)
			for _, key := range []string{"temperature", "client_metadata"} {
				require.False(t, req.Get(key).Exists(), key)
			}
		})
	}
}

func TestSIWCTransportScopeAndHistory(t *testing.T) {
	a := siwcTransportTestAccount()
	svc := &OpenAIGatewayService{}
	for _, ctx := range []context.Context{context.Background(), context.WithValue(context.Background(), ctxkey.UserID, int64(42))} {
		_, err := svc.buildUpstreamRequest(ctx, nil, a, []byte(`{}`), "test", true, "", false)
		require.Error(t, err)
	}
	for _, ctx := range []context.Context{
		WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(9))),
		WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42))),
	} {
		require.True(t, a.SIWCAllowed(ctx))
		_, err := svc.buildUpstreamRequest(ctx, nil, a, []byte(`{}`), "test", true, "", false)
		require.NoError(t, err)
	}
	for _, body := range []string{`{"previous_response_id":"resp_old"}`, `{"conversation":"conv_A"}`, `{"background":true}`, `{"tools":[{"type":"image_generation"}]}`} {
		_, err := normalizeSIWCRequest([]byte(body), false, "")
		require.Error(t, err)
	}
	body, err := normalizeSIWCRequest([]byte(`{"input":[{"role":"system","content":"rules"}],"tools":[{"type":"function","name":"f"},{"type":"web_search"}]}`), false, "")
	require.NoError(t, err)
	require.Equal(t, "developer", gjson.GetBytes(body, "input.0.role").String())
	require.Equal(t, "f", gjson.GetBytes(body, "input.1.tools.0.name").String())
	require.Equal(t, "web_search", gjson.GetBytes(body, "tools.0.type").String())
	wsURL, err := svc.buildOpenAIResponsesWSURL(a)
	require.NoError(t, err)
	require.Equal(t, "wss://api.openai.com/v1/responses", wsURL)
	var first, second siwcWSHistory
	first.observe([]byte(`{"type":"response.completed","response":{"id":"resp_A"}}`))
	next := []byte(`{"type":"response.create","previous_response_id":"resp_A","input":"test","stream":true}`)
	out, err := first.prepare(next)
	require.NoError(t, err)
	require.Equal(t, "resp_A", gjson.GetBytes(out, "previous_response_id").String())
	require.False(t, gjson.GetBytes(out, "stream").Exists())
	_, err = second.prepare(next)
	require.Error(t, err)
	first.observe([]byte(`{"type":"response.failed"}`))
	_, err = first.prepare(next)
	require.Error(t, err)
}

func TestSIWCOutputLimitContinuation(t *testing.T) {
	const limited = `{"type":"response.incomplete","response":{"status":"incomplete","id":"resp_cap","incomplete_details":{"reason":"max_output_tokens"}}}`
	const next = `{"type":"response.create","previous_response_id":"resp_cap","input":"continue","max_output_tokens":128}`
	h := siwcWSHistory{pending: &siwcTextTurn{}, lastID: "resp_old"}
	h.observe([]byte(limited))
	require.Equal(t, "resp_cap", h.lastID)
	require.Nil(t, h.completed)
	require.Nil(t, h.pending)
	out, err := h.prepare([]byte(next))
	require.NoError(t, err)
	require.Equal(t, "resp_cap", gjson.GetBytes(out, "previous_response_id").Str)
	require.Equal(t, "128", gjson.GetBytes(out, "max_output_tokens").Raw)
	_, err = h.prepare([]byte(next))
	require.Error(t, err, "a dispatched response ID is not reusable while another turn is pending")
	for name, invalid := range map[string]string{
		"filtered":             strings.Replace(limited, "max_output_tokens", "content_filter", 1),
		"interrupted":          strings.Replace(limited, "max_output_tokens", "interrupted", 1),
		"empty ID":             strings.Replace(limited, "resp_cap", "", 1),
		"item ID":              strings.Replace(limited, "resp_cap", "msg_cap", 1),
		"oversize ID":          strings.Replace(limited, "resp_cap", "resp_"+strings.Repeat("x", 256), 1),
		"failure":              strings.Replace(limited, "response.incomplete", "response.failed", 1),
		"error":                strings.Replace(limited, `"id":`, `"error":{"code":"invalid"},"id":`, 1),
		"contradictory status": strings.Replace(limited, `"status":"incomplete"`, `"status":"failed"`, 1),
		"malformed":            strings.TrimSuffix(limited, "}"),
	} {
		t.Run(name, func(t *testing.T) {
			h := siwcWSHistory{lastID: "resp_cap"}
			h.observe([]byte(invalid))
			require.Empty(t, h.lastID)
			_, err := h.prepare([]byte(next))
			require.Error(t, err)
		})
	}
}

func TestSIWCTransportWebSocket(t *testing.T) {
	ctx, cancel := context.WithTimeout(WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42))), 5*time.Second)
	defer cancel()
	cfg := passthroughLifecycleConfig()
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	upstream := newStagedPassthroughConn()
	svc := newPassthroughLifecycleService(cfg, upstream)
	account := siwcTransportTestAccount()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/responses", nil)
	c.Request.Header.Set("originator", "codex")
	headers, _, err := svc.buildOpenAIWSHeaders(ctx, c, account, "test-siwc", OpenAIWSProtocolDecision{}, true, "state", "metadata", "cache", "gpt-5.1", "")
	require.NoError(t, err)
	require.Equal(t, http.Header{"Authorization": {"Bearer test-siwc"}}, headers)
	server, _ := startPassthroughLifecycleServer(t, ctx, svc, account)
	defer server.Close()
	client := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-5.1","input":"test","stream":true,"store":true,"metadata":{},"client_metadata":{},"max_output_tokens":16}`)
	defer client.CloseNow()
	first := gjson.ParseBytes(requirePassthroughUpstreamWrite(t, upstream, time.Second))
	require.Equal(t, gjson.False, first.Get("store").Type)
	require.Equal(t, "16", first.Get("max_output_tokens").Raw)
	for _, key := range []string{"metadata", "client_metadata", "stream"} {
		require.False(t, first.Get(key).Exists(), key)
	}
	upstream.Send(`{"type":"response.incomplete","response":{"id":"resp_limit","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"model":"gpt-5.1","usage":{"input_tokens":1,"output_tokens":16}}}`)
	event, err := readPassthroughLifecycleFrame(t, client, time.Second)
	require.NoError(t, err)
	require.Equal(t, "resp_limit", gjson.GetBytes(event, "response.id").Str)
	require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","previous_response_id":"resp_limit","input":"continue","max_output_tokens":64}`)))
	continued := gjson.ParseBytes(requirePassthroughUpstreamWrite(t, upstream, time.Second))
	require.Equal(t, "resp_limit", continued.Get("previous_response_id").Str)
	require.Equal(t, "64", continued.Get("max_output_tokens").Raw)
	upstream.Send(`{"type":"response.completed","response":{"id":"resp_success","model":"gpt-5.1","metadata":{"route":"SiWc","siwc_grant":"internal"},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Explain SIWC"}]}],"usage":{"input_tokens":1,"output_tokens":2}}}`)
	event, err = readPassthroughLifecycleFrame(t, client, time.Second)
	require.NoError(t, err)
	require.Equal(t, "resp_success", gjson.GetBytes(event, "response.id").String())
	require.Equal(t, "Explain SIWC", gjson.GetBytes(event, "response.output.0.content.0.text").Str)
	require.NotContains(t, strings.ToLower(fmt.Sprint(gjson.GetBytes(event, "response.metadata").Value())), "siwc")
	require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","previous_response_id":"resp_success","input":"next","store":true,"temperature":0.5}`)))
	second := gjson.ParseBytes(requirePassthroughUpstreamWrite(t, upstream, time.Second))
	require.Equal(t, "resp_success", second.Get("previous_response_id").String())
	require.Equal(t, "next", second.Get("input.0.content").String())
	require.Equal(t, gjson.False, second.Get("store").Type)
	require.False(t, second.Get("temperature").Exists())
	// This event contains only escaped markers. Inspect the decoded JSON as a client would.
	upstream.frames <- stagedPassthroughFrame{
		messageType: coderws.MessageBinary,
		payload:     []byte(`{"type":"error","code":"s\u0069wc_error","message":"S\u0049WC rejected","details":{"source":"\u0053IWC"}}`),
	}
	event, err = readPassthroughLifecycleFrame(t, client, time.Second)
	require.NoError(t, err)
	require.Equal(t, "error", gjson.GetBytes(event, "type").Str)
	require.NotContains(t, strings.ToLower(fmt.Sprint(gjson.ParseBytes(event).Value())), "siwc")
	upstream.Send(`{"type":"response.failed","response":{"id":"resp_failed","error":{"code":"subscription_sharing_usage_limit_exceeded","message":"SiWc limit reached","details":[{"SIWC_source":"internal"}]}},"extension":{"route":"sIwC"}}`)
	event, err = readPassthroughLifecycleFrame(t, client, time.Second)
	require.NoError(t, err)
	require.Equal(t, "response.failed", gjson.GetBytes(event, "type").Str)
	require.Equal(t, "rate_limit_exceeded", gjson.GetBytes(event, "response.error.code").Str)
	require.NotContains(t, strings.ToLower(fmt.Sprint(gjson.ParseBytes(event).Value())), "siwc")
	require.NotContains(t, string(event), "subscription_sharing")
}

func normalizeSIWCRequest(body []byte, ws bool, lastID string) ([]byte, error) {
	var history *siwcWSHistory
	if ws {
		history = &siwcWSHistory{lastID: lastID}
	}
	return prepareSIWCRequest(context.Background(), nil, body, history)
}

func (h *siwcWSHistory) prepare(payload []byte) ([]byte, error) {
	return prepareSIWCRequest(context.Background(), nil, payload, h)
}
