package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIWSCacheControlExclusions(t *testing.T) {
	enabled := &APIKey{ID: 51, Group: &Group{Platform: PlatformOpenAI, CacheControlEnabled: true, CacheHitRateLimit: 80}}
	const terminal = `{"type":"response.completed","response":{"id":"resp_test","usage":{"input_tokens":10000,"output_tokens":12,"input_tokens_details":{"cached_tokens":9500}}}}`
	for _, tc := range []struct {
		name, platform, requested, upstream, request, frame string
	}{
		{"grok account", PlatformGrok, "gpt-5.1", "gpt-5.1", "", ""},
		{"requested Claude", PlatformOpenAI, "claude-sonnet-4", "gpt-5.1", "", ""},
		{"mapped Claude", PlatformOpenAI, "gpt-5.1", "claude-sonnet-4", "", ""},
		{"reported Claude", PlatformOpenAI, "gpt-5.1", "gpt-5.1", "", `{"type":"response.created","response":{"model":"claude-sonnet-4"}}`},
		{"image model", PlatformOpenAI, "gpt-image-2", "", "", ""},
		{"forced image tool", PlatformOpenAI, "gpt-5.1", "", `{"type":"response.create","tool_choice":{"type":"image_generation"}}`, ""},
		{"image tool", PlatformOpenAI, "gpt-5.1", "", "", `{"type":"response.output_item.added","item":{"type":"image_generation_call","id":"ig_1"}}`},
		{"image tool usage", PlatformOpenAI, "gpt-5.1", "", "", `{"type":"response.in_progress","response":{"tool_usage":{"image_gen":{"output_tokens":12}}}}`},
		{"image tokens", PlatformOpenAI, "gpt-5.1", "", "", `{"type":"response.in_progress","response":{"usage":{"input_tokens_details":{"image_tokens":1}}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy := newOpenAIWSCacheControl(enabled, &Account{Platform: tc.platform}, tc.requested, tc.upstream, []byte(tc.request))
			policy.observe([]byte(tc.frame))
			policy.observe([]byte(terminal))
			require.True(t, policy.skipped())
			require.Equal(t, terminal, string(policy.rewrite(context.Background(), []byte(terminal), "resp_test")))
		})
	}
	for _, tc := range []struct{ name, request, frame string }{
		{"current image", `{"type":"response.create","input":[{"role":"user","content":[{"type":"input_image","file_id":"file_1"}]}]}`, ""},
		{"image history", `{"type":"response.create","input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,AA=="}]},{"role":"assistant","content":"OK"},{"role":"user","content":"continue"}]}`, ""},
		{"tool declaration", `{"type":"response.create","tools":[{"type":"image_generation"}]}`, ""},
		{"empty tool usage", "", `{"type":"response.created","response":{"tool_usage":{"image_gen":{}}}}`},
		{"zero tool usage", "", `{"type":"response.in_progress","response":{"tool_usage":{"image_gen":{"input_tokens":0,"output_tokens":0,"output_tokens_details":{"image_tokens":0}}}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy := newOpenAIWSCacheControl(enabled, &Account{Platform: PlatformOpenAI}, "gpt-5.1", "", []byte(tc.request))
			policy.observe([]byte(tc.frame))
			policy.observe([]byte(terminal))
			require.False(t, policy.skipped())
			out := policy.rewrite(context.Background(), []byte(terminal), "resp_test")
			require.Equal(t, controlledCacheReads(enabled, "resp_test", 10000, 9500), openAICacheReadTokensFromUsage(gjson.GetBytes(out, "response.usage")))
		})
	}
}

func TestOpenAIWSCacheControlUsesTurnBillingKeyAndResponseID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, mode := range []string{OpenAIWSIngressModeCtxPool, OpenAIWSIngressModeHTTPBridge, OpenAIWSIngressModePassthrough} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), ctxkey.ClientRequestID, "handshake"), 8*time.Second)
			defer cancel()
			cfg := passthroughLifecycleConfig()
			upstream := newStagedPassthroughConn()
			svc := newPassthroughLifecycleService(cfg, upstream)
			account := passthroughLifecycleAccount()
			account.Extra["openai_apikey_responses_websockets_v2_mode"] = mode
			svc.openaiWSPool = newOpenAIWSConnPool(cfg)
			svc.openaiWSPool.setClientDialerForTest(&stagedPassthroughDialer{conn: upstream})
			defer svc.openaiWSPool.Close()

			// Later turns can refresh the group. Media and non-OpenAI exclusions
			// must neither affect the next text turn nor enable the alias fallback.
			off := &APIKey{ID: 51, Group: &Group{ID: 9, Platform: PlatformOpenAI}}
			on := &APIKey{ID: 51, Group: &Group{ID: 9, Platform: PlatformOpenAI, CacheControlEnabled: true, CacheHitRateLimit: 80}}
			floor := &APIKey{ID: 51, Group: &Group{ID: 9, Platform: PlatformOpenAI, CacheControlEnabled: true, CacheHitRateLimit: 100, CacheHitRateFloor: 60, CacheCompensateZero: true}}
			turns := []struct {
				key          *APIKey
				alias, skip  bool
				model        string
				image, low   bool
				zero, absent bool
				early        string
			}{
				{key: off, model: "gpt-5.1"},
				{key: on, model: "gpt-5.1"},
				{key: on, model: "claude-sonnet-4", alias: true, skip: true},
				{key: on, model: "gpt-5.1", alias: true, skip: true, image: true},
				{key: on, model: "gpt-5.1", skip: true, early: `{"type":"response.image_generation_call.in_progress","item_id":"ig_1"}`},
				{key: on, model: "gpt-5.1", early: `{"type":"response.created","response":{"tool_usage":{"image_gen":{"images":0}}}}`},
				{key: on, model: "gpt-5.1", skip: true, early: `{"type":"response.in_progress","response":{"usage":{"input_tokens_details":{"image_tokens":1}}}}`},
				{key: on, model: "gpt-5.1", alias: true},
				{key: on, model: "gpt-5.1", alias: true, low: true},
				{key: floor, model: "gpt-5.1", low: true},
				{key: floor, model: "gpt-5.1", low: true, alias: true},
				{key: floor, model: "gpt-5.1", zero: true},
				{key: floor, model: "gpt-5.1", zero: true, alias: true},
				{key: floor, model: "gpt-5.1", absent: true},
				{key: off, model: "gpt-5.1", alias: true},
			}
			results := make(chan *OpenAIForwardResult, len(turns)+1)
			hooks := &OpenAIWSIngressHooks{
				TurnBillingAPIKey: func(turn int) *APIKey {
					if turn < 1 || turn > len(turns) {
						return nil
					}
					return turns[turn-1].key
				},
				AfterTurn: func(_ int, result *OpenAIForwardResult, _ error) { results <- result },
			}

			bridge := &httpUpstreamRecorder{}
			svc.httpUpstream = bridge
			var frames []string
			for i, turn := range turns {
				id := fmt.Sprintf("resp_turn_%d", i+1)
				idField := fmt.Sprintf(`"response":{"id":%q,`, id)
				if mode == OpenAIWSIngressModePassthrough && i == 1 {
					// The relay resolves response_id ahead of an unrelated event id.
					idField = fmt.Sprintf(`"response_id":%q,"id":"evt_unrelated","response":{`, id)
				}
				reads := 9500
				if turn.low {
					reads = 3000
				}
				if turn.zero {
					reads = 0
				}
				counter := fmt.Sprintf(`"input_tokens_details":{"cached_tokens":%d}`, reads)
				if turn.alias {
					counter = fmt.Sprintf(`"prompt_cache_hit_tokens":%d`, reads)
				}
				if turn.absent {
					counter = `"input_tokens_details":{}`
				}
				if turn.image {
					counter += `,"input_tokens_details":{"image_tokens":100}`
				}
				frame := fmt.Sprintf(`{"type":"response.completed",%s"model":%q,"usage":{"input_tokens":10000,"output_tokens":12,%s}}}`, idField, turn.model, counter)
				frames = append(frames, frame)
				if turn.early != "" {
					frame = turn.early + "\n\ndata: " + frame
				}
				bridge.responses = append(bridge.responses, &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}},
					Body: io.NopCloser(strings.NewReader("data: " + frame + "\n\n")),
				})
			}
			server, _ := startPassthroughHookRecordingServer(t, ctx, svc, account, hooks)
			defer server.Close()
			client := dialPassthroughLifecycleClient(t, server)
			defer func() { _ = client.CloseNow() }()

			for i, turn := range turns {
				if i > 0 {
					require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","input":"hi"}`)))
				}
				if mode == OpenAIWSIngressModePassthrough {
					requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
				}
				if mode != OpenAIWSIngressModeHTTPBridge {
					if turn.early != "" {
						upstream.Send(turn.early)
					}
					upstream.Send(frames[i])
				}
				if turn.early != "" {
					early, err := readPassthroughLifecycleFrame(t, client, 3*time.Second)
					require.NoError(t, err)
					require.Equal(t, gjson.Get(turn.early, "type").String(), gjson.GetBytes(early, "type").String())
				}
				got, err := readPassthroughLifecycleFrame(t, client, 3*time.Second)
				require.NoError(t, err)
				var result *OpenAIForwardResult
				select {
				case result = <-results:
				case <-ctx.Done():
					t.Fatal("missing turn result")
				}
				require.NotNil(t, result)
				require.Equal(t, fmt.Sprintf("resp_turn_%d", i+1), result.RequestID)
				require.Equal(t, turn.skip, result.skipCacheControl)
				usage := gjson.GetBytes(got, "response.usage")
				read := openAICacheReadTokensFromUsage(usage)
				require.EqualValues(t, result.Usage.InputTokens, usage.Get("input_tokens").Int())
				require.EqualValues(t, result.Usage.OutputTokens, usage.Get("output_tokens").Int())
				original := 9500
				if turn.low {
					original = 3000
				}
				if turn.zero || turn.absent {
					original = 0
				}
				if !turn.key.Group.CacheControlEnabled || turn.skip {
					require.Equal(t, original, read)
					if turn.alias && mode == OpenAIWSIngressModePassthrough {
						require.Zero(t, result.Usage.CacheReadInputTokens, "excluded passthrough preserves its original canonical-only parser")
						continue
					}
				} else if turn.absent {
					require.False(t, usage.Get("input_tokens_details.cached_tokens").Exists())
					require.False(t, result.Usage.CacheReadKnown)
				} else if turn.key == floor {
					require.True(t, result.Usage.CacheReadKnown)
					require.Equal(t, controlledCacheReads(turn.key, result.RequestID, 10000, original), read)
					require.GreaterOrEqual(t, read, 6000)
					require.LessOrEqual(t, read, 6100)
				} else if turn.low {
					require.Equal(t, original, read)
				} else {
					require.Equal(t, controlledCacheReads(turn.key, result.RequestID, 10000, 9500), read)
					require.GreaterOrEqual(t, read, 8000)
					require.LessOrEqual(t, read, 8100)
				}
				require.Equal(t, original, result.Usage.CacheReadInputTokens, "RecordUsage must receive the unmodified upstream value")
				billed := *result
				billed.controlCacheReads(turn.key, result.RequestID)
				require.Equal(t, read, billed.Usage.CacheReadInputTokens)
			}
		})
	}
}
