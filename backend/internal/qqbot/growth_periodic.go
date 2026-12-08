package qqbot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// Catch-up is bounded per task, so large historical totals cannot hold the user
// and configuration locks indefinitely. The monitor continues on later passes.
const maxPeriodicCyclesPerPass = 25

// Each rule start has its own consumed progress. Cycle numbers span all revisions.
func periodicLedger(ctx context.Context, db queryRower, uid int64, task GrowthTask) (decimal.Decimal, int64, error) {
	var consumed decimal.Decimal
	var cycles int64
	err := db.QueryRowContext(ctx, `SELECT CASE WHEN $4::timestamptz IS NULL THEN consumed
 WHEN window_started_at=$4 THEN window_consumed ELSE 0 END,cycles
 FROM qq_bot_periodic_growth_progress WHERE user_id=$1 AND task_id=$2 AND kind=$3`, uid, task.ID, task.Kind, task.ProgressFrom).Scan(&consumed, &cycles)
	if errors.Is(err, sql.ErrNoRows) {
		return decimal.Zero, 0, nil
	}
	return consumed, cycles, err
}

func (p growthProgress) value(kind string) decimal.Decimal {
	switch kind {
	case "usage_count":
		return decimal.NewFromInt(int64(p.usage))
	case "checkin_total":
		return decimal.NewFromInt(int64(p.total))
	case "usage_tokens":
		return p.tokens
	case "usage_amount":
		return p.spent
	case "recharge_total":
		return p.recharge
	default:
		return decimal.Zero
	}
}

func periodicProgressText(kind string, remaining, target decimal.Decimal) string {
	switch kind {
	case "usage_amount", "recharge_total":
		return fmt.Sprintf("USD %s/%s", remaining.Truncate(2).StringFixed(2), target.StringFixed(2))
	case "usage_tokens":
		return fmt.Sprintf("%s/%s Token", remaining.StringFixed(0), target.StringFixed(0))
	case "checkin_total":
		return fmt.Sprintf("%s/%s 天", remaining.StringFixed(0), target.StringFixed(0))
	default:
		return fmt.Sprintf("%s/%s 次", remaining.StringFixed(0), target.StringFixed(0))
	}
}

// The caller holds the active user row and config locks. Progress, cycle keys
// and reward snapshots commit together. Refunds do not rewind paid progress.
func settlePeriodicGrowth(ctx context.Context, tx *sql.Tx, c Config, j Job, uid int64, tasks []GrowthTask, progressByWindow map[string]growthProgress, at time.Time) ([]activityRow, int, bool, error) {
	// Keep retired live rules inert even when tasks are passed directly
	// rather than loaded through the GrowthConfig compatibility decoder.
	visible := make([]GrowthTask, 0, len(tasks))
	for _, task := range tasks {
		if !task.retiredLotteryRecharge {
			visible = append(visible, task)
		}
	}
	if len(visible) == 0 {
		return nil, 0, false, nil
	}
	tasks = visible
	var result []activityRow
	grants, balanceChanged := 0, false
	for i, task := range tasks {
		reward := task.reward()
		status := "未开启"
		percent := -1
		if task.Enabled && reward.enabled() {
			progress := progressByWindow[growthProgressKey(task)]
			if isGrowthAmountDayKind(task.Kind) {
				detail, pct, n, changed, e := settlePeriodicAmountDays(ctx, tx, c, j, uid, task, progress, at)
				if e != nil {
					return nil, 0, false, e
				}
				grants += n
				balanceChanged = balanceChanged || changed
				status, percent = detail, pct
			} else {
				consumed, cycles, err := periodicLedger(ctx, tx, uid, task)
				if err != nil {
					return nil, 0, false, err
				}
				target := decimal.NewFromFloat(task.Target)
				if !target.IsPositive() {
					return nil, 0, false, errors.New("周期任务目标必须大于零")
				}
				remaining := decimal.Max(decimal.Zero, progress.value(task.Kind).Sub(consumed))
				settled := 0
				for remaining.GreaterThanOrEqual(target) && settled < maxPeriodicCyclesPerPass {
					cycles++
					key := fmt.Sprintf("qq-growth-cycle:%d:%s:%s:%d", uid, task.ID, task.Kind, cycles)
					granted, err := grantActivityReward(ctx, tx, c, j, uid, key, "growth", "周期任务："+task.Name, reward, at)
					if err != nil {
						if errors.Is(err, ErrRewardBudget) {
							cycles--
							break
						}
						return nil, 0, false, err
					}
					consumed, remaining = consumed.Add(target), remaining.Sub(target)
					settled++
					if granted {
						grants++
						balanceChanged = balanceChanged || reward.Type == "balance"
					}
				}
				if settled > 0 {
					_, err = tx.ExecContext(ctx, `INSERT INTO qq_bot_periodic_growth_progress AS p
 (user_id,task_id,kind,consumed,cycles,window_started_at,window_consumed) VALUES($1,$2,$3,$4,$5,$6,$7)
 ON CONFLICT(user_id,task_id,kind) DO UPDATE SET consumed=p.consumed+EXCLUDED.consumed,cycles=EXCLUDED.cycles,
 window_started_at=EXCLUDED.window_started_at,window_consumed=EXCLUDED.window_consumed,updated_at=NOW()`,
						uid, task.ID, task.Kind, target.Mul(decimal.NewFromInt(int64(settled))), cycles, task.ProgressFrom, consumed)
					if err != nil {
						return nil, 0, false, err
					}
				}
				status = fmt.Sprintf("已结算 %d 轮 · 本轮：%s", cycles, periodicProgressText(task.Kind, remaining, target))
				percent = progressPercent(remaining.InexactFloat64(), task.Target)
				if remaining.GreaterThanOrEqual(target) {
					status += "\n待继续结算"
				}
			}
			if reward.Type == "physical" || reward.Type == "other" {
				status += "\n奖品由管理员发放"
			}
		}
		result = append(result, activityRow{Section: "周期性成长任务", Name: fmt.Sprintf("%d. %s", i+1, replyPlainLabel(task.Name)), Detail: status, Value: "每轮：" + reward.description(), Percent: percent})
	}
	return result, grants, balanceChanged, nil
}
