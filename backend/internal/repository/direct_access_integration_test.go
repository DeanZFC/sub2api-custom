//go:build integration

package repository

import (
	"context"
	"strconv"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

const directTestHost = "direct.example.com"

func newDirectAccessFixture(t *testing.T) (service.DirectAccessRepository, int64, int64, int64) {
	t.Helper()
	ctx := context.Background()
	repo := NewDirectAccessRepository(integrationDB)
	saved, err := repo.Config(ctx)
	require.NoError(t, err)
	client := testEntClient(t)
	a := mustCreateUser(t, client, &service.User{}).ID
	b := mustCreateUser(t, client, &service.User{}).ID
	admin := mustCreateUser(t, client, &service.User{Role: service.RoleAdmin}).ID
	t.Cleanup(func() {
		require.NoError(t, repo.SaveConfig(ctx, *saved))
		_, err := integrationDB.ExecContext(ctx, "DELETE FROM users WHERE id=ANY($1)", pq.Array([]int64{a, b, admin}))
		require.NoError(t, err)
	})
	err = repo.SaveConfig(ctx, service.DirectAccessConfig{Enabled: true, Endpoint: "https://" + directTestHost, MaxIPs: 5, Instructions: "Fixed IPs only"})
	require.NoError(t, err)
	return repo, a, b, admin
}

func directState(t *testing.T, r service.DirectAccessRepository, uid int64) *service.DirectAccessState {
	t.Helper()
	s, err := r.State(t.Context(), uid)
	require.NoError(t, err)
	return s
}

func requireDirectAllowed(t *testing.T, r service.DirectAccessRepository, uid int64, ip string, allowed bool) {
	t.Helper()
	got, err := r.Allowed(t.Context(), uid, ip, directTestHost)
	require.NoError(t, err)
	require.Equal(t, allowed, got, "uid=%d ip=%s", uid, ip)
}

func TestDirectAccessLifecycle(t *testing.T) {
	ctx := t.Context()
	repo, a, b, admin := newDirectAccessFixture(t)
	s := directState(t, repo, a)
	require.Nil(t, s.Active)
	require.Nil(t, s.Latest)
	cfg := s.Config
	require.Equal(t, "Fixed IPs only", cfg.Instructions)
	ips := []string{"1.1.1.1", "8.8.8.8"}
	require.NoError(t, repo.Submit(ctx, a, ips, "initial"))
	require.ErrorIs(t, repo.Submit(ctx, a, ips, "duplicate"), errDirectPending)
	first := directState(t, repo, a).Latest
	require.Equal(t, "pending", first.Status)
	require.Empty(t, first.PreviousIPs)
	requireDirectAllowed(t, repo, a, ips[0], false)
	require.ErrorIs(t, repo.Decide(ctx, first.ID, b, "withdraw", ""), errDirectNotFound)
	cfg.MaxIPs = 1
	require.NoError(t, repo.SaveConfig(ctx, cfg))
	require.Equal(t, "DIRECT_ACCESS_IP_LIMIT", infraerrors.Reason(repo.Decide(ctx, first.ID, admin, "approve", "")))
	require.Equal(t, "DIRECT_ACCESS_IP_LIMIT", infraerrors.Reason(repo.Submit(ctx, b, ips, "over cap")))
	cfg.Enabled = false
	require.NoError(t, repo.SaveConfig(ctx, cfg))
	require.Equal(t, "DIRECT_ACCESS_DISABLED", infraerrors.Reason(repo.Decide(ctx, first.ID, admin, "approve", "")))
	require.Equal(t, "DIRECT_ACCESS_DISABLED", infraerrors.Reason(repo.Submit(ctx, b, ips, "disabled")))
	require.NoError(t, repo.SaveConfig(ctx, s.Config))
	require.NoError(t, repo.Decide(ctx, first.ID, admin, "approve", ""))
	require.ErrorIs(t, repo.Decide(ctx, first.ID, admin, "approve", ""), errDirectConflict)
	requireDirectAllowed(t, repo, a, ips[0], true)
	requireDirectAllowed(t, repo, a, ips[1], true)
	require.Equal(t, "DIRECT_ACCESS_UNCHANGED", infraerrors.Reason(repo.Submit(ctx, a, []string{ips[1], ips[0]}, "same")))

	next := []string{ips[1], "9.9.9.9"}
	for _, action := range []string{"withdraw", "reject", "approve"} {
		require.NoError(t, repo.Submit(ctx, a, next, "switch"))
		state := directState(t, repo, a)
		require.Equal(t, first.ID, state.Active.ID)
		require.Equal(t, ips, state.Latest.PreviousIPs)
		requireDirectAllowed(t, repo, a, ips[0], true)
		requireDirectAllowed(t, repo, a, next[1], false)
		actor, note := admin, ""
		if action == "withdraw" {
			actor = a
		}
		if action == "reject" {
			note = "provide more details"
		}
		require.NoError(t, repo.Decide(ctx, state.Latest.ID, actor, action, note))
		if action != "approve" {
			s = directState(t, repo, a)
			require.Equal(t, first.ID, s.Active.ID)
			require.Equal(t, note, s.Latest.Note)
		}
	}
	s = directState(t, repo, a)
	require.NotEqual(t, first.ID, s.Active.ID)
	requireDirectAllowed(t, repo, a, ips[0], false)
	requireDirectAllowed(t, repo, a, next[1], true)
	require.NoError(t, repo.Submit(ctx, a, ips, "back"))
	pendingID := directState(t, repo, a).Latest.ID
	require.ErrorIs(t, repo.Decide(ctx, first.ID, admin, "revoke", "stale"), errDirectConflict)
	require.Equal(t, "pending", directState(t, repo, a).Latest.Status)
	require.NoError(t, repo.Decide(ctx, s.Active.ID, admin, "revoke", "expired"))
	require.ErrorIs(t, repo.Decide(ctx, pendingID, admin, "approve", ""), errDirectConflict)
	s = directState(t, repo, a)
	require.Nil(t, s.Active)
	require.Equal(t, "revoked", s.Latest.Status)
	require.Equal(t, "expired", s.Latest.RevokeReason)
	require.Equal(t, admin, *s.Latest.RevokedBy)
	require.Equal(t, admin, *s.Latest.ReviewerID)
	require.NotNil(t, s.Latest.RevokedAt)
	require.NotNil(t, s.Latest.ReviewedAt)
	requireDirectAllowed(t, repo, a, next[1], false)

	rows, total, err := repo.List(ctx, service.DirectAccessFilter{View: "history", Search: strconv.FormatInt(a, 10), Page: 1, PageSize: 5})
	require.NoError(t, err)
	require.EqualValues(t, 5, total)
	require.Len(t, rows, 5)
	require.Equal(t, "withdrawn", rows[0].Status)
	require.Equal(t, "revoked", rows[1].Status)
	require.Equal(t, "rejected", rows[2].Status)
	require.Equal(t, "withdrawn", rows[3].Status)
	require.Equal(t, "superseded", rows[4].Status)
}

func TestDirectAccessSharedIPAndFilters(t *testing.T) {
	ctx := t.Context()
	repo, a, b, admin := newDirectAccessFixture(t)
	const shared, distinct = "1.1.1.1", "9.9.9.9"
	require.NoError(t, repo.Submit(ctx, a, []string{shared}, "shared"))
	first := directState(t, repo, a).Latest
	require.NoError(t, repo.Decide(ctx, first.ID, admin, "approve", ""))
	require.NoError(t, repo.Submit(ctx, b, []string{shared, distinct}, "shared"))
	second := directState(t, repo, b).Latest
	require.Empty(t, second.SharedIPCounts)
	f := service.DirectAccessFilter{View: "pending", Search: shared, Page: 1, PageSize: 1}
	rows, total, err := repo.List(ctx, f)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, b, rows[0].UserID)
	require.Equal(t, map[string]int{shared: 1}, rows[0].SharedIPCounts)
	requireDirectAllowed(t, repo, 0, shared, true)
	requireDirectAllowed(t, repo, b, shared, false)
	requireDirectAllowed(t, repo, 0, distinct, false)
	require.NoError(t, repo.Decide(ctx, second.ID, admin, "approve", ""))
	requireDirectAllowed(t, repo, b, shared, true)
	requireDirectAllowed(t, repo, a, distinct, false)
	requireDirectAllowed(t, repo, 0, distinct, true)
	ok, err := repo.Allowed(ctx, a, shared, "other.example.com")
	require.NoError(t, err)
	require.False(t, ok)

	unfiltered, n, err := repo.List(ctx, service.DirectAccessFilter{View: "active", Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	require.Len(t, unfiltered, 2)
	require.Equal(t, map[string]int{shared: 1}, unfiltered[0].SharedIPCounts)
	f.View = "active"
	f.Page = 2
	rows, total, err = repo.List(ctx, f)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Equal(t, a, rows[0].UserID)
	f.Page = 1
	f.Search = strings.ToUpper(first.UserEmail)
	rows, total, err = repo.List(ctx, f)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, first.ID, rows[0].ID)
	require.NoError(t, repo.Decide(ctx, first.ID, admin, "revoke", "test"))
	requireDirectAllowed(t, repo, a, shared, false)
	requireDirectAllowed(t, repo, b, shared, true)
	requireDirectAllowed(t, repo, 0, shared, true)
	cfg, err := repo.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = false
	require.NoError(t, repo.SaveConfig(ctx, *cfg))
	requireDirectAllowed(t, repo, 0, shared, false)
	requireDirectAllowed(t, repo, b, shared, false)
	cfg.Enabled = true
	require.NoError(t, repo.SaveConfig(ctx, *cfg))
	_, err = integrationDB.ExecContext(ctx, "UPDATE users SET status='disabled' WHERE id=$1", b)
	require.NoError(t, err)
	requireDirectAllowed(t, repo, 0, shared, false)
	requireDirectAllowed(t, repo, b, shared, false)
	require.Nil(t, directState(t, repo, b).Active)
	require.ErrorIs(t, repo.Submit(ctx, b, []string{distinct}, "disabled"), errDirectInactive)
}

func TestDirectAccessConcurrentChanges(t *testing.T) {
	ctx := t.Context()
	repo, a, _, admin := newDirectAccessFixture(t)
	race := func(fn func() error, conflict error) {
		t.Helper()
		start := make(chan struct{})
		results := make(chan error, 6)
		for range cap(results) {
			go func() { <-start; results <- fn() }()
		}
		close(start)
		var wins int
		for range cap(results) {
			if err := <-results; err == nil {
				wins++
			} else {
				require.ErrorIs(t, err, conflict)
			}
		}
		require.Equal(t, 1, wins)
	}
	race(func() error { return repo.Submit(ctx, a, []string{"1.1.1.1"}, "test") }, errDirectPending)
	id := directState(t, repo, a).Latest.ID
	race(func() error { return repo.Decide(ctx, id, admin, "approve", "") }, errDirectConflict)
	requireDirectAllowed(t, repo, a, "1.1.1.1", true)
	race(func() error { return repo.Decide(ctx, id, admin, "revoke", "test") }, errDirectConflict)
	requireDirectAllowed(t, repo, a, "1.1.1.1", false)
}

func TestDirectAccessApproveAndRevokeRace(t *testing.T) {
	ctx := t.Context()
	repo, a, _, admin := newDirectAccessFixture(t)
	require.NoError(t, repo.Submit(ctx, a, []string{"1.1.1.1"}, "first"))
	id := directState(t, repo, a).Latest.ID
	require.NoError(t, repo.Decide(ctx, id, admin, "approve", ""))
	require.NoError(t, repo.Submit(ctx, a, []string{"8.8.8.8"}, "switch"))
	change := directState(t, repo, a).Latest.ID

	// Both admins acted on the same version. The stale operation must not
	// resurrect the old grant or remove a grant approved in the meantime.
	revoke := make(chan error, 1)
	go func() { revoke <- repo.Decide(ctx, id, admin, "revoke", "stop") }()
	approval := repo.Decide(ctx, change, admin, "approve", "")
	revocation := <-revoke
	state := directState(t, repo, a)
	if approval == nil {
		require.ErrorIs(t, revocation, errDirectConflict)
		require.NotNil(t, state.Active)
		require.Equal(t, change, state.Active.ID)
	} else {
		require.ErrorIs(t, approval, errDirectConflict)
		require.NoError(t, revocation)
		require.Nil(t, state.Active)
		require.Equal(t, "revoked", state.Latest.Status)
	}
	requireDirectAllowed(t, repo, a, "1.1.1.1", false)
	requireDirectAllowed(t, repo, a, "8.8.8.8", approval == nil)
}
