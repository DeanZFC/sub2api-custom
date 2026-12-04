package routes

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func qqCheckoutTestRouter(t *testing.T, client *redis.Client) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	require.NoError(t, r.SetTrustedProxies(nil))
	RegisterPaymentRoutes(r.Group("/api/v1"), &handler.PaymentHandler{}, &handler.PaymentWebhookHandler{}, &admin.PaymentHandler{},
		middleware.JWTAuthMiddleware(func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }),
		middleware.AdminAuthMiddleware(func(c *gin.Context) { c.AbortWithStatus(http.StatusForbidden) }),
		middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() }), nil, nil, client)
	return r
}

func qqCheckoutTestRequest(r *gin.Engine, path, remote, forwarded string) *httptest.ResponseRecorder {
	// Invalid bodies prove middleware and routing behavior without an order
	// database or any real provider available to the handler.
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", forwarded)
	req.RemoteAddr = remote
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestQQCheckoutRouteIsAnonymousWithoutOpeningOrderCreation(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	r := qqCheckoutTestRouter(t, client)
	w := qqCheckoutTestRequest(r, "/api/v1/payment/public/qq/checkout", "198.51.100.1:1234", "")
	require.Equal(t, http.StatusBadRequest, w.Code, "anonymous callers must reach token validation")
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
	for _, path := range []string{"/api/v1/payment/orders", "/api/v1/payment/orders/1/cancel", "/api/v1/payment/orders/1/refund-request"} {
		w = qqCheckoutTestRequest(r, path, "198.51.100.1:1234", "")
		require.Equal(t, http.StatusUnauthorized, w.Code, path)
	}
}

func TestQQCheckoutRouteHasIndependentSharedIPLimit(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	r := qqCheckoutTestRouter(t, client)
	peer := qqCheckoutTestRouter(t, client)
	const path = "/api/v1/payment/public/qq/checkout"
	const ip = "198.51.100.1:1234"
	for i := range 30 {
		w := qqCheckoutTestRequest(r, path, ip, fmt.Sprintf("203.0.113.%d", i+1))
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
	w := qqCheckoutTestRequest(peer, path, ip, "203.0.113.99")
	require.Equal(t, http.StatusTooManyRequests, w.Code, "new process or spoofed forwarding headers must not reset the IP budget")
	require.Contains(t, w.Body.String(), "rate limit exceeded")
	w = qqCheckoutTestRequest(peer, path, "198.51.100.2:1234", "")
	require.Equal(t, http.StatusBadRequest, w.Code, "other clients have independent budgets")
	// Checkout polling cannot consume the legacy result lookup's allowance.
	for range publicOrderVerifyRateLimit {
		w = qqCheckoutTestRequest(r, "/api/v1/payment/public/orders/verify", ip, "")
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
	w = qqCheckoutTestRequest(r, "/api/v1/payment/public/orders/verify", ip, "")
	require.Equal(t, http.StatusTooManyRequests, w.Code)
	mr.FastForward(time.Minute)
	w = qqCheckoutTestRequest(peer, path, ip, "")
	require.Equal(t, http.StatusBadRequest, w.Code, "the budget must recover after its window")
}
