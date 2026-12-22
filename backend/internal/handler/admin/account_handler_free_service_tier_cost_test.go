package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpenAIFreeServiceTierCostAdminValidationBeforeMutation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := newStubAdminService()
	stub.getAccountResult = &service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
	accounts := NewAccountHandler(stub, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	oauth := NewOpenAIOAuthHandler(nil, stub, nil, nil)
	router := gin.New()
	router.POST("/create", accounts.Create)
	router.POST("/batch", accounts.BatchCreate)
	router.POST("/apply/:id", accounts.ApplyOAuthCredentials)
	router.POST("/import", accounts.ImportCodexSession)
	router.POST("/pat", oauth.CreateAccountFromCodexPAT)

	const bad = `"extra":{"openai_free_fast_cost_enabled":true,"openai_free_ultrafast_cost_enabled":null}`
	const account = `"name":"account","platform":"openai","type":"apikey","credentials":{"api_key":"test"}`
	for _, tc := range []struct{ path, body string }{
		{"/create", `{` + account + `,` + bad + `}`},
		{"/batch", `{"accounts":[{` + account + `},{` + account + `,` + bad + `}]}`},
		{"/apply/1", `{"type":"oauth","credentials":{"access_token":"test"},` + bad + `}`},
		{"/import", `{"content":"test",` + bad + `}`},
		{"/pat", `{"access_token":"test",` + bad + `}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "OPENAI_FREE_SERVICE_TIER_COST_INVALID")
			require.Empty(t, stub.createdAccounts)
			require.Zero(t, stub.updateAccountCalls)
			require.Zero(t, stub.updateAccountExtraCalls)
		})
	}
}
