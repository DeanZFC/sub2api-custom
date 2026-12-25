//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUsageCacheControlReport(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	client := tx.Client()
	repo := newUsageLogRepositoryWithSQL(client, tx)
	user := mustCreateUser(t, client, &service.User{Email: "cache-report@test.com"})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, Key: "sk-cache-report", Name: "cache"})
	account := mustCreateAccount(t, client, &service.Account{Name: "cache-report"})
	group := mustCreateGroup(t, client, &service.Group{Name: "cache-report", Platform: service.PlatformOpenAI})
	_, err := tx.ExecContext(ctx, "INSERT INTO channels (id,name) VALUES (72001,'cache-channel')")
	require.NoError(t, err)
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	first := time.Date(2030, 3, 10, 0, 0, 0, 0, loc)
	second := first.AddDate(0, 0, 1)
	end := second.AddDate(0, 0, 1)
	filter := service.CacheControlReportFilter{Start: first, End: end, UserID: &user.ID}
	log := service.UsageLog{
		UserID: user.ID, APIKeyID: key.ID, AccountID: account.ID, ChannelID: new(int64(72001)), GroupID: &group.ID,
		Model: "mapped", RequestedModel: "public", RateMultiplier: .5, AccountStatsCost: new(999.0),
		InputCost: 1, CacheReadCost: .2, ActualCost: .6, BillingMode: new("token"),
	}
	write := func(at time.Time, upstream *int, billed int, delta *float64) {
		t.Helper()
		entry := log
		entry.CreatedAt, entry.UpstreamCacheReadTokens, entry.CacheReadTokens = at, upstream, billed
		entry.InputTokens, entry.CacheControlCostDelta = 100-billed, delta
		inserted, err := repo.Create(ctx, &entry)
		require.NoError(t, err)
		require.True(t, inserted)
	}
	write(first.Add(-time.Second), new(90), 50, new(10.0))
	write(end, new(90), 50, new(10.0))
	write(first, nil, 50, nil)
	write(first, new(50), 50, nil)
	write(first, new(90), 50, new(.8))
	write(second.Add(-time.Second), new(0), 50, new(-.25))
	write(second, new(80), 50, nil) // historical cap, +0.24
	log.ChannelID, log.GroupID, log.RequestedModel = nil, nil, ""
	log.BillingType = service.BillingTypeSubscription
	log.ServiceTierSurchargeWaived = true
	log.ServiceTierWaiver = &service.ServiceTierWaiver{InputCost: .5, CacheReadCost: .1}
	write(second, new(10), 50, nil) // historical floor, -0.16 after waiver
	write(second, new(20), 0, nil)  // missing cache unit price
	log.ActualCost = 0
	write(second, new(60), 50, new(0.0))

	report, err := repo.GetCacheControlReport(ctx, filter)
	require.NoError(t, err)
	s := report.Summary
	require.EqualValues(t, 4, s.CapRequests)
	require.EqualValues(t, 100, s.CapTokens)
	require.EqualValues(t, 2, s.FloorRequests)
	require.EqualValues(t, 90, s.FloorTokens)
	require.Equal(t, new(1.04), s.CapAmount)
	require.Equal(t, new(.41), s.FloorAmount)
	require.Equal(t, new(.63), s.NetAmount)
	require.EqualValues(t, 2, s.EstimatedRequests)
	require.EqualValues(t, 1, s.UnpricedRequests)
	require.Len(t, report.Days, 2)
	require.Equal(t, "2030-03-11", report.Days[0].Key)
	require.Equal(t, new(.55), report.Days[1].NetAmount)
	require.Len(t, report.Channels, 2)
	require.Equal(t, "cache-channel", report.Channels[0].Name)
	require.Equal(t, "0", report.Channels[1].Key)
	require.Equal(t, "cache-report", report.Groups[0].Name)
	require.Equal(t, "public", report.Models[0].Key)
	require.Equal(t, "mapped", report.Models[1].Key)

	filter.ExactOnly = true
	report, err = repo.GetCacheControlReport(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, new(.55), report.Summary.NetAmount)
	require.Equal(t, new(0.0), report.Days[0].CapAmount)
	require.Nil(t, report.Days[0].FloorAmount)
	require.Equal(t, s.CapTokens, report.Summary.CapTokens)
	filter.ChannelID, filter.GroupID = new(int64(0)), new(int64(0))
	filter.Model, filter.BillingType = "mapped", new(service.BillingTypeSubscription)
	report, err = repo.GetCacheControlReport(ctx, filter)
	require.NoError(t, err)
	require.EqualValues(t, 30, report.Summary.CapTokens)
	require.Equal(t, new(0.0), report.Summary.NetAmount)
	filter.BillingType = new(service.BillingTypeBalance)
	report, err = repo.GetCacheControlReport(ctx, filter)
	require.NoError(t, err)
	require.Empty(t, report.Days)
	require.Zero(t, report.Summary)
}
