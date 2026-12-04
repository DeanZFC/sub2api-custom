package qqbot

import (
	"context"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/coupon"
)

func validateCouponRewardTemplates(ctx context.Context, db coupon.DB, config any) error {
	ids := map[int64]bool{}
	add := func(r GrowthReward) {
		if r.Type == "coupon" && r.Quantity > 0 {
			ids[r.CouponTemplateID] = true
		}
	}
	switch c := config.(type) {
	case CheckinConfig:
		if c.Enabled && c.CouponQuantity > 0 {
			ids[c.CouponTemplateID] = true
		}
		if c.Enabled {
			add(c.streakReward())
		}
		for _, m := range c.Milestones {
			if c.Enabled && m.Enabled {
				add(m.Reward)
			}
		}
		for _, task := range c.Growth.Tasks {
			if task.Enabled {
				add(task.reward())
			}
		}
		for _, task := range c.Growth.PeriodicTasks {
			if task.Enabled {
				add(task.reward())
			}
		}
	case InviteConfig:
		if c.Enabled && c.CouponQuantity > 0 {
			ids[c.CouponTemplateID] = true
		}
	case LotteryConfig:
		if !c.Enabled {
			break
		}
		for _, p := range c.Prizes {
			if p.CouponQuantity > 0 {
				ids[p.CouponTemplateID] = true
			}
		}
		if c.GuaranteeEnabled {
			for _, p := range c.GuaranteePrizes {
				if p.CouponQuantity > 0 {
					ids[p.CouponTemplateID] = true
				}
			}
		}
	case RankingConfig:
		if !c.RewardsEnabled {
			break
		}
		for _, prizes := range [][]RankingPrize{c.TokenRewards, c.AmountRewards} {
			for _, p := range prizes {
				add(p.Reward)
			}
		}
	}
	for id := range ids {
		t, err := coupon.ReadTemplate(ctx, db, id, false)
		if err != nil {
			return err
		}
		if !t.Enabled {
			return coupon.ErrLimit
		}
	}
	return nil
}

func validateOptionalCoupon(id int64, quantity int) error {
	if id < 0 || quantity < 0 || quantity > 100 || (quantity > 0 && id == 0) {
		return errors.New("优惠券奖励须选择券模板，每次发放 0～100 张")
	}
	return nil
}
func (c Config) inviteHasReward() bool {
	return c.InviteReward > 0 || (c.InviteCouponTemplateID > 0 && c.InviteCouponQuantity > 0)
}
func (c Config) inviteRewardDescription() string {
	text := fmt.Sprintf("USD %.2f", c.InviteReward)
	if c.InviteCouponQuantity > 0 {
		text += fmt.Sprintf(" + 充值优惠券 × %d", c.InviteCouponQuantity)
	}
	return text
}
