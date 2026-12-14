package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const siwcSearchTestRequest = `{"model":"gpt-5.1","input":"find tools","tools":[{"type":"tool_search","execution":"client"}]}`

func siwcSearchTestTerminal(id, call string) string {
	return fmt.Sprintf(`{"type":"response.completed","response":{"id":%q,"status":"completed","output":[{"type":"function_call","id":"fc_search","call_id":%q,"name":"tool_search","arguments":"{}","status":"completed"}],"usage":{"input_tokens":8,"output_tokens":2}}}`, id, call)
}

func siwcSearchTestFollow(id, call string) string {
	return fmt.Sprintf(`{"model":"gpt-5.1","previous_response_id":%q,"tools":[{"type":"tool_search","execution":"client"}],"input":[{"type":"tool_search_output","call_id":%q,"tools":[{"type":"function","name":"find"}]}]}`, OpenAIClientResponseID(id), call)
}

func TestSIWCSearchContinuationHTTP(t *testing.T) {
	for _, mode := range []string{"valid", "user function", "partial"} {
		t.Run(mode, func(t *testing.T) {
			s, dial, conn, fallback := siwcHTTPFixture()
			s.cache = nil
			defer s.CloseOpenAIWSPool()
			a := siwcTransportTestAccount()
			const previous = "resp_siwc_search"
			terminal := siwcSearchTestTerminal(previous, "call_a")
			body := siwcSearchTestRequest
			switch mode {
			case "user function":
				body = strings.Replace(body, `"type":"tool_search","execution":"client"`, `"type":"function","name":"tool_search"`, 1)
			case "partial":
				terminal = strings.Replace(terminal, "response.completed", "response.incomplete", 1)
				terminal = strings.Replace(terminal, `"status":"completed"`, `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}`, 1)
			}
			conn.Send(terminal)
			_, rec, err := siwcSessionHTTP(s, a, 12, "", body)
			require.NoError(t, err, rec.Body.String())
			requirePassthroughUpstreamWrite(t, conn, time.Second)

			follow := siwcSearchTestFollow(previous, "call_a")
			for _, invalid := range []struct {
				key int64
				req string
			}{
				{13, follow},
				{12, siwcSearchTestFollow(previous, "wrong")},
				{12, strings.Replace(follow, `"type":"tool_search","execution":"client"`, `"type":"function","name":"tool_search"`, 1)},
				{12, strings.Replace(follow, `"type":"tool_search_output"`, `"type":"tool_search_output","execution":"server"`, 1)},
			} {
				_, rejected, err := siwcSessionHTTP(s, a, invalid.key, "", invalid.req)
				require.Error(t, err)
				require.Equal(t, 400, rejected.Code)
				require.Empty(t, conn.writes)
			}

			if mode == "valid" {
				conn.Send(siwcHTTPCompleted)
				result, rec, err := siwcSessionHTTP(s, a, 12, "", follow)
				require.NoError(t, err, rec.Body.String())
				require.Equal(t, "resp_local", result.ResponseID)
				frame := requirePassthroughUpstreamWrite(t, conn, time.Second)
				require.Equal(t, previous, siwcPreviousID(frame))
				require.Equal(t, "function_call_output", gjson.GetBytes(frame, "input.0.type").Str)
				require.Equal(t, "call_a", gjson.GetBytes(frame, "input.0.call_id").Str)
				require.Equal(t, "find", gjson.GetBytes(frame, "input.1.tools.1.name").Str)
				// A later response on the same socket carries no search call.
				follow = siwcSearchTestFollow("resp_local", "call_a")
			}
			_, rec, err = siwcSessionHTTP(s, a, 12, "", follow)
			require.Error(t, err)
			require.Equal(t, 400, rec.Code)
			require.Empty(t, conn.writes)
			require.Equal(t, 1, dial.calls)
			require.Empty(t, fallback.requests)
		})
	}
}

func TestSIWCSearchContinuationSwitchDownstream(t *testing.T) {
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
	conn.Send(siwcSearchTestTerminal("resp_siwc_first", "call_a"))
	_, rec, err := siwcSessionHTTP(s, a, 12, "", siwcSearchTestRequest)
	require.NoError(t, err, rec.Body.String())
	requirePassthroughUpstreamWrite(t, conn, time.Second)

	wsFollow := func(previous, call string) string {
		return `{"type":"response.create",` + siwcSearchTestFollow(previous, call)[1:]
	}
	ws := dialPassthroughLifecycleClientWithPayload(t, server, wsFollow("resp_siwc_first", "call_a"))
	defer ws.CloseNow()
	for _, turn := range []struct{ previous, call, next, nextCall string }{
		{"resp_siwc_first", "call_a", "resp_second", "call_b"},
		{"resp_second", "call_b", "resp_third", "call_c"},
	} {
		if turn.call == "call_b" {
			require.NoError(t, ws.Write(ctx, coderws.MessageText, []byte(wsFollow(turn.previous, turn.call))))
		}
		frame := requirePassthroughUpstreamWrite(t, conn, 2*time.Second)
		require.Equal(t, turn.previous, siwcPreviousID(frame))
		require.Equal(t, "function_call_output", gjson.GetBytes(frame, "input.0.type").Str)
		require.Equal(t, turn.call, gjson.GetBytes(frame, "input.0.call_id").Str)
		conn.Send(siwcSearchTestTerminal(turn.next, turn.nextCall))
		response, err := readPassthroughLifecycleFrame(t, ws, 2*time.Second)
		require.NoError(t, err)
		require.Equal(t, "tool_search_call", gjson.GetBytes(response, "response.output.0.type").Str)
		require.Equal(t, turn.nextCall, gjson.GetBytes(response, "response.output.0.call_id").Str)
		require.Eventually(t, func() bool {
			return s.SIWCResponseAccount(ctx, 19, turn.next) == a.ID
		}, time.Second, time.Millisecond)
	}
	_, rec, err = siwcSessionHTTP(s, a, 12, "", siwcSearchTestFollow("resp_third", "call_b"))
	require.Error(t, err)
	require.Equal(t, 400, rec.Code)
	require.Empty(t, conn.writes)

	conn.Send(siwcHTTPCompleted)
	follow := strings.Replace(siwcSearchTestFollow("resp_third", "call_c"), `"type":"tool_search_output"`, `"type":"tool_search_output","execution":"client"`, 1)
	_, rec, err = siwcSessionHTTP(s, a, 12, "", follow)
	require.NoError(t, err, rec.Body.String())
	frame := requirePassthroughUpstreamWrite(t, conn, time.Second)
	require.Equal(t, "resp_third", siwcPreviousID(frame))
	require.Equal(t, "call_c", gjson.GetBytes(frame, "input.0.call_id").Str)
	_, err = readPassthroughLifecycleFrame(t, ws, 2*time.Second)
	require.Equal(t, coderws.StatusNormalClosure, coderws.CloseStatus(err))
	select {
	case <-ended:
	case <-ctx.Done():
		t.Fatal("original downstream did not detach")
	}
	require.Equal(t, 1, dial.calls)
	require.Empty(t, fallback.requests)
}

func TestSIWCSearchContinuationSourceCheck(t *testing.T) {
	s, _, conn, _ := siwcHTTPFixture()
	s.cfg.Gateway.OpenAIWS.IngressInterTurnIdleTimeoutSeconds = 10
	defer s.CloseOpenAIWSPool()
	scope := siwcSocketScope{account: 431, user: 42, key: 12, group: 19}
	const id = "resp_original"
	lease := s.newSIWCLease(conn, nil, scope, "")
	defer lease.Close()
	require.NoError(t, lease.WriteFrame(context.Background(), coderws.MessageText, []byte("{}")))
	lease.stageSearchCalls(siwcSearchCalls{"call_a": true})
	r := &s.siwcSockets
	var source siwcSearchSource
	require.Nil(t, r.searchCalls(scope, id, &source), "a staged response is not yet delivered")
	s.parkSIWC(lease, id)
	for _, other := range []siwcSocketScope{
		{account: 432, user: 42, key: 12, group: 19},
		{account: 431, user: 43, key: 12, group: 19},
		{account: 431, user: 42, key: 13, group: 19},
		{account: 431, user: 42, key: 12, group: 20},
		{account: 431, user: 42, key: 12, group: 19, auth: [32]byte{1}},
		{account: 431, user: 42, key: 12, group: 19, route: [32]byte{1}},
	} {
		require.Nil(t, r.searchCalls(other, id, &source))
	}
	delete(r.searchCalls(scope, id, &source), "call_a")
	require.Equal(t, siwcSearchCalls{"call_a": true}, r.searchCalls(scope, id, &source))
	// Two requests finish preflight for the same response. The first wins,
	// then the upstream unexpectedly reuses its response ID. The losing
	// request must not be able to claim this new turn.
	winner, err := r.take(scope, "", id, 20, source)
	require.NoError(t, err)
	defer winner.Close()
	require.NoError(t, winner.WriteFrame(context.Background(), coderws.MessageText, []byte("{}")))
	winner.stageSearchCalls(siwcSearchCalls{"call_b": true})
	s.parkSIWC(winner, id)
	_, err = r.take(scope, "", id, 20, source)
	require.ErrorIs(t, err, errSIWCContinuation)
	require.Equal(t, siwcSearchCalls{"call_b": true}, r.searchCalls(scope, id, &source))
	winner.expire(winner.parked)
	require.Nil(t, r.searchCalls(scope, id, &source))
}

func TestSIWCSearchContinuationBoundedIDs(t *testing.T) {
	item := func(id string) string {
		return fmt.Sprintf(`{"type":"function_call","name":"tool_search","call_id":%q}`, id)
	}
	calls := func(items ...string) siwcSearchCalls {
		return siwcTerminalSearchCalls([]byte(`{"type":"response.completed","response":{"id":"resp_1","output":[` + strings.Join(items, ",") + `]}}`))
	}
	require.Equal(t, siwcSearchCalls{"a": true, "b": true}, calls(item("a"), item("b")))
	require.Nil(t, calls(item("a"), item("a")))
	require.Nil(t, calls(item("a"), `{"type":"custom_tool_call","call_id":"a"}`))
	require.Nil(t, calls(item(strings.Repeat("a", 257))))
	require.Nil(t, calls(`{"type":"function_call","name":"tool_search","call_id":"a","namespace":"team"}`))
	require.Nil(t, calls(`{"type":"function_call","name":"tool_search","call_id":"a","status":"in_progress"}`))
	require.Nil(t, calls(`{"type":"function_call","name":"tool_search","call_id":"a","call_id":"b"}`))
	items := make([]string, siwcSearchCallLimit)
	for i := range items {
		items[i] = item(fmt.Sprintf("call_%d", i))
	}
	require.Len(t, calls(items...), siwcSearchCallLimit)
	require.Nil(t, calls(append(items, item("extra"))...))
}
