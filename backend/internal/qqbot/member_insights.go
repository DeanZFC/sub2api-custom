package qqbot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const bindFirst = "请先绑定：绑定 邮箱或绑定码"

func formatUsageTokens(tokens int64) string {
	switch {
	case tokens >= 1_000_000_000:
		return fmt.Sprintf("%.2fB", float64(tokens)/1_000_000_000)
	case tokens >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(tokens)/1_000_000)
	case tokens >= 1_000:
		return fmt.Sprintf("%.2fK", float64(tokens)/1_000)
	default:
		return strconv.FormatInt(tokens, 10)
	}
}

func boundUser(ctx context.Context, db queryRower, app, member string) (int64, error) {
	var id int64
	err := db.QueryRowContext(ctx, `SELECT b.user_id FROM qq_bot_bindings b JOIN users u ON u.id=b.user_id WHERE b.app_id=$1 AND b.member_id=$2 AND u.status='active' AND u.deleted_at IS NULL`, app, member).Scan(&id)
	return id, err
}

type ModelPriceProvider interface {
	ModelPrice(context.Context, string, int64, time.Time) ([]string, error)
}

func (s *Service) SetModelPriceProvider(p ModelPriceProvider) { s.modelPrices = p }

func (s *Service) sendModelPrice(ctx context.Context, c Config, j Job, arg string) error {
	parts := strings.Fields(arg)
	if len(parts) != 1 || len(parts[0]) > 200 {
		return s.send(ctx, c, j, "用法：价格 模型名", nil, 1)
	}
	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	q := siteQuery{Kind: "model_price", Model: parts[0], Page: 1}
	started := time.Now()
	result := s.querySiteModelPrice(queryCtx, c, j, q, started)
	// Preserve the original card/text rendering. Only persist a successful
	// public model selector, never the price sheet or command arguments.
	if j.ID != "" && c.HistoryMessages > 0 && len(result.blocks) > 0 && q.validate() == nil && assistantModelToken.MatchString(q.Model) {
		d := SiteQueryDecision{Kind: q.Kind, Model: q.Model, Page: 1, Status: "succeeded", DurationMS: time.Since(started).Milliseconds()}
		if err := s.recordSiteQuery(ctx, &j, d); err != nil {
			return err
		}
	}
	if len(result.blocks) == 0 {
		return s.send(ctx, c, j, result.Text, nil, 1)
	}
	if png := s.renderReportCard(ctx, queryDetailsTemplate, result.blocks); len(png) > 0 {
		return s.send(ctx, c, j, result.Text, png, 1)
	}
	return s.sendQueryBlocks(ctx, c, j, result.blocks, 1, priceOverflowHint, false)
}
