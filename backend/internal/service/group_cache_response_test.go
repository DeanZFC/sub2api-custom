//go:build unit

package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGroupCacheControlFloorResponseEvidence(t *testing.T) {
	key := cacheControlTestKey(100)
	key.Group.CacheHitRateFloor = 60
	key.Group.CacheHitRateJitter = new(0.0)
	key.Group.CacheCompensateZero = true
	for _, body := range []string{
		`{"usage":{"input_tokens":1000}}`,
		`{"usage":{"input_tokens":1000,"cached_tokens":null}}`,
		`{"usage":{"input_tokens":1000,"cached_tokens":"0"}}`,
		`{"usage":{"input_tokens":1000,"cached_tokens":0.5}}`,
		`{"usage":{"input_tokens":1000,"cached_tokens":-1}}`,
		`{"usage":{"input_tokens":1000,"cached_tokens":0,"prompt_cache_hit_tokens":300}}`,
		`{"type":"response.in_progress","response":{"usage":{"input_tokens":1000,"cached_tokens":0}}}`,
		`{"type":"response.failed","response":{"usage":{"input_tokens":1000,"cached_tokens":1}}}`,
		`{"data":{"response":{"status":"incomplete","usage":{"input_tokens":1000,"cached_tokens":1}}}}`,
		`{"usage":{"input_tokens":1000,"input_tokens_details":{"cached_tokens":100,"image_tokens":10}}}`,
	} {
		require.Equal(t, body, string(rewriteCacheUsageJSON([]byte(body), key, "request")))
	}
	const body = `{"data":{"usage":{"prompt_tokens":1000,"prompt_tokens_details":{"cached_tokens":100},"prompt_cache_hit_tokens":100,"prompt_cache_miss_tokens":900}}}`
	out := rewriteCacheUsageJSON([]byte(body), key, "request")
	require.Equal(t, out, rewriteCacheUsageJSON(out, key, "request"))
	node := gjson.GetBytes(out, "data.usage")
	require.EqualValues(t, 600, node.Get("prompt_tokens_details.cached_tokens").Int())
	require.EqualValues(t, 600, node.Get("prompt_cache_hit_tokens").Int())
	require.EqualValues(t, 400, node.Get("prompt_cache_miss_tokens").Int())
}

func TestGroupCacheControlEmbeddingsRetainsOriginalAndResponseSeed(t *testing.T) {
	key := cacheControlTestKey(100)
	key.Group.CacheHitRateFloor = 60
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/embeddings", nil)
	c.Set("api_key", key)
	svc := &OpenAIGatewayService{}
	finish := svc.beginCacheUsage(c, &Account{Platform: PlatformOpenAI}, nil)
	require.NotNil(t, finish)
	body := []byte(`{"usage":{"prompt_tokens":10000,"total_tokens":10000,"prompt_tokens_details":{"cached_tokens":500}}}`)
	raw := extractOpenAIEmbeddingsUsage(body)
	c.Data(http.StatusOK, "application/json", body)
	result := &OpenAIForwardResult{Usage: raw}
	finish(&result)
	require.True(t, result.Usage.CacheReadKnown)
	require.Equal(t, 500, result.Usage.CacheReadInputTokens)
	require.NotEmpty(t, result.cacheControlRequestID)
	clientReads := gjson.GetBytes(rec.Body.Bytes(), "usage.prompt_tokens_details.cached_tokens").Int()
	require.GreaterOrEqual(t, clientReads, int64(6000))
	require.LessOrEqual(t, clientReads, int64(6100))
	billed := *result
	billed.controlCacheReads(key, "different-detached-id")
	require.EqualValues(t, clientReads, billed.Usage.CacheReadInputTokens)
}

func TestGroupCacheControlFloorNeedsCompleteTurnEvidence(t *testing.T) {
	key := cacheControlTestKey(100)
	key.Group.CacheHitRateFloor = 60
	key.Group.CacheCompensateZero = true
	key.Group.CacheHitRateJitter = new(0.0)
	for _, known := range []bool{true, false} {
		var total OpenAIUsage
		accumulateOpenAIUsage(&total, OpenAIUsage{InputTokens: 400, CacheReadKnown: known})
		accumulateOpenAIUsage(&total, OpenAIUsage{InputTokens: 600, CacheReadKnown: true})
		require.Equal(t, known, total.CacheReadKnown)
		state := &cacheUsageResponse{}
		state.setSourceUsage(total)
		payload := []byte(`{"usage":{"input_tokens":1000,"input_tokens_details":{"cached_tokens":0}}}`)
		out := state.rewrite(payload, key, "test")
		want := 0
		if known {
			want = 600
		}
		require.EqualValues(t, want, gjson.GetBytes(out, "usage.input_tokens_details.cached_tokens").Int())
	}
}

func TestGroupCacheControlFloorOnlyCompensatesFinalResponsesSSE(t *testing.T) {
	key := cacheControlTestKey(100)
	key.Group.CacheHitRateFloor = 60
	key.Group.CacheHitRateJitter = new(0.0)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Set("api_key", key)
	finish := (&OpenAIGatewayService{}).beginCacheUsage(c, &Account{Platform: PlatformOpenAI}, nil)
	require.NotNil(t, finish)
	c.Header("Content-Type", "text/event-stream")
	const data = "data: {\"response\":{\"usage\":{\"input_tokens\":100,\"cached_tokens\":10}}}\r\n\r\n"
	const interim = "event: response.in_progress\r\n" + data
	const terminal = "event: response.completed\r\n"
	_, err := c.Writer.WriteString(interim + terminal + data)
	require.NoError(t, err)
	var result *OpenAIForwardResult
	finish(&result)
	require.Equal(t, interim+terminal+"data: {\"response\":{\"usage\":{\"input_tokens\":100,\"cached_tokens\":60}}}\r\n\r\n", rec.Body.String())
}
