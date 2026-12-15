//go:build unit

package routes

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type qqImageUsers struct {
	service.UserRepository
	user *service.User
}

func (u qqImageUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	if id != u.user.ID {
		return nil, service.ErrUserNotFound
	}
	return u.user, nil
}

type qqImageUpstream struct {
	service.HTTPUpstream
	paths []string
	png   string
}

func (u *qqImageUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.paths = append(u.paths, req.URL.Path)
	return compositeDispatchResponse("application/json", `{"data":[{"b64_json":"`+u.png+`"}]}`), nil
}

// Exercise both QQ probes through the registered router, scheduler, native
// Images forwarding, usage recording and billing with no API key repository.
func TestQQBotImageGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, platform := range []string{service.PlatformOpenAI, service.PlatformComposite, service.PlatformGrok} {
		t.Run(platform, func(t *testing.T) { testQQBotImageGateway(t, platform) })
	}
}

func testQQBotImageGateway(t *testing.T, platform string) {
	model, target := "gpt-image-1", service.PlatformOpenAI
	if platform == service.PlatformGrok {
		model, target = "grok-imagine-image", service.PlatformGrok
	}
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	bot := qqbot.New(db, nil, false, nil)
	cfg := &config.Config{RunMode: config.RunModeStandard, Gateway: config.GatewayConfig{MaxBodySize: 1 << 20, TextMaxBodySize: 1 << 20}}
	user := &service.User{ID: 7, Status: service.StatusActive, Role: service.RoleAdmin, Balance: 20}
	users := qqImageUsers{user: user}
	price := 0.20
	group := &service.Group{ID: 42, Status: service.StatusActive, Platform: platform, AllowImageGeneration: true,
		ImagePrice1K: &price, RateMultiplier: 0.5, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{model}}}
	keys := service.NewAPIKeyService(nil, users, &compositeDispatchGroupRepo{group: group}, nil, nil, nil, cfg)
	accounts := &compositeDispatchAccountRepo{accounts: []service.Account{{
		ID: 11, Name: "fixture", Platform: target, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, GroupIDs: []int64{group.ID},
		Credentials: map[string]any{"api_key": "fixture", "base_url": "https://fixture.example/v1"},
	}}}
	var img bytes.Buffer
	require.NoError(t, png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 64, 64))))
	upstream := &qqImageUpstream{png: base64.StdEncoding.EncodeToString(img.Bytes())}
	usage, charges := &compatibleImagesUsage{}, &keyTestBilling{}
	billing := service.NewBillingCacheService(nil, users, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	gateway := service.NewOpenAIGatewayService(accounts, usage, charges, users, nil, nil, nil, cfg, nil, nil,
		service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	h := &handler.Handlers{
		QQBot:         handler.NewQQBotHandler(bot),
		OpenAIGateway: handler.NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing, keys, nil, nil, nil, nil, cfg),
		Gateway:       &handler.GatewayHandler{}, AsyncImage: handler.NewAsyncImageHandler(nil, nil),
	}
	public := gin.New()
	resolver := service.NewCompositeRouteResolver(compositeRouteRepoStub{routes: []service.CompositeModelRoute{{
		ID: 1, GroupID: group.ID, PublicModel: model, MatchType: service.CompositeRouteMatchExact,
		TargetPlatform: target, UpstreamModel: model, Endpoint: service.CompositeRouteEndpointImages, Enabled: true,
	}}})
	RegisterGatewayRoutes(public, h, middleware.NewAPIKeyAuthMiddleware(keys, nil, cfg), keys, nil, nil, nil, resolver, cfg)
	c := qqbot.DefaultConfig()
	c.ChatDisabled, c.ImageEnabled = true, true
	c.ImageAIConnection, c.ImageSiteOwnerID, c.ImageSiteGroupID, c.ImageModel = "site", user.ID, group.ID, model
	ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, "parent")
	probe := func(kind string) error {
		raw, err := json.Marshal(c)
		require.NoError(t, err)
		mock.ExpectQuery("SELECT value FROM settings").WithArgs("qq_bot_config").WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
		_, err = bot.Probe(ctx, kind)
		require.NoError(t, mock.ExpectationsWereMet())
		return err
	}
	require.NoError(t, probe("image"))
	require.NoError(t, probe("image_edit"))
	require.Equal(t, []string{handler.EndpointImagesGenerations, handler.EndpointImagesEdits}, upstream.paths)
	require.Len(t, usage.logs, 2)
	require.Len(t, charges.commands, 2)
	require.NotEqual(t, usage.logs[0].RequestID, usage.logs[1].RequestID)
	for i, log := range usage.logs {
		require.Equal(t, service.QQBotImageEndpoint, *log.InboundEndpoint)
		require.Equal(t, user.ID, log.UserID)
		require.Zero(t, log.APIKeyID)
		require.Equal(t, &group.ID, log.GroupID)
		require.Equal(t, log.RequestID, charges.commands[i].RequestID)
		require.Zero(t, charges.commands[i].APIKeyID)
		require.Equal(t, user.ID, charges.commands[i].UserID)
		require.Equal(t, 0.1, charges.commands[i].BalanceCost)
	}

	// The public route remains credentialed and the internal usage label
	// is never registered as an HTTP endpoint.
	for path, status := range map[string]int{
		handler.EndpointImagesGenerations: http.StatusUnauthorized,
		handler.EndpointImagesEdits:       http.StatusUnauthorized,
		service.QQBotImageEndpoint:        http.StatusNotFound,
	} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
		req.Header.Set("User-Agent", "Sub2API-QQBot/1")
		res := httptest.NewRecorder()
		public.ServeHTTP(res, req)
		require.Equal(t, status, res.Code)
	}
	c.ImageModel = "gpt-image-denied"
	require.ErrorContains(t, probe("image"), "HTTP 404")
	require.ErrorContains(t, probe("image_edit"), "HTTP 404")
	c.ImageModel = model
	user.Balance = 0
	require.ErrorContains(t, probe("image"), "HTTP 403")
	user.Balance = 20
	group.AllowImageGeneration = false
	require.ErrorContains(t, probe("image"), "HTTP 403")
	require.Len(t, upstream.paths, 2)
	require.Len(t, charges.commands, 2)
}
