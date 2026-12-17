package admin

import (
	"context"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Only admin account envelopes carry this field. A missing value means hidden,
// while zero is the explicit untagged value understood by the account editor.
func adminAccountChannelTagID(ctx context.Context, acc *service.Account) *int64 {
	if acc == nil || adminaccess.RestrictedFromContext(ctx) != nil {
		return nil
	}
	if acc.ChannelTagID == nil {
		return new(int64)
	}
	return acc.ChannelTagID
}

func applyAccountChannelTagFilter(c *gin.Context) bool {
	raw, ok := c.GetQuery("channel_tag_id")
	if !ok {
		return true
	}
	ctx := c.Request.Context()
	if adminaccess.RestrictedFromContext(ctx) != nil {
		response.ErrorFrom(c, service.ErrChannelTagDenied)
		return false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 0 {
		response.BadRequest(c, "invalid channel_tag_id")
		return false
	}
	c.Request = c.Request.WithContext(service.WithAccountChannelTagFilter(ctx, id))
	return true
}

func (h *AccountHandler) channelTagManager(c *gin.Context) service.AccountChannelTagManager {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.ErrorFrom(c, service.ErrChannelTagDenied)
		return nil
	}
	api, ok := h.adminService.(service.AccountChannelTagManager)
	if !ok {
		response.Error(c, http.StatusServiceUnavailable, "channel tag service unavailable")
		return nil
	}
	return api
}

func (h *AccountHandler) ListChannelTags(c *gin.Context) {
	api := h.channelTagManager(c)
	if api == nil {
		return
	}
	tags, err := api.ListAccountChannelTags(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	response.Success(c, tags)
}

func (h *AccountHandler) SaveChannelTag(c *gin.Context) {
	api := h.channelTagManager(c)
	if api == nil {
		return
	}
	var req struct {
		Name     string `json:"name" binding:"required"`
		Color    string `json:"color"`
		Archived *bool  `json:"archived"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid channel tag")
		return
	}
	tag := service.AccountChannelTag{Name: req.Name, Color: req.Color}
	if c.Request.Method == http.MethodPut {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 || req.Archived == nil {
			response.BadRequest(c, "invalid channel tag update")
			return
		}
		tag.ID = id
		tag.Archived = *req.Archived
	}
	saved, err := api.SaveAccountChannelTag(c.Request.Context(), tag)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, saved)
}

func (h *AccountHandler) AssignChannelTag(c *gin.Context) {
	api := h.channelTagManager(c)
	if api == nil {
		return
	}
	var req service.AccountChannelTagAssignment
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid channel tag assignment")
		return
	}
	result, err := api.AssignAccountChannelTag(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
