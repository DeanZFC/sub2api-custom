//go:build integration

package qqbot

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestSiteActivitiesWithoutQQAccountOrBot(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := New(db, testEncryptor{}, false, nil)
	uid, other := user(t, db), user(t, db)
	cfg := CheckinConfig{Enabled: true, MinAmount: .001, MaxAmount: .001, StreakDays: 1, StreakChances: 2, CouponTemplateID: couponFixture(t, db), CouponQuantity: 1,
		Growth: GrowthConfig{Tasks: []GrowthTask{
			{ID: "binding", Name: "QQ binding", Kind: "binding", Target: 1, Enabled: true, Chances: 10},
			{ID: "disabled", Name: "internal rule", Kind: "usage_count", Target: 1, Enabled: false, Chances: 1},
		}},
		Milestones: []CheckinMilestone{{ID: "day1", Days: 1, Name: "第一天", Enabled: true, Reward: GrowthReward{Type: "balance", Amount: .2}}},
	}
	seedGrowthConfigAt(t, db, cfg, time.Now().Add(-time.Hour))
	before, err := s.SiteActivities(ctx, uid)
	require.NoError(t, err)
	require.False(t, before.Bound)
	require.True(t, before.Checkin.Eligible)
	require.False(t, before.Checkin.Done)
	require.Empty(t, before.Tasks)
	require.Len(t, before.Checkin.History, 7)
	require.Empty(t, before.Rewards.Recent)
	b, err := json.Marshal(before)
	require.NoError(t, err)
	for _, private := range []string{"checkin_expected", "reward_distribution", "coupon_template_id", "internal rule", "QQ binding", "member_id", "app_id", "app_secret", "user_id", "guarantee_prizes\":null"} {
		require.NotContains(t, string(b), private)
	}
	for _, id := range []int64{uid, other} {
		result, e := s.SiteCheckin(ctx, id)
		require.NoError(t, e)
		require.Contains(t, result, "签到成功")
		require.Contains(t, result, "USD 0.001")
		require.NotContains(t, result, "**")
		again, e := s.SiteCheckin(ctx, id)
		require.NoError(t, e)
		require.Contains(t, again, "已签到")
	}
	after, err := s.SiteActivities(ctx, uid)
	require.NoError(t, err)
	require.True(t, after.Checkin.Done)
	require.Equal(t, 1, after.Checkin.Total)
	require.Equal(t, 1, after.Checkin.Streak)
	require.True(t, after.Checkin.History[6].Counted)
	require.Equal(t, .001, after.Checkin.History[6].Amount)
	require.Equal(t, after.Date, after.Checkin.History[6].Date)
	require.Equal(t, "fulfilled", after.Checkin.Milestones[0].Status)
	require.Equal(t, int64(2), after.Lottery.Remaining)
	require.Equal(t, .201, after.Rewards.Total)
	require.Equal(t, 1, after.Rewards.CouponAvailable)
	require.Len(t, after.Rewards.Recent, 4)
	// Connecting a bot later cannot hide website activity or start a new day.
	s = savedBot(t, db)
	bind(t, db, uid, "my-qq")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	j := Job{MemberID: "my-qq", GroupID: "group"}
	result, err := s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Contains(t, result, "已签到")
	records, err := s.ListActivityRecords(ctx, "checkin", "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, 2, records.Total)
	report, err := s.RewardReport(ctx, ReportFilter{})
	require.NoError(t, err)
	require.Equal(t, .402, report.Summary.BalanceAmount)
	require.Equal(t, int64(4), report.Summary.ChancesQuantity)
}

func TestSiteAndQQCheckinShareOneEntitlement(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	j := Job{MemberID: "member", GroupID: "group"}
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{Enabled: true, MinAmount: .5, MaxAmount: .5, StreakDays: 1, StreakChances: 2}))
	results := make(chan string, 16)
	for i := range cap(results) {
		go func() {
			var result string
			var e error
			if i%2 == 0 {
				result, e = s.SiteCheckin(ctx, uid)
			} else {
				result, e = s.reward(ctx, c, j, "checkin")
			}
			if e != nil {
				result = e.Error()
			}
			results <- result
		}()
	}
	wins := 0
	for range cap(results) {
		text := <-results
		if strings.Contains(text, "签到成功") {
			wins++
		} else {
			require.Equal(t, "今日已签到。", text)
		}
	}
	require.Equal(t, 1, wins)
	out, err := s.SiteActivities(ctx, uid)
	require.NoError(t, err)
	require.True(t, out.Checkin.Done)
	require.Equal(t, .5, out.Rewards.Total)
	require.Equal(t, int64(2), out.Lottery.Remaining)
	other := user(t, db)
	_, err = db.Exec(`UPDATE qq_bot_bindings SET user_id=$1 WHERE member_id='member'`, other)
	require.NoError(t, err)
	text, err := s.SiteCheckin(ctx, other)
	require.NoError(t, err)
	require.Contains(t, text, "已签到")
	_, err = db.Exec(`UPDATE users SET status='disabled' WHERE id=$1`, uid)
	require.NoError(t, err)
	_, err = s.SiteActivities(ctx, uid)
	require.ErrorIs(t, err, ErrActivityAccount)
	_, err = s.SiteCheckin(ctx, uid)
	require.ErrorIs(t, err, ErrActivityAccount)
	_, err = s.SiteClaim(ctx, uid)
	require.ErrorIs(t, err, ErrActivityAccount)
	_, err = s.SiteLottery(ctx, uid, 1, "test")
	require.ErrorIs(t, err, ErrActivityAccount)
}

func TestSiteLotterySharesQQGuaranteeAndReplaysReceipt(t *testing.T) {
	ctx := context.Background()
	s, db, c, uid, cfg := lotteryFixture(t, 3)
	cfg.GuaranteeEnabled, cfg.GuaranteeEvery = true, 3
	cfg.GuaranteePrizes = []LotteryPrize{{Name: "guarantee", Amount: .001, ProbabilityBPS: 10000}}
	require.NoError(t, s.SaveLotteryConfig(ctx, cfg))
	_, err := s.drawLottery(ctx, c, Job{ID: "first", GroupID: "group", MemberID: "member"})
	require.NoError(t, err)
	receipt, err := s.SiteLottery(ctx, uid, 2, "retry")
	require.NoError(t, err)
	require.Equal(t, []SiteDraw{{Name: "win"}, {Name: "guarantee", IsGuaranteed: true}}, receipt.Draws)
	require.Contains(t, receipt.Message, "1.001")
	_, err = db.Exec(`DELETE FROM qq_bot_bindings WHERE user_id=$1`, uid)
	require.NoError(t, err)
	c.Enabled = false
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	replay, err := s.SiteLottery(ctx, uid, 2, "retry")
	require.NoError(t, err)
	require.Equal(t, receipt, replay)
	lotteryBatchTotals(t, db, uid, 3, 2.001)
	out, err := s.SiteActivities(ctx, uid)
	require.NoError(t, err)
	require.Zero(t, out.Lottery.Remaining)
	require.Equal(t, int64(3), out.Lottery.DrawsUntilGuarantee)
	require.Len(t, out.Rewards.Recent, 3)
	require.Equal(t, "lottery", out.Rewards.Recent[0].Kind)
	require.Contains(t, out.Rewards.Recent[0].Reward, "0.001")
	other := user(t, db)
	_, err = db.Exec(`INSERT INTO qq_bot_lottery_chance_grants(source_key,user_id,chances) VALUES('other',$1,1)`, other)
	require.NoError(t, err)
	got, err := s.SiteLottery(ctx, other, 1, "retry")
	require.NoError(t, err)
	require.Len(t, got.Draws, 1)
	lotteryBatchTotals(t, db, other, 1, 1)
}

func TestSiteAndQQCannotSpendTheSameLastDraw(t *testing.T) {
	ctx := context.Background()
	s, db, c, uid, _ := lotteryFixture(t, 1)
	results := make(chan string, 2)
	go func() {
		receipt, err := s.SiteLottery(ctx, uid, 1, "last-draw")
		if err != nil {
			results <- err.Error()
			return
		}
		results <- receipt.Message
	}()
	go func() {
		msg, err := s.drawLottery(ctx, c, Job{ID: "last-draw", GroupID: "group", MemberID: "member"})
		if err != nil {
			results <- err.Error()
			return
		}
		results <- msg
	}()
	first, second := <-results, <-results
	if first == "抽奖次数不足" {
		first, second = second, first
	}
	require.Contains(t, first, "抽奖结果")
	require.Equal(t, "抽奖次数不足", second)
	lotteryBatchTotals(t, db, uid, 1, 1)
}

func TestSiteCheckinProgressCountingAndBudget(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	index, err := migrations.FS.ReadFile("397_site_reward_budget_index_notx.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(index))
		require.NoError(t, err)
	}
	s := savedBot(t, db)
	insightsUsageTable(t, db)
	uid, other := user(t, db), user(t, db)
	bind(t, db, other, "other")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	limit := .25
	c.RewardBudgetDaily = &limit
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	cfg := CheckinConfig{Enabled: true, MinAmount: .25, MaxAmount: .25, Eligibility: checkinRules("or", CheckinEligibilityCondition{Kind: "usage_count_24h", Target: 2}, CheckinEligibilityCondition{Kind: "recharge_total", Target: 50}), CountingEligibility: checkinRules("and", CheckinEligibilityCondition{Kind: "usage_amount", Target: 10})}
	require.NoError(t, s.SaveCheckinConfig(ctx, cfg))
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES ($1,'api',1,NOW()-interval '1 hour'),($1,'api',.001,NOW()-interval '1 hour'),($2,'api',2,NOW()-interval '1 hour')`, uid, other)
	require.NoError(t, err)
	view, err := s.SiteActivities(ctx, uid)
	require.NoError(t, err)
	require.False(t, view.Checkin.Eligible)
	require.Equal(t, 1., view.Checkin.Participation.Groups[0].Conditions[0].Current)
	text, err := s.SiteCheckin(ctx, uid)
	require.NoError(t, err)
	require.Contains(t, text, "未达标")
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES ($1,'api',1,NOW()-interval '1 minute'),($2,'api',12,NOW()-interval '1 minute')`, uid, other)
	require.NoError(t, err)
	view, err = s.SiteActivities(ctx, uid)
	require.NoError(t, err)
	require.True(t, view.Checkin.Participation.Groups[0].Conditions[0].Met)
	require.True(t, view.Checkin.Eligible)
	require.False(t, view.Checkin.CountingEligible)
	text, err = s.SiteCheckin(ctx, uid)
	require.NoError(t, err)
	require.Contains(t, text, "不计天数")
	text, err = s.reward(ctx, c, Job{GroupID: "group", MemberID: "other"}, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "预算")
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES ($1,'api',12,NOW()-interval '1 hour')`, uid)
	require.NoError(t, err)
	view, err = s.SiteActivities(ctx, uid)
	require.NoError(t, err)
	require.True(t, view.Checkin.Done)
	require.False(t, view.Checkin.CountingEligible)
	require.False(t, view.Checkin.History[6].Counted)
	require.Zero(t, view.Checkin.Total)
	require.Equal(t, limit, view.Rewards.Total)
	// Replacing the bot must not replenish the site's daily cap.
	require.NoError(t, s.Unbind(ctx, other, observedBinding(t, s, other, "other")))
	c.AppID = "replacement"
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	text, err = s.SiteCheckin(ctx, other)
	require.NoError(t, err)
	require.Contains(t, text, "预算")
	overview, err := s.ActivityOverview(ctx)
	require.NoError(t, err)
	require.Equal(t, limit, overview.RewardAmount)
}

func TestSiteGrowthAutoAndManualWithBotOff(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := New(db, testEncryptor{}, false, nil)
	insightsUsageTable(t, db)
	cfg := CheckinConfig{Growth: GrowthConfig{Tasks: []GrowthTask{
		{ID: "bind", Name: "QQ", Enabled: true, Kind: "binding", Target: 1, Chances: 10},
		{ID: "call", Name: "api", Enabled: true, Kind: "usage_count", Target: 1, Chances: 1},
	}}}
	seedStoredGrowthConfig(t, db, cfg)
	for i := range 2 {
		uid := user(t, db)
		_, err := db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES ($1,'api',1,NOW()-interval '1 hour')`, uid)
		require.NoError(t, err)
		before, err := s.SiteActivities(ctx, uid)
		require.NoError(t, err)
		require.Len(t, before.Tasks, 1)
		require.Equal(t, 100, before.Tasks[0].Percent)
		require.True(t, before.Tasks[0].Eligible)
		require.Zero(t, before.Lottery.Remaining)
		if i == 0 {
			_, err = s.settleGrowthBatch(ctx, DefaultConfig(), 0)
			require.NoError(t, err)
		}
		for range 2 {
			_, err = s.SiteClaim(ctx, uid)
			require.NoError(t, err)
		}
		after, err := s.SiteActivities(ctx, uid)
		require.NoError(t, err)
		require.Equal(t, "fulfilled", after.Tasks[0].Status)
		require.Equal(t, int64(1), after.Lottery.Remaining)
		var n int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM qq_bot_reward_codes WHERE source_key=$1`, fmt.Sprintf("qq-growth:%d:bind", uid)).Scan(&n))
		require.Zero(t, n)
	}
}

func TestSiteClaimVerifiesQQInvitationAndGroupPolicy(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	inviter, invitee := user(t, db), user(t, db)
	bind(t, db, inviter, "inviter")
	bind(t, db, invitee, "invitee")
	_, err := db.Exec(`INSERT INTO qq_bot_members(app_id,group_id,member_id,inviter_id,invited_at,joined_at)
 VALUES ('app','group','invitee','inviter',NOW()-INTERVAL '2 hours',NOW()-INTERVAL '1 hour'),
 ('app','group','waiting','inviter',NOW(),NULL)`)
	require.NoError(t, err)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	c.GroupPolicies = []GroupPolicy{{GroupID: "group", DisableActivities: true}}
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	_, err = s.SiteClaim(ctx, inviter)
	require.NoError(t, err)
	out, err := s.SiteActivities(ctx, inviter)
	require.NoError(t, err)
	require.Zero(t, out.Invite.Rewarded)
	j := Job{GroupID: "group", MemberID: "inviter"}
	msg, err := s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Contains(t, msg, "当前群未启用")
	msg, err = s.SiteCheckin(ctx, inviter)
	require.NoError(t, err)
	require.Contains(t, msg, "签到成功")
	c.GroupPolicies = nil
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	out, err = s.SiteActivities(ctx, inviter)
	require.NoError(t, err)
	require.Equal(t, 1, out.Invite.PendingJoin)
	require.Zero(t, out.Invite.Today, "opening the page must never issue an award")
	for range 2 {
		_, err = s.SiteClaim(ctx, inviter)
		require.NoError(t, err)
	}
	out, err = s.SiteActivities(ctx, inviter)
	require.NoError(t, err)
	require.Equal(t, 1, out.Invite.Today)
	require.Equal(t, 1, out.Invite.Rewarded)
	require.Equal(t, 1.1, out.Rewards.Total)
	result, err := s.assistantAccountStatus(ctx, c, j, "checkin_status", time.Now())
	require.NoError(t, err)
	require.Contains(t, result, "已经签过")
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "invitee")
	require.NotContains(t, string(raw), "test-secret")
	require.NotContains(t, string(raw), "operator-key")
}

func TestSiteActivitiesExposeOnlySavedRankingSwitch(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := New(db, testEncryptor{}, false, nil)
	uid := user(t, db)
	check := func(enabled bool) {
		t.Helper()
		view, err := s.SiteActivities(ctx, uid)
		require.NoError(t, err)
		require.Equal(t, enabled, view.RankingsEnabled)
		raw, err := json.Marshal(view)
		require.NoError(t, err)
		require.Contains(t, string(raw), fmt.Sprintf(`"rankings_enabled":%t`, enabled))
		for _, key := range []string{"token_rewards", "amount_rewards", "effective_day", "rewards_enabled"} {
			require.NotContains(t, string(raw), key)
		}
	}
	check(false)
	cfg := defaultRankingConfig()
	cfg.TokenRewards[0].Reward.Quantity = 2
	for _, enabled := range []bool{true, false} {
		cfg.RewardsEnabled = enabled
		_, err := s.SaveRankingConfig(ctx, cfg)
		require.NoError(t, err)
		check(enabled)
	}
}

func TestActivityOverviewOwnsBudgetAndPendingRewards(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	uid := user(t, db)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	budget := 5.
	c.Enabled = false
	c.RewardBudgetDaily, c.RewardAlertDaily = &budget, .25
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)

	// Leave encrypted QQ credentials in storage but provide no decryptor.
	site := New(db, nil, false, nil)
	before, err := site.ActivityOverview(ctx)
	require.NoError(t, err)
	require.False(t, before.RewardAlert)
	require.Zero(t, before.PendingRewards)
	require.Equal(t, &budget, before.RewardBudgetDaily)
	require.Equal(t, .25, before.RewardAlertDaily)
	require.Equal(t, activityBudgetVersion(c), before.Version)
	_, err = db.Exec(`INSERT INTO qq_bot_rewards(reward_key,app_id,group_id,member_id,user_id,kind,amount,created_at) VALUES
 ('old','old-app','old-group','member',$1,'checkin',1,NOW() - INTERVAL '2 days'),
 ('qq','old-app','old-group','member',$1,'checkin',.10,NOW()),
 ('site','','','',$1,'lottery',.15,NOW())`, uid)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO qq_bot_reward_codes(app_id,code_hint,batch_name,reward_type,quantity,status,user_id,redeemed_at,source_kind,source_key) VALUES
 ('old-app','','old','physical',2,'pending',$1,NOW() - INTERVAL '2 days','growth','old-pending'),
 ('','','site','other',1,'pending',$1,NOW(),'growth','site-pending'),
 ('','','site','other',1,'fulfilled',$1,NOW(),'growth','site-delivered')`, uid)
	require.NoError(t, err)
	after, err := site.ActivityOverview(ctx)
	require.NoError(t, err)
	require.Equal(t, day(time.Now()), after.Day)
	require.Equal(t, .25, after.RewardAmount)
	require.True(t, after.RewardAlert)
	require.Equal(t, 2, after.PendingRewards)
	require.Equal(t, before.Version, after.Version, "spending must not invalidate an open budget editor")

	// The site report reached from today's balance card must reconcile with
	// the same ledger even after replacing the QQ application.
	report, err := site.SiteRewardReport(ctx, ReportFilter{StartDate: after.Day, EndDate: after.Day})
	require.NoError(t, err)
	require.Equal(t, after.RewardAmount, report.Summary.BalanceAmount)
	require.Equal(t, int64(1), report.Summary.PendingQuantity, "today’s report excludes the earlier pending parcel")
	var historical int
	for _, record := range report.Items {
		if record.HistoricalQQ {
			historical++
			require.Empty(t, record.MemberID)
			require.Empty(t, record.GroupID)
		}
	}
	require.Equal(t, 1, historical)

	bot, err := s.Overview(ctx)
	require.NoError(t, err)
	raw, err := json.Marshal(bot)
	require.NoError(t, err)
	for _, key := range []string{"reward_amount", "pending_rewards", "reward_alert"} {
		require.NotContains(t, string(raw), key)
	}
	setup, err := s.SetupChecks(ctx, uid)
	require.NoError(t, err)
	require.NotEmpty(t, setup.Checks)
	for _, check := range setup.Checks {
		require.NotEqual(t, "reward_budget", check.Code)
		require.NotContains(t, check.Action, "/activities")
	}
}
