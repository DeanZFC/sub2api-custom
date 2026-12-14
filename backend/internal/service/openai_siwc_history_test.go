package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSIWCHistoryPreservesInputWithTurnMetadata(t *testing.T) {
	ctx := WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42)))
	const exampleInput = `[
		{"type":"message","role":"user","content":[{"type":"input_text","text":"first"}]},
		{"type":"function_call","name":"lookup","call_id":"call_example","arguments":"{}"},
		{"type":"function_call_output","call_id":"call_example","output":"found"},
		{"type":"message","role":"user","content":[{"type":"input_text","text":"next"}]}
	]`
	const modelAndInput = `"model":"gpt-5.1","input":` + exampleInput
	for _, tc := range []struct {
		name     string
		header   string
		metadata string
		thread   string
		lane     string
	}{
		{name: "absent"},
		{name: "header", header: `{"thread_id":"local-thread","request_kind":"turn"}`, thread: "local-thread"},
		{name: "embedded", metadata: `,"client_metadata":{"x-codex-turn-metadata":"{\"thread_id\":\"local-child\",\"request_kind\":\"memory\"}"}`, thread: "local-child", lane: "kind=memory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			httpBody := []byte("{" + modelAndInput + tc.metadata + "}")
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", strings.NewReader(string(httpBody)))
			if tc.header != "" {
				c.Request.Header.Set(openAIWSTurnMetadataHeader, tc.header)
			}
			req, err := buildSIWCRequest(ctx, c, siwcTransportTestAccount(), httpBody, "test")
			require.NoError(t, err)
			upstream, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.NoError(t, req.Body.Close())
			require.Empty(t, req.Header.Get(openAIWSTurnMetadataHeader))
			require.JSONEq(t, exampleInput, gjson.GetBytes(upstream, "input").Raw)
			require.False(t, gjson.GetBytes(upstream, "client_metadata").Exists())

			wsBody := []byte(`{"type":"response.create",` + modelAndInput + tc.metadata + "}")
			require.Equal(t, tc.thread, resolveOpenAIWSClientThreadID(c, wsBody))
			require.Equal(t, tc.lane, resolveOpenAIWSExecutionLane(c, wsBody))
			var history siwcWSHistory
			history.observe([]byte(`{"type":"response.completed","response":{"id":"resp_prior"}}`))
			upstream, err = history.prepare(wsBody)
			require.NoError(t, err)
			require.JSONEq(t, exampleInput, gjson.GetBytes(upstream, "input").Raw)
			require.False(t, gjson.GetBytes(upstream, "client_metadata").Exists())
			require.False(t, gjson.GetBytes(upstream, "previous_response_id").Exists())
		})
	}
}
