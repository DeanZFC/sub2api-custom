package qqbot

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const (
	maxCheckinEligibilityGroups     = 8
	maxCheckinEligibilityConditions = 32
)

// Two levels allow mixed AND/OR expressions without ambiguous precedence.
// Nil rules use the legacy recharge gate; explicit empty groups allow everyone.
type CheckinEligibilityRules struct {
	Operator string                    `json:"operator"`
	Groups   []CheckinEligibilityGroup `json:"groups"`
}

type CheckinEligibilityGroup struct {
	Operator   string                        `json:"operator"`
	Conditions []CheckinEligibilityCondition `json:"conditions"`
}

type CheckinEligibilityCondition struct {
	Kind        string  `json:"kind"`
	Target      float64 `json:"target"`
	DailyAmount float64 `json:"daily_amount,omitempty"`
	WindowDays  int     `json:"window_days,omitempty"`
}

// Rolling usage has the same targets and billing semantics as lifetime usage.
func checkinUsageBaseKind(kind string) string {
	switch kind {
	case "usage_count_24h":
		return "usage_count"
	case "usage_amount_24h":
		return "usage_amount"
	case "usage_tokens_24h":
		return "usage_tokens"
	default:
		return kind
	}
}

type checkinEligibilityProgress struct {
	lifetime       growthProgress
	usage24h       growthProgress
	recentRecharge map[int]decimal.Decimal
}

func validCheckinOperator(operator string) bool { return operator == "and" || operator == "or" }

func validateCheckinEligibility(r *CheckinEligibilityRules) error {
	if r == nil {
		return nil
	}
	if !validCheckinOperator(r.Operator) || r.Groups == nil || len(r.Groups) > maxCheckinEligibilityGroups {
		return errors.New("签到条件组须选择且/或关系，最多 8 组")
	}
	count := 0
	for _, group := range r.Groups {
		if !validCheckinOperator(group.Operator) || len(group.Conditions) == 0 {
			return errors.New("签到条件组须选择且/或关系，每组至少一个条件；不限制时请删除全部条件组")
		}
		count += len(group.Conditions)
		if count > maxCheckinEligibilityConditions {
			return errors.New("签到条件总计最多 32 项")
		}
		for _, condition := range group.Conditions {
			if math.IsNaN(condition.Target) || math.IsInf(condition.Target, 0) || condition.Target <= 0 {
				return errors.New("签到条件目标须为有效正数")
			}
			baseKind := checkinUsageBaseKind(condition.Kind)
			switch baseKind {
			case "usage_amount", "recharge_total", "recharge_recent":
				if !validRechargeThreshold(condition.Target) {
					return errors.New("签到金额目标须为 0.01～1000000000 USD，最多两位小数")
				}
			case "usage_count", "usage_tokens", "usage_amount_days", "usage_amount_streak", "recharge_days", "recharge_streak":
				limit := float64(3650)
				if baseKind == "usage_count" {
					limit = 1000000
				}
				if baseKind == "usage_tokens" {
					limit = 1e15
				}
				if math.Trunc(condition.Target) != condition.Target || condition.Target > limit {
					return errors.New("签到次数、Token 和天数目标须为范围内的正整数")
				}
			default:
				return errors.New("不支持的签到条件类型")
			}
			if isGrowthAmountDayKind(condition.Kind) {
				if condition.DailyAmount <= 0 || !validRechargeThreshold(condition.DailyAmount) {
					return errors.New("每日达标金额须为 0.01～1000000000 USD，最多两位小数")
				}
			} else if condition.DailyAmount != 0 {
				return errors.New("仅金额达标天数条件可设置每日金额")
			}
			if condition.Kind == "recharge_recent" {
				if condition.WindowDays < 1 || condition.WindowDays > maxRechargeWindowDays {
					return errors.New("近期充值统计天数须为 1～3650 的整数")
				}
			} else if condition.WindowDays != 0 {
				return errors.New("仅近期充值条件可设置统计天数")
			}
		}
	}
	return nil
}

func checkinConditionLabel(c CheckinEligibilityCondition) string {
	switch c.Kind {
	case "usage_count_24h":
		return "最近 24 小时成功 API 调用"
	case "usage_amount_24h":
		return "最近 24 小时消费金额"
	case "usage_tokens_24h":
		return "最近 24 小时消耗 Token"
	case "usage_amount":
		return "累计消费金额"
	case "usage_tokens":
		return "累计消耗 Token"
	case "usage_count":
		return "累计成功 API 调用"
	case "recharge_total":
		return "累计有效充值"
	case "recharge_recent":
		return fmt.Sprintf("近 %d 天有效充值", c.WindowDays)
	case "usage_amount_days":
		return "累计消费达标天数"
	case "usage_amount_streak":
		return "当前连续消费达标天数"
	case "recharge_days":
		return "累计有效充值达标天数"
	case "recharge_streak":
		return "当前连续有效充值达标天数"
	default:
		return c.Kind
	}
}

func (c CheckinEligibilityCondition) describe() string {
	label := checkinConditionLabel(c)
	baseKind := checkinUsageBaseKind(c.Kind)
	suffix := ""
	if baseKind != c.Kind {
		suffix = "（从检查时刻向前滚动 24 小时）"
	}
	if isGrowthAmountDayKind(c.Kind) {
		return fmt.Sprintf("%s满 %.0f 天（每日满 %s）", label, c.Target, money(c.DailyAmount))
	}
	if baseKind == "usage_amount" || c.Kind == "recharge_total" || c.Kind == "recharge_recent" {
		return label + "满 " + money(c.Target) + suffix
	}
	if baseKind == "usage_count" {
		return fmt.Sprintf("%s满 %.0f 次（%s）", label, c.Target, qualifyingUsageDescription) + suffix
	}
	unit := " 次"
	if baseKind == "usage_tokens" {
		unit = ""
	}
	return fmt.Sprintf("%s满 %.0f%s", label, c.Target, unit) + suffix
}

func checkinJoin(operator string) string {
	if operator == "and" {
		return " 且 "
	}
	return " 或 "
}

func (c CheckinConfig) describe() string {
	if c.Eligibility == nil {
		return c.RechargeRequirement.describe()
	}
	return c.Eligibility.describe("无参与门槛")
}

func (r *CheckinEligibilityRules) describe(unrestricted string) string {
	if r == nil || len(r.Groups) == 0 {
		return unrestricted
	}
	groups := make([]string, 0, len(r.Groups))
	for _, group := range r.Groups {
		conditions := make([]string, 0, len(group.Conditions))
		for _, condition := range group.Conditions {
			conditions = append(conditions, condition.describe())
		}
		text := strings.Join(conditions, checkinJoin(group.Operator))
		if len(conditions) > 1 {
			text = "（" + text + "）"
		}
		groups = append(groups, text)
	}
	return strings.Join(groups, checkinJoin(r.Operator))
}

func checkinConditionValue(c CheckinEligibilityCondition, progress checkinEligibilityProgress) decimal.Decimal {
	if c.Kind == "recharge_recent" {
		return progress.recentRecharge[c.WindowDays]
	}
	if baseKind := checkinUsageBaseKind(c.Kind); baseKind != c.Kind {
		return progress.usage24h.value(baseKind)
	}
	p := progress.lifetime
	if !isGrowthAmountDayKind(c.Kind) {
		return p.value(c.Kind)
	}
	dates := dailyGrowthDates(p, GrowthTask{Kind: c.Kind, DailyAmount: c.DailyAmount})
	count := len(dates)
	if isGrowthAmountStreakKind(c.Kind) {
		// A participation gate requires the current streak, unlike a one-off
		// growth achievement which can be earned from a historical longest run.
		_, count = growthAmountDateRuns(dates, p.at)
	}
	return decimal.NewFromInt(int64(count))
}

func (c CheckinEligibilityCondition) progressText(current decimal.Decimal) string {
	label := checkinConditionLabel(c)
	baseKind := checkinUsageBaseKind(c.Kind)
	unit, note := "", ""
	switch baseKind {
	case "usage_count":
		label = strings.Replace(label, "成功 API 调用", "有效调用", 1)
		unit, note = " 次", "（单次计费 > USD 0.001）"
	case "usage_amount", "recharge_total", "recharge_recent":
		unit = " USD"
	}
	if isGrowthAmountDayKind(c.Kind) {
		unit, note = " 天", "（每日 ≥ "+money(c.DailyAmount)+"）"
	}
	return fmt.Sprintf("%s %s/%s%s%s", label, current.String(), decimal.NewFromFloat(c.Target).String(), unit, note)
}

func (r CheckinEligibilityRules) evaluate(p checkinEligibilityProgress) (bool, []string) {
	return r.evaluateWithProgress(p, nil)
}

// The web view and the decision use the very same decimal values, operator
// precedence, and window boundaries. No extra usage queries are needed.
func (r CheckinEligibilityRules) evaluateWithProgress(p checkinEligibilityProgress, view *siteConditions) (bool, []string) {
	if view != nil {
		view.Operator = r.Operator
	}
	if len(r.Groups) == 0 {
		return true, nil
	}
	eligible := r.Operator == "and"
	details := []string{}
	for _, group := range r.Groups {
		groupView := siteConditionGroup{Operator: group.Operator}
		groupOK := group.Operator == "and"
		conditions := make([]string, 0, len(group.Conditions))
		for _, condition := range group.Conditions {
			current := checkinConditionValue(condition, p)
			ok := current.GreaterThanOrEqual(decimal.NewFromFloat(condition.Target))
			if view != nil {
				groupView.Conditions = append(groupView.Conditions, siteCondition{condition, checkinConditionLabel(condition), current.InexactFloat64(), ok})
			}
			conditions = append(conditions, condition.progressText(current))
			if group.Operator == "and" {
				groupOK = groupOK && ok
			} else {
				groupOK = groupOK || ok
			}
		}
		if view != nil {
			view.Groups = append(view.Groups, groupView)
		}
		detail := strings.Join(conditions, checkinJoin(group.Operator))
		if len(r.Groups) > 1 && len(conditions) > 1 {
			detail = "（" + detail + "）"
		}
		details = append(details, detail)
		if r.Operator == "and" {
			eligible = eligible && groupOK
		} else {
			eligible = eligible || groupOK
		}
	}
	return eligible, details
}

// Both preview and payout use this evaluator. Source locks are retained until
// payout commits, so a concurrent refund cannot qualify stale recharge credit.
func (c CheckinConfig) checkEligibility(ctx context.Context, db queryRower, uid int64, at time.Time, lockSources bool) (bool, string, error) {
	return c.checkEligibilityProgress(ctx, db, uid, at, lockSources, nil)
}

func (c CheckinConfig) checkEligibilityProgress(ctx context.Context, db queryRower, uid int64, at time.Time, lockSources bool, view *siteConditions) (bool, string, error) {
	if c.Eligibility == nil {
		if !c.RechargeRequirement.enabled() {
			return true, "", nil
		}
		state, err := c.RechargeRequirement.eligibility(ctx, db, uid, lockSources)
		if err != nil {
			return false, "", err
		}
		if view != nil {
			*view = c.RechargeRequirement.siteConditions(state)
		}
		if c.satisfied(state) {
			return true, "", nil
		}
		return false, c.failure("签到", state), nil
	}
	eligible, details, err := c.Eligibility.check(ctx, db, uid, at, lockSources, view)
	if err != nil || eligible {
		return eligible, "", err
	}
	return false, "签到未达标：\n" + strings.Join(details, "\n"+strings.TrimSpace(checkinJoin(c.Eligibility.Operator))+" "), nil
}

// Counting uses the same metrics and AND/OR semantics as participation, but an
// absent rule has no legacy recharge fallback. Its result is saved at check-in.
func (c CheckinConfig) checkCountingEligibility(ctx context.Context, db queryRower, uid int64, at time.Time, lockSources bool) (bool, string, error) {
	return c.checkCountingEligibilityProgress(ctx, db, uid, at, lockSources, nil)
}

func (c CheckinConfig) checkCountingEligibilityProgress(ctx context.Context, db queryRower, uid int64, at time.Time, lockSources bool, view *siteConditions) (bool, string, error) {
	eligible, details, err := c.CountingEligibility.check(ctx, db, uid, at, lockSources, view)
	if err != nil || eligible {
		return eligible, "", err
	}
	return false, strings.Join(details, "\n"+strings.TrimSpace(checkinJoin(c.CountingEligibility.Operator))+" "), nil
}

func (c CheckinConfig) countingDescription() string {
	text := "天数计入条件：" + c.CountingEligibility.describe("无限制")
	if c.CountingEligibility != nil && len(c.CountingEligibility.Groups) > 0 {
		text += "\n签到时未达标仍发奖励，但不计天数、连签中断，当天不再补计。"
	}
	return text
}

func (r *CheckinEligibilityRules) check(ctx context.Context, db queryRower, uid int64, at time.Time, lockSources bool, view *siteConditions) (bool, []string, error) {
	if err := validateCheckinEligibility(r); err != nil {
		return false, nil, err
	}
	if r == nil || len(r.Groups) == 0 {
		return true, nil, nil
	}
	p, err := loadCheckinEligibilityProgress(ctx, db, uid, at, lockSources, r.Groups)
	if err != nil {
		return false, nil, err
	}
	eligible, details := r.evaluateWithProgress(p, view)
	return eligible, details, nil
}

// Collect metrics once for all supplied groups. Each set of rules keeps its
// own AND/OR semantics when evaluated against this snapshot.
func loadCheckinEligibilityProgress(ctx context.Context, db queryRower, uid int64, at time.Time, lockSources bool, groups []CheckinEligibilityGroup) (checkinEligibilityProgress, error) {
	tasks := []GrowthTask{}
	recent := map[int]decimal.Decimal{}
	needsUsage24h := false
	for _, group := range groups {
		for _, condition := range group.Conditions {
			if checkinUsageBaseKind(condition.Kind) != condition.Kind {
				needsUsage24h = true
				continue
			}
			if condition.Kind == "recharge_recent" {
				if _, found := recent[condition.WindowDays]; found {
					continue
				}
				cutoff := at.Add(-time.Duration(condition.WindowDays) * 24 * time.Hour)
				amount, err := rechargeSum(ctx, db, uid, &cutoff, lockSources)
				if err != nil {
					return checkinEligibilityProgress{}, err
				}
				recent[condition.WindowDays] = amount
			} else {
				tasks = append(tasks, GrowthTask{Kind: condition.Kind, Target: condition.Target, DailyAmount: condition.DailyAmount})
			}
		}
	}
	progress, err := loadGrowthProgress(ctx, db, uid, nil, tasks, at, lockSources)
	if err != nil {
		return checkinEligibilityProgress{}, err
	}
	p := checkinEligibilityProgress{lifetime: progress["once"], recentRecharge: recent}
	if needsUsage24h {
		// Load all three metrics in one bounded scan, independent of lifetime
		// thresholds. Include both endpoints and exclude future/other-user rows.
		err := db.QueryRowContext(ctx, `SELECT `+qualifyingUsageCountSQL+`,
 COALESCE(SUM(COALESCE(input_tokens,0)::numeric+COALESCE(output_tokens,0)::numeric+COALESCE(cache_creation_tokens,0)::numeric+COALESCE(cache_read_tokens,0)::numeric),0),
 COALESCE(SUM(actual_cost),0)
 FROM usage_logs WHERE user_id=$1 AND created_at >= $2 AND created_at <= $3`, uid, at.Add(-24*time.Hour), at).Scan(&p.usage24h.usage, &p.usage24h.tokens, &p.usage24h.spent)
		if err != nil {
			return checkinEligibilityProgress{}, err
		}
	}
	return p, nil
}
