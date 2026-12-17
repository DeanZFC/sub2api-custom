//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestScheduledTestUsageIntegration(t *testing.T) {
	for _, source := range []string{"", "group_probe"} {
		name := source
		if name == "" {
			name = "scheduled_test"
		}
		t.Run(name, func(t *testing.T) { testSystemProbeUsageIntegration(t, source) })
	}
}

func testSystemProbeUsageIntegration(t *testing.T, source string) {
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	// The recorder commits its own transactions and the monitor updates shared
	// rollups. Run both against an isolated database within the test container.
	name := fmt.Sprintf("scheduled_usage_%d", suffix)
	_, err := integrationDB.ExecContext(ctx, "CREATE DATABASE "+pq.QuoteIdentifier(name))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(ctx, "DROP DATABASE "+pq.QuoteIdentifier(name))
		require.NoError(t, err)
	})
	dsn, err := url.Parse(integrationDatabaseDSN)
	require.NoError(t, err)
	dsn.Path = "/" + name
	db, err := sql.Open("postgres", dsn.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, ApplyMigrations(ctx, db))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	account := mustCreateAccount(t, client, &service.Account{Name: fmt.Sprintf("quality-usage-%d", suffix), Platform: service.PlatformOpenAI, Status: service.StatusActive})
	first := mustCreateGroup(t, client, &service.Group{Name: fmt.Sprintf("quality-first-%d", suffix), Platform: service.PlatformOpenAI})
	second := mustCreateGroup(t, client, &service.Group{Name: fmt.Sprintf("quality-second-%d", suffix), Platform: service.PlatformOpenAI})
	groups := []int64{first.ID, second.ID}
	endpoint, prefix := "/internal/channel-quality", "channel-quality:"
	if source == "group_probe" {
		// A group probe belongs only to the group that initiated it.
		groups = groups[:1]
		endpoint, prefix = "/internal/group-probe", "group-probe:"
	}
	repo := &qualityOperationsRepository{db: db}
	model := fmt.Sprintf("quality-model-%d", suffix)
	now := time.Now().UTC().Truncate(time.Second)
	input, output, cached := int64(100), int64(10), int64(40)
	tagID := int64(71)
	accountCost := 0.37
	for _, status := range []int{200, 502} {
		reservation, err := repo.ReserveQualityProbe(ctx, account.ID, 100, false, "")
		require.NoError(t, err)
		usage := service.ScheduledTestUsage{ChannelTagID: &tagID, Source: source, ReservationID: reservation.ID, AccountID: account.ID, Platform: service.PlatformOpenAI,
			GroupIDs: groups, Model: model, Stream: true, Tokens: service.UsageTokens{InputTokens: 60, OutputTokens: 10, CacheReadTokens: 40},
			Cost:             service.CostBreakdown{InputCost: 0.1, OutputCost: 0.2, CacheReadCost: 0.04, TotalCost: 0.34, ActualCost: 0.34, BillingMode: "token"},
			AccountStatsCost: &accountCost, AccountRateMultiplier: 0.25,
			Attempt: service.ScheduledTestRequestAttempt{StartedAt: now, HTTPStatus: status, ScheduledTestTokenUsage: service.ScheduledTestTokenUsage{InputTokens: &input, OutputTokens: &output, CacheReadTokens: &cached}}}
		if source == "group_probe" && status == 502 {
			// The downstream probe validator can reject a nominal HTTP 200.
			// It must produce one failure, never an additional success sample.
			usage.Attempt.HTTPStatus = 200
			usage.Attempt.FailureKind = "incomplete_stream"
		}
		require.NoError(t, repo.RecordScheduledTestUsage(ctx, usage))
		require.NoError(t, repo.RecordScheduledTestUsage(ctx, usage))
	}
	var count, failures int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM usage_logs WHERE account_id=$1 AND model=$2 AND user_id IS NULL AND api_key_id IS NULL AND actual_cost=0 AND inbound_endpoint=$3 AND request_id LIKE $4 AND stream AND request_type=2`, account.ID, model, endpoint, prefix+"%").Scan(&count))
	require.Equal(t, 2, count)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM ops_error_logs WHERE account_id=$1 AND model=$2 AND request_path=$3 AND request_id LIKE $4 AND user_id IS NULL AND api_key_id IS NULL`, account.ID, model, endpoint, prefix+"%").Scan(&failures))
	require.Equal(t, 1, failures)
	var id int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT id FROM usage_logs WHERE account_id=$1 AND model=$2 ORDER BY id LIMIT 1`, account.ID, model).Scan(&id))
	logs := newUsageLogRepositoryWithSQL(client, db)
	log, err := logs.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, &tagID, log.ChannelTagID)
	require.Equal(t, 0.34, log.TotalCost)
	require.Zero(t, log.ActualCost)
	require.Equal(t, &accountCost, log.AccountStatsCost)
	require.NotNil(t, log.AccountRateMultiplier)
	require.Equal(t, 0.25, *log.AccountRateMultiplier)
	require.NotNil(t, log.QualityUsage)
	require.Equal(t, input, *log.QualityUsage.InputTokens)
	require.Nil(t, log.QualityUsage.CacheCreationTokens)

	monitor := &channelMonitorV2Repository{db: db}
	start := now.Add(-time.Minute).Truncate(time.Minute)
	end := now.Add(2 * time.Minute).Truncate(time.Minute)
	// A single scheduled probe in two groups must count just once per query.
	for _, groupID := range groups {
		scope := UsageLogFilters{ChannelTagID: &tagID, GroupID: groupID, StartTime: &start, EndTime: &end}
		rows, err := logs.GetChannelTagUsage(ctx, scope, false)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.EqualValues(t, 2, rows[0].Requests)
		require.Zero(t, rows[0].ActualCost)
		totals, err := logs.GetStatsWithFilters(ctx, scope)
		require.NoError(t, err)
		require.Equal(t, rows[0].Requests, totals.TotalRequests)
		points, err := logs.GetUsageTrendWithUsageFilters(ctx, start, end, "day", scope)
		require.NoError(t, err)
		require.Len(t, points, 1)
		require.Equal(t, rows[0].Requests, points[0].Requests)
	}
	require.NoError(t, monitor.RecomputeRange(ctx, start, end))
	cfg := service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}}
	filter := service.ChannelMonitorV2Filter{Start: start, End: end, Bucket: time.Minute, RestrictGroups: true, AllowedGroupIDs: []int64{first.ID, second.ID}, Models: []string{model}, IncludeRecentRequests: true}
	matrix, err := monitor.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroupModel, true)
	require.NoError(t, err)
	require.Len(t, matrix.Items, len(groups))
	for _, item := range matrix.Items {
		require.EqualValues(t, 1, item.Metrics.SuccessRequests)
		require.EqualValues(t, 1, item.Metrics.ErrorRequests)
		require.Len(t, item.RecentRequests, 2)
	}
	platform, err := monitor.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatform, true)
	require.NoError(t, err)
	require.Len(t, platform.Items, 1)
	require.EqualValues(t, 1, platform.Items[0].Metrics.SuccessRequests)
	require.EqualValues(t, 1, platform.Items[0].Metrics.ErrorRequests)
	require.Len(t, platform.Items[0].RecentRequests, 2)
	filter.AllowedGroupIDs = []int64{second.ID}
	matrix, err = monitor.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroupModel, true)
	require.NoError(t, err)
	if source == "group_probe" {
		require.Empty(t, matrix.Items, "a probe must not appear in another group")
		for _, endpoint := range []any{nil, "/v1/chat/completions"} {
			_, err := db.ExecContext(ctx, `INSERT INTO usage_logs(account_id,model,inbound_endpoint) VALUES($1,$2,$3)`, account.ID, model, endpoint)
			var constraintErr *pq.Error
			require.ErrorAs(t, err, &constraintErr)
			require.Equal(t, "usage_logs_actor_check", constraintErr.Constraint)
		}
		// Recorded probes must not count as user traffic and suppress future
		// low-traffic probing, even when both successes and failures exist.
		var lastUser sql.NullTime
		var userRequests int64
		var consecutiveFailures bool
		require.NoError(t, db.QueryRowContext(ctx, groupProbeActivitySQL, first.ID, model, now.Add(-5*time.Minute), 1).Scan(&lastUser, &userRequests, &consecutiveFailures))
		require.False(t, lastUser.Valid)
		require.Zero(t, userRequests)
		require.False(t, consecutiveFailures)
		return
	}
	require.Len(t, matrix.Items, 1)
	require.EqualValues(t, 1, matrix.Items[0].Metrics.SuccessRequests)
	require.EqualValues(t, 1, matrix.Items[0].Metrics.ErrorRequests)
}
