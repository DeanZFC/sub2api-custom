package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

type requestPriceRepo struct {
	UserGroupRateRepository
	prices map[int64]GroupPrice
	calls  [][]int64
}

func (r *requestPriceRepo) EffectiveGroupPrices(_ context.Context, _ int64, ids ...int64) (map[int64]GroupPrice, error) {
	r.calls = append(r.calls, ids)
	selected := make(map[int64]GroupPrice, len(ids))
	for _, id := range ids {
		selected[id] = r.prices[id]
	}
	return selected, nil
}

func TestUserTagPriceRemainsFrozenThroughBilling(t *testing.T) {
	primary, fallback, invalidRequest := int64(21), int64(22), int64(23)
	key := &APIKey{ID: 11, UserID: 7, User: &User{ID: 7}, GroupID: &primary,
		Group:           &Group{ID: primary, RateMultiplier: 1.2, FallbackGroupIDOnInvalidRequest: &invalidRequest},
		FallbackGroupID: &fallback, FallbackGroup: &Group{ID: fallback, RateMultiplier: 2},
	}
	old := GroupPrice{Source: "tag", Rate: 0.8, TagID: 9, TagName: "元老"}
	repo := &requestPriceRepo{prices: map[int64]GroupPrice{primary: old, fallback: {Rate: 0.9, Source: "personal"}, invalidRequest: {Rate: 1.5, Source: "group"}}}
	keys := &APIKeyService{userGroupRateRepo: repo}
	ctx := context.Background()
	require.NoError(t, keys.FreezeGroupPrices(ctx, key))
	require.ElementsMatch(t, []int64{primary, fallback, invalidRequest}, repo.calls[0])

	queued := CloneAPIKeyForUsage(key)
	repo.prices[primary] = GroupPrice{Rate: 0.7, TagID: 10, Source: "tag", TagName: "内测"}
	require.NoError(t, keys.FreezeGroupPrices(ctx, key))
	require.Equal(t, repo.prices[primary], *key.billingGroupPrice())
	require.Equal(t, old, *queued.billingGroupPrice())

	gateway := &GatewayService{}
	text, image, _ := gateway.recordUsageMultipliers(ctx, queued, queued.User, time.Now())
	require.Equal(t, 0.8, text)
	require.Equal(t, 0.8, image)
	rates := (inflightEstimateDeps{}).rates(ctx, queued)
	require.Equal(t, text, rates.text)
	require.Equal(t, image, rates.image)
	require.Equal(t, 0.8, rates.video)
	routed := CloneAPIKeyForUsage(queued)
	routed.GroupID, routed.Group = routed.FallbackGroupID, routed.FallbackGroup
	require.Equal(t, 0.9, routed.billingGroupPrice().Rate)

	requestCtx := WithAPIKeyForUsageContext(ctx, queued)
	batch := &BatchImagePublicService{}
	owner := BatchImageOwner{UserID: 7, APIKeyID: 11}
	price, err := batch.batchImageGroupPrice(requestCtx, owner, queued.Group)
	require.NoError(t, err)
	require.Equal(t, old, price)
	queued.Group.ImageRateIndependent = true
	queued.Group.ImageRateMultiplier = 0.45
	price, err = batch.batchImageGroupPrice(requestCtx, owner, queued.Group)
	require.NoError(t, err)
	require.Equal(t, GroupPrice{Rate: 0.45, Source: "image"}, price)
	text, image, _ = gateway.recordUsageMultipliers(ctx, queued, queued.User, time.Now())
	require.Equal(t, 0.8, text)
	require.Equal(t, 0.45, image)
	const videoSeconds = 8
	videoUnitPrice := 0.1
	queued.Group.VideoPrice720P = &videoUnitPrice
	queued.Group.VideoRateIndependent = true
	queued.Group.VideoRateMultiplier = 1.5
	inflight := inflightEstimateDeps{billing: &BillingService{}}
	request := InflightEstimateRequest{Kind: InflightEstimateVideo, Model: "grok-imagine-video", VideoResolution: "720p", VideoDurationSeconds: videoSeconds}
	estimate, priced := inflight.estimate(ctx, queued, request)
	require.True(t, priced)
	require.InDelta(t, videoSeconds*videoUnitPrice*1.5, estimate, 1e-12)
	queued.Group.VideoRateMultiplier = 0
	estimate, priced = inflight.estimate(ctx, queued, request)
	require.True(t, priced)
	require.Zero(t, estimate)
	require.Len(t, repo.calls, 2)
}

func TestUserTagPriceOnInvalidRequestFallback(t *testing.T) {
	primary := &Group{ID: 1, Platform: PlatformAnthropic, Status: StatusActive, Hydrated: true}
	fallback := &Group{ID: 2, Platform: PlatformAnthropic, Status: StatusActive, Hydrated: true}
	ctx, started := WithGatewayTokenRequestPricing(context.WithValue(context.Background(), ctxkey.Group, primary))
	key := &APIKey{GroupID: &fallback.ID, Group: fallback, groupPrices: map[int64]GroupPrice{1: {Rate: 1, Source: "group"}, 2: {Rate: 0.5, Source: "tag", TagID: 3, TagName: "元老"}}}
	ctx = WithInvalidRequestFallbackBilling(ctx, key)
	require.Same(t, fallback, gatewayTokenRequestBillingGroupFromContext(ctx))
	require.Same(t, fallback, accountFallbackBillingGroup(ctx))
	require.Equal(t, started, GatewayTokenRequestPricingAtFromContext(ctx))
	live, ok := APIKeyForUsageContext(ctx)
	require.True(t, ok)
	queued, ok := APIKeyUsageSnapshotFromContext(WithAPIKeyUsageSnapshot(context.Background(), live))
	require.True(t, ok)
	require.Equal(t, key.groupPrices[2], *queued.billingGroupPrice())
}

func TestUserTagPriceDrivesQueuedBalanceDeduction(t *testing.T) {
	ctx := context.Background()
	id := int64(9)
	user := &User{ID: 11}
	key := &APIKey{ID: 12, UserID: user.ID, User: user, GroupID: &id, Group: &Group{ID: id, RateMultiplier: 2}}
	initial := GroupPrice{Rate: 0.8, Source: "tag", TagID: 1, TagName: "元老"}
	rules := &requestPriceRepo{prices: map[int64]GroupPrice{id: initial}}
	keys := &APIKeyService{userGroupRateRepo: rules}
	require.NoError(t, keys.FreezeGroupPrices(ctx, key))
	worker := WithAPIKeyUsageSnapshot(ctx, key)
	rules.prices[id] = GroupPrice{Rate: 1.7, Source: "personal"}
	require.NoError(t, keys.FreezeGroupPrices(ctx, key))

	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	users := &openAIRecordUsageUserRepoStub{}
	gateway := newOpenAIRecordUsageServiceForTest(logs, users, &openAIRecordUsageSubRepoStub{}, rules)
	usage := OpenAIUsage{InputTokens: 100, OutputTokens: 200}
	require.NoError(t, gateway.RecordUsage(worker, &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{Model: "gpt-5.1", RequestID: "tag-billing", Usage: usage},
		APIKey: key, Account: &Account{ID: 13}, User: user,
	}))
	cost := expectedOpenAICost(t, gateway, "gpt-5.1", usage, initial.Rate)
	require.Positive(t, cost.ActualCost)
	require.Equal(t, initial, *logs.lastLog.GroupPrice)
	require.Equal(t, initial.Rate, logs.lastLog.RateMultiplier)
	require.InDelta(t, cost.ActualCost, logs.lastLog.ActualCost, 1e-12)
	require.InDelta(t, cost.ActualCost, users.lastAmount, 1e-12)
	require.Len(t, rules.calls, 2)
}
