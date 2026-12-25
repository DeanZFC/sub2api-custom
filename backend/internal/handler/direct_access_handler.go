package handler

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type DirectAccessHandler struct {
	service *service.DirectAccessService
}

func NewDirectAccessHandler(s *service.DirectAccessService) *DirectAccessHandler {
	return &DirectAccessHandler{service: s}
}

func (h *DirectAccessHandler) Ingress(proxyIP string) gin.HandlerFunc {
	return middleware.DirectAccessIngress(h.service, proxyIP)
}

func directAccessActor(c *gin.Context, admin bool) (int64, bool) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Login required")
		return 0, false
	}
	if admin {
		role, _ := middleware.GetUserRoleFromContext(c)
		if role != service.RoleAdmin || adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
			response.Forbidden(c, "Full administrator access required")
			return 0, false
		}
	}
	return subject.UserID, true
}

func directAccessID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid request ID")
		return 0, false
	}
	return id, true
}

func bindDirectAccess(c *gin.Context, body any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if err := c.ShouldBindJSON(body); err != nil {
		response.BadRequest(c, "Invalid request body")
		return false
	}
	return true
}

func (h *DirectAccessHandler) State(c *gin.Context) {
	userID, ok := directAccessActor(c, false)
	if !ok {
		return
	}
	view, err := h.service.State(c.Request.Context(), userID)
	if !response.ErrorFrom(c, err) {
		response.Success(c, view)
	}
}

func (h *DirectAccessHandler) Submit(c *gin.Context) {
	userID, ok := directAccessActor(c, false)
	if !ok {
		return
	}
	var body struct {
		IPs    []string `json:"ips"`
		Reason string   `json:"reason"`
	}
	if !bindDirectAccess(c, &body) {
		return
	}
	if !response.ErrorFrom(c, h.service.Submit(c.Request.Context(), userID, body.IPs, body.Reason)) {
		response.Success(c, nil)
	}
}

func (h *DirectAccessHandler) Withdraw(c *gin.Context) {
	userID, ok := directAccessActor(c, false)
	if !ok {
		return
	}
	id, ok := directAccessID(c)
	if !ok {
		return
	}
	if !response.ErrorFrom(c, h.service.Withdraw(c.Request.Context(), userID, id)) {
		response.Success(c, nil)
	}
}

func (h *DirectAccessHandler) Config(c *gin.Context) {
	if _, ok := directAccessActor(c, true); !ok {
		return
	}
	cfg, err := h.service.Config(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, cfg)
	}
}

func (h *DirectAccessHandler) SaveConfig(c *gin.Context) {
	if _, ok := directAccessActor(c, true); !ok {
		return
	}
	var body service.DirectAccessConfig
	if !bindDirectAccess(c, &body) {
		return
	}
	cfg, err := h.service.SaveConfig(c.Request.Context(), body)
	if !response.ErrorFrom(c, err) {
		response.Success(c, cfg)
	}
}

func (h *DirectAccessHandler) List(c *gin.Context) {
	if _, ok := directAccessActor(c, true); !ok {
		return
	}
	page, size := response.ParsePagination(c)
	filter := service.DirectAccessFilter{View: c.DefaultQuery("view", "pending"), Search: c.Query("search"), Page: page, PageSize: size}
	items, total, err := h.service.List(c.Request.Context(), filter)
	if !response.ErrorFrom(c, err) {
		response.Paginated(c, items, total, page, size)
	}
}

func (h *DirectAccessHandler) Review(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		actorID, ok := directAccessActor(c, true)
		if !ok {
			return
		}
		id, ok := directAccessID(c)
		if !ok {
			return
		}
		var body struct {
			Note string `json:"note"`
		}
		if action != "approve" && !bindDirectAccess(c, &body) {
			return
		}
		if !response.ErrorFrom(c, h.service.Review(c.Request.Context(), actorID, id, action, body.Note)) {
			response.Success(c, nil)
		}
	}
}
