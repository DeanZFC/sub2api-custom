package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type accountChannelTagRepositoryStub struct {
	AccountRepository
	AccountChannelTagManager
	deleteID      int64
	expectedCount int64
}

func (r *accountChannelTagRepositoryStub) DeleteAccountChannelTag(_ context.Context, id, expectedCount int64) error {
	r.deleteID, r.expectedCount = id, expectedCount
	return nil
}

func (r *accountChannelTagRepositoryStub) SaveAccountChannelTag(_ context.Context, tag AccountChannelTag) (*AccountChannelTag, error) {
	return &tag, nil
}
func (r *accountChannelTagRepositoryStub) ListWithFilters(ctx context.Context, params pagination.PaginationParams, platform, accountType, status, search string, groupID int64, privacyMode string) ([]Account, *pagination.PaginationResult, error) {
	id, ok := AccountChannelTagFilter(ctx)
	if !ok {
		return nil, nil, ErrChannelTagInvalid
	}
	return []Account{{ID: id + 1}}, &pagination.PaginationResult{Total: 1}, nil
}

func TestAccountChannelTagValidationAndScope(t *testing.T) {
	s := &adminServiceImpl{accountRepo: &accountChannelTagRepositoryStub{}}
	ctx := context.Background()
	tag, err := s.SaveAccountChannelTag(ctx, AccountChannelTag{Name: "  云帆 API  "})
	require.NoError(t, err)
	require.Equal(t, "云帆 API", tag.Name)
	require.Regexp(t, `^#[0-9A-F]{6}$`, tag.Color)
	for _, bad := range []AccountChannelTag{{Name: "   "}, {Name: "A\nB"}, {Name: strings.Repeat("云", 65)}, {Name: "test", Color: "red"}} {
		_, err = s.SaveAccountChannelTag(ctx, bad)
		require.Error(t, err)
	}
	restricted := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{})
	_, err = s.ListAccountChannelTags(restricted, true)
	require.ErrorIs(t, err, ErrChannelTagDenied)
	_, err = s.CreateAccount(restricted, &CreateAccountInput{ChannelTagID: new(int64)})
	require.ErrorIs(t, err, ErrChannelTagDenied)
	_, err = s.UpdateAccount(restricted, 23, &UpdateAccountInput{ChannelTagID: new(int64)})
	require.ErrorIs(t, err, ErrChannelTagDenied)
	for _, id := range []int64{0, 99} {
		ids, err := s.resolveBulkUpdateTargetIDs(ctx, &BulkUpdateAccountFilters{ChannelTagID: &id})
		require.NoError(t, err)
		require.Equal(t, []int64{id + 1}, ids)
	}
}

func TestAccountChannelTagDeleteValidationAndScope(t *testing.T) {
	repo := &accountChannelTagRepositoryStub{}
	s := &adminServiceImpl{accountRepo: repo}
	ctx := context.Background()
	restricted := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{})
	require.ErrorIs(t, s.DeleteAccountChannelTag(restricted, 7, 2), ErrChannelTagDenied)
	require.ErrorIs(t, s.DeleteAccountChannelTag(ctx, 0, 2), ErrChannelTagInvalid)
	require.ErrorIs(t, s.DeleteAccountChannelTag(ctx, 7, -1), ErrChannelTagInvalid)
	require.Zero(t, repo.deleteID)
	require.Zero(t, repo.expectedCount)
	require.NoError(t, s.DeleteAccountChannelTag(ctx, 7, 2))
	require.Equal(t, int64(7), repo.deleteID)
	require.Equal(t, int64(2), repo.expectedCount)
}
