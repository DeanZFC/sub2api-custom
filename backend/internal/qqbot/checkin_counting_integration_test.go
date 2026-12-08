//go:build integration

package qqbot

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestCheckinCountingMigrationPreservesExistingAttendance(t *testing.T) {
	db := testDB(t)
	uid := user(t, db)
	_, err := db.Exec(`ALTER TABLE qq_bot_rewards DROP COLUMN checkin_counted`)
	require.NoError(t, err)
	seedCheckin(t, db, uid, time.Now())
	raw, err := migrations.FS.ReadFile("378_qq_bot_checkin_counting.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(raw))
		require.NoError(t, err)
	}
	total, streak, err := checkinProgress(context.Background(), db, uid, time.Now())
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, 1, streak)
}

func TestCheckinCountingUnqualifiedStillPaysWithoutAdvancingRewards(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	insightsUsageTable(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	for i := 1; i <= 7; i++ {
		seedCheckin(t, db, uid, time.Now().AddDate(0, 0, -i))
	}
	cfg := CheckinConfig{Enabled: true, MinAmount: .1, MaxAmount: .1, StreakDays: 7, StreakChances: 2,
		CountingEligibility: checkinRules("and", CheckinEligibilityCondition{Kind: "usage_count", Target: 2}),
		Milestones:          []CheckinMilestone{{ID: "eight", Name: "累计八天", Days: 8, Enabled: true, Reward: GrowthReward{Type: "chances", Quantity: 3}}},
		Growth:              GrowthConfig{PeriodicTasks: []GrowthTask{{ID: "repeat8", Name: "每八天", Kind: "checkin_total", Target: 8, Enabled: true, Chances: 4}}},
	}
	require.NoError(t, s.SaveCheckinConfig(ctx, cfg))
	j := Job{GroupID: "group", MemberID: "member"}
	text, err := s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "签到成功")
	require.Contains(t, text, "累计 7 天 · 连签 0 天")
	require.Contains(t, text, "累计有效调用 0/2 次")
	require.Contains(t, text, "今日不计天数，连签中断，不补计")
	var balance float64
	var counted bool
	var grants int
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=$1`, uid).Scan(&balance))
	require.Equal(t, .1, balance)
	require.NoError(t, db.QueryRow(`SELECT checkin_counted FROM qq_bot_rewards WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1`, uid).Scan(&counted))
	require.False(t, counted)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM qq_bot_lottery_chance_grants WHERE user_id=$1`, uid).Scan(&grants))
	require.Zero(t, grants, "yesterday's seven-day streak must not grant a new reward today")
	preview, err := s.PreviewActivities(ctx, uid)
	require.NoError(t, err)
	require.True(t, preview.CheckinDone)
	require.Equal(t, 7, preview.CheckinTotal)
	require.Contains(t, preview.CheckinRule, "天数计入条件：累计成功 API 调用满 2 次")
	require.False(t, preview.CheckinMilestones[0].Eligible)
	// Qualifying later and clearing the rule cannot convert or repay today's attendance.
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES($1,'test',1,NOW()),($1,'test',1,NOW())`, uid)
	require.NoError(t, err)
	cfg.CountingEligibility = &CheckinEligibilityRules{Operator: "or", Groups: []CheckinEligibilityGroup{}}
	require.NoError(t, s.SaveCheckinConfig(ctx, cfg))
	text, err = s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Equal(t, "今日已签到。", text)
	total, streak, err := checkinProgress(ctx, db, uid, time.Now())
	require.NoError(t, err)
	require.Equal(t, 7, total)
	require.Zero(t, streak)
	_, grants, err = s.processGrowthTasks(ctx, c, j, time.Now(), true)
	require.NoError(t, err)
	require.Zero(t, grants)
}

func TestCheckinCountingQualifiedPayoutAtomicAndConcurrent(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	insightsUsageTable(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	seedCheckin(t, db, uid, time.Now().AddDate(0, 0, -1))
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES($1,'test',1,NOW())`, uid)
	require.NoError(t, err)
	cfg := CheckinConfig{Enabled: true, StreakDays: 2, StreakChances: 2,
		CountingEligibility: checkinRules("and", CheckinEligibilityCondition{Kind: "usage_count", Target: 1}, CheckinEligibilityCondition{Kind: "usage_amount", Target: 1}),
		Milestones:          []CheckinMilestone{{ID: "two", Name: "累计两天", Days: 2, Enabled: true, Reward: GrowthReward{Type: "chances", Quantity: 3}}},
	}
	seedGrowthConfigAt(t, db, cfg, time.Now().AddDate(0, 0, -3))
	_, err = db.Exec(`ALTER TABLE qq_bot_lottery_chance_grants ADD CONSTRAINT reject_counting_reward CHECK(chances<>3)`)
	require.NoError(t, err)
	j := Job{GroupID: "group", MemberID: "member"}
	_, err = s.reward(ctx, c, j, "checkin")
	require.Error(t, err)
	total, streak, err := checkinProgress(ctx, db, uid, time.Now())
	require.NoError(t, err)
	require.Equal(t, 1, total, "failed settlement must also roll back counted attendance")
	require.Equal(t, 1, streak)
	_, err = db.Exec(`ALTER TABLE qq_bot_lottery_chance_grants DROP CONSTRAINT reject_counting_reward`)
	require.NoError(t, err)
	var wg sync.WaitGroup
	replies := make(chan string, 4)
	errors := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			text, err := s.reward(ctx, c, j, "checkin")
			replies <- text
			errors <- err
		}()
	}
	wg.Wait()
	close(replies)
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
	wins := 0
	for text := range replies {
		if text == "今日已签到。" {
			continue
		}
		wins++
		require.Contains(t, text, "累计 2 天 · 连签 2 天")
		require.NotContains(t, text, "未达计数条件")
		require.Contains(t, text, "累计两天：3 次抽奖机会")
		require.Contains(t, text, "连签奖励：2 次抽奖机会")
	}
	require.Equal(t, 1, wins)
	var chances int
	require.NoError(t, db.QueryRow(`SELECT SUM(chances) FROM qq_bot_lottery_chance_grants WHERE user_id=$1`, uid).Scan(&chances))
	require.Equal(t, 5, chances)
	// Later metric removal and stricter configuration preserve recorded progress.
	_, err = db.Exec(`DELETE FROM usage_logs WHERE user_id=$1`, uid)
	require.NoError(t, err)
	cfg.CountingEligibility = checkinRules("and", CheckinEligibilityCondition{Kind: "usage_count", Target: 100})
	require.NoError(t, s.SaveCheckinConfig(ctx, cfg))
	total, streak, err = checkinProgress(ctx, db, uid, time.Now())
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Equal(t, 2, streak)
}

func TestCheckinCountingProgressBeijingBoundariesAndGaps(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	uid := user(t, db)
	// 16:00 UTC is midnight of the next Beijing calendar day.
	at := time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC)
	seedCheckin(t, db, uid, at.Add(-24*time.Hour-time.Second))
	seedCheckin(t, db, uid, at.Add(-time.Second))
	total, streak, err := checkinProgress(ctx, db, uid, at)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Equal(t, 2, streak, "yesterday's streak remains available before today's check-in")
	seedCheckin(t, db, uid, at)
	_, err = db.Exec(`UPDATE qq_bot_rewards SET checkin_counted=false WHERE user_id=$1 AND created_at=$2`, uid, at)
	require.NoError(t, err)
	total, streak, err = checkinProgress(ctx, db, uid, at)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Zero(t, streak, "unqualified attendance immediately ends the streak")
	seedCheckin(t, db, uid, at.AddDate(0, 0, 1))
	total, streak, err = checkinProgress(ctx, db, uid, at.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Equal(t, 3, total)
	require.Equal(t, 1, streak, "the first qualified day after a gap restarts at one")
}

func TestCheckinCountingConfigPreservedAcrossLegacyAndSectionSaves(t *testing.T) {
	ctx := context.Background()
	s := savedBot(t, testDB(t))
	rules := checkinRules("or", CheckinEligibilityCondition{Kind: "usage_count", Target: 2}, CheckinEligibilityCondition{Kind: "recharge_recent", Target: 10, WindowDays: 7})
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{CountingEligibility: rules}))
	saved, err := s.CheckinConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, rules, saved.CountingEligibility)
	for _, raw := range []string{`{"enabled":true}`, `{"enabled":true,"counting_eligibility":null}`} {
		var legacy CheckinConfig
		require.NoError(t, json.Unmarshal([]byte(raw), &legacy))
		require.NoError(t, s.SaveCheckinConfig(ctx, legacy))
		saved, err = s.CheckinConfig(ctx)
		require.NoError(t, err)
		require.Equal(t, rules, saved.CountingEligibility)
	}
	stale := saved
	saved.CountingEligibility = &CheckinEligibilityRules{Operator: "or", Groups: []CheckinEligibilityGroup{}}
	require.NoError(t, s.SaveCheckinConfig(WithCheckinSection(WithConfigVersion(ctx, CheckinSectionVersion(stale, "checkin")), "checkin"), saved))
	require.ErrorIs(t, s.SaveCheckinConfig(WithConfigVersion(ctx, ConfigVersion(stale)), stale), ErrConfigConflict)
	for _, section := range []string{"tasks", "periodic_tasks"} {
		require.NoError(t, s.SaveCheckinConfig(WithCheckinSection(WithConfigVersion(ctx, CheckinSectionVersion(stale, section)), section), stale))
	}
	saved, err = s.CheckinConfig(ctx)
	require.NoError(t, err)
	require.Empty(t, saved.CountingEligibility.Groups)
}
