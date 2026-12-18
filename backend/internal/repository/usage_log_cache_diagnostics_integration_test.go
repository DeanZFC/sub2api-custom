//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCacheDiagnosticPair(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	repo := newUsageLogRepositoryWithSQL(client, integrationDB)
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.net"})
	otherUser := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.net"})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID})
	otherKey := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID})
	account := mustCreateAccount(t, client, &service.Account{Name: uuid.NewString()})
	previousAccount := mustCreateAccount(t, client, &service.Account{Name: uuid.NewString()})
	// Real batch workers require a *sql.DB, so their committed fixtures cannot
	// use testEntTx's rollback. Remove them before other dashboard tests run.
	t.Cleanup(func() {
		for _, stmt := range []struct {
			query string
			a, b  int64
		}{
			{"DELETE FROM usage_logs WHERE api_key_id IN ($1,$2)", key.ID, otherKey.ID},
			{"DELETE FROM api_keys WHERE id IN ($1,$2)", key.ID, otherKey.ID},
			{"DELETE FROM accounts WHERE id IN ($1,$2)", account.ID, previousAccount.ID},
			{"DELETE FROM users WHERE id IN ($1,$2)", user.ID, otherUser.ID},
		} {
			if _, err := integrationDB.ExecContext(ctx, stmt.query, stmt.a, stmt.b); err != nil {
				t.Error(err)
			}
		}
	})

	now := time.Now().UTC().Truncate(time.Millisecond)
	responses, chat := "/v1/responses", "/v1/chat/completions"
	session, unrelated := "main", "unrelated"
	diagnostics := &service.CacheDiagnostics{Version: 1, ScopeHash: "scope", PrefixHash: "prefix", CacheReadKnown: true}
	base := service.UsageLog{
		UserID: user.ID, APIKeyID: key.ID, AccountID: account.ID, CreatedAt: now,
		Model: "mapped", RequestedModel: "requested", SessionID: &session,
		InboundEndpoint: &responses, UpstreamEndpoint: &responses,
		InputTokens: 100, CacheReadTokens: 0, OutputTokens: 5, Stream: true,
		CacheDiagnostics: diagnostics,
	}
	insert := func(log service.UsageLog) int64 {
		t.Helper()
		log.RequestID = uuid.NewString()
		inserted, err := repo.Create(ctx, &log)
		require.NoError(t, err)
		require.True(t, inserted)
		return log.ID
	}

	// A previous explicit session remains comparable even if its protocol changed.
	// A row predating diagnostics must retain its normal usage information.
	history := base
	history.CacheDiagnostics = nil
	history.AccountID = previousAccount.ID
	history.InboundEndpoint = &chat
	history.CacheReadTokens = 1000
	previousID := insert(history)
	other := base
	other.SessionID = &unrelated
	insert(other)
	other = base
	other.APIKeyID = otherKey.ID
	insert(other)
	other = base
	other.UserID = otherUser.ID
	insert(other)
	other = base
	other.RequestedModel = "different"
	insert(other)
	currentID := insert(base)
	insert(base) // Later ID at the same timestamp must never be selected.

	current, previous, err := repo.GetCacheDiagnosticPair(ctx, currentID)
	require.NoError(t, err)
	require.NotNil(t, current)
	require.Equal(t, currentID, current.ID)
	require.Equal(t, diagnostics, current.CacheDiagnostics)
	require.Equal(t, &session, current.SessionID)
	require.NotNil(t, previous)
	require.Equal(t, previousID, previous.ID)
	require.Equal(t, previousAccount.ID, previous.AccountID)
	require.Nil(t, previous.CacheDiagnostics)
	require.Equal(t, 1000, previous.CacheReadTokens)

	ordinary, err := repo.GetByID(ctx, currentID)
	require.NoError(t, err)
	require.Nil(t, ordinary.CacheDiagnostics)

	// No session: the prior row must lack a session and use the same endpoint.
	anonymous := base
	anonymous.SessionID = nil
	anonymous.CreatedAt = now.Add(-25 * time.Hour)
	insert(anonymous)
	anonymous.CreatedAt = now
	anonymous.RequestID = uuid.NewString()
	require.NoError(t, repo.CreateBestEffort(ctx, &anonymous))
	var anonymousID int64
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT id FROM usage_logs WHERE api_key_id=$1 AND request_id=$2", key.ID, anonymous.RequestID).Scan(&anonymousID))
	first, none, err := repo.GetCacheDiagnosticPair(ctx, anonymousID)
	require.NoError(t, err)
	require.Equal(t, diagnostics, first.CacheDiagnostics)
	require.Nil(t, none)

	other = anonymous
	other.InboundEndpoint = &chat
	insert(other)
	insert(base)
	id := insert(anonymous)
	_, previous, err = repo.GetCacheDiagnosticPair(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, previous)
	require.Equal(t, anonymousID, previous.ID)

	anonymous.InboundEndpoint = nil
	insert(anonymous)
	_, none, err = repo.GetCacheDiagnosticPair(ctx, insert(anonymous))
	require.NoError(t, err)
	require.Nil(t, none)

	_, _, err = repo.GetCacheDiagnosticPair(ctx, -1)
	require.ErrorIs(t, err, service.ErrUsageLogNotFound)

	// Exercise the two non-batched SQL paths as well as both CTEs above.
	single := base
	inserted, err := repo.Create(ctx, &single) // Empty request ID bypasses batching.
	require.NoError(t, err)
	require.True(t, inserted)
	fallback := base
	fallback.RequestID = uuid.NewString()
	require.NoError(t, execUsageLogInsertNoResult(ctx, integrationDB, prepareUsageLogInsert(&fallback)))
	var fallbackID int64
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT id FROM usage_logs WHERE api_key_id=$1 AND request_id=$2", key.ID, fallback.RequestID).Scan(&fallbackID))
	current, previous, err = repo.GetCacheDiagnosticPair(ctx, fallbackID)
	require.NoError(t, err)
	require.NotNil(t, previous)
	require.Equal(t, single.ID, previous.ID)
	require.Equal(t, diagnostics, current.CacheDiagnostics)
	require.Equal(t, diagnostics, previous.CacheDiagnostics)
}
