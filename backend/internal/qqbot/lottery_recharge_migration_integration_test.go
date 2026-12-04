//go:build integration

package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func applyLotteryRetirement(t *testing.T, db *sql.DB) {
	t.Helper()
	raw, err := migrations.FS.ReadFile("381_qq_bot_retire_lottery_recharge.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(raw))
	require.NoError(t, err)
}

func oldLotteryDraw(t *testing.T, db *sql.DB, uid int64, key, snapshot string, recharge float64) int64 {
	t.Helper()
	var id int64
	err := db.QueryRow(`INSERT INTO qq_bot_lottery_draws(request_key,app_id,member_id,group_id,user_id,
 prize_name,amount,config_snapshot,recharge_total,earned,remaining,result_text)
 VALUES($1,'app','member','group',$2,'历史奖',0,$3,$4,8,3,'原抽奖结果') RETURNING id`, key, uid, snapshot, recharge).Scan(&id)
	require.NoError(t, err)
	return id
}

func TestLotteryRetirementUpgradePreservesGrantsHistoryAndGuarantee(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	bot, err := s.Config(ctx)
	require.NoError(t, err)
	// Recreate the pre-upgrade table shape; testDB normally installs all migrations.
	_, err = db.Exec(`ALTER TABLE qq_bot_lottery_draws DROP COLUMN bonus_chances_used`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO qq_bot_lottery_chance_grants(source_key,user_id,chances)
 VALUES('checkin:before',$1,3),('growth:after',$1,2)`, uid)
	require.NoError(t, err)
	oldLotteryDraw(t, db, uid, "app:old-draw", `{"recharge_step":10,"chances_per_step":1}`, 25)
	oldLotteryDraw(t, db, uid, "app:old-2", `{"recharge_step":10,"chances_per_step":1}`, 25)
	oldLotteryDraw(t, db, uid, "app:old-3", `{"recharge_step":10,"chances_per_step":1}`, 25)
	// A refund cannot retrospectively take ordinary grants for the first two draws.
	oldLotteryDraw(t, db, uid, "app:refunded", `{"recharge_step":10,"chances_per_step":1}`, 0)
	oldLotteryDraw(t, db, uid, "app:lower-threshold", `{"recharge_step":5,"chances_per_step":1}`, 25)
	const oldConfig = `{"enabled":true,"title":"历史抽奖","recharge_step":5,"chances_per_step":1,
 "recharge_rule_version":1,"prizes":[{"name":"普通奖","amount":1,"probability_bps":10000}],
 "guarantee_enabled":true,"guarantee_every":3,"guarantee_prizes":[{"name":"保底奖","amount":2,"probability_bps":10000}]}`
	_, err = db.Exec(`INSERT INTO settings(key,value) VALUES($1,$2),($3,$4)`, lotteryConfigKey, oldConfig, checkinConfigKey,
		`{"growth":{"lottery_recharge":{"recharge_step":10,"chances_per_step":1},"tasks":[],"periodic_tasks":[
 {"id":"lottery_recharge","name":"原循环挑战","kind":"usage_count","target":2,"chances":3,"enabled":false},
 {"id":"lottery_recharge_1","live_lottery_recharge":true,"enabled":true}]}}`)
	require.NoError(t, err)
	applyLotteryRetirement(t, db)
	state, err := s.LotteryState(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, int64(5), state.BonusChances)
	require.Equal(t, int64(8), state.Earned)
	require.Equal(t, int64(5), state.Used)
	require.Equal(t, int64(3), state.Remaining)
	require.Equal(t, int64(1), state.DrawsUntilGuarantee)
	var uses []int
	rows, err := db.Query(`SELECT bonus_chances_used FROM qq_bot_lottery_draws ORDER BY id`)
	require.NoError(t, err)
	for rows.Next() {
		var used int
		require.NoError(t, rows.Scan(&used))
		uses = append(uses, used)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, []int{0, 0, 1, 1, 0}, uses)
	var raw string
	require.NoError(t, db.QueryRow(`SELECT value FROM settings WHERE key=$1`, lotteryConfigKey).Scan(&raw))
	require.NotContains(t, raw, "recharge")
	require.NotContains(t, raw, "chances_per_step")
	checkin, err := s.CheckinConfig(ctx)
	require.NoError(t, err)
	require.Len(t, checkin.Growth.PeriodicTasks, 1)
	require.Equal(t, "lottery_recharge", checkin.Growth.PeriodicTasks[0].ID)
	// Replaying an old message preserves its response and cannot re-award anything.
	reply, err := s.drawLottery(ctx, bot, Job{ID: "old-draw", MemberID: "member", GroupID: "group"})
	require.NoError(t, err)
	require.Equal(t, "原抽奖结果", reply)
	reply, err = s.drawLottery(ctx, bot, Job{ID: "new-draw", MemberID: "member", GroupID: "group"})
	require.NoError(t, err)
	require.Contains(t, reply, "触发保底")
	require.Contains(t, reply, "剩余抽奖：2 次")
	state, err = s.LotteryState(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, int64(6), state.Used)
	require.Equal(t, int64(2), state.Remaining)
	// Rerunning the migration never reattributes post-upgrade draws or changes snapshots.
	applyLotteryRetirement(t, db)
	again, err := s.LotteryState(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, state, again)
	var snapshot string
	var consumed int
	require.NoError(t, db.QueryRow(`SELECT config_snapshot::text,bonus_chances_used FROM qq_bot_lottery_draws WHERE request_key='app:new-draw'`).Scan(&snapshot, &consumed))
	require.Equal(t, 1, consumed)
	require.NotContains(t, snapshot, "recharge")
	require.NoError(t, db.QueryRow(`SELECT config_snapshot::text FROM qq_bot_lottery_draws WHERE request_key='app:old-draw'`).Scan(&snapshot))
	require.Contains(t, snapshot, "recharge_step")
}

func TestLotteryRetirementHistoricalAttributionBoundaries(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(`ALTER TABLE qq_bot_lottery_draws DROP COLUMN bonus_chances_used`)
	require.NoError(t, err)
	type historical struct {
		snapshot string
		total    float64
		used     int
	}
	cases := []struct {
		name  string
		draws []historical
	}{
		{"missing-disabled-malformed", []historical{
			{`{}`, 100, 1}, {`null`, 100, 1}, {`{"recharge_step":0,"chances_per_step":0}`, 100, 1},
			{`{"recharge_step":"10","chances_per_step":1}`, 100, 1}, {`{"recharge_step":10,"chances_per_step":null}`, 100, 1},
			{`{"recharge_step":-10,"chances_per_step":1}`, 100, 1}, {`{"recharge_step":10,"chances_per_step":1.5}`, 100, 1},
		}},
		{"bonus-before-recharge", []historical{
			{`{}`, 0, 1}, {`{"recharge_step":10,"chances_per_step":1}`, 10, 0},
			{`{"recharge_step":10,"chances_per_step":1}`, 10, 1},
		}},
		{"multiple-chances-refunds-rule-change", []historical{
			{`{"recharge_step":10,"chances_per_step":2,"awarded_chances":3}`, 10, 0},
			{`{"recharge_step":10,"chances_per_step":2,"awarded_chances":2}`, 10, 0},
			{`{"recharge_step":20,"chances_per_step":2}`, 10, 1},
			{`{"recharge_step":10,"chances_per_step":2}`, 0, 1},
			{`{"recharge_step":5,"chances_per_step":2}`, 10, 0},
			{`{"recharge_step":5,"chances_per_step":2}`, 10, 0},
			{`{"recharge_step":5,"chances_per_step":2}`, 10, 1},
		}},
	}
	want := map[int64]int{}
	for _, tc := range cases {
		uid := user(t, db)
		for i, d := range tc.draws {
			id := oldLotteryDraw(t, db, uid, fmt.Sprintf("%s:%d", tc.name, i), d.snapshot, d.total)
			want[id] = d.used
		}
	}
	applyLotteryRetirement(t, db)
	for id, expected := range want {
		var used int
		require.NoError(t, db.QueryRow(`SELECT bonus_chances_used FROM qq_bot_lottery_draws WHERE id=$1`, id).Scan(&used))
		require.Equal(t, expected, used, "draw %d", id)
	}
	uid := user(t, db)
	id := oldLotteryDraw(t, db, uid, "after-upgrade-with-stale-client", `{"recharge_step":1,"chances_per_step":1000}`, 1000)
	applyLotteryRetirement(t, db)
	var used int
	require.NoError(t, db.QueryRow(`SELECT bonus_chances_used FROM qq_bot_lottery_draws WHERE id=$1`, id).Scan(&used))
	require.Equal(t, 1, used)
}

func TestLotteryRetiredConfigCannotRestoreChancesOrExecuteGrowth(t *testing.T) {
	ctx := context.Background()
	s, db, bot, uid, lottery := lotteryFixture(t, 0)
	insightsUsageTable(t, db)
	_, err := db.Exec(`INSERT INTO payment_orders(user_id,amount) VALUES($1,1000)`, uid)
	require.NoError(t, err)
	// Simulate old admin clients writing both superseded forms after the migration.
	raw, err := json.Marshal(lottery)
	require.NoError(t, err)
	var old map[string]any
	require.NoError(t, json.Unmarshal(raw, &old))
	old["recharge_step"], old["chances_per_step"] = 1, 1000
	raw, err = json.Marshal(old)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE settings SET value=$2 WHERE key=$1`, lotteryConfigKey, string(raw))
	require.NoError(t, err)
	const staleGrowth = `{"growth":{"lottery_recharge":{"recharge_step":1,"chances_per_step":1000},
 "tasks":[{"id":"lottery_recharge","name":"普通绑定奖励","kind":"binding","target":1,"chances":2,"enabled":true},
 {"id":"old_once","live_lottery_recharge":true,"kind":"binding","target":1,"chances":1000,"enabled":true}],
 "periodic_tasks":[{"id":"old_live","live_lottery_recharge":true,"kind":"recharge_total","target":1,"chances":1000,"enabled":true}]}}`
	_, err = db.Exec(`INSERT INTO settings(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value`, checkinConfigKey, staleGrowth)
	require.NoError(t, err)
	state, err := s.LotteryState(ctx, uid)
	require.NoError(t, err)
	require.Zero(t, state.Remaining)
	reply, err := s.growthTasks(ctx, bot, Job{MemberID: "member", GroupID: "group"})
	require.NoError(t, err)
	require.Contains(t, reply, "普通绑定奖励")
	state, err = s.LotteryState(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, int64(2), state.Remaining)
	checkin, err := s.CheckinConfig(ctx)
	require.NoError(t, err)
	require.NoError(t, s.SaveCheckinConfig(ctx, checkin))
	cfg, err := s.LotteryConfig(ctx)
	require.NoError(t, err)
	require.NoError(t, s.SaveLotteryConfig(ctx, cfg))
	for _, key := range []string{checkinConfigKey, lotteryConfigKey} {
		var saved string
		require.NoError(t, db.QueryRow(`SELECT value FROM settings WHERE key=$1`, key).Scan(&saved))
		require.NotContains(t, saved, "live_lottery_recharge")
		require.NotContains(t, saved, "recharge_step")
		require.NotContains(t, saved, "chances_per_step")
	}
}
