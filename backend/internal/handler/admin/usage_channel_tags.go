package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Tag distribution, including supplier/account relationships, is intentionally
// absent from the shared usage stats and the scoped admin key allowlist.
func usageTagActor(c *gin.Context) (int64, bool) {
	return fullUsageAdmin(c, service.ErrChannelTagDenied)
}

func fullUsageAdmin(c *gin.Context, denied error) (int64, bool) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Unauthorized")
		return 0, false
	}
	role, _ := middleware.GetUserRoleFromContext(c)
	if role != service.RoleAdmin || adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.ErrorFrom(c, denied)
		return 0, false
	}
	return subject.UserID, true
}

func (h *UsageHandler) ChannelTagDistribution(c *gin.Context) {
	if _, ok := usageTagActor(c); !ok {
		return
	}
	filters, ok := parseUsageStatsFilters(c)
	if !ok {
		return
	}
	items, err := h.usageService.ChannelTagDistribution(c.Request.Context(), filters, c.Query("breakdown"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

func (h *UsageHandler) BackfillChannelTags(c *gin.Context) {
	actor, ok := usageTagActor(c)
	if !ok {
		return
	}
	var req struct {
		AccountIDs    []int64 `json:"account_ids" binding:"required,min=1,dive,gt=0"`
		ChannelTagID  int64   `json:"channel_tag_id" binding:"gt=0"`
		StartDate     string  `json:"start_date" binding:"required"`
		EndDate       string  `json:"end_date" binding:"required"`
		Timezone      string  `json:"timezone" binding:"required"`
		Preview       *bool   `json:"preview" binding:"required"`
		ExpectedCount *int64  `json:"expected_count"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Preview == nil || (!*req.Preview && req.ExpectedCount == nil) {
		response.BadRequest(c, "Invalid channel tag backfill request")
		return
	}
	if *req.Preview {
		req.ExpectedCount = nil
	}
	result, err := h.usageService.BackfillChannelTags(c.Request.Context(), service.UsageTagBackfill{
		AccountIDs: req.AccountIDs, ChannelTagID: req.ChannelTagID, StartDate: req.StartDate, EndDate: req.EndDate, Timezone: req.Timezone,
	}, actor, req.ExpectedCount)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *UsageHandler) ListChannelTagBackfills(c *gin.Context) {
	if _, ok := usageTagActor(c); !ok {
		return
	}
	var beforeID int64
	if raw, ok := c.GetQuery("before_id"); ok {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			response.BadRequest(c, "Invalid before_id")
			return
		}
		beforeID = id
	}
	batches, err := h.usageService.ChannelTagBackfills(c.Request.Context(), beforeID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, batches)
}

func (h *UsageHandler) RevokeChannelTagBackfill(c *gin.Context) {
	actor, ok := usageTagActor(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid backfill ID")
		return
	}
	if err = h.usageService.RevokeChannelTagBackfill(c.Request.Context(), id, actor); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"revoked": true})
}
