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
	}
	user := invoiceTestUser(t, s.entClient)
	inst := s.entClient.PaymentProviderInstance.Create().SetName("USDT test").SetProviderKey(payment.TypeBinanceUSDT).SetConfig("{}").SetSupportedTypes(payment.TypeBinanceUSDT).SetEnabled(true).SaveX(ctx)
	sel := &payment.InstanceSelection{InstanceID: strconv.FormatInt(inst.ID, 10), ProviderKey: payment.TypeBinanceUSDT, Config: map[string]string{"receiverId": "123"}}
	address := "0x" + strings.Repeat("a", 40)
	create := func(amount float64, network string) (*dbent.PaymentOrder, error) {
		req := CreateOrderRequest{UserID: user.ID, PaymentType: payment.TypeBinanceUSDT, OrderType: payment.OrderTypeBalance,
			usdtQuote: &USDTOrderDetails{Network: network, Address: address, ExactAmount: fmt.Sprintf("%.2f", amount), CNYAmount: "10.00", CNYPayAmount: "10.00", Rate: "6.62"}}
		o, _, err := s.createOrderInTx(ctx, req, &User{ID: user.ID, Email: user.Email}, nil, &PaymentConfig{OrderTimeoutMin: 120, MaxPendingOrders: 100}, 1.5, 10, 0, amount, 0, sel)
		return o, err
	}
	winner, err := create(1.52, "BSC")
	require.NoError(t, err)
	require.WithinDuration(t, winner.CreatedAt.Add(15*time.Minute), winner.ExpiresAt, time.Second)
	require.Equal(t, "USDT", PaymentOrderCurrency(winner))
	require.Equal(t, "1.52", PaymentOrderUSDTDetails(winner).ExactAmount)
	require.NotContains(t, fmt.Sprint(winner.ProviderSnapshot), "secret")
	for _, status := range []string{OrderStatusExpired, OrderStatusCancelled, OrderStatusCompleted} {
		s.entClient.PaymentOrder.UpdateOneID(winner.ID).SetStatus(status).ExecX(ctx)
		_, err = create(1.52, "BSC")
		require.ErrorContains(t, err, "already reserved")
	}
	require.NoError(t, s.entClient.PaymentOrder.DeleteOneID(winner.ID).Exec(ctx))
	_, err = create(1.52, "BSC")
	require.ErrorContains(t, err, "already reserved")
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
		if status == OrderStatusExpired {
			require.ErrorContains(t, s.confirmPayment(ctx, o.ID, hash, o.PayAmount, payment.TypeBinanceUSDT, metadata), "expired")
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
	require.Equal(t, 3.0, credited)
	// A second order cannot claim the same deposit ID OR the same transaction hash.
	s.entClient.PaymentOrder.UpdateOneID(late.ID).SetStatus(OrderStatusExpired).ExecX(ctx)
	next, err := create(23, "BSC")
	require.NoError(t, err)
	metadata["deposit_time"] = strconv.FormatInt(next.CreatedAt.Add(time.Second).UnixMilli(), 10)
	metadata["deposit_id"] = "deposit-2"
	require.Error(t, s.confirmPayment(ctx, next.ID, "different-hash", next.PayAmount, payment.TypeBinanceUSDT, metadata))
	metadata["deposit_id"] = "new-deposit"
	require.Error(t, s.confirmPayment(ctx, next.ID, "HASH-2", next.PayAmount, payment.TypeBinanceUSDT, metadata))
	s.entClient.PaymentOrder.DeleteOneID(settled.ID).ExecX(ctx)
	require.Error(t, s.confirmPayment(ctx, next.ID, "hash-2", next.PayAmount, payment.TypeBinanceUSDT, metadata))
	// Daily capacity uses original CNY, including concurrently pending orders.
	inst = s.entClient.PaymentProviderInstance.UpdateOneID(inst.ID).SetLimits(`{"binance_usdt":{"dailyLimit":1}}`).SaveX(ctx)
	s.entClient.PaymentOrder.UpdateOneID(next.ID).SetStatus(OrderStatusCancelled).ExecX(ctx)
	_, err = create(27, "BSC")
	require.ErrorContains(t, err, "daily limit")
}

func TestUSDTConcurrentOrderRecoveryAndAmountSeparation(t *testing.T) {
	s, db := binancePostgresTestService(t)
	ctx := context.Background()
	migration, err := migrations.FS.ReadFile("372_binance_usdt.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)

	instances := make([]*payment.InstanceSelection, 2)
	for i := range instances {
		inst := s.entClient.PaymentProviderInstance.Create().SetName(fmt.Sprintf("channel-%d", i)).
			SetProviderKey(payment.TypeBinanceUSDT).SetConfig("{}").SetSupportedTypes(payment.TypeBinanceUSDT).SetEnabled(true).SaveX(ctx)
		instances[i] = &payment.InstanceSelection{InstanceID: strconv.FormatInt(inst.ID, 10), ProviderKey: payment.TypeBinanceUSDT, Config: map[string]string{"receiverId": "123"}}
	}
	users := []*dbent.User{invoiceTestUser(t, s.entClient), invoiceTestUser(t, s.entClient)}
	address := "0x" + strings.Repeat("b", 40)
	type result struct {
		order  *dbent.PaymentOrder
		reused bool
		err    error
	}
	create := func(u *dbent.User, amount float64, network, addr string, instance int) result {
		req := CreateOrderRequest{UserID: u.ID, PaymentType: payment.TypeBinanceUSDT, OrderType: payment.OrderTypeBalance,
			usdtQuote: &USDTOrderDetails{Network: network, Address: addr, CNYAmount: "100.00", CNYPayAmount: "100.00", Rate: "6.62"}}
		order, reused, err := s.createOrderInTx(ctx, req, &User{ID: u.ID, Email: u.Email}, nil, &PaymentConfig{MaxPendingOrders: 1}, 100, 100, 0, amount, 0, instances[instance])
		return result{order, reused, err}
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

	// Same user, simultaneously ordering on different networks and instances.
	networks := []string{"BSC", "ETH"}
	results := race(func(i int) result { return create(users[0], 20+float64(i), networks[i%2], address, i%2) })
	created := 0
	for _, r := range results {
		require.NoError(t, r.err)
		require.Equal(t, results[0].order.ID, r.order.ID)
		if !r.reused {
			created++
		}
	}
	require.Equal(t, 1, created)
	s.entClient.PaymentOrder.UpdateOneID(results[0].order.ID).SetStatus(OrderStatusCancelled).ExecX(ctx)

	// Different users and different instances sharing the same network/address.
	results = race(func(i int) result { return create(users[i%2], 100+2*float64(i%2), "BSC", address, i%2) })
	var winner *dbent.PaymentOrder
	conflicts := 0
	for _, r := range results {
		if r.err != nil {
			require.ErrorContains(t, r.err, "already reserved")
			conflicts++
			continue
		}
		if winner == nil {
			winner = r.order
		}
		require.Equal(t, winner.ID, r.order.ID)
	}
	require.Equal(t, 6, conflicts)
	require.Equal(t, 2, s.entClient.PaymentOrder.Query().CountX(ctx))

	// The two-sided guard survives cancellation, expiry, payment and order deletion.
	base := winner.PayAmount
	for _, status := range []string{OrderStatusCancelled, OrderStatusExpired, OrderStatusCompleted} {
		s.entClient.PaymentOrder.UpdateOneID(winner.ID).SetStatus(status).ExecX(ctx)
		for _, delta := range []float64{-2, -1.99, 0, 1.99, 2} {
			require.ErrorContains(t, create(users[0], base+delta, "BSC", address, 0).err, "already reserved")
		}
	}
	s.entClient.PaymentOrder.DeleteOneID(winner.ID).ExecX(ctx)
	require.ErrorContains(t, create(users[0], base+2, "BSC", address, 0).err, "already reserved")
	for _, tc := range []struct {
		amount        float64
		network, addr string
	}{
		{base - 2.01, "BSC", address}, {base + 2.01, "BSC", address},
		{base, "ETH", address}, {base, "BSC", "0x" + strings.Repeat("c", 40)},
	} {
		r := create(users[0], tc.amount, tc.network, tc.addr, 0)
		require.NoError(t, r.err)
		require.False(t, r.reused)
		s.entClient.PaymentOrder.UpdateOneID(r.order.ID).SetStatus(OrderStatusCancelled).ExecX(ctx)
	}
	// Model the end of the 23-hour guard for all previous allocations, including erased orders.
	_, err = db.Exec(`UPDATE binance_usdt_allocations SET created_at = NOW() - INTERVAL '23 hours 1 second'`)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE payment_orders SET created_at = NOW() - INTERVAL '23 hours 1 second'`)
	require.NoError(t, err)
	require.ErrorContains(t, create(users[0], base, "BSC", address, 0).err, "already reserved")
	r := create(users[0], base+1, "BSC", address, 0)
	require.NoError(t, r.err)
	require.False(t, r.reused)
	// Even before the expiry worker sees an elapsed checkout it must not consume
	// the user's single pending slot under MaxPendingOrders=1.
	s.entClient.PaymentOrder.UpdateOneID(r.order.ID).SetExpiresAt(time.Now().Add(-time.Second)).ExecX(ctx)
	afterExpiry := create(users[0], base+10, "BSC", address, 1)
	require.NoError(t, afterExpiry.err)
	require.False(t, afterExpiry.reused)
	require.NotEqual(t, r.order.ID, afterExpiry.order.ID)
	require.Equal(t, fmt.Sprintf("/payment/usdt?order_id=%d", afterExpiry.order.ID), *afterExpiry.order.PayURL)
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
	user := invoiceTestUser(t, s.entClient)
	config := map[string]string{"apiKey": "chain-create-key", "secretKey": "chain-create-secret", "receiverId": "123", "networks": "BSC", "usdtCnyRate": "6.62"}
	encoded, err := json.Marshal(config)
	require.NoError(t, err)
	inst := s.entClient.PaymentProviderInstance.Create().SetName("USDT").SetProviderKey(payment.TypeBinanceUSDT).SetSupportedTypes(payment.TypeBinanceUSDT).SetConfig(string(encoded)).SetEnabled(true).SaveX(ctx)
	s.configService = &PaymentConfigService{entClient: s.entClient, settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{SettingPaymentEnabled: "true", SettingBalanceRechargeMult: "0.15"}}}
	s.loadBalancer = payment.NewDefaultLoadBalancer(s.entClient, nil)
	s.userRepo = &mockUserRepo{getByIDUser: &User{ID: user.ID, Email: user.Email, Status: payment.EntityStatusActive}}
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
	require.Equal(t, "6.62", options[0].Rate)
	req := CreateOrderRequest{UserID: user.ID, Amount: 10, PaymentType: payment.TypeBinanceUSDT, USDTProviderID: inst.ID, USDTNetwork: "BSC", OrderType: payment.OrderTypeBalance}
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
	newRequest.USDTProviderID = -1 // Recovery must use the original order without looking up the new channel.
	resumed, err := s.CreateOrder(ctx, newRequest)
	require.NoError(t, err)
	require.True(t, resumed.ReusedOrder)
	require.False(t, result.ReusedOrder)
	require.Equal(t, result.OrderID, resumed.OrderID)
	require.Equal(t, result.OutTradeNo, resumed.OutTradeNo)
	require.Equal(t, result.PayURL, resumed.PayURL)
	require.Equal(t, result.Amount, resumed.Amount)
	require.Equal(t, result.PayAmount, resumed.PayAmount)
	newRequest.Amount = 0 // A recoverable order needs no new quote.
	resumed, err = s.CreateOrder(ctx, newRequest)
	require.NoError(t, err)
	require.Equal(t, result.OrderID, resumed.OrderID)
	require.WithinDuration(t, result.ExpiresAt, resumed.ExpiresAt, time.Microsecond)
	// Changing the configured rate must not change this existing order's quote.
	config["usdtCnyRate"] = "7.00"
	encoded, _ = json.Marshal(config)
	s.entClient.PaymentProviderInstance.UpdateOneID(inst.ID).SetConfig(string(encoded)).ExecX(ctx)
	reloaded, err := s.VerifyOrderByOutTradeNo(ctx, created.OutTradeNo, user.ID)
	require.NoError(t, err)
	require.True(t, PaymentOrderUSDTDetails(reloaded).ReviewRequired)
	require.Equal(t, "6.62", PaymentOrderUSDTDetails(reloaded).Rate)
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
