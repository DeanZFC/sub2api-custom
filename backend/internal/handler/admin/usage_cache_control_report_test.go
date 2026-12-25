package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type cacheReportCapture struct {
	service.UsageLogRepository
	filter service.CacheControlReportFilter
}

func (r *cacheReportCapture) GetCacheControlReport(_ context.Context, f service.CacheControlReportFilter) (*service.CacheControlReport, error) {
	r.filter = f
	return &service.CacheControlReport{Summary: service.CacheControlMetrics{NetAmount: new(-.25)}}, nil
}

func TestCacheControlReportFiltersAndAccess(t *testing.T) {
	repo := &cacheReportCapture{}
	h := NewUsageHandler(service.NewUsageService(repo, nil, nil, nil), nil, nil, nil)
	request := func(query, role string, scoped bool) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/admin/usage/cache-control?"+query, nil)
		if role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
		if scoped {
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{}))
		}
		h.CacheControlReport(c)
		require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		return rec
	}
	const dates = "start_date=2030-03-10&end_date=2030-03-10&timezone=America%2FNew_York"
	require.Equal(t, 401, request(dates, "", false).Code)
	require.Equal(t, 403, request(dates, service.RoleUser, false).Code)
	require.Equal(t, 403, request(dates, service.RoleAdmin, true).Code)
	for _, query := range []string{
		"", "start_date=2025-01-01&end_date=2024-12-31&timezone=UTC",
		"start_date=2025-01-01&end_date=2025-01-01&timezone=invalid",
		dates + "&user_id=0", dates + "&group_id=-1", dates + "&channel_id=-5",
		dates + "&billing_type=2", dates + "&model=%00", dates + "&exact_only=x",
	} {
		require.Equal(t, 400, request(query, service.RoleAdmin, false).Code, query)
	}
	require.Zero(t, repo.filter)
	rec := request(dates+"&group_id=45&channel_id=0&user_id=2&billing_type=0&model=test&exact_only=true", service.RoleAdmin, false)
	require.Equal(t, 200, rec.Code)
	require.Equal(t, -.25, gjson.GetBytes(rec.Body.Bytes(), "data.summary.net_amount").Float())
	f := repo.filter
	require.Equal(t, 23*time.Hour, f.End.Sub(f.Start))
	require.Equal(t, new(int64(45)), f.GroupID)
	require.Equal(t, new(int64(0)), f.ChannelID)
	require.Equal(t, new(int64(2)), f.UserID)
	require.Equal(t, new(int8(0)), f.BillingType)
	require.Equal(t, "test", f.Model)
	require.True(t, f.ExactOnly)
}
