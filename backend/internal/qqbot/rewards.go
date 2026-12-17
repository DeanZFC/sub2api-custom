package qqbot

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"time"
)

type rewardAmount struct {
	Label  string  `json:"label"`
	Amount float64 `json:"amount"`
}

type rewardSummary struct {
	Total                        float64
	Sources                      []rewardAmount
	CouponTotal, CouponAvailable int
	Updated                      time.Time
}

//go:embed rewards.html
var rewardsHTML string

var rewardsTemplate = template.Must(template.New("rewards").Parse(rewardsHTML))

// A nil summary without an error means the member has no active binding.
func (s *Service) myRewards(ctx context.Context, c Config, j Job) (*rewardSummary, error) {
	uid, err := boundUser(ctx, s.db, c.AppID, j.MemberID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Retry eligible invitations before reading totals; reward writes remain idempotent.
	if err = s.settleInvites(ctx, c, j.MemberID); err != nil {
		return nil, err
	}
	return s.readRewardSummary(ctx, uid)
}

func (s *Service) readRewardSummary(ctx context.Context, uid int64) (*rewardSummary, error) {
	return accountRewardSummary(ctx, s.db, uid)
}

func accountRewardSummary(ctx context.Context, db queryRower, uid int64) (*rewardSummary, error) {
	summary := rewardSummary{Sources: []rewardAmount{}}
	var err error
	var lottery, invite, checkin, redemption, growth, streak, ranking float64
	err = db.QueryRowContext(ctx, `SELECT
 COALESCE(SUM(amount) FILTER (WHERE kind='lottery'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='invite'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='checkin'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='redemption'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='growth'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='streak'),0),
 COALESCE(SUM(amount) FILTER (WHERE kind='ranking'),0),
 COALESCE(SUM(amount),0)
 FROM qq_bot_rewards WHERE user_id=$1`, uid).Scan(&lottery, &invite, &checkin, &redemption, &growth, &streak, &ranking, &summary.Total)
	if err != nil {
		return nil, err
	}
	for _, item := range []rewardAmount{{"抽奖", lottery}, {"邀请", invite}, {"签到", checkin}, {"成长", growth}, {"连签", streak}, {"排行", ranking}} {
		if item.Amount != 0 {
			summary.Sources = append(summary.Sources, item)
		}
	}
	if redemption > 0 {
		summary.Sources = append(summary.Sources, rewardAmount{"历史奖励", redemption})
	}
	err = db.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(*) FILTER (WHERE status='available' AND expires_at>NOW()) FROM user_recharge_coupons WHERE user_id=$1 AND source LIKE 'qq\_%' ESCAPE '\'`, uid).Scan(&summary.CouponTotal, &summary.CouponAvailable)
	if err != nil {
		return nil, err
	}
	summary.Updated = time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600))
	return &summary, nil
}

func (r *rewardSummary) text() string {
	text := fmt.Sprintf("🎁 **累计奖励**\n合计：USD %.2f", r.Total)
	for _, source := range r.Sources {
		text += fmt.Sprintf("\n%s：USD %.2f", source.Label, source.Amount)
	}
	if r.CouponTotal > 0 {
		text += fmt.Sprintf("\n优惠券：可用 %d / 累计 %d 张 · 可在网站充值页使用", r.CouponAvailable, r.CouponTotal)
	}
	return text
}
