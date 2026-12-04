package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
)

type qqBotUsageReader interface {
	ListWithFilters(context.Context, pagination.PaginationParams, usagestats.UsageLogFilters) ([]UsageLog, *pagination.PaginationResult, error)
	GetStatsWithFilters(context.Context, usagestats.UsageLogFilters) (*usagestats.UsageStats, error)
}
type qqBotUsageRecords struct{ usage qqBotUsageReader }

func (p *qqBotUsageRecords) UsageRecords(ctx context.Context, userID int64, q qqbot.UsageRecordsQuery) (*qqbot.UsageRecordsReport, error) {
	// Fail closed at this adapter as well: an omitted user filter would query
	// all users through the shared usage service. Never infer identity from args.
	if p.usage == nil || userID <= 0 || q.Page < 1 || q.Page > 1000 || q.Start.IsZero() || !q.End.After(q.Start) || q.End.Sub(q.Start) > 31*24*time.Hour {
		return nil, errors.New("invalid personal usage scope")
	}
	filter := usagestats.UsageLogFilters{UserID: userID, ModelFilterSource: usagestats.ModelSourceRequested, StartTime: &q.Start, EndTime: &q.End, ExactTotal: true}
	params := pagination.PaginationParams{Page: q.Page, PageSize: qqbot.UsageRecordsPageSize, SortBy: "created_at", SortOrder: "desc"}
	rows, page, err := p.usage.ListWithFilters(ctx, params, filter)
	if err != nil {
		return nil, err
	}
	if page == nil || len(rows) > qqbot.UsageRecordsPageSize {
		return nil, errors.New("invalid personal usage result")
	}
	// Allowlist the fields that leave this layer. Never copy the UsageLog or its
	// nested user/key/account objects into a template, message or model prompt.
	out := &qqbot.UsageRecordsReport{Total: page.Total}
	for _, row := range rows {
		if row.UserID != userID {
			return nil, errors.New("personal usage ownership mismatch")
		}
		record := qqbot.UsageRecord{
			Time: row.CreatedAt, Model: usageRecordLabel(row.RequestedModel),
			Input: int64(row.InputTokens), Output: int64(row.OutputTokens), CacheRead: int64(row.CacheReadTokens), CacheWrite: int64(row.CacheCreationTokens),
			Cost: row.ActualCost, OriginalCost: row.TotalCost, Multiplier: row.RateMultiplier, FirstTokenMS: row.FirstTokenMs, DurationMS: row.DurationMs,
			KeyName: "—", GroupName: "—", Billing: "余额",
		}
		if record.Model == "" {
			record.Model = usageRecordLabel(row.Model)
		}
		if row.APIKey != nil && row.APIKey.UserID == userID {
			record.KeyName = usageRecordLabel(row.APIKey.Name)
		}
		if row.Group != nil {
			record.GroupName = usageRecordLabel(row.Group.Name)
		}
		if row.BillingType == 1 {
			record.Billing = "订阅"
		}
		switch row.EffectiveRequestType() {
		case RequestTypeStream:
			record.Type = "流式"
		case RequestTypeWSV2:
			record.Type = "WebSocket"
		case RequestTypeLive:
			record.Type = "实时"
		case RequestTypeCyberBlocked:
			record.Type = "策略拦截"
		default:
			record.Type = "同步"
		}
		if row.ImageCount > 0 {
			record.Media = fmt.Sprintf("图片 %d 张", row.ImageCount)
		}
		if row.VideoCount > 0 {
			record.Media = fmt.Sprintf("视频 %d 个", row.VideoCount)
		}
		out.Rows = append(out.Rows, record)
	}
	stats, err := p.usage.GetStatsWithFilters(ctx, filter)
	if err != nil {
		return nil, err
	}
	if stats == nil {
		return nil, errors.New("missing personal usage statistics")
	}
	out.Requests, out.Input, out.Output, out.CacheRead, out.CacheWrite, out.Cost = stats.TotalRequests, stats.TotalInputTokens, stats.TotalOutputTokens, stats.TotalCacheReadTokens, stats.TotalCacheCreationTokens, stats.TotalActualCost
	return out, nil
}

func usageRecordLabel(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > 100 {
		return string(runes[:100]) + "…"
	}
	return value
}
