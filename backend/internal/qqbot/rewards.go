package qqbot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (s *Service) myRewards(ctx context.Context, c Config, j Job) (string, error) {
	var uid int64
	err := s.db.QueryRowContext(ctx, `SELECT b.user_id FROM qq_bot_bindings b JOIN users u ON u.id=b.user_id WHERE b.app_id=$1 AND b.member_id=$2 AND u.status='active' AND u.deleted_at IS NULL`, c.AppID, j.MemberID).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return bindFirst, nil
	}
	if err != nil {
		return "", err
	}
	// Retry eligible invitations before reading totals; reward writes remain idempotent.
	if err = s.settleInvites(ctx, c, j.MemberID); err != nil {
		return "", err
	}
	var lottery, invite, checkin, redemption, growth, streak, ranking, total float64
	err = s.db.QueryRowContext(ctx, `SELECT
 COALESCE(SUM(amount) FILTER (WHERE kind='lottery'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='invite'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='checkin'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='redemption'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='growth'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='streak'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='ranking'),0),
 COALESCE(SUM(amount),0)
 FROM qq_bot_rewards WHERE user_id=$1`, uid).Scan(&lottery, &invite, &checkin, &redemption, &growth, &streak, &ranking, &total)
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("🎁 **累计奖励**\n合计：USD %.2f", total)
	for _, item := range []struct {
		name   string
		amount float64
	}{{"抽奖", lottery}, {"邀请", invite}, {"签到", checkin}, {"成长", growth}, {"连签", streak}, {"排行", ranking}} {
		if item.amount != 0 {
			text += fmt.Sprintf("\n%s：USD %.2f", item.name, item.amount)
		}
	}
	if redemption > 0 {
		text += fmt.Sprintf("\n历史奖励：USD %.2f", redemption)
	}
	var couponTotal, couponAvailable int
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(*) FILTER (WHERE status='available' AND expires_at>NOW()) FROM user_recharge_coupons WHERE user_id=$1 AND source LIKE 'qq\_%' ESCAPE '\'`, uid).Scan(&couponTotal, &couponAvailable)
	if err != nil {
		return "", err
	}
	if couponTotal > 0 {
		text += fmt.Sprintf("\n优惠券：可用 %d / 累计 %d 张 · 查看：我的优惠券", couponAvailable, couponTotal)
	}
	return text, nil
}
