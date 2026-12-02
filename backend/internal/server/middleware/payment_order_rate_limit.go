package middleware

import (
	"context"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	ratelimit "github.com/Wei-Shaw/sub2api/internal/middleware"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const (
	paymentOrderUserLimit = 5
	paymentOrderIPLimit   = 30
	paymentOrderWindow    = time.Minute
)

// PaymentOrderRateLimit protects creation independently of panel settings.
// Redis shares the budgets across instances. An outage pauses new orders only;
// verification, cancellation and payment notifications do not use this limiter.
func PaymentOrderRateLimit(client *redis.Client) gin.HandlerFunc {
	var limiter panelRateLimitAllower
	if client != nil {
		limiter = ratelimit.NewRateLimiter(client)
	}
	return paymentOrderRateLimit(limiter)
}

func paymentOrderRateLimit(limiter panelRateLimitAllower) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject, ok := GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		checks := []struct {
			key   string
			limit int
		}{{"payment:order:create:user:" + strconv.FormatInt(subject.UserID, 10), paymentOrderUserLimit}}
		// Do not merge all users behind an unresolved internal proxy into one
		// IP bucket. The authenticated user budget always applies.
		if ip := SecurityClientIP(c); isPubliclyRoutableClientIP(ip) {
			addr, err := netip.ParseAddr(ip)
			if err == nil {
				addr = addr.Unmap()
				ip = addr.String()
				if addr.Is6() {
					ip = netip.PrefixFrom(addr, 64).Masked().String()
				}
			}
			checks = append(checks, struct {
				key   string
				limit int
			}{"payment:order:create:ip:" + ip, paymentOrderIPLimit})
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		for _, check := range checks {
			if limiter == nil {
				paymentOrderRateLimitUnavailable(c)
				return
			}
			result, err := limiter.Allow(ctx, check.key, check.limit, paymentOrderWindow)
			if err != nil {
				paymentOrderRateLimitUnavailable(c)
				return
			}
			if !result.Allowed {
				seconds := int64((result.RetryAfter + time.Second - 1) / time.Second)
				if seconds < 1 {
					seconds = 1
				}
				c.Header("Retry-After", strconv.FormatInt(seconds, 10))
				response.ErrorWithDetails(c, http.StatusTooManyRequests, "Too many payment order attempts; try again later", "PAYMENT_ORDER_RATE_LIMITED", nil)
				c.Abort()
				return
			}
		}
		cancel()
		c.Next()
	}
}

func paymentOrderRateLimitUnavailable(c *gin.Context) {
	c.Header("Retry-After", "5")
	response.ErrorWithDetails(c, http.StatusServiceUnavailable, "Payment order creation is temporarily unavailable; try again later", "PAYMENT_ORDER_LIMIT_UNAVAILABLE", nil)
	c.Abort()
}
