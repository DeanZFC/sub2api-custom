package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var ErrCacheControlReportDenied = infraerrors.Forbidden("CACHE_CONTROL_REPORT_DENIED", "Cache control reports require full administrator access")

type CacheControlReportFilter struct {
	Start, End                 time.Time // Calendar days in the requested location, exclusive end.
	ChannelID, GroupID, UserID *int64    // Zero selects unassigned channels or groups.
	Model                      string
	BillingType                *int8
	ExactOnly                  bool
}

// Amounts are signed USD. A null sum with requests means none could be priced.
type CacheControlMetrics struct {
	CapRequests       int64    `json:"cap_requests"`
	CapTokens         int64    `json:"cap_tokens"`
	CapAmount         *float64 `json:"cap_amount"`
	FloorRequests     int64    `json:"floor_requests"`
	FloorTokens       int64    `json:"floor_tokens"`
	FloorAmount       *float64 `json:"floor_amount"`
	NetAmount         *float64 `json:"net_amount"`
	EstimatedRequests int64    `json:"estimated_requests"`
	UnpricedRequests  int64    `json:"unpriced_requests"`
}

type CacheControlRow struct {
	Key  string `json:"key"`
	Name string `json:"name,omitempty"`
	CacheControlMetrics
}

type CacheControlReport struct {
	Summary  CacheControlMetrics `json:"summary"`
	Days     []CacheControlRow   `json:"days"`
	Channels []CacheControlRow   `json:"channels"`
	Groups   []CacheControlRow   `json:"groups"`
	Models   []CacheControlRow   `json:"models"`
}

func (s *UsageService) CacheControlReport(ctx context.Context, f CacheControlReportFilter) (*CacheControlReport, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, ErrCacheControlReportDenied
	}
	if f.Start.IsZero() || !f.Start.Before(f.End) ||
		(f.UserID != nil && *f.UserID <= 0) || (f.GroupID != nil && *f.GroupID < 0) || (f.ChannelID != nil && *f.ChannelID < 0) ||
		(f.BillingType != nil && *f.BillingType != BillingTypeBalance && *f.BillingType != BillingTypeSubscription) ||
		!utf8.ValidString(f.Model) || strings.ContainsRune(f.Model, 0) {
		return nil, infraerrors.BadRequest("INVALID_CACHE_REPORT_FILTER", "Invalid cache control report filters")
	}
	type reportReader interface {
		GetCacheControlReport(context.Context, CacheControlReportFilter) (*CacheControlReport, error)
	}
	reader, ok := s.usageRepo.(reportReader)
	if !ok {
		return nil, errors.New("cache control report unavailable")
	}
	return reader.GetCacheControlReport(ctx, f)
}
