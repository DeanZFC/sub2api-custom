package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSIWCAccountSchedulingShared(t *testing.T) {
	a := siwcTransportTestAccount()
	owner := context.WithValue(context.Background(), ctxkey.UserID, int64(42))
	other := WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, int64(99)))
	ownerResponses := WithSIWCResponses(owner)
	for _, ctx := range []context.Context{context.Background(), owner} {
		require.False(t, openAISchedulingPlatformMatchesAccount(ctx, a, PlatformOpenAI))
		require.False(t, a.IsSchedulableForModelWithContext(ctx, "gpt-5.4"))
	}
	for _, ctx := range []context.Context{ownerResponses, other} {
		require.True(t, openAISchedulingPlatformMatchesAccount(ctx, a, PlatformOpenAI))
		require.True(t, a.IsSchedulableForModelWithContext(ctx, "gpt-5.4"))
	}
	require.True(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityResponses))
	require.False(t, a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityLive))
	require.False(t, a.SupportsOpenAIImageCapability(OpenAIImagesCapabilityNative))
	require.False(t, a.UsesOpenAICodexProtocol())
	require.False(t, openAISchedulingModelSupported(ownerResponses, a, "gpt-5.4", true))
	delete(a.Credentials, "siwc_owner_id")
	require.True(t, a.SIWCAllowed(other))
	require.False(t, a.SIWCAllowed(owner))
	delete(a.Credentials, "oauth_client")
	require.True(t, a.SIWCAllowed(context.Background()))
	require.True(t, a.UsesOpenAICodexProtocol())
}

func TestSIWCAccountGrantAndEdit(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserID, int64(42))
	a := siwcTransportTestAccount()
	a.Credentials["siwc_subject"] = "subject"
	a.Credentials["siwc_host_id"] = "host"
	a.Credentials["client_id"] = "app-test"
	a.Credentials["refresh_token"] = "test-refresh"
	input := &CreateAccountInput{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: a.Credentials}
	require.Error(t, prepareSIWCCreate(ctx, input))
	const ref = "test-siwc-account-create"
	siwcGrants.Store(ref, &pendingSIWCGrant{ownerID: 42, expires: time.Now().Add(time.Minute), credentials: a.Credentials})
	defer siwcGrants.Delete(ref)
	input.Credentials = map[string]any{"oauth_client": "siwc", "siwc_grant": ref}
	require.Error(t, prepareSIWCCreate(context.Background(), input))
	require.NoError(t, prepareSIWCCreate(ctx, input))
	require.NotContains(t, input.Credentials, "siwc_grant")
	require.Equal(t, a.Credentials, input.Credentials)
	require.Error(t, prepareSIWCCreate(ctx, input))
	for _, fields := range []map[string]any{{"oauth_client": "codex"}, {"siwc_owner_id": "99"}, {"client_id": "different"}, {"siwc_subject": "another"}} {
		require.Error(t, prepareSIWCUpdate(context.Background(), a, &UpdateAccountInput{Credentials: fields}))
	}
	require.NoError(t, prepareSIWCUpdate(context.Background(), a, &UpdateAccountInput{}))
	require.Error(t, prepareSIWCUpdate(ctx, a, &UpdateAccountInput{Type: AccountTypeAPIKey}))
	edit := &UpdateAccountInput{Credentials: map[string]any{"access_token": "stale", "model_mapping": map[string]any{"alias": "model"}}}
	require.NoError(t, prepareSIWCUpdate(context.Background(), a, edit))
	for _, key := range []string{"oauth_client", "siwc_owner_id", "siwc_subject", "client_id", "access_token", "refresh_token"} {
		require.Equal(t, a.Credentials[key], edit.Credentials[key])
	}
}

func TestSIWCProbes(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserID, int64(42))
	a := siwcTransportTestAccount()
	upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"OK\"}]}]}}\n\n"))}}
	svc := &AccountTestService{httpUpstream: upstream}
	// Model sync and account probes are administrator operations, not owner-only.
	req, err := svc.buildOpenAIOAuthUpstreamModelsRequest(context.Background(), a)
	require.NoError(t, err)
	require.Equal(t, "https://api.openai.com/v1/models", req.URL.String())
	require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
	ids, err := extractSIWCModels([]byte(`{"models":[{"slug":"public","visibility":"list"},{"slug":"hidden","visibility":"hide"}]}`))
	require.NoError(t, err)
	require.Equal(t, []string{"public"}, ids)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/admin/accounts/431/test", nil)
	require.NoError(t, svc.testOpenAIAccountConnection(c, a, "gpt-5.4", "Hello", ""))
	require.Equal(t, openaiPlatformAPIURL, upstream.lastReq.URL.String())
	require.True(t, HTTPUpstreamRedirectsDisabled(upstream.lastReq.Context()))
	require.Empty(t, upstream.lastReq.Header.Get("ChatGPT-Account-ID"))
	require.False(t, gjson.GetBytes(upstream.lastBody, "max_output_tokens").Exists())
	require.True(t, gjson.GetBytes(upstream.lastBody, "stream").Bool())
	require.Equal(t, gjson.False, gjson.GetBytes(upstream.lastBody, "store").Type)
}

type siwcCooldownRepo struct {
	AccountRepository
	id       int64
	deadline time.Time
}

func (r *siwcCooldownRepo) SetRateLimited(_ context.Context, id int64, deadline time.Time) error {
	r.id = id
	r.deadline = deadline
	return nil
}
func TestSIWCRateLimitCooldown(t *testing.T) {
	repo := &siwcCooldownRepo{}
	a := siwcTransportTestAccount()
	recordSIWCRateLimit(context.Background(), repo, a, http.Header{"Retry-After": {"74"}})
	require.Equal(t, a.ID, repo.id)
	require.WithinDuration(t, time.Now().Add(74*time.Second), repo.deadline, time.Second)
	recordSIWCRateLimit(context.Background(), repo, a, nil)
	require.WithinDuration(t, time.Now().Add(5*time.Minute), repo.deadline, time.Second)
}

func TestSIWCResponsesSchedulerShared(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	a := siwcTransportTestAccount()
	require.False(t, a.IsOpenAIPassthroughEnabled())
	svc := &OpenAIGatewayService{accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{*a}}, cache: &schedulerTestGatewayCache{}, cfg: &config.Config{}, concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{})}
	groupID := int64(10106)
	for _, user := range []int64{42, 22} {
		ctx := WithSIWCResponses(context.WithValue(context.Background(), ctxkey.UserID, user))
		selection, _, err := svc.SelectAccountWithSchedulerForCapability(ctx, &groupID, "", "test-affinity", "gpt-5.1", nil, OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityChatCompletions, false, false, true, PlatformOpenAI)
		require.NoError(t, err, "user %d", user)
		require.NotNil(t, selection)
		require.Equal(t, a.ID, selection.Account.ID)
		if selection.ReleaseFunc != nil {
			selection.ReleaseFunc()
		}
	}
}

func TestSIWCReauthorizationByAnotherAdmin(t *testing.T) {
	account := siwcTransportTestAccount()
	account.Credentials["siwc_subject"] = "subject"
	account.Credentials["siwc_host_id"] = "host"
	account.Credentials["client_id"] = "app-test"
	account.Credentials["refresh_token"] = "old-rt"
	const ref = "test-siwc-reauth-other-admin"
	siwcGrants.Store(ref, &pendingSIWCGrant{
		ownerID:   44,
		accountID: account.ID,
		expires:   time.Now().Add(time.Minute),
		credentials: map[string]any{
			"oauth_client": "siwc", "siwc_owner_id": "44", "siwc_subject": "subject",
			"siwc_host_id": "host", "client_id": "app-test", "access_token": "new-at",
			"refresh_token": "new-rt", "siwc_scope": "scope",
		},
	})
	defer siwcGrants.Delete(ref)
	ctx := context.WithValue(context.Background(), ctxkey.UserID, int64(44))
	input := &UpdateAccountInput{Credentials: map[string]any{"oauth_client": "siwc", "siwc_grant": ref}}
	require.NoError(t, prepareSIWCUpdate(ctx, account, input))
	require.Equal(t, "44", input.Credentials["siwc_owner_id"])
	require.Equal(t, "new-at", input.Credentials["access_token"])
	require.NotContains(t, input.Credentials, "siwc_grant")
}
