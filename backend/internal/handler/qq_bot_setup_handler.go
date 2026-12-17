package handler

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"net/http"
	"slices"
	"strings"
	"time"
)

func (h *QQBotHandler) SetupOptions(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "请先登录")
		return
	}
	out, err := h.bot.SetupOptions(c.Request.Context(), subject.UserID)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, out)
}
func (h *QQBotHandler) SetupChecks(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "请先登录")
		return
	}
	out, err := h.bot.SetupChecks(c.Request.Context(), subject.UserID)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, out)
}
func (h *QQBotHandler) SaveSetup(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "请先登录")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, qqBotConfigBodyLimit)
	// An omitted or null cap must never silently opt into unlimited spending.
	var input struct {
		qqbot.SetupRequest
		Quota *float64 `json:"site_quota"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "配置格式不正确")
		return
	}
	req := input.SetupRequest
	if input.Quota != nil {
		req.SiteQuota = *input.Quota
	} else if req.ExpectedSiteQuota != nil || (slices.Contains(req.Sections, "chat") && req.Config.AIConnection == "site") {
		response.BadRequest(c, "请明确填写聊天预算，0 表示不限额")
		return
	}
	out, err := h.bot.SaveSetup(c.Request.Context(), subject.UserID, req)
	if err != nil {
		qqBotConfigError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, out)
}

func (h *QQBotHandler) SetupProbe(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 220*time.Second)
	defer cancel()
	result, err := h.bot.SetupProbe(ctx, c.Param("kind"))
	if err != nil {
		qqBotConfigError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, result)
}

func (h *QQBotHandler) ActivityTemplates(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	out, err := h.bot.ActivityTemplates(c.Request.Context())
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, out)
}
func (h *QQBotHandler) ApplyActivityTemplate(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var req qqbot.ActivityTemplateRequest
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "模板参数不正确")
		return
	}
	saved, err := h.bot.ApplyActivityTemplate(c.Request.Context(), req)
	if err != nil {
		qqBotConfigError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	if strings.HasSuffix(c.FullPath(), "/qqbot/activity-templates") {
		// Older QQ administration clients expect the public config after applying.
		response.Success(c, saved)
		return
	}
	response.Success(c, gin.H{"saved": true})
}
