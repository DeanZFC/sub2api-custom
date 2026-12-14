//go:build unit

package service

import (
	"context"
	"net/url"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

func TestSIWCManualRefreshUsesLeaseAndRotatesOnce(t *testing.T) {
	account := &Account{ID: 202, Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{
		"oauth_client": "siwc", "siwc_owner_id": "101", "siwc_host_id": "urn:uuid:test", "siwc_subject": "mock-sub",
		"siwc_scope": openai.SIWCScope, "client_id": "oaiapp_test", "refresh_token": "old-rt", "access_token": "old-at",
	}}
	repo := &refreshAPIAccountRepo{account: snapshotOAuthRefreshAccount(account)}
	svc := NewOpenAIOAuthService(nil, nil)
	t.Cleanup(svc.Stop)
	svc.siwcRefreshAPI = NewOAuthRefreshAPI(repo, nil)
	requests := 0
	svc.siwcTokenRequest = func(_ context.Context, _ string, form url.Values, nonce, subject string) (*openai.SIWCTokenResponse, *openai.SIWCIdentity, error) {
		requests++
		return &openai.SIWCTokenResponse{TokenResponse: openai.TokenResponse{TokenType: "bearer", ExpiresIn: 3600, AccessToken: "new-at", RefreshToken: "new-rt"}}, nil, nil
	}
	// Manual refresh is an administrator operation and no longer requires the
	// administrator who originally authorized the account.
	for range 2 {
		rotated, err := svc.RefreshSIWCAccount(context.Background(), account)
		require.NoError(t, err)
		require.Equal(t, "new-rt", rotated.GetOpenAIRefreshToken())
		require.Equal(t, "new-at", rotated.GetOpenAIAccessToken())
		require.Equal(t, int64(101), rotated.SIWCOwnerID())
	}
	require.Equal(t, 1, requests)
	require.Equal(t, 1, repo.openAISuccessCASCalls)
}
