//go:build unit

package routes

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type channelTagAuthUsers struct{ service.UserRepository }

func (channelTagAuthUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	role := service.RoleUser
	if id == 1 {
		role = service.RoleAdmin
	}
	return &service.User{ID: id, Role: role, Status: service.StatusActive}, nil
}

func (channelTagAuthUsers) GetUserAvatar(context.Context, int64) (*service.UserAvatar, error) {
	return nil, nil
}

type channelTagAuthUsage struct {
	service.UsageLogRepository
	service.UsageChannelTagRepository
}

func (channelTagAuthUsage) GetChannelTagUsage(context.Context, usagestats.UsageLogFilters, bool) ([]service.ChannelTagUsage, error) {
	return []service.ChannelTagUsage{{ChannelTagID: 173, Requests: 3}}, nil
}

func (channelTagAuthUsage) GetChannelTagQuality(context.Context, service.ChannelTagQualityFilter) (*service.ChannelTagQualityReport, error) {
	return &service.ChannelTagQualityReport{Items: []service.ChannelTagQualityRow{{ChannelTagID: 173, Graded: 3}}}, nil
}

func TestChannelTagRoutesRequireAdminJWT(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{JWT: config.JWTConfig{Secret: "channel-tag-route-test", ExpireHour: 1}}
	auth := service.NewAuthService(nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	users := channelTagAuthUsers{}
	tokenFor := func(id int64) string {
		u, err := users.GetByID(context.Background(), id)
		require.NoError(t, err)
		token, err := auth.GenerateToken(context.Background(), u)
		require.NoError(t, err)
		return "Bearer " + token
	}
	h := &handler.Handlers{Admin: &handler.AdminHandlers{
		Account: &adminhandler.AccountHandler{},
		Usage:   adminhandler.NewUsageHandler(service.NewUsageService(channelTagAuthUsage{}, nil, nil, nil), nil, nil, nil),
	}}
	router := gin.New()
	guard := middleware.NewAdminAuthMiddleware(auth, service.NewUserService(users, nil, nil, nil), nil, nil)
	pass := func(c *gin.Context) { c.Next() }
	RegisterAdminRoutes(router.Group("/api/v1"), h, guard, pass, pass, nil, nil)
	call := func(route, token string) *httptest.ResponseRecorder {
		method, path, _ := strings.Cut(route, " ")
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/admin"+path, nil)
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		router.ServeHTTP(rec, req)
		return rec
	}
	user := tokenFor(2)
	const quality = "GET /usage/channel-tag-quality?start_date=2026-01-01&end_date=2026-02-01&timezone=UTC"
	for _, route := range []string{
		quality, quality + "&channel_tag_id=0&breakdown=accounts",
		"GET /channel-tags", "POST /channel-tags", "PUT /channel-tags/1", "DELETE /channel-tags/1", "POST /channel-tags/assign",
		"GET /usage/channel-tags", "GET /usage/channel-tags?channel_tag_id=0&breakdown=accounts",
		"GET /usage/channel-tag-backfills", "POST /usage/channel-tag-backfills", "POST /usage/channel-tag-backfills/1/revoke",
		"GET /usage?channel_tag_id=173", "GET /usage/stats?channel_tag_id=173", "GET /dashboard/user-breakdown?channel_tag_id=173",
	} {
		require.Equal(t, 401, call(route, "").Code, route)
		denied := call(route, user)
		require.Equal(t, 403, denied.Code, route)
		require.NotContains(t, denied.Body.String(), "channel_tag")
	}
	allowed := call("GET /usage/channel-tags", tokenFor(1))
	require.Equal(t, 200, allowed.Code, allowed.Body.String())
	require.Contains(t, allowed.Body.String(), `"channel_tag_id":173`)
	allowed = call(quality, tokenFor(1))
	require.Equal(t, 200, allowed.Code, allowed.Body.String())
	require.Contains(t, allowed.Body.String(), `"graded":3`)
	require.Equal(t, "private, no-store", allowed.Header().Get("Cache-Control"))
}
