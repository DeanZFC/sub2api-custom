package handler

import (
	"errors"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

func activityUser(c *gin.Context) (int64, bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "请先登录")
		return 0, false
	}
	return subject.UserID, true
}

func activityResponse(c *gin.Context, data any, err error) {
	switch {
	case errors.Is(err, qqbot.ErrActivityAccount):
		response.Forbidden(c, "账号不可用")
	case errors.Is(err, qqbot.ErrRewardBudget):
		response.Success(c, gin.H{"message": qqbot.ErrRewardBudget.Error()})
	case err != nil:
		_ = c.Error(err)
		response.InternalError(c, "活动服务暂时不可用，请稍后重试")
	default:
		response.Success(c, data)
	}
}

func (h *QQBotHandler) SiteActivities(c *gin.Context) {
	uid, ok := activityUser(c)
	if !ok {
		return
	}
	data, err := h.bot.SiteActivities(c.Request.Context(), uid)
	activityResponse(c, data, err)
}

func (h *QQBotHandler) SiteRankings(c *gin.Context) {
	if _, ok := activityUser(c); !ok {
		return
	}
	data, err := h.bot.SiteRankings(c.Request.Context())
	activityResponse(c, data, err)
}

func activityResult(c *gin.Context, result string, err error) {
	activityResponse(c, gin.H{"message": result}, err)
}

func (h *QQBotHandler) SiteCheckin(c *gin.Context) {
	uid, ok := activityUser(c)
	if !ok {
		return
	}
	result, err := h.bot.SiteCheckin(c.Request.Context(), uid)
	activityResult(c, result, err)
}

func (h *QQBotHandler) SiteClaim(c *gin.Context) {
	uid, ok := activityUser(c)
	if !ok {
		return
	}
	result, err := h.bot.SiteClaim(c.Request.Context(), uid)
	activityResult(c, result, err)
}

func (h *QQBotHandler) SiteLottery(c *gin.Context) {
	uid, ok := activityUser(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	var draw struct {
		Count     int    `json:"count" binding:"required,min=1,max=10"`
		RequestID string `json:"request_id" binding:"required,uuid4"`
	}
	if c.ShouldBindJSON(&draw) != nil {
		response.BadRequest(c, "请提供有效的抽奖请求标识和 1～10 之间的抽奖次数")
		return
	}
	result, err := h.bot.SiteLottery(c.Request.Context(), uid, draw.Count, draw.RequestID)
	activityResponse(c, result, err)
}
