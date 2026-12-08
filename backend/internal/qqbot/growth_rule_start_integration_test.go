//go:build integration

package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// Install a saved configuration as it would have existed at a simulated time.
func seedGrowthConfigAt(t *testing.T, db *sql.DB, cfg CheckinConfig, at time.Time) {
	t.Helper()
	cfg.GrowthHistoryCutoff = &at
	seedStoredGrowthConfig(t, db, cfg)
}

func seedStoredGrowthConfig(t *testing.T, db *sql.DB, cfg CheckinConfig) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO settings(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value`, checkinConfigKey, string(raw))
	require.NoError(t, err)
}

func TestGrowthRulesExcludeHistoryOnUpgradeAndRecreation(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	insightsUsageTable(t, db)
	bot, err := s.Config(ctx)
	require.NoError(t, err)
	job := Job{MemberID: "member", GroupID: "group"}
	activity := func(at time.Time) {
		t.Helper()
		_, err := db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES($1,'api',10,$2)`, uid, at)
		require.NoError(t, err)
		seedCheckin(t, db, uid, at)
	}
	config := func(suffix string) CheckinConfig {
		c := CheckinConfig{Enabled: true, Growth: GrowthConfig{Tasks: []GrowthTask{{ID: "bind" + suffix, Name: "Binding", Kind: "binding", Target: 1, Enabled: true, Chances: 1}}}}
		for _, period := range []string{"once", "daily", "weekly"} {
			c.Growth.Tasks = append(c.Growth.Tasks, GrowthTask{ID: period + suffix, Name: period, Kind: "usage_count", Period: period, Target: 1, Enabled: true, Chances: 1})
		}
		for _, m := range []CheckinMilestone{
			{ID: "once_day", Kind: "checkin_total"}, {ID: "repeat_day", Kind: "checkin_total", Repeat: true}, {ID: "streak", Kind: "checkin_streak"},
		} {
			m.ID += suffix
			m.Name, m.Days, m.Enabled, m.Reward = m.ID, 1, true, GrowthReward{Type: "chances", Quantity: 1}
			c.Milestones = append(c.Milestones, m)
		}
		return c
	}
	settle := func(at time.Time, want int) {
		t.Helper()
		_, n, err := s.processGrowthTasks(ctx, bot, job, at, true)
		require.NoError(t, err)
		require.Equal(t, want, n)
	}
	activity(time.Now().AddDate(0, 0, -1))
	seedStoredGrowthConfig(t, db, config(""))
	raw, err := migrations.FS.ReadFile("382_qq_bot_periodic_growth_window.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(raw))
	require.NoError(t, err)
	settle(time.Now(), 0)
	cfg := config("")
	for i := range cfg.Growth.Tasks {
		cfg.Growth.Tasks[i].Name += " renamed"
	}
	require.NoError(t, s.SaveCheckinConfig(ctx, cfg))
	settle(time.Now(), 0)
	activity(time.Now())
	settle(time.Now(), 6)
	settle(time.Now(), 0)
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{Enabled: true, Growth: GrowthConfig{Tasks: []GrowthTask{}}, Milestones: []CheckinMilestone{}}))
	require.NoError(t, s.SaveCheckinConfig(ctx, config("_new")))
	settle(time.Now(), 0)
	preview, err := s.PreviewActivities(ctx, uid)
	require.NoError(t, err)
	for _, p := range append(preview.Tasks, preview.CheckinMilestones...) {
		require.False(t, p.Eligible, p.ID)
	}
	tomorrow := time.Now().AddDate(0, 0, 1)
	activity(tomorrow)
	settle(tomorrow.Add(time.Second), 6)
}
