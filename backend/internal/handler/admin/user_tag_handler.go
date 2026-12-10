package admin

import (
	"math"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type UserTagHandler struct{ tags service.UserTagRepository }

func NewUserTagHandler(tags service.UserTagRepository) *UserTagHandler { return &UserTagHandler{tags} }

func (h *UserTagHandler) List(c *gin.Context) {
	tags, err := h.tags.List(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, tags)
}

var userTagColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (h *UserTagHandler) Save(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		id, ok = parsePositiveIDParam(c, "id")
		if !ok {
			return
		}
	}
	var in struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "Invalid user tag")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || strings.ContainsRune(in.Name, 0) || utf8.RuneCountInString(in.Name) > 64 || !userTagColor.MatchString(in.Color) {
		response.BadRequest(c, "Invalid tag name or color")
		return
	}
	tag, err := h.tags.Save(c.Request.Context(), id, in.Name, in.Color)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, tag)
}

func (h *UserTagHandler) Delete(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.tags.Delete(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"success": true})
}

func (h *UserTagHandler) Members(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		UserIDs []int64 `json:"user_ids" binding:"required,min=1,unique,dive,gt=0"`
		Action  string  `json:"action" binding:"required,oneof=add remove"`
	}
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "Invalid tag membership request")
		return
	}
	if err := h.tags.SetMembers(c.Request.Context(), id, in.UserIDs, in.Action == "add"); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"success": true})
}

func (h *UserTagHandler) Rate(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	group, ok := parsePositiveIDParam(c, "group")
	if !ok {
		return
	}
	var rate *float64
	if c.Request.Method != http.MethodDelete {
		var in struct {
			Rate *float64 `json:"rate" binding:"required,gt=0,lte=999999.9999"`
		}
		if c.ShouldBindJSON(&in) != nil || *in.Rate != math.Round(*in.Rate*10000)/10000 {
			response.BadRequest(c, "Enter a positive rate with at most four decimal places")
			return
		}
		rate = in.Rate
	}
	if err := h.tags.SetRate(c.Request.Context(), id, group, rate); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"success": true})
}
