package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type tagRateWriter struct {
	service.UserTagRepository
	rate  *float64
	calls int
}

func (s *tagRateWriter) SetRate(_ context.Context, _, _ int64, rate *float64) error {
	s.rate = rate
	s.calls++
	return nil
}

func TestUserTagRateValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &tagRateWriter{}
	r := gin.New()
	h := NewUserTagHandler(store)
	r.PUT("/tags/:id/groups/:group", h.Rate)
	r.DELETE("/tags/:id/groups/:group", h.Rate)
	for _, value := range []string{"{}", "null", `{"rate":null}`, `{"rate":0}`, `{"rate":-1}`, `{"rate":0.00001}`, `{"rate":0.00000000001}`, `{"rate":1000000}`} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("PUT", "/tags/1/groups/2", strings.NewReader(value)))
		require.Equal(t, 400, w.Code, value)
	}
	require.Zero(t, store.calls)
	for _, rate := range []string{"0.0001", "0.1234", "999999.9999"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("PUT", "/tags/1/groups/2", strings.NewReader(`{"rate":`+rate+`}`)))
		require.Equal(t, 200, w.Code, rate)
		require.NotNil(t, store.rate)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("DELETE", "/tags/1/groups/2", nil))
	require.Equal(t, 200, w.Code)
	require.Nil(t, store.rate)
	require.Equal(t, 4, store.calls)
}

func TestUserTagMemberFilterRespectsAdminAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &listUsersFilterStub{AdminService: newStubAdminService()}
	h := NewUserHandler(stub, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if c.GetHeader("X-Restricted") == "yes" {
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: []string{"users.read"}}}))
		}
	})
	r.GET("/users", h.List)
	for _, tc := range []struct {
		tag        string
		restricted bool
		status     int
	}{
		{"1", true, 403}, {"abc", false, 400}, {"0", false, 400}, {"10", false, 200},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/users?tag_id="+tc.tag, nil)
		if tc.restricted {
			req.Header.Set("X-Restricted", "yes")
		}
		r.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code)
	}
	require.EqualValues(t, 10, stub.captured.TagID)
}
