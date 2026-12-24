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

func TestChannelMonitorV2StreamingCacheRateIntegration(t *testing.T) {
	dsn := os.Getenv("MIGRATION_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = integrationDatabaseDSN
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer admin.Close()
	schema := fmt.Sprintf("channel_cache_%d", time.Now().UnixNano())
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
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	for _, migration := range []string{"194_channel_monitor_v2.sql", "199_channel_monitor_v2_fixed_rollups.sql", "263_channel_monitor_v2_cache_eligibility.sql"} {
		raw, err := os.ReadFile("../../migrations/" + migration)
		require.NoError(t, err)
		exec(string(raw))
	}
	applyMetricMigrations := func() {
		for _, migration := range []string{"316_channel_monitor_output_tps.sql", "411_channel_monitor_v2_cache_billing_delta.sql"} {
			raw, err := os.ReadFile("../../migrations/" + migration)
			require.NoError(t, err)
			exec(string(raw))
		}
	}
	t.Run("TPS and billing delta migrations preserve retained history without original logs", func(t *testing.T) {
		historical := time.Now().UTC().Add(-60 * 24 * time.Hour).Truncate(time.Hour)
		tables := []string{"channel_monitor_v2_metrics_1m", "channel_monitor_v2_user_metrics_1m", "channel_monitor_v2_metrics_rollup", "channel_monitor_v2_user_metrics_rollup"}
		before := make(map[string]string)
		for _, table := range tables {
			columns, values := "", ""
			if strings.Contains(table, "user_metrics") {
				columns, values = columns+",user_id", values+",7"
			}
			if strings.HasSuffix(table, "_rollup") {
				columns, values = columns+",bucket_seconds", values+",86400"
			}
			exec(`INSERT INTO `+table+`(bucket_start,platform,group_id,model,success_requests,error_requests,input_tokens,cache_read_tokens`+columns+`)
 VALUES($1,'openai',8,'historical',10,3,1000,700`+values+`)`, historical)
			var encoded string
			require.NoError(t, db.QueryRowContext(ctx, `SELECT to_jsonb(m)::text FROM `+table+` m`).Scan(&encoded))
			before[table] = encoded
		}
		exec(`UPDATE channel_monitor_v2_watermarks SET usage_coverage_start=$1,error_coverage_start=$1,backfill_cursor=$1,data_through=$2,last_successful_at=$2`, historical, historical.Add(time.Hour))
		var watermark string
		require.NoError(t, db.QueryRowContext(ctx, `SELECT to_jsonb(w)::text FROM channel_monitor_v2_watermarks w WHERE id=1`).Scan(&watermark))
		applyMetricMigrations()
		for _, table := range tables {
			var encoded string
			var tokens, duration, samples, delta int64
			require.NoError(t, db.QueryRowContext(ctx, `SELECT (to_jsonb(m)-'tps_output_tokens'-'tps_generation_ms'-'tps_samples'-'billed_cache_read_delta')::text,tps_output_tokens,tps_generation_ms,tps_samples,billed_cache_read_delta FROM `+table+` m`).Scan(&encoded, &tokens, &duration, &samples, &delta))
			require.JSONEq(t, before[table], encoded, "existing counters must survive even when raw logs have expired")
			require.Zero(t, delta)
			require.Zero(t, tokens)
			require.Zero(t, duration)
			require.Zero(t, samples)
			require.Nil(t, service.OutputTokensPerSecond(tokens, float64(duration)))
			exec(`TRUNCATE ` + table)
		}
		var after string
		require.NoError(t, db.QueryRowContext(ctx, `SELECT to_jsonb(w)::text FROM channel_monitor_v2_watermarks w WHERE id=1`).Scan(&after))
		require.JSONEq(t, watermark, after, "migrations must not restart the destructive full-metric historical backfill")
	})
	applyMetricMigrations()
	exec(`CREATE TABLE groups (id BIGINT,platform TEXT);
CREATE TABLE accounts (id BIGINT,platform TEXT);
CREATE TABLE channel_quality_group_sets(id bigserial primary key, group_ids bigint[] unique);
CREATE TABLE usage_logs (upstream_cache_read_tokens INT, quality_group_set_id bigint, quality_usage jsonb,id BIGSERIAL,http_status smallint,created_at TIMESTAMPTZ,group_id BIGINT DEFAULT 8,account_id BIGINT DEFAULT 62,user_id BIGINT DEFAULT 7,api_key_id BIGINT DEFAULT 1,
 model TEXT DEFAULT 'model-a', requested_model TEXT,request_id TEXT,request_type INT, stream BOOLEAN,openai_ws_mode BOOLEAN DEFAULT false,
 actual_cost NUMERIC DEFAULT 1,input_tokens BIGINT,output_tokens BIGINT DEFAULT 10,cache_creation_tokens BIGINT DEFAULT 0,cache_read_tokens BIGINT,
 first_token_ms INT,duration_ms INT,image_count INT DEFAULT 0,video_count INT DEFAULT 0,image_output_tokens INT DEFAULT 0,
 billing_mode TEXT,inbound_endpoint TEXT,upstream_endpoint TEXT,native_compaction_v2 BOOLEAN DEFAULT false);
CREATE TABLE ops_error_logs(quality_group_set_id bigint,id BIGSERIAL,created_at TIMESTAMPTZ,account_id BIGINT DEFAULT 62,api_key_id BIGINT DEFAULT 1,
 request_id TEXT,client_request_id TEXT,request_type INT DEFAULT 2,stream BOOLEAN DEFAULT false,is_count_tokens BOOLEAN DEFAULT false,status_code INT DEFAULT 503,error_type TEXT DEFAULT 'upstream_error');
INSERT INTO groups VALUES (8,'openai'); INSERT INTO accounts VALUES (62,'openai');`)
	start := time.Now().UTC().Truncate(time.Hour)
	end := start.Add(time.Hour)
	exec(`INSERT INTO usage_logs(created_at,request_id,request_type,stream,openai_ws_mode,input_tokens,cache_creation_tokens,cache_read_tokens) VALUES
 ($1,'sync',1,false,false,1000,30,50),($1,'stream',2,false,false,10,10,90),($1,'ws',3,false,false,10,0,90),($1,'legacy-sync',0,false,false,2000,0,0),
 ($1,'stale-sync-flags',1,true,true,100,20,10),($1,'legacy-stream',0,true,false,0,0,100),
 ($1,'live',5,true,true,1000,1000,1000),($1,'unknown-type',9,true,true,1000,1000,1000)`, start)
	// Change the billed split only. All monitor rollups must still see 90 upstream reads.
	exec(`UPDATE usage_logs SET upstream_cache_read_tokens=90, input_tokens=80, cache_read_tokens=20 WHERE request_id='stream'`)
	for _, query := range []string{channelMonitorV2UsageMetricsSQL, channelMonitorV2UserMetricsSQL} {
		exec(fmt.Sprintf(query, channelMonitorV2PlatformSQL, channelMonitorV2ModelSQL), start, end)
	}
	for _, query := range []string{channelMonitorV2MetricsRollupSQL, channelMonitorV2UserMetricsRollupSQL} {
		exec(query, "1 hour", 3600, start, end)
	}
	for _, table := range []string{"channel_monitor_v2_metrics_1m", "channel_monitor_v2_user_metrics_1m", "channel_monitor_v2_metrics_rollup", "channel_monitor_v2_user_metrics_rollup"} {
		var f channelMonitorV2Fact
		require.NoError(t, db.QueryRowContext(ctx, `SELECT success_requests,input_tokens,output_tokens,cache_creation_tokens,cache_read_tokens,cache_eligible_input_tokens,cache_eligible_creation_tokens,cache_eligible_read_tokens FROM `+table).Scan(&f.Success, &f.Input, &f.Output, &f.CacheCreation, &f.CacheRead, &f.CacheEligibleInput, &f.CacheEligibleCreation, &f.CacheEligibleRead))
		acc := newMetricAccumulator()
		acc.addFact(f)
		metric := acc.metric(1, true)
		require.Equal(t, int64(3), metric.RequestCount, table)
		require.Equal(t, int64(340), metric.TokenCount, table)
		require.Equal(t, int64(280), metric.CacheReadTokens, table)
		require.Equal(t, int64(280), metric.CacheRateNumerator, table)
		require.Equal(t, int64(310), metric.CacheRateDenominator, table)
		require.True(t, metric.HasCacheSamples, table)
		require.InDelta(t, 280.0/310.0, metric.CacheRate, .00001, table)
		// Minute and rollup totals include only the two explicit transports and the legacy stream.
		require.Equal(t, int64(20), f.CacheEligibleInput, table)
		require.Equal(t, int64(10), f.CacheEligibleCreation, table)
		require.Equal(t, int64(280), f.CacheEligibleRead, table)
		thresholds := service.DefaultChannelMonitorV2HealthThresholds()
		thresholds.MinimumSample = 1
		thresholds.WarningCacheRate, thresholds.CriticalCacheRate = 0.85, 0.60
		health := service.ChannelMonitorV2HealthForWithThresholds(metric, thresholds)
		require.NotNil(t, health.CacheScore, table)
		require.NotNil(t, health.Score, table)
		cacheScore := 100 * 280.0 / 310.0
		require.InDelta(t, cacheScore, *health.CacheScore, .00001, table)
		require.InDelta(t, (100*thresholds.ErrorWeight+cacheScore*thresholds.CacheWeight)/(thresholds.ErrorWeight+thresholds.CacheWeight), *health.Score, .00001, table)
		require.Equal(t, "healthy", health.Cache, table)
		require.Equal(t, "healthy", health.Overall, table)
	}

	repo := &channelMonitorV2Repository{db: db}
	cfg := service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}}
	filter := service.ChannelMonitorV2Filter{Start: start, End: end, Bucket: time.Minute}
	t.Run("output TPS uses the median of individual total-duration rates", func(t *testing.T) {
		exec(`TRUNCATE usage_logs,channel_monitor_v2_metrics_1m,channel_monitor_v2_user_metrics_1m,channel_monitor_v2_metrics_rollup,channel_monitor_v2_user_metrics_rollup`)
		exec(`INSERT INTO usage_logs(created_at,request_id,request_type,stream,openai_ws_mode,input_tokens,output_tokens,first_token_ms,duration_ms) VALUES
 ($1,'slow',2,true,false,100,100,1000,11000),
 ($1+INTERVAL '1 minute','fast',2,true,false,100,100,3000,4000),
 ($1+INTERVAL '2 minutes','ws',3,false,true,100,20,100,200),
 ($1,'missing-ttft',2,true,false,100,9999,NULL,10000),
 ($1,'empty-interval',0,false,true,100,9999,10000,10000),
 ($1,'negative-ttft',2,true,false,100,9999,-1,10000),
 ($1,'sync',1,false,false,100,9999,1000,10000),
 ($1,'cyber',4,true,false,100,9999,1000,10000),
 ($1,'count',6,true,false,100,9999,1000,10000),
 ($1,'media',2,true,false,100,9999,1000,10000),
 ($1,'audio',2,true,false,100,9999,1000,10000),
 ($1,'compact',2,true,false,100,9999,1000,10000),
 ($1,'failed',2,true,false,100,9999,1000,10000),
 ($1,'free-success',2,true,false,100,40,1000,2000),
 ($1,'local:paid-partial',2,true,false,100,9999,1000,10000)`, start)
		exec(`
 UPDATE usage_logs SET image_output_tokens=1 WHERE request_id='media';
 UPDATE usage_logs SET inbound_endpoint='/v1/audio/speech' WHERE request_id='audio';
 UPDATE usage_logs SET native_compaction_v2=true WHERE request_id='compact';
 UPDATE usage_logs SET actual_cost=0 WHERE request_id IN('failed','free-success')`)
		exec(`INSERT INTO ops_error_logs(created_at,request_id,request_type,status_code) VALUES
 ($1,'failed',2,503),($1,'paid-partial',2,503),($1,'fast',2,0),($1,'ws',3,503)`, start)
		rates, err := repo.loadOutputTPS(ctx, filter, cfg, "", true)
		require.NoError(t, err)
		total := rates[channelMonitorV2RateKey{}]
		// Eligible rates: 100/11, 20, 25, 100 and three times 999.9.
		// TTFT is irrelevant, including missing, negative or equal to duration.
		require.EqualValues(t, 7, total.samples)
		require.InDelta(t, 100.0, *total.p50, .00001)
		fast := rates[channelMonitorV2RateKey{bucket: start.Add(time.Minute).Format(time.RFC3339Nano)}]
		require.EqualValues(t, 1, fast.samples)
		require.Equal(t, 25.0, *fast.p50)
	})
	t.Run("terminal error correlation preserves API key account and websocket boundaries", func(t *testing.T) {
		exec(`TRUNCATE usage_logs,ops_error_logs,channel_monitor_v2_metrics_1m,channel_monitor_v2_user_metrics_1m`)
		exec(`INSERT INTO usage_logs(created_at,request_id,request_type,stream,openai_ws_mode,input_tokens,output_tokens,first_token_ms,duration_ms) VALUES
 ($1,'other-key',2,true,false,100,100,500,1500),
 ($1,'other-account',2,true,false,100,100,500,1500),
 ($1,'connection',3,false,true,100,100,500,1500),
 ($1,'local:local-failure',2,true,false,100,9999,500,1500),
 ($1,'client:client-failure',2,true,false,100,9999,500,1500),
 ($1,'bare-failure',2,true,false,100,9999,500,1500)`, start)
		exec(`INSERT INTO ops_error_logs(created_at,request_id,client_request_id,api_key_id,account_id,request_type) VALUES
 ($1,'other-key',NULL,2,62,2),($1,'other-account',NULL,1,63,2),($1,'connection',NULL,1,62,3),
 ($1,'local-failure',NULL,1,62,2),($1,'mapped-client','client-failure',1,62,2),($1,'bare-failure',NULL,1,62,2)`, start)
		rates, err := repo.loadOutputTPS(ctx, filter, cfg, "", false)
		require.NoError(t, err)
		total := rates[channelMonitorV2RateKey{}]
		require.EqualValues(t, 3, total.samples)
		require.InDelta(t, 100.0/1.5, *total.p50, .00001)
	})
}
