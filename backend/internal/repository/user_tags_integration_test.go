//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserTagMembershipAndPricing(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	users := newUserRepositoryWithSQL(client, integrationDB)
	member := &service.User{Email: "tag-member@example.org", PasswordHash: "test", Role: service.RoleUser, Status: service.StatusActive}
	require.NoError(t, users.Create(ctx, member))
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(ctx, "DELETE FROM users WHERE id=$1", member.ID)
		require.NoError(t, err)
	})
	group, err := client.Group.Create().SetName("Tag pricing test").SetIsExclusive(true).SetRateMultiplier(1.75).Save(ctx)
	require.NoError(t, err)
	other, err := client.Group.Create().SetName("Unrequested tag pricing group").Save(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(ctx, "DELETE FROM groups WHERE id IN ($1,$2)", group.ID, other.ID)
		require.NoError(t, err)
	})
	tags := NewUserTagRepository(integrationDB)
	personal := NewUserGroupRateRepository(integrationDB)
	prices := personal.(*userGroupRateRepository)
	veteran, err := tags.Save(ctx, 0, "Tag pricing veteran", "#123456")
	require.NoError(t, err)
	beta, err := tags.Save(ctx, 0, "Tag pricing beta", "#abcdef")
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, tags.Delete(ctx, veteran.ID))
		require.NoError(t, tags.Delete(ctx, beta.ID))
	})
	ids := []int64{member.ID}
	require.Error(t, tags.SetMembers(ctx, veteran.ID, []int64{member.ID, 9223372036854775807}, true))
	list, _, err := users.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 10}, service.UserListFilters{TagID: veteran.ID})
	require.NoError(t, err)
	require.Empty(t, list)
	for _, tag := range []service.UserTag{veteran, beta, veteran} {
		require.NoError(t, tags.SetMembers(ctx, tag.ID, ids, true))
	}
	list, _, err = users.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 10}, service.UserListFilters{TagID: veteran.ID})
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Len(t, list[0].Tags, 2)
	require.False(t, list[0].CanBindGroup(group.ID, true))
	admin := service.NewAdminService(nil, users, nil, nil, nil, nil, nil, personal, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	detail, err := admin.GetUser(ctx, member.ID)
	require.NoError(t, err)
	require.Equal(t, list[0].Tags, detail.Tags)
	detail, err = admin.GetUserIncludeDeleted(ctx, member.ID)
	require.NoError(t, err)
	require.Equal(t, list[0].Tags, detail.Tags)
	_, err = tags.Save(ctx, 0, veteran.Name, "#112233")
	require.Error(t, err)
	setRate := func(tag service.UserTag, rate float64) {
		t.Helper()
		require.NoError(t, tags.SetRate(ctx, tag.ID, group.ID, &rate))
	}
	check := func(source string, tagID int64, rate float64) {
		t.Helper()
		all, err := prices.EffectiveGroupPrices(ctx, member.ID)
		require.NoError(t, err)
		require.Equal(t, source, all[group.ID].Source)
		require.Equal(t, tagID, all[group.ID].TagID)
		require.Equal(t, rate, all[group.ID].Rate)
		requestPrices, err := prices.EffectiveGroupPrices(ctx, member.ID, group.ID)
		require.NoError(t, err)
		require.Equal(t, map[int64]service.GroupPrice{group.ID: all[group.ID]}, requestPrices)
		one, err := prices.GetByUserAndGroup(ctx, member.ID, group.ID)
		require.NoError(t, err)
		require.Equal(t, rate, *one)
	}
	setRate(veteran, 0.8)
	setRate(beta, 0.7)
	otherRate := 2.5
	require.NoError(t, tags.SetRate(ctx, veteran.ID, other.ID, &otherRate))
	rpm := 40
	require.NoError(t, personal.SyncGroupRPMOverrides(ctx, group.ID, []service.GroupRPMOverrideInput{{UserID: member.ID, RPMOverride: &rpm}}))
	check("tag", beta.ID, 0.7)
	setRate(beta, 0.8)
	check("tag", veteran.ID, 0.8)
	override := 1.2
	require.NoError(t, personal.SyncUserGroupRates(ctx, member.ID, map[int64]*float64{group.ID: &override}))
	check("personal", 0, 1.2)
	require.NoError(t, personal.SyncUserGroupRates(ctx, member.ID, map[int64]*float64{group.ID: nil}))
	require.NoError(t, tags.SetMembers(ctx, veteran.ID, ids, false))
	check("tag", beta.ID, 0.8)
	renamed, err := tags.Save(ctx, beta.ID, "Renamed tag", "#123456")
	require.NoError(t, err)
	configs, err := tags.List(ctx)
	require.NoError(t, err)
	require.Contains(t, configs, service.UserTagConfig{UserTag: renamed, Members: 1, Rates: map[int64]float64{group.ID: 0.8}})
	require.NoError(t, tags.SetRate(ctx, beta.ID, group.ID, nil))
	defaults, err := prices.EffectiveGroupPrices(ctx, member.ID, group.ID)
	require.NoError(t, err)
	require.Equal(t, map[int64]service.GroupPrice{group.ID: {Rate: 1.75, Source: "group"}}, defaults)
	one, err := prices.GetByUserAndGroup(ctx, member.ID, group.ID)
	require.NoError(t, err)
	require.Nil(t, one)
	actualRPM, err := personal.GetRPMOverrideByUserAndGroup(ctx, member.ID, group.ID)
	require.NoError(t, err)
	require.Equal(t, &rpm, actualRPM)
	setRate(beta, 0.7)
	require.NoError(t, tags.Delete(ctx, beta.ID))
	require.NoError(t, tags.Delete(ctx, beta.ID))
	remaining, err := users.TagsByUserIDs(ctx, ids)
	require.NoError(t, err)
	require.Empty(t, remaining)
	one, err = prices.GetByUserAndGroup(ctx, member.ID, group.ID)
	require.NoError(t, err)
	require.Nil(t, one)
}
