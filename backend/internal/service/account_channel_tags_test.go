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
	_, err = s.ListAccountChannelTags(restricted)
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
