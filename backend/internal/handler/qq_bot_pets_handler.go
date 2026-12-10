package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/gin-gonic/gin"
)

func (h *QQBotHandler) GroupPet(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	app, group := c.Query("app_id"), c.Param("group_id")
	sandbox, err := strconv.ParseBool(c.Query("sandbox"))
	if err != nil {
		response.BadRequest(c, "缺少机器人环境")
		return
	}
	var out *qqbot.PetAdminView
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		out, err = h.bot.AdminPet(ctx, app, sandbox, group)
	} else if c.Request.Method == http.MethodDelete {
		out, err = h.bot.ForgetPetCue(ctx, app, sandbox, group, c.Param("cue"))
	} else if c.Request.Method == http.MethodPost {
		var req qqbot.PetPreviewRequest
		// JSON base64 for one 10 MiB reference, plus the portrait settings.
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 14<<20)
		if c.ShouldBindJSON(&req) != nil {
			response.BadRequest(c, "形象预览参数有误，参考图最大 10 MB")
			return
		}
		out, err = h.bot.PreviewPet(ctx, app, sandbox, group, req)
	} else {
		var req struct {
			Profile   qqbot.PetProfile `json:"profile"`
			PreviewID string           `json:"preview_id"`
			DraftID   string           `json:"draft_id"`
			Fit       qqbot.PetFit     `json:"fit"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		if c.ShouldBindJSON(&req) != nil {
			response.BadRequest(c, "群宠设置格式有误")
			return
		}
		if strings.HasSuffix(c.FullPath(), "/pet/portrait") {
			out, err = h.bot.ConfirmPetPortrait(ctx, app, sandbox, group, req.PreviewID, req.DraftID)
		} else if strings.HasSuffix(c.FullPath(), "/pet/tuanzi") {
			out, err = h.bot.UseTuanziPortrait(ctx, app, sandbox, group, req.PreviewID)
		} else {
			out, err = h.bot.AdoptPet(ctx, app, sandbox, group, req.PreviewID, req.Profile, req.Fit)
		}
	}
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{"pet": out})
}
