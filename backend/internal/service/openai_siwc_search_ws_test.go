package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func startSIWCSearchWS(t *testing.T) (context.Context, *stagedPassthroughConn, *coderws.Conn, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42))), 8*time.Second)
	t.Cleanup(cancel)
	cfg := passthroughLifecycleConfig()
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	upstream := newStagedPassthroughConn()
	svc := newPassthroughLifecycleService(cfg, upstream)
	server, serverErr := startPassthroughLifecycleServer(t, ctx, svc, siwcTransportTestAccount())
	t.Cleanup(server.Close)
	const request = `{"type":"response.create","model":"gpt-5.1","input":"find tools","tools":[{"type":"tool_search","execution":"client"}]}`
	client := dialPassthroughLifecycleClientWithPayload(t, server, request)
	t.Cleanup(func() { _ = client.CloseNow() })
	sent := requirePassthroughUpstreamWrite(t, upstream, time.Second)
	require.Equal(t, "function", gjson.GetBytes(sent, "input.1.tools.0.type").Str)
	require.Equal(t, "tool_search", gjson.GetBytes(sent, "input.1.tools.0.name").Str)
	return ctx, upstream, client, serverErr
}

func TestSIWCSearchWSRestoresPerTurn(t *testing.T) {
	ctx, upstream, client, _ := startSIWCSearchWS(t)
	next := func(kind string, sequence int64) gjson.Result {
		t.Helper()
		frame, err := readPassthroughLifecycleFrame(t, client, time.Second)
		require.NoError(t, err)
		event := gjson.ParseBytes(frame)
		require.Equal(t, kind, event.Get("type").Str)
		require.Equal(t, sequence, event.Get("sequence_number").Int())
		return event
	}

	const added = `{"type":"response.output_item.added","sequence_number":1,"output_index":0,"item":{"type":"function_call","id":"fc_a","call_id":"call_a","name":"tool_search","arguments":""}}`
	const delta = `{"type":"response.function_call_arguments.delta","sequence_number":2,"output_index":0,"item_id":"fc_a","delta":"{\"query\":\"git\"}"}`
	const done = `{"type":"response.function_call_arguments.done","sequence_number":3,"output_index":0,"item_id":"fc_a","arguments":"{\"query\":\"git\"}"}`
	const call = `{"type":"function_call","id":"fc_a","call_id":"call_a","name":"tool_search","arguments":"{\"query\":\"git\"}"}`
	const terminal = `{"type":"response.completed","sequence_number":5,"response":{"id":"resp_siwc_search","output":[` + call + `],"usage":{"input_tokens":7,"output_tokens":1}}}`
	upstream.Send(added)
	start := next("response.output_item.added", 1).Get("item")
	require.Equal(t, "tool_search_call", start.Get("type").Str)
	require.Equal(t, "tsc_a", start.Get("id").Str)
	require.Equal(t, "client", start.Get("execution").Str)
	require.True(t, start.Get("arguments").IsObject())

	upstream.frames <- stagedPassthroughFrame{messageType: coderws.MessageBinary, payload: []byte(delta)}
	upstream.Send(done)
	upstream.Send(`{"type":"response.output_item.done","sequence_number":4,"output_index":0,"item":{"type":"function_call","id":"fc_a","call_id":"call_a","name":"tool_search","arguments":""}}`)
	upstream.Send(terminal)
	item := next("response.output_item.done", 2).Get("item")
	completed := next("response.completed", 3)
	for _, restored := range []gjson.Result{item, completed.Get("response.output.0")} {
		require.Equal(t, "tool_search_call", restored.Get("type").Str)
		require.Equal(t, "client", restored.Get("execution").Str)
		require.Equal(t, "tsc_a", restored.Get("id").Str)
		require.Equal(t, "call_a", restored.Get("call_id").Str)
		require.Equal(t, "git", restored.Get("arguments.query").Str)
		require.False(t, restored.Get("name").Exists())
	}
	publicID := completed.Get("response.id").Str
	require.Equal(t, OpenAIClientResponseID("resp_siwc_search"), publicID)
	require.EqualValues(t, 7, completed.Get("response.usage.input_tokens").Int())

	// The very same name, ID and upstream frames now describe a real user
	// function. No mapping or sequence counter may survive the previous turn.
	second := `{"type":"response.create","model":"gpt-5.1","previous_response_id":"` + publicID + `","input":"next","tools":[{"type":"function","name":"tool_search"}]}`
	require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(second)))
	require.Equal(t, "resp_siwc_search", gjson.GetBytes(requirePassthroughUpstreamWrite(t, upstream, time.Second), "previous_response_id").Str)
	upstream.Send(added)
	upstream.Send(delta)
	upstream.Send(terminal)
	require.JSONEq(t, added, next("response.output_item.added", 1).Raw)
	require.JSONEq(t, delta, next("response.function_call_arguments.delta", 2).Raw)
	require.JSONEq(t, call, next("response.completed", 5).Get("response.output.0").Raw)
}

func TestSIWCSearchWSMalformedEventDoesNotReplay(t *testing.T) {
	ctx, upstream, client, serverErr := startSIWCSearchWS(t)
	upstream.Send(`{"type":"response.output_item.added","sequence_number":"invalid","output_index":0,"item":{"type":"function_call","name":"tool_search","arguments":"private"}}`)
	_, err := readPassthroughLifecycleFrame(t, client, time.Second)
	require.Equal(t, coderws.StatusInternalError, coderws.CloseStatus(err))
	require.NotContains(t, err.Error(), "private")
	select {
	case err := <-serverErr:
		require.Error(t, err)
		require.False(t, isOpenAIWSIngressTurnRetryable(err))
		var failover *UpstreamFailoverError
		require.NotErrorAs(t, err, &failover)
		require.NotContains(t, err.Error(), "private")
		require.Empty(t, upstream.writes)
	case <-ctx.Done():
		t.Fatal("websocket did not close")
	}
}
