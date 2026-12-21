//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountChannelTagLifecycle(t *testing.T) {
	ctx := context.Background()
	cache := &schedulerCacheRecorder{}
	repo := newAccountRepositoryWithSQL(integrationEntClient, integrationDB, cache)
	tag, err := repo.SaveAccountChannelTag(ctx, service.AccountChannelTag{Name: "TestChannelTagA", Color: "#123456"})
	require.NoError(t, err)
	tagB, err := repo.SaveAccountChannelTag(ctx, service.AccountChannelTag{Name: "TestChannelTagB", Color: "#ABCDEF"})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM account_channel_tags WHERE id IN ($1,$2)", tag.ID, tagB.ID)
	})
	_, err = repo.SaveAccountChannelTag(ctx, service.AccountChannelTag{Name: "testchanneltaga", Color: "#123456"})
	require.Error(t, err)
	create := func(name string, label, parent *int64) *service.Account {
		a := &service.Account{Name: "ChannelTagFixture-" + name, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Status: service.StatusActive, Concurrency: 1, Priority: 1, Schedulable: true, ChannelTagID: label, ParentAccountID: parent}
		if parent != nil {
			a.QuotaDimension = service.QuotaDimensionSpark
		}
		require.NoError(t, repo.Create(ctx, a))
		t.Cleanup(func() { _, _ = integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE id=$1", a.ID) })
		return a
	}
	parent := create("owner", &tag.ID, nil)
	shadow := create("shadow", nil, &parent.ID)
	other := create("other", nil, nil)

	assertTag := func(id int64, want *int64) {
		a, err := repo.GetByID(ctx, id)
		require.NoError(t, err)
		require.Equal(t, want, a.ChannelTagID)
	}
	assertTag(shadow.ID, &tag.ID)
	query := func(id int64, n int64) {
		filtered := service.WithAccountChannelTagFilter(ctx, id)
		matching, page, err := repo.ListWithFilters(filtered, pagination.PaginationParams{Page: 1, PageSize: 1}, "", "", "", "ChannelTagFixture-", 0, "")
		require.NoError(t, err)
		require.Equal(t, n, page.Total)
		if n > 0 {
			require.Len(t, matching, 1)
		}
		all, err := repo.ListAllWithFilters(filtered, "", "", "", "ChannelTagFixture-", 0, "")
		require.NoError(t, err)
		require.Len(t, all, int(n))
	}
	query(tag.ID, 2)
	query(0, 1)

	tag.Archived = true
	_, err = repo.SaveAccountChannelTag(ctx, *tag)
	require.ErrorIs(t, err, service.ErrChannelTagInUse)
	preview := true
	req := service.AccountChannelTagAssignment{AccountIDs: []int64{parent.ID, shadow.ID, other.ID, other.ID}, ChannelTagID: &tagB.ID, Preview: &preview}
	result, err := repo.AssignAccountChannelTag(ctx, req)
	require.NoError(t, err)
	require.Equal(t, service.AccountChannelTagAssignmentResult{Matched: 2, Changed: 2, Overwritten: 1}, *result)
	assertTag(parent.ID, &tag.ID)
	assertTag(other.ID, nil)
	require.Empty(t, cache.setAccounts)

	preview = false
	req.OnlyUntagged = true
	result, err = repo.AssignAccountChannelTag(ctx, req)
	require.NoError(t, err)
	require.Equal(t, service.AccountChannelTagAssignmentResult{Matched: 2, Changed: 1}, *result)
	assertTag(parent.ID, &tag.ID)
	assertTag(other.ID, &tagB.ID)

	req.OnlyUntagged = false
	result, err = repo.AssignAccountChannelTag(ctx, req)
	require.NoError(t, err)
	require.Equal(t, service.AccountChannelTagAssignmentResult{Matched: 2, Changed: 1, Overwritten: 1}, *result)
	assertTag(shadow.ID, &tagB.ID)
	require.Equal(t, &tagB.ID, cache.accounts[shadow.ID].ChannelTagID)
	query(tagB.ID, 3)
	query(0, 0)

	archived, err := repo.SaveAccountChannelTag(ctx, *tag)
	require.NoError(t, err)
	require.True(t, archived.Archived)
	req.ChannelTagID = &tag.ID
	_, err = repo.AssignAccountChannelTag(ctx, req)
	require.ErrorIs(t, err, service.ErrChannelTagInvalid)

	// A stale non-admin account write may not overwrite the current label.
	require.NoError(t, repo.Update(ctx, parent))
	assertTag(parent.ID, &tagB.ID)
	zero := int64(0)
	require.NoError(t, repo.UpdateWithAccountBillingSettings(ctx, parent, service.AccountBillingSettingsUpdate{ChannelTagID: &zero}))
	assertTag(parent.ID, nil)
	assertTag(shadow.ID, nil)
	require.Nil(t, cache.accounts[shadow.ID].ChannelTagID)
	tags, err := repo.ListAccountChannelTags(ctx, false)
	require.NoError(t, err)
	require.Contains(t, tags, *archived)
	tagB.AccountCount = 1
	require.Contains(t, tags, *tagB)

	// Rebind the parent after the manager has loaded the original count.
	req.ChannelTagID = &tagB.ID
	_, err = repo.AssignAccountChannelTag(ctx, req)
	require.NoError(t, err)
	require.ErrorIs(t, repo.DeleteAccountChannelTag(ctx, tagB.ID, 1), service.ErrChannelTagBindingsChanged)
	assertTag(parent.ID, &tagB.ID)
	assertTag(other.ID, &tagB.ID)
	require.NoError(t, repo.DeleteAccountChannelTag(ctx, tagB.ID, 2))
	for _, id := range []int64{parent.ID, shadow.ID, other.ID} {
		assertTag(id, nil)
		require.Nil(t, cache.accounts[id].ChannelTagID)
	}
	query(0, 3)
	require.NoError(t, repo.DeleteAccountChannelTag(ctx, archived.ID, 0))
	require.ErrorIs(t, repo.DeleteAccountChannelTag(ctx, tagB.ID, 0), service.ErrChannelTagNotFound)
	_, err = repo.SaveAccountChannelTag(ctx, *tagB)
	require.ErrorIs(t, err, service.ErrChannelTagNotFound)
	_, err = repo.AssignAccountChannelTag(ctx, req)
	require.ErrorIs(t, err, service.ErrChannelTagInvalid)

	reused, err := repo.SaveAccountChannelTag(ctx, service.AccountChannelTag{Name: "testchanneltagb", Color: "#123456"})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM account_channel_tags WHERE id=$1", reused.ID)
	})
	require.NotEqual(t, tagB.ID, reused.ID)
	tags, err = repo.ListAccountChannelTags(ctx, false)
	require.NoError(t, err)
	require.Contains(t, tags, *reused)
	for _, current := range tags {
		require.NotEqual(t, tag.ID, current.ID)
		require.NotEqual(t, tagB.ID, current.ID)
	}
	history, err := repo.ListAccountChannelTags(ctx, true)
	require.NoError(t, err)
	for _, deleted := range []service.AccountChannelTag{*archived, *tagB} {
		deleted.Archived, deleted.Deleted, deleted.AccountCount = true, true, 0
		require.Contains(t, history, deleted)
	}
}
