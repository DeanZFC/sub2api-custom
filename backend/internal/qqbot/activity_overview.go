package qqbot

import (
	"context"
	"database/sql"
	"time"
)

type ActivityOverview struct {
	Day               string   `json:"day"`
	RewardAmount      float64  `json:"reward_amount"`
	PendingRewards    int      `json:"pending_rewards"`
	RewardAlert       bool     `json:"reward_alert"`
	RewardBudgetDaily *float64 `json:"reward_budget_daily"`
	RewardAlertDaily  float64  `json:"reward_alert_daily"`
	Version           string   `json:"version"`
}

// Spend and budget use the same snapshot across all participation channels.
// Pending physical and custom prizes carry over until an administrator delivers them.
func (s *Service) ActivityOverview(ctx context.Context) (ActivityOverview, error) {
	var out ActivityOverview
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	at := time.Now()
	c, err := activitySettings(ctx, tx)
	if err != nil {
		return out, err
	}
	spend, err := siteRewardSpend(ctx, tx, at)
	if err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM qq_bot_reward_codes WHERE status='pending'`).Scan(&out.PendingRewards); err != nil {
		return out, err
	}
	out.Day = day(at)
	out.RewardAmount = spend.InexactFloat64()
	out.RewardBudgetDaily = c.RewardBudgetDaily
	out.RewardAlertDaily = c.RewardAlertDaily
	out.RewardAlert = c.RewardAlertDaily > 0 && out.RewardAmount >= c.RewardAlertDaily
	out.Version = activityBudgetVersion(c)
	return out, tx.Commit()
}
