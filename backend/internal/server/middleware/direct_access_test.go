//go:build unit

package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type directCheckerStub struct {
	failAt   int64
	accounts []int64
	revoked  bool
}

func (s *directCheckerStub) Allowed(_ context.Context, userID int64, addr, host string) (bool, error) {
	s.accounts = append(s.accounts, userID)
	if userID == s.failAt {
		return false, errors.New("database unavailable")
	}
	return !s.revoked && host == "fast.example.com" && addr == "1.1.1.1" && (userID == 0 || userID == 7), nil
}

func directGatewayRequest(method, path string) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	req.Host = directInternalHost
	req.RemoteAddr = "127.0.0.1:39817"
	req.Header.Set(directIPHeader, "1.1.1.1")
	req.Header.Set(directHostHeader, "fast.example.com")
	req.Header.Set("X-Real-IP", "1.1.1.1")
	req.Header.Set("X-Forwarded-For", "1.1.1.1")
	req.Header.Set("X-API-Key", "test-key")
	return req
}

func TestDirectAccessIngress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name   string
		edit   func(*http.Request)
		status int
	}{
		{"ordinary", func(r *http.Request) { r.Host = "api.example.com"; r.Header = nil }, 200},
		{"missing address", func(r *http.Request) { r.Header.Del(directIPHeader) }, 403},
		{"missing host", func(r *http.Request) { r.Header.Del(directHostHeader) }, 403},
		{"wrong host", func(r *http.Request) { r.Header.Set(directHostHeader, "alt.example.com") }, 403},
		{"ordinary host with direct headers", func(r *http.Request) { r.Host = "api.example.com" }, 403},
		{"untrusted peer", func(r *http.Request) { r.RemoteAddr = "192.168.1.23:1234" }, 403},
		{"ambiguous peer", func(r *http.Request) { r.Header.Add(directIPHeader, "8.8.8.8") }, 403},
		{"unknown address", func(r *http.Request) { r.Header.Set(directIPHeader, "8.8.8.8") }, 403},
		{"panel", func(r *http.Request) { r.URL.Path = "/api/v1/user/direct-access" }, 404},
		{"usage", func(r *http.Request) { r.URL.Path = "/v1/usage" }, 404},
		{"frontend", func(r *http.Request) { r.URL.Path = "/admin" }, 404},
		{"compact", func(r *http.Request) { r.Method = "POST"; r.URL.Path = "/v1/responses/compact" }, 200},
		{"unknown action", func(r *http.Request) { r.Method = "POST"; r.URL.Path = "/v1/responses/other" }, 404},
		{"gemini", func(r *http.Request) { r.Method = "POST"; r.URL.Path = "/v1beta/models/gemini:streamGenerateContent" }, 200},
		{"gemini unsupported", func(r *http.Request) { r.Method = "POST"; r.URL.Path = "/v1beta/models/gemini:unsupported" }, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &directCheckerStub{failAt: -1}
			r := gin.New()
			r.Use(DirectAccessIngress(s, "127.0.0.1"))
			ok := func(c *gin.Context) { c.Status(200) }
			for _, path := range []string{"/v1/models", "/v1/usage", "/api/v1/user/direct-access", "/admin"} {
				r.GET(path, ok)
			}
			r.POST("/v1/responses/*subpath", ok)
			r.POST("/v1beta/models/*modelAction", ok)
			req := directGatewayRequest("GET", "/v1/models")
			tc.edit(req)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, tc.status, w.Code)
			if tc.name == "ordinary" || tc.status == 404 {
				require.Empty(t, s.accounts)
			}
		})
	}
}

func TestDirectAccessGatewayAuthorization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, path := range []string{"/v1/models", "/v1beta/models"} {
		for _, tc := range []struct {
			name   string
			owner  int64
			keyIP  string
			failAt int64
			code   int
		}{
			{"granted", 7, "1.1.1.1", -1, 200},
			{"other account", 9, "1.1.1.1", -1, 403},
			{"key ACL", 7, "8.8.8.8", -1, 403},
			{"ingress unavailable", 7, "1.1.1.1", 0, 503},
			{"owner lookup unavailable", 7, "1.1.1.1", 7, 503},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				checker := &directCheckerStub{failAt: tc.failAt}
				cfg := &config.Config{RunMode: config.RunModeSimple}
				cfg.SetTrustForwardedIPForAPIKeyACL(true)
				user := &service.User{ID: tc.owner, Role: service.RoleUser, Status: service.StatusActive, Balance: 1}
				acl := []string{tc.keyIP}
				key := &service.APIKey{ID: 72, UserID: tc.owner, User: user, Status: service.StatusActive, Key: "test-key", IPWhitelist: acl, CompiledIPWhitelist: ip.CompileIPRules(acl)}
				keys := service.NewAPIKeyService(&stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) {
					k := *key
					return &k, nil
				}}, nil, nil, nil, nil, nil, cfg)
				r := gin.New()
				r.Use(DirectAccessIngress(checker, "127.0.0.1"), SessionBindingContext(cfg))
				auth := gin.HandlerFunc(NewAPIKeyAuthMiddleware(keys, nil, cfg))
				if path == "/v1beta/models" {
					auth = APIKeyAuthGoogle(keys, cfg)
				}
				r.GET(path, auth, func(c *gin.Context) {
					require.Equal(t, "1.1.1.1", SecurityClientIP(c))
					require.Equal(t, "1.1.1.1", ip.GetTrustedClientIP(c))
					require.Equal(t, "fast.example.com", c.Request.Host)
					require.Empty(t, c.GetHeader(directIPHeader))
					// A WebSocket turn reuses the Gin context and rechecks the database.
					checker.revoked = true
					denied := ValidateAPIKeyAccess(c, key, cfg)
					require.NotNil(t, denied)
					require.Equal(t, 403, denied.Status)
					c.Status(200)
				})
				req := directGatewayRequest("GET", path)
				req.Header.Set("CF-Connecting-IP", "8.8.8.8")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				require.Equal(t, tc.code, w.Code, w.Body.String())
				if tc.code == 200 {
					require.Equal(t, []int64{0, 7, 7}, checker.accounts)
				}
			})
		}
	}
}
