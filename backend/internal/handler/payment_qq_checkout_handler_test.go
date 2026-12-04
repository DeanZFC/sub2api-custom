package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestQQCheckoutHandlerRejectsInvalidBodiesWithoutPaymentAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oversize, err := json.Marshal(map[string]string{"token": strings.Repeat("x", 4097)})
	require.NoError(t, err)
	for name, body := range map[string]string{
		"missing":                           `{}`,
		"empty":                             `{"token":""}`,
		"null":                              `{"token":null}`,
		"wrong type":                        `{"token":123}`,
		"malformed JSON":                    `{"token":`,
		"oversize":                          string(oversize),
		"identity fields are not authority": `{"order_id":1,"user_id":2,"amount":1,"pay_amount":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/payment/public/qq/checkout", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			// A nil service makes accidental order/provider access fail the test.
			NewPaymentHandler(nil, nil).GetQQCheckout(c)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			require.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
			require.NotContains(t, w.Body.String(), strings.Repeat("x", 64))
		})
	}
}

func TestQQCheckoutHandlerRejectsMalformedTokenBeforeDatabaseAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("PAYMENT_RESUME_SIGNING_KEY", "qq-checkout-handler-test-signing-key")
	svc := service.NewPaymentService(nil, nil, nil, nil, nil, nil, nil, nil, nil)
	for _, token := range []string{"not-a-signed-token", "   ", strings.Repeat("x", 4096)} {
		body, err := json.Marshal(map[string]any{"token": token, "order_id": 999, "user_id": 999, "amount": 999})
		require.NoError(t, err)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/payment/public/qq/checkout", strings.NewReader(string(body)))
		c.Request.Header.Set("Content-Type", "application/json")
		NewPaymentHandler(svc, nil).GetQQCheckout(c)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "INVALID_QQ_CHECKOUT")
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
	}
}
