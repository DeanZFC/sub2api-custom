//go:build integration

package qqbot

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckinRewardTiersPreviewAndPayout(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	insightsUsageTable(t, db)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	spent := func(target float64) *CheckinEligibilityRules {
		return checkinRules("and", CheckinEligibilityCondition{Kind: "usage_amount_24h", Target: target})
	}
	cfg := CheckinConfig{
		Enabled: true, MinAmount: 0, MaxAmount: 1,
		// Only the top quarter of the selected range can pay out.
		RewardDistribution: legacyCheckinDistribution(0, 0, 10000),
		RewardTiers: []CheckinRewardTier{
			{MinAmount: 2, MaxAmount: 2, Eligibility: *spent(50)},
			{MinAmount: 1, MaxAmount: 1.5, Eligibility: *spent(20)},
		},
		CountingEligibility: spent(50),
	}
	require.NoError(t, s.SaveCheckinConfig(ctx, cfg))
	for _, tc := range []struct {
		name                      string
		total, min, max, expected float64
		matched                   int
		qq                        bool
	}{
		{"fallback", 19.99999999, 0, 1, .875, -1, false},
		{"exact threshold", 20, 1, 1.5, 1.4375, 1, true},
		{"both qualify", 50, 2, 2, 2, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uid := user(t, db)
			if tc.qq {
				bind(t, db, uid, "member")
			}
			_, err := db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES
 ($1,'expired',100,NOW()-INTERVAL '25 hours'),($1,'future',100,NOW()+INTERVAL '1 hour'),
 ($1,'recent',10,NOW()-INTERVAL '23 hours'),($1,'recent',$2::numeric-10,NOW()-INTERVAL '1 hour')`, uid, tc.total)
			require.NoError(t, err)
			preview, err := s.PreviewActivities(ctx, uid)
			require.NoError(t, err)
			require.True(t, preview.CheckinEligible)
			require.Equal(t, tc.expected, preview.CheckinExpected)
			require.Contains(t, preview.CheckinRule, "当前签到奖励：")
			require.Contains(t, preview.CheckinRule, cfg.rewardForTier(tc.matched+1).rewardRangeText())
			site, err := s.SiteActivities(ctx, uid)
			require.NoError(t, err)
			ch := site.Checkin
			require.True(t, ch.Eligible)
			require.Equal(t, tc.min, ch.MinAmount)
			require.Equal(t, tc.max, ch.MaxAmount)
			require.Equal(t, &cfg.MinAmount, ch.DefaultMinAmount)
			require.Equal(t, &cfg.MaxAmount, ch.DefaultMaxAmount)
			require.Len(t, ch.RewardTiers, 2)
			for i, tier := range ch.RewardTiers {
				require.Equal(t, i == tc.matched, tier.Matched)
				require.Len(t, tier.Eligibility.Groups, 1)
				require.Len(t, tier.Eligibility.Groups[0].Conditions, 1)
				condition := tier.Eligibility.Groups[0].Conditions[0]
				require.Equal(t, tc.total, condition.Current)
				require.Equal(t, tc.total >= condition.Target, condition.Met)
			}
			raw, err := json.Marshal(ch)
			require.NoError(t, err)
			for _, private := range []string{"reward_distribution", "probability_bps", "checkin_expected"} {
				require.NotContains(t, string(raw), private)
			}

			var message string
			if tc.qq {
				message, err = s.reward(ctx, c, Job{GroupID: "group", MemberID: "member"}, "checkin")
			} else {
				message, err = s.SiteCheckin(ctx, uid)
			}
			require.NoError(t, err)
			require.Contains(t, message, "签到成功")
			var amount, balance float64
			var counted bool
			require.NoError(t, db.QueryRow(`SELECT r.amount,u.balance,r.checkin_counted
 FROM qq_bot_rewards r JOIN users u ON u.id=r.user_id WHERE r.kind='checkin' AND r.user_id=$1`, uid).Scan(&amount, &balance, &counted))
			require.Equal(t, tc.total >= 50, counted)
			require.Equal(t, amount, balance)
			require.GreaterOrEqual(t, amount, tc.min+.75*(tc.max-tc.min))
			require.LessOrEqual(t, amount, tc.max)
		})
	}
}

func TestCheckinRewardTiersRecheckBeforeBudget(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	insightsUsageTable(t, db)
	uid := user(t, db)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	limit := .5
	c.RewardBudgetDaily = &limit
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	cfg := CheckinConfig{Enabled: true, MinAmount: .25, MaxAmount: .25, RewardTiers: []CheckinRewardTier{{
		MinAmount: 1, MaxAmount: 1.5,
		Eligibility: *checkinRules("and", CheckinEligibilityCondition{Kind: "usage_amount_24h", Target: 20}),
	}}}
	require.NoError(t, s.SaveCheckinConfig(ctx, cfg))
	before, err := s.SiteActivities(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, .25, before.Checkin.MaxAmount)
	// Spending changed after the preview. The higher tier exceeds today's
	// budget and must neither fall back to a cheaper payout nor consume the day.
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at)
 VALUES ($1,'recent',20,NOW()-INTERVAL '1 minute')`, uid)
	require.NoError(t, err)
	message, err := s.SiteCheckin(ctx, uid)
	require.NoError(t, err)
	require.Contains(t, message, "预算")
	after, err := s.SiteActivities(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, 1.5, after.Checkin.MaxAmount)
	require.False(t, after.Checkin.Done)
	require.Zero(t, after.Rewards.Total)
}

func TestCheckinRewardTiersPersistenceAndClearing(t *testing.T) {
	ctx := context.Background()
	s := savedBot(t, testDB(t))
	tiers := []CheckinRewardTier{{
		MinAmount: 1, MaxAmount: 1.5,
		Eligibility: *checkinRules("and", CheckinEligibilityCondition{Kind: "usage_amount_24h", Target: 20}),
	}}
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{Enabled: true, MaxAmount: 1, RewardTiers: tiers}))
	// Older editors omit tiers even when changing the default range.
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{Enabled: true, MaxAmount: .5}))
	saved, err := s.CheckinConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, .5, saved.MaxAmount)
	require.Equal(t, tiers, saved.RewardTiers)
	stale := saved
	saved.RewardTiers = []CheckinRewardTier{}
	revision := CheckinSectionVersion(stale, "checkin")
	section := WithCheckinSection(WithConfigVersion(ctx, revision), "checkin")
	require.NoError(t, s.SaveCheckinConfig(section, saved))
	require.ErrorIs(t, s.SaveCheckinConfig(section, stale), ErrConfigConflict)
	saved, err = s.CheckinConfig(ctx)
	require.NoError(t, err)
	require.Empty(t, saved.RewardTiers)
}
