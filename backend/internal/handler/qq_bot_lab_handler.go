package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/gin-gonic/gin"
)

func readQQLabRequest(c *gin.Context, limit int64, target any) bool {
	c.Header("Cache-Control", "no-store")
	if !requireQQBotAdmin(c) {
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	d := json.NewDecoder(c.Request.Body)
	d.DisallowUnknownFields()
	var extra any
	if d.Decode(target) != nil || d.Decode(&extra) != io.EOF {
		response.BadRequest(c, "请求格式不正确，请检查内容长度与字段")
		return false
	}
	return true
}

func (h *QQBotHandler) AssistantLab(c *gin.Context) {
	var input struct {
		qqbot.AssistantLabRequest
		Sandbox *bool `json:"sandbox"`
	}
	if !readQQLabRequest(c, qqBotConfigBodyLimit, &input) {
		return
	}
	if input.Sandbox == nil || input.AppID == "" || input.GroupID == "" {
		response.BadRequest(c, "请选择机器人环境和群")
		return
	}
	input.ReviewScope.Sandbox = *input.Sandbox
	result, err := h.bot.AssistantLab(c.Request.Context(), input.AssistantLabRequest)
	if err != nil {
		qqBotConfigError(c, err)
		return
	}
	response.Success(c, result)
}

func qqReviewScope(c *gin.Context) (qqbot.ReviewScope, bool) {
	c.Header("Cache-Control", "no-store")
	var scope qqbot.ReviewScope
	if !requireQQBotAdmin(c) {
		return scope, false
	}
	if c.Query("app_id") == "" || c.Query("group_id") == "" || (c.Query("sandbox") != "false" && c.Query("sandbox") != "true") {
		response.BadRequest(c, "请选择机器人环境")
		return scope, false
	}
	scope.AppID, scope.GroupID, scope.Sandbox = c.Query("app_id"), c.Query("group_id"), c.Query("sandbox") == "true"
	return scope, true
}

func (h *QQBotHandler) AnswerQuality(c *gin.Context) {
	scope, ok := qqReviewScope(c)
	if !ok {
		return
	}
	result, err := h.bot.AnswerQuality(c.Request.Context(), scope)
	if err != nil {
		response.BadRequest(c, "无法读取回答质量，请刷新并检查群与机器人环境")
		return
	}
	response.Success(c, result)
}

func (h *QQBotHandler) SaveReviewCase(c *gin.Context) {
	var req struct {
		qqbot.ReviewScope
		Case    qqbot.ReviewCase `json:"case"`
		Sandbox *bool            `json:"sandbox"`
	}
	if !readQQLabRequest(c, 8192, &req) {
		return
	}
	if req.Sandbox == nil || req.AppID == "" || req.GroupID == "" {
		response.BadRequest(c, "请选择机器人环境和群")
		return
	}
	req.ReviewScope.Sandbox = *req.Sandbox
	if err := h.bot.UpdateReviewCase(c.Request.Context(), req.ReviewScope, req.Case, false); err != nil {
		qqBotConfigError(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}

func (h *QQBotHandler) DeleteReviewCase(c *gin.Context) {
	scope, ok := qqReviewScope(c)
	if !ok {
		return
	}
	if err := h.bot.UpdateReviewCase(c.Request.Context(), scope, qqbot.ReviewCase{ID: c.Param("id")}, true); err != nil {
		qqBotConfigError(c, err)
		return
	}
	response.Success(c, gin.H{"removed": true})
}
