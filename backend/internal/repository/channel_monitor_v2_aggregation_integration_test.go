//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2SegmentedAggregationIntegration(t *testing.T) {
	dsn := os.Getenv("MIGRATION_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = integrationDatabaseDSN
	}
	require.NotEmpty(t, dsn, "integration PostgreSQL must be initialized")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer admin.Close()
	schema := fmt.Sprintf("channel_segments_%d", time.Now().UnixNano())
	_, err = admin.ExecContext(ctx, "CREATE SCHEMA "+pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	defer func() {
		_, err := admin.ExecContext(context.Background(), "DROP SCHEMA "+pq.QuoteIdentifier(schema)+" CASCADE")
		require.NoError(t, err)
	}()
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	db, err := sql.Open("postgres", parsed.String())
	require.NoError(t, err)
	defer db.Close()
	exec := func(t *testing.T, query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	for _, migration := range []string{"194_channel_monitor_v2.sql", "196_channel_monitor_v2_ignored_error_categories.sql", "198_channel_monitor_v2_health_thresholds.sql", "199_channel_monitor_v2_fixed_rollups.sql", "263_channel_monitor_v2_cache_eligibility.sql", "316_channel_monitor_output_tps.sql", "380_channel_monitor_v2_group_sources.sql", "411_channel_monitor_v2_cache_billing_delta.sql"} {
		raw, err := os.ReadFile("../../migrations/" + migration)
		require.NoError(t, err)
		exec(t, string(raw))
	}
	exec(t, `CREATE TABLE groups (id BIGINT,platform TEXT,name TEXT DEFAULT 'GPT-Pro',status TEXT DEFAULT 'active',deleted_at TIMESTAMPTZ,rate_multiplier NUMERIC DEFAULT 1);
CREATE TABLE accounts (id BIGINT,platform TEXT);
CREATE TABLE channel_quality_group_sets(id bigserial primary key, group_ids bigint[] unique);
CREATE TABLE usage_logs (upstream_cache_read_tokens INT, quality_group_set_id bigint, quality_usage jsonb,id BIGSERIAL,http_status smallint,created_at TIMESTAMPTZ,group_id BIGINT DEFAULT 8,account_id BIGINT DEFAULT 62,user_id BIGINT DEFAULT 7,api_key_id BIGINT DEFAULT 1,
 model TEXT DEFAULT 'model-a',requested_model TEXT,request_id TEXT,request_type INT DEFAULT 2,stream BOOLEAN DEFAULT true,openai_ws_mode BOOLEAN DEFAULT false,
 actual_cost NUMERIC DEFAULT 1,input_tokens BIGINT DEFAULT 10,output_tokens BIGINT DEFAULT 10,cache_creation_tokens BIGINT DEFAULT 0,cache_read_tokens BIGINT DEFAULT 90,
 first_token_ms INT DEFAULT 100,duration_ms INT DEFAULT 1100,image_count INT DEFAULT 0,video_count INT DEFAULT 0,image_output_tokens INT DEFAULT 0,
 billing_mode TEXT,inbound_endpoint TEXT,upstream_endpoint TEXT,native_compaction_v2 BOOLEAN DEFAULT false);
CREATE TABLE ops_error_logs (quality_group_set_id bigint,id BIGSERIAL,created_at TIMESTAMPTZ,group_id BIGINT DEFAULT 8,account_id BIGINT DEFAULT 62,user_id BIGINT DEFAULT 7,api_key_id BIGINT DEFAULT 1,
 request_id TEXT,client_request_id TEXT,request_type INT DEFAULT 2,stream BOOLEAN DEFAULT false,is_count_tokens BOOLEAN DEFAULT false,status_code INT DEFAULT 503,error_type TEXT DEFAULT 'upstream_error',
 platform TEXT DEFAULT 'openai',model TEXT DEFAULT 'model-a',requested_model TEXT,error_owner TEXT,error_source TEXT,upstream_status_code INT,
 error_message TEXT,upstream_error_message TEXT,upstream_error_detail TEXT,error_body TEXT,upstream_errors JSONB,error_phase TEXT,is_business_limited BOOLEAN DEFAULT false,
 duration_ms INT,time_to_first_token_ms BIGINT);
INSERT INTO groups VALUES (8,'openai'); INSERT INTO accounts VALUES (62,'openai');`)
	repo := &channelMonitorV2Repository{db: db}
	now := time.Now().UTC().Truncate(time.Minute)
	assertDaily := func(t *testing.T, day time.Time, successes, failures int64) {
		t.Helper()
		for _, table := range []string{"channel_monitor_v2_metrics_rollup", "channel_monitor_v2_user_metrics_rollup"} {
			var gotSuccess, gotFailure int64
			require.NoError(t, db.QueryRowContext(ctx, `SELECT success_requests,error_requests FROM `+table+` WHERE bucket_seconds=86400 AND bucket_start=$1`, day).Scan(&gotSuccess, &gotFailure))
			require.Equal(t, successes, gotSuccess, table)
			require.Equal(t, failures, gotFailure, table)
		}
	}
	reset := func(t *testing.T) {
		t.Helper()
		exec(t, `TRUNCATE usage_logs,ops_error_logs,channel_monitor_v2_metrics_1m,channel_monitor_v2_user_metrics_1m,channel_monitor_v2_latency_histograms_1m,channel_monitor_v2_error_metrics_1m,channel_monitor_v2_metrics_rollup,channel_monitor_v2_user_metrics_rollup,channel_monitor_v2_latency_histograms_rollup,channel_monitor_v2_error_metrics_rollup`)
		exec(t, `UPDATE channel_monitor_v2_watermarks SET backfill_cursor=NULL,data_through=NULL,usage_coverage_start=NULL,error_coverage_start=NULL`)
	}

	t.Run("channel cards use the Ops median for each dimension and time bucket", func(t *testing.T) {
		reset(t)
		start := now.Add(-time.Hour).Truncate(time.Hour)
		end := start.Add(15 * time.Minute)
		exec(t, `INSERT INTO usage_logs(created_at,model,output_tokens,duration_ms,first_token_ms)
 SELECT $1::timestamptz + d.minute*interval '1 minute', 'astra', d.tokens, d.duration, d.ttft
 FROM (VALUES (0,245,9048,8977),(1,263,8474,8246),(2,195,7342,7335),
              (3,278,9595,9554),(4,149,6720,6713),(5,419,10626,10517)) d(minute,tokens,duration,ttft)`, start)
		ops, err := (&opsRepository{db: db}).queryOutputTPS(ctx, &service.OpsDashboardFilter{StartTime: start, EndTime: end})
		require.NoError(t, err)
		require.EqualValues(t, 6, ops.SampleCount)
		exec(t, `INSERT INTO usage_logs(created_at,model,output_tokens,duration_ms,first_token_ms,group_id)
 VALUES ($1,'sol',100,1000,NULL,8), ($1,'astra',9000,1000,NULL,9)`, start)
		require.NoError(t, repo.RecomputeRange(ctx, start, end))
		// Old rollups must never leak into either the window or bucket percentile.
		exec(t, `UPDATE channel_monitor_v2_metrics_rollup SET tps_output_tokens=1549,tps_generation_ms=463,tps_samples=6`)
		cfg := service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}}
		filter := service.ChannelMonitorV2Filter{Start: start, End: end, Bucket: 5 * time.Minute, RestrictGroups: true, AllowedGroupIDs: []int64{8}}
		group, err := repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroup, true)
		require.NoError(t, err)
		require.Len(t, group.Items, 1)
		require.EqualValues(t, 7, group.Items[0].Metrics.TPSSamples)
		require.InDelta(t, 278000.0/9595, *group.Items[0].Metrics.OutputTPS, 1e-8)

		filter.Models = []string{"astra"}
		matrix, err := repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroupModel, true)
		require.NoError(t, err)
		require.Len(t, matrix.Items, 1)
		row := matrix.Items[0]
		require.Equal(t, "astra", row.Model)
		require.EqualValues(t, 6, row.Metrics.TPSSamples)
		require.Equal(t, ops.P50, row.Metrics.OutputTPS)
		require.InDelta(t, 28.02561545, *row.Metrics.OutputTPS, 1e-8)
		require.Len(t, row.Buckets, 2)
		require.InDelta(t, 245000.0/9048, *row.Buckets[0].Metrics.OutputTPS, 1e-8)
		require.InDelta(t, 419000.0/10626, *row.Buckets[1].Metrics.OutputTPS, 1e-8)

		snap, err := repo.GetSnapshot(ctx, filter, cfg, true)
		require.NoError(t, err)
		require.Equal(t, row.Metrics.OutputTPS, snap.Metrics.OutputTPS)
		require.Equal(t, row.Buckets[0].Metrics.OutputTPS, snap.Trend[0].Metrics.OutputTPS)
		models, err := repo.GetModels(ctx, filter, cfg, true)
		require.NoError(t, err)
		require.Len(t, models.Items, 1)
		require.Equal(t, row.Metrics.OutputTPS, models.Items[0].Metrics.OutputTPS)

		exec(t, `CREATE TABLE users(id BIGINT PRIMARY KEY,email TEXT, username TEXT)`)
		users, err := repo.GetUsers(ctx, filter, cfg, true)
		require.NoError(t, err)
		require.Len(t, users.Items, 1)
		require.Equal(t, row.Metrics.OutputTPS, users.Items[0].Metrics.OutputTPS)
		exec(t, `DELETE FROM usage_logs`)
		matrix, err = repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroupModel, true)
		require.NoError(t, err)
		require.Len(t, matrix.Items, 1)
		require.EqualValues(t, 6, matrix.Items[0].Metrics.SuccessRequests)
		require.Nil(t, matrix.Items[0].Metrics.OutputTPS)
	})

	t.Run("admin and customer cache rates retain separate counts and health after rollup", func(t *testing.T) {
		reset(t)
		start := now.Add(-time.Hour).Truncate(time.Hour)
		end := start.Add(5 * time.Minute)
		exec(t, `CREATE TABLE IF NOT EXISTS users(id BIGINT PRIMARY KEY, email TEXT, username TEXT)`)
		exec(t, `INSERT INTO usage_logs(created_at,request_id,input_tokens,cache_read_tokens,upstream_cache_read_tokens) VALUES
 ($1,'capped',80,20,90), ($1,'floor',60,40,0), ($1,'unchanged',10,90,NULL)`, start)
		require.NoError(t, repo.RecomputeRange(ctx, start, end))
		// Only the minute facts and fixed rollups remain. Neither viewer should
		// need the original usage rows to determine their cache hit rate.
		exec(t, `DELETE FROM usage_logs`)
		cfg := service.ChannelMonitorV2Config{
			Platforms:        []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}},
			HealthThresholds: service.DefaultChannelMonitorV2HealthThresholds(),
		}
		cfg.HealthThresholds.MinimumSample = 1
		cfg.HealthThresholds.WarningCacheRate = 0.55
		cfg.HealthThresholds.CriticalCacheRate = 0.25
		for _, bucket := range []time.Duration{time.Minute, 5 * time.Minute} {
			filter := service.ChannelMonitorV2Filter{Start: start, End: end, Bucket: bucket}
			for _, tc := range []struct {
				admin  bool
				reads  int64
				health string
			}{
				{true, 180, "healthy"},
				{false, 150, "warning"},
			} {
				check := func(metric service.ChannelMonitorV2Metric) {
					t.Helper()
					require.Equal(t, tc.reads, metric.CacheReadTokens)
					require.Equal(t, 300-tc.reads, metric.InputTokens)
					require.EqualValues(t, 330, metric.TokenCount)
					require.Equal(t, float64(tc.reads)/300, metric.CacheRate)
				}
				matrix, err := repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroup, tc.admin)
				require.NoError(t, err)
				require.Len(t, matrix.Items, 1)
				check(matrix.Items[0].Metrics)
				require.Equal(t, tc.health, matrix.Items[0].Health.Cache)
				require.Len(t, matrix.Items[0].Buckets, 1)
				check(matrix.Items[0].Buckets[0].Metrics)
				require.Equal(t, tc.health, matrix.Items[0].Buckets[0].Health.Cache)
				snapshot, err := repo.GetSnapshot(ctx, filter, cfg, tc.admin)
				require.NoError(t, err)
				check(snapshot.Metrics)
				require.Equal(t, tc.health, snapshot.Health.Cache)
				models, err := repo.GetModels(ctx, filter, cfg, tc.admin)
				require.NoError(t, err)
				require.Len(t, models.Items, 1)
				check(models.Items[0].Metrics)
				users, err := repo.GetUsers(ctx, filter, cfg, tc.admin)
				require.NoError(t, err)
				require.Len(t, users.Items, 1)
				check(users.Items[0].Metrics)
			}
		}
	})

	t.Run("upgrade rebuilds the health strip with streaming and websocket traffic only", func(t *testing.T) {
		reset(t)
		start := now.Add(-2 * time.Hour).Truncate(time.Hour)
		second := start.Add(5 * time.Minute)
		end := second.Add(5 * time.Minute)
		// Seed mixed historical metrics, including latency and error buckets.
		exec(t, `INSERT INTO usage_logs(created_at,request_id) VALUES ($1,'sync'),($2,'ws')`, start, second)
		exec(t, `INSERT INTO ops_error_logs(created_at,request_id) VALUES ($1,'sync-error'),($2,'stream-error')`, start, second)
		require.NoError(t, repo.RecomputeRange(ctx, start, end))
		exec(t, `UPDATE usage_logs SET request_type=CASE WHEN request_id='ws' THEN 3 ELSE 1 END, stream=false;
UPDATE ops_error_logs SET request_type=CASE WHEN request_id='sync-error' THEN 1 END, stream=true;
CREATE TABLE group_probes(last_user_at timestamptz);
INSERT INTO group_probes VALUES(now())`)
		raw, err := os.ReadFile("../../migrations/367_channel_monitor_v2_streaming_requests.sql")
		require.NoError(t, err)
		exec(t, string(raw))
		watermark, err := repo.GetAggregationWatermark(ctx)
		require.NoError(t, err)
		require.False(t, watermark.HasData)
		for _, tier := range []string{"1m", "rollup"} {
			for _, kind := range []string{"metrics", "user_metrics", "latency_histograms", "error_metrics"} {
				var count int
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM channel_monitor_v2_"+kind+"_"+tier).Scan(&count))
				require.Zero(t, count, "%s %s", tier, kind)
			}
		}
		require.NoError(t, repo.RecomputeRange(ctx, start, end))
		cfg := service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}}
		filter := service.ChannelMonitorV2Filter{Start: start, End: end, Bucket: 5 * time.Minute}
		matrix, err := repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroup, true)
		require.NoError(t, err)
		require.Len(t, matrix.Items, 1)
		require.Len(t, matrix.Items[0].Buckets, 1, "the sync-only interval must have no health sample")
		bucket := matrix.Items[0].Buckets[0]
		require.True(t, bucket.BucketStart.Equal(second))
		require.EqualValues(t, 1, bucket.Metrics.SuccessRequests)
		require.EqualValues(t, 1, bucket.Metrics.ErrorRequests)
		require.EqualValues(t, 1, bucket.Metrics.TTFT.SampleCount)
		require.EqualValues(t, 1, bucket.Metrics.TPSSamples)
		details, err := repo.loadErrorDetails(ctx, filter, cfg)
		require.NoError(t, err)
		require.Len(t, details["internal"], 1)
		require.EqualValues(t, 1, details["internal"][0].Count)
	})

	t.Run("local session block does not create a model or affect group health", func(t *testing.T) {
		reset(t)
		start := now.Add(-24 * time.Hour).Truncate(time.Hour)
		end := start.Add(time.Hour)
		exec(t, `INSERT INTO ops_error_logs(created_at,request_id,model,account_id,status_code,error_type,error_source) VALUES
 ($1,'blocked','deepseek-v4.1-flash',NULL,403,'cyber_policy_session_blocked','gateway_local'),
 ($1,'forbidden','gpt-test',62,403,'permission_error','upstream_http'),
 ($1,'policy','gpt-test',62,200,'cyber_policy','upstream_http')`, start)
		exec(t, `INSERT INTO usage_logs(created_at,request_id,model) VALUES ($1,'success','gpt-test')`, start)
		// A stale aggregate from the previous version must disappear on replay.
		exec(t, `INSERT INTO channel_monitor_v2_metrics_rollup(bucket_start,bucket_seconds,platform,group_id,model,error_requests)
 VALUES ($1,3600,'openai',8,'deepseek-v4.1-flash',1)`, start)
		require.NoError(t, repo.RecomputeRange(ctx, start, end))

		cfg := service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}}
		filter := service.ChannelMonitorV2Filter{Start: start, End: end, Bucket: time.Hour}
		for _, by := range []service.ChannelMonitorV2GroupBy{service.ChannelMonitorV2GroupByPlatformGroup, service.ChannelMonitorV2GroupByPlatformGroupModel} {
			matrix, err := repo.GetMatrix(ctx, filter, cfg, by, true)
			require.NoError(t, err)
			require.Len(t, matrix.Items, 1)
			row := matrix.Items[0]
			if by == service.ChannelMonitorV2GroupByPlatformGroupModel {
				require.Equal(t, "gpt-test", row.Model)
			}
			require.EqualValues(t, 1, row.Metrics.SuccessRequests)
			require.EqualValues(t, 2, row.Metrics.ErrorRequests)
		}
		details, err := repo.loadErrorDetails(ctx, filter, cfg)
		require.NoError(t, err)
		require.Len(t, details["upstream_forbidden"], 1)
		require.Equal(t, "gpt-test", details["upstream_forbidden"][0].Model)
		require.Len(t, details["content_policy"], 1)
	})

	t.Run("upgrade removes proven block-only history and keeps mixed buckets and audit logs", func(t *testing.T) {
		reset(t)
		day := now.Truncate(24 * time.Hour).Add(-24 * time.Hour)
		end := day.Add(24 * time.Hour)
		exec(t, `INSERT INTO ops_error_logs(created_at,request_id,model,status_code,error_type,error_source,account_id) VALUES
 ($1,'blocked','foreign-model',403,'cyber_policy_session_blocked','gateway_local',NULL),
 ($1,'blocked','foreign-model',403,'cyber_policy_session_blocked','gateway_local',NULL),
 ($1,'mixed-block','mixed-model',403,'cyber_policy_session_blocked','gateway_local',NULL),
 ($1,'denied','provider-model',403,'provider_error','upstream_http',62),
 ($1,'outage','mixed-model',503,'provider_error','upstream_http',62),
 ($1,'ambiguous-block','two-403s',403,'cyber_policy_session_blocked','gateway_local',NULL),
 ($1,'ambiguous-upstream','two-403s',403,'provider_error','upstream_http',62)`, day)
		exec(t, `INSERT INTO usage_logs(created_at,request_id,model) VALUES ($1,'ok','mixed-model')`, day)
		// Reproduce the persisted counters produced by the old error predicate.
		legacy := strings.Replace(channelMonitorV2ErrorAggregationSQL, channelMonitorV2FailureSQL("current_error"),
			"(current_error.status_code >= 400 OR current_error.error_type = 'cyber_policy')", 1)
		exec(t, fmt.Sprintf(channelMonitorV2UsageMetricsSQL, channelMonitorV2PlatformSQL, channelMonitorV2ModelSQL), day, end)
		exec(t, fmt.Sprintf(channelMonitorV2UserMetricsSQL, channelMonitorV2PlatformSQL, channelMonitorV2ModelSQL), day, end)
		exec(t, legacy, day, end)
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		require.NoError(t, repo.recomputeFixedRollups(ctx, tx, day, end))
		require.NoError(t, tx.Commit())
		exec(t, `UPDATE channel_monitor_v2_watermarks SET data_through=$1`, end)

		raw, err := os.ReadFile("../../migrations/362_channel_monitor_v2_local_session_blocks.sql")
		require.NoError(t, err)
		countRows := func(table, model string) int {
			t.Helper()
			var count int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE model=$1", model).Scan(&count))
			return count
		}
		for _, suffix := range []string{"1m", "rollup"} {
			require.Positive(t, countRows("channel_monitor_v2_metrics_"+suffix, "foreign-model"))
		}
		for i := 0; i < 2; i++ {
			exec(t, string(raw))
			for _, kind := range []string{"metrics", "user_metrics", "error_metrics"} {
				for _, suffix := range []string{"1m", "rollup"} {
					table := "channel_monitor_v2_" + kind + "_" + suffix
					require.Zero(t, countRows(table, "foreign-model"), table)
					require.Positive(t, countRows(table, "mixed-model"), table)
					require.Positive(t, countRows(table, "provider-model"), table)
					if kind != "error_metrics" {
						for model, expected := range map[string]int{"mixed-model": 1, "two-403s": 2} {
							var errors int
							require.NoError(t, db.QueryRowContext(ctx, "SELECT max(error_requests) FROM "+table+" WHERE model=$1", model).Scan(&errors))
							require.Equal(t, expected, errors, table, model)
						}
					}
				}
			}
			require.Equal(t, 2, countRows("ops_error_logs", "foreign-model"))
		}
	})

	t.Run("small historical slices accumulate all daily metrics without double counting", func(t *testing.T) {
		reset(t)
		day := now.Add(-10 * 24 * time.Hour).Truncate(24 * time.Hour)
		exec(t, `UPDATE channel_monitor_v2_watermarks SET backfill_cursor=$1`, day.Add(24*time.Hour))
		exec(t, `INSERT INTO usage_logs(created_at,request_id) VALUES ($1::timestamptz+INTERVAL '23 hours 10 minutes','late'),($1::timestamptz+INTERVAL '22 hours 10 minutes','early')`, day)
		exec(t, `INSERT INTO ops_error_logs(created_at,request_id) VALUES ($1::timestamptz+INTERVAL '22 hours 20 minutes','failed')`, day)
		require.NoError(t, repo.RecomputeRange(ctx, day.Add(23*time.Hour), day.Add(24*time.Hour)))
		assertDaily(t, day, 1, 0)
		for i := 0; i < 2; i++ {
			require.NoError(t, repo.RecomputeRange(ctx, day.Add(22*time.Hour), day.Add(23*time.Hour)))
			assertDaily(t, day, 2, 1)
			var reads, input, histograms, errors int64
			require.NoError(t, db.QueryRowContext(ctx, `SELECT input_tokens,cache_read_tokens FROM channel_monitor_v2_metrics_rollup WHERE bucket_seconds=86400 AND bucket_start=$1`, day).Scan(&input, &reads))
			require.EqualValues(t, 20, input)
			require.EqualValues(t, 180, reads)
			require.NoError(t, db.QueryRowContext(ctx, `SELECT SUM(sample_count) FROM channel_monitor_v2_latency_histograms_rollup WHERE bucket_seconds=86400 AND bucket_start=$1 AND user_id=0 AND metric='ttft'`, day).Scan(&histograms))
			require.EqualValues(t, 2, histograms)
			require.NoError(t, db.QueryRowContext(ctx, `SELECT SUM(error_requests) FROM channel_monitor_v2_error_metrics_rollup WHERE bucket_seconds=86400 AND bucket_start=$1`, day).Scan(&errors))
			require.EqualValues(t, 1, errors)
		}
	})

	t.Run("a midnight tail refresh preserves the open daily bucket", func(t *testing.T) {
		reset(t)
		day := now.Truncate(24 * time.Hour)
		exec(t, `INSERT INTO channel_monitor_v2_metrics_rollup(bucket_start,bucket_seconds,platform,group_id,model,success_requests) VALUES ($1,86400,'openai',8,'model-a',7)`, day)
		exec(t, `INSERT INTO channel_monitor_v2_user_metrics_rollup(bucket_start,bucket_seconds,platform,group_id,model,user_id,success_requests) VALUES ($1,86400,'openai',8,'model-a',7,7)`, day)
		exec(t, `INSERT INTO usage_logs(created_at,request_id) VALUES ($1::timestamptz+INTERVAL '1 minute','midnight')`, day)
		require.NoError(t, repo.RecomputeRange(ctx, day, day.Add(10*time.Minute)))
		assertDaily(t, day, 7, 0)
		var count int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT SUM(success_requests) FROM channel_monitor_v2_metrics_1m`).Scan(&count))
		require.Equal(t, 1, count)
	})

	t.Run("finishing bootstrap keeps completed daily totals after minute facts expire", func(t *testing.T) {
		reset(t)
		cutoff := channelMonitorV2RetentionCutoff(now, channelMonitorV2RetentionMax)
		day := cutoff.Truncate(24 * time.Hour).Add(24 * time.Hour)
		exec(t, `UPDATE channel_monitor_v2_watermarks SET backfill_cursor=$1`, day.Add(24*time.Hour))
		exec(t, `INSERT INTO usage_logs(created_at,request_id) VALUES ($1::timestamptz+INTERVAL '23 hours 10 minutes','last-day-late'),($1::timestamptz+INTERVAL '22 hours 10 minutes','last-day-early')`, day)
		require.NoError(t, repo.RecomputeRange(ctx, day.Add(23*time.Hour), day.Add(24*time.Hour)))
		require.NoError(t, repo.RecomputeRange(ctx, day.Add(22*time.Hour), day.Add(23*time.Hour)))
		assertDaily(t, day, 2, 0)
		exec(t, `UPDATE channel_monitor_v2_watermarks SET backfill_cursor=$1`, cutoff.Add(15*time.Minute))
		require.NoError(t, repo.RecomputeRange(ctx, cutoff, cutoff.Add(15*time.Minute)))
		var facts int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_monitor_v2_metrics_1m WHERE bucket_start >= $1 AND bucket_start < $2`, day, day.Add(24*time.Hour)).Scan(&facts))
		require.Equal(t, 2, facts, "the final bootstrap transaction must retain source facts until its rollups commit")
		assertDaily(t, day, 2, 0)
		require.NoError(t, repo.RecomputeRange(ctx, now.Add(-10*time.Minute), now))
		require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_monitor_v2_metrics_1m WHERE bucket_start >= $1 AND bucket_start < $2`, day, day.Add(24*time.Hour)).Scan(&facts))
		require.Zero(t, facts)
		assertDaily(t, day, 2, 0)
		// Raw history may also have expired. A later partial replay must not
		// replace the only surviving complete aggregate with zero/partial data.
		exec(t, `DELETE FROM usage_logs WHERE created_at >= $1 AND created_at < $2`, day, day.Add(24*time.Hour))
		require.NoError(t, repo.RecomputeRange(ctx, day.Add(23*time.Hour), day.Add(24*time.Hour)))
		assertDaily(t, day, 2, 0)
	})

	t.Run("display group includes historical source traffic and a shared probe once", func(t *testing.T) {
		reset(t)
		start := now.Add(-3 * time.Hour).Truncate(time.Hour)
		end := start.Add(5 * time.Minute)
		exec(t, `INSERT INTO groups(id, platform, name, rate_multiplier)
 VALUES (12, 'openai', 'Private discount', 0.5), (14, 'openai', 'Unrelated', 2);
 INSERT INTO channel_quality_group_sets(id, group_ids) VALUES (5, '{8,12}');
 CREATE TABLE IF NOT EXISTS users(id BIGINT PRIMARY KEY, email TEXT, username TEXT)`)
		exec(t, `INSERT INTO usage_logs(created_at, request_id, group_id, user_id, output_tokens)
 VALUES ($1, 'regular', 8, 71, 10), ($1, 'discount', 12, 72, 30), ($1, 'other', 14, 74, 1000)`, start)
		exec(t, `INSERT INTO usage_logs(created_at, request_id, group_id, quality_group_set_id, api_key_id, user_id, http_status)
 VALUES ($1, 'shared-probe', NULL, 5, NULL, NULL, 200)`, start)
		exec(t, `INSERT INTO ops_error_logs(created_at, request_id, group_id, user_id, error_message)
 VALUES ($1, 'discount-failure', 12, 72, 'source error detail')`, start)
		require.NoError(t, repo.RecomputeRange(ctx, start, end))

		cfg := service.ChannelMonitorV2Config{
			Platforms:    []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}},
			GroupIDs:     []int64{8},
			GroupSources: map[int64][]int64{8: {12}},
		}
		filter := service.ChannelMonitorV2Filter{
			Start: start, End: end, Bucket: 5 * time.Minute,
			RestrictGroups: true, AllowedGroupIDs: []int64{8}, IncludeRecentRequests: true,
		}
		for _, bucket := range []time.Duration{time.Minute, 5 * time.Minute} {
			filter.Bucket = bucket
			matrix, err := repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroupModel, false)
			require.NoError(t, err)
			require.Len(t, matrix.Items, 1)
			row := matrix.Items[0]
			require.EqualValues(t, 8, *row.GroupID)
			require.Equal(t, "GPT-Pro", row.GroupName)
			require.Equal(t, 1.0, *row.GroupRateMultiplier)
			require.EqualValues(t, 3, row.Metrics.SuccessRequests)
			require.EqualValues(t, 1, row.Metrics.ErrorRequests)
			require.Equal(t, 0.25, row.Metrics.ErrorRate)
			require.EqualValues(t, 3, row.Metrics.TTFT.SampleCount)
			require.EqualValues(t, 3, row.Metrics.TPSSamples)
			require.Len(t, row.Buckets, 1)
			require.EqualValues(t, 4, row.Buckets[0].Metrics.RequestCount)
			require.Len(t, row.RecentRequests, 4)
			for _, req := range row.RecentRequests {
				require.Nil(t, req.Error)
			}
		}
		pickerFilter := filter
		pickerFilter.GroupOutcomesOnly = true
		picker, err := repo.GetMatrix(ctx, pickerFilter, cfg, service.ChannelMonitorV2GroupByPlatformGroup, false)
		require.NoError(t, err)
		require.Empty(t, picker.Items)
		require.Len(t, picker.GroupOutcomes, 1)
		require.Len(t, picker.GroupOutcomes[8], 20)
		require.Equal(t, service.ChannelMonitorV2OutcomeSegment{Count: 4, Passed: 3}, picker.GroupOutcomes[8][0])
		dims, err := repo.GetDimensions(ctx, filter, cfg)
		require.NoError(t, err)
		require.Len(t, dims.Groups, 1)
		require.EqualValues(t, 8, dims.Groups[0].ID)
		require.EqualValues(t, 4, dims.Groups[0].RequestCount)
		require.EqualValues(t, 4, dims.Platforms[0].RequestCount)
		users, err := repo.GetUsers(ctx, filter, cfg, false)
		require.NoError(t, err)
		require.Len(t, users.Items, 1)
		require.EqualValues(t, 71, *users.Items[0].UserID)

		errors, err := repo.GetErrors(ctx, filter, cfg, false)
		require.NoError(t, err)
		require.Len(t, errors.Items, 1)
		require.EqualValues(t, 1, errors.Items[0].Count)
		require.Empty(t, errors.Items[0].Details)
		cfg.IgnoredErrorCategories = []string{errors.Items[0].Category}
		matrix, err := repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroup, false)
		require.NoError(t, err)
		require.Len(t, matrix.Items, 1)
		require.Zero(t, matrix.Items[0].Metrics.ErrorRate)
		require.Zero(t, matrix.Items[0].Buckets[0].Metrics.ErrorRate)

		cfg.GroupIDs = nil // In all-groups mode the source is still hidden.
		filter.AllowedGroupIDs = []int64{12}
		matrix, err = repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroup, false)
		require.NoError(t, err)
		require.Empty(t, matrix.Items)
		filter.RestrictGroups = false
		dims, err = repo.GetDimensions(ctx, filter, cfg)
		require.NoError(t, err)
		require.Len(t, dims.Groups, 2)
		require.EqualValues(t, 5, dims.Platforms[0].RequestCount)
		filter.GroupIDs = []int64{12}
		matrix, err = repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformGroup, true)
		require.NoError(t, err)
		require.Empty(t, matrix.Items)
		filter.GroupIDs = []int64{8}
		cfg.GroupSources = nil // Removing the rule restores the original historical totals.
		snapshot, err := repo.GetSnapshot(ctx, filter, cfg, true)
		require.NoError(t, err)
		require.EqualValues(t, 2, snapshot.Metrics.RequestCount)
	})

	t.Run("persist and validate monitor group sources", func(t *testing.T) {
		exec(t, `INSERT INTO groups(id, platform, deleted_at) VALUES
			(201, 'openai', NULL), (202, 'openai', NULL), (203, 'grok', NULL), (204, 'openai', NOW())`)
		svc := service.NewChannelMonitorV2Service(repo)
		cfg, err := svc.GetConfig(ctx)
		require.NoError(t, err)
		require.Empty(t, cfg.GroupSources)
		cfg.GroupIDs = []int64{202}
		cfg.GroupSources = map[int64][]int64{202: {201}}
		saved, err := svc.UpdateConfig(ctx, *cfg, cfg.Version, 7)
		require.NoError(t, err)
		require.Equal(t, cfg.GroupSources, saved.GroupSources)
		reloaded, err := svc.GetConfig(ctx)
		require.NoError(t, err)
		require.Equal(t, saved, reloaded)
		saved.GroupSources = nil // Legacy client omitted the field.
		saved, err = svc.UpdateConfig(ctx, *saved, saved.Version, 7)
		require.NoError(t, err)
		require.Equal(t, cfg.GroupSources, saved.GroupSources)
		for _, source := range []int64{203, 204, 999} {
			input := *saved
			input.GroupSources = map[int64][]int64{202: {source}}
			_, err = svc.UpdateConfig(ctx, input, input.Version, 7)
			require.ErrorIs(t, err, service.ErrChannelMonitorV2InvalidConfig)
		}
		saved.GroupSources = map[int64][]int64{}
		_, err = svc.UpdateConfig(ctx, *saved, cfg.Version, 7)
		require.ErrorIs(t, err, service.ErrChannelMonitorV2ConfigConflict)
		_, err = svc.UpdateConfig(ctx, *saved, saved.Version, 7)
		require.NoError(t, err)
		reloaded, err = svc.GetConfig(ctx)
		require.NoError(t, err)
		require.Empty(t, reloaded.GroupSources)
	})
}
