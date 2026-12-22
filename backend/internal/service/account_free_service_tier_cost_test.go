//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestOpenAIFreeServiceTierCostFlagsAreIndependent(t *testing.T) {
	fast := &Account{Platform: PlatformOpenAI, Extra: map[string]any{OpenAIFreeFastCostEnabledKey: true}}
	ultra := &Account{Platform: PlatformOpenAI, Extra: map[string]any{OpenAIFreeUltrafastCostEnabledKey: true}}
	other := &Account{Platform: PlatformGrok, Extra: map[string]any{OpenAIFreeFastCostEnabledKey: true, OpenAIFreeUltrafastCostEnabledKey: true}}
	for _, tier := range []string{"priority", "fast", "ultrafast", "flex", "default", ""} {
		require.Equal(t, tier == "priority" || tier == "fast", fast.waivesOpenAIServiceTierCost(tier), tier)
		require.Equal(t, tier == "ultrafast", ultra.waivesOpenAIServiceTierCost(tier), tier)
		require.False(t, other.waivesOpenAIServiceTierCost(tier), tier)
	}
}

func TestOpenAIFreeServiceTierCostExtra(t *testing.T) {
	ctx := context.Background()
	repo := &serviceTierExtraRepoStub{}
	svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
	input := &CreateAccountInput{
		Name: "relay", Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "test"}, SkipDefaultGroupBind: true,
	}
	account, err := svc.CreateAccount(ctx, input)
	require.NoError(t, err)
	require.False(t, account.HasFreeOpenAIFastCost())
	require.False(t, account.HasFreeOpenAIUltrafastCost())
	require.NotContains(t, repo.createdAccount.Extra, OpenAIFreeFastCostEnabledKey)
	require.NotContains(t, repo.createdAccount.Extra, OpenAIFreeUltrafastCostEnabledKey)

	input.Extra = map[string]any{OpenAIFreeFastCostEnabledKey: true, OpenAIFreeUltrafastCostEnabledKey: true}
	account, err = svc.CreateAccount(ctx, input)
	require.NoError(t, err)
	require.True(t, account.HasFreeOpenAIFastCost())
	require.True(t, account.HasFreeOpenAIUltrafastCost())

	patch := map[string]any{OpenAIFreeFastCostEnabledKey: false}
	updated, err := svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Extra: patch})
	require.NoError(t, err)
	require.False(t, updated.HasFreeOpenAIFastCost())
	require.True(t, updated.HasFreeOpenAIUltrafastCost())
	require.NotContains(t, patch, OpenAIFreeUltrafastCostEnabledKey)

	updated, err = svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Extra: map[string]any{}})
	require.NoError(t, err)
	require.Equal(t, false, updated.Extra[OpenAIFreeFastCostEnabledKey])
	require.True(t, updated.HasFreeOpenAIUltrafastCost())
	dup, err := svc.DuplicateAccount(ctx, account.ID, "", "")
	require.NoError(t, err)
	require.False(t, dup.HasFreeOpenAIFastCost())
	require.True(t, dup.HasFreeOpenAIUltrafastCost())

	require.NoError(t, svc.UpdateAccountExtra(ctx, account.ID, map[string]any{OpenAIFreeUltrafastCostEnabledKey: false}))
	require.Equal(t, map[string]any{OpenAIFreeUltrafastCostEnabledKey: false}, repo.lastUpdateExtra)
}

func TestOpenAIFreeServiceTierCostRejectsMalformedWrites(t *testing.T) {
	ctx := context.Background()
	for _, key := range []string{OpenAIFreeFastCostEnabledKey, OpenAIFreeUltrafastCostEnabledKey} {
		for _, bad := range []any{nil, 1, "false", []bool{true}} {
			extra := map[string]any{key: bad}
			repo := &serviceTierExtraRepoStub{account: &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}}
			svc := &adminServiceImpl{accountRepo: repo}
			_, err := svc.CreateAccount(ctx, &CreateAccountInput{Platform: PlatformOpenAI, Extra: extra})
			require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
			require.Nil(t, repo.createdAccount)
			_, err = svc.UpdateAccount(ctx, 1, &UpdateAccountInput{Extra: extra})
			require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
			require.Nil(t, repo.account.Extra)
			err = svc.UpdateAccountExtra(ctx, 1, extra)
			require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
			require.Zero(t, repo.updateExtraCalls)
			_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Extra: extra})
			require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
			require.Zero(t, repo.bulkUpdateCalls)
			_, err = mergeCRSOpenAIExtra(AccountTypeOAuth, nil, extra)
			require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
		}
	}
}

func TestOpenAIFreeServiceTierCostBulkAndShadow(t *testing.T) {
	ctx := context.Background()
	parent := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	shadow := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, ParentAccountID: &parent.ID}
	repo := &serviceTierExtraRepoStub{account: shadow}
	svc := &adminServiceImpl{accountRepo: repo}
	extra := map[string]any{OpenAIFreeFastCostEnabledKey: true, OpenAIFreeUltrafastCostEnabledKey: false}
	_, err := svc.UpdateAccount(ctx, shadow.ID, &UpdateAccountInput{Extra: extra})
	require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
	err = svc.UpdateAccountExtra(ctx, shadow.ID, extra)
	require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
	require.Zero(t, repo.updateExtraCalls)
	for _, target := range []*Account{{ID: 2, Platform: PlatformGrok}, nil} {
		repo.accounts = []*Account{parent, target}
		_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Extra: extra})
		require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
		require.Zero(t, repo.bulkUpdateCalls)
	}
	repo.accounts = []*Account{shadow}
	_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{2}, Extra: extra})
	requireApplicationErrorReason(t, err, "OPENAI_FREE_SERVICE_TIER_COST_INHERITED")
	require.Zero(t, repo.bulkUpdateCalls)
	repo.accounts = []*Account{parent, shadow}
	result, err := svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Extra: extra})
	require.NoError(t, err)
	require.Equal(t, 1, result.LongContextInheritedCount)
	repo.accounts = []*Account{parent, {ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}}
	_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Extra: extra})
	require.NoError(t, err)
	require.Equal(t, extra, repo.lastBulkUpdate.Extra)
}

func TestOpenAIFreeServiceTierCostImports(t *testing.T) {
	merged, err := mergeCRSOpenAIExtra(AccountTypeOAuth, map[string]any{OpenAIFreeFastCostEnabledKey: true},
		map[string]any{OpenAIFreeUltrafastCostEnabledKey: true})
	require.NoError(t, err)
	require.Equal(t, true, merged[OpenAIFreeFastCostEnabledKey])
	require.Equal(t, true, merged[OpenAIFreeUltrafastCostEnabledKey])

	ctx := context.WithValue(context.Background(), ctxkey.UserID, int64(42))
	const ref = "test-siwc-free-service-tier"
	siwcGrants.Store(ref, &pendingSIWCGrant{ownerID: 42, expires: time.Now().Add(time.Minute), credentials: siwcTransportTestAccount().Credentials})
	defer siwcGrants.Delete(ref)
	repo := &serviceTierExtraRepoStub{}
	svc := &adminServiceImpl{accountRepo: repo}
	input := &CreateAccountInput{
		Platform: PlatformOpenAI, Type: AccountTypeOAuth, SkipDefaultGroupBind: true,
		Credentials: map[string]any{"oauth_client": "siwc", "siwc_grant": ref},
		Extra:       map[string]any{OpenAIFreeFastCostEnabledKey: "yes"},
	}
	_, err = svc.CreateAccount(ctx, input)
	require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
	input.Extra[OpenAIFreeFastCostEnabledKey] = true
	account, err := svc.CreateAccount(ctx, input)
	require.NoError(t, err, "invalid settings must not consume the SIWC grant")
	require.True(t, account.IsOpenAISIWC())
	require.True(t, account.HasFreeOpenAIFastCost())
	updated, err := svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Extra: map[string]any{OpenAIFreeUltrafastCostEnabledKey: true}})
	require.NoError(t, err)
	require.True(t, updated.HasFreeOpenAIFastCost())
	require.True(t, updated.HasFreeOpenAIUltrafastCost())
}
