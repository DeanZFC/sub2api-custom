package service

import (
	"context"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSIWCPreviousResponseScheduling(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run("advanced="+strconv.FormatBool(advanced), func(t *testing.T) {
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			ctx := WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(42)))
			group := int64(10106)
			key := &APIKey{ID: 9, UserID: 42, GroupID: &group}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("api_key", key)
			SetOpenAIHTTPResponseOwner(c, key.UserID, key.ID)

			owner := siwcTransportTestAccount()
			owner.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModePassthrough
			owner.GroupIDs = []int64{group}
			other := passthroughLifecycleAccount()
			other.GroupIDs = []int64{group}
			cfg := passthroughLifecycleConfig()
			cfg.Gateway.OpenAIWS.OAuthEnabled = true
			svc := &OpenAIGatewayService{
				cfg:                cfg,
				accountRepo:        schedulerTestOpenAIAccountRepo{accounts: []Account{*other, *owner}},
				cache:              &schedulerTestGatewayCache{},
				concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
				rateLimitService:   newOpenAIAdvancedSchedulerRateLimitService(strconv.FormatBool(advanced), "true"),
				// Use the actual group-scoped local store. The scheduler cache fake
				// intentionally indexes session hashes without the group ID.
				openaiWSStateStore: NewOpenAIWSStateStore(nil),
			}
			require.Equal(t, advanced, svc.isOpenAIAdvancedSchedulerEnabled(ctx))
			const id = "resp_siwc_http_ws"
			svc.bindHTTPResponseAccount(ctx, c, owner, id)
			svc.bindHTTPResponseAccount(ctx, c, other, "resp_api_key")
			require.Equal(t, owner.ID, svc.SIWCResponseAccount(ctx, group, id))
			require.Zero(t, svc.SIWCResponseAccount(ctx, group+1, id))
			require.Zero(t, svc.SIWCResponseAccount(ctx, group, "resp_api_key"))
			for _, groupID := range []int64{group, group + 1} {
				owned, err := svc.ValidateOpenAIHTTPResponseOwner(ctx, groupID, id, key.UserID, key.ID)
				require.NoError(t, err)
				require.Equal(t, groupID == group, owned)
			}
			for _, tr := range []OpenAIUpstreamTransport{OpenAIUpstreamTransportAny, OpenAIUpstreamTransportResponsesWebsocketV2Ingress} {
				for _, unavailable := range []bool{false, true} {
					excluded := map[int64]struct{}{}
					if unavailable {
						excluded[owner.ID] = struct{}{}
					}
					selection, decision, err := svc.SelectAccountWithSchedulerForCapability(ctx, &group,
						id, "session", "gpt-5.1", excluded, tr, OpenAIEndpointCapabilityChatCompletions, false, false, true, PlatformOpenAI)
					require.NoError(t, err)
					require.NotNil(t, selection)
					if selection.ReleaseFunc != nil {
						selection.ReleaseFunc()
					}
					require.Equal(t, !unavailable, decision.StickyPreviousHit)
					if unavailable {
						// The handler must reject this fallback before any forwarding.
						require.Equal(t, other.ID, selection.Account.ID)
					} else {
						require.Equal(t, owner.ID, selection.Account.ID)
					}
					require.Equal(t, owner.ID, svc.SIWCResponseAccount(ctx, group, id))
				}
			}
		})
	}
}
