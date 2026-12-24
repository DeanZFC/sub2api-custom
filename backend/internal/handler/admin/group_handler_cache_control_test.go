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
	svc.groups = []service.Group{{ID: 1, Platform: service.PlatformOpenAI, CacheControlEnabled: true, CacheHitRateLimit: 71.25,
		CacheHitRateFloor: 55.01, CacheHitRateJitter: new(0.75), CacheCompensateZero: true}}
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
	require.Contains(t, response, `"cache_hit_rate_floor":55.01`)
	require.Contains(t, response, `"cache_hit_rate_jitter":0.75`)
	require.Contains(t, response, `"cache_compensate_zero":true`)

	request(http.MethodPost, "/groups", `{"name":"cache","platform":"openai","cache_control_enabled":true,"cache_hit_rate_limit":0}`)
	require.Len(t, svc.createdGroups, 1)
	require.True(t, svc.createdGroups[0].CacheControlEnabled)
	require.Equal(t, new(0.0), svc.createdGroups[0].CacheHitRateLimit)

	request(http.MethodPost, "/groups", `{"name":"floor","platform":"openai","cache_control_enabled":true,"cache_hit_rate_floor":30.5,"cache_hit_rate_jitter":0,"cache_compensate_zero":true}`)
	require.Len(t, svc.createdGroups, 2)
	require.Nil(t, svc.createdGroups[1].CacheHitRateLimit)
	require.Equal(t, new(30.5), svc.createdGroups[1].CacheHitRateFloor)
	require.Equal(t, new(0.0), svc.createdGroups[1].CacheHitRateJitter)
	require.True(t, svc.createdGroups[1].CacheCompensateZero)

	request(http.MethodPut, "/groups/1", `{"cache_control_enabled":false}`)
	request(http.MethodPut, "/groups/1", `{"cache_hit_rate_limit":83.01,"cache_hit_rate_floor":0,"cache_hit_rate_jitter":1.5,"cache_compensate_zero":false}`)
	require.Len(t, svc.updatedGroups, 2)
	require.Equal(t, new(false), svc.updatedGroups[0].CacheControlEnabled)
	require.Nil(t, svc.updatedGroups[0].CacheHitRateLimit)
	require.Nil(t, svc.updatedGroups[0].CacheHitRateFloor)
	require.Nil(t, svc.updatedGroups[0].CacheHitRateJitter)
	require.Nil(t, svc.updatedGroups[0].CacheCompensateZero)
	require.Nil(t, svc.updatedGroups[1].CacheControlEnabled)
	require.Equal(t, new(0.0), svc.updatedGroups[1].CacheHitRateFloor)
	require.Equal(t, new(1.5), svc.updatedGroups[1].CacheHitRateJitter)
	require.Equal(t, new(false), svc.updatedGroups[1].CacheCompensateZero)
	require.Equal(t, new(83.01), svc.updatedGroups[1].CacheHitRateLimit)
}
