package handler

import (
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpenAIWSChannelTagPerTurn(t *testing.T) {
	first, next := int64(47), int64(89)
	for _, mode := range []string{service.OpenAIWSIngressModeCtxPool, service.OpenAIWSIngressModePassthrough} {
		for _, tc := range []struct {
			name string
			tag  *int64
		}{{"reassigned", &next}, {"cleared", nil}} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				var tag atomic.Pointer[int64]
				tag.Store(&first)
				got := runOpenAIResponsesWebSocketUsageLogCase(t, openAIResponsesWSUsageLogCase{
					firstPayload:      wsGroupPricingFirst,
					secondPayload:     wsGroupPricingSecond,
					ingressMode:       mode,
					accountChannelTag: &tag,
					apiKeyService:     newWSGroupPricingAPIKeyService(newWSGroupPricingAPIKeyRepoStub(1)),
					apiKeyCredential:  wsGroupPricingKey,
					afterFirstUpstreamRequest: func(*service.ChannelService) error {
						// The first response and its usage write are still outstanding.
						tag.Store(tc.tag)
						return nil
					},
				})
				require.Len(t, got.logs, 2)
				require.Equal(t, &first, got.logs[0].ChannelTagID)
				require.Equal(t, tc.tag, got.logs[1].ChannelTagID)
				require.Equal(t, got.logs[0].AccountID, got.logs[1].AccountID)
				require.Equal(t, got.logs[0].ActualCost, got.logs[1].ActualCost)
				for _, event := range got.clientEvents {
					require.NotContains(t, string(event), "channel_tag")
					require.NotContains(t, string(event), "ChannelTag")
				}
			})
		}
	}
}
