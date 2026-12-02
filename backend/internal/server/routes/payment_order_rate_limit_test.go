//go:build unit

package routes

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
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

func paymentOrderLimitRouter(t *testing.T, client *redis.Client) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	auth := func(c *gin.Context) {
		id, _ := strconv.ParseInt(c.GetHeader("Test-User-ID"), 10, 64)
		if id > 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: id})
		}
		c.Next()
	}
	noop := func(c *gin.Context) { c.Next() }
	RegisterPaymentRoutes(router.Group("/api/v1"), &handler.PaymentHandler{}, &handler.PaymentWebhookHandler{}, &admin.PaymentHandler{},
		middleware.JWTAuthMiddleware(auth), middleware.AdminAuthMiddleware(noop), middleware.AuditLogMiddleware(noop), nil, nil, client)
	return router
}

func paymentOrderLimitRequest(router *gin.Engine, id int, remote, suffix string) *httptest.ResponseRecorder {
	// An invalid body stops in the real handler without requiring payment services.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/payment/orders"+suffix, strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Test-User-ID", strconv.Itoa(id))
	req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", id%250+1))
	req.RemoteAddr = remote
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestPaymentOrderRateLimitSharedByInstancesAndLimitedToCreation(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	router := paymentOrderLimitRouter(t, client)
	otherInstance := paymentOrderLimitRouter(t, client)
	for range 5 {
		require.Equal(t, 400, paymentOrderLimitRequest(router, 1, "198.51.100.1:1234", "").Code)
	}
	blocked := paymentOrderLimitRequest(otherInstance, 1, "198.51.100.2:1234", "")
	require.Equal(t, 429, blocked.Code, "changing IP or server instance must not reset the user budget")
	require.Contains(t, blocked.Body.String(), "PAYMENT_ORDER_RATE_LIMITED")
	require.NotEmpty(t, blocked.Header().Get("Retry-After"))
	require.Equal(t, 400, paymentOrderLimitRequest(router, 2, "198.51.100.1:1234", "").Code)
	for _, suffix := range []string{"/verify", "/invalid/cancel"} {
		require.Equal(t, 400, paymentOrderLimitRequest(router, 1, "198.51.100.1:1234", suffix).Code)
	}
	mr.FastForward(time.Minute)
	require.Equal(t, 400, paymentOrderLimitRequest(router, 1, "198.51.100.1:1234", "").Code)
}

func TestPaymentOrderRateLimitSharesIPAcrossAccounts(t *testing.T) {
	for _, ipv6 := range []bool{false, true} {
		t.Run(fmt.Sprint(ipv6), func(t *testing.T) {
			mr := miniredis.RunT(t)
			client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
			t.Cleanup(func() { _ = client.Close() })
			router := paymentOrderLimitRouter(t, client)
			for i := 1; i <= 31; i++ {
				remote := "198.51.100.8:1234"
				if ipv6 {
					remote = fmt.Sprintf("[2001:db8:1:2::%x]:1234", i)
				}
				want := 400
				if i == 31 {
					want = 429
				}
				require.Equal(t, want, paymentOrderLimitRequest(router, i, remote, "").Code)
			}
			require.Equal(t, 400, paymentOrderLimitRequest(router, 40, "198.51.100.9:1234", "").Code)
		})
	}
}

func TestPaymentOrderRateLimitConcurrentRequests(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	router := paymentOrderLimitRouter(t, client)
	start := make(chan struct{})
	results := make(chan int, 20)
	for range cap(results) {
		go func() {
			<-start
			results <- paymentOrderLimitRequest(router, 1, "198.51.100.1:1234", "").Code
		}()
	}
	close(start)
	allowed := 0
	for range cap(results) {
		status := <-results
		if status == 400 {
			allowed++
		} else {
			require.Equal(t, 429, status)
		}
	}
	require.Equal(t, 5, allowed)
}

func TestPaymentOrderRateLimitUnavailableOnlyBlocksCreation(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1, DialTimeout: 50 * time.Millisecond})
	t.Cleanup(func() { _ = client.Close() })
	router := paymentOrderLimitRouter(t, client)
	mr.Close()
	require.Equal(t, 401, paymentOrderLimitRequest(router, 0, "198.51.100.1:1234", "").Code)
	w := paymentOrderLimitRequest(router, 1, "198.51.100.1:1234", "")
	require.Equal(t, 503, w.Code)
	require.Contains(t, w.Body.String(), "PAYMENT_ORDER_LIMIT_UNAVAILABLE")
	for _, suffix := range []string{"/verify", "/invalid/cancel"} {
		require.Equal(t, 400, paymentOrderLimitRequest(router, 1, "198.51.100.1:1234", suffix).Code)
	}
	require.Equal(t, 503, paymentOrderLimitRequest(paymentOrderLimitRouter(t, nil), 1, "198.51.100.1:1234", "").Code)
}
