//go:build integration

package qqbot

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCheckinEligibilityPayoutAndPreview(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	insightsUsageTable(t, db)
	uid := user(t, db)
	bind(t, db, uid, "multi")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	rules := &CheckinEligibilityRules{Operator: "or", Groups: []CheckinEligibilityGroup{
		{Operator: "and", Conditions: []CheckinEligibilityCondition{{Kind: "recharge_total", Target: 50}}},
		{Operator: "and", Conditions: []CheckinEligibilityCondition{{Kind: "usage_count", Target: 2}, {Kind: "recharge_recent", Target: 10, WindowDays: 7}}},
	}}
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{Enabled: true, MinAmount: .1, MaxAmount: .1, Eligibility: rules}))
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES($1,'test',1,NOW()),($1,'test',1,NOW())`, uid)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO payment_orders(user_id,amount,paid_at,completed_at) VALUES($1,10,NOW()-INTERVAL '8 days',NOW()-INTERVAL '8 days')`, uid)
	require.NoError(t, err)
	preview, err := s.PreviewActivities(ctx, uid)
	require.NoError(t, err)
	require.False(t, preview.CheckinEligible)
	require.Contains(t, preview.CheckinRule, "或 （累计成功 API 调用满 2 次（单次实际计费金额 > USD 0.001） 且 近 7 天有效充值满 USD 10.00）")
	text, err := s.reward(ctx, c, Job{GroupID: "group", MemberID: "multi"}, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "签到未达标")
	require.Contains(t, text, "累计有效调用 2/2 次")
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM qq_bot_rewards WHERE user_id=$1`, uid).Scan(&count))
	require.Zero(t, count)
	// Expanding only this condition's window qualifies the existing recharge.
	rules.Groups[1].Conditions[1].WindowDays = 10
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{Enabled: true, MinAmount: .1, MaxAmount: .1, Eligibility: rules}))
	preview, err = s.PreviewActivities(ctx, uid)
	require.NoError(t, err)
	require.True(t, preview.CheckinEligible)
	text, err = s.reward(ctx, c, Job{GroupID: "group", MemberID: "multi"}, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "签到成功")
	text, err = s.reward(ctx, c, Job{GroupID: "group", MemberID: "multi"}, "checkin")
	require.NoError(t, err)
	require.Equal(t, "今日已签到。", text)
	var balance string
	require.NoError(t, db.QueryRow(`SELECT balance::text FROM users WHERE id=$1`, uid).Scan(&balance))
	require.Equal(t, "0.10000000", balance)
}

func TestCheckinEligibilityLoadsAllMetricsAndIndependentWindows(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	insightsUsageTable(t, db)
	uid, other := user(t, db), user(t, db)
	at := time.Date(2026, 12, 2, 4, 0, 0, 0, time.UTC)
	_, err := db.Exec(`INSERT INTO usage_logs(user_id,model,input_tokens,output_tokens,cache_creation_tokens,cache_read_tokens,actual_cost,created_at) VALUES
 ($1,'test',10,20,30,40,5,$3::timestamptz-INTERVAL '1 day'),($1,'test',10,20,30,40,5,$3),
 ($1,'future',999,999,999,999,999,$3::timestamptz+INTERVAL '1 second'),($2,'other',999,999,999,999,999,$3)`, uid, other, at)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO payment_orders(user_id,amount,bonus_amount,paid_at,completed_at) VALUES
 ($1,12,2,$2::timestamptz-INTERVAL '8 days',$2::timestamptz-INTERVAL '8 days'),
 ($1,7,2,$2::timestamptz-INTERVAL '1 day',$2::timestamptz-INTERVAL '1 day'),($1,7,2,$2,$2)`, uid, at)
	require.NoError(t, err)
	conditions := []CheckinEligibilityCondition{
		{Kind: "usage_count", Target: 2}, {Kind: "usage_tokens", Target: 200}, {Kind: "usage_amount", Target: 10},
		{Kind: "recharge_total", Target: 20}, {Kind: "recharge_recent", Target: 10, WindowDays: 7}, {Kind: "recharge_recent", Target: 20, WindowDays: 10},
		{Kind: "usage_amount_days", Target: 2, DailyAmount: 5}, {Kind: "usage_amount_streak", Target: 2, DailyAmount: 5},
		{Kind: "recharge_days", Target: 3, DailyAmount: 5}, {Kind: "recharge_streak", Target: 2, DailyAmount: 5},
	}
	cfg := CheckinConfig{Eligibility: checkinRules("and", conditions...)}
	ok, _, err := cfg.checkEligibility(ctx, db, uid, at, false)
	require.NoError(t, err)
	require.True(t, ok)
	for i := range conditions {
		cfg.Eligibility.Groups[0].Conditions[i].Target++
		ok, _, err = cfg.checkEligibility(ctx, db, uid, at, false)
		require.NoError(t, err)
		require.False(t, ok, conditions[i].Kind)
		cfg.Eligibility.Groups[0].Conditions[i].Target--
	}
	// Refunds reduce both total recharge and qualifying days.
	_, err = db.Exec(`UPDATE payment_orders SET status='REFUNDED',refund_amount=amount WHERE user_id=$1 AND completed_at=$2`, uid, at)
	require.NoError(t, err)
	ok, _, err = cfg.checkEligibility(ctx, db, uid, at, false)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestCheckinEligibilityPersistenceLegacyClientsAndClearing(t *testing.T) {
	ctx := context.Background()
	s := savedBot(t, testDB(t))
	rules := checkinRules("and", CheckinEligibilityCondition{Kind: "usage_count", Target: 100}, CheckinEligibilityCondition{Kind: "recharge_recent", Target: 5, WindowDays: 60})
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{Eligibility: rules}))
	saved, err := s.CheckinConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, rules, saved.Eligibility)
	for _, raw := range []string{`{"min_amount":0.1,"max_amount":0.2}`, `{"min_amount":0.1,"max_amount":0.2,"eligibility":null}`} {
		var legacy CheckinConfig
		require.NoError(t, json.Unmarshal([]byte(raw), &legacy))
		require.NoError(t, s.SaveCheckinConfig(ctx, legacy))
		saved, err = s.CheckinConfig(ctx)
		require.NoError(t, err)
		require.Equal(t, rules, saved.Eligibility)
	}
	stale := saved
	saved.Eligibility = &CheckinEligibilityRules{Operator: "or", Groups: []CheckinEligibilityGroup{}}
	require.NoError(t, s.SaveCheckinConfig(WithCheckinSection(WithConfigVersion(ctx, CheckinSectionVersion(stale, "checkin")), "checkin"), saved))
	require.ErrorIs(t, s.SaveCheckinConfig(WithConfigVersion(ctx, ConfigVersion(stale)), stale), ErrConfigConflict)
	// A stale growth editor cannot restore old check-in conditions.
	require.NoError(t, s.SaveCheckinConfig(WithCheckinSection(WithConfigVersion(ctx, CheckinSectionVersion(stale, "tasks")), "tasks"), stale))
	saved, err = s.CheckinConfig(ctx)
	require.NoError(t, err)
	require.NotNil(t, saved.Eligibility)
	require.Empty(t, saved.Eligibility.Groups)
}

func TestCheckinEligibilityRecentRechargeWaitsForRefund(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	uid := user(t, db)
	bind(t, db, uid, "refund")
	_, err := db.Exec(`INSERT INTO payment_orders(user_id,amount) VALUES($1,10)`, uid)
	require.NoError(t, err)
	rules := checkinRules("and", CheckinEligibilityCondition{Kind: "recharge_recent", Target: 10, WindowDays: 7})
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{Enabled: true, MinAmount: 1, MaxAmount: 1, Eligibility: rules}))
	c, err := s.Config(ctx)
	require.NoError(t, err)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`UPDATE payment_orders SET status='REFUNDING' WHERE user_id=$1`, uid)
	require.NoError(t, err)
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		text, err := s.reward(ctx, c, Job{GroupID: "group", MemberID: "refund"}, "checkin")
		done <- result{text, err}
	}()
	select {
	case result := <-done:
		t.Fatalf("check-in ignored pending refund: %+v", result)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, tx.Commit())
	select {
	case result := <-done:
		require.NoError(t, result.err)
		require.Contains(t, result.text, "签到未达标")
	case <-time.After(5 * time.Second):
		t.Fatal("check-in did not resume")
	}
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM qq_bot_rewards WHERE user_id=$1`, uid).Scan(&count))
	require.Zero(t, count)
}
