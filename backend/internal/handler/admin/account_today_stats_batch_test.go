//go:build unit

package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type todayStatsHandlerRepo struct {
	service.UsageLogRepository
	calls int
}

func (r *todayStatsHandlerRepo) GetAccountWindowStatsBatch(_ context.Context, ids []int64, _ time.Time) (map[int64]*usagestats.AccountStats, error) {
	r.calls++
	if r.calls == 1 {
		return nil, errors.New("statistics unavailable")
	}
	return map[int64]*usagestats.AccountStats{ids[0]: {}}, nil
}

func TestTodayStatsBatchSnapshotsOnlySuccessfulReads(t *testing.T) {
	gin.SetMode(gin.TestMode)
	original := accountTodayStatsBatchCache
	accountTodayStatsBatchCache = newSnapshotCache(30 * time.Second)
	t.Cleanup(func() { accountTodayStatsBatchCache = original })
	repo := &todayStatsHandlerRepo{}
	h := &AccountHandler{accountUsageService: service.NewAccountUsageService(nil, repo, nil, nil, nil, nil, nil, nil, nil, nil, nil)}
	r := gin.New()
	r.POST("/stats", h.GetBatchTodayStats)
	fetch := func(etag string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/stats", strings.NewReader(`{"account_ids":[4,4]}`))
		req.Header.Set("If-None-Match", etag)
		r.ServeHTTP(w, req)
		return w
	}

	yesterday := timezone.Today().AddDate(0, 0, -1)
	cacheKey := yesterday.Format(time.DateOnly) + ":" + buildAccountTodayStatsBatchCacheKey([]int64{4})
	expired := accountTodayStatsBatchCache.Set(cacheKey, gin.H{"stats": "yesterday"})
	failed := fetch(expired.ETag)
	require.GreaterOrEqual(t, failed.Code, 500)
	require.Empty(t, failed.Header().Get("ETag"))
	success := fetch("")
	require.Equal(t, 200, success.Code)
	require.Equal(t, "miss", success.Header().Get("X-Snapshot-Cache"))
	require.Contains(t, success.Body.String(), `"requests":0`)
	require.Contains(t, success.Body.String(), `"updated_at":`)
	require.Contains(t, success.Body.String(), timezone.Today().AddDate(0, 0, 1).Format(time.RFC3339))
	etag := success.Header().Get("ETag")
	require.NotEmpty(t, etag)
	require.Equal(t, 304, fetch(etag).Code)
	require.Equal(t, "hit", fetch("").Header().Get("X-Snapshot-Cache"))
	require.Equal(t, 2, repo.calls)
}

func TestTodayStatsSnapshotLimit(t *testing.T) {
	c := newSnapshotCache(time.Minute)
	c.setBounded("one", 1, 2)
	c.setBounded("two", 2, 2)
	c.setBounded("three", 3, 2)
	require.Len(t, c.items, 2)
	require.Contains(t, c.items, "three")
}
