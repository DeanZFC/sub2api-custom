package service

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func TestOpenAIWSAutoHTTPBridgePrewarmPreservesFirstRequestFailover(t *testing.T) {
	cfg := newOpenAIWSExecutionScopeTestConfig()
	cfg.Gateway.OpenAIWS.HTTPBridgeEnabled = true
	account := passthroughLifecycleAccount()
	account.Extra = map[string]any{"openai_apikey_responses_websockets_v2_enabled": false}
	svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: &httpUpstreamRecorder{err: io.EOF}, cache: &stubGatewayCache{}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server, serverErr := startPassthroughHookRecordingServer(t, ctx, svc, account, nil)
	defer server.Close()
	client := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-5.4","generate":false,"input":[{"role":"developer","content":"initial"}]}`)
	defer func() { _ = client.CloseNow() }()
	var id string
	for _, kind := range []string{"response.created", "response.completed"} {
		_, msg, err := client.Read(ctx)
		require.NoError(t, err)
		require.Equal(t, kind, gjson.GetBytes(msg, "type").String())
		id = gjson.GetBytes(msg, "response.id").String()
	}
	require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.4","previous_response_id":"`+id+`","input":[{"role":"user","content":"real turn"}]}`)))
	select {
	case err := <-serverErr:
		var failover *UpstreamFailoverError
		require.ErrorAs(t, err, &failover)
		payload, ok := OpenAIWSCurrentTurnRetryPayload(err)
		require.True(t, ok)
		retry := gjson.ParseBytes(payload)
		require.False(t, retry.Get("previous_response_id").Exists())
		require.False(t, retry.Get("generate").Exists())
		require.Equal(t, "initial", retry.Get("input.0.content").String())
		require.Equal(t, "real turn", retry.Get("input.1.content").String())
	case <-ctx.Done():
		t.Fatal("expected first HTTP request to fail over after local prewarm")
	}
}

func TestOpenAIWSAutoHTTPBridgeAPIKeyOffReplaysToolCall(t *testing.T) {
	for _, tc := range []struct {
		name         string
		modeRouterV2 bool
		prewarmInput string
		wantContext  bool
	}{
		{name: "legacy"},
		{name: "mode_router_v2", modeRouterV2: true},
		{name: "legacy_codex_prewarm", prewarmInput: `[]`},
		{name: "v2_codex_prewarm_with_input", modeRouterV2: true, prewarmInput: `[{"type":"message","role":"developer","content":"initial context"}]`, wantContext: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := newOpenAIWSExecutionScopeTestConfig()
			cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = tc.modeRouterV2
			cfg.Gateway.OpenAIWS.HTTPBridgeEnabled = true
			account := passthroughLifecycleAccount()
			account.Extra = map[string]any{
				"openai_apikey_responses_websockets_v2_mode":    OpenAIWSIngressModeOff,
				"openai_apikey_responses_websockets_v2_enabled": false,
			}

			upstream := &httpUpstreamRecorder{responses: []*http.Response{
				newJSONBodyWithSSEContentTypeResponse(`data: {"type":"response.completed","response":{"id":"resp_first","output":[{"type":"function_call","id":"fc_1","name":"lookup","call_id":"call_1","arguments":"{}"}]}}` + "\n\n"),
				newJSONBodyWithSSEContentTypeResponse(`data: {"type":"response.output_text.delta","delta":"ok"}` + "\n\n" +
					`data: {"type":"response.completed","response":{"id":"resp_second","output":[]}}` + "\n\n"),
			}}
			dialer := &openAIWSAlwaysFailDialer{}
			pool := newOpenAIWSConnPool(cfg)
			pool.setClientDialerForTest(dialer)
			defer pool.Close()
			svc := &OpenAIGatewayService{
				cfg:                       cfg,
				httpUpstream:              upstream,
				cache:                     &stubGatewayCache{},
				openaiWSResolver:          NewOpenAIWSProtocolResolver(cfg),
				toolCorrector:             NewCodexToolCorrector(),
				openaiWSPool:              pool,
				openaiWSPassthroughDialer: dialer,
			}

			type turnEnd struct {
				turn   int
				result *OpenAIForwardResult
				err    error
			}
			var finished []turnEnd
			hooks := &OpenAIWSIngressHooks{AfterTurn: func(turn int, result *OpenAIForwardResult, err error) {
				finished = append(finished, turnEnd{turn, result, err})
			}}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			server, serverErr := startPassthroughHookRecordingServer(t, ctx, svc, account, hooks)
			defer server.Close()

			const first = `{"type":"response.create","model":"gpt-6.2-sol","store":false,"input":[{"type":"message","role":"user","content":"lookup"}],"tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}]}`
			firstFrame := first
			if tc.prewarmInput != "" {
				firstFrame = `{"type":"response.create","model":"gpt-6.2-sol","store":false,"generate":false,"input":` + tc.prewarmInput + `}`
			}
			client := dialPassthroughLifecycleClientWithPayload(t, server, firstFrame)
			defer func() { _ = client.CloseNow() }()
			readEvent := func() gjson.Result {
				t.Helper()
				msgType, payload, err := client.Read(ctx)
				if err != nil {
					select {
					case proxyErr := <-serverErr:
						t.Fatalf("reading frame: %v, proxy returned %v", err, proxyErr)
					default:
						t.Fatal(err)
					}
				}
				require.Equal(t, coderws.MessageText, msgType)
				return gjson.ParseBytes(payload)
			}

			if tc.prewarmInput != "" {
				created := readEvent()
				require.Equal(t, "response.created", created.Get("type").String())
				warmID := created.Get("response.id").String()
				require.NotEmpty(t, warmID)
				warm := readEvent()
				require.Equal(t, "response.completed", warm.Get("type").String())
				require.Equal(t, warmID, warm.Get("response.id").String())
				require.Empty(t, warm.Get("response.output").Array())
				require.JSONEq(t, `{"input_tokens":0,"output_tokens":0,"total_tokens":0}`, warm.Get("response.usage").Raw)
				request, err := sjson.Set(first, "previous_response_id", warmID)
				require.NoError(t, err)
				require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(request)))
			}
			firstEvent := readEvent()
			require.Equal(t, "response.completed", firstEvent.Get("type").String())
			require.Equal(t, "resp_first", firstEvent.Get("response.id").String())
			require.Equal(t, "call_1", firstEvent.Get("response.output.0.call_id").String())
			const next = `{"type":"response.create","model":"gpt-6.2-sol","store":false,"previous_response_id":"resp_first","input":[{"type":"function_call_output","call_id":"call_1","output":"ok"}]}`
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(next)))
			delta := readEvent()
			require.Equal(t, "response.output_text.delta", delta.Get("type").String())
			require.Equal(t, "ok", delta.Get("delta").String())
			lastEvent := readEvent()
			require.Equal(t, "response.completed", lastEvent.Get("type").String())
			require.Equal(t, "resp_second", lastEvent.Get("response.id").String())
			require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
			select {
			case err := <-serverErr:
				require.NoError(t, err)
			case <-ctx.Done():
				t.Fatal("timed out waiting for bridge to close")
			}

			if tc.prewarmInput != "" {
				require.Len(t, finished, 3)
				require.Equal(t, turnEnd{turn: 1}, finished[0], "local prewarm must release its turn without billable usage")
				finished = finished[1:]
			}
			require.Len(t, finished, 2)
			for _, end := range finished {
				require.NoError(t, end.err)
				require.NotNil(t, end.result)
			}
			require.Zero(t, dialer.DialCount())
			require.Len(t, upstream.requests, 2)
			require.Len(t, upstream.bodies, 2)
			var inputs [2][]gjson.Result
			for i, req := range upstream.requests {
				require.Equal(t, http.MethodPost, req.Method)
				require.Equal(t, "/v1/responses", req.URL.Path)
				body := gjson.ParseBytes(upstream.bodies[i])
				require.True(t, body.Get("stream").Bool())
				require.False(t, body.Get("type").Exists())
				require.False(t, body.Get("generate").Exists())
				require.False(t, body.Get("previous_response_id").Exists())
				input := body.Get("input").Array()
				if tc.wantContext {
					require.NotEmpty(t, input)
					require.Equal(t, "initial context", input[0].Get("content").String())
					input = input[1:]
				}
				require.NotEmpty(t, input)
				require.Equal(t, "lookup", input[0].Get("content").String())
				inputs[i] = input
			}
			require.Len(t, inputs[0], 1)
			require.Len(t, inputs[1], 3)
			call, output := inputs[1][1], inputs[1][2]
			require.Equal(t, "function_call", call.Get("type").String())
			require.Equal(t, "call_1", call.Get("call_id").String())
			require.Equal(t, "function_call_output", output.Get("type").String())
			require.Equal(t, "call_1", output.Get("call_id").String())
			require.Equal(t, "ok", output.Get("output").String())
		})
	}
}
