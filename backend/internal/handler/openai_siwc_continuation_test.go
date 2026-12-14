package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSIWCResponseAccountRouting(t *testing.T) {
	siwc := &service.Account{ID: 7, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{"oauth_client": "siwc"}}
	oauth := &service.Account{ID: 7, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
	key := &service.Account{ID: 7, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}
	for _, tc := range []struct {
		name    string
		boundID int64
		account *service.Account
		sticky  bool
		want    bool
	}{
		{"original connection owner", 7, siwc, true, true},
		{"session affinity alone is insufficient", 7, siwc, false, false},
		{"different SIWC account", 8, siwc, true, false},
		{"original account changed to OAuth", 7, oauth, true, false},
		{"API key fallback", 7, key, true, false},
		{"no candidate", 7, nil, false, false},
		{"unrelated API key continuation", 0, key, false, true},
		{"new SIWC request", 0, siwc, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selection := &service.AccountSelectionResult{Account: tc.account}
			require.Equal(t, tc.want, matchesSIWCResponseAccount(tc.boundID, selection, tc.sticky))
		})
	}
	require.False(t, matchesSIWCResponseAccount(7, nil, true))
}

func TestSIWCHTTPContinuationReleasesFallbackSelection(t *testing.T) {
	for _, streamStarted := range []bool{false, true} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		released := 0
		selection := &service.AccountSelectionResult{
			Account:     &service.Account{ID: 8, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey},
			Acquired:    true,
			ReleaseFunc: func() { released++ },
		}
		h := &OpenAIGatewayHandler{}
		require.True(t, h.checkSIWCHTTPContinuation(c, 0, selection, false, streamStarted))
		require.Zero(t, released)
		require.Empty(t, rec.Body.String())
		require.False(t, h.checkSIWCHTTPContinuation(c, 7, selection, false, streamStarted))
		require.Equal(t, 1, released)
		require.Nil(t, selection.ReleaseFunc)
		require.Contains(t, rec.Body.String(), "previous_response_not_found")
		require.Contains(t, rec.Body.String(), "full input history")
		require.NotContains(t, strings.ToLower(rec.Body.String()), "siwc")
		if streamStarted {
			require.Contains(t, rec.Body.String(), "response.failed")
		} else {
			require.Equal(t, http.StatusBadRequest, rec.Code)
		}
	}
}

func TestSIWCFailoverRuleDoesNotExposeInternalLabel(t *testing.T) {
	for _, stream := range []bool{true, false} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		h := newBodyLimitPassthroughHandler(t, newBodyLimitPassthroughRule(http.StatusBadRequest, "SiWc request too large"))
		h.handleFailoverExhausted(c, bodyLimitFailoverTestError(), stream)
		require.Contains(t, rec.Body.String(), "request too large")
		require.NotContains(t, strings.ToLower(rec.Body.String()), "siwc")
	}
}
