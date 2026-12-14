package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Keep the route marker for the normal response affinity lifetime, including
// after a socket dies. An expired SIWC chain must never become an API-key call.
func (s *OpenAIGatewayService) SIWCResponseAccount(ctx context.Context, groupID int64, responseID string) int64 {
	if s == nil || !openAIResponseIDPattern.MatchString(responseID) {
		return 0
	}
	id, _ := s.getOpenAIWSStateStore().GetResponseAccount(ctx, groupID, "siwc:"+responseID)
	return id
}

type siwcSocketScope struct {
	account, group, user, key int64
	auth, route               [32]byte
}

func siwcScope(ctx context.Context, c *gin.Context, account *Account, token, proxy string) siwcSocketScope {
	user, _ := ctx.Value(ctxkey.UserID).(int64)
	return siwcSocketScope{
		account: account.ID, group: getOpenAIGroupIDFromContext(c), user: user, key: getAPIKeyIDFromContext(c),
		auth: sha256.Sum256([]byte(token)), route: sha256.Sum256([]byte(proxy)),
	}
}

func (k siwcSocketScope) valid() bool { return k.user > 0 && k.key > 0 && k.account > 0 }

var errSIWCContinuation = errors.New("Original connection unavailable or response ID superseded. Resend full input without previous_response_id.")
var errSIWCFrameTooLarge = errors.New("Request exceeds the WebSocket message limit. Reduce the input size and retry.")

// Only sockets with an acknowledged terminal response are discoverable. A
// single mutex serializes checkout against another turn on an attached WS.
// The idle registry never retains a gin context, bearer token or request body.
type siwcSocketRegistry struct {
	mu     sync.Mutex
	idle   map[int64]map[*siwcSocketLease]struct{}
	closed bool
}

type siwcSocketLease struct {
	registry *siwcSocketRegistry
	socket   *openAIWSConn
	scope    siwcSocketScope
	session  string
	ready    chan struct{}
	lost     chan struct{}
	// Guarded by registry.mu.
	id          string // public continuation key
	upstreamID  string // populated only if a response ID was aliased
	searchCalls siwcSearchCalls
	parked      time.Time
	expires     time.Time
	timer       *time.Timer
	attached    bool
	active      bool
}

func (s *OpenAIGatewayService) newSIWCLease(conn openAIWSClientConn, headers http.Header, scope siwcSocketScope, session string) *siwcSocketLease {
	// Reuse the existing coder/websocket reader loop for idle ping handling.
	// No SIWC socket is ever placed in the shared Codex pool.
	filtered := make(http.Header)
	for _, key := range []string{"X-Request-Id", "Retry-After", openAIWSMaxMessageBytesHeader} {
		if value := headers.Get(key); value != "" {
			filtered.Set(key, value)
		}
	}
	socket := newOpenAIWSConn("siwc", scope.account, conn, filtered)
	return s.siwcSockets.lease(socket, scope, session)
}

func (r *siwcSocketRegistry) lease(socket *openAIWSConn, scope siwcSocketScope, session string) *siwcSocketLease {
	return &siwcSocketLease{
		registry: r, socket: socket, scope: scope, session: strings.Clone(session),
		ready: make(chan struct{}, 1), lost: make(chan struct{}), attached: true,
	}
}

// No response ID means a full new turn. Reuse only an explicitly identified
// idle HTTP session. Taking over a live downstream requires its latest ID.
func (r *siwcSocketRegistry) take(scope siwcSocketScope, session, previous string, frameBytes int, sources ...siwcSearchSource) (*siwcSocketLease, error) {
	if scope.valid() && (previous != "" || session != "") {
		r.mu.Lock()
		selected := r.findLocked(scope, session, previous)
		// A competing HTTP or WS turn may have claimed the original lease
		// after search validation. Even a reused response ID must not match.
		if len(sources) != 0 && sources[0].lease != nil &&
			(selected != sources[0].lease || selected.parked != sources[0].parked) {
			r.mu.Unlock()
			return nil, errSIWCContinuation
		}
		if selected != nil {
			// Check before changing ownership so a smaller retry can still
			// use the last acknowledged response on the original socket.
			if previous != "" && selected.upstreamID != "" {
				frameBytes += len(selected.upstreamID) - len(previous)
			}
			if limit, ok := parseOpenAIWSMaxMessageBytes(selected.socket.handshakeHeaders); ok && int64(frameBytes) > limit {
				r.mu.Unlock()
				return nil, errSIWCFrameTooLarge
			}
			selected.unparkLocked()
			close(selected.lost)
			if session == "" {
				session = selected.session
			}
		}
		r.mu.Unlock()
		if selected != nil {
			next := r.lease(selected.socket, scope, session)
			if previous != "" {
				next.upstreamID = selected.upstreamID
			}
			return next, nil
		}
	}
	if previous != "" {
		return nil, errSIWCContinuation
	}
	return nil, nil
}

func (r *siwcSocketRegistry) findLocked(scope siwcSocketScope, session, previous string) *siwcSocketLease {
	var selected *siwcSocketLease
	now := time.Now()
	for l := range r.idle[scope.account] {
		if l.scope != scope || !now.Before(l.expires) || l.socket.isClosed() || l.socket.readerLoopPending() {
			continue
		}
		if previous != "" {
			if previous != l.id {
				continue
			}
			if selected != nil {
				return nil // ambiguous response ID, never guess which socket to resume
			}
		} else if l.attached || session != l.session {
			continue
		}
		if selected == nil || selected.parked.Before(l.parked) {
			selected = l
		}
	}
	return selected
}

func (l *siwcSocketLease) unparkLocked() {
	bucket := l.registry.idle[l.scope.account]
	delete(bucket, l)
	if len(bucket) == 0 {
		delete(l.registry.idle, l.scope.account)
	}
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	l.id = ""
	l.searchCalls = nil
}

func (l *siwcSocketLease) retiredLocked() bool {
	select {
	case <-l.lost:
		return true
	default:
		return false
	}
}

func (l *siwcSocketLease) expire(parked time.Time) {
	r := l.registry
	r.mu.Lock()
	if l.timer == nil || l.parked != parked || l.retiredLocked() {
		r.mu.Unlock()
		return
	}
	l.unparkLocked()
	close(l.lost)
	r.mu.Unlock()
	l.socket.abort()
}

func (s *OpenAIGatewayService) parkSIWC(l *siwcSocketLease, id string) {
	r := l.registry
	r.mu.Lock()
	l.active = false

	if id == "" || !l.scope.valid() || l.retiredLocked() || !l.attached || r.closed || l.socket.isClosed() {
		r.mu.Unlock()
		return
	}
	limit := 12
	if s.cfg != nil && s.cfg.Gateway.OpenAIWS.MaxIdlePerAccount > 0 {
		limit = s.cfg.Gateway.OpenAIWS.MaxIdlePerAccount
	}
	ttl := s.openAIWSIngressInterTurnIdleTimeout()
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	ttl = min(ttl, s.openAIWSResponseStickyTTL(), openAIWSConnMaxAge-l.socket.age(time.Now()))
	if ttl <= 0 {
		r.mu.Unlock()
		return
	}
	if r.idle == nil {
		r.idle = make(map[int64]map[*siwcSocketLease]struct{})
	}
	bucket := r.idle[l.scope.account]
	if bucket == nil {
		bucket = make(map[*siwcSocketLease]struct{})
	}
	var oldest *siwcSocketLease
	if len(bucket) >= limit {
		for other := range bucket {
			if oldest == nil || other.parked.Before(oldest.parked) {
				oldest = other
			}
		}
		oldest.unparkLocked()
		close(oldest.lost)
	}
	l.id = OpenAIClientResponseID(id)
	if l.id != id {
		l.upstreamID = id
	}
	l.parked = time.Now()
	l.expires = l.parked.Add(ttl)
	bucket[l] = struct{}{}
	r.idle[l.scope.account] = bucket
	parked := l.parked
	l.timer = time.AfterFunc(ttl, func() { l.expire(parked) })
	r.mu.Unlock()
	if oldest != nil {
		oldest.socket.abort()
	}
}

func (r *siwcSocketRegistry) close() {
	r.mu.Lock()
	r.closed = true
	var sockets []*openAIWSConn
	for _, bucket := range r.idle {
		for l := range bucket {
			l.unparkLocked()
			close(l.lost)
			sockets = append(sockets, l.socket)
		}
	}
	r.mu.Unlock()
	for _, socket := range sockets {
		socket.abort()
	}
}

// The relay can wait for the next event while a different downstream takes
// ownership. Block outside the physical reader until this lease sends a turn.
func (l *siwcSocketLease) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	for {
		l.registry.mu.Lock()
		read := l.active && !l.retiredLocked()
		l.registry.mu.Unlock()
		if read {
			data, err := l.socket.readMessage(ctx)
			return coderws.MessageText, data, err
		}
		select {
		case <-ctx.Done():
			return coderws.MessageText, nil, ctx.Err()
		case <-l.lost:
			return coderws.MessageText, nil, coderws.CloseError{Code: coderws.StatusNormalClosure, Reason: "Connection released"}
		case <-l.socket.closedCh:
			return coderws.MessageText, nil, errOpenAIWSConnClosed
		case <-l.ready:
		}
	}
}

func (l *siwcSocketLease) ReadMessage(ctx context.Context) ([]byte, error) {
	_, data, err := l.ReadFrame(ctx)
	return data, err
}

func (l *siwcSocketLease) WriteFrame(ctx context.Context, kind coderws.MessageType, frame []byte) error {
	r := l.registry
	r.mu.Lock()
	if l.retiredLocked() || !l.attached || l.active || r.closed || l.socket.isClosed() {
		r.mu.Unlock()
		return errSIWCContinuation
	}
	original := l.upstreamID
	l.upstreamID = ""
	l.unparkLocked()
	l.active = true
	r.mu.Unlock()
	if original != "" && siwcPreviousID(frame) == OpenAIClientResponseID(original) {
		var err error
		frame, err = setPreviousResponseIDToRawPayload(frame, original)
		if err != nil {
			return err
		}
	}
	select {
	case l.ready <- struct{}{}:
	default:
	}
	if raw, ok := l.socket.ws.(openaiwsv2.FrameConn); ok {
		return raw.WriteFrame(ctx, kind, frame)
	}
	return l.socket.ws.WriteJSON(ctx, json.RawMessage(frame))
}

func (l *siwcSocketLease) WriteJSON(ctx context.Context, value any) error {
	frame, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return l.WriteFrame(ctx, coderws.MessageText, frame)
}

func (l *siwcSocketLease) Ping(ctx context.Context) error { return l.socket.ws.Ping(ctx) }

func (l *siwcSocketLease) Close() error {
	r := l.registry
	r.mu.Lock()
	l.attached = false
	if l.retiredLocked() || l.timer != nil {
		r.mu.Unlock()
		return nil
	}
	close(l.lost)
	r.mu.Unlock()
	l.socket.abort()
	return nil
}

func siwcPreviousID(body []byte) string {
	return strings.TrimSpace(gjson.GetBytes(body, "previous_response_id").Str)
}
