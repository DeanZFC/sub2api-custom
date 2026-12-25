//go:build unit

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

var (
	usageLogStaticInsertShapeRe = regexp.MustCompile(`(?s)INSERT INTO usage_logs \((.*?)\) VALUES \((.*?)\)`)
	usageLogPlaceholderRe       = regexp.MustCompile(`\$(\d+)`)
)

// newSQLCapturingMock 返回把实际下发 SQL 记录到 captured 的 sqlmock；语句一律视为匹配，
// 参数仍由 WithArgs 校验。
func newSQLCapturingMock(t *testing.T, captured *[]string) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	matcher := sqlmock.QueryMatcherFunc(func(_, actualSQL string) error {
		*captured = append(*captured, actualSQL)
		return nil
	})
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

// requireStaticInsertMatchesArgTypes 断言手写的 INSERT：列清单长度与 VALUES 占位符数量
// 都等于 usageLogInsertArgTypes，且占位符恰为 $1..$N 各出现一次。
func requireStaticInsertMatchesArgTypes(t *testing.T, query string) {
	t.Helper()
	m := usageLogStaticInsertShapeRe.FindStringSubmatch(query)
	require.Len(t, m, 3, "unrecognised INSERT shape:\n%s", query)

	want := len(usageLogInsertArgTypes)
	columns := 0
	for _, col := range strings.Split(m[1], ",") {
		if strings.TrimSpace(col) != "" {
			columns++
		}
	}
	require.Equal(t, want, columns, "INSERT column list must match usageLogInsertArgTypes")

	seen := make(map[int]struct{}, want)
	for _, ph := range usageLogPlaceholderRe.FindAllStringSubmatch(m[2], -1) {
		n, err := strconv.Atoi(ph[1])
		require.NoError(t, err)
		_, dup := seen[n]
		require.False(t, dup, "duplicate placeholder $%d", n)
		seen[n] = struct{}{}
	}
	require.Len(t, seen, want, "VALUES placeholder count must match usageLogInsertArgTypes")
	for i := 1; i <= want; i++ {
		_, ok := seen[i]
		require.True(t, ok, "missing placeholder $%d", i)
	}
}

// TestUsageLogStaticInsertShape_PlaceholdersMatchArgTypes 覆盖两条不经占位符生成器、
// 直接手写 $1..$N 的 INSERT 路径，防止加列后漏补占位符只在集成测试才暴露。
func TestUsageLogStaticInsertShape_PlaceholdersMatchArgTypes(t *testing.T) {
	upstreamRequestID := "20260902080329-oneapi"
	log := &service.UsageLog{
		UserID:            1,
		APIKeyID:          2,
		AccountID:         3,
		RequestID:         "client:insert-shape",
		UpstreamRequestID: &upstreamRequestID,
		Model:             "claude-3",
		InputTokens:       10,
		CreatedAt:         time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC),
	}
	prepared := prepareUsageLogInsert(log)
	args := anySliceToDriverValues(prepared.args)

	t.Run("createSingle", func(t *testing.T) {
		var captured []string
		db, mock := newSQLCapturingMock(t, &captured)
		repo := &usageLogRepository{sql: db}

		mock.ExpectQuery("INSERT INTO usage_logs").
			WithArgs(args...).
			WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow(int64(1), log.CreatedAt))

		inserted, err := repo.Create(context.Background(), log)
		require.NoError(t, err)
		require.True(t, inserted)
		require.NoError(t, mock.ExpectationsWereMet())
		require.Len(t, captured, 1)
		requireStaticInsertMatchesArgTypes(t, captured[0])
	})

	t.Run("execUsageLogInsertNoResult", func(t *testing.T) {
		var captured []string
		db, mock := newSQLCapturingMock(t, &captured)

		mock.ExpectExec("INSERT INTO usage_logs").
			WithArgs(args...).
			WillReturnResult(sqlmock.NewResult(0, 1))

		require.NoError(t, execUsageLogInsertNoResult(context.Background(), db, prepared))
		require.NoError(t, mock.ExpectationsWereMet())
		require.Len(t, captured, 1)
		requireStaticInsertMatchesArgTypes(t, captured[0])
	})
}

// TestPrepareUsageLogInsert_UpstreamRequestIDArgWiring 把 upstream_request_id 钉在
// session_id 之前，与参数类型表保持同位；缺失时落 NULL 而不是空串。
func TestPrepareUsageLogInsert_UpstreamRequestIDArgWiring(t *testing.T) {
	upstreamRequestID := "req_upstream_123"
	prepared := prepareUsageLogInsert(&service.UsageLog{
		UserID:            1,
		APIKeyID:          2,
		RequestID:         "client:wiring",
		Model:             "gpt-5",
		UpstreamRequestID: &upstreamRequestID,
		CreatedAt:         time.Now().UTC(),
	})
	require.Len(t, prepared.args, len(usageLogInsertArgTypes))

	idx := usageColumnArgIndex(t, "upstream_request_id")
	arg, ok := prepared.args[idx].(sql.NullString)
	require.True(t, ok, "upstream_request_id arg should be sql.NullString, got %T", prepared.args[idx])
	require.True(t, arg.Valid)
	require.Equal(t, upstreamRequestID, arg.String)
	require.Equal(t, "text", usageLogInsertArgTypes[idx])

	absent := prepareUsageLogInsert(&service.UsageLog{UserID: 1, APIKeyID: 2, RequestID: "client:absent", Model: "gpt-5", CreatedAt: time.Now().UTC()})
	nullArg, ok := absent.args[idx].(sql.NullString)
	require.True(t, ok)
	require.False(t, nullArg.Valid, "absent upstream request id must be NULL")

	require.Contains(t, usageLogSelectColumns, "upstream_request_id")
}

func TestPrepareUsageLogInsert_RequestDuration(t *testing.T) {
	idx := usageColumnArgIndex(t, "request_duration_ms")
	require.Equal(t, "integer", usageLogInsertArgTypes[idx])
	duration, zero := 42, 0
	log := &service.UsageLog{DurationMs: &duration, RequestID: "timing", APIKeyID: 1}
	require.Equal(t, sql.NullInt64{}, prepareUsageLogInsert(log).args[idx])

	log.RequestDurationMs = &zero
	prepared := prepareUsageLogInsert(log)
	require.Equal(t, sql.NullInt64{Valid: true}, prepared.args[idx])
	key := usageLogBatchKey(log.RequestID, log.APIKeyID)
	batch, args := buildUsageLogBatchInsertQuery([]string{key}, map[string]usageLogInsertPrepared{key: prepared})
	bestEffort, bestEffortArgs := buildUsageLogBestEffortInsertQuery([]usageLogInsertPrepared{prepared})
	require.Equal(t, prepared.args[idx], args[idx+1])
	require.Equal(t, prepared.args[idx], bestEffortArgs[idx])
	for _, query := range []string{batch, bestEffort} {
		columns := strings.Join(strings.Fields(query), " ")
		require.Equal(t, 3, strings.Count(columns, "group_price, request_duration_ms, channel_tag_id"))
	}
}

func TestPrepareUsageLogInsert_ServiceTierWaiver(t *testing.T) {
	idx := usageColumnArgIndex(t, "service_tier_waiver")
	require.Equal(t, "jsonb", usageLogInsertArgTypes[idx])
	require.Nil(t, prepareUsageLogInsert(&service.UsageLog{}).args[idx])

	log := &service.UsageLog{
		RequestID: "waiver", APIKeyID: 1, ServiceTierSurchargeWaived: true,
		ServiceTierWaiver: &service.ServiceTierWaiver{
			Tier: "ultrafast", InputCost: 0.11, OutputCost: 0.12, CacheReadCost: 0.13,
			CacheCreationCost: 0.14, ImageInputCost: 0.15, ImageOutputCost: 0.16, TotalCost: 0.81,
		},
		CacheDiagnostics: &service.CacheDiagnostics{Version: 1},
	}
	prepared := prepareUsageLogInsert(log)
	require.JSONEq(t, `{
		"tier":"ultrafast","input_cost":0.11,"output_cost":0.12,
		"cache_read_cost":0.13,"cache_creation_cost":0.14,
		"image_input_cost":0.15,"image_output_cost":0.16,"total_cost":0.81
	}`, prepared.args[idx].(string))

	key := usageLogBatchKey(log.RequestID, log.APIKeyID)
	batch, args := buildUsageLogBatchInsertQuery([]string{key}, map[string]usageLogInsertPrepared{key: prepared})
	bestEffort, bestEffortArgs := buildUsageLogBestEffortInsertQuery([]usageLogInsertPrepared{prepared})
	require.Equal(t, prepared.args[idx], args[idx+1]) // Batch includes the row index.
	require.Equal(t, prepared.args[idx], bestEffortArgs[idx])
	for _, query := range []string{batch, bestEffort} {
		// The CTE, INSERT and SELECT lists must keep both JSON snapshots in order.
		columns := strings.Join(strings.Fields(query), " ")
		require.Equal(t, 3, strings.Count(columns, "channel_tag_id, service_tier_waiver, upstream_cache_read_tokens, cache_control_cost_delta, cache_diagnostics"))
	}
}

func TestCacheDiagnosticsInsertIsOptionalAndPrivate(t *testing.T) {
	log := &service.UsageLog{UserID: 1, APIKeyID: 2, Model: "gpt-6.3-astra"}
	last := len(usageLogInsertArgTypes) - 1
	require.Equal(t, "jsonb", usageLogInsertArgTypes[last])
	require.Nil(t, prepareUsageLogInsert(log).args[last])

	log.CacheDiagnostics = &service.CacheDiagnostics{
		Version: 1, ScopeHash: "scope-test", PrefixHash: "prefix-test", CacheReadKnown: true,
	}
	payload, err := json.Marshal(log)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "prefix-test")
	require.NotContains(t, usageLogSelectColumns, "cache_diagnostics")

	prepared := prepareUsageLogInsert(log)
	var d service.CacheDiagnostics
	require.NoError(t, json.Unmarshal([]byte(prepared.args[last].(string)), &d))
	require.Equal(t, *log.CacheDiagnostics, d)
}
