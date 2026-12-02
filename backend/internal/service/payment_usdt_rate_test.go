//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestUSDTQuoteUsesAutomaticRateAndLocksSnapshot(t *testing.T) {
	s := &PaymentService{}
	s.binanceRate.quote = USDTRate{Rate: "6.620000", QuotedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute)}
	sel := &payment.InstanceSelection{InstanceID: "1", ProviderKey: payment.TypeBinanceUSDT, Config: map[string]string{
		"apiKey": "automatic-rate-test", "secretKey": "test-secret", "receiverId": "123", "networks": "BSC", "usdtCnyRate": "1.00",
	}}
	oldTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = oldTransport })
	http.DefaultTransport = usdtServiceTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "api.binance.com", r.URL.Host)
		require.Equal(t, http.MethodGet, r.Method)
		var body string
		switch r.URL.Path {
		case "/api/v3/time":
			body = fmt.Sprintf(`{"serverTime":%d}`, time.Now().UnixMilli())
		case "/sapi/v1/account/apiRestrictions":
			body = `{"enableReading":true}`
		case "/api/v3/account":
			body = `{"uid":123}`
		case "/sapi/v1/capital/config/getall":
			body = `[{"coin":"USDT","networkList":[{"network":"BSC","coin":"USDT","depositEnable":true,"depositDust":"0.01"}]}]`
		case "/sapi/v1/capital/deposit/address":
			body = `{"coin":"USDT","address":"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","tag":""}`
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	ctx := context.Background()
	req := CreateOrderRequest{Amount: 10, USDTRate: "6.620000", USDTNetwork: "BSC"}
	amount, value, err := s.prepareUSDTQuote(ctx, &req, sel, "10.00")
	require.NoError(t, err)
	require.Equal(t, "1.52", amount)
	require.Equal(t, 1.52, value)
	require.Equal(t, "6.620000", req.usdtQuote.Rate)
	require.Equal(t, "10.00", req.usdtQuote.CNYPayAmount)

	s.binanceRate.quote = USDTRate{Rate: "7.000000", QuotedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute)}
	changed := CreateOrderRequest{Amount: 10, USDTRate: "6.620000", USDTNetwork: "BSC"}
	_, _, err = s.prepareUSDTQuote(ctx, &changed, sel, "10.00")
	require.Equal(t, "USDT_RATE_CHANGED", infraerrors.Reason(err))
	require.Nil(t, changed.usdtQuote)
	require.Equal(t, "6.620000", req.usdtQuote.Rate)
	require.Equal(t, "1.52", req.usdtQuote.ExactAmount)
}

func TestUSDTQuoteUnavailableNeverFallsBackToConfiguredRate(t *testing.T) {
	s := &PaymentService{}
	s.binanceRate.retryAfter = time.Now().Add(time.Minute)
	req := CreateOrderRequest{Amount: 10, USDTRate: "6.620000", USDTNetwork: "BSC"}
	sel := &payment.InstanceSelection{Config: map[string]string{"usdtCnyRate": "6.62"}}
	_, _, err := s.prepareUSDTQuote(context.Background(), &req, sel, "10.00")
	require.Equal(t, "USDT_RATE_UNAVAILABLE", infraerrors.Reason(err))
	require.Nil(t, req.usdtQuote)
}

func TestUSDTQuoteAnomalyStopsBeforeAddressLookup(t *testing.T) {
	s := &PaymentService{}
	s.binanceRate.quote = USDTRate{Rate: "6.620000", ExpiresAt: time.Now().Add(-time.Second)}
	oldTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = oldTransport })
	http.DefaultTransport = usdtServiceTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "www.binance.com", r.URL.Host, "no wallet request may run with an abnormal rate")
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"code":"000000","success":true,"data":[{"asset":"USDT","currency":"CNY","referencePrice":8.00}]}`)), Request: r}, nil
	})
	req := CreateOrderRequest{Amount: 10, USDTNetwork: "BSC"}
	_, _, err := s.prepareUSDTQuote(context.Background(), &req, &payment.InstanceSelection{}, "10.00")
	require.Equal(t, "USDT_RATE_ABNORMAL", infraerrors.Reason(err))
	require.Nil(t, req.usdtQuote)
	require.Equal(t, "6.620000", s.binanceRate.quote.Rate)
}
