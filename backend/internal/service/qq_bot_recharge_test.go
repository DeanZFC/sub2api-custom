package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQQBotPaymentName(t *testing.T) {
	for method, want := range map[string]string{
		"alipay": "支付宝",
		"USDT":   "USDT",
		"wxpay":  "微信支付",
		"stripe": "Stripe",
		"paypal": "PAYPAL",
	} {
		require.Equal(t, want, qqBotPaymentName(method), method)
	}
}
