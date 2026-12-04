package qqbot

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"html/template"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

type todayUsageModel struct {
	Name     string
	Requests int64
	Cost     float64
}

type todayUsageReport struct {
	owner                                    usageRecordIdentity
	At                                       time.Time
	Records, Qualified                       int64
	Input, Output, CacheRead, CacheWrite     int64
	Cost, StandardCost, Wallet, Subscription float64
	AverageMS, CacheHitRate                  *float64
	Models                                   []todayUsageModel
}

func (r todayUsageReport) CacheTokens() int64 { return r.CacheRead + r.CacheWrite }
func (r todayUsageReport) TotalTokens() int64 { return r.Input + r.Output + r.CacheTokens() }

func (s *Service) todayUsage(ctx context.Context, c Config, j Job, now time.Time) (*todayUsageReport, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	owner, err := boundUsageIdentity(ctx, tx, c.AppID, j.MemberID)
	if err != nil {
		return nil, err
	}
	local := now.In(time.FixedZone("Asia/Shanghai", 8*3600))
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	report := &todayUsageReport{owner: owner, At: local}
	const scope = ` FROM usage_logs WHERE user_id=$1 AND created_at >= $2 AND created_at <= $3`
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*), `+qualifyingUsageCountSQL+`,
		COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0),
		COALESCE(SUM(cache_read_tokens),0), COALESCE(SUM(cache_creation_tokens),0),
		COALESCE(SUM(actual_cost),0), COALESCE(SUM(total_cost),0),
		COALESCE(SUM(actual_cost) FILTER (WHERE billing_type=0),0),
		COALESCE(SUM(actual_cost) FILTER (WHERE billing_type=1),0),
		AVG(duration_ms), `+usagestats.CacheRateSQL+scope, owner.userID, start, now).Scan(
		&report.Records, &report.Qualified, &report.Input, &report.Output, &report.CacheRead, &report.CacheWrite,
		&report.Cost, &report.StandardCost, &report.Wallet, &report.Subscription, &report.AverageMS, &report.CacheHitRate)
	if err != nil {
		return nil, err
	}
	if report.Records == 0 {
		return report, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT model,`+qualifyingUsageCountSQL+`,COALESCE(SUM(actual_cost),0)`+scope+
		` GROUP BY model ORDER BY SUM(actual_cost) DESC,`+qualifyingUsageCountSQL+` DESC,model LIMIT 5`, owner.userID, start, now)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var model todayUsageModel
		if err = rows.Scan(&model.Name, &model.Requests, &model.Cost); err != nil {
			return nil, err
		}
		model.Name = limitText(model.Name, 100)
		report.Models = append(report.Models, model)
	}
	return report, rows.Err()
}

//go:embed today_usage.html
var todayUsageHTML string

var todayUsageTemplate = template.Must(template.New("today-usage").Funcs(template.FuncMap{
	"tokens": formatUsageTokens,
	"count":  message.NewPrinter(language.English).Sprint,
	"money":  func(cost float64) string { return fmt.Sprintf("$%.4f", cost) },
	"percent": func(rate *float64) string {
		if rate == nil {
			return "—"
		}
		return fmt.Sprintf("%.1f%%", *rate*100)
	},
	"duration": func(ms *float64) string {
		if ms == nil {
			return "—"
		}
		if *ms < 1000 {
			return fmt.Sprintf("%.0fms", *ms)
		}
		return fmt.Sprintf("%.2fs", *ms/1000)
	},
	"minimumCost": func() string { return qualifyingUsageCost },
}).Parse(todayUsageHTML))

func (s *Service) sendTodayUsage(ctx context.Context, c Config, j Job, report *todayUsageReport, seq int) error {
	png := s.renderReportCard(ctx, todayUsageTemplate, report)
	return s.sendUsageReport(ctx, c, j, report.owner, "今日用量图片暂不可用，请稍后重试。", png, seq)
}
