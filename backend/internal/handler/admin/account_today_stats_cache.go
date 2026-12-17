package admin

import (
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

var accountTodayStatsBatchCache = newSnapshotCache(30 * time.Second)

// Use the site's next midnight, even when the browser is in another zone or
// the day is shorter or longer than 24 hours.
func accountTodayStatsPayload(asOf time.Time, stats map[int64]*service.WindowStats) gin.H {
	return gin.H{
		"stats":      stats,
		"updated_at": asOf,
		"day_end":    timezone.StartOfDay(asOf).AddDate(0, 0, 1),
	}
}

func buildAccountTodayStatsBatchCacheKey(accountIDs []int64) string {
	if len(accountIDs) == 0 {
		return "accounts_today_stats_empty"
	}
	var b strings.Builder
	b.Grow(len(accountIDs) * 6)
	_, _ = b.WriteString("accounts_today_stats:")
	for i, id := range accountIDs {
		if i > 0 {
			_ = b.WriteByte(',')
		}
		_, _ = b.WriteString(strconv.FormatInt(id, 10))
	}
	return b.String()
}
