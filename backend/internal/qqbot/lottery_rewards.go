package qqbot

import (
	"fmt"
	"strconv"
	"strings"
)

// Prize contents are independent; list only the included rewards.
func (p LotteryPrize) description() string {
	return p.describeAmount(fmt.Sprintf("%.2f", p.Amount))
}

func (p LotteryPrize) describeAmount(amount string) string {
	parts := make([]string, 0, 3)
	if p.CouponQuantity > 0 {
		parts = append(parts, fmt.Sprintf("充值优惠券 × %d", p.CouponQuantity))
	}
	if p.Amount > 0 {
		parts = append(parts, "USD "+amount)
	}
	if p.Chances > 0 {
		parts = append(parts, fmt.Sprintf("抽奖次数 %d 次", p.Chances))
	}
	if len(parts) == 0 {
		return "USD 0.00"
	}
	return strings.Join(parts, " + ")
}

// Preserve the configured eight-decimal precision without dropping cents.
func activityAmount(amount float64) string {
	v := strconv.FormatFloat(amount, 'f', -1, 64)
	if _, digits, _ := strings.Cut(v, "."); len(digits) < 2 {
		return strconv.FormatFloat(amount, 'f', 2, 64)
	}
	return v
}
