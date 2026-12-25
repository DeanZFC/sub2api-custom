package admin

import (
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// GET /api/v1/admin/usage/cache-control
func (h *UsageHandler) CacheControlReport(c *gin.Context) {
	if _, ok := fullUsageAdmin(c, service.ErrCacheControlReportDenied); !ok {
		return
	}
	var q struct {
		StartDate   string `form:"start_date" binding:"required"`
		EndDate     string `form:"end_date" binding:"required"`
		Timezone    string `form:"timezone" binding:"required"`
		ChannelID   *int64 `form:"channel_id"`
		GroupID     *int64 `form:"group_id"`
		UserID      *int64 `form:"user_id"`
		BillingType *int8  `form:"billing_type"`
		Model       string `form:"model"`
		ExactOnly   bool   `form:"exact_only"`
	}
	if err := c.ShouldBindQuery(&q); err != nil {
		response.BadRequest(c, "Invalid cache control report parameters")
		return
	}
	loc, err := time.LoadLocation(q.Timezone)
	if err != nil || q.Timezone == "Local" {
		response.BadRequest(c, "Invalid timezone")
		return
	}
	start, startErr := time.ParseInLocation(time.DateOnly, q.StartDate, loc)
	last, endErr := time.ParseInLocation(time.DateOnly, q.EndDate, loc)
	if startErr != nil || endErr != nil || start.After(last) {
		response.BadRequest(c, "Invalid start_date or end_date")
		return
	}
	report, err := h.usageService.CacheControlReport(c.Request.Context(), service.CacheControlReportFilter{
		Start: start, End: last.AddDate(0, 0, 1),
		ChannelID: q.ChannelID, GroupID: q.GroupID, UserID: q.UserID,
		Model: strings.TrimSpace(q.Model), BillingType: q.BillingType, ExactOnly: q.ExactOnly,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, report)
}
