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
	} else {
		var req struct {
			Profile   qqbot.PetProfile `json:"profile"`
			PreviewID string           `json:"preview_id"`
			Fit       qqbot.PetFit     `json:"fit"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		if c.ShouldBindJSON(&req) != nil {
			response.BadRequest(c, "群宠设置格式有误")
			return
		}
		if c.Request.Method == http.MethodPost {
			out, err = h.bot.PreviewPet(ctx, app, sandbox, group, req.PreviewID, req.Profile)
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
