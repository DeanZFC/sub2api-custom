//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// Backfill snapshots must see committed rows from different transactions.
func TestUsageChannelTagAttribution(t *testing.T) {
	ctx := context.Background()
	r := newUsageLogRepositoryWithSQL(integrationEntClient, integrationDB)
	accounts := newAccountRepositoryWithSQL(integrationEntClient, integrationDB, nil)
	owner := mustCreateUser(t, integrationEntClient, &service.User{})
	key := mustCreateApiKey(t, integrationEntClient, &service.APIKey{UserID: owner.ID})
	one := mustCreateAccount(t, integrationEntClient, &service.Account{Name: "usage-tag-one"})
	two := mustCreateAccount(t, integrationEntClient, &service.Account{Name: "usage-tag-two"})
	first, err := accounts.SaveAccountChannelTag(ctx, service.AccountChannelTag{Name: "usage-tag-first", Color: "#123456"})
	require.NoError(t, err)
	second, err := accounts.SaveAccountChannelTag(ctx, service.AccountChannelTag{Name: "usage-tag-second", Color: "#abcdef"})
	require.NoError(t, err)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := integrationDB.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	t.Cleanup(func() {
		exec("DELETE FROM usage_channel_tag_backfills WHERE created_by=$1", owner.ID)
		exec("DELETE FROM usage_logs WHERE user_id=$1", owner.ID)
		exec("DELETE FROM api_keys WHERE id=$1", key.ID)
		exec("DELETE FROM accounts WHERE id IN ($1,$2)", one.ID, two.ID)
		exec("DELETE FROM account_channel_tags WHERE id IN ($1,$2)", first.ID, second.ID)
		exec("DELETE FROM users WHERE id=$1", owner.ID)
	})
	start := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	upstream := "served-model"
	add := func(id string, account int64, tag *int64, custom bool) {
		t.Helper()
		l := &service.UsageLog{UserID: owner.ID, APIKeyID: key.ID, AccountID: account, RequestID: id, Model: upstream, RequestedModel: "client-model", UpstreamModel: &upstream, ChannelTagID: tag,
			InputTokens: 10, OutputTokens: 2, CacheCreationTokens: 3, CacheReadTokens: 5, TotalCost: 2, ActualCost: 1.25, CreatedAt: start.Add(time.Hour)}
		if custom {
			price, rate := 3.0, 0.5
			l.AccountRateMultiplier, l.AccountStatsCost = &rate, &price
		}
		created, err := r.Create(ctx, l)
		require.NoError(t, err)
		require.True(t, created)
	}
	add("tag-owner", one.ID, &first.ID, true)
	add("tag-other", two.ID, &first.ID, false)
	exec("UPDATE accounts SET channel_tag_id=$1 WHERE id=$2", second.ID, one.ID)
	add("tag-reassigned", one.ID, &second.ID, false)
	add("tag-legacy", one.ID, nil, false)
	exec("UPDATE usage_logs SET sync_xid=NULL WHERE request_id='tag-legacy' AND user_id=$1", owner.ID)
	add("tag-recent", one.ID, nil, true)
	f := UsageLogFilters{UserID: owner.ID, StartTime: &start, EndTime: &end, Model: "client-model", ModelFilterSource: usagestats.ModelSourceRequested, IncludeChannelTag: true}
	check := func(tagged, untagged int64, cost float64) {
		t.Helper()
		items, err := r.GetChannelTagUsage(ctx, f, false)
		require.NoError(t, err)
		var requests, tokens int64
		var actual, accountCost float64
		byTag := map[int64]service.ChannelTagUsage{}
		for _, item := range items {
			byTag[item.ChannelTagID] = item
			requests += item.Requests
			tokens += item.TotalTokens
			actual += item.ActualCost
			accountCost += item.AccountCost
		}
		require.EqualValues(t, 2, byTag[first.ID].AccountCount)
		require.EqualValues(t, tagged, byTag[first.ID].Requests)
		require.EqualValues(t, tagged*8, byTag[first.ID].CacheTokens)
		require.Equal(t, cost, byTag[first.ID].AccountCost)
		require.EqualValues(t, 1, byTag[second.ID].Requests)
		require.EqualValues(t, untagged, byTag[0].Requests)
		all, err := r.GetStatsWithFilters(ctx, f)
		require.NoError(t, err)
		require.Equal(t, tagged+untagged+1, requests)
		require.Equal(t, requests, all.TotalRequests)
		require.Equal(t, requests*20, tokens)
		require.Equal(t, tokens, all.TotalTokens)
		require.Equal(t, actual, all.TotalActualCost)
		require.Equal(t, accountCost, *all.TotalAccountCost)
		params := pagination.PaginationParams{Page: 1, PageSize: 20}
		rows, _, err := r.ListWithFilters(ctx, params, f)
		require.NoError(t, err)
		var matches int64
		for _, row := range rows {
			require.NotNil(t, row.ChannelTagID)
			if *row.ChannelTagID == first.ID {
				matches++
			}
		}
		require.Equal(t, tagged, matches)
		filtered := f
		zero := int64(0)
		filtered.ChannelTagID = &zero
		rows, p, err := r.ListWithFilters(ctx, params, filtered)
		require.NoError(t, err)
		require.Equal(t, untagged, p.Total)
		require.Len(t, rows, int(untagged))
		filtered.ChannelTagID = &first.ID
		parts, err := r.GetChannelTagUsage(ctx, filtered, true)
		require.NoError(t, err)
		require.Len(t, parts, 2)
		require.ElementsMatch(t, []string{one.Name, two.Name}, []string{parts[0].AccountName, parts[1].AccountName})
		stats, err := r.GetStatsWithFilters(ctx, filtered)
		require.NoError(t, err)
		require.Equal(t, tagged, stats.TotalRequests)
		require.Equal(t, cost, *stats.TotalAccountCost)
		trends, err := r.GetUsageTrendWithUsageFilters(ctx, start, end, "day", filtered)
		require.NoError(t, err)
		require.Len(t, trends, 1)
		require.Equal(t, tagged, trends[0].Requests)
		models, err := r.GetModelStatsWithUsageFiltersBySource(ctx, start, end, filtered, usagestats.ModelSourceUpstream)
		require.NoError(t, err)
		require.Len(t, models, 1)
		require.Equal(t, tagged, models[0].Requests)
		require.Equal(t, upstream, models[0].Model)
		groups, err := r.GetGroupStatsWithUsageFilters(ctx, start, end, filtered)
		require.NoError(t, err)
		require.Len(t, groups, 1)
		require.Equal(t, tagged, groups[0].Requests)
		ranking, err := r.GetUserBreakdownStats(ctx, start, end, usagestats.UserBreakdownDimension{ChannelTagID: &first.ID, RequestedModel: f.Model, UserID: owner.ID}, 10)
		require.NoError(t, err)
		require.Len(t, ranking, 1)
		require.Equal(t, tagged, ranking[0].Requests)
	}
	check(2, 2, 3.5)
	b := service.UsageTagBackfill{ChannelTagID: first.ID, AccountIDs: []int64{one.ID, one.ID}, StartDate: "2025-01-02", EndDate: "2025-01-02", Timezone: "UTC"}
	svc := service.NewUsageService(r, nil, nil, nil)
	preview, err := svc.BackfillChannelTags(ctx, b, owner.ID, nil)
	require.NoError(t, err)
	require.Equal(t, service.UsageTagBackfillResult{Requests: 2, ActualCost: 2.5, AccountCost: 3.5}, *preview)
	changed := int64(1)
	_, err = svc.BackfillChannelTags(ctx, b, owner.ID, &changed)
	require.ErrorIs(t, err, service.ErrUsageTagPreviewChanged)
	batch, err := svc.BackfillChannelTags(ctx, b, owner.ID, &preview.Requests)
	require.NoError(t, err)
	require.Positive(t, batch.ID)
	check(4, 0, 7)
	t.Run("current account tag intersects recorded and backfilled channel tags", func(t *testing.T) {
		tx := testEntTx(t)
		logs := newUsageLogRepositoryWithSQL(tx.Client(), tx)
		shadow := mustCreateAccount(t, tx.Client(), &service.Account{
			Name: "usage-tag-shadow", ParentAccountID: &one.ID, QuotaDimension: service.QuotaDimensionSpark,
		})
		created, err := logs.Create(ctx, &service.UsageLog{
			UserID: owner.ID, APIKeyID: key.ID, AccountID: shadow.ID, RequestID: "tag-shadow",
			Model: upstream, RequestedModel: f.Model, ChannelTagID: &first.ID, CreatedAt: start.Add(time.Hour),
		})
		require.NoError(t, err)
		require.True(t, created)

		assertRequests := func(filters UsageLogFilters, want ...string) {
			t.Helper()
			rows, page, err := logs.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 20}, filters)
			require.NoError(t, err)
			require.EqualValues(t, len(want), page.Total)
			var got []string
			for _, row := range rows {
				got = append(got, row.RequestID)
			}
			require.ElementsMatch(t, want, got)
		}
		untagged := f
		untagged.AccountTagID = new(int64)
		assertRequests(untagged, "tag-other")
		current := f
		current.AccountTagID = &second.ID
		assertRequests(current, "tag-owner", "tag-legacy", "tag-recent", "tag-reassigned", "tag-shadow")
		both := current
		both.ChannelTagID = &first.ID
		assertRequests(both, "tag-owner", "tag-legacy", "tag-recent", "tag-shadow")
		stats, err := logs.GetStatsWithFilters(ctx, both)
		require.NoError(t, err)
		require.EqualValues(t, 4, stats.TotalRequests)
		parts, err := logs.GetChannelTagUsage(ctx, both, false)
		require.NoError(t, err)
		require.Len(t, parts, 1)
		require.Equal(t, first.ID, parts[0].ChannelTagID)
		require.Equal(t, stats.TotalRequests, parts[0].Requests)
		trend, err := logs.GetUsageTrendWithUsageFilters(ctx, start, end, "day", both)
		require.NoError(t, err)
		require.Len(t, trend, 1)
		require.Equal(t, stats.TotalRequests, trend[0].Requests)
		ranking, err := logs.GetUserBreakdownStats(ctx, start, end, usagestats.UserBreakdownDimension{
			UserID: owner.ID, AccountTagID: both.AccountTagID, ChannelTagID: both.ChannelTagID,
		}, 10)
		require.NoError(t, err)
		require.Len(t, ranking, 1)
		require.Equal(t, stats.TotalRequests, ranking[0].Requests)

		// The shadow loses its current binding when its parent is deleted.
		_, err = tx.ExecContext(ctx, "UPDATE accounts SET deleted_at=NOW() WHERE id IN ($1,$2)", one.ID, two.ID)
		require.NoError(t, err)
		assertRequests(current)
		assertRequests(untagged)
	})
	history, err := svc.ChannelTagBackfills(ctx, 0)
	require.NoError(t, err)
	require.NotEmpty(t, history)
	require.Equal(t, batch.ID, history[0].ID)
	require.Equal(t, []int64{one.ID}, history[0].AccountIDs)
	require.Equal(t, b.EndDate, history[0].EndDate)
	older, err := svc.ChannelTagBackfills(ctx, batch.ID)
	require.NoError(t, err)
	require.NotContains(t, older, history[0])
	b.ChannelTagID = second.ID
	_, err = svc.BackfillChannelTags(ctx, b, owner.ID, nil)
	require.ErrorIs(t, err, service.ErrUsageTagOverlap)
	add("tag-late", one.ID, nil, false)
	check(4, 1, 7)
	require.NoError(t, svc.RevokeChannelTagBackfill(ctx, batch.ID, owner.ID))
	require.ErrorIs(t, svc.RevokeChannelTagBackfill(ctx, batch.ID, owner.ID), service.ErrUsageTagBatchNotFound)
	check(2, 3, 3.5)
	t.Run("today freezes committed records even when more arrive with the same timestamp", func(t *testing.T) {
		now := time.Now().UTC().Truncate(time.Second)
		date := now.Format(time.DateOnly)
		scope := service.UsageTagBackfill{ChannelTagID: second.ID, AccountIDs: []int64{one.ID}, StartDate: date, EndDate: date, Timezone: "UTC"}
		insert := func(request string, tag *int64) {
			t.Helper()
			ok, err := r.Create(ctx, &service.UsageLog{UserID: owner.ID, APIKeyID: key.ID, AccountID: one.ID, Model: "today", RequestID: request, CreatedAt: now, ChannelTagID: tag})
			require.NoError(t, err)
			require.True(t, ok)
		}
		insert("today-before", nil)
		insert("today-labelled", &first.ID)
		preview, err := svc.BackfillChannelTags(ctx, scope, owner.ID, nil)
		require.NoError(t, err)
		require.EqualValues(t, 1, preview.Requests)
		insert("today-between", nil)
		_, err = svc.BackfillChannelTags(ctx, scope, owner.ID, &preview.Requests)
		require.ErrorIs(t, err, service.ErrUsageTagPreviewChanged)
		preview, err = svc.BackfillChannelTags(ctx, scope, owner.ID, nil)
		require.NoError(t, err)
		require.EqualValues(t, 2, preview.Requests)
		batch, err := svc.BackfillChannelTags(ctx, scope, owner.ID, &preview.Requests)
		require.NoError(t, err)
		// Deletion leaves committed attribution and reversible overlays intact.
		require.NoError(t, accounts.DeleteAccountChannelTag(ctx, second.ID, 1))
		_, err = svc.BackfillChannelTags(ctx, scope, owner.ID, nil)
		require.ErrorIs(t, err, service.ErrChannelTagInvalid)
		history, err := svc.ChannelTagBackfills(ctx, 0)
		require.NoError(t, err)
		require.NotEmpty(t, history)
		require.Equal(t, batch.ID, history[0].ID)
		require.Equal(t, second.ID, history[0].ChannelTagID)
		insert("today-after", nil)
		rows, _, err := r.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 10}, UsageLogFilters{UserID: owner.ID, Model: "today", IncludeChannelTag: true})
		require.NoError(t, err)
		got := make(map[string]int64)
		for _, row := range rows {
			require.NotNil(t, row.ChannelTagID)
			got[row.RequestID] = *row.ChannelTagID
		}
		require.Equal(t, map[string]int64{"today-before": second.ID, "today-between": second.ID, "today-labelled": first.ID, "today-after": 0}, got)
		require.NoError(t, svc.RevokeChannelTagBackfill(ctx, batch.ID, owner.ID))
	})
	// Current account changes and tag presentation must not rewrite history.
	first.Name, first.Archived = "renamed-and-retired", true
	_, err = accounts.SaveAccountChannelTag(ctx, *first)
	require.NoError(t, err)
	exec("UPDATE accounts SET deleted_at=NOW() WHERE id=$1", two.ID)
	check(2, 3, 3.5)
	// A zero-cost media request still counts, and a missing model yields [].
	f.Model = "zero-token-image"
	items, err := r.GetChannelTagUsage(ctx, f, false)
	require.NoError(t, err)
	require.Equal(t, []service.ChannelTagUsage{}, items)
	_, err = r.Create(ctx, &service.UsageLog{UserID: owner.ID, APIKeyID: key.ID, AccountID: one.ID, RequestID: "tag-zero", Model: f.Model, RequestedModel: f.Model, ImageCount: 1, CreatedAt: start, ChannelTagID: &second.ID})
	require.NoError(t, err)
	items, err = r.GetChannelTagUsage(ctx, f, false)
	require.NoError(t, err)
	require.Equal(t, []service.ChannelTagUsage{{ChannelTagID: second.ID, AccountCount: 1, Requests: 1}}, items)
	f.IncludeChannelTag = false
	rows, _, err := r.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 5}, f)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Nil(t, rows[0].ChannelTagID)

}
