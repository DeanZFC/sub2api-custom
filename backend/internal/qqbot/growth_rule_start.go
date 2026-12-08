package qqbot

import (
	"context"
	"database/sql"
	"time"
)

// Migration 382 gives all previously configured rules one common activation
// time, including legacy achievements and milestones materialized on read.
func applyGrowthHistoryCutoff(c *CheckinConfig) {
	floor := c.GrowthHistoryCutoff
	if floor == nil {
		return
	}
	clamp := func(start **time.Time) {
		if *start == nil || floor.After(**start) {
			*start = floor
		}
	}
	for i := range c.Growth.Tasks {
		clamp(&c.Growth.Tasks[i].ProgressFrom)
	}
	for i := range c.Growth.PeriodicTasks {
		clamp(&c.Growth.PeriodicTasks[i].ProgressFrom)
	}
	for i := range c.Milestones {
		clamp(&c.Milestones[i].ProgressFrom)
	}
}

// Caller has merged the edited section and holds the config lock. Client
// timestamps are ignored, including when an older editor omits the fields.
func setGrowthRuleStarts(ctx context.Context, tx *sql.Tx, current CheckinConfig, next *CheckinConfig) error {
	next.GrowthHistoryCutoff = current.GrowthHistoryCutoff
	prior := make(map[string]GrowthTask)
	for _, task := range current.Growth.Tasks {
		prior[task.ID] = task
	}
	for _, task := range current.Growth.PeriodicTasks {
		prior[task.ID] = task
	}
	for _, m := range current.Milestones {
		task := m.task()
		task.Enabled = task.Enabled && current.Enabled
		prior[m.ID] = task
	}

	var boundary time.Time
	start := func(task GrowthTask) (*time.Time, error) {
		old, exists := prior[task.ID]
		if !task.Enabled || !task.reward().enabled() {
			return old.ProgressFrom, nil
		}
		if exists && old.Enabled && old.Kind == task.Kind && old.Target == task.Target &&
			(!isGrowthAmountDayKind(task.Kind) || old.DailyAmount == task.DailyAmount) && old.reward() == task.reward() {
			return old.ProgressFrom, nil
		}
		if boundary.IsZero() {
			if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&boundary); err != nil {
				return nil, err
			}
			boundary = boundary.UTC()
		}
		return &boundary, nil
	}
	for _, tasks := range [][]GrowthTask{next.Growth.Tasks, next.Growth.PeriodicTasks} {
		for i, task := range tasks {
			at, err := start(task)
			if err != nil {
				return err
			}
			tasks[i].ProgressFrom = at
		}
	}
	for i, m := range next.Milestones {
		task := m.task()
		task.Enabled = task.Enabled && next.Enabled
		at, err := start(task)
		if err != nil {
			return err
		}
		next.Milestones[i].ProgressFrom = at
	}
	return nil
}
