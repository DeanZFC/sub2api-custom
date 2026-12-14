package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGroupHandlerListPlatforms(t *testing.T) {
	counts := []service.GroupPlatformCount{{Platform: "composite", Count: 2}, {Platform: "openai", Count: 1001}}
	for _, tt := range []struct {
		name   string
		mode   string
		counts []service.GroupPlatformCount
		err    error
		want   []service.GroupPlatformCount
	}{
		{"global counts", config.RunModeStandard, counts, nil, counts},
		{"simple mode", config.RunModeSimple, counts, nil, counts[1:]},
		{"empty", config.RunModeStandard, nil, nil, []service.GroupPlatformCount{}},
		{"failed", config.RunModeStandard, nil, errors.New("database offline"), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			svc := newStubAdminService()
			svc.groupPlatformCounts, svc.groupPlatformCountsErr = tt.counts, tt.err
			h := NewGroupHandlerWithConfig(svc, nil, nil, &config.Config{RunMode: tt.mode})
			r := gin.New()
			r.GET("/api/v1/admin/groups/platforms", h.ListPlatforms)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/groups/platforms?page=2&platform=openai&status=active&search=missing", nil))
			if tt.err != nil {
				require.Equal(t, http.StatusInternalServerError, w.Code)
				return
			}
			require.Equal(t, http.StatusOK, w.Code)
			var body struct {
				Data []service.GroupPlatformCount `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			require.Equal(t, tt.want, body.Data)
		})
	}
}
