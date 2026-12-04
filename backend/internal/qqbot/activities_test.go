package qqbot

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestCheckinValidationAndRandomPrecision(t *testing.T) {
	for _, c := range []CheckinConfig{
		{MinAmount: -1, MaxAmount: 1}, {MinAmount: 2, MaxAmount: 1}, {MaxAmount: 1001},
		{MaxAmount: math.NaN()}, {MaxAmount: math.Inf(1)}, {MaxAmount: .000000001},
	} {
		require.Error(t, validateCheckin(c))
	}
	for _, c := range []CheckinConfig{
		{MinAmount: 0, MaxAmount: 0}, {MinAmount: .12345678, MaxAmount: .12345678},
		{MinAmount: .00000001, MaxAmount: .00000002}, {MinAmount: 999, MaxAmount: 1000},
	} {
		for range 100 {
			amount, err := randomCheckinAmount(c)
			require.NoError(t, err)
			require.GreaterOrEqual(t, amount, c.MinAmount)
			require.LessOrEqual(t, amount, c.MaxAmount)
			require.InDelta(t, math.Round(amount*1e8), amount*1e8, .001)
		}
	}
}

func TestLotteryGuaranteeValidationAndLegacyConfig(t *testing.T) {
	legacy := defaultLotteryConfig()
	require.NoError(t, json.Unmarshal([]byte(`{"enabled":true,"title":"legacy","recharge_step":10,"chances_per_step":1,"prizes":[{"name":"win","amount":1,"probability_bps":10000}]}`), &legacy))
	require.NoError(t, validateLottery(legacy))
	require.False(t, legacy.GuaranteeEnabled)
	require.Zero(t, legacy.drawsUntilGuarantee(9))

	for name, mutate := range map[string]func(*LotteryConfig){
		"zero interval":           func(c *LotteryConfig) { c.GuaranteeEvery = 0 },
		"negative interval":       func(c *LotteryConfig) { c.GuaranteeEvery = -1 },
		"large interval":          func(c *LotteryConfig) { c.GuaranteeEvery = 1000001 },
		"empty pool":              func(c *LotteryConfig) { c.GuaranteePrizes = nil },
		"large pool":              func(c *LotteryConfig) { c.GuaranteePrizes = make([]LotteryPrize, 21) },
		"empty name":              func(c *LotteryConfig) { c.GuaranteePrizes[0].Name = " " },
		"zero reward":             func(c *LotteryConfig) { c.GuaranteePrizes[0].Amount = 0 },
		"negative reward":         func(c *LotteryConfig) { c.GuaranteePrizes[0].Amount = -1 },
		"large reward":            func(c *LotteryConfig) { c.GuaranteePrizes[0].Amount = 1001 },
		"invalid precision":       func(c *LotteryConfig) { c.GuaranteePrizes[0].Amount = .000000001 },
		"nan reward":              func(c *LotteryConfig) { c.GuaranteePrizes[0].Amount = math.NaN() },
		"infinite reward":         func(c *LotteryConfig) { c.GuaranteePrizes[0].Amount = math.Inf(1) },
		"zero probability":        func(c *LotteryConfig) { c.GuaranteePrizes[0].ProbabilityBPS = 0 },
		"wrong probability total": func(c *LotteryConfig) { c.GuaranteePrizes[0].ProbabilityBPS = 9999 },
	} {
		t.Run(name, func(t *testing.T) {
			c := defaultLotteryConfig()
			c.GuaranteeEnabled = true
			mutate(&c)
			require.Error(t, validateLottery(c))
		})
	}
	for _, interval := range []int64{1, 1000000} {
		c := defaultLotteryConfig()
		c.GuaranteeEnabled, c.GuaranteeEvery = true, interval
		require.NoError(t, validateLottery(c))
	}
}

func TestLotteryGuaranteeProgressAndIndependentDistribution(t *testing.T) {
	c := defaultLotteryConfig()
	c.GuaranteeEnabled, c.GuaranteeEvery = true, 3
	c.GuaranteePrizes = []LotteryPrize{
		{Name: "small guarantee", Amount: .00000001, ProbabilityBPS: 1234},
		{Name: "large guarantee", Amount: 1000, ProbabilityBPS: 8766},
	}
	require.NoError(t, validateLottery(c))
	for used, want := range []int64{3, 2, 1, 3, 2, 1, 3} {
		require.Equal(t, want, c.drawsUntilGuarantee(int64(used)))
	}
	counts := map[string]int{}
	for roll := range int64(10000) {
		counts[lotteryPrizeAt(c.GuaranteePrizes, roll).Name]++
	}
	require.Equal(t, map[string]int{"small guarantee": 1234, "large guarantee": 8766}, counts)
	c.GuaranteeEnabled = false
	require.Zero(t, c.drawsUntilGuarantee(2))
}
func TestLotteryProbabilityDistributionAndValidation(t *testing.T) {
	c := defaultLotteryConfig()
	require.NoError(t, validateLottery(c))
	counts := map[string]int{}
	for i := range int64(10000) {
		counts[lotteryPrizeAt(c.Prizes, i).Name]++
	}
	require.Equal(t, 1000, counts[c.Prizes[0].Name])
	require.Equal(t, 9000, counts[c.Prizes[1].Name])
	for _, mutate := range []func(*LotteryConfig){
		func(c *LotteryConfig) { c.Title = " " },
		func(c *LotteryConfig) { c.Prizes = nil }, func(c *LotteryConfig) { c.Prizes[0].Amount = -1 },
		func(c *LotteryConfig) { c.Prizes[0].ProbabilityBPS = 0 }, func(c *LotteryConfig) { c.Prizes[0].ProbabilityBPS = 1001 },
	} {
		c := defaultLotteryConfig()
		mutate(&c)
		require.Error(t, validateLottery(c))
	}
}

func TestLotteryIgnoresRetiredRechargeFields(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery("SELECT value FROM settings").WithArgs(lotteryConfigKey).
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(
			`{"enabled":true,"title":"抽奖","recharge_rule_version":1,"recharge_step":50,"chances_per_step":2,"prizes":[{"name":"win","amount":1,"probability_bps":10000}]}`))
	cfg, err := (&Service{db: db}).LotteryConfig(context.Background())
	require.NoError(t, err)
	require.NoError(t, validateLottery(cfg))
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "recharge")
	require.NotContains(t, string(raw), "chances_per_step")
	// A lottery read no longer depends on checkin/growth configuration.
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGrowthDiscardsRetiredLiveTasksOnReadAndWrite(t *testing.T) {
	var cfg CheckinConfig
	require.NoError(t, json.Unmarshal([]byte(`{"growth":{
		"lottery_recharge":{"recharge_step":10,"chances_per_step":1},
		"tasks":[{"id":"legacy_once","live_lottery_recharge":true}],
		"periodic_tasks":[
			{"id":"retired","live_lottery_recharge":true,"enabled":true},
			{"id":"disabled_retired","live_lottery_recharge":true,"enabled":false},
			{"id":"lottery_recharge","name":"正常任务","kind":"usage_count","target":2,"chances":1,"enabled":true}
		]}}`), &cfg))
	require.Empty(t, cfg.Growth.Tasks)
	require.Len(t, cfg.Growth.PeriodicTasks, 1)
	require.Equal(t, "lottery_recharge", cfg.Growth.PeriodicTasks[0].ID)
	require.NoError(t, validateGrowth(cfg))
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "live_lottery_recharge")
	require.NotContains(t, string(raw), "recharge_step")
	var retired GrowthTask
	require.NoError(t, json.Unmarshal([]byte(`{"id":"old","name":"旧规则","kind":"recharge_total","target":10,"chances":1,"enabled":true,"live_lottery_recharge":true}`), &retired))
	require.Error(t, validateGrowth(CheckinConfig{Growth: GrowthConfig{PeriodicTasks: []GrowthTask{retired}}}))
	text, grants, changed, err := settlePeriodicGrowth(context.Background(), nil, Config{}, Job{}, 1,
		[]GrowthTask{retired}, growthProgress{}, time.Now())
	require.NoError(t, err)
	require.Empty(t, text)
	require.Zero(t, grants)
	require.False(t, changed)
	out := activityTemplate(ActivityBundle{Checkin: CheckinConfig{Growth: GrowthConfig{PeriodicTasks: []GrowthTask{retired}}}, Lottery: defaultLotteryConfig()}, "active")
	require.Empty(t, out.Checkin.Growth.PeriodicTasks)
	raw, err = json.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "live_lottery_recharge")
	require.NotContains(t, string(raw), "chances_per_step")
}

func TestRetiredGrowthTasksKeepSectionVersionStable(t *testing.T) {
	var cfg CheckinConfig
	require.NoError(t, json.Unmarshal([]byte(`{"growth":{"tasks":[{"live_lottery_recharge":true}],"periodic_tasks":[{"live_lottery_recharge":true}]}}`), &cfg))
	require.NotNil(t, cfg.Growth.Tasks)
	require.Nil(t, cfg.Growth.PeriodicTasks)
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	var restored CheckinConfig
	require.NoError(t, json.Unmarshal(raw, &restored))
	for _, section := range []string{"tasks", "periodic_tasks"} {
		require.Equal(t, CheckinSectionVersion(cfg, section), CheckinSectionVersion(restored, section))
	}
}
