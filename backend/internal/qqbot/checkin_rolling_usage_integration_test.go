//go:build integration

package qqbot

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCheckinRollingUsageWindowBoundariesAndBillingMetrics(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	insightsUsageTable(t, db)
	uid, other := user(t, db), user(t, db)
	// 00:30 Beijing: recent usage from the previous calendar day still counts.
	at := time.Date(2026, 12, 2, 16, 30, 0, 0, time.UTC)
	_, err := db.Exec(`INSERT INTO usage_logs(user_id,model,input_tokens,output_tokens,cache_creation_tokens,cache_read_tokens,actual_cost,billing_type,created_at) VALUES
 ($1,'boundary',10,20,30,40,1,0,$3::timestamptz-INTERVAL '24 hours'),
 ($1,'subscription',10,20,30,40,2,1,$3::timestamptz-INTERVAL '1 hour'),
 ($1,'current',10,20,30,40,3,0,$3),
 ($1,'cheap',10,10,10,10,0.001,0,$3::timestamptz-INTERVAL '1 minute'),
 ($1,'free',10,NULL,NULL,NULL,0,0,$3::timestamptz-INTERVAL '1 minute'),
 ($1,'expired',999,999,999,999,999,0,$3::timestamptz-INTERVAL '24 hours 0.000001 seconds'),
 ($1,'future',999,999,999,999,999,0,$3::timestamptz+INTERVAL '0.000001 seconds'),
 ($2,'other',999,999,999,999,999,0,$3)`, uid, other, at)
	require.NoError(t, err)
	conditions := []CheckinEligibilityCondition{
		{Kind: "usage_count_24h", Target: 3}, {Kind: "usage_amount_24h", Target: 6}, {Kind: "usage_tokens_24h", Target: 350},
		{Kind: "usage_count", Target: 4}, {Kind: "usage_amount", Target: 1005},
	}
	cfg := CheckinConfig{Eligibility: checkinRules("and", conditions...), CountingEligibility: checkinRules("and", conditions...)}
	for _, check := range []func(context.Context, queryRower, int64, time.Time, bool) (bool, string, error){cfg.checkEligibility, cfg.checkCountingEligibility} {
		ok, _, err := check(ctx, db, uid, at, false)
		require.NoError(t, err)
		require.True(t, ok)
	}
	for i := 0; i < 3; i++ {
		// A strict increase must fail despite much higher lifetime usage.
		cfg.Eligibility.Groups[0].Conditions[i].Target++
		ok, detail, err := cfg.checkEligibility(ctx, db, uid, at, false)
		require.NoError(t, err)
		require.False(t, ok, conditions[i].Kind)
		require.Contains(t, detail, "当前 3")
		require.Contains(t, detail, "当前 6.001")
		require.Contains(t, detail, "当前 350")
		cfg.Eligibility.Groups[0].Conditions[i].Target--
	}
	// Moving forward expires the lower endpoint without a calendar-day reset.
	_, err = db.Exec(`DELETE FROM usage_logs WHERE user_id=$1 AND model='future'`, uid)
	require.NoError(t, err)
	ok, detail, err := cfg.checkCountingEligibility(ctx, db, uid, at.Add(time.Microsecond), false)
	require.NoError(t, err)
	require.False(t, ok)
	require.Contains(t, detail, "当前 2")
	require.Contains(t, detail, "当前 5.001")
	require.Contains(t, detail, "当前 250")
}

func TestCheckinRollingUsagePersistencePreviewAndPayout(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	insightsUsageTable(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,input_tokens,actual_cost,created_at) VALUES
 ($1,'expired',10000,100,NOW()-INTERVAL '25 hours')`, uid)
	require.NoError(t, err)
	cfg := CheckinConfig{Enabled: true, MinAmount: .1, MaxAmount: .1,
		Eligibility:         checkinRules("and", CheckinEligibilityCondition{Kind: "usage_count_24h", Target: 1}),
		CountingEligibility: checkinRules("and", CheckinEligibilityCondition{Kind: "usage_amount_24h", Target: 2}, CheckinEligibilityCondition{Kind: "usage_tokens_24h", Target: 200}),
	}
	require.NoError(t, s.SaveCheckinConfig(ctx, cfg))
	restarted := New(db, testEncryptor{}, true, nil)
	saved, err := restarted.CheckinConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, cfg.Eligibility, saved.Eligibility)
	require.Equal(t, cfg.CountingEligibility, saved.CountingEligibility)
	preview, err := s.PreviewActivities(ctx, uid)
	require.NoError(t, err)
	require.False(t, preview.CheckinEligible)
	require.Contains(t, preview.CheckinRule, "最近 24 小时消费金额满 USD 2.00")
	j := Job{GroupID: "group", MemberID: "member"}
	text, err := s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "签到暂不满足")
	// Recent usage unlocks participation, but still fails the separate day gate.
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,input_tokens,actual_cost,created_at) VALUES($1,'recent',100,1,NOW()-INTERVAL '1 hour')`, uid)
	require.NoError(t, err)
	preview, err = s.PreviewActivities(ctx, uid)
	require.NoError(t, err)
	require.True(t, preview.CheckinEligible)
	text, err = s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "签到成功")
	require.Contains(t, text, "累计签到 0 天\n连签 0 天")
	require.Contains(t, text, "最近 24 小时消费金额满 USD 2.00")
	// Another account meets all three rolling metrics and gets counted.
	qualified := user(t, db)
	bind(t, db, qualified, "qualified")
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,input_tokens,actual_cost,created_at) VALUES($1,'recent',200,2,NOW()-INTERVAL '1 hour')`, qualified)
	require.NoError(t, err)
	text, err = s.reward(ctx, c, Job{GroupID: "group", MemberID: "qualified"}, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "累计签到 1 天\n连签 1 天")
	require.Contains(t, text, "已满足天数计入条件")
}
