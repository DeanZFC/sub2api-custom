package service

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

// These types are internal to admin usage. Public statistics never embed them.
type ChannelTagUsage struct {
	ChannelTagID int64   `json:"channel_tag_id"`
	AccountID    int64   `json:"account_id,omitempty"`
	AccountName  string  `json:"account_name,omitempty"`
	AccountCount int64   `json:"account_count"`
	Requests     int64   `json:"requests"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CacheTokens  int64   `json:"cache_tokens"`
	TotalTokens  int64   `json:"total_tokens"`
	ActualCost   float64 `json:"actual_cost"`
	AccountCost  float64 `json:"account_cost"`
}

type UsageTagBackfill struct {
	ID           int64     `json:"id"`
	ChannelTagID int64     `json:"channel_tag_id"`
	AccountIDs   []int64   `json:"account_ids"`
	Start        time.Time `json:"-"`
	End          time.Time `json:"-"`
	StartDate    string    `json:"start_date"`
	EndDate      string    `json:"end_date"`
	Timezone     string    `json:"timezone"`
	Requests     int64     `json:"requests"`
	CreatedAt    time.Time `json:"created_at"`
}

type UsageTagBackfillResult struct {
	ID          int64   `json:"id,omitempty"`
	Requests    int64   `json:"requests"`
	ActualCost  float64 `json:"actual_cost"`
	AccountCost float64 `json:"account_cost"`
}

var (
	ErrUsageTagOverlap        = infraerrors.Conflict("USAGE_TAG_OVERLAP", "所选账号的时间段与现有补标批次重叠，请调整日期或先撤销对应批次")
	ErrUsageTagPreviewChanged = infraerrors.Conflict("USAGE_TAG_PREVIEW_CHANGED", "待补标记录已变化，请重新预览")
	ErrUsageTagBatchNotFound  = infraerrors.NotFound("USAGE_TAG_BATCH_NOT_FOUND", "补标批次不存在或已撤销")
)

// Keeping this off the general UsageLogRepository prevents customer handlers
// and legacy adapters from accidentally enabling these operations.
type UsageChannelTagRepository interface {
	GetChannelTagUsage(context.Context, usagestats.UsageLogFilters, bool) ([]ChannelTagUsage, error)
	BackfillUsageTags(context.Context, UsageTagBackfill, int64, *int64) (*UsageTagBackfillResult, error)
	ListUsageTagBackfills(context.Context, int64) ([]UsageTagBackfill, error)
	RevokeUsageTagBackfill(context.Context, int64, int64) error
}

func (s *UsageService) adminChannelTags(ctx context.Context) (UsageChannelTagRepository, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, ErrChannelTagDenied
	}
	repo, ok := s.usageRepo.(UsageChannelTagRepository)
	if !ok {
		return nil, errors.New("channel tag usage unavailable")
	}
	return repo, nil
}

func (s *UsageService) ChannelTagDistribution(ctx context.Context, filters usagestats.UsageLogFilters, breakdown string) ([]ChannelTagUsage, error) {
	repo, err := s.adminChannelTags(ctx)
	if err != nil {
		return nil, err
	}
	if breakdown != "" && (breakdown != "accounts" || filters.ChannelTagID == nil) {
		return nil, infraerrors.BadRequest("INVALID_USAGE_BREAKDOWN", "Account breakdown requires a channel tag")
	}
	return repo.GetChannelTagUsage(ctx, filters, breakdown == "accounts")
}

func (s *UsageService) BackfillChannelTags(ctx context.Context, b UsageTagBackfill, actor int64, expected *int64) (*UsageTagBackfillResult, error) {
	repo, err := s.adminChannelTags(ctx)
	if err != nil {
		return nil, err
	}
	if actor <= 0 {
		return nil, ErrChannelTagDenied
	}
	if b.ChannelTagID <= 0 || len(b.AccountIDs) == 0 || (expected != nil && *expected <= 0) {
		return nil, ErrChannelTagInvalid
	}
	for _, id := range b.AccountIDs {
		if id <= 0 {
			return nil, ErrChannelTagInvalid
		}
	}
	// A duplicate account would duplicate rows in the overlay join.
	b.AccountIDs = slices.Clone(b.AccountIDs)
	slices.Sort(b.AccountIDs)
	b.AccountIDs = slices.Compact(b.AccountIDs)
	loc, err := time.LoadLocation(b.Timezone)
	if err != nil || b.Timezone == "" || b.Timezone == "Local" {
		return nil, infraerrors.BadRequest("INVALID_TIMEZONE", "Invalid timezone")
	}
	start, err1 := time.ParseInLocation(time.DateOnly, b.StartDate, loc)
	lastDay, err2 := time.ParseInLocation(time.DateOnly, b.EndDate, loc)
	if err1 != nil || err2 != nil || start.After(lastDay) || lastDay.After(time.Now()) {
		return nil, infraerrors.BadRequest("INVALID_TAG_BACKFILL_DATES", "请选择有效的日期范围，结束日期最晚为今天")
	}
	// Keep the exclusive calendar boundary even for today. The confirmation
	// snapshot limits membership to rows already committed at that point.
	b.Start, b.End = start, lastDay.AddDate(0, 0, 1)
	return repo.BackfillUsageTags(ctx, b, actor, expected)
}

func (s *UsageService) ChannelTagBackfills(ctx context.Context, beforeID int64) ([]UsageTagBackfill, error) {
	repo, err := s.adminChannelTags(ctx)
	if err != nil {
		return nil, err
	}
	return repo.ListUsageTagBackfills(ctx, beforeID)
}

func (s *UsageService) RevokeChannelTagBackfill(ctx context.Context, id, actor int64) error {
	repo, err := s.adminChannelTags(ctx)
	if err != nil {
		return err
	}
	if actor <= 0 {
		return ErrChannelTagDenied
	}
	if id <= 0 {
		return ErrUsageTagBatchNotFound
	}
	return repo.RevokeUsageTagBackfill(ctx, id, actor)
}
