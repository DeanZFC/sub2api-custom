//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// A control policy may change the customer's price but must have the same
// upstream effect as a replay without that policy, including mixed turn sizes.
func TestGroupCacheControlIndependentUpstreamPricing(t *testing.T) {
	const model = "gpt-5.1"
	for _, tc := range []struct {
		name             string
		original, billed int
		zero             bool
	}{
		{"cap", 9500, 9000, false},
		{"floor", 1500, 6000, false},
		{"explicit zero", 0, 6000, true},
		{"zero disabled", 0, 0, false},
		{"unchanged", 7500, 7500, false},
	} {
		for _, source := range []string{"standard", "channel", "custom", "waivers"} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				logs := &openAIRecordUsageLogRepoStub{}
				bills := &openAIRecordUsageBillingRepoStub{}
				svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, nil, nil, nil)
				key := cacheControlTestKey(90)
				key.Group.CacheHitRateFloor = 60
				key.Group.CacheCompensateZero = tc.zero
				key.Group.CacheHitRateJitter = new(0.0)
				account := &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, RateMultiplier: new(1.5),
					Extra: map[string]any{"quota_daily_limit": 100.0}}
				if source == "channel" || source == "custom" {
					channel := &Channel{ID: 1, Status: StatusActive, ApplyPricingToAccountStats: true}
					if source == "custom" {
						channel.AccountStatsPricingRules = []AccountStatsPricingRule{{
							AccountIDs: []int64{account.ID},
							Pricing: []ChannelModelPricing{{Models: []string{model}, BillingMode: BillingModeToken,
								InputPrice: new(4e-6), CacheReadPrice: new(1e-6), OutputPrice: new(12e-6)}},
						}}
					}
					svc.channelService = newTestChannelServiceForStats(t, channel, key.Group.ID, PlatformOpenAI)
				}
				run := func(enabled bool) (*UsageLog, *UsageBillingCommand) {
					t.Helper()
					key.Group.CacheControlEnabled = enabled
					first := min(tc.original, 4800)
					result := &OpenAIForwardResult{Model: model, RequestID: "accounting", Stream: true,
						Usage: OpenAIUsage{InputTokens: 10000, CacheReadInputTokens: tc.original, CacheReadKnown: true, CacheCreationInputTokens: 200, OutputTokens: 40},
						TurnUsages: []OpenAIUsage{
							{InputTokens: 5000, CacheCreationInputTokens: 200, CacheReadInputTokens: first, CacheReadKnown: true, OutputTokens: 10},
							{InputTokens: 5000, CacheReadInputTokens: tc.original - first, CacheReadKnown: true, OutputTokens: 30},
						},
					}
					if source == "waivers" {
						key.Group.FreeOpenAIFast = true
						account.Extra[OpenAIFreeFastCostEnabledKey] = true
						result.ServiceTier = new("priority")
					}
					require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
						Result: result, Account: account, APIKey: key, User: &User{ID: 1}, APIKeyService: &openAIRecordUsageAPIKeyQuotaStub{},
					}))
					require.Equal(t, tc.original, result.Usage.CacheReadInputTokens)
					require.Equal(t, first, result.TurnUsages[0].CacheReadInputTokens)
					require.Equal(t, tc.original-first, result.TurnUsages[1].CacheReadInputTokens)
					return logs.lastLog, bills.lastCmd
				}
				base, rawCmd := run(false)
				adjusted, cmd := run(true)
				require.Equal(t, tc.billed, adjusted.CacheReadTokens)
				require.Equal(t, 9800-tc.billed, adjusted.InputTokens)
				require.Equal(t, 10040, adjusted.TotalTokens())
				require.Equal(t, tc.billed, cmd.CacheReadTokens)
				require.Equal(t, adjusted.ActualCost, cmd.BalanceCost)
				require.Equal(t, cmd.BalanceCost, cmd.APIKeyQuotaCost)
				require.Positive(t, rawCmd.AccountQuotaCost)
				require.Equal(t, rawCmd.AccountQuotaCost, cmd.AccountQuotaCost)
				if tc.billed == tc.original {
					require.Nil(t, adjusted.UpstreamCacheReadTokens)
					require.Nil(t, adjusted.CacheControlCostDelta)
					require.Equal(t, base.ActualCost, adjusted.ActualCost)
					return
				}
				require.Equal(t, new(tc.original), adjusted.UpstreamCacheReadTokens)
				require.NotNil(t, adjusted.CacheControlCostDelta)
				require.InDelta(t, adjusted.ActualCost-base.ActualCost, *adjusted.CacheControlCostDelta, 1e-12)
				expected := base.TotalCost
				if base.AccountStatsCost != nil {
					expected = *base.AccountStatsCost
				}
				require.NotNil(t, adjusted.AccountStatsCost)
				require.InDelta(t, expected, *adjusted.AccountStatsCost, 1e-12)
				if source == "waivers" {
					require.NotNil(t, adjusted.ServiceTierWaiver)
				}
				if tc.original < tc.billed {
					require.Less(t, adjusted.ActualCost, base.ActualCost)
				} else {
					require.Greater(t, adjusted.ActualCost, base.ActualCost)
				}
			})
		}
	}
}

func TestGroupCacheControlZeroPriceAccountQuota(t *testing.T) {
	for _, price := range []struct{ customer, upstream float64 }{{1, 0}, {0, 1}} {
		p := &postUsageBillingParams{
			Cost:    &CostBreakdown{TotalCost: price.customer, ActualCost: price.customer},
			Account: &Account{ID: 3, Type: AccountTypeAPIKey, Extra: map[string]any{"quota_daily_limit": 1.0}},
			APIKey:  &APIKey{ID: 1}, User: &User{ID: 2},
			AccountQuotaBase: &price.upstream, AccountRateMultiplier: 1.5,
		}
		cmd := buildUsageBillingCommand("zero-price", &UsageLog{}, p)
		require.Equal(t, price.upstream > 0, p.shouldUpdateAccountQuota())
		require.Equal(t, price.upstream*1.5, cmd.AccountQuotaCost)
		require.Equal(t, price.customer, cmd.BalanceCost)
	}
}

func TestGroupCacheControlResponsePricingComparesBothSplits(t *testing.T) {
	logs := &openAIRecordUsageLogRepoStub{}
	bills := &openAIRecordUsageBillingRepoStub{}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, nil, nil, nil)
	svc.resolver = NewModelPricingResolver(nil, svc.billingService)
	const original, response = "gpt-5.1", "gpt-5.2"
	key := cacheControlTestKey(50)
	key.Group.CacheHitRateJitter = new(0.0)
	key.Group.ModelPricing = []ChannelModelPricing{
		{Models: []string{original}, BillingMode: BillingModeToken, InputPrice: new(0.010), CacheReadPrice: new(0.001)},
		{Models: []string{response}, BillingMode: BillingModeToken, InputPrice: new(0.005), CacheReadPrice: new(0.002)},
	}
	require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{Model: original, UpstreamModel: original, UpstreamResponseModel: response,
			RequestID: "cache-response-price", Usage: OpenAIUsage{InputTokens: 1000, CacheReadInputTokens: 900, CacheReadKnown: true}},
		Account: &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{"quota_daily_limit": 100.0}},
		APIKey:  key, User: &User{ID: 1},
		ChannelUsageFields: ChannelUsageFields{ChannelID: 9, OriginalModel: original, ChannelMappedModel: original, BillingModelSource: BillingModelSourceResponse},
	}))
	// Original split 100/900 prefers the baseline (1.9 vs 2.3), while
	// customer split 500/500 prefers the response model (3.5 vs 5.5).
	require.InDelta(t, 3.5, logs.lastLog.TotalCost, 1e-10)
	require.InDelta(t, 1.9, bills.lastCmd.AccountQuotaCost, 1e-10)
	require.NotNil(t, logs.lastLog.AccountStatsCost)
	require.InDelta(t, 1.9, *logs.lastLog.AccountStatsCost, 1e-10)
	require.NotNil(t, logs.lastLog.CacheControlCostDelta)
	require.InDelta(t, (3.5-1.9)*key.Group.RateMultiplier, *logs.lastLog.CacheControlCostDelta, 1e-10)
}

func TestGroupCacheControlReportUsesSettledSubscriptionAmounts(t *testing.T) {
	logs := &openAIRecordUsageLogRepoStub{}
	bills := &openAIRecordUsageBillingRepoStub{}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, nil, nil, nil)
	key := cacheControlTestKey(50)
	key.Group.SubscriptionType = SubscriptionTypeSubscription
	key.Group.CacheHitRateJitter = new(0.0)
	input := &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{Model: "gpt-5.1", RequestID: "cache-sub",
			Usage: OpenAIUsage{InputTokens: 121, CacheReadInputTokens: 111, CacheReadKnown: true}},
		APIKey: key, User: &User{ID: 1}, Account: &Account{ID: 3, Platform: PlatformOpenAI},
		Subscription: &UserSubscription{ID: 4},
	}
	ctx := context.Background()
	key.Group.CacheControlEnabled = false
	require.NoError(t, svc.RecordUsage(ctx, input))
	base := bills.lastCmd.SubscriptionCost
	key.Group.CacheControlEnabled = true
	require.NoError(t, svc.RecordUsage(ctx, input))
	require.Greater(t, bills.lastCmd.SubscriptionCost, base)
	require.Zero(t, bills.lastCmd.BalanceCost)
	require.Equal(t, new(QuantizeUsageBillingAmount(bills.lastCmd.SubscriptionCost-base)), logs.lastLog.CacheControlCostDelta)

	bills.result = &UsageBillingApplyResult{Applied: false}
	require.NoError(t, svc.RecordUsage(ctx, input))
	require.Equal(t, new(0.0), logs.lastLog.CacheControlCostDelta)
	bills.err = context.DeadlineExceeded
	require.ErrorIs(t, svc.RecordUsage(ctx, input), bills.err)
	require.Equal(t, new(0.0), logs.lastLog.CacheControlCostDelta)
}
