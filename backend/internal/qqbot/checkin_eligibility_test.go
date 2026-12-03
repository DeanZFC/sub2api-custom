package qqbot

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func checkinRules(operator string, conditions ...CheckinEligibilityCondition) *CheckinEligibilityRules {
	return &CheckinEligibilityRules{Operator: operator, Groups: []CheckinEligibilityGroup{{Operator: operator, Conditions: conditions}}}
}

func TestCheckinEligibilityMixedOperators(t *testing.T) {
	// (Recharge >= 50) OR (API calls >= 100 AND spent >= 5).
	rules := &CheckinEligibilityRules{Operator: "or", Groups: []CheckinEligibilityGroup{
		{Operator: "and", Conditions: []CheckinEligibilityCondition{{Kind: "recharge_total", Target: 50}}},
		{Operator: "and", Conditions: []CheckinEligibilityCondition{{Kind: "usage_count", Target: 100}, {Kind: "usage_amount", Target: 5}}},
	}}
	for _, tc := range []struct {
		recharge, spent string
		calls           int
		want            bool
	}{
		{"0", "0", 0, false}, {"50", "0", 0, true}, {"0", "5", 100, true},
		{"49.99999999", "4.99999999", 100, false}, {"0", "5", 99, false},
	} {
		ok, details := rules.evaluate(checkinEligibilityProgress{lifetime: growthProgress{recharge: decimal.RequireFromString(tc.recharge), spent: decimal.RequireFromString(tc.spent), usage: tc.calls}})
		require.Equal(t, tc.want, ok)
		require.Len(t, details, 2)
		require.Contains(t, details[1], " 且 ")
		require.True(t, strings.HasPrefix(details[1], "（"), "mixed groups must retain parentheses")
	}
	rules.Operator = "and"
	rules.Groups[1].Operator = "or"
	for _, tc := range []struct {
		recharge, spent int64
		calls           int
		want            bool
	}{
		{50, 0, 100, true}, {50, 5, 0, true}, {49, 5, 100, false}, {50, 0, 0, false},
	} {
		ok, _ := rules.evaluate(checkinEligibilityProgress{lifetime: growthProgress{recharge: decimal.NewFromInt(tc.recharge), spent: decimal.NewFromInt(tc.spent), usage: tc.calls}})
		require.Equal(t, tc.want, ok)
	}
	_, details := rules.evaluate(checkinEligibilityProgress{})
	require.Contains(t, details[1], " 或 ")
	require.Contains(t, (CheckinConfig{Eligibility: rules}).describe(), "累计有效充值满 USD 50.00 且 （累计成功 API 调用满 100 次（单次实际计费金额 > USD 0.001） 或 累计消费金额满 USD 5.00）")
}

func TestCheckinEligibilityAllMetricsAndCurrentStreak(t *testing.T) {
	at := time.Date(2026, 12, 2, 8, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	amountDays := []growthAmountDay{}
	for _, offset := range []int{-10, -9, -8, -2, -1} {
		amountDays = append(amountDays, growthAmountDay{Day: at.AddDate(0, 0, offset), Amount: decimal.NewFromInt(5)})
	}
	p := growthProgress{at: at, usage: 100, tokens: decimal.NewFromInt(200), spent: decimal.RequireFromString("4.99999999"), recharge: decimal.NewFromInt(50), amountDays: map[string][]growthAmountDay{"usage": amountDays, "recharge": amountDays}}
	recent := map[int]decimal.Decimal{7: decimal.NewFromInt(10), 30: decimal.NewFromInt(50)}
	for _, tc := range []struct {
		condition CheckinEligibilityCondition
		want      bool
	}{
		{CheckinEligibilityCondition{Kind: "usage_count", Target: 100}, true},
		{CheckinEligibilityCondition{Kind: "usage_tokens", Target: 200}, true},
		{CheckinEligibilityCondition{Kind: "usage_amount", Target: 5}, false},
		{CheckinEligibilityCondition{Kind: "recharge_total", Target: 50}, true},
		{CheckinEligibilityCondition{Kind: "recharge_recent", Target: 11, WindowDays: 7}, false},
		{CheckinEligibilityCondition{Kind: "recharge_recent", Target: 11, WindowDays: 30}, true},
		{CheckinEligibilityCondition{Kind: "usage_amount_days", Target: 5, DailyAmount: 5}, true},
		{CheckinEligibilityCondition{Kind: "recharge_days", Target: 5, DailyAmount: 5.01}, false},
		{CheckinEligibilityCondition{Kind: "usage_amount_streak", Target: 2, DailyAmount: 5}, true},
		{CheckinEligibilityCondition{Kind: "recharge_streak", Target: 3, DailyAmount: 5}, false},
	} {
		rules := checkinRules("and", tc.condition)
		require.NoError(t, validateCheckinEligibility(rules))
		ok, _ := rules.evaluate(checkinEligibilityProgress{lifetime: p, recentRecharge: recent})
		require.Equal(t, tc.want, ok, tc.condition)
	}
	p.at = at.AddDate(0, 0, 1)
	ok, _ := checkinRules("and", CheckinEligibilityCondition{Kind: "usage_amount_streak", Target: 1, DailyAmount: 5}).evaluate(checkinEligibilityProgress{lifetime: p})
	require.False(t, ok, "a full missed day resets the gate even with a historical qualifying streak")
}

func TestCheckinEligibilityValidationAndEmptyRules(t *testing.T) {
	for _, condition := range []CheckinEligibilityCondition{
		{Kind: "other", Target: 1}, {Kind: "usage_count", Target: 0}, {Kind: "usage_count", Target: 1.5}, {Kind: "usage_count", Target: 1000001},
		{Kind: "usage_tokens", Target: 1e15 + 1}, {Kind: "usage_amount", Target: .001}, {Kind: "usage_amount", Target: math.NaN()}, {Kind: "usage_amount", Target: math.Inf(1)},
		{Kind: "recharge_recent", Target: 1}, {Kind: "recharge_recent", Target: 1, WindowDays: 3651},
		{Kind: "recharge_total", Target: 1, WindowDays: 7}, {Kind: "usage_count", Target: 1, DailyAmount: 1},
		{Kind: "usage_amount_days", Target: 1}, {Kind: "recharge_streak", Target: 3651, DailyAmount: 1}, {Kind: "recharge_days", Target: 1, DailyAmount: .001},
	} {
		require.Error(t, validateCheckinEligibility(checkinRules("and", condition)), condition)
	}
	for _, raw := range []string{
		`{"operator":"and"}`, `{"operator":"or","groups":null}`,
		`{"operator":"xor","groups":[]}`, `{"operator":"and","groups":[{"operator":"and","conditions":[]}]}`,
		`{"operator":"and","groups":[{"operator":"xor","conditions":[{"kind":"usage_count","target":1}]}]}`,
	} {
		var rules CheckinEligibilityRules
		require.NoError(t, json.Unmarshal([]byte(raw), &rules))
		require.Error(t, validateCheckinEligibility(&rules))
	}
	rules := checkinRules("and", CheckinEligibilityCondition{Kind: "recharge_recent", Target: .01, WindowDays: 3650})
	require.NoError(t, validateCheckinEligibility(rules))
	rules.Groups[0].Conditions = make([]CheckinEligibilityCondition, maxCheckinEligibilityConditions+1)
	require.Error(t, validateCheckinEligibility(rules))
	rules.Groups = make([]CheckinEligibilityGroup, maxCheckinEligibilityGroups+1)
	require.Error(t, validateCheckinEligibility(rules))
	// Explicitly cleared gates must not resurrect old recharge thresholds or query sources.
	c := CheckinConfig{RechargeRequirement: RechargeRequirement{MinRechargeTotal: 50}, Eligibility: &CheckinEligibilityRules{Operator: "or", Groups: []CheckinEligibilityGroup{}}}
	ok, _, err := c.checkEligibility(context.Background(), nil, 1, time.Now(), false)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "无参与门槛", c.describe())
	c.Eligibility = nil
	require.Equal(t, "累计有效充值满 USD 50.00", c.describe())
}

func TestCheckinCountingRulesDefaultsValidationAndDisplay(t *testing.T) {
	for _, rules := range []*CheckinEligibilityRules{nil, {Operator: "or", Groups: []CheckinEligibilityGroup{}}} {
		c := CheckinConfig{Enabled: true, CountingEligibility: rules, RechargeRequirement: RechargeRequirement{MinRechargeTotal: 50}}
		ok, detail, err := c.checkCountingEligibility(context.Background(), nil, 1, time.Now(), false)
		require.NoError(t, err)
		require.True(t, ok, "counting does not inherit participation thresholds")
		require.Empty(t, detail)
		require.Contains(t, siteCheckinRules(c), "天数计入条件：无限制")
	}
	c := CheckinConfig{Enabled: true, CountingEligibility: checkinRules("and", CheckinEligibilityCondition{Kind: "recharge_total", Target: 50}, CheckinEligibilityCondition{Kind: "usage_count", Target: 10})}
	require.NoError(t, validateCheckin(c))
	text := siteCheckinRules(c)
	require.Contains(t, text, "参与条件：无需充值门槛")
	require.Contains(t, text, "天数计入条件：（累计有效充值满 USD 50.00 且 累计成功 API 调用满 10 次")
	require.Contains(t, text, "未达标仍发奖励")
	require.Contains(t, text, "当天不再补计")
	c.CountingEligibility.Groups[0].Conditions[0].Target = -1
	require.Error(t, validateCheckin(c))
}

func TestCheckinRollingUsageValidationEvaluationAndRules(t *testing.T) {
	p := checkinEligibilityProgress{
		lifetime: growthProgress{usage: 1000, spent: decimal.NewFromInt(100), tokens: decimal.NewFromInt(10000)},
		usage24h: growthProgress{usage: 2, spent: decimal.RequireFromString("1.24999999"), tokens: decimal.NewFromInt(200)},
	}
	for _, tc := range []struct {
		kind   string
		target float64
		want   bool
	}{
		{"usage_count_24h", 2, true}, {"usage_count_24h", 3, false},
		{"usage_amount_24h", 1.24, true}, {"usage_amount_24h", 1.25, false},
		{"usage_tokens_24h", 200, true}, {"usage_tokens_24h", 201, false},
	} {
		rules := checkinRules("and", CheckinEligibilityCondition{Kind: tc.kind, Target: tc.target})
		require.NoError(t, validateCheckinEligibility(rules))
		ok, detail := rules.evaluate(p)
		require.Equal(t, tc.want, ok, tc.kind)
		require.Contains(t, detail[0], "最近 24 小时")
		require.NotContains(t, detail[0], "向前滚动 24 小时")
		if tc.kind == "usage_amount_24h" {
			require.Contains(t, detail[0], "1.24999999/", "display must not round an unmet threshold up")
		}
	}
	for _, condition := range []CheckinEligibilityCondition{
		{Kind: "usage_count_24h", Target: 1.5}, {Kind: "usage_count_24h", Target: 1000001},
		{Kind: "usage_amount_24h", Target: .001}, {Kind: "usage_amount_24h", Target: math.Inf(1)},
		{Kind: "usage_tokens_24h", Target: 1e15 + 1}, {Kind: "usage_tokens_24h", Target: 1.5},
		{Kind: "usage_count_24h", Target: 1, WindowDays: 2}, {Kind: "usage_amount_24h", Target: 1, DailyAmount: 1},
	} {
		require.Error(t, validateCheckinEligibility(checkinRules("and", condition)), condition)
	}
	for _, condition := range []CheckinEligibilityCondition{
		{Kind: "usage_count_24h", Target: 1000000}, {Kind: "usage_amount_24h", Target: .01}, {Kind: "usage_tokens_24h", Target: 1e15},
	} {
		require.NoError(t, validateCheckinEligibility(checkinRules("and", condition)))
	}
	// Lifetime and rolling metrics remain independent when combined with AND/OR.
	rules := checkinRules("and", CheckinEligibilityCondition{Kind: "usage_count", Target: 1000}, CheckinEligibilityCondition{Kind: "usage_count_24h", Target: 3})
	ok, _ := rules.evaluate(p)
	require.False(t, ok)
	rules.Groups[0].Operator = "or"
	ok, _ = rules.evaluate(p)
	require.True(t, ok)
	rules = checkinRules("and", CheckinEligibilityCondition{Kind: "usage_count_24h", Target: 2}, CheckinEligibilityCondition{Kind: "usage_amount_24h", Target: 1.24}, CheckinEligibilityCondition{Kind: "usage_tokens_24h", Target: 200})
	text := siteCheckinRules(CheckinConfig{Enabled: true, Eligibility: rules, CountingEligibility: rules})
	require.Contains(t, text, "参与条件：（最近 24 小时成功 API 调用满 2 次")
	require.Contains(t, text, "天数计入条件：（最近 24 小时成功 API 调用满 2 次")
	require.Contains(t, text, "最近 24 小时消费金额满 USD 1.24")
	require.Contains(t, text, "最近 24 小时消耗 Token满 200")
}
