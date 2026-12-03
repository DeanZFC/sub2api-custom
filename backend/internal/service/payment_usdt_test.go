//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestUSDTCNYRounding(t *testing.T) {
	for _, c := range []struct{ cny, rate, want string }{{"10", "6.62", "1.52"}, {"6.62", "6.62", "1.00"}, {"13.24", "6.62", "2.00"}, {"0.01", "6.62", "0.01"}, {"1", "6.62", "0.16"}, {"100", "6.62", "15.11"}, {"1.00", "0.99999999", "1.01"}, {"1", "1", "1.00"}} {
		got, err := quoteCNYToUSDT(c.cny, c.rate)
		require.NoError(t, err)
		require.Equal(t, c.want, got)
	}
	for _, c := range []struct{ cny, rate string }{{"0", "6.62"}, {"-1", "6.62"}, {"1.001", "6.62"}, {"1", "0"}, {"NaN", "1"}, {"1", "invalid"}} {
		_, err := quoteCNYToUSDT(c.cny, c.rate)
		require.Error(t, err)
	}
	cfg := &PaymentConfig{BalanceRechargeMultiplier: 0.15}
	q := quoteRechargeBonus(cfg, 10, "CNY")
	require.Equal(t, 1.5, q.Credited)
	require.Equal(t, "CNY", paymentProviderConfigCurrency(payment.TypeBinanceUSDT, nil), "input and limits use CNY")
	require.True(t, isSensitiveProviderConfigField(payment.TypeBinanceUSDT, "secretKey"))
}
func TestUSDTPostgresReservationAndFulfillment(t *testing.T) {
	s, db := binancePostgresTestService(t)
	ctx := context.Background()
	raw, err := migrations.FS.ReadFile("372_binance_usdt.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(raw))
		require.NoError(t, err)
		applyUSDTReuseMigration(t, db)
	}
	user := invoiceTestUser(t, s.entClient)
	inst := s.entClient.PaymentProviderInstance.Create().SetName("USDT test").SetProviderKey(payment.TypeBinanceUSDT).SetConfig("{}").SetSupportedTypes(payment.TypeBinanceUSDT).SetEnabled(true).SaveX(ctx)
	sel := &payment.InstanceSelection{InstanceID: strconv.FormatInt(inst.ID, 10), ProviderKey: payment.TypeBinanceUSDT, Config: map[string]string{"receiverId": "123"}}
	address := "0x" + strings.Repeat("a", 40)
	create := func(amount float64, network string) (*dbent.PaymentOrder, error) {
		req := CreateOrderRequest{UserID: user.ID, PaymentType: payment.TypeBinanceUSDT, OrderType: payment.OrderTypeBalance,
			usdtQuote: &USDTOrderDetails{Network: network, Address: address, ExactAmount: fmt.Sprintf("%.2f", amount), CNYAmount: "10.00", CNYPayAmount: "10.00", Rate: "6.62"}}
		o, err := s.createOrderInTx(ctx, req, &User{ID: user.ID, Email: user.Email}, nil, &PaymentConfig{OrderTimeoutMin: 120, MaxPendingOrders: 100}, 1.5, 10, 0, amount, 0, sel)
		return o, err
	}
	winner, err := create(1.52, "BSC")
	require.NoError(t, err)
	require.WithinDuration(t, winner.CreatedAt.Add(120*time.Minute), winner.ExpiresAt, time.Second)
	require.Equal(t, "USDT", PaymentOrderCurrency(winner))
	require.Equal(t, "1.52", PaymentOrderUSDTDetails(winner).ExactAmount)
	second, err := create(1.52, "BSC")
	require.NoError(t, err)
	require.Equal(t, 1.51, second.PayAmount, "CNY 10 has one discounted candidate after the zero-discount amount")
	require.NotContains(t, fmt.Sprint(winner.ProviderSnapshot), "secret")
	for _, status := range []string{OrderStatusExpired, OrderStatusCancelled, OrderStatusCompleted} {
		s.entClient.PaymentOrder.UpdateOneID(winner.ID).SetStatus(status).ExecX(ctx)
		_, err := create(1.52, "BSC")
		require.Equal(t, "USDT_AMOUNT_OCCUPIED", infraerrors.Reason(err))
	}
	require.NoError(t, s.entClient.PaymentOrder.DeleteOneID(winner.ID).Exec(ctx))
	_, err = create(1.52, "BSC")
	require.Equal(t, "USDT_AMOUNT_OCCUPIED", infraerrors.Reason(err), "unknown completion must remain held after deletion")
	credited := 0.0
	users := &mockUserRepo{getByIDUser: &User{ID: user.ID}}
	users.updateBalanceFn = func(_ context.Context, _ int64, amount float64) error { credited += amount; return nil }
	s.userRepo = users
	s.redeemService = NewRedeemService(&paymentFulfillmentRedeemRepo{}, users, nil, &paymentFulfillmentRedeemCacheStub{}, nil, s.entClient, nil, nil)
	var settled *dbent.PaymentOrder
	var successful int
	for i, status := range []string{OrderStatusPending, OrderStatusExpired, OrderStatusCancelled} {
		o, err := create(10+3*float64(i), "BSC")
		require.NoError(t, err)
		o = s.entClient.PaymentOrder.UpdateOneID(o.ID).SetStatus(status).SetUpdatedAt(time.Now().Add(-3 * time.Hour)).SaveX(ctx)
		metadata := map[string]string{"currency": "USDT", "receiver_id": "123", "network": "BSC", "address": address, "deposit_id": fmt.Sprintf("deposit-%d", i), "deposit_time": strconv.FormatInt(o.CreatedAt.Add(time.Second).UnixMilli(), 10)}
		hash := fmt.Sprintf("hash-%d", i)
		require.Error(t, s.confirmPayment(ctx, o.ID, hash, o.PayAmount+0.00000001, payment.TypeBinanceUSDT, metadata))
		if status == OrderStatusExpired || status == OrderStatusCancelled {
			require.ErrorContains(t, s.confirmPayment(ctx, o.ID, hash, o.PayAmount, payment.TypeBinanceUSDT, metadata), strings.ToLower(status))
			require.Equal(t, float64(successful)*1.5, credited)
			require.Nil(t, s.entClient.PaymentOrder.GetX(ctx, o.ID).PaidAt)
			continue
		}
		for range 2 {
			require.NoError(t, s.confirmPayment(ctx, o.ID, hash, o.PayAmount, payment.TypeBinanceUSDT, metadata))
		}
		successful++
		require.Equal(t, float64(successful)*1.5, credited)
		settled = s.entClient.PaymentOrder.GetX(ctx, o.ID)
		require.Equal(t, OrderStatusCompleted, settled.Status)
	}
	late, err := create(20, "BSC")
	require.NoError(t, err)
	metadata := map[string]string{"currency": "USDT", "receiver_id": "123", "network": "BSC", "address": address, "deposit_id": "late", "deposit_time": strconv.FormatInt(late.ExpiresAt.Add(time.Millisecond).UnixMilli(), 10)}
	require.Error(t, s.confirmPayment(ctx, late.ID, "late", late.PayAmount, payment.TypeBinanceUSDT, metadata))
	require.NoError(t, s.markUSDTReview(ctx, late))
	require.True(t, PaymentOrderUSDTDetails(s.entClient.PaymentOrder.GetX(ctx, late.ID)).ReviewRequired)
	require.Equal(t, 1.5, credited)
	// A second order cannot claim the same deposit ID OR the same transaction hash.
	s.entClient.PaymentOrder.UpdateOneID(late.ID).SetStatus(OrderStatusExpired).ExecX(ctx)
	next, err := create(23, "BSC")
	require.NoError(t, err)
	metadata["deposit_time"] = strconv.FormatInt(next.CreatedAt.Add(time.Second).UnixMilli(), 10)
	metadata["deposit_id"] = "deposit-0"
	require.Error(t, s.confirmPayment(ctx, next.ID, "different-hash", next.PayAmount, payment.TypeBinanceUSDT, metadata))
	metadata["deposit_id"] = "new-deposit"
	require.Error(t, s.confirmPayment(ctx, next.ID, "HASH-0", next.PayAmount, payment.TypeBinanceUSDT, metadata))
	s.entClient.PaymentOrder.DeleteOneID(settled.ID).ExecX(ctx)
	require.Error(t, s.confirmPayment(ctx, next.ID, "hash-0", next.PayAmount, payment.TypeBinanceUSDT, metadata))
	// Daily capacity uses original CNY, including concurrently pending orders.
	inst = s.entClient.PaymentProviderInstance.UpdateOneID(inst.ID).SetLimits(`{"binance_usdt":{"dailyLimit":1}}`).SaveX(ctx)
	s.entClient.PaymentOrder.UpdateOneID(next.ID).SetStatus(OrderStatusCancelled).ExecX(ctx)
	_, err = create(27, "BSC")
	require.ErrorContains(t, err, "daily limit")
}

func TestUSDTConcurrentPendingLimitAndDiscountAllocation(t *testing.T) {
	s, _ := usdtRecoveryTestService(t)
	ctx := context.Background()
	instances := make([]*payment.InstanceSelection, 2)
	for i := range instances {
		inst := s.entClient.PaymentProviderInstance.Create().SetName(fmt.Sprintf("channel-%d", i)).
			SetProviderKey(payment.TypeBinanceUSDT).SetConfig("{}").SetSupportedTypes(payment.TypeBinanceUSDT).SetEnabled(true).SaveX(ctx)
		instances[i] = &payment.InstanceSelection{InstanceID: strconv.FormatInt(inst.ID, 10), ProviderKey: payment.TypeBinanceUSDT, Config: map[string]string{"receiverId": "123"}}
	}
	type result struct {
		order *dbent.PaymentOrder
		err   error
	}
	create := func(u *dbent.User, network string, instance int) result {
		req := CreateOrderRequest{UserID: u.ID, PaymentType: payment.TypeBinanceUSDT, OrderType: payment.OrderTypeBalance,
			usdtQuote: &USDTOrderDetails{Network: network, Address: "receiver", CNYAmount: "66.20", CNYPayAmount: "66.20", Rate: "6.62"}}
		o, err := s.createOrderInTx(ctx, req, &User{ID: u.ID}, nil, &PaymentConfig{MaxPendingOrders: 1}, 10, 66.2, 0, 10, 0, instances[instance])
		return result{o, err}
	}
	race := func(createOne func(int) result) []result {
		results := make([]result, 12)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range results {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; results[i] = createOne(i) }()
		}
		close(start)
		wg.Wait()
		return results
	}
	user := invoiceTestUser(t, s.entClient)
	created := 0
	for _, r := range race(func(i int) result { return create(user, []string{"BSC", "ETH"}[i%2], i%2) }) {
		if r.err != nil {
			require.Equal(t, "TOO_MANY_PENDING", infraerrors.Reason(r.err))
			continue
		}
		created++
		require.Equal(t, 10.0, r.order.PayAmount)
	}
	require.Equal(t, 1, created)
	// Separate users/instances contend for the same exact-amount pool.
	users := make([]*dbent.User, 12)
	for i := range users {
		users[i] = invoiceTestUser(t, s.entClient)
	}
	amounts := map[float64]bool{}
	conflicts := 0
	for _, r := range race(func(i int) result { return create(users[i], "MATIC", i%2) }) {
		if r.err != nil {
			require.Equal(t, "USDT_AMOUNT_OCCUPIED", infraerrors.Reason(r.err))
			conflicts++
			continue
		}
		require.False(t, amounts[r.order.PayAmount], "concurrent allocation reused an amount")
		amounts[r.order.PayAmount] = true
		require.Equal(t, 10.0, r.order.Amount, "discount must not lower account credit")
	}
	require.Equal(t, 1, conflicts)
	for cents := 990; cents <= 1000; cents++ {
		require.True(t, amounts[float64(cents)/100])
	}
	require.Equal(t, 12, s.entClient.PaymentOrder.Query().CountX(ctx), "failed allocation rolls back the order")
}

// Exercise the public service path, including CNY credit, exchange-rate snapshot,
// channel selection and refresh into the manual-review state.
func TestUSDTCreateOrderAndLateRefresh(t *testing.T) {
	s, db := binancePostgresTestService(t)
	ctx := context.Background()
	raw, err := migrations.FS.ReadFile("372_binance_usdt.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(raw))
	require.NoError(t, err)
	applyUSDTReuseMigration(t, db)
	user := invoiceTestUser(t, s.entClient)
	config := map[string]string{"apiKey": "chain-create-key", "secretKey": "chain-create-secret", "receiverId": "123", "networks": "BSC", "usdtCnyRate": "6.62"}
	encoded, err := json.Marshal(config)
	require.NoError(t, err)
	inst := s.entClient.PaymentProviderInstance.Create().SetName("USDT").SetProviderKey(payment.TypeBinanceUSDT).SetSupportedTypes(payment.TypeBinanceUSDT).SetConfig(string(encoded)).SetEnabled(true).SaveX(ctx)
	s.configService = &PaymentConfigService{entClient: s.entClient, settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{SettingPaymentEnabled: "true", SettingBalanceRechargeMult: "0.15"}}}
	s.loadBalancer = payment.NewDefaultLoadBalancer(s.entClient, nil)
	s.userRepo = &mockUserRepo{getByIDUser: &User{ID: user.ID, Email: user.Email, Status: payment.EntityStatusActive}}
	s.binanceRate.quote = USDTRate{Rate: "6.620000", QuotedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute)}
	var created *dbent.PaymentOrder
	oldTransport := http.DefaultTransport
	http.DefaultTransport = usdtServiceTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "api.binance.com", r.URL.Host)
		require.Equal(t, http.MethodGet, r.Method)
		body := ""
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
		case "/sapi/v1/capital/deposit/hisrec":
			require.NotNil(t, created)
			body = fmt.Sprintf(`[{"id":"late-create","coin":"USDT","network":"BSC","address":"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","amount":"1.52","status":1,"transferType":0,"travelRuleStatus":0,"txId":"late-hash","insertTime":%d}]`, created.ExpiresAt.UnixMilli()+1)
		default:
			return nil, fmt.Errorf("unexpected request")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = oldTransport })
	options := s.GetUSDTCheckoutOptions(ctx)
	require.Len(t, options, 1)
	require.Equal(t, "6.620000", options[0].Rate)
	req := CreateOrderRequest{UserID: user.ID, Amount: 10, PaymentType: payment.TypeBinanceUSDT, USDTProviderID: inst.ID, USDTNetwork: "BSC", USDTRate: options[0].Rate, OrderType: payment.OrderTypeBalance}
	result, err := s.CreateOrder(ctx, req)
	require.NoError(t, err)
	require.Equal(t, 1.52, result.PayAmount)
	require.Equal(t, 1.5, result.Amount)
	require.Equal(t, "USDT", result.Currency)
	require.Equal(t, fmt.Sprintf("/payment/usdt?order_id=%d", result.OrderID), result.PayURL)
	created = s.entClient.PaymentOrder.GetX(ctx, result.OrderID)
	details := PaymentOrderUSDTDetails(created)
	require.Equal(t, "10.00", details.CNYAmount)
	newRequest := req
	newRequest.Amount = 88
	newRequest.USDTNetwork = "ETH"
	newRequest.USDTProviderID = -1
	_, err = s.CreateOrder(ctx, newRequest)
	require.Equal(t, "USDT_NETWORK_REQUIRED", infraerrors.Reason(err))
	newRequest.Amount = 0
	_, err = s.CreateOrder(ctx, newRequest)
	require.Equal(t, "INVALID_AMOUNT", infraerrors.Reason(err))
	require.False(t, result.ReusedOrder)
	// Neither a market change nor a legacy configured rate can reprice this order.
	s.binanceRate.quote = USDTRate{Rate: "7.000000", QuotedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute)}
	config["usdtCnyRate"] = "7.00"
	encoded, _ = json.Marshal(config)
	s.entClient.PaymentProviderInstance.UpdateOneID(inst.ID).SetConfig(string(encoded)).ExecX(ctx)
	reloaded, err := s.VerifyOrderByOutTradeNo(ctx, created.OutTradeNo, user.ID)
	require.NoError(t, err)
	require.True(t, PaymentOrderUSDTDetails(reloaded).ReviewRequired)
	require.Equal(t, "6.620000", PaymentOrderUSDTDetails(reloaded).Rate)
	require.Empty(t, reloaded.PaymentTradeNo)
	require.Equal(t, OrderStatusPending, reloaded.Status)
	_, err = s.VerifyOrderByOutTradeNo(ctx, created.OutTradeNo, user.ID+1)
	require.Error(t, err)
	req.OrderType = payment.OrderTypeSubscription
	_, err = s.CreateOrder(ctx, req)
	require.Error(t, err)
	req.OrderType = payment.OrderTypeBalance
	req.CouponID = 1
	_, err = s.CreateOrder(ctx, req)
	require.Error(t, err)
	req.CouponID = 0
	s.entClient.PaymentOrder.UpdateOneID(created.ID).SetStatus(OrderStatusExpired).ExecX(ctx)
	req.Amount = 10.001
	_, err = s.CreateOrder(ctx, req)
	require.Error(t, err)
}

type usdtServiceTransport func(*http.Request) (*http.Response, error)

func (f usdtServiceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
