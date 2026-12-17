package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIStreamingAttemptHeaders(t *testing.T) {
	for _, tc := range []struct{ platform, upstreamID string }{
		{PlatformOpenAI, "final"}, {PlatformOpenAI, ""},
		{PlatformGrok, "final"}, {PlatformGrok, ""},
	} {
		t.Run(tc.platform+"/upstream-id="+tc.upstreamID, func(t *testing.T) {
			cfg := &config.Config{}
			svc := &OpenAIGatewayService{cfg: cfg, responseHeaderFilter: compileResponseHeaderFilter(cfg)}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			c.Header("X-Request-Id", "gateway")
			c.Header("Vary", "Origin")
			run := func(id int64, headers http.Header, body string) error {
				resp := &http.Response{StatusCode: http.StatusOK, Header: headers, Body: io.NopCloser(strings.NewReader(body))}
				_, err := svc.handleStreamingResponse(c.Request.Context(), resp, c, &Account{ID: id, Platform: tc.platform}, time.Now(), "model", "model")
				return err
			}
			err := run(1, http.Header{
				"X-Request-Id": {"discard"}, "Retry-After": {"10"}, "X-Ratelimit-Remaining-Tokens": {"1"},
				"Date": {"Wed, 16 Dec 2026 04:00:00 GMT"}, "Vary": {"X-Discard"},
			}, `data: {"type":"response.created","response":{"id":"resp_discard"}}`+"\n\n"+
				`data: {"type":"response.completed","response":{"id":"resp_discard","output":[]}}`+"\n\n")
			var failover *UpstreamFailoverError
			require.ErrorAs(t, err, &failover)
			require.False(t, c.Writer.Written())
			require.Equal(t, "gateway", c.Writer.Header().Get("X-Request-Id"))

			headers := http.Header{"Vary": {"Accept-Encoding"}, "Content-Type": {"application/json"}}
			if tc.upstreamID != "" {
				headers.Set("X-Request-Id", tc.upstreamID)
			}
			require.NoError(t, run(2, headers, `data: {"type":"response.output_text.delta","delta":"ok"}`+"\n\n"+
				`data: {"type":"response.completed","response":{"usage":{"input_tokens":2,"output_tokens":1}}}`+"\n\n"))
			got := rec.Result().Header
			require.Equal(t, []string{firstNonEmpty(tc.upstreamID, "gateway")}, got.Values("X-Request-Id"))
			require.Empty(t, got.Values("Date"))
			require.NotContains(t, rec.Body.String(), "resp_discard")
			require.Empty(t, got.Values("X-Ratelimit-Remaining-Tokens"))
			require.Empty(t, got.Values("Retry-After"))
			require.ElementsMatch(t, []string{"Origin", "Accept-Encoding"}, got.Values("Vary"))
			require.Equal(t, []string{"text/event-stream"}, got.Values("Content-Type"))
		})
	}
}

func TestOpenAIStreamingTextDeltaMixedEvents(t *testing.T) {
	for _, dataKey := range []string{"data", `d\u0061ta`} {
		t.Run(dataKey, func(t *testing.T) {
			svc := &OpenAIGatewayService{cfg: &config.Config{}, toolCorrector: NewCodexToolCorrector()}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			source := strings.Join([]string{
				`data: {"type":"response.output_text.delta","delta":"text","usage":{"input_tokens":7,"output_tokens":2}}`,
				`data: {"type":"response.output_text.delta","delta":"!","` + dataKey + `":[{"b64_json":"abc","size":"1024x1024"}]}`,
				`data: {"type":"response.output_text.delta","delta":"?","function_call":{"name":"apply_patch","arguments":"{}"}}`,
				`data: {"type":"response.output_item.done","output_index":1,"item":{"type":"web_search_call","status":"completed","id":"ws_1"}}`,
				`data: {"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","name":"apply_patch","id":"fc_1","arguments":"{}"}}`,
				`data: {"type":"response.completed","response":{"id":"resp_ok","output":[]}}`,
			}, "\n\n") + "\n\n"
			resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(source))}
			result, err := svc.handleStreamingResponse(c.Request.Context(), resp, c, &Account{ID: 1, Platform: PlatformOpenAI}, time.Now(), "model", "model")
			require.NoError(t, err)
			require.Equal(t, 1, result.imageCount)
			require.Equal(t, []string{"1024x1024"}, result.imageOutputSizes)
			require.Equal(t, 1, result.searchCount)
			require.Equal(t, 7, result.usage.InputTokens)
			require.Equal(t, 2, result.usage.OutputTokens)
			_, terminal, ok := extractOpenAISSETerminalEvent(rec.Body.String())
			require.True(t, ok)
			require.Equal(t, "ws_1", gjson.GetBytes(terminal, "response.output.0.id").String())
			// The compatibility function_call field is corrected, while native
			// output_item.done items must survive the terminal rebuild verbatim.
			require.Contains(t, rec.Body.String(), `"function_call":{"name":"edit"`)
			require.Equal(t, "apply_patch", gjson.GetBytes(terminal, "response.output.1.name").String())
		})
	}
}

func BenchmarkOpenAIStreamingTextDeltas(b *testing.B) {
	gin.SetMode(gin.TestMode)
	svc := &OpenAIGatewayService{cfg: &config.Config{}, toolCorrector: NewCodexToolCorrector()}
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	const frame = `data: {"type":"response.output_text.delta","delta":"hello","output_index":0,"content_index":0}` + "\n\n"
	source := strings.Repeat(frame, 1000) + `data: {"type":"response.completed","response":{"id":"resp_mock","status":"completed","usage":{"input_tokens":10,"output_tokens":1000}}}` + "\n\n"
	b.ReportAllocs()
	for b.Loop() {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(source))}
		result, err := svc.handleStreamingResponse(c.Request.Context(), resp, c, account, time.Now(), "gpt-5", "gpt-5")
		if err != nil || result == nil || result.usage == nil || result.usage.OutputTokens != 1000 || result.usage.InputTokens != 10 || strings.Count(rec.Body.String(), frame) != 1000 {
			b.Fatalf("incorrect stream or usage: %v", err)
		}
	}
}
