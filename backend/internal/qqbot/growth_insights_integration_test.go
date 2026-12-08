//go:build integration

package qqbot

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func insightsUsageTable(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`CREATE TABLE usage_logs(user_id BIGINT,model TEXT,input_tokens BIGINT DEFAULT 0,output_tokens BIGINT DEFAULT 0,cache_creation_tokens BIGINT DEFAULT 0,cache_read_tokens BIGINT DEFAULT 0,
 total_cost NUMERIC(20,10) DEFAULT 0,duration_ms INTEGER,request_type SMALLINT,stream BOOLEAN DEFAULT FALSE,
 openai_ws_mode BOOLEAN DEFAULT FALSE,api_key_id BIGINT,quality_usage JSONB,image_input_tokens INTEGER,actual_cost NUMERIC(20,10) DEFAULT 0,billing_type SMALLINT DEFAULT 0,created_at TIMESTAMPTZ NOT NULL)`)
	require.NoError(t, err)
}

func seedCheckin(t *testing.T, db *sql.DB, uid int64, at time.Time) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO qq_bot_rewards(reward_key,app_id,group_id,member_id,user_id,kind,amount,created_at) VALUES($1,'app','group','member',$2,'checkin',0,$3)`, fmt.Sprintf("checkin:%d:%s", uid, day(at)), uid, at)
	require.NoError(t, err)
}

func TestGrowthAutomaticGrantsRebindingAndProgress(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	insightsUsageTable(t, db)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	seedGrowthConfigAt(t, db, CheckinConfig{Enabled: true, StreakChances: 2, Growth: GrowthConfig{BindingChances: 2, FirstUsageChances: 3, Checkin30Chances: 4}}, time.Now().AddDate(0, 0, -31))
	j := Job{GroupID: "group", MemberID: "member"}
	text, err := s.growthTasks(ctx, c, j)
	require.NoError(t, err)
	require.Contains(t, text, "已自动发放")
	require.NotContains(t, text, "累计签到")
	require.NotContains(t, text, "连签")
	loaded, err := s.CheckinConfig(ctx)
	require.NoError(t, err)
	require.Len(t, loaded.Milestones, 1)
	require.Equal(t, "checkin_30", loaded.Milestones[0].ID)
	require.Equal(t, 30, loaded.Milestones[0].Days)
	text, err = s.growthTasks(ctx, c, j)
	require.NoError(t, err)
	require.Contains(t, text, "0/1 次")
	var won, failed atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bot := New(db, testEncryptor{}, true, nil)
			_, grants, err := bot.processGrowthTasks(ctx, c, j, time.Now(), true)
			if err != nil {
				failed.Add(1)
			}
			if grants > 0 {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	require.Zero(t, failed.Load())
	require.Zero(t, won.Load(), "query already granted the binding task")
	_, err = db.Exec(`UPDATE qq_bot_bindings SET member_id='rebound' WHERE user_id=$1`, uid)
	require.NoError(t, err)
	j.MemberID = "rebound"
	j.GroupID = "other-group"
	text, err = s.growthTasks(ctx, c, j)
	require.NoError(t, err)
	require.Contains(t, text, "已发放")
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES($1,'test',0.01,NOW())`, uid)
	require.NoError(t, err)
	text, err = s.growthTasks(ctx, c, j)
	require.NoError(t, err)
	require.Contains(t, text, "3 次")
	for i := 1; i <= 30; i++ {
		seedCheckin(t, db, uid, time.Now().AddDate(0, 0, -i))
	}
	text, err = s.growthTasks(ctx, c, j)
	require.NoError(t, err)
	require.NotContains(t, text, "累计签到")
	var total int
	require.NoError(t, db.QueryRow(`SELECT SUM(chances) FROM qq_bot_lottery_chance_grants WHERE user_id=$1`, uid).Scan(&total))
	require.Equal(t, 9, total)
	_, err = db.Exec(`UPDATE users SET status='disabled' WHERE id=$1`, uid)
	require.NoError(t, err)
	text, err = s.growthTasks(ctx, c, j)
	require.NoError(t, err)
	require.Equal(t, bindFirst, text)
}

func TestGrowthStreakAtomicBonusAndGap(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	require.NoError(t, s.SaveCheckinConfig(ctx, CheckinConfig{Enabled: true, MinAmount: .5, MaxAmount: .5, StreakChances: 2}))
	for i := 1; i < 7; i++ {
		seedCheckin(t, db, uid, time.Now().AddDate(0, 0, -i))
	}
	_, err = db.Exec(`ALTER TABLE qq_bot_lottery_chance_grants ADD CONSTRAINT reject_bonus CHECK(chances<>2)`)
	require.NoError(t, err)
	j := Job{GroupID: "group", MemberID: "member"}
	_, err = s.reward(ctx, c, j, "checkin")
	require.Error(t, err)
	var balance float64
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=$1`, uid).Scan(&balance))
	require.Zero(t, balance)
	_, err = db.Exec(`ALTER TABLE qq_bot_lottery_chance_grants DROP CONSTRAINT reject_bonus`)
	require.NoError(t, err)
	text, err := s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "连签 7 天")
	require.Contains(t, text, "连签奖励：2 次")
	text, err = s.reward(ctx, c, j, "checkin")
	require.NoError(t, err)
	require.Contains(t, text, "今日已签到")
	var grants int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM qq_bot_lottery_chance_grants`).Scan(&grants))
	require.Equal(t, 1, grants)
	_, streak, err := checkinProgress(ctx, db, uid, time.Now().AddDate(0, 0, 2))
	require.NoError(t, err)
	require.Zero(t, streak)
	_, err = db.Exec(`DELETE FROM qq_bot_rewards WHERE user_id=$1 AND (created_at AT TIME ZONE 'Asia/Shanghai')::date=$2::date`, uid, day(time.Now().AddDate(0, 0, -2)))
	require.NoError(t, err)
	total, streak, err := checkinProgress(ctx, db, uid, time.Now())
	require.NoError(t, err)
	require.Equal(t, 6, total)
	require.Equal(t, 2, streak)
}

func TestTodayUsageBeijingBoundaryAndAccountIsolation(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	uid := user(t, db)
	other := user(t, db)
	bind(t, db, uid, "member")
	insightsUsageTable(t, db)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	at := time.Date(2026, 10, 21, 0, 5, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	_, err = db.Exec(`INSERT INTO usage_logs(user_id,model,input_tokens,actual_cost,billing_type,created_at) VALUES
 ($1,'wallet-model',10,1.25,0,$3::timestamptz-INTERVAL '4 minutes'),
 ($1,'plan-model',20,2.5,1,$3::timestamptz-INTERVAL '3 minutes'),
 ($1,'yesterday',99,999,0,$3::timestamptz-INTERVAL '6 minutes'),
 ($1,'future',99,999,0,$3::timestamptz+INTERVAL '1 minute'),
 ($2,'someone-else',99,999,0,$3)`, uid, other, at)
	require.NoError(t, err)
	report, err := s.todayUsage(ctx, c, Job{MemberID: "member"}, at)
	require.NoError(t, err)
	require.EqualValues(t, 2, report.Records)
	require.EqualValues(t, 2, report.Qualified)
	require.EqualValues(t, 30, report.TotalTokens())
	require.InDelta(t, 3.75, report.Cost, 1e-9)
	require.InDelta(t, 1.25, report.Wallet, 1e-9)
	require.InDelta(t, 2.5, report.Subscription, 1e-9)
	require.Equal(t, []todayUsageModel{{Name: "plan-model", Requests: 1, Cost: 2.5}, {Name: "wallet-model", Requests: 1, Cost: 1.25}}, report.Models)
	require.Nil(t, report.CacheHitRate)
	require.Nil(t, report.AverageMS)
	_, err = db.Exec(`UPDATE usage_logs SET stream=true,api_key_id=1,image_input_tokens=5,cache_read_tokens=15,cache_creation_tokens=10,total_cost=5,duration_ms=1250 WHERE user_id=$1 AND model='wallet-model'`, uid)
	require.NoError(t, err)
	report, err = s.todayUsage(ctx, c, Job{MemberID: "member"}, at)
	require.NoError(t, err)
	require.EqualValues(t, 55, report.TotalTokens())
	require.InDelta(t, 0.5, *report.CacheHitRate, 1e-9)
	require.InDelta(t, 1250, *report.AverageMS, 1e-9)
	require.InDelta(t, 5, report.StandardCost, 1e-9)
	_, err = s.todayUsage(ctx, c, Job{MemberID: "unbound"}, at)
	require.ErrorIs(t, err, sql.ErrNoRows)
}

type modelPriceFunc func(context.Context, string, int64, time.Time) ([]string, error)

func (f modelPriceFunc) ModelPrice(ctx context.Context, model string, uid int64, at time.Time) ([]string, error) {
	return f(ctx, model, uid, at)
}

func TestModelPriceCommandAllGroupsAndBoundIdentity(t *testing.T) {
	db := testDB(t)
	s, replies := helpTestSender(t)
	s.db = db
	uid := user(t, db)
	bind(t, db, uid, "member")
	c := DefaultConfig()
	c.AppID = "app"
	var received int64
	s.SetModelPriceProvider(modelPriceFunc(func(_ context.Context, model string, id int64, _ time.Time) ([]string, error) {
		require.Equal(t, "gpt-5", model)
		received = id
		return []string{"group1", "group2", "group3", "group4", "group5", "group6"}, nil
	}))
	j := Job{GroupID: "group", MemberID: "member", MessageID: "message", CreatedAt: time.Now()}
	require.NoError(t, s.sendModelPrice(context.Background(), c, j, "gpt-5"))
	require.Equal(t, uid, received)
	require.Len(t, *replies, 1)
	require.Contains(t, (*replies)[0].text(), "group1\n\ngroup2\n\ngroup3\n\ngroup4\n\ngroup5\n\ngroup6")
	require.NotContains(t, (*replies)[0].text(), "页")
	j.MemberID = "unbound"
	require.NoError(t, s.sendModelPrice(context.Background(), c, j, "gpt-5"))
	require.Zero(t, received)
	require.NoError(t, s.sendModelPrice(context.Background(), c, j, "gpt-5 2"))
	require.Contains(t, (*replies)[2].text(), "用法：价格 模型名")
	require.NotContains(t, (*replies)[2].text(), "页")
}
