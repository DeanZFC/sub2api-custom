package service

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func diagnosticTestService() *OpenAIGatewayService {
	cfg := &config.Config{}
	cfg.JWT.Secret = "test-only-cache-diagnostics-scope"
	return &OpenAIGatewayService{cfg: cfg}
}

func TestCacheDiagnosticsFingerprints(t *testing.T) {
	svc := diagnosticTestService()
	c, _ := gin.CreateTestContext(nil)
	c.Set("api_key", &APIKey{ID: 115})
	body := `{"model":"gpt-6.3-astra","prompt_cache_key":"client-private-key","instructions":"secret-instructions","tools":[{"name":"private-tool"}],"input":[{"role":"developer","content":"secret-developer"},{"role":"user","content":"private-input compaction_trigger"}]}`
	sample := func(body string) *CacheDiagnostics {
		return svc.cacheDiagnosticsForRequest(c, []byte(body))
	}
	original := sample(body)
	require.NotNil(t, original)
	require.Equal(t, original, sample(body))
	require.Equal(t, original, sample(`{"type":"response.create","response":`+body+`}`))
	require.False(t, original.CompactionTrigger)
	require.Positive(t, original.PrefixBytes)
	for _, digest := range []string{original.ScopeHash, original.PromptCacheKeyHash, original.PrefixHash, original.ToolsHash, original.SystemHash} {
		require.Regexp(t, "^[a-f0-9]{32}$", digest)
	}
	encoded, err := json.Marshal(original)
	require.NoError(t, err)
	for _, secret := range []string{"client-private-key", "secret-instructions", "secret-developer", "private-input", "private-tool", svc.cfg.JWT.Secret} {
		require.NotContains(t, string(encoded), secret)
	}
	for _, change := range []struct {
		part                         string
		cache, prefix, system, tools bool
	}{
		{"client-private-key", true, false, false, false},
		{"private-input", false, true, false, false},
		{"secret-instructions", false, false, true, false},
		{"secret-developer", false, true, true, false},
		{"private-tool", false, false, false, true},
	} {
		t.Run(change.part, func(t *testing.T) {
			next := sample(strings.Replace(body, change.part, "changed", 1))
			require.Equal(t, original.ScopeHash, next.ScopeHash)
			require.Equal(t, change.cache, original.PromptCacheKeyHash != next.PromptCacheKeyHash)
			require.Equal(t, change.prefix, original.PrefixHash != next.PrefixHash)
			require.Equal(t, change.system, original.SystemHash != next.SystemHash)
			require.Equal(t, change.tools, original.ToolsHash != next.ToolsHash)
		})
	}
	other := svc.cacheDiagnosticsForKey(116, []byte(body))
	require.NotEqual(t, original.ScopeHash, other.ScopeHash)
	require.NotEqual(t, original.PromptCacheKeyHash, other.PromptCacheKeyHash)
	require.NotEqual(t, original.PrefixHash, other.PrefixHash)
	svc.cfg.JWT.Secret = "new-test-scope"
	require.NotEqual(t, original.ScopeHash, sample(body).ScopeHash)
	svc.cfg.JWT.Secret = ""
	require.Nil(t, sample(body))
}

func TestCacheDiagnosticsPrefixAndTrigger(t *testing.T) {
	svc := diagnosticTestService()
	sample := func(body string) *CacheDiagnostics {
		return svc.cacheDiagnosticsForKey(100, []byte(body))
	}
	first := `{"role":"user","content":"` + strings.Repeat("问", 4096) + `"}`
	a := sample(`{"input":[` + first + `]}`)
	b := sample(`{"input":[` + first + `,{"type":"compaction_trigger"}]}`)
	require.Equal(t, 4096, a.PrefixBytes)
	require.Equal(t, a.PrefixHash, b.PrefixHash)
	require.False(t, a.CompactionTrigger)
	require.True(t, b.CompactionTrigger)
	require.Empty(t, b.ToolsHash)
	require.Empty(t, b.SystemHash)
	require.Empty(t, b.PromptCacheKeyHash)
	require.NotEmpty(t, sample(`{"input":"plain text"}`).PrefixHash)
	chat := sample(`{"messages":[{"role":"system","content":"rules"},{"role":"user","content":"hi"}],"functions":[{"name":"run"}]}`)
	require.NotEmpty(t, chat.PrefixHash)
	require.NotEmpty(t, chat.SystemHash)
	require.NotEmpty(t, chat.ToolsHash)
	require.Nil(t, svc.cacheDiagnosticsForRequest(nil, []byte(`{"input":[]}`)))
	require.Nil(t, sample(""))
	require.Nil(t, sample("[]"))
}

func TestCacheDiagnosticsUsageEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, fields    string
		reported, known bool
		cached          int
	}{
		{"explicit zero", `,"input_tokens_details":{"cached_tokens":0}`, true, true, 0},
		{"chat hit", `,"prompt_tokens_details":{"cached_tokens":1536}`, true, true, 1536},
		{"missing", "", false, false, 0},
		{"null", `,"cached_tokens":null`, false, false, 0},
		{"conflicting", `,"cache_read_tokens":0,"cached_tokens":6`, true, false, 0},
		{"incorrect type", `,"cached_tokens":"0"`, false, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"usage":{"input_tokens":2000,"output_tokens":20` + tc.fields + `}}`)
			usage, ok := extractOpenAIUsageFromJSONBytes(body)
			require.True(t, ok)
			r := &OpenAIForwardResult{Usage: usage, CacheDiagnostics: &CacheDiagnostics{Version: 1}}
			d := r.usageCacheDiagnostics()
			require.Equal(t, tc.reported, d.CacheUsageReported)
			require.Equal(t, tc.known, d.CacheReadKnown)
			require.Equal(t, tc.cached, r.Usage.CacheReadInputTokens)
			require.False(t, r.CacheDiagnostics.CacheReadKnown)
			require.NotSame(t, r.CacheDiagnostics, d)
		})
	}
	require.Nil(t, (&OpenAIForwardResult{}).usageCacheDiagnostics())
}

func TestCacheDiagnosticsUsageAndBilling(t *testing.T) {
	repo := &openAIRecordUsageLogRepoStub{}
	billing := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(repo, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	svc.cfg.JWT.Secret = "test-only-secret"
	d := svc.cacheDiagnosticsForKey(42, []byte(`{"input":[{"type":"compaction_trigger"}]}`))
	input := &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{
			RequestID: "local-request", Model: "gpt-5.1", Duration: time.Second,
			UpstreamHeaders:  http.Header{"X-Request-Id": []string{"upstream-test-id"}},
			Usage:            OpenAIUsage{InputTokens: 4000, OutputTokens: 10, CacheReadInputTokens: 3000, CacheReadKnown: true, CacheUsageReported: true},
			CacheDiagnostics: d,
		},
		NativeCompactionV2: true,
		APIKey:             &APIKey{ID: 42}, User: &User{ID: 43},
		Account: &Account{ID: 44, Platform: PlatformOpenAI, Extra: map[string]any{AccountExtraUpstreamRequestIDHeader: "x-request-id"}},
	}
	require.NoError(t, svc.RecordUsage(context.Background(), input))
	row := repo.lastLog
	require.NotNil(t, row)
	require.Equal(t, 1000, row.InputTokens)
	require.Equal(t, 3000, row.CacheReadTokens)
	require.True(t, row.NativeCompactionV2)
	require.Equal(t, "upstream-test-id", *row.UpstreamRequestID)
	require.NotNil(t, row.CacheDiagnostics)
	require.True(t, row.CacheDiagnostics.CompactionTrigger)
	require.True(t, row.CacheDiagnostics.CacheReadKnown)
	require.True(t, row.CacheDiagnostics.CacheUsageReported)
	payload, err := json.Marshal(row)
	require.NoError(t, err)
	require.NotContains(t, string(payload), d.ScopeHash)
	input.Result.CacheDiagnostics = nil
	input.Result.RequestID = "other-request"
	require.NoError(t, svc.RecordUsage(context.Background(), input))
	require.Nil(t, repo.lastLog.CacheDiagnostics)
	require.Equal(t, row.ActualCost, repo.lastLog.ActualCost)
	require.Positive(t, row.ActualCost)
}

func TestCacheDiagnosticsStreamEvidence(t *testing.T) {
	svc := diagnosticTestService()
	for _, tc := range []struct {
		name, terminal string
		known          bool
	}{
		{"explicit zero", `{"type":"response.completed","response":{"usage":{"input_tokens":4096,"output_tokens":20,"input_tokens_details":{"cached_tokens":0}}}}`, true},
		{"missing", `{"type":"response.completed","response":{"usage":{"input_tokens":4096,"output_tokens":20}}}`, false},
		{"failed", `{"type":"response.failed","response":{"usage":{"input_tokens":4096,"output_tokens":20,"input_tokens_details":{"cached_tokens":0}}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &OpenAIForwardResult{CacheDiagnostics: &CacheDiagnostics{Version: 1}}
			svc.parseSSEUsage(`{"type":"response.created","response":{"usage":{"input_tokens":4096,"input_tokens_details":{"cached_tokens":12}}}}`, &r.Usage)
			svc.parseSSEUsage(tc.terminal, &r.Usage)
			svc.parseSSEUsage("[DONE]", &r.Usage)
			require.Equal(t, tc.known, r.usageCacheDiagnostics().CacheReadKnown)
		})
	}
}

func BenchmarkCacheDiagnosticsLongContext(b *testing.B) {
	svc := diagnosticTestService()
	message := `{"role":"user","content":"` + strings.Repeat("a", 4000) + `"},`
	body := []byte(`{"model":"gpt-6.3-astra","prompt_cache_key":"key","instructions":"guide","input":[` + strings.Repeat(message, 240) + `{"type":"compaction_trigger"}]}`)
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		svc.cacheDiagnosticsForKey(1, body)
	}
}
