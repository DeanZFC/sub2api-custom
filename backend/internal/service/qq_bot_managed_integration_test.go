//go:build integration

package service

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Exercise the real provider SQL in the caller's transaction. The temporary
// table shadows the permanent table only on this transaction's connection.
func TestQQBotManagedBudgetAndRetirement(t *testing.T) {
	dsn := os.Getenv("QQBOT_TEST_DSN")
	if dsn == "" {
		t.Skip("QQBOT_TEST_DSN is required")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `CREATE TEMP TABLE api_keys (
		id BIGSERIAL PRIMARY KEY, user_id BIGINT NOT NULL, group_id BIGINT, name TEXT NOT NULL, key TEXT NOT NULL UNIQUE,
		quota NUMERIC(20,8) NOT NULL, quota_used NUMERIC(20,8) DEFAULT 0, status TEXT,
		qq_bot_managed BOOLEAN NOT NULL DEFAULT FALSE, expires_at TIMESTAMPTZ, deleted_at TIMESTAMPTZ, updated_at TIMESTAMPTZ,
		CHECK (key ~ '^\$sha256\$[0-9a-f]{64}\$' OR (deleted_at IS NOT NULL AND key LIKE '__deleted__%'))
	) ON COMMIT DROP`)
	require.NoError(t, err)
	provider := setupProvider(nil)
	conn, err := provider.Prepare(ctx, tx, 7, 2, 10, qqbot.Config{AppID: "app"}, nil)
	require.NoError(t, err)
	require.NotEmpty(t, conn.Key)
	var digest string
	var managed bool
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT key,qq_bot_managed FROM api_keys WHERE id=$1", conn.KeyID).Scan(&digest, &managed))
	require.True(t, managed)
	require.Equal(t, APIKeyStoredValue(conn.Key), digest)
	_, err = tx.ExecContext(ctx, "UPDATE api_keys SET quota_used=10,status='quota_exhausted' WHERE id=$1", conn.KeyID)
	require.NoError(t, err)
	key := &APIKey{ID: conn.KeyID, GroupID: &conn.GroupID, UserID: conn.OwnerID, Key: digest, Quota: 10, QuotaUsed: 10, Status: StatusAPIKeyQuotaExhausted}
	provider = setupProvider(key)
	old := qqbot.Config{AIConnection: "site", APIKey: conn.Key, SiteOwnerID: conn.OwnerID, SiteAPIKeyID: conn.KeyID, SiteGroupID: conn.GroupID}
	check := func(quota float64, status string) {
		t.Helper()
		var cap, used float64
		var state string
		require.NoError(t, tx.QueryRowContext(ctx, "SELECT quota, quota_used, status FROM api_keys WHERE id=$1 AND deleted_at IS NULL", conn.KeyID).Scan(&cap, &used, &state))
		require.Equal(t, quota, cap)
		require.Equal(t, 10.0, used)
		require.Equal(t, status, state)
	}
	expected := 10.0
	for _, limit := range []float64{8, 10} {
		_, err = provider.Prepare(ctx, tx, 7, 2, limit, old, &expected)
		require.Error(t, err)
		check(10, StatusAPIKeyQuotaExhausted)
	}
	stale := 9.0
	_, err = provider.Prepare(ctx, tx, 7, 2, 20, old, &stale)
	require.ErrorIs(t, err, qqbot.ErrConfigConflict)
	_, err = provider.Prepare(ctx, tx, 8, 2, 20, old, &expected)
	require.Error(t, err)
	check(10, StatusAPIKeyQuotaExhausted)
	reused, err := provider.Prepare(ctx, tx, 7, 2, 15.25, old, &expected)
	require.NoError(t, err)
	require.Equal(t, conn.KeyID, reused.KeyID)
	check(15.25, StatusActive)
	// A second caller with the original snapshot must lose the SQL comparison.
	_, err = provider.Prepare(ctx, tx, 7, 2, 99, old, &expected)
	require.Error(t, err)
	check(15.25, StatusActive)
	key.Quota, expected = 15.25, 15.25
	_, err = provider.Prepare(ctx, tx, 7, 2, 0, old, &expected)
	require.NoError(t, err)
	check(0, StatusActive)
	_, err = tx.ExecContext(ctx, "UPDATE api_keys SET status='disabled' WHERE id=$1", conn.KeyID)
	require.NoError(t, err)
	key.Quota, expected = 0, 0
	_, err = provider.Prepare(ctx, tx, 7, 2, 20, old, &expected)
	require.Error(t, err)
	check(0, "disabled")
	var personal int64
	require.NoError(t, tx.QueryRowContext(ctx, "INSERT INTO api_keys(user_id,group_id,key,name,quota) VALUES(7,2,$1,'QQ bot app',0) RETURNING id", APIKeyStoredValue("personal-fixture")).Scan(&personal))
	require.NoError(t, provider.Retire(ctx, tx, personal, 7))
	require.NoError(t, provider.Retire(ctx, tx, conn.KeyID, 8))
	check(0, "disabled")
	_, err = tx.ExecContext(ctx, "SAVEPOINT bot_save")
	require.NoError(t, err)
	require.NoError(t, provider.Retire(ctx, tx, conn.KeyID, 7))
	require.NoError(t, provider.Retire(ctx, tx, conn.KeyID, 7))
	var active int64
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT id FROM api_keys WHERE deleted_at IS NULL").Scan(&active))
	require.Equal(t, personal, active)
	_, err = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT bot_save")
	require.NoError(t, err)
	check(0, "disabled")
}
