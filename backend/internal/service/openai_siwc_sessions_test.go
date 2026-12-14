package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const siwcWarmRequest = `{"model":"gpt-5.1","generate":false,"input":[],"stream":true}`
const siwcWarmResponse = `{"type":"response.completed","response":{"id":"resp_warm","status":"completed","output":[]}}`

func siwcSessionTestContext() context.Context {
	return WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42)))
}

func siwcSessionTestOwner(c *gin.Context, key int64) {
	group := int64(19)
	c.Set("api_key", &APIKey{ID: key, UserID: 42, GroupID: &group})
	SetOpenAIHTTPResponseOwner(c, 42, key)
}

func siwcSessionHTTP(s *OpenAIGatewayService, a *Account, key int64, session, body string) (*OpenAIForwardResult, *httptest.ResponseRecorder, error) {
	ctx := siwcSessionTestContext()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", strings.NewReader(body))
	c.Request.Header.Set("session-id", session)
	SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
	siwcSessionTestOwner(c, key)
	result, err := s.Forward(ctx, c, a, []byte(body))
	return result, rec, err
}

func TestSIWCSessionHTTPPrewarmAndResume(t *testing.T) {
	s, dial, conn, fallback := siwcHTTPFixture()
	s.cache = nil
	defer s.CloseOpenAIWSPool()
	a := siwcTransportTestAccount()
	conn.Send(siwcWarmResponse)
	result, rec, err := siwcSessionHTTP(s, a, 12, "", siwcWarmRequest)
	require.NoError(t, err, rec.Body.String())
	require.Equal(t, "resp_warm", result.ResponseID)
	require.Zero(t, result.Usage.OutputTokens)
	require.Contains(t, rec.Body.String(), "response.completed")
	frame := gjson.ParseBytes(requirePassthroughUpstreamWrite(t, conn, time.Second))
	require.Equal(t, gjson.False, frame.Get("generate").Type)
	require.False(t, frame.Get("stream").Exists())
	const follow = `{"model":"gpt-5.1","input":"start","previous_response_id":"resp_warm","max_output_tokens":16}`
	_, rec, err = siwcSessionHTTP(s, a, 13, "", follow)
	require.Error(t, err)
	require.Equal(t, 400, rec.Code)
	require.Empty(t, conn.writes)
	conn.Send(`{"type":"response.incomplete","response":{"id":"resp_short","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[],"usage":{"input_tokens":10,"output_tokens":16}}}`)
	result, rec, err = siwcSessionHTTP(s, a, 12, "", follow)
	require.NoError(t, err, rec.Body.String())
	require.Equal(t, "resp_short", result.ResponseID)
	require.Equal(t, "resp_short", result.RequestID)
	require.EqualValues(t, 16, result.Usage.OutputTokens)
	require.Equal(t, "max_output_tokens", gjson.Get(rec.Body.String(), "incomplete_details.reason").Str)
	frame = gjson.ParseBytes(requirePassthroughUpstreamWrite(t, conn, time.Second))
	require.Equal(t, "resp_warm", frame.Get("previous_response_id").Str)
	require.Equal(t, "16", frame.Get("max_output_tokens").Raw)
	_, rec, err = siwcSessionHTTP(s, a, 12, "", follow)
	require.Error(t, err)
	require.Equal(t, 400, rec.Code)
	require.Contains(t, rec.Body.String(), "previous_response_not_found")
	require.Empty(t, conn.writes)
	conn.Send(siwcHTTPCompleted)
	result, rec, err = siwcSessionHTTP(s, a, 12, "", `{"model":"gpt-5.1","input":"continue","previous_response_id":"resp_short","max_output_tokens":64,"stream":true}`)
	require.NoError(t, err, rec.Body.String())
	require.Equal(t, "resp_local", result.ResponseID)
	frame = gjson.ParseBytes(requirePassthroughUpstreamWrite(t, conn, time.Second))
	require.Equal(t, "resp_short", frame.Get("previous_response_id").Str)
	require.Equal(t, "64", frame.Get("max_output_tokens").Raw)
	require.Equal(t, 1, dial.calls)
	require.Empty(t, fallback.requests)
}

func TestSIWCSessionSwitchDownstream(t *testing.T) {
	s, dial, conn, fallback := siwcHTTPFixture()
	s.cfg.Gateway.OpenAIWS.IngressInterTurnIdleTimeoutSeconds = 10
	s.cache = nil
	defer s.CloseOpenAIWSPool()
	a := siwcTransportTestAccount()
	a.Credentials["access_token"] = "sk-test"
	ctx, cancel := context.WithTimeout(siwcSessionTestContext(), 10*time.Second)
	defer cancel()
	server, ended := startPassthroughLifecycleServerWithHooks(t, ctx, s, a, func(c *gin.Context) *OpenAIWSIngressHooks {
		siwcSessionTestOwner(c, 12)
		return nil
	})
	defer server.Close()
	conn.Send(siwcWarmResponse)
	_, rec, err := siwcSessionHTTP(s, a, 12, "", siwcWarmRequest)
	require.NoError(t, err, rec.Body.String())
	requirePassthroughUpstreamWrite(t, conn, time.Second)
	ws := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-5.1","input":[],"generate":false,"previous_response_id":"resp_warm"}`)
	defer ws.CloseNow()
	turn := func(client *coderws.Conn, previous, next string, warm bool) {
		t.Helper()
		upstream := requirePassthroughUpstreamWrite(t, conn, 2*time.Second)
		require.Equal(t, previous, siwcPreviousID(upstream))
		if warm {
			require.Equal(t, gjson.False, gjson.GetBytes(upstream, "generate").Type)
			conn.Send(strings.Replace(siwcWarmResponse, "resp_warm", next, 1))
		} else {
			conn.Send(strings.Replace(siwcHTTPCompleted, "resp_local", next, 1))
		}
		frame, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
		require.NoError(t, err)
		require.Equal(t, next, gjson.GetBytes(frame, "response.id").Str)
		require.Eventually(t, func() bool {
			ok, err := s.ValidateOpenAIHTTPResponseOwner(ctx, 19, next, 42, 12)
			return ok && err == nil && s.SIWCResponseAccount(ctx, 19, next) == a.ID
		}, time.Second, time.Millisecond)
	}
	turn(ws, "resp_warm", "resp_first", true)
	require.NoError(t, ws.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","input":"again","previous_response_id":"resp_first"}`)))
	turn(ws, "resp_first", "resp_second", false)
	// Switch while the old downstream is still connected and blocked in ReadFrame.
	conn.Send(strings.Replace(siwcHTTPCompleted, "resp_local", "resp_third", 1))
	result, rec, err := siwcSessionHTTP(s, a, 12, "", `{"model":"gpt-5.1","input":"next","stream":true,"previous_response_id":"resp_second"}`)
	require.NoError(t, err, rec.Body.String())
	require.Equal(t, "resp_third", result.ResponseID)
	require.Equal(t, "resp_second", siwcPreviousID(requirePassthroughUpstreamWrite(t, conn, time.Second)))
	_, err = readPassthroughLifecycleFrame(t, ws, 2*time.Second)
	require.Equal(t, coderws.StatusNormalClosure, coderws.CloseStatus(err))
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("previous relay did not detach")
	}
	ws2 := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-5.1","input":"next","previous_response_id":"resp_third"}`)
	defer ws2.CloseNow()
	turn(ws2, "resp_third", "resp_fourth", false)
	_ = ws2.CloseNow()
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("second relay did not detach")
	}
	conn.Send(siwcHTTPCompleted)
	_, rec, err = siwcSessionHTTP(s, a, 12, "", `{"model":"gpt-5.1","input":[{"type":"function_call_output","call_id":"call_12","output":"ok"}],"previous_response_id":"resp_fourth"}`)
	require.NoError(t, err, rec.Body.String())
	require.Equal(t, "resp_fourth", siwcPreviousID(requirePassthroughUpstreamWrite(t, conn, time.Second)))
	require.Equal(t, 1, dial.calls)
	require.Empty(t, fallback.requests)
}

func TestSIWCSessionRequiresWS(t *testing.T) {
	for _, mode := range []string{"disabled", "handshake", "size", "frame", "invalid_generate", "missing_id"} {
		t.Run(mode, func(t *testing.T) {
			s, dial, conn, fallback := siwcHTTPFixture()
			defer s.CloseOpenAIWSPool()
			a := siwcTransportTestAccount()
			body := siwcWarmRequest
			switch mode {
			case "disabled":
				a.Extra["openai_ws_force_http"] = true
			case "handshake":
				dial.status = http.StatusUpgradeRequired
			case "size":
				s.cfg.Gateway.OpenAIWS.HTTPBridgeThresholdBytes = 12
			case "frame":
				dial.maxFrameBytes = 8
			case "invalid_generate":
				body = strings.Replace(body, "false", `"false"`, 1)
			case "missing_id":
				body = `{"model":"gpt-5.1","input":"next","previous_response_id":"resp_missing"}`
			}
			_, rec, err := siwcSessionHTTP(s, a, 12, "", body)
			require.Error(t, err)
			require.Equal(t, 400, rec.Code, rec.Body.String())
			require.NotContains(t, strings.ToLower(rec.Body.String()), "siwc")
			require.Empty(t, conn.writes)
			require.Empty(t, fallback.requests)
		})
	}
}

func TestSIWCSessionExclusiveCheckout(t *testing.T) {
	s, _, conn, _ := siwcHTTPFixture()
	defer s.CloseOpenAIWSPool()
	scope := siwcSocketScope{account: 431, group: 19, user: 42, key: 12}
	first := s.newSIWCLease(conn, nil, scope, "session-one")
	defer first.Close()
	s.parkSIWC(first, "resp_current")

	for _, other := range []siwcSocketScope{
		{account: 432, group: 19, user: 42, key: 12},
		{account: 431, group: 20, user: 42, key: 12},
		{account: 431, group: 19, user: 43, key: 12},
		{account: 431, group: 19, user: 42, key: 13},
		{account: 431, group: 19, user: 42, key: 12, auth: [32]byte{1}},
		{account: 431, group: 19, user: 42, key: 12, route: [32]byte{1}},
	} {
		lease, err := s.siwcSockets.take(other, "session-one", "resp_current", 100)
		require.ErrorIs(t, err, errSIWCContinuation)
		require.Nil(t, lease)
	}
	start := make(chan struct{})
	results := make(chan *siwcSocketLease, 16)
	for range cap(results) {
		go func() {
			<-start
			lease, _ := s.siwcSockets.take(scope, "", "resp_current", 100)
			results <- lease
		}()
	}
	close(start)
	var winner *siwcSocketLease
	for range cap(results) {
		if lease := <-results; lease != nil {
			require.Nil(t, winner)
			winner = lease
		}
	}
	require.NotNil(t, winner)
	defer winner.Close()
	require.NoError(t, first.Close())
	require.NoError(t, winner.WriteFrame(context.Background(), coderws.MessageText, []byte("{}")))
	require.Equal(t, "{}", string(requirePassthroughUpstreamWrite(t, conn, time.Second)))
	s.parkSIWC(winner, "resp_next")
	winner.expire(winner.parked)
	lease, err := s.siwcSockets.take(scope, "", "resp_next", 100)
	require.ErrorIs(t, err, errSIWCContinuation)
	require.Nil(t, lease)
	select {
	case <-conn.closed:
	default:
		t.Fatal("expired socket was not closed")
	}
}

func TestSIWCSessionOversizeKeepsOriginal(t *testing.T) {
	s, dial, conn, fallback := siwcHTTPFixture()
	s.cache = nil
	defer s.CloseOpenAIWSPool()
	dial.maxFrameBytes = 512
	a := siwcTransportTestAccount()
	conn.Send(siwcWarmResponse)
	_, _, err := siwcSessionHTTP(s, a, 12, "", siwcWarmRequest)
	require.NoError(t, err)
	requirePassthroughUpstreamWrite(t, conn, time.Second)
	const follow = `{"model":"gpt-5.1","input":"continue","previous_response_id":"resp_warm"}`
	_, rec, err := siwcSessionHTTP(s, a, 12, "", strings.Replace(follow, "continue", strings.Repeat("a", 600), 1))
	require.Error(t, err)
	require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	require.Empty(t, conn.writes)
	conn.Send(siwcHTTPCompleted)
	result, _, err := siwcSessionHTTP(s, a, 12, "", follow)
	require.NoError(t, err)
	require.Equal(t, "resp_local", result.ResponseID)
	require.Equal(t, 1, dial.calls)
	require.Empty(t, fallback.requests)
}

func TestSIWCSessionIdleLimitAndShutdown(t *testing.T) {
	s, _, conn, _ := siwcHTTPFixture()
	s.cfg.Gateway.OpenAIWS.MaxIdlePerAccount = 1
	defer s.CloseOpenAIWSPool()
	scope := siwcSocketScope{account: 431, group: 19, user: 42, key: 12}
	park := func(conn *stagedPassthroughConn, id string) {
		t.Helper()
		l := s.newSIWCLease(conn, nil, scope, "example")
		s.parkSIWC(l, id)
		require.NoError(t, l.Close())
	}
	park(conn, "resp_first")
	second := newStagedPassthroughConn()
	park(second, "resp_second")
	require.True(t, isSIWCTestClosed(conn))
	require.False(t, isSIWCTestClosed(second))
	scope.account++
	third := newStagedPassthroughConn()
	park(third, "resp_third")
	require.False(t, isSIWCTestClosed(second))
	s.CloseOpenAIWSPool()
	require.True(t, isSIWCTestClosed(second))
	require.True(t, isSIWCTestClosed(third))
}

func isSIWCTestClosed(c *stagedPassthroughConn) bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

func TestSIWCSessionLoopback(t *testing.T) {
	var dials atomic.Int32
	frames := make(chan []byte, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := coderws.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		dials.Add(1)
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		for _, event := range []string{siwcWarmResponse, siwcHTTPCompleted, strings.Replace(siwcHTTPCompleted, "resp_local", "resp_end", 1)} {
			_, frame, err := conn.Read(ctx)
			if err != nil {
				return
			}
			frames <- frame
			if err = conn.Write(ctx, coderws.MessageText, []byte(event)); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	s, _, _, fallback := siwcHTTPFixture()
	s.cache = nil
	s.openaiWSPassthroughDialer = siwcLoopbackDialer{url: "ws" + strings.TrimPrefix(server.URL, "http")}
	defer s.CloseOpenAIWSPool()
	for i, body := range []string{siwcWarmRequest, `{"model":"gpt-5.1","input":"full history"}`, `{"model":"gpt-5.1","input":"next","previous_response_id":"resp_local","stream":true}`} {
		result, rec, err := siwcSessionHTTP(s, siwcTransportTestAccount(), 12, "session-one", body)
		require.NoError(t, err, rec.Body.String())
		require.Equal(t, []string{"resp_warm", "resp_local", "resp_end"}[i], result.ResponseID)
		require.Equal(t, siwcPreviousID([]byte(body)), siwcPreviousID(<-frames))
	}
	require.EqualValues(t, 1, dials.Load())
	require.Empty(t, fallback.requests)
}

func TestSIWCPublicIDFollowsOriginalSocket(t *testing.T) {
	s, dial, conn, fallback := siwcHTTPFixture()
	s.cache = nil
	defer s.CloseOpenAIWSPool()
	a := siwcTransportTestAccount()
	a.Credentials["access_token"] = "sk-test"
	ctx, cancel := context.WithTimeout(siwcSessionTestContext(), 10*time.Second)
	defer cancel()
	server, _ := startPassthroughLifecycleServerWithHooks(t, ctx, s, a, func(c *gin.Context) *OpenAIWSIngressHooks {
		siwcSessionTestOwner(c, 12)
		return nil
	})
	defer server.Close()
	const first = "resp_SiWc_initial"
	conn.Send(strings.Replace(siwcHTTPCompleted, "resp_local", first, 1))
	result, rec, err := siwcSessionHTTP(s, a, 12, "", `{"model":"gpt-5.1","input":"hello"}`)
	require.NoError(t, err)
	requirePassthroughUpstreamWrite(t, conn, time.Second)
	alias := gjson.Get(rec.Body.String(), "id").Str
	require.Regexp(t, openAIResponseIDPattern, alias)
	require.NotContains(t, strings.ToLower(alias), "siwc")
	require.Equal(t, alias, result.ResponseID)
	require.Equal(t, a.ID, s.SIWCResponseAccount(ctx, 19, alias))
	const follow = `{"type":"response.create","model":"gpt-5.1","input":"next","previous_response_id":"`
	ws := dialPassthroughLifecycleClientWithPayload(t, server, follow+alias+`"}`)
	defer ws.CloseNow()
	for i, original := range []string{first, "resp_siwc_second"} {
		require.Equal(t, original, siwcPreviousID(requirePassthroughUpstreamWrite(t, conn, 2*time.Second)))
		next := []string{"resp_siwc_second", "resp_SIWC_third"}[i]
		conn.Send(strings.Replace(siwcHTTPCompleted, "resp_local", next, 1))
		frame, err := readPassthroughLifecycleFrame(t, ws, 2*time.Second)
		require.NoError(t, err)
		alias = gjson.GetBytes(frame, "response.id").Str
		require.Regexp(t, openAIResponseIDPattern, alias)
		require.NotContains(t, strings.ToLower(alias), "siwc")
		require.Eventually(t, func() bool {
			return s.SIWCResponseAccount(ctx, 19, alias) == a.ID
		}, time.Second, time.Millisecond)
		if i == 0 {
			require.NoError(t, ws.Write(ctx, coderws.MessageText, []byte(follow+alias+`"}`)))
		}
	}
	conn.Send(strings.Replace(siwcHTTPCompleted, "resp_local", "resp_siwc_fourth", 1))
	result, rec, err = siwcSessionHTTP(s, a, 12, "", `{"model":"gpt-5.1","input":"hello","stream":true,"previous_response_id":"`+alias+`"}`)
	require.NoError(t, err)
	require.Equal(t, "resp_SIWC_third", siwcPreviousID(requirePassthroughUpstreamWrite(t, conn, time.Second)))
	require.NotContains(t, strings.ToLower(rec.Body.String()), "siwc")
	require.Contains(t, rec.Body.String(), result.ResponseID)
	require.Equal(t, a.ID, s.SIWCResponseAccount(ctx, 19, result.ResponseID))
	require.Equal(t, 1, dial.calls)
	require.Empty(t, fallback.requests)
}
