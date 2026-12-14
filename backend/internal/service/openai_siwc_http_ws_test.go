package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const siwcHTTPCompleted = `{"type":"response.completed","response":{"id":"resp_local","model":"gpt-5.1","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":12,"output_tokens":5}}}`

type siwcHTTPDialer struct {
	conn              openAIWSClientConn
	status            int
	maxFrameBytes     int
	retryAfter        string
	onDial            func()
	calls             int
	headers           http.Header
	url, proxy        string
	redirectsDisabled bool
}

func (d *siwcHTTPDialer) Dial(ctx context.Context, target string, headers http.Header, proxy string) (openAIWSClientConn, int, http.Header, error) {
	d.calls++
	d.url, d.headers, d.proxy = target, headers.Clone(), proxy
	d.redirectsDisabled = HTTPUpstreamRedirectsDisabled(ctx)
	if d.onDial != nil {
		d.onDial()
	}
	response := http.Header{"X-Request-Id": {"req_ws"}, "Set-Cookie": {"hidden"}}
	if d.retryAfter != "" {
		response.Set("Retry-After", d.retryAfter)
	}
	if d.maxFrameBytes > 0 {
		response.Set(openAIWSMaxMessageBytesHeader, strconv.Itoa(d.maxFrameBytes))
	}
	if d.status != 0 || d.conn == nil {
		return nil, d.status, response, &openAIWSHandshakeError{Err: errors.New("handshake failed"), Body: []byte(`{"error":{"message":"denied","code":"handshake_denied"}}`)}
	}
	return d.conn, http.StatusSwitchingProtocols, response, nil
}

type siwcHTTPWriteFailure struct{ *stagedPassthroughConn }

func (c *siwcHTTPWriteFailure) WriteFrame(context.Context, coderws.MessageType, []byte) error {
	return io.ErrUnexpectedEOF
}

func siwcHTTPFixture() (*OpenAIGatewayService, *siwcHTTPDialer, *stagedPassthroughConn, *httpUpstreamRecorder) {
	cfg := passthroughLifecycleConfig()
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	conn := newStagedPassthroughConn()
	svc := newPassthroughLifecycleService(cfg, conn)
	dial := &siwcHTTPDialer{conn: conn}
	svc.openaiWSPassthroughDialer = dial
	httpFallback := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: " + siwcHTTPCompleted + "\n\n"))}}
	svc.httpUpstream = httpFallback
	return svc, dial, conn, httpFallback
}

func siwcHTTPForward(svc *OpenAIGatewayService, account *Account, stream bool) (*OpenAIForwardResult, *gin.Context, *httptest.ResponseRecorder, error) {
	ctx := WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42)))
	body := fmt.Sprintf(`{"model":"gpt-5.1","input":"hello <&>","stream":%t,"store":true,"temperature":0.5,"max_output_tokens":512,"client_metadata":{"a":"b"},"tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}]}`, stream)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", strings.NewReader(body))
	c.Request.Header.Set("Cookie", "hidden")
	c.Request.Header.Set("OpenAI-Beta", "hidden")
	SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
	result, err := svc.Forward(ctx, c, account, []byte(body))
	return result, c, rec, err
}

func TestSIWCHTTPWebSocket(t *testing.T) {
	for _, stream := range []bool{true, false} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			svc, dial, conn, fallback := siwcHTTPFixture()
			account := siwcTransportTestAccount()
			account.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModePassthrough
			account.ProxyID, account.Proxy = new(int64), &Proxy{ID: 12, Protocol: "http", Host: "127.0.0.1", Port: 8123}
			*account.ProxyID = account.Proxy.ID
			conn.Send(`{"type":"response.created","response":{"id":"resp_local"}}`)
			conn.Send("{\n\"type\":\"response.output_text.delta\",\"delta\":\"hello\"\n}")
			conn.Send(siwcHTTPCompleted)
			result, c, rec, err := siwcHTTPForward(svc, account, stream)
			require.NoError(t, err)
			require.Equal(t, 1, dial.calls)
			require.True(t, dial.redirectsDisabled)
			require.Equal(t, "wss://api.openai.com/v1/responses", dial.url)
			require.Equal(t, account.Proxy.URL(), dial.proxy)
			require.Equal(t, http.Header{"Authorization": {"Bearer test-siwc"}}, dial.headers)
			require.Empty(t, fallback.requests)
			require.Equal(t, "siwc_http_to_ws", c.GetString("openai_ws_transport_reason"))
			require.Equal(t, "req_ws", result.RequestID)
			require.Equal(t, "resp_local", result.ResponseID)
			require.EqualValues(t, 12, result.Usage.InputTokens)
			require.EqualValues(t, 5, result.Usage.OutputTokens)
			require.Equal(t, stream, result.Stream)
			require.False(t, result.OpenAIWSMode, "the client is still HTTP")
			require.Empty(t, rec.Header().Get("Set-Cookie"))
			require.Contains(t, rec.Body.String(), "hello")
			if stream {
				require.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
				require.Contains(t, rec.Body.String(), "response.output_text.delta")
			} else {
				require.Contains(t, rec.Header().Get("Content-Type"), "application/json")
				require.Equal(t, "hello", gjson.Get(rec.Body.String(), "output.0.content.0.text").Str)
			}
			require.Len(t, conn.writes, 1)
			frame := gjson.ParseBytes(<-conn.writes)
			require.Equal(t, "response.create", frame.Get("type").Str)
			require.Equal(t, "hello <&>", frame.Get("input.0.content").Str)
			require.Equal(t, "lookup", frame.Get("input.1.tools.0.name").Str)
			require.Equal(t, gjson.False, frame.Get("store").Type)
			require.Equal(t, "512", frame.Get("max_output_tokens").Raw)
			for _, field := range []string{"stream", "temperature", "client_metadata", "previous_response_id"} {
				require.False(t, frame.Get(field).Exists(), field)
			}
			select {
			case <-conn.closed:
			default:
				t.Fatal("upstream socket left open")
			}
		})
	}
}

// Substitute only the destination so the real client handles the WS handshake,
// frame encoding, and socket lifecycle without contacting an external API.
type siwcLoopbackDialer struct{ url string }

func (d siwcLoopbackDialer) Dial(ctx context.Context, _ string, headers http.Header, proxy string) (openAIWSClientConn, int, http.Header, error) {
	return newDefaultOpenAIWSClientDialer().Dial(ctx, d.url, headers, proxy)
}

func TestSIWCHTTPWebSocketLoopback(t *testing.T) {
	frames := make(chan []byte, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-siwc" || r.Header.Get("Cookie") != "" {
			http.Error(w, "unexpected headers", http.StatusForbidden)
			return
		}
		conn, err := coderws.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		kind, frame, err := conn.Read(ctx)
		if err != nil || kind != coderws.MessageText {
			return
		}
		frames <- frame
		for _, event := range []string{`{"type":"response.output_text.delta","delta":"hello"}`, siwcHTTPCompleted} {
			if err := conn.Write(ctx, coderws.MessageText, []byte(event)); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	for _, stream := range []bool{true, false} {
		svc, _, _, fallback := siwcHTTPFixture()
		svc.openaiWSPassthroughDialer = siwcLoopbackDialer{url: "ws" + strings.TrimPrefix(server.URL, "http")}
		result, _, rec, err := siwcHTTPForward(svc, siwcTransportTestAccount(), stream)
		require.NoError(t, err)
		require.Empty(t, fallback.requests)
		require.Equal(t, "resp_local", result.ResponseID)
		require.EqualValues(t, 5, result.Usage.OutputTokens)
		require.Equal(t, stream, strings.Contains(rec.Body.String(), "response.output_text.delta"))
		require.Len(t, frames, 1)
		require.Equal(t, "response.create", gjson.GetBytes(<-frames, "type").Str)
	}
}

func TestSIWCHTTPWebSocketDoesNotChangeOtherAccounts(t *testing.T) {
	for _, accountType := range []string{AccountTypeOAuth, AccountTypeAPIKey} {
		t.Run(accountType, func(t *testing.T) {
			svc, dial, _, fallback := siwcHTTPFixture()
			account := &Account{
				ID: 301, Type: accountType, Platform: PlatformOpenAI, Concurrency: 1,
				Credentials: map[string]any{"access_token": "test-oauth", "api_key": "test-key"},
				Extra:       map[string]any{"responses_websockets_v2_enabled": true},
			}
			require.Equal(t, OpenAIUpstreamTransportResponsesWebsocketV2, svc.getOpenAIWSProtocolResolver().Resolve(account).Transport)
			result, c, _, err := siwcHTTPForward(svc, account, false)
			require.NoError(t, err)
			require.False(t, result.OpenAIWSMode)
			require.Zero(t, dial.calls)
			require.Len(t, fallback.requests, 1)
			require.Equal(t, string(OpenAIUpstreamTransportHTTPSSE), c.GetString("openai_ws_transport_decision"))
		})
	}
}

func TestSIWCHTTPWebSocketClientDisconnect(t *testing.T) {
	for _, stage := range []string{"during_dial", "after_output"} {
		t.Run(stage, func(t *testing.T) {
			svc, dial, conn, fallback := siwcHTTPFixture()
			ctx, cancel := context.WithCancel(WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42))))
			defer cancel()
			writer := &cancelOnFirstWriteResponseWriter{cancel: cancel}
			c, _ := gin.CreateTestContext(writer)
			body := `{"model":"gpt-5.1","input":"hello","stream":true}`
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", strings.NewReader(body))
			SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
			if stage == "during_dial" {
				dial.onDial = cancel
			} else {
				conn.Send(`{"type":"response.output_text.delta","delta":"hello"}`)
				conn.Send(siwcHTTPCompleted)
			}
			result, err := svc.Forward(ctx, c, siwcTransportTestAccount(), []byte(body))
			require.ErrorIs(t, ctx.Err(), context.Canceled)
			require.Empty(t, fallback.requests)
			require.Equal(t, 1, dial.calls)
			if stage == "during_dial" {
				require.ErrorIs(t, err, context.Canceled)
				require.Empty(t, conn.writes)
			} else {
				require.NoError(t, err)
				require.Len(t, conn.writes, 1)
				require.EqualValues(t, 5, result.Usage.OutputTokens)
			}
			select {
			case <-conn.closed:
			default:
				t.Fatal("upstream socket left open")
			}
		})
	}
}

func TestSIWCHTTPWebSocketFallback(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dials int
	}{
		{"global_off", 0}, {"oauth_off", 0}, {"account_off", 0}, {"force_http", 0},
		{"size_threshold", 0}, {"unsupported", 1}, {"dial_failed", 1}, {"small_frame_limit", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, dial, conn, fallback := siwcHTTPFixture()
			account := siwcTransportTestAccount()
			switch tc.name {
			case "global_off":
				svc.cfg.Gateway.OpenAIWS.Enabled = false
			case "oauth_off":
				svc.cfg.Gateway.OpenAIWS.OAuthEnabled = false
			case "account_off":
				account.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModeOff
			case "force_http":
				account.Extra["openai_ws_force_http"] = true
			case "size_threshold":
				svc.cfg.Gateway.OpenAIWS.HTTPBridgeThresholdBytes = 16
			case "unsupported":
				dial.status = http.StatusUpgradeRequired
			case "dial_failed":
				dial.conn = nil
			case "small_frame_limit":
				dial.maxFrameBytes = 12
			}
			result, c, _, err := siwcHTTPForward(svc, account, false)
			require.NoError(t, err)
			require.EqualValues(t, 12, result.Usage.InputTokens)
			require.Equal(t, "siwc_http", c.GetString("openai_ws_transport_reason"))
			require.Equal(t, tc.dials, dial.calls)
			require.Empty(t, conn.writes)
			require.Len(t, fallback.requests, 1)
			require.Equal(t, "hello <&>", gjson.GetBytes(fallback.lastBody, "input.0.content").Str)
			require.True(t, gjson.GetBytes(fallback.lastBody, "stream").Bool())
			require.False(t, gjson.GetBytes(fallback.lastBody, "type").Exists())
		})
	}
}

func TestSIWCHTTPWebSocketNoReplay(t *testing.T) {
	for _, tc := range []string{"forbidden", "handshake_limit", "stream_limit", "json_limit", "bare_limit", "write_error", "read_error", "invalid_event"} {
		t.Run(tc, func(t *testing.T) {
			svc, dial, conn, fallback := siwcHTTPFixture()
			cooldown := &siwcCooldownRepo{}
			svc.accountRepo = cooldown
			retrySeconds := 37
			switch tc {
			case "forbidden":
				dial.status = 403
			case "handshake_limit":
				dial.status = 429
				dial.retryAfter = "64"
				retrySeconds = 64
			case "stream_limit", "json_limit":
				dial.retryAfter = "64"
				conn.Send(`{"type":"response.failed","response":{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"Limit reached","headers":{"retry-after":"37"}}}}`)
			case "bare_limit":
				conn.Send(`{"type":"error","error":{"code":"rate_limit_exceeded","message":"Limit reached"},"headers":{"Retry-After":"37"}}`)
			case "write_error":
				dial.conn = &siwcHTTPWriteFailure{conn}
			case "read_error":
				conn.Fail(io.ErrUnexpectedEOF)
			case "invalid_event":
				conn.Send(`{"type":"response.created\ndata: invalid"}`)
			}
			_, _, rec, err := siwcHTTPForward(svc, siwcTransportTestAccount(), tc != "json_limit")
			require.Error(t, err)
			var failover *UpstreamFailoverError
			require.NotErrorAs(t, err, &failover)
			require.Equal(t, 1, dial.calls)
			require.Empty(t, fallback.requests)
			if strings.HasSuffix(tc, "_limit") {
				require.Equal(t, 429, rec.Code)
				require.Equal(t, strconv.Itoa(retrySeconds), rec.Header().Get("Retry-After"))
				require.WithinDuration(t, time.Now().Add(time.Duration(retrySeconds)*time.Second), cooldown.deadline, 3*time.Second)
			} else if tc == "forbidden" {
				require.Equal(t, 403, rec.Code)
				require.Contains(t, rec.Body.String(), "handshake_denied")
			}
		})
	}
}
