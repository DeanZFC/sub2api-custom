package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/stretchr/testify/require"
)

type qualityReportRepo struct {
	UsageLogRepository
	filter ChannelTagQualityFilter
}

func (r *qualityReportRepo) GetChannelTagQuality(_ context.Context, f ChannelTagQualityFilter) (*ChannelTagQualityReport, error) {
	r.filter = f
	return &ChannelTagQualityReport{}, nil
}

func TestChannelTagQualityCalendarRange(t *testing.T) {
	for _, tc := range []struct {
		date, start, end string
	}{
		{"2025-03-09", "2025-03-09T00:00:00-05:00", "2025-03-10T00:00:00-04:00"},
		{"2025-11-02", "2025-11-02T00:00:00-04:00", "2025-11-03T00:00:00-05:00"},
	} {
		repo := &qualityReportRepo{}
		svc := NewUsageService(repo, nil, nil, nil)
		q := ChannelTagQualityQuery{StartDate: tc.date, EndDate: tc.date, Timezone: "America/New_York"}
		_, err := svc.ChannelTagQuality(context.Background(), q)
		require.NoError(t, err)
		require.Equal(t, tc.start, repo.filter.Start.Format(time.RFC3339))
		require.Equal(t, tc.end, repo.filter.End.Format(time.RFC3339))
		require.Equal(t, q.Timezone, repo.filter.Timezone)
		require.Nil(t, repo.filter.ChannelTagID)
	}
}

func TestChannelTagQualityServiceAccess(t *testing.T) {
	repo := &qualityReportRepo{}
	svc := NewUsageService(repo, nil, nil, nil)
	q := ChannelTagQualityQuery{StartDate: "2024-01-01", EndDate: "2026-03-01", Timezone: "UTC"}
	restricted := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{})
	_, err := svc.ChannelTagQuality(restricted, q)
	require.ErrorIs(t, err, ErrChannelTagDenied)
	require.Zero(t, repo.filter)
	full := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{Policy: adminaccess.Policy{FullAccess: true}})
	_, err = svc.ChannelTagQuality(full, q)
	require.NoError(t, err)
	require.Equal(t, "2026-03-02", repo.filter.End.Format(time.DateOnly))
}
