package qqbot

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Public account data is an allowlist. Neither the administrative preview
// (expected values) nor configuration (distribution, template IDs, QQ secrets)
// can be serialized as part of this response.
type SiteActivities struct {
	Date            string        `json:"date"`
	Bound           bool          `json:"bound"`
	RankingsEnabled bool          `json:"rankings_enabled"`
	Checkin         siteCheckin   `json:"checkin"`
	Tasks           []PreviewTask `json:"tasks"`
	Lottery         siteLottery   `json:"lottery"`
	Invite          siteInvite    `json:"invite"`
	Rewards         siteRewards   `json:"rewards"`
}

type siteCheckin struct {
	History          []siteCheckinDay        `json:"history"`
	Participation    siteConditions          `json:"participation"`
	Counting         siteConditions          `json:"counting"`
	Enabled          bool                    `json:"enabled"`
	Done             bool                    `json:"done"`
	Eligible         bool                    `json:"eligible"`
	Rule             string                  `json:"rule"`
	Reason           string                  `json:"reason"`
	CountingEligible bool                    `json:"counting_eligible"`
	CountingReason   string                  `json:"counting_reason"`
	Total            int                     `json:"total"`
	Streak           int                     `json:"streak"`
	MinAmount        float64                 `json:"min_amount"`
	MaxAmount        float64                 `json:"max_amount"`
	DefaultMinAmount *float64                `json:"default_min_amount,omitempty"`
	DefaultMaxAmount *float64                `json:"default_max_amount,omitempty"`
	RewardTiers      []siteCheckinRewardTier `json:"reward_tiers,omitempty"`
	CouponQuantity   int                     `json:"coupon_quantity"`
	StreakDays       int                     `json:"streak_days"`
	StreakReward     string                  `json:"streak_reward"`
	Milestones       []PreviewTask           `json:"milestones"`
}

type siteCheckinRewardTier struct {
	MinAmount   float64        `json:"min_amount"`
	MaxAmount   float64        `json:"max_amount"`
	Eligibility siteConditions `json:"eligibility"`
	Matched     bool           `json:"matched"`
}

type sitePrize struct {
	Name           string  `json:"name"`
	Amount         float64 `json:"amount"`
	Chances        int     `json:"chances"`
	ProbabilityBPS int     `json:"probability_bps"`
	CouponQuantity int     `json:"coupon_quantity,omitempty"`
}

type siteLottery struct {
	Enabled             bool        `json:"enabled"`
	Title               string      `json:"title"`
	Remaining           int64       `json:"remaining"`
	Used                int64       `json:"used"`
	DrawsUntilGuarantee int64       `json:"draws_until_guarantee"`
	GuaranteeEvery      int64       `json:"guarantee_every"`
	Prizes              []sitePrize `json:"prizes"`
	GuaranteePrizes     []sitePrize `json:"guarantee_prizes"`
}

type siteInvite struct {
	Enabled        bool   `json:"enabled"`
	Eligible       bool   `json:"eligible"`
	Rule           string `json:"rule"`
	DailyLimit     int    `json:"daily_limit"`
	Today          int    `json:"today"`
	Rewarded       int    `json:"rewarded"`
	PendingJoin    int    `json:"pending_join"`
	PendingBinding int    `json:"pending_binding"`
}

type siteRewards struct {
	Total           float64            `json:"total"`
	CouponTotal     int                `json:"coupon_total"`
	CouponAvailable int                `json:"coupon_available"`
	Sources         []rewardAmount     `json:"sources"`
	Recent          []siteRewardRecord `json:"recent"`
}

type siteRewardRecord struct {
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Reward    string    `json:"reward"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

func publicPool(pool []LotteryPrize) []sitePrize {
	out := make([]sitePrize, 0, len(pool))
	for _, p := range pool {
		out = append(out, sitePrize{Name: p.Name, Amount: p.Amount, Chances: p.Chances, ProbabilityBPS: p.ProbabilityBPS, CouponQuantity: p.CouponQuantity})
	}
	return out
}

func (s *Service) SiteActivities(ctx context.Context, uid int64) (SiteActivities, error) {
	var out SiteActivities
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	at := time.Now()
	snap, err := previewAccount(ctx, tx, uid, at, true)
	if err != nil {
		return out, err
	}
	// Navigation follows the saved switch immediately. Settlement still uses
	// the dated rules in effect for each Beijing calendar day.
	ranking, err := loadRankingConfig(ctx, tx)
	if err != nil {
		return out, err
	}
	out.RankingsEnabled = ranking.RewardsEnabled
	out.Date, out.Bound, out.Tasks = day(at), snap.Bound, snap.Tasks
	// Shared reward labels escape operator-defined names for QQ Markdown.
	// The site renders text nodes, including literal punctuation.
	for _, tasks := range [][]PreviewTask{out.Tasks, snap.CheckinMilestones} {
		for i := range tasks {
			tasks[i].Reward = queryMarkdown.ReplaceAllString(tasks[i].Reward, "$1")
		}
	}
	cfg := snap.checkin
	out.Checkin = siteCheckin{Enabled: cfg.Enabled, Done: snap.CheckinDone, Eligible: snap.CheckinEligible, Total: snap.CheckinTotal, Streak: snap.streak, CountingEligible: snap.counted, Milestones: snap.CheckinMilestones}
	out.Checkin.Participation, out.Checkin.Counting = emptyConditions(), emptyConditions()
	out.Checkin.History, err = recentCheckins(ctx, tx, uid, at)
	if err != nil {
		return out, err
	}
	if cfg.Enabled {
		ch := &out.Checkin
		ch.Participation = snap.participation
		reward := cfg.rewardForTier(snap.rewardTier)
		ch.MinAmount, ch.MaxAmount, ch.CouponQuantity = reward.MinAmount, reward.MaxAmount, cfg.CouponQuantity
		if len(snap.rewardTiers) > 0 {
			ch.DefaultMinAmount, ch.DefaultMaxAmount = &cfg.MinAmount, &cfg.MaxAmount
			ch.RewardTiers = snap.rewardTiers
		}
		ch.Rule, ch.Reason = snap.CheckinRule, snap.reason
		if reward := cfg.streakReward(); reward.enabled() {
			ch.StreakDays, ch.StreakReward = cfg.streakDays(), queryMarkdown.ReplaceAllString(reward.description(), "$1")
		}
		if !ch.Done {
			ch.CountingEligible, ch.CountingReason, err = cfg.checkCountingEligibilityProgress(ctx, tx, uid, at, false, &ch.Counting)
			if err != nil {
				return out, err
			}
		}
	}
	l := snap.lottery
	out.Lottery = siteLottery{Enabled: l.Enabled, Remaining: snap.Lottery.Remaining, Used: snap.Lottery.Used, Prizes: []sitePrize{}, GuaranteePrizes: []sitePrize{}}
	if l.Enabled {
		out.Lottery.Title = l.Title
		out.Lottery.Prizes = publicPool(l.Prizes)
		if l.GuaranteeEnabled {
			out.Lottery.GuaranteeEvery = snap.Lottery.GuaranteeEvery
			out.Lottery.DrawsUntilGuarantee = snap.Lottery.DrawsUntilGuarantee
			out.Lottery.GuaranteePrizes = publicPool(l.GuaranteePrizes)
		}
	}
	c := snap.config
	if c.Enabled && c.InviteEnabled && c.inviteHasReward() && c.InviteDailyLimit > 0 {
		out.Invite = siteInvite{Enabled: true, Eligible: snap.InviteEligible, Rule: snap.InviteRule, DailyLimit: c.InviteDailyLimit}
		if snap.Bound {
			counts, e := invitationCounts(ctx, tx, c, snap.member)
			if e != nil {
				return out, e
			}
			out.Invite.PendingJoin = counts["pending_join"]
			out.Invite.PendingBinding = counts["both_unbound"] + counts["inviter_unbound"] + counts["invitee_unbound"]
		}
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(*) FILTER (WHERE (created_at AT TIME ZONE 'Asia/Shanghai')::date=$2::date)
 FROM qq_bot_rewards WHERE kind='invite' AND user_id=$1`, uid, out.Date).Scan(&out.Invite.Rewarded, &out.Invite.Today)
		if err != nil {
			return out, err
		}
	}
	summary, err := accountRewardSummary(ctx, tx, uid)
	if err != nil {
		return out, err
	}
	out.Rewards = siteRewards{Total: summary.Total, CouponTotal: summary.CouponTotal, CouponAvailable: summary.CouponAvailable, Sources: summary.Sources}
	out.Rewards.Recent, err = recentActivityRewards(ctx, tx, uid)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// Use award snapshots for delivery status and the original lottery result.
// A balance represented by an award or draw must not appear a second time.
func recentActivityRewards(ctx context.Context, tx *sql.Tx, uid int64) ([]siteRewardRecord, error) {
	rows, err := tx.QueryContext(ctx, `WITH recent AS (
 (SELECT id,source_kind AS kind,batch_name AS name,reward_type,amount,quantity,prize_name,claim_instructions,status,redeemed_at AS at,0 AS coupons
 FROM qq_bot_reward_codes WHERE user_id=$1 AND status IN ('fulfilled','pending') ORDER BY redeemed_at DESC,id DESC LIMIT 20)
 UNION ALL
 (SELECT id,kind,CASE kind WHEN 'checkin' THEN '每日签到' WHEN 'invite' THEN '邀请奖励' ELSE '活动奖励' END,
 'balance',amount,0,'','','fulfilled',created_at,0 FROM qq_bot_rewards r
 WHERE user_id=$1 AND amount>0 AND kind<>'lottery'
 AND NOT EXISTS(SELECT 1 FROM qq_bot_reward_codes c WHERE c.source_key=r.reward_key AND c.user_id=$1)
 AND kind<>'redemption' ORDER BY created_at DESC,id DESC LIMIT 20)
 UNION ALL
 (SELECT id,'lottery',prize_name,'lottery',amount,COALESCE((config_snapshot->>'awarded_chances')::integer,0),'','','fulfilled',
 created_at,COALESCE((config_snapshot->>'coupon_quantity')::integer,0) FROM qq_bot_lottery_draws
 WHERE user_id=$1 ORDER BY created_at DESC,id DESC LIMIT 20)
 ) SELECT kind,name,reward_type,amount,quantity,prize_name,claim_instructions,status,at,coupons FROM recent
 ORDER BY at DESC,id DESC LIMIT 20`, uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []siteRewardRecord{}
	for rows.Next() {
		var r siteRewardRecord
		var reward GrowthReward
		var coupons int
		if err = rows.Scan(&r.Kind, &r.Name, &reward.Type, &reward.Amount, &reward.Quantity, &reward.PrizeName, &reward.ClaimInstructions, &r.Status, &r.CreatedAt, &coupons); err != nil {
			return nil, err
		}
		if reward.Type == "lottery" {
			r.Name = "抽奖 · " + r.Name
			r.Reward = LotteryPrize{Amount: reward.Amount, Chances: reward.Quantity, CouponQuantity: coupons}.describeAmount(activityAmount(reward.Amount))
		} else {
			r.Reward = reward.description()
			if r.Status == "pending" {
				r.Reward += " · " + reward.deliveryNote()
			}
			r.Reward = queryMarkdown.ReplaceAllString(r.Reward, "$1")
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Recheck verified QQ invitations before evaluating invite-count milestones.
// These grants have their own unique keys, so partial retries remain safe.
func (s *Service) SiteClaim(ctx context.Context, uid int64) (string, error) {
	if uid <= 0 {
		return "", ErrActivityAccount
	}
	c, err := activitySettings(ctx, s.db)
	if err != nil {
		return "", err
	}
	member, err := siteMember(ctx, s.db, c.AppID, uid)
	if err != nil {
		return "", err
	}
	if member != "" {
		if err = s.settleInvites(ctx, c, member); err != nil {
			return "", err
		}
	}
	report, n, err := s.growthForActor(ctx, activityActor{siteUserID: uid}, time.Now(), false)
	if err != nil {
		return "", err
	}
	if report.Notice != "" {
		return report.Notice, nil
	}
	message := "本次没有新增的成长或签到奖励。已达标且尚未到账的任务会自动重试结算。"
	if n > 0 {
		message = fmt.Sprintf("本次结算 %d 项成长和签到奖励。", n)
	}
	if member != "" && c.Enabled && c.InviteEnabled && c.inviteHasReward() && c.InviteDailyLimit > 0 {
		message += "\n已核对邀请奖励，请在「我的奖励」中查看。"
	}
	return message, nil
}
