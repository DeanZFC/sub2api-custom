//go:build integration

package qqbot

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestQualifyingUsageCountStrictCostBoundaryAndCalendarScopes(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	insightsUsageTable(t, db)
	uid, other := user(t, db), user(t, db)
	at := time.Date(2026, 12, 2, 4, 0, 0, 0, time.UTC)
	_, err := db.Exec(`INSERT INTO usage_logs(user_id,model,input_tokens,actual_cost,created_at) VALUES
 ($1,'null',10,NULL,$3),($1,'negative',10,-0.001,$3),($1,'zero',10,0,$3),
 ($1,'below',10,0.0009999999,$3),($1,'equal',10,0.001,$3),($1,'above',10,0.0010000001,$3),
 ($1,'yesterday',10,2,$3::timestamptz-INTERVAL '1 day'),($1,'old',10,3,$3::timestamptz-INTERVAL '10 days'),
 ($1,'future',999,999,$3::timestamptz+INTERVAL '1 second'),($2,'other',999,999,$3)`, uid, other, at)
	require.NoError(t, err)
	tasks := []GrowthTask{}
	for _, period := range []string{"once", "daily", "weekly"} {
		for _, kind := range []string{"usage_count", "usage_tokens", "usage_amount", "usage_days", "model_count"} {
			tasks = append(tasks, GrowthTask{Kind: kind, Period: period, Target: 1})
		}
	}
	progress, err := loadGrowthProgress(ctx, db, uid, nil, tasks, at, false)
	require.NoError(t, err)
	for _, tc := range []struct {
		period                      string
		count, tokens, days, models int
		cost                        string
	}{
		{"once", 3, 80, 3, 8, "5.002"}, {"daily", 1, 60, 1, 6, "0.002"}, {"weekly", 2, 70, 2, 7, "2.002"},
	} {
		p := progress[tc.period]
		require.Equal(t, tc.count, p.usage, tc.period)
		require.Equal(t, int64(tc.tokens), p.tokens.IntPart(), tc.period)
		require.Equal(t, tc.cost, p.spent.String(), tc.period)
		require.Equal(t, tc.days, p.days, tc.period)
		require.Equal(t, tc.models, p.models, tc.period)
	}
}

func TestQualifyingUsageCountControlsCheckinAndAllGrowthRewards(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	insightsUsageTable(t, db)
	uid := user(t, db)
	bind(t, db, uid, "count-threshold")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	cfg := CheckinConfig{Enabled: true, MinAmount: .1, MaxAmount: .1,
		Eligibility: checkinRules("and", CheckinEligibilityCondition{Kind: "usage_count", Target: 1}),
		Growth:      GrowthConfig{Tasks: []GrowthTask{}, PeriodicTasks: []GrowthTask{{ID: "repeat", Name: "Repeat", Kind: "usage_count", Target: 1, Enabled: true, Chances: 1}}},
	}
	for _, period := range []string{"once", "daily", "weekly"} {
		cfg.Growth.Tasks = append(cfg.Growth.Tasks, GrowthTask{ID: period, Name: period, Kind: "usage_count", Period: period, Target: 1, Enabled: true, Chances: 1})
	}
	require.NoError(t, s.SaveCheckinConfig(ctx, cfg))
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES
 ($1,'free',0,NOW()),($1,'small',0.0009999999,NOW()),($1,'equal',0.001,NOW())`, uid)
	require.NoError(t, err)
	j := Job{GroupID: "group", MemberID: "count-threshold"}
	preview, err := s.PreviewActivities(ctx, uid)
	require.NoError(t, err)
	require.False(t, preview.CheckinEligible)
	for _, task := range preview.Tasks {
		require.False(t, task.Eligible, task.ID)
	}
	text, err := s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "签到未达标")
	require.Contains(t, text, "单次计费 > USD 0.001")
	_, grants, err := s.processGrowthTasks(ctx, c, j, time.Now(), false)
	require.NoError(t, err)
	require.Zero(t, grants)
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,billing_type,created_at) VALUES($1,'subscription',0.0010000001,1,NOW())`, uid)
	require.NoError(t, err)
	preview, err = s.PreviewActivities(ctx, uid)
	require.NoError(t, err)
	require.True(t, preview.CheckinEligible)
	for _, task := range preview.Tasks {
		require.True(t, task.Eligible, task.ID)
	}
	_, grants, err = s.processGrowthTasks(ctx, c, j, time.Now(), false)
	require.NoError(t, err)
	require.Equal(t, 4, grants, "one-time, daily, weekly and repeating rewards use the same qualifying count")
	text, err = s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "签到成功")
	_, grants, err = s.processGrowthTasks(ctx, c, j, time.Now(), false)
	require.NoError(t, err)
	require.Zero(t, grants)
}

func TestTodayUsageQualifyingCountPreservesSmallRequestCosts(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	insightsUsageTable(t, db)
	uid := user(t, db)
	bind(t, db, uid, "small-usage")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	at := time.Date(2026, 12, 2, 4, 0, 0, 0, time.UTC)
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,input_tokens,actual_cost,created_at) VALUES
 ($1,'small-model',10,0.001,$2),($1,'small-model',10,0.0009,$2)`, uid, at)
	require.NoError(t, err)
	j := Job{MemberID: "small-usage"}
	report, err := s.todayUsage(ctx, c, j, at)
	require.NoError(t, err)
	require.EqualValues(t, 2, report.Records)
	require.Zero(t, report.Qualified)
	require.EqualValues(t, 20, report.Input)
	require.InDelta(t, 0.0019, report.Cost, 1e-10)
	require.Equal(t, []todayUsageModel{{Name: "small-model", Cost: 0.0019}}, report.Models)
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,input_tokens,actual_cost,billing_type,created_at) VALUES($1,'small-model',10,0.0010000001,1,$2)`, uid, at)
	require.NoError(t, err)
	report, err = s.todayUsage(ctx, c, j, at)
	require.NoError(t, err)
	require.EqualValues(t, 3, report.Records)
	require.EqualValues(t, 1, report.Qualified)
	require.EqualValues(t, 30, report.Input)
	require.InDelta(t, 0.0010000001, report.Subscription, 1e-10)
	require.Equal(t, []todayUsageModel{{Name: "small-model", Requests: 1, Cost: 0.0029000001}}, report.Models)
}
