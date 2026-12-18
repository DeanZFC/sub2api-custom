package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type diagnosticPairStub struct {
	service.UsageLogRepository
	current, previous *service.UsageLog
	calls             int
}

func (s *diagnosticPairStub) GetCacheDiagnosticPair(_ context.Context, id int64) (*service.UsageLog, *service.UsageLog, error) {
	s.calls++
	if s.current == nil || id != s.current.ID {
		return nil, nil, service.ErrUsageLogNotFound
	}
	return s.current, s.previous, nil
}

func (s *diagnosticPairStub) get(id, role string, restricted bool) *httptest.ResponseRecorder {
	h := NewUsageHandler(service.NewUsageService(s, nil, nil, nil), nil, nil, nil)
	engine := gin.New()
	engine.GET("/usage/:id/cache-diagnostics", func(c *gin.Context) {
		if role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 50})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
		if restricted {
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{}))
		}
		h.CacheDiagnostics(c)
	})
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/usage/"+id+"/cache-diagnostics", nil))
	return rec
}

func TestUsageCacheDiagnosticsPermissions(t *testing.T) {
	repo := &diagnosticPairStub{}
	for _, tc := range []struct {
		id, role string
		scoped   bool
		status   int
	}{
		{"42", "", false, 401},
		{"42", service.RoleUser, false, 403},
		{"42", service.RoleAdmin, true, 403},
		{"x", service.RoleAdmin, false, 400},
		{"-1", service.RoleAdmin, false, 400},
		{"0", service.RoleAdmin, false, 400},
	} {
		rec := repo.get(tc.id, tc.role, tc.scoped)
		require.Equal(t, tc.status, rec.Code)
		require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
	}
	svc := service.NewUsageService(repo, nil, nil, nil)
	ctx := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{})
	_, _, err := svc.GetCacheDiagnosticPair(ctx, 42)
	require.ErrorIs(t, err, service.ErrCacheDiagnosticsDenied)
	require.Zero(t, repo.calls)
	require.Equal(t, 404, repo.get("42", service.RoleAdmin, false).Code)
}

func TestUsageCacheDiagnosticsResponse(t *testing.T) {
	sid, up, ua := "private-session", "upstream-id", "private-user-agent"
	row := &service.UsageLog{ID: 42, UserID: 3, APIKeyID: 5, AccountID: 7, SessionID: &sid, UserAgent: &ua, UpstreamRequestID: &up, Model: "mapped", RequestedModel: "requested", InputTokens: 1000, NativeCompactionV2: true, CacheDiagnostics: &service.CacheDiagnostics{Version: 1, PrefixHash: "abcdef", CacheUsageReported: true, CacheReadKnown: true}}
	repo := &diagnosticPairStub{current: row, previous: &service.UsageLog{ID: 40, UserID: 3, APIKeyID: 5, AccountID: 7, SessionID: &sid, Model: "requested"}}
	rec := repo.get("42", service.RoleAdmin, false)
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
	require.NotContains(t, rec.Body.String(), sid)
	require.NotContains(t, rec.Body.String(), ua)
	require.NotContains(t, rec.Body.String(), "api_key_id")
	var result struct {
		Data struct {
			Scope             string `json:"comparison_scope"`
			Current, Previous map[string]any
		}
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Equal(t, "session", result.Data.Scope)
	require.Equal(t, "requested", result.Data.Current["model"])
	require.Equal(t, "mapped", result.Data.Current["upstream_model"])
	require.Equal(t, up, result.Data.Current["upstream_request_id"])
	require.Equal(t, true, result.Data.Current["native_compaction_v2"])
	require.Equal(t, float64(0), result.Data.Current["cache_read_tokens"])
	require.Equal(t, true, result.Data.Current["diagnostics"].(map[string]any)["cache_read_known"])
	require.Equal(t, float64(40), result.Data.Previous["id"])
	require.Contains(t, result.Data.Previous, "diagnostics")
	require.Nil(t, result.Data.Previous["diagnostics"])
	row.SessionID = nil
	repo.previous = nil
	rec = repo.get("42", service.RoleAdmin, false)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Equal(t, "api_key", result.Data.Scope)
	require.Nil(t, result.Data.Previous)
	row.APIKeyID = 0
	require.Equal(t, 404, repo.get("42", service.RoleAdmin, false).Code)
}
