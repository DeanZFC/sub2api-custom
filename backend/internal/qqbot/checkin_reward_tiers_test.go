package qqbot

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestCheckinRewardTierValidation(t *testing.T) {
	spend := CheckinEligibilityCondition{Kind: "usage_amount_24h", Target: 20}
	valid := CheckinRewardTier{MinAmount: 1, MaxAmount: 1.5, Eligibility: *checkinRules("and", spend)}
	require.NoError(t, validateCheckin(CheckinConfig{RewardTiers: []CheckinRewardTier{valid}}))
	for _, tier := range []CheckinRewardTier{
		{},
		{Eligibility: CheckinEligibilityRules{Operator: "or", Groups: []CheckinEligibilityGroup{}}},
		{Eligibility: *checkinRules("xor", spend)},
		{Eligibility: *checkinRules("and", CheckinEligibilityCondition{Kind: "usage_amount_24h", Target: 20.001})},
		{MinAmount: 2, MaxAmount: 1, Eligibility: valid.Eligibility},
		{MinAmount: -1, Eligibility: valid.Eligibility},
		{MaxAmount: 1001, Eligibility: valid.Eligibility},
		{MaxAmount: math.NaN(), Eligibility: valid.Eligibility},
		{MaxAmount: .000000001, Eligibility: valid.Eligibility},
	} {
		require.Error(t, validateCheckin(CheckinConfig{RewardTiers: []CheckinRewardTier{tier}}))
	}
	var tiers []CheckinRewardTier
	for range 8 {
		tiers = append(tiers, CheckinRewardTier{Eligibility: *checkinRules("and", spend, spend, spend, spend)})
	}
	require.NoError(t, validateCheckinRewardTiers(tiers))
	require.ErrorContains(t, validateCheckinRewardTiers(append(tiers, valid)), "8")
	tiers[0].Eligibility.Groups[0].Conditions = append(tiers[0].Eligibility.Groups[0].Conditions, spend)
	require.ErrorContains(t, validateCheckinRewardTiers(tiers), "32")
}

func TestCheckinRewardTiersShareUsageAndRespectOrder(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	at := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	spend := CheckinEligibilityCondition{Kind: "usage_amount_24h", Target: 20}
	calls := CheckinEligibilityCondition{Kind: "usage_count_24h", Target: 10}
	cfg := CheckinConfig{MaxAmount: 1, RewardTiers: []CheckinRewardTier{
		{MinAmount: 2, MaxAmount: 3, Eligibility: *checkinRules("and", spend, calls)},
		{MinAmount: 1, MaxAmount: 1.5, Eligibility: *checkinRules("or", spend, calls)},
		{MinAmount: 4, MaxAmount: 4, Eligibility: *checkinRules("and", spend)},
	}}
	query := func() *sqlmock.ExpectedQuery {
		return mock.ExpectQuery("FROM usage_logs WHERE user_id=").WithArgs(int64(11), at.Add(-24*time.Hour), at)
	}
	query().WillReturnRows(sqlmock.NewRows([]string{"count", "tokens", "amount"}).AddRow(9, 123, "20"))
	var view []siteCheckinRewardTier
	tier, err := cfg.matchRewardTier(ctx, db, 11, at, false, &view)
	require.NoError(t, err)
	require.Equal(t, 2, tier, "take the first match even if a later reward is larger")
	require.Len(t, view, 3)
	require.False(t, view[0].Matched)
	require.True(t, view[1].Matched)
	require.False(t, view[2].Matched)
	require.True(t, view[2].Eligibility.Groups[0].Conditions[0].Met)
	require.Equal(t, 1.5, cfg.rewardForTier(tier).MaxAmount)
	require.Equal(t, 1., cfg.MaxAmount)
	queryErr := errors.New("usage unavailable")
	query().WillReturnError(queryErr)
	_, err = cfg.matchRewardTier(ctx, db, 11, at, true, nil)
	require.ErrorIs(t, err, queryErr)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCheckinRewardTierRulesAndTemplates(t *testing.T) {
	cfg := CheckinConfig{Enabled: true, MaxAmount: 1, CouponQuantity: 2, CouponTemplateID: 3,
		RewardDistribution: legacyCheckinDistribution(8888, 1111, 1),
		RewardTiers: []CheckinRewardTier{{
			MinAmount: 1, MaxAmount: 1.5,
			Eligibility: *checkinRules("and", CheckinEligibilityCondition{Kind: "usage_amount_24h", Target: 20}),
		}},
	}
	text := siteCheckinRules(cfg)
	require.Contains(t, text, "按顺序")
	require.Contains(t, text, "最近 24 小时消费金额满 USD 20.00")
	require.Contains(t, text, "USD 1～USD 1.5")
	require.Contains(t, text, "默认档：USD 0～USD 1")
	require.Contains(t, text, "每次签到另发充值优惠券 × 2")
	require.NotContains(t, text, "8888")
	for _, template := range []string{"light", "active"} {
		preset := activityTemplate(ActivityBundle{Checkin: cfg}, template)
		require.Empty(t, preset.Checkin.RewardTiers)
		require.Len(t, cfg.RewardTiers, 1)
	}
}
