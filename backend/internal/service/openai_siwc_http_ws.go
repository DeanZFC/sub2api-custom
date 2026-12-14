package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type siwcHTTPClientKey struct{}

type siwcHTTPClient struct {
	ctx               context.Context
	scope             siwcSocketScope
	session, previous string
	prewarm           bool
	lease             *siwcSocketLease
	registry          *siwcSocketRegistry
	searchEnabled     bool
	searchCalls       siwcSearchCalls
	searchSource      siwcSearchSource
	terminalID        atomic.Pointer[string]
	reused            bool
}

// Never degrade a non-generating prewarm to a generation, or send a partial
// conversation to a different upstream connection.
func (client *siwcHTTPClient) fallback(req *http.Request) (*http.Response, bool, error) {
	if client == nil || (!client.prewarm && client.previous == "") {
		return nil, false, nil
	}
	code, message := "unsupported_prewarm", "Prewarming requires an available WebSocket V2 connection."
	if client.previous != "" {
		code, message = "previous_response_not_found", errSIWCContinuation.Error()
	}
	return siwcHTTPRejection(req, http.StatusBadRequest, code, message)
}

func siwcHTTPRejection(req *http.Request, status int, code, message string) (*http.Response, bool, error) {
	payload, _ := json.Marshal(map[string]any{"error": map[string]string{"type": "invalid_request_error", "code": code, "message": message}})
	return &http.Response{Request: req, StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(payload))}, true, nil
}

// trySIWCHTTPWebSocket runs after the SIWC HTTP preflight, including full
// history validation. One lease permits one in-flight request.
// A false handled result leaves the original HTTP request intact for SSE.
func (s *OpenAIGatewayService) trySIWCHTTPWebSocket(req *http.Request, proxyURL string, account *Account) (*http.Response, bool, error) {
	ctx := req.Context()
	client, _ := ctx.Value(siwcHTTPClientKey{}).(*siwcHTTPClient)
	attempt, _ := ctx.Value(groupSmartWSAttemptKey{}).(*groupSmartWSAttempt)
	if client == nil || attempt == nil || !account.IsOpenAISIWC() || !account.SIWCAllowed(ctx) ||
		s.getOpenAIWSProtocolResolver().Resolve(account).Transport != OpenAIUpstreamTransportResponsesWebsocketV2 {
		return client.fallback(req)
	}
	if err := client.ctx.Err(); err != nil {
		return nil, true, err
	}
	limit, _ := s.openAIWSHTTPBridgeThreshold(account)
	if req.GetBody == nil || req.ContentLength <= 0 || req.ContentLength > limit {
		return client.fallback(req)
	}
	budget, release := httputil.WithRequestBodyMemoryScope(ctx)
	defer release()
	if err := httputil.ReserveRequestBodyMemory(budget, 4*(req.ContentLength+32)); err != nil {
		return client.fallback(req)
	}
	body, err := snapshotHTTPRequestBody(req)
	if err != nil {
		return nil, true, err
	}
	// HTTP callers may request a prewarm but cannot substitute a control frame.
	for _, key := range []string{"type", "stream_id"} {
		if gjson.GetBytes(body, key).Exists() {
			return client.fallback(req)
		}
	}
	frame, err := sjson.DeleteBytes(body, "stream")
	if err != nil {
		return nil, true, err
	}
	frame, err = sjson.SetBytes(frame, "type", "response.create")
	if err != nil {
		return nil, true, err
	}
	if int64(len(frame)) > limit {
		return client.fallback(req)
	}
	wsURL, err := s.buildOpenAIResponsesWSURL(account)
	if err != nil {
		return nil, true, err
	}
	var drain time.Duration
	if s.cfg != nil {
		drain = time.Duration(s.cfg.Gateway.StreamDataIntervalTimeout) * time.Second
	}
	upstream, cancel := httputil.NewUpstreamAttemptContext(WithHTTPUpstreamRedirectsDisabled(ctx), drain)
	lease, err := s.siwcSockets.take(client.scope, client.session, client.previous, len(frame), client.searchSource)
	if err != nil {
		cancel()
		if errors.Is(err, errSIWCFrameTooLarge) && (client.previous != "" || client.prewarm) {
			return siwcHTTPRejection(req, http.StatusRequestEntityTooLarge, "request_too_large", err.Error())
		}
		return client.fallback(req)
	}
	var conn openAIWSClientConn
	var status int
	var handshake http.Header
	if lease != nil {
		conn, handshake = lease, lease.socket.handshakeHeaders
		client.reused = true
	} else {
		dialCtx, stopDial := context.WithTimeout(upstream, s.openAIWSDialTimeout())
		stopOnDisconnect := context.AfterFunc(client.ctx, stopDial)
		headers := http.Header{"Authorization": {req.Header.Get("Authorization")}}
		conn, status, handshake, err = s.getOpenAIWSPassthroughDialer().Dial(dialCtx, wsURL, headers, proxyURL)
		stopOnDisconnect()
		stopDial()
	}
	// A disconnected caller must not start a generation on either transport.
	if canceled := errors.Join(client.ctx.Err(), upstream.Err()); canceled != nil {
		cancel()
		if conn != nil {
			closeSIWCSocket(conn)
		}
		return nil, true, canceled
	}
	responseHeaders := make(http.Header)
	for _, name := range []string{"X-Request-Id", "Retry-After"} {
		if value := handshake.Get(name); value != "" {
			responseHeaders.Set(name, value)
		}
	}
	if err != nil || conn == nil {
		cancel()
		if conn != nil {
			closeSIWCSocket(conn)
		}
		switch status {
		case 0, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusUpgradeRequired, http.StatusNotImplemented:
			return client.fallback(req)
		}
		// Authentication and plan errors use the normal SIWC error path.
		if status < 400 || status > 599 {
			status = http.StatusBadGateway
		}
		var rejected *openAIWSHandshakeError
		var payload []byte
		if errors.As(err, &rejected) {
			payload = rejected.Body
		}
		return &http.Response{Request: req, StatusCode: status, Header: responseHeaders, Body: io.NopCloser(bytes.NewReader(payload))}, true, nil
	}
	if maxBytes, ok := parseOpenAIWSMaxMessageBytes(handshake); ok && int64(len(frame)) > maxBytes {
		cancel()
		closeSIWCSocket(conn)
		return client.fallback(req)
	}
	if lease == nil && client.scope.valid() {
		lease = s.newSIWCLease(conn, handshake, client.scope, client.session)
		conn = lease
	}
	// Even a failed write may have delivered the frame. Use Forward's existing
	// replay guard for both write failures and errors while reading events.
	attempt.sent.Store(true)
	writeCtx, stopWrite := context.WithTimeout(upstream, s.openAIWSWriteTimeout())
	if raw, ok := conn.(openaiwsv2.FrameConn); ok {
		err = raw.WriteFrame(writeCtx, coderws.MessageText, frame)
	} else {
		err = conn.WriteJSON(writeCtx, json.RawMessage(frame))
	}
	stopWrite()
	if err != nil {
		cancel()
		closeSIWCSocket(conn)
		return nil, true, finishGroupSmartWSAttempt(attempt, err)
	}
	client.lease = lease
	responseHeaders.Set("Content-Type", "text/event-stream")
	responseHeaders.Set("X-Sub2-Upstream-Transport", "websocket")
	return &http.Response{
		Request: req, StatusCode: http.StatusOK, Header: responseHeaders, ContentLength: -1,
		Body: &siwcHTTPEventBody{client: client, ctx: upstream, cancel: cancel, conn: conn, timeout: s.openAIWSReadTimeout()},
	}, true, nil
}

func closeSIWCSocket(conn openAIWSClientConn) {
	if closer, ok := conn.(openAIWSForceCloser); ok {
		_ = closer.CloseNow()
	} else {
		_ = conn.Close()
	}
}

// A successful upgrade can precede a plan rejection. Prefer the retry hint
// on that specific event, without mutating the handshake or copying other fields.
func siwcHTTPEventHeaders(headers http.Header, payload []byte) http.Header {
	if headers.Get("X-Sub2-Upstream-Transport") != "websocket" {
		return headers
	}
	for _, path := range []string{"response.error.headers", "error.headers", "headers"} {
		var retry string
		gjson.GetBytes(payload, path).ForEach(func(key, value gjson.Result) bool {
			if strings.EqualFold(key.Str, "Retry-After") {
				retry = strings.TrimSpace(value.String())
				return false
			}
			return true
		})
		if retry == "" || len(retry) > 64 || strings.ContainsAny(retry, "\r\n") {
			continue
		}
		out := headers.Clone()
		out.Set("Retry-After", retry)
		now := time.Now()
		if reset := parseRetryAfterResetTime(out, now); reset != nil && reset.After(now) {
			return out
		}
	}
	return headers
}

// Present one event at a time to the existing SSE streaming and aggregation
// handlers. They own usage accounting, model mapping and SIWC plan errors.
type siwcHTTPEventBody struct {
	client  *siwcHTTPClient
	ctx     context.Context
	cancel  context.CancelFunc
	conn    openAIWSClientConn
	timeout time.Duration
	once    sync.Once
	event   bytes.Buffer
	done    bool
}

func (b *siwcHTTPEventBody) Close() error {
	b.once.Do(func() {
		b.cancel()
		if b.client == nil || b.client.lease == nil {
			closeSIWCSocket(b.conn)
		}
	})
	return nil
}

var siwcEventType = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func (b *siwcHTTPEventBody) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if b.event.Len() > 0 {
		return b.event.Read(dst)
	}
	if b.done {
		return 0, io.EOF
	}
	ctx, cancel := context.WithTimeout(b.ctx, b.timeout)
	frame, err := b.conn.ReadMessage(ctx)
	cancel()
	if err != nil {
		return 0, errors.New("upstream WebSocket closed before a terminal event")
	}
	kind := gjson.GetBytes(frame, "type").Str
	if !siwcEventType.MatchString(kind) {
		return 0, errors.New("invalid upstream event type")
	}
	b.event.Reset()
	b.event.WriteString("event: ")
	b.event.WriteString(kind)
	b.event.WriteString("\ndata: ")
	if err := json.Compact(&b.event, frame); err != nil {
		b.event.Reset()
		return 0, errors.New("invalid upstream event")
	}
	b.event.WriteString("\n\n")
	b.done = openAIStreamEventTypeIsTerminal(kind)
	if b.done && b.client != nil && b.client.lease != nil {
		if id := siwcContinuationResponseID(frame); id != "" {
			if b.client.searchEnabled {
				b.client.lease.stageSearchCalls(siwcTerminalSearchCalls(frame))
			}
			b.client.terminalID.Store(&id)
		}
	}
	return b.event.Read(dst)
}
