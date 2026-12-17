package qqbot

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const maxCheckinRewardTiers = 8

// A tier only replaces the balance range. Participation, attendance, coupons
// and the probability distribution remain common to every check-in.
type CheckinRewardTier struct {
	MinAmount   float64                 `json:"min_amount"`
	MaxAmount   float64                 `json:"max_amount"`
	Eligibility CheckinEligibilityRules `json:"eligibility"`
}

func validateCheckinRange(minAmount, maxAmount float64) error {
	if !validRewardAmount(minAmount) || !validRewardAmount(maxAmount) || minAmount > maxAmount {
		return errors.New("签到金额需在 0 到 1000 USD 之间，最多 8 位小数，最低金额不能高于最高金额")
	}
	return nil
}

func validateCheckinRewardTiers(tiers []CheckinRewardTier) error {
	if len(tiers) > maxCheckinRewardTiers {
		return fmt.Errorf("签到奖励最多设置 %d 个条件档", maxCheckinRewardTiers)
	}
	count := 0
	for i, tier := range tiers {
		if err := validateCheckinRange(tier.MinAmount, tier.MaxAmount); err != nil {
			return fmt.Errorf("签到奖励第 %d 档：%w", i+1, err)
		}
		if len(tier.Eligibility.Groups) == 0 {
			return fmt.Errorf("签到奖励第 %d 档至少需要一个条件", i+1)
		}
		if err := validateCheckinEligibility(&tier.Eligibility); err != nil {
			return fmt.Errorf("签到奖励第 %d 档：%w", i+1, err)
		}
		for _, group := range tier.Eligibility.Groups {
			count += len(group.Conditions)
		}
		if count > maxCheckinEligibilityConditions {
			return fmt.Errorf("签到奖励各档条件合计最多 %d 项", maxCheckinEligibilityConditions)
		}
	}
	return nil
}

// Reward tiers are numbered in display order, with zero denoting the default.
// Never treat a failed metric query as a miss: that could pay the wrong amount.
func (c CheckinConfig) matchRewardTier(ctx context.Context, db queryRower, uid int64, at time.Time, lockSources bool, view *[]siteCheckinRewardTier) (int, error) {
	if len(c.RewardTiers) == 0 {
		return 0, nil
	}
	if err := validateCheckinRewardTiers(c.RewardTiers); err != nil {
		return 0, err
	}
	var groups []CheckinEligibilityGroup
	for _, tier := range c.RewardTiers {
		groups = append(groups, tier.Eligibility.Groups...)
	}
	progress, err := loadCheckinEligibilityProgress(ctx, db, uid, at, lockSources, groups)
	if err != nil {
		return 0, err
	}
	matched := 0
	for i, tier := range c.RewardTiers {
		var conditions *siteConditions
		if view != nil {
			conditions = &siteConditions{}
		}
		ok, _ := tier.Eligibility.evaluateWithProgress(progress, conditions)
		if ok && matched == 0 {
			matched = i + 1
			if view == nil {
				break
			}
		}
		if view != nil {
			*view = append(*view, siteCheckinRewardTier{
				MinAmount: tier.MinAmount, MaxAmount: tier.MaxAmount,
				Eligibility: *conditions, Matched: matched == i+1,
			})
		}
	}
	return matched, nil
}

func (c CheckinConfig) rewardForTier(number int) CheckinConfig {
	if number > 0 {
		tier := c.RewardTiers[number-1]
		c.MinAmount, c.MaxAmount = tier.MinAmount, tier.MaxAmount
	}
	return c
}
