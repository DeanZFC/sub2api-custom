//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOpenAIAccountTierCostIndependentOfGroup(t *testing.T) {
	// Standard costs $0.20. The group prices Fast at 3x and sells at 0.5x.
	// Account cost is stored before its own 0.25x multiplier.
	for _, tc := range []struct {
		name                   string
		freeGroup, freeAccount bool
		wantCharged, wantCost  float64
	}{
		{"neither", false, false, 0.30, 0.60},
		{"group only", true, false, 0.10, 0.60},
		{"account only", false, true, 0.30, 0.20},
		{"both", true, true, 0.10, 0.20},
	} {
		for _, source := range []string{"fallback", "channel", "custom"} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				logs := &openAIRecordUsageLogRepoStub{inserted: true}
				users := &openAIRecordUsageUserRepoStub{}
				svc := newOpenAIRecordUsageServiceForTest(logs, users, &openAIRecordUsageSubRepoStub{}, nil)
				svc.resolver = NewModelPricingResolver(nil, svc.billingService)
				group := &Group{ID: 77, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true, RateMultiplier: 0.5, FreeOpenAIFast: tc.freeGroup,
					ModelPricing: []ChannelModelPricing{{
						Models: []string{"gpt-5.6-sol"}, BillingMode: BillingModeToken,
						InputPrice: new(0.001), OutputPrice: new(0.002), FastMultiplier: new(3.0),
					}},
				}
				wantCost := tc.wantCost
				if source != "fallback" {
					channel := &Channel{ID: 1, Status: StatusActive, ApplyPricingToAccountStats: true}
					if source == "custom" {
						channel.AccountStatsPricingRules = []AccountStatsPricingRule{{
							AccountIDs: []int64{3},
							Pricing:    []ChannelModelPricing{{Models: []string{"gpt-5.6-sol"}, BillingMode: BillingModeToken, InputPrice: new(0.004), OutputPrice: new(0.002)}},
						}}
						wantCost = 0.50
					}
					svc.channelService = newTestChannelServiceForStats(t, channel, group.ID, PlatformOpenAI)
				}
				require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
					Result: &OpenAIForwardResult{
						Model: "gpt-5.6-sol", RequestID: "account-tier-cost", ServiceTier: new("priority"),
						Usage: OpenAIUsage{InputTokens: 100, OutputTokens: 50},
					},
					APIKey: &APIKey{ID: 1, GroupID: &group.ID, Group: group},
					User:   &User{ID: 2},
					Account: &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, RateMultiplier: new(0.25),
						Extra: map[string]any{OpenAIFreeFastCostEnabledKey: tc.freeAccount}},
				}))
				log := logs.lastLog
				require.NotNil(t, log)
				require.Equal(t, new("priority"), log.ServiceTier)
				require.InDelta(t, 0.60, log.TotalCost, 1e-12)
				require.Equal(t, tc.freeGroup, log.ServiceTierSurchargeWaived)
				require.Equal(t, tc.freeGroup, log.ServiceTierWaiver != nil)
				require.InDelta(t, tc.wantCharged, log.ActualCost, 1e-12)
				require.InDelta(t, tc.wantCharged, users.lastAmount, 1e-12)
				require.Equal(t, new(0.25), log.AccountRateMultiplier)
				if source == "fallback" && !tc.freeAccount {
					require.Nil(t, log.AccountStatsCost)
					require.InDelta(t, wantCost, log.TotalCost, 1e-12)
				} else {
					require.NotNil(t, log.AccountStatsCost)
					require.InDelta(t, wantCost, *log.AccountStatsCost, 1e-12)
				}
			})
		}
	}
}

func TestOpenAIAccountTierCostMixedTurns(t *testing.T) {
	const input, output = 100 * 10e-6, 50 * 50e-6
	for _, tc := range []struct {
		name                string
		freeFast, freeUltra bool
		wantCost            float64
	}{
		{"Fast", true, false, input + 6*output},
		{"UltraFast", false, true, 2*input + output},
		{"both", true, true, input + output},
	} {
		for _, source := range []string{"model", "fallback"} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				logs := &openAIRecordUsageLogRepoStub{inserted: true}
				svc := newOpenAIRecordUsageServiceForTest(logs, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
				svc.usageBillingRepo = &openAIRecordUsageBillingRepoStub{}
				group := &Group{ID: 77, Platform: PlatformOpenAI, FreeOpenAIFast: true, RateMultiplier: 0.5}
				if source == "model" {
					svc.channelService = newTestChannelServiceForStats(t, &Channel{ID: 1, Status: StatusActive}, group.ID, PlatformOpenAI)
				}
				result := &OpenAIForwardResult{
					Model: "gpt-6-astra", RequestID: "mixed-tiers", Usage: OpenAIUsage{InputTokens: 100, OutputTokens: 50},
					TurnUsages: []OpenAIUsage{
						{InputTokens: 100, HasBillingServiceTier: true, BillingServiceTier: "fast"},
						{OutputTokens: 50, HasBillingServiceTier: true, BillingServiceTier: "ultrafast"},
					},
				}
				require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
					Result: result, APIKey: &APIKey{ID: 1, GroupID: &group.ID, Group: group}, User: &User{ID: 2},
					Account: &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
						Extra: map[string]any{OpenAIFreeFastCostEnabledKey: tc.freeFast, OpenAIFreeUltrafastCostEnabledKey: tc.freeUltra}},
				}))
				log := logs.lastLog
				require.NotNil(t, log)
				require.Equal(t, new("ultrafast"), log.ServiceTier)
				require.Equal(t, "fast", result.TurnUsages[0].BillingServiceTier)
				require.Equal(t, "ultrafast", result.TurnUsages[1].BillingServiceTier)
				require.InDelta(t, 2*input+6*output, log.TotalCost, 1e-12)
				require.InDelta(t, 0.5*(input+6*output), log.ActualCost, 1e-12)
				require.NotNil(t, log.ServiceTierWaiver)
				require.Equal(t, "priority", log.ServiceTierWaiver.Tier)
				require.NotNil(t, log.AccountStatsCost)
				require.InDelta(t, tc.wantCost, *log.AccountStatsCost, 1e-12)
			})
		}
	}
}

func TestOpenAIAccountTierCostShadowWithoutGroup(t *testing.T) {
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	svc := newOpenAIRecordUsageServiceForTest(logs, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	parent := &Account{ID: 4, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{OpenAIFreeUltrafastCostEnabledKey: true}}
	svc.accountRepo = &openAIRecordUsageAccountRepoStub{account: parent}
	require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{Model: "gpt-6-astra", RequestID: "shadow", ServiceTier: new("ultrafast"), Usage: OpenAIUsage{InputTokens: 100}},
		APIKey: &APIKey{ID: 1}, User: &User{ID: 2},
		Account: &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, ParentAccountID: &parent.ID},
	}))
	log := logs.lastLog
	require.NotNil(t, log)
	require.Nil(t, log.ServiceTierWaiver)
	require.InDelta(t, 6*100*10e-6, log.TotalCost, 1e-12)
	require.NotNil(t, log.AccountStatsCost)
	require.InDelta(t, 100*10e-6, *log.AccountStatsCost, 1e-12)
}

func TestGroupProbeUsageAccountsForFreeFast(t *testing.T) {
	parent := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeOAuth, RateMultiplier: new(0.25),
		Extra: map[string]any{OpenAIFreeFastCostEnabledKey: true}}
	shadow := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, ParentAccountID: &parent.ID, RateMultiplier: new(0.5)}
	svc := &OpenAIGatewayService{accountRepo: &openAIRecordUsageAccountRepoStub{account: parent}}
	for _, account := range []*Account{parent, shadow} {
		budget := &groupProbeUsageBudget{}
		meter := NewGroupProbeMeter(budget, NewBillingService(&config.Config{}, nil), nil, 43, "gpt-6-astra")
		ctx, ok := meter.Begin(context.Background(), account, 100)
		require.True(t, ok)
		_, err := svc.prepareCodexAccountIdentitySource(ctx, nil, account)
		require.NoError(t, err)
		meter.ObserveOpenAI(ctx, &OpenAIForwardResult{ServiceTier: new("priority"), Usage: OpenAIUsage{InputTokens: 100}}, nil)
		meter.RecordUsage(GroupProbeResult{Success: true}, 200)
		require.Len(t, budget.writes, 1)
		require.Equal(t, account.ID, budget.writes[0].AccountID)
		require.NotNil(t, budget.writes[0].AccountStatsCost)
		require.InDelta(t, 100*10e-6, *budget.writes[0].AccountStatsCost, 1e-12)
		require.InDelta(t, account.BillingRateMultiplier()*100*10e-6, *meter.Result.EstimatedCost, 1e-12)
	}
}
