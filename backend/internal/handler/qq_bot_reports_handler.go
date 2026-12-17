package handler

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/gin-gonic/gin"
)

func (h *QQBotHandler) RewardReport(c *gin.Context) {
	serveRewardReport(c, h.bot.RewardReport)
}

func (h *QQBotHandler) SiteRewardReport(c *gin.Context) {
	serveRewardReport(c, h.bot.SiteRewardReport)
}

func serveRewardReport(c *gin.Context, read func(context.Context, qqbot.ReportFilter) (qqbot.RewardReport, error)) {
	if !requireQQBotAdmin(c) {
		return
	}
	var filter qqbot.ReportFilter
	if c.ShouldBindQuery(&filter) != nil || (c.Query("page") != "" && filter.Page == 0) || (c.Query("page_size") != "" && filter.PageSize == 0) {
		response.BadRequest(c, qqbot.ErrReportFilter.Error())
		return
	}
	filter, err := filter.Normalize(time.Now())
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	out, err := read(c.Request.Context(), filter)
	if err != nil {
		if errors.Is(err, qqbot.ErrReportFilter) {
			response.BadRequest(c, err.Error())
		} else {
			response.InternalError(c, "读取奖励报表失败")
		}
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, out)
}
