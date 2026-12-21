package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type channelTagAdminStub struct {
	*stubAdminService
	service.AccountChannelTagManager
	assignment    service.AccountChannelTagAssignment
	deleteID      int64
	expectedCount int64
	deleteErr     error
}

func (s *channelTagAdminStub) ListAccountChannelTags(_ context.Context, includeDeleted bool) ([]service.AccountChannelTag, error) {
	tags := []service.AccountChannelTag{{ID: 1}}
	if includeDeleted {
		tags = append(tags, service.AccountChannelTag{ID: 7, Deleted: true})
	}
	return tags, nil
}

func (s *channelTagAdminStub) DeleteAccountChannelTag(_ context.Context, id, expectedCount int64) error {
	s.deleteID, s.expectedCount = id, expectedCount
	return s.deleteErr
}

func (s *channelTagAdminStub) AssignAccountChannelTag(_ context.Context, req service.AccountChannelTagAssignment) (*service.AccountChannelTagAssignmentResult, error) {
	s.assignment = req
	return &service.AccountChannelTagAssignmentResult{Matched: 1, Changed: 1}, nil
}

func (s *channelTagAdminStub) GetAccountsByIDs(_ context.Context, ids []int64) ([]*service.Account, error) {
	var out []*service.Account
	for _, id := range ids {
		for i := range s.accounts {
			if s.accounts[i].ID == id {
				out = append(out, &s.accounts[i])
			}
		}
	}
	return out, nil
}

func TestAccountChannelTagSelectedExport(t *testing.T) {
	api := &channelTagAdminStub{stubAdminService: newStubAdminService()}
	h := &AccountHandler{adminService: api}
	tag := int64(7)
	api.accounts = []service.Account{{ID: 1}, {ID: 2, ChannelTagID: &tag}}
	ids := []int64{1, 2}
	for _, tc := range []struct{ filter, account int64 }{{0, 1}, {tag, 2}} {
		ctx := service.WithAccountChannelTagFilter(context.Background(), tc.filter)
		accounts, err := h.resolveExportAccounts(ctx, ids, nil)
		require.NoError(t, err)
		require.Len(t, accounts, 1)
		require.Equal(t, tc.account, accounts[0].ID)
		restricted := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{})
		_, err = h.resolveExportAccounts(restricted, ids, nil)
		require.ErrorIs(t, err, service.ErrChannelTagDenied)
	}
}

func TestAccountChannelTagAccountEnvelope(t *testing.T) {
	router, svc := setupAccountListRouter()
	h := &AccountHandler{adminService: svc}
	router.GET("/api/v1/admin/accounts/:id", h.GetByID)
	router.PUT("/api/v1/admin/accounts/:id", h.Update)
	tagID := int64(73)
	svc.accounts = []service.Account{{ID: 501, ChannelTagID: &tagID}, {ID: 502}}
	svc.getAccountResult = &svc.accounts[0]
	for _, path := range []string{"", "?lite=1", "/501"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/accounts"+path, nil))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Body.String(), `"channel_tag_id":73`)
		if path != "/501" {
			require.Contains(t, rec.Body.String(), `"channel_tag_id":0`)
		}
	}
	for _, body := range []string{`{"channel_tag_id":0}`, `{}`} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/accounts/501", strings.NewReader(body)))
		require.Equal(t, http.StatusOK, rec.Code)
		if body == "{}" {
			require.Nil(t, svc.lastUpdateAccountInput.ChannelTagID)
		} else {
			require.Equal(t, new(int64), svc.lastUpdateAccountInput.ChannelTagID)
		}
	}
	restricted := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{})
	raw, err := json.Marshal(h.buildAccountResponseWithRuntime(restricted, svc.getAccountResult))
	require.NoError(t, err)
	require.NotContains(t, string(raw), "channel_tag")
	for _, path := range []string{"?channel_tag_id=-1", "?channel_tag_id=abc"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/accounts"+path, nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	}
}

func TestAccountChannelTagAssignmentRequiresExplicitTargetAndMode(t *testing.T) {
	api := &channelTagAdminStub{stubAdminService: newStubAdminService()}
	h := &AccountHandler{adminService: api}
	router := gin.New()
	router.POST("/assign", h.AssignChannelTag)
	router.GET("/tags", h.ListChannelTags)
	router.POST("/tags", h.SaveChannelTag)
	router.DELETE("/tags/:id", h.DeleteChannelTag)
	for _, body := range []string{`{"account_ids":[1],"preview":false}`, `{"account_ids":[1],"channel_tag_id":0}`, `{"account_ids":[-1],"channel_tag_id":0,"preview":false}`} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/assign", strings.NewReader(body)))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/assign", strings.NewReader(`{"account_ids":[1],"channel_tag_id":0,"preview":false}`)))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, int64(0), *api.assignment.ChannelTagID)
	require.False(t, *api.assignment.Preview)
	restricted := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{})
	for _, route := range []string{"GET /tags", "GET /tags?include_deleted=true", "POST /tags", "POST /assign", "DELETE /tags/7"} {
		method, path, _ := strings.Cut(route, " ")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, nil).WithContext(restricted))
		require.Equal(t, http.StatusForbidden, rec.Code)
	}
}

func TestAccountChannelTagListDeletedOptIn(t *testing.T) {
	h := &AccountHandler{adminService: &channelTagAdminStub{stubAdminService: newStubAdminService()}}
	router := gin.New()
	router.GET("/tags", h.ListChannelTags)
	for _, query := range []string{"", "?include_deleted=false", "?include_deleted=true"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tags"+query, nil))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Body.String(), `"id":1`)
		if query == "?include_deleted=true" {
			require.Contains(t, rec.Body.String(), `"id":7`)
			require.Contains(t, rec.Body.String(), `"deleted":true`)
		} else {
			require.NotContains(t, rec.Body.String(), `"id":7`)
		}
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tags?include_deleted=bad", nil))
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestAccountChannelTagDelete(t *testing.T) {
	api := &channelTagAdminStub{stubAdminService: newStubAdminService()}
	h := &AccountHandler{adminService: api}
	router := gin.New()
	router.DELETE("/tags/:id", h.DeleteChannelTag)
	call := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/tags/"+path, nil))
		return rec
	}
	for _, path := range []string{"0", "-1", "bad", "7?expected_count=-1", "7?expected_count=bad", "7?expected_count="} {
		require.Equal(t, http.StatusBadRequest, call(path).Code, path)
	}
	require.Zero(t, api.deleteID)
	require.Zero(t, api.expectedCount)
	require.Equal(t, http.StatusOK, call("7?expected_count=3").Code)
	require.Equal(t, int64(7), api.deleteID)
	require.Equal(t, int64(3), api.expectedCount)
	require.Equal(t, http.StatusOK, call("8").Code)
	require.Equal(t, int64(8), api.deleteID)
	require.Zero(t, api.expectedCount)
	api.deleteErr = service.ErrChannelTagBindingsChanged
	rec := call("9?expected_count=1")
	require.Equal(t, http.StatusConflict, rec.Code)
	require.Contains(t, rec.Body.String(), "CHANNEL_TAG_BINDINGS_CHANGED")
	api.deleteErr = service.ErrChannelTagNotFound
	require.Equal(t, http.StatusNotFound, call("9").Code)
}
