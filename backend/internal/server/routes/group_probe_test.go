package routes

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGroupProbeSharedCachePayload(t *testing.T) {
	const model = "gpt-6.2-sol"
	payload := groupProbePayload(model)
	require.True(t, gjson.ValidBytes(payload))
	body := gjson.ParseBytes(payload)
	require.Equal(t, model, body.Get("model").String())
	require.Equal(t, "sub2api-cache-probe-gpt-62-sol-v1", body.Get("prompt_cache_key").String())
	require.Equal(t, "system", body.Get("messages.0.role").String())
	// Pin the prefix measured upstream so an unnoticed text edit cannot change the cache sample.
	prefix := body.Get("messages.0.content").String()
	require.Equal(t, "5b86ebceab18cf4c3c3dedb25700220d051c513e4b07785d6781d0f7f83fc9ff", fmt.Sprintf("%x", sha256.Sum256([]byte(prefix))))
	require.Equal(t, "Reply with OK.", body.Get("messages.1.content").String())
	require.True(t, body.Get("stream").Bool())
	require.True(t, body.Get("stream_options.include_usage").Bool())
	require.EqualValues(t, service.GroupProbeOutputTokens, body.Get("max_completion_tokens").Int())
}

func TestGroupProbePayloadVariesOnlyByModel(t *testing.T) {
	var want map[string]any
	require.NoError(t, json.Unmarshal(groupProbePayload("gpt-6.2-sol"), &want))
	for _, model := range []string{"deepseek-v4.1-flash", "gpt-6.2-astra"} {
		want["model"] = model
		var got map[string]any
		require.NoError(t, json.Unmarshal(groupProbePayload(model), &got))
		require.Equal(t, want, got)
	}
}

func TestGroupProbeRequiresTextAndNormalCompletion(t *testing.T) {
	content := "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"}}]}\r\n\r\n"
	stop := "data: {\"choices\":[{\"finish_reason\":\"stop\"}]}\n\n"
	done := "data: [DONE]\n\n"
	for _, tc := range []struct {
		name, stream string
		forwarded    bool
		detail       string
	}{
		{"complete", content + stop + done, true, ""},
		{"empty", stop + done, true, "empty_response"},
		{"truncated", content + stop, true, "incomplete_stream"},
		{"error after text", content + "data: {\"error\":{}}\n" + stop + done, true, "incomplete_stream"},
		{"missing upstream completion", content + stop + done, false, "incomplete_stream"},
		{"token limit", content + "data: {\"choices\":[{\"finish_reason\":\"length\"}]}\n" + done, true, "incomplete_stream"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &groupProbeWriter{start: time.Now(), status: 200}
			for _, b := range []byte(tc.stream) {
				_, err := w.Write([]byte{b})
				require.NoError(t, err)
			}
			require.Equal(t, tc.detail, w.failure(context.Background(), tc.forwarded))
		})
	}
	w := &groupProbeWriter{status: 429}
	fmt.Fprint(w, "secret provider details")
	require.Equal(t, "HTTP 429 Too Many Requests", w.failure(context.Background(), false))
}
