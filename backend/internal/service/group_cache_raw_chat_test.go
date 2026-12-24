//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Some raw Chat providers only report progressive usage. A later finish without
// usage must not turn that earlier frame into a confirmed cache-floor sample.
func TestGroupCacheControlRawChatProgressiveUsage(t *testing.T) {
	const path = "/v1/chat/completions"
	const usage = `"usage":{"prompt_tokens":1000,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":100}}`
	const partial = `"choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":null}]`
	const finish = `"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]`
	for _, tc := range []struct {
		name   string
		frames []string
		want   int
	}{
		{"early only", []string{partial + "," + usage, finish}, 100},
		{"on finish", []string{partial, finish + "," + usage}, 600},
		{"final usage", []string{partial, finish, `"choices":[],` + usage}, 600},
		{"early then final", []string{partial + "," + usage, finish, `"choices":[],` + usage}, 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := cacheControlTestKey(100)
			key.Group.CacheHitRateFloor = 60
			key.Group.CacheHitRateJitter = new(0.0)
			ctx := WithAPIKeyForUsageContext(context.Background(), key)
			var stream strings.Builder
			for _, frame := range tc.frames {
				stream.WriteString("data: {" + frame + "}\n\n")
			}
			stream.WriteString("data: [DONE]\n\n")
			logs, bills := &openAIRecordUsageLogRepoStub{}, &openAIRecordUsageBillingRepoStub{}
			svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, nil, nil, nil)
			svc.cfg = rawChatCompletionsTestConfig()
			svc.httpUpstream = &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
				Body: io.NopCloser(strings.NewReader(stream.String())),
			}}
			account := forceChatResponsesFallbackAccount()
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, path, nil)
			c.Set("api_key", key)
			SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
			body := []byte(`{"model":"gpt-5.1","messages":[{"role":"user","content":"hi"}],"stream":true,"stream_options":{"include_usage":true}}`)
			result, err := svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, 100, result.Usage.CacheReadInputTokens)
			require.NoError(t, svc.RecordUsage(ctx, &OpenAIRecordUsageInput{Result: result, Account: account, APIKey: key, User: &User{ID: 5}, InboundEndpoint: path}))
			clientReads := -1
			for line := range strings.SplitSeq(rec.Body.String(), "\n") {
				if val := gjson.Get(strings.TrimPrefix(line, "data: "), "usage.prompt_tokens_details.cached_tokens"); val.Exists() {
					clientReads = int(val.Int())
				}
			}
			require.Equal(t, tc.want, clientReads)
			require.Equal(t, clientReads, logs.lastLog.CacheReadTokens)
			require.Equal(t, clientReads, bills.lastCmd.CacheReadTokens)
		})
	}
}
