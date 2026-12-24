//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func cacheControlTestKey(limit float64) *APIKey {
	g := &Group{ID: 41, Platform: PlatformOpenAI, RateMultiplier: 0.75, CacheControlEnabled: true, CacheHitRateLimit: limit}
	return &APIKey{ID: 101, GroupID: &g.ID, Group: g, Quota: 100}
}

func TestGroupCacheControlRangeAndConservation(t *testing.T) {
	key := cacheControlTestKey(80.25)
	seen := map[int]bool{}
	for i := range 500 {
		id := strconv.Itoa(i)
		u := OpenAIUsage{InputTokens: 10000, CacheCreation5mTokens: 100, CacheCreation1hTokens: 200, CacheReadInputTokens: 9000, OutputTokens: 71}
		u.controlCacheReads(key, id)
		kept := u.CacheReadInputTokens
		seen[kept] = true
		require.GreaterOrEqual(t, kept, 8025)
		require.LessOrEqual(t, kept, 8125)
		require.Equal(t, 9700, u.billingUsageTokens().InputTokens+kept)
		require.Equal(t, 71, u.OutputTokens)
		require.Equal(t, 300, u.billingUsageTokens().CacheCreationTokens)
		replay := u
		replay.controlCacheReads(key, id)
		require.Equal(t, u, replay)
		ai := OpenAIUsage{InputTokens: 10000, CacheCreationInputTokens: 300, CacheReadInputTokens: 9000, OutputTokens: 71}
		ai.controlCacheReads(key, id)
		require.Equal(t, kept, ai.CacheReadInputTokens)
		require.Equal(t, u.billingUsageTokens().InputTokens, ai.billingUsageTokens().InputTokens)
		require.Equal(t, 10000, ai.InputTokens)
	}
	require.Greater(t, len(seen), 80)

	for _, limit := range []float64{0, 99.83, 100} {
		key := cacheControlTestKey(limit)
		for i := range 150 {
			kept := controlledCacheReads(key, strconv.Itoa(i), 10000, 10000)
			base := int(math.Round(limit * 100))
			require.GreaterOrEqual(t, kept, base)
			require.LessOrEqual(t, kept, min(10000, base+100))
		}
	}
	require.Equal(t, 0, controlledCacheReads(key, "small", 1, 1))
	require.Equal(t, 8025, controlledCacheReads(key, "unchanged", 10000, 8025))
	require.Equal(t, 0, controlledCacheReads(key, "missing", 0, 0))
	require.Equal(t, 9000, controlledCacheReads(nil, "missing", 10000, 9000))
	key.Group.CacheControlEnabled = false
	require.Equal(t, 9000, controlledCacheReads(key, "disabled", 10000, 9000))
}

func cacheTestHTTP(t *testing.T, key *APIKey, path string) (*gin.Context, func([]byte) []byte) {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", path, nil)
	c.Set("api_key", key)
	ctx := context.WithValue(c.Request.Context(), ctxkey.ClientRequestID, "cache-client")
	c.Request = c.Request.WithContext(WithAPIKeyForUsageContext(ctx, key))
	s := &OpenAIGatewayService{}
	finish := s.beginCacheUsage(c, &Account{Platform: PlatformOpenAI}, nil)
	if finish == nil {
		return c, nil
	}
	t.Cleanup(func() {
		var result *OpenAIForwardResult
		finish(&result)
	})
	if w, ok := c.Writer.(*cacheUsageWriter); ok {
		return c, w.rewrite
	}
	return c, nil
}

func TestGroupCacheControlOpenAIResponseAndBilling(t *testing.T) {
	key := cacheControlTestKey(80)
	const model = "gpt-5.1"
	c, rewrite := cacheTestHTTP(t, key, "/v1/responses")
	require.NotNil(t, rewrite)
	const raw = `{"type":"response.completed","response":{"output":[{"text":"do not change 9500"}],"usage":{"input_tokens":10000,"output_tokens":62,"input_tokens_details":{"cached_tokens":9500,"cache_write_tokens":200},"total_tokens":10062}}}`
	buf := []byte(raw)
	out := rewrite(buf)
	require.Equal(t, raw, string(buf))
	require.Equal(t, out, rewrite(out))
	require.Equal(t, "do not change 9500", gjson.GetBytes(out, "response.output.0.text").String())
	usage, ok := extractOpenAIUsageFromJSONBytes(out)
	require.True(t, ok)
	require.GreaterOrEqual(t, usage.CacheReadInputTokens, 8000)
	require.LessOrEqual(t, usage.CacheReadInputTokens, 8100)
	require.Equal(t, 10000, usage.InputTokens)
	require.Equal(t, 62, usage.OutputTokens)
	require.Equal(t, 200, usage.CacheCreationInputTokens)

	original, _ := extractOpenAIUsageFromJSONBytes(buf)
	logs := &openAIRecordUsageLogRepoStub{}
	bills := &openAIRecordUsageBillingRepoStub{}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, nil, nil, nil)
	ctx := WithAPIKeyUsageSnapshot(c.Request.Context(), key)
	var fingerprint string
	for range 2 {
		result := &OpenAIForwardResult{
			Model: model, RequestID: "upstream-id", Stream: true, Usage: original,
			TurnUsages: []OpenAIUsage{
				{InputTokens: 8000, CacheReadInputTokens: 7800, CacheCreationInputTokens: 200, OutputTokens: 48},
				{InputTokens: 2000, CacheReadInputTokens: 1700, OutputTokens: 14},
			},
		}
		require.NoError(t, svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
			Result: result, APIKey: &APIKey{ID: 101}, User: &User{ID: 5}, APIKeyService: &openAIRecordUsageAPIKeyQuotaStub{},
			Account: &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{"quota_daily_limit": 100.0}},
		}))
		log, cmd := logs.lastLog, bills.lastCmd
		require.NotNil(t, cmd)
		require.NotNil(t, log)
		require.Equal(t, "client:cache-client", cmd.RequestID)
		require.Equal(t, usage.CacheReadInputTokens, cmd.CacheReadTokens)
		require.Equal(t, usage.CacheReadInputTokens, log.CacheReadTokens)
		require.Equal(t, original.CacheReadInputTokens, result.TurnUsages[0].CacheReadInputTokens+result.TurnUsages[1].CacheReadInputTokens)
		require.Equal(t, original, result.Usage)
		require.Equal(t, new(original.CacheReadInputTokens), log.UpstreamCacheReadTokens)
		require.Equal(t, 9800-usage.CacheReadInputTokens, log.InputTokens)
		require.Equal(t, log.InputTokens, cmd.InputTokens)
		require.Equal(t, 10062, log.TotalTokens())
		want := expectedOpenAICost(t, svc, model, usage, key.Group.RateMultiplier)
		require.InDelta(t, want.TotalCost, log.TotalCost, 1e-10)
		require.Equal(t, QuantizeUsageBillingAmount(want.ActualCost), cmd.BalanceCost)
		require.Equal(t, cmd.BalanceCost, cmd.APIKeyQuotaCost)
		raw := expectedOpenAICost(t, svc, model, original, key.Group.RateMultiplier)
		require.Equal(t, QuantizeUsageBillingAmount(raw.TotalCost), cmd.AccountQuotaCost)
		require.NotNil(t, log.AccountStatsCost)
		require.InDelta(t, raw.TotalCost, *log.AccountStatsCost, 1e-10)
		require.Less(t, *log.AccountStatsCost, log.TotalCost)
		require.Equal(t, cmd.BalanceCost, log.ActualCost)
		if fingerprint != "" {
			require.Equal(t, fingerprint, cmd.RequestFingerprint)
		}
		fingerprint = cmd.RequestFingerprint
	}
}

func TestGroupCacheControlClaudeResponseAndBilling(t *testing.T) {
	key := cacheControlTestKey(80)
	key.Group.Platform = PlatformAnthropic
	c, rewrite := cacheTestHTTP(t, key, "/v1/messages")
	const start = `{"type":"message_start","message":{"usage":{"input_tokens":200,"cache_creation_input_tokens":300,"cache_read_input_tokens":9500,"output_tokens":1}}}`
	const delta = `{"type":"message_delta","usage":{"output_tokens":56}}`
	require.Nil(t, rewrite)
	logs := &openAIRecordUsageLogRepoStub{}
	bills := &openAIRecordUsageBillingRepoStub{}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(logs, bills, nil, nil)
	const model = "claude-sonnet-4"
	svc.channelService = newTestChannelServiceForStats(t, &Channel{ID: 1, Status: StatusActive,
		AccountStatsPricingRules: []AccountStatsPricingRule{{GroupIDs: []int64{key.Group.ID}, Pricing: []ChannelModelPricing{{
			Models: []string{model}, BillingMode: BillingModeToken, InputPrice: new(2e-6), CacheReadPrice: new(0.5e-6),
		}}}},
	}, key.Group.ID, PlatformAnthropic)
	svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)
	r := &ForwardResult{Model: model, Stream: true}
	parseSSEUsagePassthrough(start, &r.Usage)
	parseSSEUsagePassthrough(delta, &r.Usage)
	require.NoError(t, svc.RecordUsage(c.Request.Context(), &RecordUsageInput{
		Result: r, APIKey: key, User: &User{ID: 1}, Account: &Account{ID: 2, Platform: PlatformAnthropic},
	}))
	log := logs.lastLog
	require.NotNil(t, log)
	require.Equal(t, 10056, log.TotalTokens())
	require.Equal(t, 200, log.InputTokens)
	require.Equal(t, 9500, log.CacheReadTokens)
	require.Equal(t, 9500, bills.lastCmd.CacheReadTokens)
	require.NotNil(t, log.AccountStatsCost)
	require.InDelta(t, 200*2e-6+9500*0.5e-6, *log.AccountStatsCost, 1e-10)
}

func TestGroupCacheControlResponseFormats(t *testing.T) {
	key := cacheControlTestKey(80)
	_, rewrite := cacheTestHTTP(t, key, "/v1/chat/completions")
	raw := []byte(`{"usage":{"prompt_tokens":10000,"prompt_cache_hit_tokens":9650,"prompt_cache_miss_tokens":350,"prompt_tokens_details":{"cached_tokens":9650},"completion_tokens":56}}`)
	cc := gjson.GetBytes(rewrite(raw), "usage")
	reads := cc.Get("prompt_cache_hit_tokens").Int()
	require.GreaterOrEqual(t, reads, int64(8000))
	require.LessOrEqual(t, reads, int64(8100))
	require.Equal(t, reads, cc.Get("prompt_tokens_details.cached_tokens").Int())
	require.Equal(t, int64(10000)-reads, cc.Get("prompt_cache_miss_tokens").Int())
	require.Equal(t, int64(10000), cc.Get("prompt_tokens").Int())
	require.Equal(t, int64(56), cc.Get("completion_tokens").Int())

	_, rewrite = cacheTestHTTP(t, key, "/v1/responses")
	for _, body := range []string{
		`{"usage":{"input_tokens":10000,"input_tokens_details":{"cached_tokens":8000}}}`,
		`{"usage":{"input_tokens":10,"output_tokens":5}}`,
		`{"usage":{"input_tokens":10,"cached_tokens":12}}`,
		`{"usage":{"cached_tokens":120`,
		`{"content":[{"usage":{"input_tokens":100,"cached_tokens":99}}]}`,
	} {
		require.Equal(t, body, string(rewrite([]byte(body))))
	}
	key.Group.CacheControlEnabled = false
	_, rewrite = cacheTestHTTP(t, key, "/v1/chat/completions")
	require.Nil(t, rewrite)
}

func TestGroupCacheControlOnlyOpenAIText(t *testing.T) {
	const usage = `{"input_tokens":10000,"input_tokens_details":{"cached_tokens":9500},"output_tokens":50}`
	const plain = `{"usage":` + usage + `}`
	for _, tc := range []struct {
		name, path, platform, model, request, response, upstream string
	}{
		{name: "image generation", path: "/v1/images/generations"},
		{name: "image edits", path: "/images/edits"},
		{name: "Claude messages with OpenAI account", path: "/v1/messages"},
		{name: "Claude model", model: "openai/claude-sonnet-4"},
		{name: "unknown model", model: "llama-3"},
		{name: "Claude upstream", upstream: "/v1/messages"},
		{name: "Claude response", response: `{"model":"claude-sonnet-4","usage":` + usage + `}`},
		{name: "Gemini group", platform: PlatformGemini},
		{name: "Anthropic group", platform: PlatformAnthropic},
		{name: "Composite group", platform: PlatformComposite},
		{name: "image model", model: "openai/gpt-image-2"},
		{name: "forced image tool", request: `{"tool_choice":{"type":"image_generation"}}`},
		{name: "image tool", response: `{"response":{"usage":` + usage + `,"tool_usage":{"image_gen":{"input_tokens":50}}}}`},
		{name: "image tool count", response: `{"data":{"response":{"usage":` + usage + `,"tool_usage":{"image_gen":{"images":1}}}}}`},
		{name: "image tool detail", response: `{"usage":` + usage + `,"tool_usage":{"image_gen":{"output_tokens_details":{"image_tokens":10}}}}`},
		{name: "cached image only", response: `{"usage":{"prompt_tokens":10000,"prompt_tokens_details":{"cached_tokens":9500,"cached_tokens_details":{"image_tokens":7000}}}}`},
		{name: "image output", response: `{"output":[{"type":"image_generation_call"}],"usage":` + usage + `}`},
		{name: "mixed tokens", response: `{"usage":{"input_tokens":10000,"input_tokens_details":{"image_tokens":7000,"cached_tokens":9500,"cached_tokens_details":{"image_tokens":7000,"text_tokens":2500}},"output_tokens":50}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := cacheControlTestKey(80)
			if tc.platform != "" {
				key.Group.Platform = tc.platform
			}
			path := firstNonEmpty(tc.path, "/v1/responses")
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("POST", path, nil)
			c.Set("api_key", key)
			account := &Account{ID: 3, Platform: PlatformOpenAI}
			result := &OpenAIForwardResult{Model: "gpt-5.1", Usage: OpenAIUsage{InputTokens: 10000, CacheReadInputTokens: 9500, OutputTokens: 50}}
			logs := &openAIRecordUsageLogRepoStub{}
			bills := &openAIRecordUsageBillingRepoStub{}
			svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, nil, nil, nil)
			finish := svc.beginCacheUsage(c, account, []byte(tc.request))
			SetOpsUpstreamModel(c, tc.model)
			SetActualOpenAIUpstreamEndpoint(c, tc.upstream)
			response := firstNonEmpty(tc.response, plain)
			c.Data(200, "application/json", []byte(response))
			if finish != nil {
				finish(&result)
			}
			require.Equal(t, response, rec.Body.String())
			require.NoError(t, svc.RecordUsage(c.Request.Context(), &OpenAIRecordUsageInput{
				Result: result, APIKey: key, User: &User{ID: 1}, Account: account, InboundEndpoint: path, UpstreamEndpoint: tc.upstream,
			}))
			require.Equal(t, 9500, logs.lastLog.CacheReadTokens)
			require.Equal(t, 500, logs.lastLog.InputTokens)
			require.Equal(t, 9500, bills.lastCmd.CacheReadTokens)
		})
	}
	require.False(t, cacheControlForcesImage([]byte(`{"model":"gpt-5.1","tools":[{"type":"image_generation"}]}`)))
	for _, r := range []OpenAIForwardResult{
		{ImageEndpoint: true}, {ImageCount: 1}, {UpstreamModel: "claude-4"}, {UpstreamResponseModel: "gemini-3-pro"},
		{Usage: OpenAIUsage{cacheReadMediaObserved: true}}, {Usage: OpenAIUsage{ImageInputTokens: 3}}, {Usage: OpenAIUsage{ImageOutputTokens: 3}},
		{TurnUsages: []OpenAIUsage{{ImageCacheReadTokens: 2}}},
	} {
		r.Usage.InputTokens, r.Usage.CacheReadInputTokens = 100, 99
		r.controlCacheReads(cacheControlTestKey(80), "image")
		require.Equal(t, 99, r.Usage.CacheReadInputTokens)
	}
}

func TestGroupCacheControlProbeKeepsUpstreamUsage(t *testing.T) {
	key := cacheControlTestKey(80)
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		budget := &groupProbeUsageBudget{}
		meter := NewGroupProbeMeter(budget, nil, nil, key.Group.ID, "gpt-5.1")
		ctx, ok := meter.Begin(WithAPIKeyGroupFallbackRouting(context.Background(), key), &Account{ID: 7, Platform: platform}, 100)
		require.True(t, ok)
		if platform == PlatformOpenAI {
			meter.ObserveOpenAI(ctx, &OpenAIForwardResult{Usage: OpenAIUsage{InputTokens: 20, CacheReadInputTokens: 19, CacheReadKnown: true}}, nil)
		} else {
			meter.Observe(ctx, &ForwardResult{Usage: ClaudeUsage{InputTokens: 1, CacheReadInputTokens: 19, CacheUsageReported: true}}, nil)
		}
		meter.RecordUsage(GroupProbeResult{Success: true}, 200)
		require.Len(t, budget.writes, 1)
		reads := 19
		require.Equal(t, reads, budget.writes[0].Tokens.CacheReadTokens)
		require.Equal(t, 20-reads, budget.writes[0].Tokens.InputTokens)
		require.Equal(t, int64(reads), *budget.writes[0].Attempt.CacheReadTokens)
	}
}

func TestGroupCacheControlRealForward(t *testing.T) {
	const (
		responses  = "/v1/responses"
		chat       = "/v1/chat/completions"
		messages   = "/v1/messages"
		emptyTool  = `"tool_usage":{"image_gen":{}},`
		zeroTool   = `"tool_usage":{"image_gen":{"images":0,"input_tokens":0,"output_tokens":0}},`
		imageEvent = "data: " + `{"type":"response.output_item.added","item":{"type":"image_generation_call","id":"ig_1"}}` + "\n\n"
	)
	for _, tc := range []struct {
		name, path, tool, early                  string
		history, chatUpstream, imageTokens, keep bool
		floor, zero, missing                     bool
	}{
		{name: "text", path: responses},
		{name: "chat", path: chat},
		{name: "floor responses", path: responses, floor: true},
		{name: "floor raw chat", path: chat, chatUpstream: true, floor: true},
		{name: "floor responses to chat", path: chat, floor: true},
		{name: "floor chat to responses", path: responses, chatUpstream: true, floor: true},
		{name: "zero responses to chat", path: chat, floor: true, zero: true},
		{name: "zero chat to responses", path: responses, chatUpstream: true, floor: true, zero: true},
		{name: "unknown responses to chat", path: chat, floor: true, missing: true},
		{name: "unknown chat to responses", path: responses, chatUpstream: true, floor: true, missing: true},
		{name: "messages", path: messages, keep: true},
		{name: "history", path: responses, history: true},
		{name: "chat history", path: chat, history: true},
		{name: "empty tool", path: responses, tool: emptyTool},
		{name: "zero tool", path: responses, tool: zeroTool},
		{name: "image usage", path: responses, history: true, imageTokens: true, keep: true},
		{name: "early generation", path: responses, early: imageEvent, keep: true},
		{name: "responses to chat image usage", path: chat, imageTokens: true, keep: true},
		{name: "responses to chat generation", path: chat, early: imageEvent, keep: true},
		{name: "responses to chat zero tool", path: chat, tool: zeroTool},
		{name: "chat to responses image usage", path: responses, chatUpstream: true, imageTokens: true, keep: true},
		{name: "chat to responses empty tool", path: responses, chatUpstream: true, tool: emptyTool},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				path := tc.path
				key := cacheControlTestKey(98)
				original := 9990
				if tc.floor {
					key.Group.CacheHitRateLimit = 100
					key.Group.CacheHitRateFloor = 60
					key.Group.CacheCompensateZero = true
					original = 1000
				}
				if tc.zero || tc.missing {
					original = 0
				}
				ctx := WithAPIKeyForUsageContext(context.WithValue(context.Background(), ctxkey.ClientRequestID, "cache-test"), key)
				details := fmt.Sprintf(`{"cached_tokens":%d}`, original)
				if tc.imageTokens {
					details = `{"cached_tokens":9990,"image_tokens":5}`
				} else if tc.missing {
					details = `{}`
				}
				response := `{"id":"resp_1","model":"gpt-5.1","status":"completed","object":"response","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],` + tc.tool +
					`"usage":{"input_tokens":10000,"input_tokens_details":` + details + `,"output_tokens":12,"total_tokens":10012}}`
				contentType, payload := "text/event-stream", tc.early+codexCompletedSSE(response)
				if path == responses && !stream && tc.early == "" {
					contentType, payload = "application/json", response
				}
				if tc.chatUpstream {
					usage := tc.tool + `"usage":{"prompt_tokens":10000,"prompt_tokens_details":` + details + `,"completion_tokens":12,"total_tokens":10012}`
					payload = `{"id":"chatcmpl_1","model":"gpt-5.1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],` + usage + `}`
					if stream {
						payload = "data: " + `{"id":"chatcmpl_1","choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}]}` +
							"\n\ndata: " + `{"choices":[],` + usage + "}\n\ndata: [DONE]\n\n"
					} else {
						contentType = "application/json"
					}
				}
				history := ""
				if tc.history {
					history = `{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/image.png"}}]},{"role":"assistant","content":"ok"},`
					if path == responses {
						history = `{"role":"user","content":[{"type":"input_image","file_id":"file_1"}]},{"role":"assistant","content":"ok"},`
					}
				}
				body := []byte(fmt.Sprintf(`{"model":"gpt-5.1","max_tokens":1000,"messages":[%s{"role":"user","content":"hi"}],"stream":%t,"stream_options":{"include_usage":true}}`, history, stream))
				if path == responses {
					body = []byte(fmt.Sprintf(`{"model":"gpt-5.1","input":[%s{"role":"user","content":"hello"}],"stream":%t}`, history, stream))
				}
				logs, bills := &openAIRecordUsageLogRepoStub{}, &openAIRecordUsageBillingRepoStub{}
				svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, nil, nil, nil)
				svc.cfg = rawChatCompletionsTestConfig()
				svc.httpUpstream = &httpUpstreamRecorder{resp: &http.Response{
					StatusCode: 200, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(payload)),
				}}
				account := &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1, Credentials: map[string]any{"api_key": "fixture", "base_url": "https://api.openai.com"}, Extra: map[string]any{"use_responses_api": true}}
				if tc.chatUpstream {
					account = forceChatResponsesFallbackAccount()
				}
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, path, nil)
				c.Set("api_key", key)
				SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
				writer := c.Writer
				var result *OpenAIForwardResult
				var err error
				switch path {
				case "/v1/responses":
					result, err = svc.Forward(ctx, c, account, body)
				case "/v1/chat/completions":
					result, err = svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
				default:
					result, err = svc.ForwardAsAnthropic(ctx, c, account, body, "", "")
				}
				require.NoError(t, err)
				require.Same(t, writer, c.Writer)
				require.NotNil(t, result)
				require.Equal(t, original, result.Usage.CacheReadInputTokens)
				require.NoError(t, svc.RecordUsage(ctx, &OpenAIRecordUsageInput{Result: result, Account: account, APIKey: key, User: &User{ID: 5}, InboundEndpoint: path}))
				require.Equal(t, original, result.Usage.CacheReadInputTokens)
				reads := controlledCacheReads(key, "client:cache-test", 10000, original)
				if tc.keep || tc.missing {
					reads = original
				}
				field := "cached_tokens"
				if path == "/v1/messages" {
					field = "cache_read_input_tokens"
				}
				if tc.missing {
					require.NotContains(t, rec.Body.String(), `"cached_tokens"`)
				} else {
					require.Contains(t, rec.Body.String(), fmt.Sprintf(`"%s":%d`, field, reads))
				}
				require.Equal(t, reads, logs.lastLog.CacheReadTokens)
				require.Equal(t, reads, bills.lastCmd.CacheReadTokens)
				require.Equal(t, 10000-reads, bills.lastCmd.InputTokens)
			})
		}
	}
}
