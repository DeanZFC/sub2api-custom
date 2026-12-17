package qqbot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

type PreviewTask struct {
	Percent  int    `json:"percent"`
	Chances  int    `json:"chances,omitempty"`
	Period   string `json:"period"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Progress string `json:"progress"`
	Eligible bool   `json:"eligible"`
	Status   string `json:"status"`
	Reward   string `json:"reward"`
}
type ActivityPreview struct {
	UserID              int64         `json:"user_id"`
	Bound               bool          `json:"bound"`
	CheckinEligible     bool          `json:"checkin_eligible"`
	CheckinRule         string        `json:"checkin_rule"`
	CheckinDone         bool          `json:"checkin_done"`
	InviteEligible      bool          `json:"invite_eligible"`
	InviteRule          string        `json:"invite_rule"`
	Lottery             LotteryState  `json:"lottery"`
	Tasks               []PreviewTask `json:"tasks"`
	CheckinMilestones   []PreviewTask `json:"checkin_milestones"`
	CheckinTotal        int           `json:"checkin_total"`
	CheckinExpected     float64       `json:"checkin_expected"`
	LotteryExpected     float64       `json:"lottery_expected"`
	LotteryNextExpected float64       `json:"lottery_next_expected"`
}

func expectedPrize(prizes []LotteryPrize) float64 {
	total := decimal.Zero
	for _, p := range prizes {
		total = total.Add(decimal.NewFromFloat(p.Amount).Mul(decimal.NewFromInt(int64(p.ProbabilityBPS))).Div(decimal.NewFromInt(10000)))
	}
	v, _ := total.Float64()
	return v
}
func lotteryExpected(c LotteryConfig) float64 {
	normal := expectedPrize(c.Prizes)
	if !c.GuaranteeEnabled || c.GuaranteeEvery < 1 {
		return normal
	}
	return (normal*float64(c.GuaranteeEvery-1) + expectedPrize(c.GuaranteePrizes)) / float64(c.GuaranteeEvery)
}

// Preview runs in a read-only transaction and never settles rewards or consumes chances.
func (s *Service) PreviewActivities(ctx context.Context, uid int64) (ActivityPreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return ActivityPreview{}, err
	}
	defer func() { _ = tx.Rollback() }()
	snapshot, err := previewAccount(ctx, tx, uid, time.Now(), false)
	if err != nil {
		return ActivityPreview{}, err
	}
	return snapshot.ActivityPreview, tx.Commit()
}

// Only the selected public fields of this snapshot leave the service.
type activitySnapshot struct {
	ActivityPreview
	config        Config
	checkin       CheckinConfig
	lottery       LotteryConfig
	member        string
	reason        string
	counted       bool
	streak        int
	participation siteConditions
	rewardTier    int
	rewardTiers   []siteCheckinRewardTier
}

func previewAccount(ctx context.Context, tx *sql.Tx, uid int64, at time.Time, publishedOnly bool) (activitySnapshot, error) {
	out := activitySnapshot{ActivityPreview: ActivityPreview{UserID: uid, Tasks: []PreviewTask{}, CheckinMilestones: []PreviewTask{}}}
	if uid <= 0 {
		return out, ErrActivityAccount
	}
	c, err := activitySettings(ctx, tx)
	if err != nil {
		return out, err
	}
	out.config = c
	out.member, err = siteMember(ctx, tx, c.AppID, uid)
	if err != nil {
		return out, err
	}
	out.Bound = out.member != ""
	checkin, err := loadCheckinConfig(ctx, tx, c.CheckinReward)
	if err != nil {
		return out, err
	}
	lottery, err := loadLotteryConfig(ctx, tx)
	if err != nil {
		return out, err
	}
	out.checkin, out.lottery = checkin, lottery
	out.participation = emptyConditions()
	eligible, reason, err := checkin.checkEligibilityProgress(ctx, tx, uid, at, false, &out.participation)
	out.reason = reason
	if err != nil {
		return out, err
	}
	out.CheckinRule = checkin.describe() + "\n" + checkin.countingDescription()
	if checkin.CouponQuantity > 0 {
		out.CheckinRule += fmt.Sprintf("；每次签到发放充值优惠券 × %d", checkin.CouponQuantity)
	}
	out.CheckinEligible = checkin.Enabled && eligible
	out.CheckinDone, out.counted, err = checkinToday(ctx, tx, uid, c.AppID, out.member, at)
	if err != nil {
		return out, err
	}
	invite := c.inviteRechargeRequirement()
	var invEligibility RechargeEligibility
	if invite.enabled() {
		invEligibility, err = invite.eligibility(ctx, tx, uid, false)
		if err != nil {
			return out, err
		}
	}
	out.InviteRule = invite.describe() + "；每位有效受邀者奖励：" + c.inviteRewardDescription()
	out.InviteEligible = out.Bound && c.Enabled && c.InviteEnabled && c.inviteHasReward() && c.InviteDailyLimit > 0 && invite.satisfied(invEligibility)
	if len(checkin.RewardTiers) > 0 && (checkin.Enabled || !publishedOnly) {
		var view *[]siteCheckinRewardTier
		if publishedOnly {
			view = &out.rewardTiers
		}
		out.rewardTier, err = checkin.matchRewardTier(ctx, tx, uid, at, false, view)
		if err != nil {
			return out, err
		}
		if !publishedOnly {
			label := "默认档"
			if out.rewardTier > 0 {
				tier := checkin.RewardTiers[out.rewardTier-1]
				label = fmt.Sprintf("第 %d 档（%s）", out.rewardTier, tier.Eligibility.describe(""))
			}
			out.CheckinRule += "\n当前签到奖励：" + label + " · " + checkin.rewardForTier(out.rewardTier).rewardRangeText()
		}
	}
	out.CheckinExpected = checkinExpectedAmount(checkin.rewardForTier(out.rewardTier))
	out.LotteryExpected = lotteryExpected(lottery)
	out.Lottery, err = lotteryState(ctx, tx, lottery, uid)
	if err != nil {
		return out, err
	}
	out.LotteryNextExpected = expectedPrize(lottery.Prizes)
	if out.Lottery.DrawsUntilGuarantee == 1 {
		out.LotteryNextExpected = expectedPrize(lottery.GuaranteePrizes)
	}
	out.CheckinTotal, out.streak, err = checkinProgress(ctx, tx, uid, at)
	if err != nil {
		return out, err
	}
	if publishedOnly {
		// Do not disclose inactive tasks or compute their account metrics.
		filter := func(tasks []GrowthTask) []GrowthTask {
			active := make([]GrowthTask, 0, len(tasks))
			for _, t := range tasks {
				if t.Enabled && t.reward().enabled() && !t.retiredLotteryRecharge && (t.Kind != "binding" || c.Enabled) {
					active = append(active, t)
				}
			}
			return active
		}
		checkin.Growth.Tasks = filter(checkin.Growth.tasks())
		checkin.Growth.PeriodicTasks = filter(checkin.Growth.PeriodicTasks)
		var milestones []CheckinMilestone
		for _, m := range checkin.Milestones {
			if checkin.Enabled && m.Enabled && m.reward().enabled() {
				milestones = append(milestones, m)
			}
		}
		checkin.Milestones = milestones
	}
	allTasks := append(append([]GrowthTask{}, checkin.Growth.tasks()...), checkin.Growth.PeriodicTasks...)
	for _, m := range checkin.Milestones {
		allTasks = append(allTasks, m.task())
	}
	progressByWindow, err := loadGrowthProgress(ctx, tx, uid, &c, allTasks, at, false)
	if err != nil {
		return out, err
	}
	for _, task := range checkin.Growth.tasks() {
		progress := progressByWindow[growthProgressKey(task)]
		ok, description, pct := progress.taskProgress(task)
		snapshot, status, e := activityRewardSnapshot(ctx, tx, growthTaskRewardKey(uid, task, at))
		if e != nil {
			return out, e
		}
		reward := task.reward()
		if status != "" {
			reward = snapshot
			pct = 100
		}
		out.Tasks = append(out.Tasks, PreviewTask{Percent: pct, Chances: reward.lotteryChances(), Period: growthTaskPeriod(task), ID: task.ID, Name: task.Name, Progress: description, Eligible: ok && task.Enabled && reward.enabled() && status == "", Status: status, Reward: reward.description()})
	}
	for _, task := range checkin.Growth.PeriodicTasks {
		progress := progressByWindow[growthProgressKey(task)]
		if task.retiredLotteryRecharge {
			// Retired live rules must not execute as ordinary growth tasks.
			continue
		}
		if isGrowthAmountDayKind(task.Kind) {
			var cursor time.Time
			var cycles int64
			err = tx.QueryRowContext(ctx, `SELECT last_reward_day,cycles FROM qq_bot_growth_amount_day_progress WHERE user_id=$1 AND task_id=$2 AND kind=$3`, uid, task.ID, task.Kind).Scan(&cursor, &cycles)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return out, err
			}
			ok, description, pct := previewPeriodicAmountDays(task, progress, cursor, at)
			reward := task.reward()
			status := fmt.Sprintf("已结算 %d 轮", cycles)
			if ok {
				status += "；待结算"
			}
			out.Tasks = append(out.Tasks, PreviewTask{Percent: pct, Chances: reward.lotteryChances(), Period: "periodic", ID: "periodic:" + task.ID, Name: task.Name, Progress: description, Eligible: task.Enabled && reward.enabled() && ok, Status: status, Reward: reward.description()})
			continue
		}
		consumed, cycles, err := periodicLedger(ctx, tx, uid, task)
		if err != nil {
			return out, err
		}
		target := decimal.NewFromFloat(task.Target)
		remaining := decimal.Max(decimal.Zero, progress.value(task.Kind).Sub(consumed))
		reward := task.reward()
		pct := progressPercent(remaining.InexactFloat64(), target.InexactFloat64())
		out.Tasks = append(out.Tasks, PreviewTask{Percent: pct, Chances: reward.lotteryChances(), Period: "periodic", ID: "periodic:" + task.ID, Name: task.Name, Progress: periodicProgressText(task.Kind, remaining, target), Eligible: task.Enabled && reward.enabled() && target.IsPositive() && remaining.GreaterThanOrEqual(target), Status: fmt.Sprintf("已结算 %d 轮", cycles), Reward: reward.description()})
	}
	for _, milestone := range checkin.Milestones {
		task := milestone.task()
		progress := progressByWindow[growthProgressKey(task)]
		ok, description, pct := progress.taskProgress(task)
		reward := milestone.Reward
		status := ""
		if milestone.Repeat {
			consumed, cycles, e := periodicLedger(ctx, tx, uid, task)
			if e != nil {
				return out, e
			}
			target := decimal.NewFromInt(int64(milestone.Days))
			remaining := decimal.Max(decimal.Zero, progress.value(milestone.kind()).Sub(consumed))
			ok = target.IsPositive() && remaining.GreaterThanOrEqual(target)
			description = periodicProgressText(milestone.kind(), remaining, target)
			pct = progressPercent(remaining.InexactFloat64(), target.InexactFloat64())
			status = fmt.Sprintf("已结算 %d 轮", cycles)
		} else {
			snapshot, claimed, e := activityRewardSnapshot(ctx, tx, fmt.Sprintf("qq-growth:%d:%s", uid, milestone.ID))
			if e != nil {
				return out, e
			}
			if claimed != "" {
				reward, status, ok, pct = snapshot, claimed, false, 100
			}
		}
		period := "once"
		if milestone.Repeat {
			period = "periodic"
		}
		out.CheckinMilestones = append(out.CheckinMilestones, PreviewTask{Percent: pct, Chances: reward.lotteryChances(), Period: period, ID: milestone.ID, Name: milestone.Name, Progress: description, Eligible: checkin.Enabled && ok && milestone.Enabled && reward.enabled(), Status: status, Reward: reward.description()})
	}
	return out, nil
}

func (r GrowthReward) lotteryChances() int {
	if r.Type == "chances" {
		return r.Quantity
	}
	return 0
}

func previewPeriodicAmountDays(task GrowthTask, progress growthProgress, cursor, at time.Time) (bool, string, int) {
	dates := dailyGrowthDates(progress, task)
	unsettled := make([]time.Time, 0, len(dates))
	for _, date := range dates {
		// SQL DATE values use UTC; the cursor denotes a Beijing calendar date.
		if cursor.IsZero() || date.Format("2006-01-02") > cursor.Format("2006-01-02") {
			unsettled = append(unsettled, date)
		}
	}
	count, label := len(unsettled), "未结算累计"
	if isGrowthAmountStreakKind(task.Kind) {
		longest, current := growthAmountDateRuns(unsettled, at)
		count, label = current, "本轮连续"
		// A completed historic run remains payable even after a later gap.
		if float64(longest) >= task.Target {
			count, label = longest, "未结算最长连续"
		}
	}
	source := "消费"
	if growthAmountDaySource(task.Kind) == "recharge" {
		source = "有效充值"
	}
	return task.Target > 0 && float64(count) >= task.Target, fmt.Sprintf("%s %d/%.0f 天（每日%s满 USD %.2f）", label, count, task.Target, source, task.DailyAmount), progressPercent(float64(count), task.Target)
}
