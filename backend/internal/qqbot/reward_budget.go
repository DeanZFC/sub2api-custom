package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/shopspring/decimal"
)

var ErrRewardBudget = errors.New("今日余额奖励预算已用尽，请明天再试；本次未发奖、未扣抽奖次数")

func siteRewardSpend(ctx context.Context, db queryRower, at time.Time) (decimal.Decimal, error) {
	start := beijingDayStart(at)
	var used decimal.Decimal
	err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM qq_bot_rewards
 WHERE amount>0 AND created_at >= $1 AND created_at < $2`, start, start.AddDate(0, 0, 1)).Scan(&used)
	return used, err
}

// Activities share one site budget even when QQ is disabled or its AppID changes.
// Writers hold the current config and its reward lock (seed 272) until commit.
// Lock again defensively before reading the ledger, including across replicas.
// The caller's transaction owns both the budget check and all ledger writes.
func checkRewardBudget(ctx context.Context, tx *sql.Tx, c Config, amount float64, at time.Time) error {
	if c.RewardBudgetDaily == nil || amount <= 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,272))`, c.AppID); err != nil {
		return err
	}
	used, err := siteRewardSpend(ctx, tx, at)
	if err != nil {
		return err
	}
	if used.Add(decimal.NewFromFloat(amount)).GreaterThan(decimal.NewFromFloat(*c.RewardBudgetDaily)) {
		return ErrRewardBudget
	}
	return nil
}

func validateActivityBudget(budget *float64, alert float64) error {
	if budget != nil && (math.IsNaN(*budget) || math.IsInf(*budget, 0) || *budget < 0 || *budget > 1000000 || math.Abs(*budget*1e8-math.Round(*budget*1e8)) > .001) {
		return errors.New("每日奖励预算须为 0～1000000 USD，最多 8 位小数；0 暂停余额奖励，留空不限制")
	}
	if math.IsNaN(alert) || math.IsInf(alert, 0) || alert < 0 || alert > 1000000 {
		return errors.New("每日奖励预警线须在 0 到 1000000 USD 之间")
	}
	return nil
}

func activityBudgetVersion(c Config) string {
	return ConfigVersion([]any{c.RewardBudgetDaily, c.RewardAlertDaily})
}

// Only patch the two non-secret fields in the legacy settings row. Saving a
// site budget must neither decrypt QQ credentials nor run bot setup hooks.
func (s *Service) SaveActivityBudget(ctx context.Context, version string, budget *float64, alert float64) error {
	if err := validateActivityBudget(budget, alert); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(71427101)`); err != nil {
		return err
	}
	current, err := activitySettings(ctx, tx)
	if err != nil {
		return err
	}
	if version != activityBudgetVersion(current) {
		return ErrConfigConflict
	}
	patch, err := json.Marshal(map[string]any{"reward_budget_daily": budget, "reward_alert_daily": alert})
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,NOW())
 ON CONFLICT(key) DO UPDATE SET value=(settings.value::jsonb || EXCLUDED.value::jsonb)::text,updated_at=NOW()`, configKey, string(patch)); err != nil {
		return err
	}
	return tx.Commit()
}
