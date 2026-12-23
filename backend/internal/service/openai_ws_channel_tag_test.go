//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestWSTurnChannelTagUsesOnlyFreshAttribution(t *testing.T) {
	originalTag, replacementTag := int64(7), int64(11)
	multiplier := 1.25
	selected := &Account{ID: 123, SelectedProxyID: 8, ChannelTagID: &originalTag, RateMultiplier: &multiplier, UpdatedAt: time.Now()}
	replacement := &Account{ID: 123, SelectedProxyID: 12, ChannelTagID: &replacementTag, UpdatedAt: selected.UpdatedAt}
	cache := &gatewayProfitSnapshotCache{account: replacement}
	gateway := &OpenAIGatewayService{schedulerSnapshot: NewSchedulerSnapshotService(cache, nil, gatewayProfitAccountRepo{}, nil, nil)}
	ctx := context.Background()
	usage := gateway.WSTurnUsageAccount(ctx, selected, selected)
	require.NotSame(t, selected, usage)
	require.Equal(t, int64(11), *usage.ChannelTagID)
	require.Equal(t, selected.SelectedProxyID, usage.SelectedProxyID)
	require.Equal(t, selected.RateMultiplier, usage.RateMultiplier)
	require.Equal(t, int64(7), *selected.ChannelTagID)
	replacementTag = 19
	require.Equal(t, int64(11), *usage.ChannelTagID)

	// With the gate active, use the value returned by terminal admission even
	// if the cache has changed again after that successful check.
	gated := context.WithValue(ctx, openAIProfitControlGateCtxKey{}, &openAIProfitControlGate{})
	cleared := *replacement
	cleared.ChannelTagID = nil
	require.Nil(t, gateway.WSTurnUsageAccount(gated, selected, &cleared).ChannelTagID)

	replacement.UpdatedAt = selected.UpdatedAt.Add(-time.Minute)
	require.Equal(t, selected.ChannelTagID, gateway.WSTurnUsageAccount(ctx, selected, selected).ChannelTagID)
}

func TestWSTurnRechecksFreeFastWithAttributionSnapshot(t *testing.T) {
	selected := &Account{ID: 123, Platform: PlatformOpenAI, UpdatedAt: time.Now(), Extra: map[string]any{OpenAIFreeFastCostEnabledKey: true}}
	latest := *selected
	latest.Extra = nil
	cache := &gatewayProfitSnapshotCache{account: &latest}
	gateway := &OpenAIGatewayService{schedulerSnapshot: NewSchedulerSnapshotService(cache, nil, gatewayProfitAccountRepo{}, nil, nil)}
	group := &Group{ID: 99, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true, FreeOpenAIFast: true}
	ctx := context.WithValue(context.Background(), ctxkey.Group, group)
	for _, policy := range []string{OpenAIFastRoutingPreserve, OpenAIFastRoutingPreferFree, OpenAIFastRoutingFreeOnly} {
		group.OpenAIFastRoutingPolicy = policy
		usage, changed := gateway.WSTurnUsageAccountAndFastPolicyChanged(ctx, selected, selected)
		require.Equal(t, policy != OpenAIFastRoutingPreserve, changed)
		require.True(t, usage.HasFreeOpenAIFastCost(), "a fresh snapshot must not replace the pinned billing settings")
	}
	latest.UpdatedAt = selected.UpdatedAt.Add(-time.Minute)
	_, changed := gateway.WSTurnUsageAccountAndFastPolicyChanged(ctx, selected, selected)
	require.False(t, changed, "an older cached account cannot invalidate the current binding")
}
