package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/stretchr/testify/require"
)

type qqUsageReaderStub struct {
	rows    []UsageLog
	filters []usagestats.UsageLogFilters
	params  pagination.PaginationParams
	stats   *usagestats.UsageStats
	err     error
}

func (r *qqUsageReaderStub) ListWithFilters(_ context.Context, p pagination.PaginationParams, f usagestats.UsageLogFilters) ([]UsageLog, *pagination.PaginationResult, error) {
	r.params = p
	r.filters = append(r.filters, f)
	return r.rows, &pagination.PaginationResult{Total: 25}, r.err
}
func (r *qqUsageReaderStub) GetStatsWithFilters(_ context.Context, f usagestats.UsageLogFilters) (*usagestats.UsageStats, error) {
	r.filters = append(r.filters, f)
	return r.stats, r.err
}
func qqUsageQuery() qqbot.UsageRecordsQuery {
	end := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	return qqbot.UsageRecordsQuery{Start: end.Add(-8 * time.Hour), End: end, Page: 2}
}
func TestQQBotUsageRecordsEnforcesUserScopeAndRedactsInternals(t *testing.T) {
	private := "secret-upstream-provider"
	repo := &qqUsageReaderStub{stats: &usagestats.UsageStats{TotalRequests: 25, TotalActualCost: 1.25, TotalInputTokens: 120, TotalOutputTokens: 90}, rows: []UsageLog{{
		UserID: 42, APIKeyID: 100, AccountID: 900, RequestedModel: "requested-model", Model: "mapped-internal-model", UpstreamModel: &private,
		RequestID: "private-request", IPAddress: &private, SessionID: &private, UserAgent: &private, AccountRateMultiplier: func() *float64 { v := .0001; return &v }(),
		APIKey: &APIKey{ID: 100, UserID: 42, Name: "我的密钥", Key: "sk-full-private-secret"},
		User:   &User{ID: 42, Email: "private@example.test"}, Group: &Group{Name: "GPT Plus"},
		InputTokens: 50, OutputTokens: 40, CacheReadTokens: 20, CacheCreationTokens: 10, TotalCost: .1, ActualCost: .03, RateMultiplier: .3,
		CreatedAt: qqUsageQuery().End, RequestType: RequestTypeStream, BillingType: 1,
	}}}
	adapter := &qqBotUsageRecords{usage: repo}
	report, err := adapter.UsageRecords(context.Background(), 42, qqUsageQuery())
	require.NoError(t, err)
	require.Len(t, repo.filters, 2)
	require.Equal(t, repo.filters[0], repo.filters[1])
	require.Equal(t, int64(42), repo.filters[0].UserID)
	require.Zero(t, repo.filters[0].AccountID)
	require.Zero(t, repo.filters[0].APIKeyID)
	require.Equal(t, usagestats.ModelSourceRequested, repo.filters[0].ModelFilterSource)
	require.True(t, repo.filters[0].ExactTotal)
	require.Equal(t, 10, repo.params.PageSize)
	require.Equal(t, 2, repo.params.Page)
	require.Equal(t, "desc", repo.params.SortOrder)
	require.Equal(t, "created_at", repo.params.SortBy)
	require.Equal(t, qqUsageQuery().Start, *repo.filters[0].StartTime)
	require.Equal(t, qqUsageQuery().End, *repo.filters[0].EndTime)
	require.Equal(t, "requested-model", report.Rows[0].Model)
	require.Equal(t, "我的密钥", report.Rows[0].KeyName)
	require.Equal(t, "GPT Plus", report.Rows[0].GroupName)
	require.Equal(t, "流式", report.Rows[0].Type)
	require.Equal(t, "订阅", report.Rows[0].Billing)
	require.Equal(t, .03, report.Rows[0].Cost)
	require.Equal(t, 1.25, report.Cost)
	raw, err := json.Marshal(report)
	require.NoError(t, err)
	for _, secret := range []string{private, "mapped-internal-model", "sk-full-private-secret", "private@example.test", "private-request", "AccountID", "APIKeyID", "UserID"} {
		require.NotContains(t, string(raw), secret)
	}
}
func TestQQBotUsageRecordsRejectsUnscopedAndForeignRows(t *testing.T) {
	for _, user := range []int64{0, -1} {
		repo := &qqUsageReaderStub{}
		_, err := (&qqBotUsageRecords{usage: repo}).UsageRecords(context.Background(), user, qqUsageQuery())
		require.Error(t, err)
		require.Empty(t, repo.filters)
	}
	for _, q := range []qqbot.UsageRecordsQuery{{}, {Start: qqUsageQuery().Start, End: qqUsageQuery().End, Page: 1001}, {Start: qqUsageQuery().End.Add(-40 * 24 * time.Hour), End: qqUsageQuery().End, Page: 1}} {
		repo := &qqUsageReaderStub{}
		_, err := (&qqBotUsageRecords{usage: repo}).UsageRecords(context.Background(), 42, q)
		require.Error(t, err)
		require.Empty(t, repo.filters)
	}
	repo := &qqUsageReaderStub{rows: []UsageLog{{UserID: 99, Model: "other-user-record"}}}
	report, err := (&qqBotUsageRecords{usage: repo}).UsageRecords(context.Background(), 42, qqUsageQuery())
	require.Error(t, err)
	require.Nil(t, report)
	require.Len(t, repo.filters, 1)
}
func TestQQBotUsageRecordsLegacyModelsMissingStatsAndErrors(t *testing.T) {
	repo := &qqUsageReaderStub{stats: &usagestats.UsageStats{}, rows: []UsageLog{{UserID: 42, Model: "legacy", APIKey: &APIKey{UserID: 99, Name: "foreign-key-name"}}}}
	adapter := &qqBotUsageRecords{usage: repo}
	report, err := adapter.UsageRecords(context.Background(), 42, qqUsageQuery())
	require.NoError(t, err)
	require.Equal(t, "legacy", report.Rows[0].Model)
	require.Equal(t, "—", report.Rows[0].KeyName)
	repo.stats = nil
	_, err = adapter.UsageRecords(context.Background(), 42, qqUsageQuery())
	require.Error(t, err)
	repo.err = errors.New("private database failure")
	_, err = adapter.UsageRecords(context.Background(), 42, qqUsageQuery())
	require.Error(t, err)
}
