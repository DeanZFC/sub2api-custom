package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestApplyUsageBillingUsesSettledAmountForLogAndCache(t *testing.T) {
	const total = 0.0000625
	for _, tc := range []struct {
		name         string
		quote        float64
		settled      float64
		subscription bool
		simple       bool
	}{
		{name: "balance", quote: 0.000078125, settled: 0.00007813},
		{name: "subscription", quote: 0.000078125, settled: 0.00007813, subscription: true},
		{name: "simple_key_windows", quote: 0.000078125, settled: 0.00007813, simple: true},
		{name: "rounds_to_zero", quote: 0.000000004, settled: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			quote, settled := tc.quote, tc.settled
			groupID := int64(8)
			cost := &CostBreakdown{ActualCost: quote, TotalCost: total}
			p := &postUsageBillingParams{
				Cost: cost, User: &User{ID: 1},
				APIKey:        &APIKey{ID: 2, GroupID: &groupID, Quota: 10, RateLimit5h: 2},
				Account:       &Account{ID: 3, Type: AccountTypeAPIKey, Extra: map[string]any{"quota_limit": 100.0}},
				APIKeyService: apiKeyQuotaUpdaterStub{}, AccountRateMultiplier: 2,
				IsSubscriptionBill: tc.subscription, SimpleModeKeyRateLimitOnly: tc.simple,
			}
			if tc.subscription {
				p.Subscription = &UserSubscription{ID: 4, GroupID: groupID}
			}
			cache := &simpleModeInvalidationCache{}
			writes := make(chan cacheWriteTask, 4)
			deps := &billingDeps{
				billingCacheService: &BillingCacheService{cache: cache, cacheWriteChan: writes},
				deferredService:     &DeferredService{},
			}
			repo := &simpleModeUsageBillingRepoStub{}
			usage := &UsageLog{RequestID: "precision", ActualCost: quote, TotalCost: total, RateMultiplier: quote / total}
			fingerprint := buildUsageBillingCommand(usage.RequestID, usage, p).RequestFingerprint
			for _, first := range []bool{true, false} {
				applied, err := applyUsageBilling(context.Background(), usage.RequestID, usage, p, deps, repo)
				require.NoError(t, err)
				require.Equal(t, first, applied)
				require.Equal(t, settled, usage.ActualCost)
				require.Equal(t, total, usage.TotalCost)
				require.Equal(t, quote/total, usage.RateMultiplier)
				require.Same(t, cost, p.Cost)
				require.Equal(t, quote, cost.ActualCost)
				require.Equal(t, total, cost.TotalCost)
			}
			require.Len(t, repo.cmds, 2)
			for _, cmd := range repo.cmds {
				require.Equal(t, fingerprint, cmd.RequestFingerprint)
				require.Equal(t, settled, cmd.APIKeyRateLimitCost)
				if tc.simple {
					require.Zero(t, cmd.BalanceCost)
					require.Zero(t, cmd.SubscriptionCost)
					require.Zero(t, cmd.APIKeyQuotaCost)
					require.Zero(t, cmd.AccountQuotaCost)
					continue
				}
				require.Equal(t, settled, cmd.APIKeyQuotaCost)
				require.Equal(t, 2*total, cmd.AccountQuotaCost)
				if tc.subscription {
					require.Equal(t, settled, cmd.SubscriptionCost)
					require.Zero(t, cmd.BalanceCost)
				} else {
					require.Equal(t, settled, cmd.BalanceCost)
					require.Zero(t, cmd.SubscriptionCost)
				}
			}
			if tc.simple {
				require.Empty(t, writes)
				require.Equal(t, []int64{p.APIKey.ID}, cache.invalidated)
				return
			}
			if settled == 0 {
				require.Empty(t, writes, "amounts rounded to zero must not accumulate in the customer caches")
				return
			}
			require.Len(t, writes, 2, "a retry must not update caches again")
			debit := <-writes
			if tc.subscription {
				require.Equal(t, cacheWriteUpdateSubscriptionUsage, debit.kind)
				require.Equal(t, groupID, debit.groupID)
			} else {
				require.Equal(t, cacheWriteDeductBalance, debit.kind)
			}
			require.Equal(t, settled, debit.amount)
			require.Equal(t, cacheWriteTask{kind: cacheWriteUpdateRateLimitUsage, apiKeyID: p.APIKey.ID, amount: settled}, <-writes)
		})
	}
}
