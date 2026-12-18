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

func TestGroupHandlerCacheControl(t *testing.T) {
	svc := newStubAdminService()
	svc.groups = []service.Group{{ID: 1, Platform: service.PlatformOpenAI, CacheControlEnabled: true, CacheHitRateLimit: 71.25}}
	h := NewGroupHandler(svc, nil, nil)
	r := gin.New()
	r.GET("/groups", h.GetAll)
	r.POST("/groups", h.Create)
	r.PUT("/groups/:id", h.Update)
	request := func(method, path, body string) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		return res.Body.String()
	}

	response := request(http.MethodGet, "/groups", "")
	require.Contains(t, response, `"cache_control_enabled":true`)
	require.Contains(t, response, `"cache_hit_rate_limit":71.25`)

	request(http.MethodPost, "/groups", `{"name":"cache","platform":"openai","cache_control_enabled":true,"cache_hit_rate_limit":0}`)
	require.Len(t, svc.createdGroups, 1)
	require.True(t, svc.createdGroups[0].CacheControlEnabled)
	require.Equal(t, new(0.0), svc.createdGroups[0].CacheHitRateLimit)

	request(http.MethodPut, "/groups/1", `{"cache_control_enabled":false}`)
	request(http.MethodPut, "/groups/1", `{"cache_hit_rate_limit":83.01}`)
	require.Len(t, svc.updatedGroups, 2)
	require.Equal(t, new(false), svc.updatedGroups[0].CacheControlEnabled)
	require.Nil(t, svc.updatedGroups[0].CacheHitRateLimit)
	require.Nil(t, svc.updatedGroups[1].CacheControlEnabled)
	require.Equal(t, new(83.01), svc.updatedGroups[1].CacheHitRateLimit)
}
