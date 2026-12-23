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

type ChannelTagQualityQuery struct {
	StartDate, EndDate string
	Timezone, Model    string
	Breakdown          string
	ChannelTagID       *int64
}

// The interval covers complete calendar days in Timezone, with End exclusive.
// A non-nil ChannelTagID requests accounts for one tag. Zero means untagged.
type ChannelTagQualityFilter struct {
	Start, End   time.Time
	Timezone     string
	Model        string
	ChannelTagID *int64
}

type ChannelTagQualityReport struct {
	Models       []string               `json:"models"`
	Items        []ChannelTagQualityRow `json:"items"`
	Trend        []ChannelTagQualityRow `json:"trend"`
	Unattributed int64                  `json:"unattributed"`
}

type ChannelTagQualityRow struct {
	ChannelTagID        int64  `json:"channel_tag_id"`
	AccountID           int64  `json:"account_id,omitempty"`
	AccountName         string `json:"account_name,omitempty"`
	Day                 string `json:"day,omitempty"`
	AccountCount        int64  `json:"account_count"`
	Graded              int64  `json:"graded"`
	Passed              int64  `json:"passed"`
	Perfect             int64  `json:"perfect"`
	MatchedGraded       int64  `json:"matched_graded"`
	MatchedPassed       int64  `json:"matched_passed"`
	MatchedPerfect      int64  `json:"matched_perfect"`
	MatchedBatches      int64  `json:"matched_batches"`
	FingerprintDecided  int64  `json:"fingerprint_decided"`
	FingerprintDeviated int64  `json:"fingerprint_deviated"`
	Requests            int64  `json:"requests"`
	FailedRequests      int64  `json:"failed_requests"`
}

type UsageChannelTagQualityRepository interface {
	GetChannelTagQuality(ctx context.Context, f ChannelTagQualityFilter) (*ChannelTagQualityReport, error)
}

func (s *UsageService) ChannelTagQuality(ctx context.Context, q ChannelTagQualityQuery) (*ChannelTagQualityReport, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, ErrChannelTagDenied
	}
	if q.ChannelTagID != nil && *q.ChannelTagID < 0 {
		return nil, ErrChannelTagInvalid
	}
	if (q.ChannelTagID == nil && q.Breakdown != "") || (q.ChannelTagID != nil && q.Breakdown != "accounts") {
		return nil, infraerrors.BadRequest("INVALID_USAGE_BREAKDOWN", "Specify channel_tag_id and breakdown=accounts together")
	}
	loc, err := time.LoadLocation(q.Timezone)
	if err != nil || q.Timezone == "" || q.Timezone == "Local" {
		return nil, infraerrors.BadRequest("INVALID_TIMEZONE", "Invalid timezone")
	}
	start, startErr := time.ParseInLocation(time.DateOnly, q.StartDate, loc)
	lastDay, endErr := time.ParseInLocation(time.DateOnly, q.EndDate, loc)
	if startErr != nil || endErr != nil || start.After(lastDay) {
		return nil, infraerrors.BadRequest("INVALID_CHANNEL_TAG_QUALITY_DATES", "Invalid start_date or end_date")
	}
	if !utf8.ValidString(q.Model) || strings.ContainsRune(q.Model, 0) {
		return nil, infraerrors.BadRequest("INVALID_MODEL", "Invalid model")
	}
	repo, ok := s.usageRepo.(UsageChannelTagQualityRepository)
	if !ok {
		return nil, errors.New("channel tag quality unavailable")
	}
	// A calendar day can span 23 or 25 hours across a DST transition.
	return repo.GetChannelTagQuality(ctx, ChannelTagQualityFilter{
		Start: start, End: lastDay.AddDate(0, 0, 1), Timezone: q.Timezone,
		Model: q.Model, ChannelTagID: q.ChannelTagID,
	})
}
