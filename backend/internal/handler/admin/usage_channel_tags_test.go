package admin

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type usageTagCapture struct {
	service.UsageLogRepository
	service.UsageChannelTagRepository
	filters  usagestats.UsageLogFilters
	accounts bool
	actor    int64
	backfill service.UsageTagBackfill
	expected *int64
}

func (r *usageTagCapture) GetChannelTagUsage(_ context.Context, f usagestats.UsageLogFilters, accounts bool) ([]service.ChannelTagUsage, error) {
	r.filters, r.accounts = f, accounts
	return []service.ChannelTagUsage{{AccountName: "internal-account", Requests: 2}}, nil
}

func (r *usageTagCapture) BackfillUsageTags(_ context.Context, b service.UsageTagBackfill, actor int64, expected *int64) (*service.UsageTagBackfillResult, error) {
	r.actor, r.backfill, r.expected = actor, b, expected
	return &service.UsageTagBackfillResult{Requests: 2}, nil
}

func (r *usageTagCapture) request(role string, scoped bool, route, body string) *httptest.ResponseRecorder {
	h := NewUsageHandler(service.NewUsageService(r, nil, nil, nil), nil, nil, &service.UsageCleanupService{})
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		if role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 77})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
		if scoped {
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{}))
		}
	})
	engine.GET("/tags", h.ChannelTagDistribution)
	engine.GET("/history", h.ListChannelTagBackfills)
	engine.POST("/history", h.BackfillChannelTags)
	engine.POST("/history/:id/revoke", h.RevokeChannelTagBackfill)
	engine.GET("/usage", h.List)
	engine.GET("/stats", h.Stats)
	engine.POST("/cleanup", h.CreateCleanupTask)
	rec := httptest.NewRecorder()
	method, url, _ := strings.Cut(route, " ")
	engine.ServeHTTP(rec, httptest.NewRequest(method, url, strings.NewReader(body)))
	return rec
}

func TestUsageChannelTagAdminOnly(t *testing.T) {
	r := &usageTagCapture{}
	for _, route := range []string{"GET /tags", "POST /history", "GET /history", "POST /history/5/revoke"} {
		for _, tc := range []struct {
			role   string
			scoped bool
			status int
		}{{"", false, 401}, {service.RoleUser, false, 403}, {service.RoleAdmin, true, 403}} {
			response := r.request(tc.role, tc.scoped, route, "")
			require.Equal(t, tc.status, response.Code, route)
			require.NotContains(t, response.Body.String(), "internal-account")
			require.Contains(t, response.Header().Get("Cache-Control"), "no-store")
		}
	}
	for _, route := range []string{
		"GET /usage?channel_tag_id=9", "GET /stats?channel_tag_id=0",
		"GET /usage?account_tag_id=9", "GET /stats?account_tag_id=0",
	} {
		require.Equal(t, 403, r.request(service.RoleAdmin, true, route, "").Code)
	}
	require.Equal(t, 400, r.request(service.RoleAdmin, false, "POST /cleanup", `{"channel_tag_id":0,"start_date":"2025-01-01","end_date":"2025-01-01"}`).Code)
	require.Equal(t, 400, r.request(service.RoleAdmin, false, "POST /cleanup", `{"account_tag_id":0,"start_date":"2025-01-01","end_date":"2025-01-01"}`).Code)
	require.Equal(t, 400, r.request(service.RoleAdmin, false, "POST /cleanup?account_tag_id=9", `{"start_date":"2025-01-01","end_date":"2025-01-01"}`).Code)
}

func TestUsageAccountTagFilterAndCache(t *testing.T) {
	repo := &adminUsageRepoCapture{}
	router := newAdminUsageRequestTypeTestRouter(repo)
	for _, value := range []string{"-1", "abc", ""} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", "/admin/usage?account_tag_id="+value, nil))
		require.Equal(t, 400, rec.Code)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/admin/usage?account_tag_id=9&channel_tag_id=0&exact_total=true", nil))
	require.Equal(t, 200, rec.Code)
	require.True(t, repo.listFilters.ExactTotal)
	require.EqualValues(t, 9, *repo.listFilters.AccountTagID)
	require.Equal(t, new(int64), repo.listFilters.ChannelTagID)

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/admin/usage/stats?account_tag_id=0", nil))
	require.Equal(t, 200, rec.Code)
	require.Equal(t, "bypass", rec.Header().Get("X-Usage-Stats-Cache"))
	require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
	require.Equal(t, new(int64), repo.statsFilters.AccountTagID)
	require.Nil(t, repo.statsFilters.ChannelTagID)
	require.Empty(t, adminUsageCacheKey(repo.statsFilters, "key"))
	unfiltered := repo.statsFilters
	unfiltered.AccountTagID = nil
	require.NotEqual(t, usageStatsCacheKey(repo.statsFilters), usageStatsCacheKey(unfiltered))

	breakdown := &userBreakdownRepoCapture{}
	rec = httptest.NewRecorder()
	newUserBreakdownRouter(breakdown).ServeHTTP(rec, httptest.NewRequest("GET", "/admin/dashboard/user-breakdown?account_tag_id=0&channel_tag_id=9", nil))
	require.Equal(t, 200, rec.Code)
	require.Equal(t, new(int64), breakdown.capturedDim.AccountTagID)
	require.EqualValues(t, 9, *breakdown.capturedDim.ChannelTagID)
}

func TestUsageChannelTagFilterAndCache(t *testing.T) {
	r := &usageTagCapture{}
	for _, query := range []string{"channel_tag_id=-1", "channel_tag_id=abc", "channel_tag_id=", "breakdown=accounts", "breakdown=bad", "channel_tag_id=3&account_id=abc"} {
		require.Equal(t, 400, r.request(service.RoleAdmin, false, "GET /tags?"+query, "").Code, query)
	}
	response := r.request(service.RoleAdmin, false, "GET /tags?channel_tag_id=0&breakdown=accounts&user_id=3&model=sample&account_id=4&start_date=2025-03-09&end_date=2025-03-09&timezone=America/New_York", "")
	require.Equal(t, 200, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "internal-account")
	require.True(t, r.accounts)
	require.Equal(t, new(int64), r.filters.ChannelTagID)
	require.EqualValues(t, 3, r.filters.UserID)
	require.EqualValues(t, 4, r.filters.AccountID)
	require.Equal(t, "sample", r.filters.Model)
	require.Equal(t, 23*time.Hour, r.filters.EndTime.Sub(*r.filters.StartTime))
	require.Empty(t, adminUsageCacheKey(r.filters, "key"))
	filtered := usageStatsCacheKey(r.filters)
	r.filters.ChannelTagID = nil
	require.NotEqual(t, filtered, usageStatsCacheKey(r.filters))
	require.NotEmpty(t, adminUsageCacheKey(r.filters, "key"))
}

func TestUsageChannelTagBackfillRequiresConfirmation(t *testing.T) {
	r := &usageTagCapture{}
	const scope = `{"account_ids":[4,3,4],"channel_tag_id":12,"start_date":"2025-03-09","end_date":"2025-03-09","timezone":"America/New_York"`
	call := func(body string) int { return r.request(service.RoleAdmin, false, "POST /history", body).Code }
	for _, suffix := range []string{`}`, `,"preview":null}`, `,"preview":false}`, `,"preview":false,"expected_count":0}`} {
		require.Equal(t, 400, call(scope+suffix))
	}
	const preview = `,"preview":true,"expected_count":2}`
	require.Equal(t, 400, call(strings.ReplaceAll(scope, "2025-03-09", "2999-01-01")+preview))
	require.Equal(t, 400, call(strings.ReplaceAll(scope, "America/New_York", "Invalid")+preview))
	require.Zero(t, r.actor)
	require.Equal(t, 200, call(scope+preview))
	require.EqualValues(t, 77, r.actor)
	require.Nil(t, r.expected)
	require.Equal(t, []int64{3, 4}, r.backfill.AccountIDs)
	require.Equal(t, 23*time.Hour, r.backfill.End.Sub(r.backfill.Start))
	require.Equal(t, 200, call(scope+`,"preview":false,"expected_count":2}`))
	require.EqualValues(t, 2, *r.expected)
}

func TestUsageChannelTagBackfillThroughLocalToday(t *testing.T) {
	for _, zone := range []string{"Asia/Shanghai", "America/Los_Angeles"} {
		t.Run(zone, func(t *testing.T) {
			loc, err := time.LoadLocation(zone)
			require.NoError(t, err)
			now := time.Now().In(loc)
			today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
			tomorrow := today.AddDate(0, 0, 1)
			r := &usageTagCapture{}
			call := func(start, end time.Time, preview bool) int {
				body := fmt.Sprintf(`{"account_ids":[1],"channel_tag_id":12,"start_date":"%s","end_date":"%s","timezone":"%s","preview":%t,"expected_count":2}`,
					start.Format(time.DateOnly), end.Format(time.DateOnly), zone, preview)
				return r.request(service.RoleAdmin, false, "POST /history", body).Code
			}
			for _, preview := range []bool{true, false} {
				require.Equal(t, 200, call(today, today, preview))
				require.Equal(t, today, r.backfill.Start)
				require.Equal(t, tomorrow, r.backfill.End)
				require.Equal(t, 200, call(today.AddDate(0, 0, -1), today, preview))
				require.Equal(t, 400, call(today, tomorrow, preview))
				require.Equal(t, 400, call(today, today.AddDate(0, 0, -1), preview))
			}
		})
	}
}
