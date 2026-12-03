//go:build unit

package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestUSDTConcurrentOrdersShareHistoryCache(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "success"
		if fail {
			name = "upstream_failure"
		}
		t.Run(name, func(t *testing.T) {
			var historyReads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v3/time":
					_ = json.NewEncoder(w).Encode(map[string]any{"serverTime": time.Now().UnixMilli()})
				case "/sapi/v1/account/apiRestrictions":
					_, _ = w.Write([]byte(`{"enableReading":true}`))
				case "/api/v3/account":
					_, _ = w.Write([]byte(`{"uid":123}`))
				case "/sapi/v1/capital/deposit/hisrec":
					historyReads.Add(1)
					if fail {
						w.WriteHeader(http.StatusTooManyRequests)
						return
					}
					_, _ = w.Write([]byte(`[]`))
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			start, results := make(chan struct{}), make(chan error, 20)
			for i := range 20 {
				b, err := NewBinanceUSDT("instance", usdtTestConfig())
				require.NoError(t, err)
				b.apiBase = server.URL
				order, _ := usdtFixture()
				if i%2 == 0 {
					order.Network = "ETH"
				}
				go func() {
					<-start
					_, err := b.QueryPaymentOrder(context.Background(), order)
					results <- err
				}()
			}
			close(start)
			for range 20 {
				err := <-results
				if fail {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
				}
			}
			require.EqualValues(t, 1, historyReads.Load(), "orders sharing credentials reuse successful and failed history reads")
		})
	}
}

func usdtTestConfig() map[string]string {
	return map[string]string{"apiKey": "test-key", "secretKey": "test-secret", "receiverId": "123", "networks": "BSC,MATIC,TRX,ETH"}
}
func TestUSDTProviderConfiguration(t *testing.T) {
	for _, field := range []string{"apiKey", "secretKey", "receiverId"} {
		cfg := usdtTestConfig()
		cfg[field] = ""
		_, err := NewBinanceUSDT("1", cfg)
		require.Error(t, err, field)
	}
	cfg := usdtTestConfig()
	delete(cfg, "networks")
	provider, err := NewBinanceUSDT("1", cfg)
	require.NoError(t, err)
	require.Equal(t, []string{"BSC", "MATIC", "TRX", "ETH"}, provider.networks)
	// Legacy manual rates do not affect the wallet or prevent old-order reconciliation.
	cfg["usdtCnyRate"] = "obsolete"
	_, err = NewBinanceUSDT("1", cfg)
	require.NoError(t, err)
	cfg["networks"] = "BTC"
	_, err = NewBinanceUSDT("1", cfg)
	require.Error(t, err)
}

func TestUSDTMultipleNetworksFollowBinanceAvailability(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/time":
			_ = json.NewEncoder(w).Encode(map[string]any{"serverTime": time.Now().UnixMilli()})
		case "/sapi/v1/capital/config/getall":
			_, _ = w.Write([]byte(`[{"coin":"USDT","networkList":[
				{"coin":"USDT","network":"ETH","depositEnable":true,"depositDust":"0.01"},
				{"coin":"USDT","network":"BSC","depositEnable":true,"depositDust":"0.1"},
				{"coin":"USDT","network":"MATIC","depositEnable":true,"depositDust":"0.1"},
				{"coin":"USDT","network":"TRX","depositEnable":false,"depositDust":"0.1"},
				{"coin":"USDT","network":"SOL","depositEnable":true,"depositDust":"0.1"}
			]}]`))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	b, err := NewBinanceUSDT("1", usdtTestConfig())
	require.NoError(t, err)
	b.apiBase = server.URL
	networks, err := b.Networks(context.Background())
	require.NoError(t, err)
	require.Equal(t, []USDTNetwork{
		{Network: "BSC", Name: "BNB Smart Chain (BEP20)", DepositDust: "0.1"},
		{Network: "MATIC", Name: "Polygon", DepositDust: "0.1"},
		{Network: "ETH", Name: "Ethereum (ERC20)", DepositDust: "0.01"},
	}, networks)
}
func usdtInt(n int) *int { return &n }
func usdtFixture() (payment.OrderQueryRequest, binanceDeposit) {
	now := time.Now().Add(-time.Minute)
	order := payment.OrderQueryRequest{Amount: "1.52", ReceiverID: "123", Network: "BSC", Address: "0x" + strings.Repeat("a", 40), CreatedAt: now, ExpiresAt: now.Add(10 * time.Minute)}
	row := binanceDeposit{ID: "deposit-1", Amount: "1.52000000", Coin: "USDT", Network: "BSC", Status: usdtInt(1), Address: order.Address, TxID: "hash-1", InsertTime: now.Add(time.Second).UnixMilli(), TransferType: usdtInt(0), TravelRuleStatus: usdtInt(0)}
	return order, row
}
func TestUSDTDepositMatching(t *testing.T) {
	order, row := usdtFixture()
	result, err := matchUSDTDeposit([]binanceDeposit{row, row}, order)
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusPaid, result.Status)
	require.Equal(t, 1.52, result.Amount)
	require.Equal(t, "deposit-1", result.Metadata["deposit_id"])
	cases := map[string]func(*binanceDeposit){
		"unsupported transfer": func(r *binanceDeposit) { r.TransferType = usdtInt(2) }, "unknown transfer": func(r *binanceDeposit) { r.TransferType = nil },
		"wrong coin": func(r *binanceDeposit) { r.Coin = "USDC" }, "wrong network": func(r *binanceDeposit) { r.Network = "ETH" }, "wrong address": func(r *binanceDeposit) { r.Address = "0x" + strings.Repeat("b", 40) }, "memo": func(r *binanceDeposit) { r.AddressTag = "123" }, "short": func(r *binanceDeposit) { r.Amount = "1.51999999" }, "extra": func(r *binanceDeposit) { r.Amount = "1.52000001" }, "old": func(r *binanceDeposit) { r.InsertTime = order.CreatedAt.UnixMilli() - 1 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			r := row
			change(&r)
			got, err := matchUSDTDeposit([]binanceDeposit{r}, order)
			require.NoError(t, err)
			require.Equal(t, payment.ProviderStatusPending, got.Status)
		})
	}
	for name, change := range map[string]func(*binanceDeposit){
		"pending":             func(r *binanceDeposit) { r.Status = usdtInt(0) },
		"credited but locked": func(r *binanceDeposit) { r.Status = usdtInt(6) },
		"travel rule":         func(r *binanceDeposit) { r.TravelRuleStatus = usdtInt(1) },
		"unknown travel rule": func(r *binanceDeposit) { r.TravelRuleStatus = nil },
	} {
		t.Run(name, func(t *testing.T) {
			r := row
			change(&r)
			got, err := matchUSDTDeposit([]binanceDeposit{r}, order)
			require.NoError(t, err)
			require.Equal(t, BinanceUSDTConfirming, got.Status)
		})
	}
	for name, change := range map[string]func(*binanceDeposit){
		"at deadline":    func(r *binanceDeposit) { r.InsertTime = order.ExpiresAt.UnixMilli() },
		"late":           func(r *binanceDeposit) { r.InsertTime = order.ExpiresAt.UnixMilli() + 1 },
		"missing id":     func(r *binanceDeposit) { r.ID = "" },
		"missing hash":   func(r *binanceDeposit) { r.TxID = "" },
		"rejected":       func(r *binanceDeposit) { r.Status = usdtInt(2) },
		"missing status": func(r *binanceDeposit) { r.Status = nil },
	} {
		t.Run(name, func(t *testing.T) {
			r := row
			change(&r)
			got, err := matchUSDTDeposit([]binanceDeposit{r}, order)
			require.NoError(t, err)
			require.Equal(t, BinanceUSDTReview, got.Status)
		})
	}
	duplicate := row
	duplicate.ID = "deposit-2"
	duplicate.TxID = "hash-2"
	duplicate.Status = usdtInt(0)
	result, err = matchUSDTDeposit([]binanceDeposit{row, duplicate}, order)
	require.NoError(t, err)
	require.Equal(t, BinanceUSDTReview, result.Status, "even an unconfirmed duplicate is ambiguous")
	order.Amount = "1.52000001"
	_, err = matchUSDTDeposit([]binanceDeposit{row}, order)
	require.Error(t, err)
}
func TestUSDTBinanceInternalDepositMatching(t *testing.T) {
	order, row := usdtFixture()
	row.TransferType = usdtInt(1)
	row.TxID = "Off-chain transfer"
	got, err := matchUSDTDeposit([]binanceDeposit{row}, order)
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusPaid, got.Status)
	require.True(t, strings.HasPrefix(got.TradeNo, "binance-internal:"))
	require.Equal(t, row.ID, got.Metadata["deposit_id"])
	again, err := matchUSDTDeposit([]binanceDeposit{row, row}, order)
	require.NoError(t, err)
	require.Equal(t, got.TradeNo, again.TradeNo)
	other := row
	other.ID = "another-deposit"
	separate, err := matchUSDTDeposit([]binanceDeposit{other}, order)
	require.NoError(t, err)
	require.NotEqual(t, got.TradeNo, separate.TradeNo, "descriptive txIds must not collide across deposits")
	ambiguous, err := matchUSDTDeposit([]binanceDeposit{row, other}, order)
	require.NoError(t, err)
	require.Equal(t, BinanceUSDTReview, ambiguous.Status)
	for _, change := range []func(*binanceDeposit){
		func(r *binanceDeposit) { r.Status = usdtInt(0) },
		func(r *binanceDeposit) { r.TravelRuleStatus = usdtInt(1) },
	} {
		unconfirmed := row
		change(&unconfirmed)
		result, err := matchUSDTDeposit([]binanceDeposit{unconfirmed}, order)
		require.NoError(t, err)
		require.Equal(t, BinanceUSDTConfirming, result.Status)
	}
	for _, change := range []func(*binanceDeposit){
		func(r *binanceDeposit) { r.Amount = "1.53" },
		func(r *binanceDeposit) { r.Network = "ETH" },
		func(r *binanceDeposit) { r.Address = "0x" + strings.Repeat("b", 40) },
	} {
		wrong := row
		change(&wrong)
		result, err := matchUSDTDeposit([]binanceDeposit{wrong}, order)
		require.NoError(t, err)
		require.Equal(t, payment.ProviderStatusPending, result.Status)
	}
}

func TestUSDTReadOnlyAddressAndHistory(t *testing.T) {
	order, row := usdtFixture()
	reads := 0
	addressCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		if r.URL.Path != "/api/v3/time" {
			require.Equal(t, "test-key", r.Header.Get("X-MBX-APIKEY"))
			require.NotEmpty(t, r.URL.Query().Get("signature"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v3/time":
			_ = json.NewEncoder(w).Encode(map[string]any{"serverTime": time.Now().UnixMilli()})
		case "/sapi/v1/account/apiRestrictions":
			_, _ = w.Write([]byte(`{"enableReading":true,"enableWithdrawals":false,"enableSpotAndMarginTrading":false}`))
		case "/api/v3/account":
			_, _ = w.Write([]byte(`{"uid":123}`))
		case "/sapi/v1/capital/config/getall":
			_, _ = w.Write([]byte(`[{"coin":"USDT","networkList":[{"coin":"USDT","network":"BSC","depositEnable":true,"depositDust":"0.1"},{"coin":"USDT","network":"TRX","depositEnable":false,"depositDust":"0.1"}]}]`))
		case "/sapi/v1/capital/deposit/address":
			addressCalls++
			require.Equal(t, "BSC", r.URL.Query().Get("network"))
			require.Equal(t, "USDT", r.URL.Query().Get("coin"))
			_ = json.NewEncoder(w).Encode(map[string]any{"coin": "USDT", "address": order.Address, "tag": ""})
		case "/sapi/v1/capital/deposit/hisrec":
			reads++
			require.Empty(t, r.URL.Query().Get("status"))
			deposit := row
			if reads == 1 {
				deposit.Status = usdtInt(8)
			}
			_ = json.NewEncoder(w).Encode([]binanceDeposit{deposit})
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	b, err := NewBinanceUSDT("1", usdtTestConfig())
	require.NoError(t, err)
	b.apiBase = server.URL
	nets, err := b.Networks(context.Background())
	require.NoError(t, err)
	require.Len(t, nets, 1)
	target, err := b.PrepareDeposit(context.Background(), "BSC", "1.52")
	require.NoError(t, err)
	require.Equal(t, order.Address, target.Address)
	_, err = b.PrepareDeposit(context.Background(), "TRX", "1.52")
	require.Error(t, err)
	_, err = b.PrepareDeposit(context.Background(), "BSC", "0.10")
	require.Error(t, err)
	require.Equal(t, 1, addressCalls)
	for range 2 {
		got, err := b.QueryPaymentOrder(context.Background(), order)
		require.NoError(t, err)
		require.Equal(t, BinanceUSDTConfirming, got.Status)
		require.Empty(t, got.TradeNo)
		require.Zero(t, got.Amount)
	}
	require.Equal(t, 1, reads)
	order.Fresh = true
	got, err := b.QueryPaymentOrder(context.Background(), order)
	require.NoError(t, err)
	require.Equal(t, 2, reads, "explicit cancellation must not reuse a cached history page")
	require.Equal(t, payment.ProviderStatusPaid, got.Status)
	require.Equal(t, row.TxID, got.TradeNo)
	require.Equal(t, row.ID, got.Metadata["deposit_id"])
	require.Equal(t, 1.52, got.Amount)
	order.ReceiverID = "456"
	_, err = b.QueryPaymentOrder(context.Background(), order)
	require.Error(t, err)
	order.ReceiverID = "123"
	order.CreatedAt = time.Now().Add(-24 * time.Hour)
	order.ExpiresAt = order.CreatedAt.Add(time.Hour)
	got, err = b.QueryPaymentOrder(context.Background(), order)
	require.NoError(t, err)
	require.Equal(t, BinanceUSDTReview, got.Status)
	// A longer configured checkout remains payable after the recent cache window.
	order.ExpiresAt = time.Now().Add(2 * time.Hour)
	got, err = b.QueryPaymentOrder(context.Background(), order)
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusPaid, got.Status)
}
