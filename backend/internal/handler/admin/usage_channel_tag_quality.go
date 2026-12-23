package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// GET /api/v1/admin/usage/channel-tag-quality
func (h *UsageHandler) ChannelTagQuality(c *gin.Context) {
	if _, ok := usageTagActor(c); !ok {
		return
	}
	query := service.ChannelTagQualityQuery{
		StartDate: c.Query("start_date"), EndDate: c.Query("end_date"), Timezone: c.Query("timezone"),
		Model: c.Query("model"), Breakdown: c.Query("breakdown"),
	}
	if raw, ok := c.GetQuery("channel_tag_id"); ok {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			response.BadRequest(c, "Invalid channel_tag_id")
			return
		}
		query.ChannelTagID = &id
	}
	report, err := h.usageService.ChannelTagQuality(c.Request.Context(), query)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, report)
}
