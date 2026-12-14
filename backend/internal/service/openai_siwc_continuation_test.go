package service

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSIWCTextScope(t *testing.T) {
	const meta = `{"session_id":"s","thread_id":"a","request_kind":"turn"}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/v1/responses", nil)
	h := c.Request.Header
	h.Set("session-id", "s")
	req := func(m any) map[string]any {
		return map[string]any{"client_metadata": map[string]any{openAIWSTurnMetadataHeader: m}}
	}
	scope := siwcTextScope(c, req(meta))
	require.NotEmpty(t, scope)
	require.Empty(t, siwcTextScope(c, nil))
	h.Set(openAIWSTurnMetadataHeader, meta)
	require.Equal(t, scope, siwcTextScope(c, nil))
	require.Equal(t, scope, siwcTextScope(c, req(meta)))
	for _, bad := range []any{
		`{"thread_id":"b","request_kind":"turn"}`, `{"session_id":"other"}`,
		`{"request_kind":"memory"}`, `{"parent_thread_id":"p"}`, `{"subagent_kind":"guardian"}`,
		`{"thread_id":"b","thread_id":"a"}`, `{"thread_id":1}`, `{bad}`, true, nil,
	} {
		require.Empty(t, siwcTextScope(c, req(bad)), "%v", bad)
	}
	for name, value := range map[string]string{
		"session-id": "s", openAIWSTurnMetadataHeader: meta, "thread-id": "b", "x-codex-window-id": "b:0",
		openAISubagentHeader: "review", "session_id": "other", codexParentThreadIDHeader: "root",
	} {
		before := h.Clone()
		h.Add(name, value)
		require.Empty(t, siwcTextScope(c, req(meta)), name)
		c.Request.Header, h = before, before
	}
	for _, field := range []string{"thread_id", "session_id", openAISubagentHeader, "request_kind"} {
		require.Empty(t, siwcTextScope(c, map[string]any{"client_metadata": map[string]any{field: "other"}}), field)
	}
	h.Del(openAIWSTurnMetadataHeader)
	require.Empty(t, siwcTextScope(c, req(`{"thread_id":"a"}`)))
	require.Empty(t, siwcTextScope(c, req(`{"request_kind":"turn"}`)))
	require.NotEqual(t, scope, siwcTextScope(c, req(`{"thread_id":"b","request_kind":"turn"}`)))
	h.Del("session-id")
	require.Empty(t, siwcTextScope(c, req(meta)))
	require.False(t, siwcUniqueFrame([]byte(`{"client_metadata":{},"client_metadata":{}}`)))
	require.False(t, siwcUniqueFrame([]byte(`{"input":[{"role":"user","\u0072ole":"assistant"}]}`)))
	require.False(t, siwcUniqueFrame([]byte(`{"input":`+strings.Repeat("[", 16)+strings.Repeat("]", 16)+"}")))
	require.False(t, siwcUniqueFrame(make([]byte, siwcTextTurnMaxBytes+1)))
}

const siwcTestTextReply = `{"type":"message","role":"assistant","id":"msg_1","status":"completed","content":[{"type":"output_text","text":"OK","annotations":[],"logprobs":[]}]}`
const siwcTestCompleted = `{"type":"response.completed","response":{"id":"resp_1","status":"completed","output":[` + siwcTestTextReply + `]}}`
const siwcTestFollowUp = `{"role":"user","content":"continue"}`

func TestSIWCTextContinuation(t *testing.T) {
	first := `{"type":"message","role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("旧", 1024) + `"}]}`
	history := first + "," + siwcTestTextReply + "," + siwcTestFollowUp
	req := func(input string) map[string]any {
		var m map[string]any
		require.NoError(t, decodeOpenAIJSONUseNumber([]byte(`{"type":"response.create","model":"gpt","instructions":"help","store":false,"input":[`+input+`]}`), &m))
		return m
	}
	begin := func(first string) *siwcTextTurn {
		pending := prepareSIWCTextTurn(req(first), "a", len(first), nil)
		require.NotNil(t, pending)
		done := completeSIWCTextTurn(pending, []byte(siwcTestCompleted))
		require.NotNil(t, done)
		require.Empty(t, pending.id)
		return done
	}
	prev := begin(first)
	t.Run("output limit is part of the option digest", func(t *testing.T) {
		initial := req(first)
		initial["max_output_tokens"] = json.Number("128")
		done := completeSIWCTextTurn(prepareSIWCTextTurn(initial, "a", len(first), nil), []byte(siwcTestCompleted))
		require.NotNil(t, done)
		m := req(history)
		m["max_output_tokens"] = json.Number("128")
		require.NotNil(t, prepareSIWCTextTurn(m, "a", len(history), done))
		require.Equal(t, "resp_1", m["previous_response_id"])
		for _, limit := range []any{json.Number("64"), json.Number("-1"), json.Number("1.2"), "128", nil} {
			m := req(history)
			m["max_output_tokens"] = limit
			prepareSIWCTextTurn(m, "a", len(history), done)
			require.NotContains(t, m, "previous_response_id")
		}
	})
	m := req(history)
	next := prepareSIWCTextTurn(m, "a", len(history), prev)
	require.NotNil(t, next)
	require.Equal(t, "resp_1", m["previous_response_id"])
	require.Equal(t, req(siwcTestFollowUp)["input"], m["input"])
	done := completeSIWCTextTurn(next, []byte(strings.ReplaceAll(siwcTestCompleted, "_1", "_2")))
	require.NotNil(t, done)
	m = req(history + "," + strings.ReplaceAll(siwcTestTextReply, "_1", "_2") + "," + siwcTestFollowUp)
	require.NotNil(t, prepareSIWCTextTurn(m, "a", len(history)+256, done))
	require.Equal(t, "resp_2", m["previous_response_id"])
	require.Equal(t, req(siwcTestFollowUp)["input"], m["input"])

	for name, change := range map[string]func(map[string]any){
		"model":        func(m map[string]any) { m["model"] = "other" },
		"instructions": func(m map[string]any) { m["instructions"] = "different" },
		"tier":         func(m map[string]any) { m["service_tier"] = "priority" },
		"tools":        func(m map[string]any) { m["tools"] = []any{map[string]any{"type": "web_search"}} },
		"reasoning":    func(m map[string]any) { m["reasoning"] = map[string]any{"effort": "low"} },
		"explicit":     func(m map[string]any) { m["previous_response_id"] = "resp_prior" },
		"input":        func(m map[string]any) { m["input"].([]any)[0].(map[string]any)["content"] = "changed" },
		"assistant":    func(m map[string]any) { m["input"].([]any)[1].(map[string]any)["id"] = "msg_2" },
		"missing field": func(m map[string]any) {
			delete(m["input"].([]any)[1].(map[string]any)["content"].([]any)[0].(map[string]any), "annotations")
		},
		"ciphertext":     func(m map[string]any) { m["input"].([]any)[2].(map[string]any)["encrypted_content"] = "opaque" },
		"remote":         func(m map[string]any) { m["input"].([]any)[2] = map[string]any{"type": "item_reference", "id": "ref"} },
		"out of order":   func(m map[string]any) { m["input"].([]any)[2] = m["input"].([]any)[1] },
		"missing output": func(m map[string]any) { m["input"] = []any{m["input"].([]any)[0], m["input"].([]any)[2]} },
	} {
		t.Run(name, func(t *testing.T) {
			m := req(history)
			change(m)
			before, err := marshalOpenAIUpstreamJSON(m)
			require.NoError(t, err)
			prepareSIWCTextTurn(m, "a", len(history), prev)
			after, err := marshalOpenAIUpstreamJSON(m)
			require.NoError(t, err)
			require.Equal(t, string(before), string(after))
		})
	}
	for _, scope := range []string{"", "other-thread"} {
		m = req(history)
		prepareSIWCTextTurn(m, scope, len(history), prev)
		require.NotContains(t, m, "previous_response_id")
	}
	require.Nil(t, prepareSIWCTextTurn(req(history), "a", siwcTextTurnMaxBytes+1, prev))
	small := siwcTestFollowUp + "," + siwcTestTextReply + "," + siwcTestFollowUp
	m = req(small)
	prepareSIWCTextTurn(m, "a", len(small), begin(siwcTestFollowUp))
	require.NotContains(t, m, "previous_response_id")
	pending := prepareSIWCTextTurn(req(first), "a", len(first), nil)
	for from, to := range map[string]string{
		"response.completed": "response.incomplete", "resp_1": "", "output_text": "refusal",
		`"annotations":[]`: `"annotations":[{"type":"url_citation"}]`,
		`"output":`:        `"usage":{"output_tokens_details":{"reasoning_tokens":1}},"output":`,
		siwcTestTextReply:  siwcTestTextReply + `,{"type":"reasoning"}`,
	} {
		require.Nil(t, completeSIWCTextTurn(pending, []byte(strings.Replace(siwcTestCompleted, from, to, 1))), from)
	}
}
