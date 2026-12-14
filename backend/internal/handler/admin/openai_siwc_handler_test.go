package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type siwcHandlerStub struct{ openAIOAuthOperations }

func (s siwcHandlerStub) ExchangeCode(_ context.Context, in *service.OpenAIExchangeCodeInput) (*service.OpenAITokenInfo, error) {
	if in.OwnerID != 23 || in.ClientID != "oaiapp_test" {
		return nil, service.ErrAccountNotFound
	}
	return &service.OpenAITokenInfo{OAuthClient: "siwc", SIWCGrant: "one-use", AccessToken: "mock-long-lived", RefreshToken: "mock-rotation"}, nil
}

func TestSIWCAdminAuthAndExchange(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	auth := service.NewOpenAIOAuthService(nil, nil)
	t.Cleanup(auth.Stop)
	h := NewOpenAIOAuthHandler(auth, nil, nil, nil)
	post := func(method string, handler gin.HandlerFunc, payload string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/openai", strings.NewReader(payload))
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 23})
		c.Set("auth_method", method)
		handler(c)
		return rec
	}
	const start = `{"oauth_client":"siwc","agent_name":"Sub2API"}`
	denied := post("admin_api_key", h.GenerateAuthURL, start)
	require.Equal(t, http.StatusForbidden, denied.Code)
	begin := post("jwt", h.GenerateAuthURL, start)
	require.Equal(t, http.StatusOK, begin.Code)
	require.Contains(t, gjson.Get(begin.Body.String(), "data.auth_url").String(), "chatgpt.tokens.use.direct")
	h.openaiOAuthService = siwcHandlerStub{}
	finish := post("jwt", h.ExchangeCode, `{"session_id":"test","state":"state","code":"test","client_id":"oaiapp_test"}`)
	require.Equal(t, http.StatusOK, finish.Code)
	require.Equal(t, "no-store", finish.Header().Get("Cache-Control"))
	require.Equal(t, "one-use", gjson.Get(finish.Body.String(), "data.siwc_grant").String())
	require.NotContains(t, finish.Body.String(), "mock-")
}
