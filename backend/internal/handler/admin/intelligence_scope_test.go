package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type nativeIntelligenceGroupService struct {
	*stubAdminService
	group service.Group
}

func (s *nativeIntelligenceGroupService) GetGroup(context.Context, int64) (*service.Group, error) {
	return &s.group, nil
}

func (s *nativeIntelligenceGroupService) ListAccountsForSchedulerScoreFilter(_ context.Context, platform, _, _, _ string, groupID int64, _ string) ([]service.Account, error) {
	if platform != "" || groupID != s.group.ID {
		return nil, nil
	}
	return s.accounts, nil
}

func TestIntelligenceGroupCandidatesAndPreviewUseSavedPlatform(t *testing.T) {
	admin := &nativeIntelligenceGroupService{stubAdminService: newStubAdminService(), group: service.Group{
		ID: 7, Platform: service.PlatformGemini, Status: service.StatusActive,
		ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"custom-text", "custom-image"}},
	}}
	admin.accounts = []service.Account{{
		ID: 9, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true,
		Groups: []*service.Group{&admin.group},
		Credentials: map[string]any{"model_mapping": map[string]any{
			"custom-*": "gemini-2.5-flash", "custom-image": "gemini-3-pro-image", "hidden": "gemini-2.5-pro",
		}},
	}}
	handler := NewGroupHandler(admin, nil, nil)
	router := gin.New()
	router.GET("/groups/:id/models", handler.GetGroupModelAllowlistCandidates)
	router.POST("/scope", handler.IntelligenceScope)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	rec := get("/groups/7/models?platform=openai&intelligence=true")
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"code":0,"message":"success","data":{"models":["custom-text"]}}`, rec.Body.String())
	req := httptest.NewRequest(http.MethodPost, "/scope", strings.NewReader(`{"group_ids":[7],"model_ids":["custom-text"]}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"targets":1,"account_ids":[9],"group_counts":{"7":1},"reasoning_efforts":[]}`, rec.Body.String())
	admin.accounts = nil
	req = httptest.NewRequest(http.MethodPost, "/scope", strings.NewReader(`{"group_ids":[7],"model_ids":["custom-text"]}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"targets":0,"account_ids":[],"group_counts":{"7":0},"reasoning_efforts":[]}`, rec.Body.String())
	require.Equal(t, http.StatusBadRequest, get("/groups/0/models?intelligence=true").Code)
	admin.group.Platform = service.PlatformTypeSafe
	require.Equal(t, http.StatusBadRequest, get("/groups/7/models?intelligence=true").Code)
	require.Contains(t, get("/groups/0/models?platform=openai").Body.String(), "gpt-5.5")
}

func TestIntelligenceScopeCountsTextTargetsAcrossGroups(t *testing.T) {
	admin := newStubAdminService()
	account := func(id int64, credentials map[string]any) service.Account {
		return service.Account{ID: id, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
			Status: service.StatusActive, Schedulable: true, Credentials: credentials}
	}
	admin.accountSchedulerScoreFilterAccounts = []service.Account{
		account(1, map[string]any{"model_mapping": map[string]any{"gpt-image-2": "gpt-image-2"}}),
		account(2, map[string]any{"openai_capabilities": []any{"embeddings"}}),
		account(3, map[string]any{"model_mapping": map[string]any{"text-a": "gpt-image-2", "text-b": "text-b"}}),
		account(4, nil),
	}
	admin.accountSchedulerScoreFilterAccounts[2].SetUpstreamModelMetadataSnapshot(service.UpstreamModelMetadataSnapshot{
		Models: map[string]service.UpstreamModelMetadata{"text-b": {SupportedReasoningLevels: []string{"medium", "high"}}},
	})
	router := gin.New()
	router.POST("/scope", NewGroupHandler(admin, nil, nil).IntelligenceScope)
	req := httptest.NewRequest(http.MethodPost, "/scope", strings.NewReader(`{"group_ids":[1,2],"model_ids":["text-a","text-b"]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"targets":3,"account_ids":[3,4],"group_counts":{"1":2,"2":2},"reasoning_efforts":["medium","high"]}`, rec.Body.String())
}
