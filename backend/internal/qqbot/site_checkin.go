package qqbot

import (
	"context"
	"database/sql"
	"time"

	"github.com/shopspring/decimal"
)

type siteCheckinDay struct {
	Date    string  `json:"date"`
	Done    bool    `json:"done"`
	Counted bool    `json:"counted"`
	Amount  float64 `json:"amount"`
}

type siteConditions struct {
	Operator string               `json:"operator"`
	Groups   []siteConditionGroup `json:"groups"`
}
type siteConditionGroup struct {
	Operator   string          `json:"operator"`
	Conditions []siteCondition `json:"conditions"`
}
type siteCondition struct {
	CheckinEligibilityCondition
	Label   string  `json:"label"`
	Current float64 `json:"current"`
	Met     bool    `json:"met"`
}

func emptyConditions() siteConditions {
	return siteConditions{Operator: "and", Groups: []siteConditionGroup{}}
}

// Saved installations may still use the original two alternative recharge
// thresholds. Preserve their qualification logic and display the same inputs.
func (r RechargeRequirement) siteConditions(e RechargeEligibility) siteConditions {
	out := emptyConditions()
	group := siteConditionGroup{Operator: "or"}
	add := func(condition CheckinEligibilityCondition, current decimal.Decimal) {
		group.Conditions = append(group.Conditions, siteCondition{
			CheckinEligibilityCondition: condition, Label: checkinConditionLabel(condition),
			Current: current.InexactFloat64(), Met: current.GreaterThanOrEqual(decimal.NewFromFloat(condition.Target)),
		})
	}
	if r.MinRechargeTotal > 0 {
		add(CheckinEligibilityCondition{Kind: "recharge_total", Target: r.MinRechargeTotal}, e.Total)
	}
	if r.MinRecharge30d > 0 {
		add(CheckinEligibilityCondition{Kind: "recharge_recent", Target: r.MinRecharge30d, WindowDays: r.windowDays()}, e.Recent)
	}
	if len(group.Conditions) > 0 {
		out.Groups = append(out.Groups, group)
	}
	return out
}

func recentCheckins(ctx context.Context, tx *sql.Tx, uid int64, at time.Time) ([]siteCheckinDay, error) {
	today := beijingDayStart(at)
	start := today.AddDate(0, 0, -6)
	rows, err := tx.QueryContext(ctx, `SELECT (created_at AT TIME ZONE 'Asia/Shanghai')::date::text,BOOL_OR(checkin_counted),SUM(amount)
 FROM qq_bot_rewards WHERE user_id=$1 AND kind='checkin' AND created_at >= $2 AND created_at < $3 GROUP BY 1`, uid, start, today.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	history := make([]siteCheckinDay, 7)
	byDate := make(map[string]*siteCheckinDay, 7)
	for i := range history {
		d := day(start.AddDate(0, 0, i))
		history[i].Date = d
		byDate[d] = &history[i]
	}
	for rows.Next() {
		record := siteCheckinDay{Done: true}
		if err = rows.Scan(&record.Date, &record.Counted, &record.Amount); err != nil {
			return nil, err
		}
		if item := byDate[record.Date]; item != nil {
			*item = record
		}
	}
	return history, rows.Err()
}
