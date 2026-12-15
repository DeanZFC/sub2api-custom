//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func (s *APIKeyRepoSuite) TestQQBotKeysOutsidePersonalManagement() {
	u := s.mustCreateUser("qq-managed@test.invalid")
	g := s.mustCreateGroup("qq-managed")
	personal := s.mustCreateApiKey(u.ID, "ordinary-user-example", "QQ bot same", &g.ID)
	const raw = "robot-managed-fixture"
	bot, err := s.client.APIKey.Create().SetUserID(u.ID).SetName("QQ bot same").
		SetKey(service.APIKeyStoredValue(raw)).SetGroupID(g.ID).SetQqBotManaged(true).SetQuota(11).Save(s.ctx)
	r := s.Require()
	r.NoError(err)
	page := pagination.PaginationParams{Page: 1, PageSize: 1}
	f := service.APIKeyListFilters{Search: "QQ bot", GroupID: &g.ID}
	keys, total, err := s.repo.ListByUserID(s.ctx, u.ID, page, f)
	r.NoError(err)
	r.EqualValues(1, total.Total)
	r.Len(keys, 1)
	r.Equal(personal.ID, keys[0].ID)
	all, err := s.repo.ListAllByUserID(s.ctx, u.ID, f)
	r.NoError(err)
	r.Len(all, 1)
	byGroup, total, err := s.repo.ListByGroupID(s.ctx, g.ID, page)
	r.NoError(err)
	r.EqualValues(1, total.Total)
	r.Equal(personal.ID, byGroup[0].ID)
	found, err := s.repo.SearchAPIKeys(s.ctx, u.ID, "bot", 10)
	r.NoError(err)
	r.Len(found, 1)
	_, err = s.repo.GetByID(s.ctx, bot.ID)
	r.ErrorIs(err, service.ErrAPIKeyNotFound)
	_, err = s.repo.GetByIDForAuth(s.ctx, bot.ID)
	r.ErrorIs(err, service.ErrAPIKeyNotFound)
	_, _, err = s.repo.GetKeyAndOwnerID(s.ctx, bot.ID)
	r.ErrorIs(err, service.ErrAPIKeyNotFound)
	_, err = s.repo.GetQQBotKeyByID(s.ctx, personal.ID)
	r.ErrorIs(err, service.ErrAPIKeyNotFound)
	r.Error(s.repo.RotateSecret(s.ctx, bot.ID, u.ID, bot.Key, "example-new"))
	r.ErrorIs(s.repo.Delete(s.ctx, bot.ID), service.ErrAPIKeyNotFound)
	r.ErrorIs(s.repo.Update(s.ctx, &service.APIKey{ID: bot.ID, Name: "new"}, service.APIKeyUpdateFields{Name: true}), service.ErrAPIKeyNotFound)
	viaGateway, err := s.repo.GetByKeyForAuth(s.ctx, raw)
	r.NoError(err)
	r.Equal(bot.ID, viaGateway.ID)
	usage, err := s.repo.IncrementQuotaUsedAndGetState(s.ctx, bot.ID, 3.5)
	r.NoError(err)
	r.NotNil(usage)
	managed, err := s.repo.GetQQBotKeyByID(s.ctx, bot.ID)
	r.NoError(err)
	r.Equal(3.5, managed.QuotaUsed)
}

func TestQQBotManagedKeyBackfillByStoredIdentity(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	var owner int64
	require.NoError(t, tx.QueryRowContext(ctx, "INSERT INTO users(email,password_hash) VALUES('managed-migration@test.invalid','test') RETURNING id").Scan(&owner))
	ids := make([]int64, 3)
	for i := range ids {
		require.NoError(t, tx.QueryRowContext(ctx, "INSERT INTO api_keys(user_id,key,name) VALUES($1,$2,'identical name') RETURNING id", owner, service.APIKeyStoredValue(fmt.Sprintf("test-key-%d", i))).Scan(&ids[i]))
	}
	raw, err := migrations.FS.ReadFile("392_qq_bot_managed_keys.sql")
	require.NoError(t, err)
	// Invalid or stale configuration must not break startup or hide personal keys.
	for _, invalid := range []string{"", "not json", "null", `{"ai_connection":"site","site_api_key_id":"9999999999999999999","site_owner_id":1}`,
		fmt.Sprintf(`{"ai_connection":"external","site_api_key_id":%d,"site_owner_id":%d}`, ids[2], owner)} {
		_, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES('qq_bot_config',$1) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, invalid)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, string(raw))
		require.NoError(t, err)
	}
	for _, expected := range []bool{false, true, true} {
		id := owner
		if !expected {
			id++
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES('qq_bot_config',$1) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
			fmt.Sprintf(`{"ai_connection":"site","site_api_key_id":%d,"site_owner_id":%d,"image_ai_connection":"site","image_site_api_key_id":%d,"image_site_owner_id":%d}`, ids[0], id, ids[1], id))
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, string(raw))
		require.NoError(t, err)
		for i, keyID := range ids {
			var managed bool
			require.NoError(t, tx.QueryRowContext(ctx, "SELECT qq_bot_managed FROM api_keys WHERE id=$1", keyID).Scan(&managed))
			require.Equal(t, expected && i < 2, managed)
		}
	}
}
