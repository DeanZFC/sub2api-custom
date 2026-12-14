package service

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestSIWCOAuthRegistrationBoundToOwner(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	ctx := context.WithValue(context.Background(), ctxkey.UserID, int64(33))
	svc := NewOpenAIOAuthService(nil, &openaiOAuthClientAuthURLStub{})
	t.Cleanup(svc.Stop)
	result, err := svc.GenerateSIWCAuthURL(ctx, 33, nil, "Sub2API", nil)
	require.NoError(t, err)
	parsed, err := url.Parse(result.AuthURL)
	require.NoError(t, err)
	require.Equal(t, "auth.openai.com", parsed.Host)
	params := parsed.Query()
	require.Equal(t, openai.SIWCBootstrap, params.Get("client_id"))
	require.Equal(t, openai.SIWCRedirectURI, params.Get("redirect_uri"))
	require.Equal(t, "Sub2API", params.Get("agent_name_hint"))
	require.NotEmpty(t, params.Get("ext_agent_host_id"))
	require.NotEmpty(t, params.Get("nonce"))
	require.NotEmpty(t, params.Get("code_challenge"))
	second, err := svc.GenerateSIWCAuthURL(ctx, 33, nil, "Sub2API", nil)
	require.NoError(t, err)
	secondURL, err := url.Parse(second.AuthURL)
	require.NoError(t, err)
	require.Equal(t, params.Get("ext_agent_host_id"), secondURL.Query().Get("ext_agent_host_id"))
	require.NotEqual(t, params.Get("nonce"), secondURL.Query().Get("nonce"))

	requests := 0
	svc.siwcTokenRequest = func(_ context.Context, _ string, form url.Values, nonce, subject string) (*openai.SIWCTokenResponse, *openai.SIWCIdentity, error) {
		requests++
		require.Equal(t, params.Get("nonce"), nonce)
		require.Empty(t, subject)
		require.Equal(t, "authorization_code", form.Get("grant_type"))
		require.Equal(t, "oaiapp_test", form.Get("client_id"))
		require.Equal(t, openai.SIWCRedirectURI, form.Get("redirect_uri"))
		return &openai.SIWCTokenResponse{TokenResponse: openai.TokenResponse{
			AccessToken: "mock-at", RefreshToken: "mock-rt", ExpiresIn: 3600, TokenType: "Bearer", Scope: openai.SIWCScope,
		}}, &openai.SIWCIdentity{RegisteredClaims: jwt.RegisteredClaims{Subject: "subject"}}, nil
	}
	input := &OpenAIExchangeCodeInput{SessionID: result.SessionID, Code: "code", State: params.Get("state"), ClientID: "oaiapp_test", OwnerID: 22}
	_, err = svc.ExchangeCode(ctx, input)
	require.Error(t, err)
	require.Zero(t, requests)
	input.OwnerID = 33
	tokens, err := svc.ExchangeCode(ctx, input)
	require.NoError(t, err)
	require.Empty(t, tokens.AccessToken)
	require.Empty(t, tokens.RefreshToken)
	require.NotEmpty(t, tokens.SIWCGrant)
	credentials := map[string]any{"oauth_client": "siwc", "siwc_grant": tokens.SIWCGrant}
	_, err = ResolveSIWCGrant(ctx, 999, credentials)
	require.Error(t, err)
	_, err = ResolveSIWCGrant(context.WithValue(ctx, ctxkey.UserID, int64(22)), 0, credentials)
	require.Error(t, err)
	consumed, err := ResolveSIWCGrant(ctx, 0, credentials)
	require.NoError(t, err)
	require.True(t, consumed)
	require.Equal(t, "mock-at", credentials["access_token"])
	require.Equal(t, "33", credentials["siwc_owner_id"])
	require.Equal(t, "subject", credentials["siwc_subject"])
	_, err = ResolveSIWCGrant(ctx, 0, map[string]any{"oauth_client": "siwc", "siwc_grant": tokens.SIWCGrant})
	require.Error(t, err)
	_, err = svc.ExchangeCode(ctx, input)
	require.Error(t, err)
	require.Equal(t, 1, requests)
}

func TestSIWCOAuthAgentName(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	ctx := context.WithValue(context.Background(), ctxkey.UserID, int64(33))
	svc := NewOpenAIOAuthService(nil, &openaiOAuthClientAuthURLStub{})
	t.Cleanup(svc.Stop)

	limit := strings.Repeat("名", 170) + "AI" // 512 UTF-8 bytes
	for _, name := range []string{"桌面 助手 & 工具", limit} {
		result, err := svc.GenerateSIWCAuthURL(ctx, 33, nil, " \u3000"+name+"\u3000 ", nil)
		require.NoError(t, err)
		parsed, err := url.Parse(result.AuthURL)
		require.NoError(t, err)
		require.Equal(t, []string{name}, parsed.Query()["agent_name_hint"])
	}
	for _, name := range []string{"", " \u3000 ", limit + "x"} {
		result, err := svc.GenerateSIWCAuthURL(ctx, 33, nil, name, nil)
		require.Nil(t, result)
		require.Equal(t, "SIWC_APP_NAME", infraerrors.Reason(err))
	}

	account := &Account{ID: 17, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{
		"oauth_client": "siwc", "siwc_owner_id": "33", "siwc_subject": "mock-sub", "client_id": "oaiapp_test",
	}}
	for _, name := range []string{"", "新名称"} {
		result, err := svc.GenerateSIWCAuthURL(ctx, 33, nil, name, account)
		require.NoError(t, err)
		parsed, err := url.Parse(result.AuthURL)
		require.NoError(t, err)
		require.Equal(t, "oaiapp_test", parsed.Query().Get("client_id"))
		require.False(t, parsed.Query().Has("agent_name_hint"))
	}
	// Re-authorization is an administrator operation, not an owner-only action.
	otherAdmin := context.WithValue(context.Background(), ctxkey.UserID, int64(44))
	result, err := svc.GenerateSIWCAuthURL(otherAdmin, 44, nil, "", account)
	require.NoError(t, err)
	parsed, err := url.Parse(result.AuthURL)
	require.NoError(t, err)
	require.Equal(t, "oaiapp_test", parsed.Query().Get("client_id"))
}

func TestSIWCRefreshUsesRotationAndMinimumTime(t *testing.T) {
	svc := NewOpenAIOAuthService(nil, &openaiOAuthClientAuthURLStub{})
	t.Cleanup(svc.Stop)
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{
		"oauth_client": "siwc", "siwc_owner_id": "101", "siwc_host_id": "urn:uuid:test", "siwc_subject": "mock-sub",
		"siwc_scope": openai.SIWCScope, "client_id": "oaiapp_test", "refresh_token": "old-rt",
		"siwc_earliest_refresh_at": time.Now().Add(time.Hour).Format(time.RFC3339),
	}}
	svc.siwcTokenRequest = func(_ context.Context, _ string, form url.Values, nonce, subject string) (*openai.SIWCTokenResponse, *openai.SIWCIdentity, error) {
		require.Equal(t, "refresh_token", form.Get("grant_type"))
		require.Equal(t, "oaiapp_test", form.Get("client_id"))
		require.Equal(t, "old-rt", form.Get("refresh_token"))
		require.Empty(t, form.Get("scope"))
		require.Empty(t, nonce)
		require.Equal(t, "mock-sub", subject)
		return &openai.SIWCTokenResponse{TokenResponse: openai.TokenResponse{TokenType: "bearer", ExpiresIn: 3600,
			AccessToken: "new-at", RefreshToken: "new-rt"}, EarliestRefreshAt: []byte(`"2035-01-02T03:04:05Z"`)}, nil, nil
	}
	require.True(t, siwcRefreshDeferred(account))
	_, err := svc.RefreshAccountToken(context.Background(), account)
	require.Error(t, err)
	account.Credentials["siwc_earliest_refresh_at"] = time.Now().Add(-time.Hour).Format(time.RFC3339)
	token, err := svc.RefreshAccountToken(context.Background(), account)
	require.NoError(t, err)
	data := svc.BuildAccountCredentials(token)
	require.Equal(t, "new-at", data["access_token"])
	require.Equal(t, "new-rt", data["refresh_token"])
	require.Equal(t, openai.SIWCScope, data["siwc_scope"])
	require.Equal(t, "2035-01-02T03:04:05Z", data["siwc_earliest_refresh_at"])
	require.Equal(t, "101", data["siwc_owner_id"])
}
