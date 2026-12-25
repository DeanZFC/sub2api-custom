//go:build unit

package routes

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type directRouteStub struct {
	service.DirectAccessRepository
	actor, request int64
	action, note   string
}

func (s *directRouteStub) State(_ context.Context, userID int64) (*service.DirectAccessState, error) {
	s.actor = userID
	return &service.DirectAccessState{Config: service.DirectAccessConfig{Enabled: true, Endpoint: "https://private.example.com", MaxIPs: 5}}, nil
}

func (s *directRouteStub) Submit(_ context.Context, actor int64, _ []string, reason string) error {
	s.actor, s.action, s.note = actor, "submit", reason
	return nil
}

func (s *directRouteStub) Decide(_ context.Context, id, actor int64, action, note string) error {
	s.request, s.actor, s.action, s.note = id, actor, action, note
	return nil
}

func TestDirectAccessRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &directRouteStub{}
	handlers := &handler.Handlers{Admin: &handler.AdminHandlers{}, DirectAccess: handler.NewDirectAccessHandler(service.NewDirectAccessService(store))}
	r := gin.New()
	v1 := r.Group("/api/v1")
	role := service.RoleUser
	verified := false
	auth := func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Next()
	}
	step := func(c *gin.Context) {
		if !verified {
			c.AbortWithStatus(403)
			return
		}
		c.Next()
	}
	audit := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
	RegisterUserRoutes(v1, handlers, auth, audit, nil, nil)
	RegisterAdminRoutes(v1, handlers, auth, audit, step, nil, nil)
	call := func(method, path, body string, code int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body)))
		require.Equal(t, code, w.Code, w.Body.String())
		return w
	}
	w := call("GET", "user/direct-access", "", 200)
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	require.NotContains(t, w.Body.String(), "private.example.com")
	call("POST", "user/direct-access", `{"user_id":42,"ips":["1.1.1.1"],"reason":"job"}`, 200)
	require.Equal(t, int64(7), store.actor)
	require.Equal(t, "submit", store.action)
	call("POST", "user/direct-access/13/withdraw", "", 200)
	require.Equal(t, int64(13), store.request)
	require.Equal(t, "withdraw", store.action)
	call("POST", "user/direct-access/0/withdraw", "", 400)
	call("GET", "admin/direct-access/config", "", 403)
	verified = true
	call("POST", "admin/direct-access/13/approve", "", 403)
	role = service.RoleAdmin
	verified = false
	for _, action := range []string{"approve", "reject", "revoke"} {
		call("POST", "admin/direct-access/13/"+action, "", 403)
	}
	call("PUT", "admin/direct-access/config", "", 403)
	verified = true
	call("POST", "admin/direct-access/13/approve", "", 200)
	require.Equal(t, "approve", store.action)
	call("POST", "admin/direct-access/13/reject", `{"note":" "}`, 400)
	call("POST", "admin/direct-access/13/revoke", `{"note":"inactive","actor_id":77}`, 200)
	require.Equal(t, "inactive", store.note)
	require.Equal(t, int64(7), store.actor)
}
