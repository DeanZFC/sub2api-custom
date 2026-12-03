package qqbot

import (
	"fmt"
	"strings"
)

// Prize contents are independent; list only the included rewards.
func (p LotteryPrize) description() string {
	parts := make([]string, 0, 3)
	if p.CouponQuantity > 0 {
		parts = append(parts, fmt.Sprintf("充值优惠券 × %d", p.CouponQuantity))
	}
	if p.Amount > 0 {
		parts = append(parts, fmt.Sprintf("USD %.2f", p.Amount))
	}
	if p.Chances > 0 {
		parts = append(parts, fmt.Sprintf("抽奖次数 %d 次", p.Chances))
	}
	if len(parts) == 0 {
		return "USD 0.00"
	}
	return strings.Join(parts, " + ")
}
