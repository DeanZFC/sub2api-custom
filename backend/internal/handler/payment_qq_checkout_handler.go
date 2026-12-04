package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

// GetQQCheckout authorizes one existing order solely with its private token.
// No user ID, amount, or order ID supplied by the browser is accepted.
func (h *PaymentHandler) GetQQCheckout(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	var req struct {
		Token string `json:"token" binding:"required,max=4096"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid payment link")
		return
	}
	result, err := h.paymentService.GetQQCheckout(c.Request.Context(), req.Token)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
