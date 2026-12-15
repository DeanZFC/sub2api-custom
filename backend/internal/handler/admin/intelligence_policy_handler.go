package admin

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func intelligenceID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "invalid id")
		return 0, false
	}
	return id, true
}

func (h *SettingHandler) GetIntelligenceVisibility(c *gin.Context) {
	enabled, err := h.settingService.IntelligenceRoundsVisible(c.Request.Context())
	if err != nil {
		response.InternalError(c, "unable to read intelligence visibility")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{"enabled": enabled})
}

func (h *SettingHandler) UpdateIntelligenceVisibility(c *gin.Context) {
	var req struct {
		Enabled *bool `json:"enabled" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "enabled must be a boolean")
		return
	}
	if err := h.settingService.SetIntelligenceRoundsVisible(c.Request.Context(), *req.Enabled); err != nil {
		response.InternalError(c, "unable to save intelligence visibility")
		return
	}
	response.Success(c, gin.H{"enabled": *req.Enabled})
}

func (h *ScheduledTestHandler) GetIntelligenceWorkflow(c *gin.Context) {
	workflow, err := h.scheduledTestSvc.IntelligenceWorkflow(c.Request.Context())
	if err != nil {
		response.InternalError(c, "unable to read intelligence workflow")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, workflow)
}

func (h *ScheduledTestHandler) SetIntelligenceWorkflow(c *gin.Context) {
	var req service.IntelligenceWorkflow
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid workflow")
		return
	}
	if err := h.scheduledTestSvc.SetIntelligenceWorkflow(c.Request.Context(), &req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, req)
}

func (h *ScheduledTestHandler) IntelligenceOverview(c *gin.Context) {
	id, ok := intelligenceID(c)
	if !ok {
		return
	}
	v, err := h.scheduledTestSvc.IntelligenceOverview(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "unable to load intelligence results")
		return
	}
	c.JSON(http.StatusOK, v)
}
func (h *ScheduledTestHandler) IntelligenceArtwork(c *gin.Context) {
	id, ok := intelligenceID(c)
	if !ok {
		return
	}
	index := -1
	if param, ok := c.GetQuery("index"); ok {
		n, err := strconv.Atoi(param)
		if err != nil || n < 0 {
			response.BadRequest(c, "invalid artwork index")
			return
		}
		index = n
	}
	html, err := h.scheduledTestSvc.IntelligenceArtwork(c.Request.Context(), id, index)
	if errors.Is(err, sql.ErrNoRows) {
		response.NotFound(c, "artwork unavailable")
		return
	}
	if err != nil {
		response.InternalError(c, "unable to load artwork")
		return
	}
	c.JSON(http.StatusOK, gin.H{"html": html})
}
func (h *ScheduledTestHandler) ReviewIntelligenceArt(c *gin.Context) {
	admin, ok := testReviewAdmin(c)
	if !ok {
		return
	}
	id, ok := intelligenceID(c)
	if !ok {
		return
	}
	var req struct {
		Verdict string `json:"verdict" binding:"required,oneof=pass fail"`
		Reason  string `json:"reason" binding:"max=500"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid artwork review")
		return
	}
	err := h.scheduledTestSvc.ReviewIntelligenceArt(c.Request.Context(), id, admin, req.Verdict, strings.TrimSpace(req.Reason))
	if errors.Is(err, sql.ErrNoRows) {
		response.NotFound(c, "artwork unavailable")
		return
	}
	if err != nil {
		response.InternalError(c, "unable to save review")
		return
	}
	c.JSON(http.StatusOK, gin.H{"verdict": req.Verdict})
}

// Always use the saved platform and allowlist for a monitoring policy. The
// general group editor can also request defaults for an unsaved platform.
func (h *GroupHandler) intelligenceModelCandidates(c *gin.Context, groupID int64) {
	if groupID <= 0 {
		response.BadRequest(c, "a saved detection group is required")
		return
	}
	ctx := c.Request.Context()
	group, err := h.adminService.GetGroup(ctx, groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if group == nil || group.Status != service.StatusActive || !service.SupportsIntelligenceMonitoring(group.Platform) {
		response.BadRequest(c, "请选择支持智商监测的启用分组")
		return
	}
	accounts, err := h.adminService.ListAccountsForSchedulerScoreFilter(ctx, "", "", "", "", groupID, "")
	if err != nil {
		response.InternalError(c, "unable to load detection models")
		return
	}
	response.Success(c, gin.H{"models": service.IntelligenceModelCandidates(group, accounts)})
}

// Preview the same targets and reasoning options used when saving the policy.
func (h *GroupHandler) IntelligenceScope(c *gin.Context) {
	var req struct {
		Groups   []int64  `json:"group_ids" binding:"required,min=1,max=100,dive,gt=0"`
		Models   []string `json:"model_ids" binding:"max=16,dive,min=1,max=200"`
		Excluded []int64  `json:"excluded_account_ids" binding:"max=10000,dive,gt=0"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid detection scope")
		return
	}
	scope, err := service.BuildIntelligenceScope(req.Groups, req.Models, req.Excluded, func(group int64) ([]service.Account, error) {
		return h.adminService.ListAccountsForSchedulerScoreFilter(c.Request.Context(), "", "", "", "", group, "")
	})
	if err != nil {
		response.InternalError(c, "unable to load detection scope")
		return
	}
	// An empty group has no account from which to infer its protocol.
	// Only OpenAI groups can use the catalog's fallback effort levels.
	if len(scope.AccountIDs) == 0 && len(scope.ReasoningEfforts) > 0 {
		group, err := h.adminService.GetGroup(c.Request.Context(), req.Groups[0])
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		if group == nil || group.Platform != service.PlatformOpenAI {
			scope.ReasoningEfforts = []string{}
		}
	}
	c.JSON(http.StatusOK, scope)
}

func (h *ScheduledTestHandler) ReleaseIntelligenceHold(c *gin.Context) {
	admin, ok := testReviewAdmin(c)
	if !ok {
		return
	}
	id, ok := intelligenceID(c)
	if !ok {
		return
	}
	var req struct {
		AccountID int64  `json:"account_id" binding:"required,gt=0"`
		Model     string `json:"model" binding:"required,max=200"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid account or model")
		return
	}
	err := h.scheduledTestSvc.ReleaseIntelligenceHold(c.Request.Context(), id, req.AccountID, req.Model, admin)
	if errors.Is(err, sql.ErrNoRows) {
		response.NotFound(c, "intelligence hold no longer active")
		return
	}
	if err != nil {
		response.InternalError(c, "unable to release intelligence hold")
		return
	}
	c.JSON(http.StatusOK, gin.H{"released": true})
}
