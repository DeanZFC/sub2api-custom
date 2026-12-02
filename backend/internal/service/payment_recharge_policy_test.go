//go:build unit

package service

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestRechargePendingPrecheckAvoidsUpstreamCalls(t *testing.T) {
	client, _, pending := USDTLedgerTestOrder(t)
	ctx := context.Background()
	s := &PaymentService{entClient: client, configService: &PaymentConfigService{entClient: client,
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{SettingPaymentEnabled: "true", SettingMaxPendingOrders: "1"}}}}
	before := http.DefaultTransport
	defer func() { http.DefaultTransport = before }()
	calls := 0
	http.DefaultTransport = usdtServiceTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, fmt.Errorf("unexpected upstream call")
	})
	for _, method := range []string{payment.TypeBinanceUSDT, payment.TypeAlipay} {
		_, err := s.CreateOrder(ctx, CreateOrderRequest{UserID: pending.UserID, Amount: 10, PaymentType: method})
		require.Equal(t, "TOO_MANY_PENDING", infraerrors.Reason(err))
	}
	require.Zero(t, calls)
	require.Equal(t, 1, client.PaymentOrder.Query().CountX(ctx))
	for _, status := range []string{OrderStatusCancelled, OrderStatusExpired, OrderStatusCompleted} {
		client.PaymentOrder.UpdateOneID(pending.ID).SetStatus(status).ExecX(ctx)
		require.NoError(t, s.checkPendingLimit(ctx, client, CreateOrderRequest{UserID: pending.UserID}, 1))
	}
	client.PaymentOrder.UpdateOneID(pending.ID).SetStatus(OrderStatusPending).SetExpiresAt(time.Now().Add(-time.Second)).ExecX(ctx)
	require.NoError(t, s.checkPendingLimit(ctx, client, CreateOrderRequest{UserID: pending.UserID}, 1), "expired rows must not consume early capacity")
}

func TestRechargePoliciesApplyBeforeUSDTOrderRecovery(t *testing.T) {
	client, _, pending := USDTLedgerTestOrder(t)
	ctx := context.Background()
	settings := &paymentConfigSettingRepoStub{values: map[string]string{}}
	s := &PaymentService{entClient: client, configService: &PaymentConfigService{entClient: client, settingRepo: settings}}
	client.PaymentAuditLog.Create().SetOrderID(fmt.Sprint(pending.ID)).SetAction("ORDER_CANCELLED").
		SetOperator(fmt.Sprintf("user:%d", pending.UserID)).SaveX(ctx)
	for _, method := range []string{payment.TypeAlipay, payment.TypeBinanceUSDT} {
		for _, tc := range []struct {
			name, key, value, reason string
			amount                   float64
		}{
			{"disabled", SettingPaymentEnabled, "false", "PAYMENT_DISABLED", 10},
			{"balance_disabled", SettingBalancePayDisabled, "true", "BALANCE_PAYMENT_DISABLED", 10},
			{"minimum", SettingMinRechargeAmount, "20", "INVALID_AMOUNT", 10},
			{"maximum", SettingMaxRechargeAmount, "5", "INVALID_AMOUNT", 10},
			{"invalid_amount", SettingMinRechargeAmount, "0", "INVALID_AMOUNT", 0},
			{"cancellation_limit", SettingCancelRateLimitOn, "true", "CANCEL_RATE_LIMITED", 10},
		} {
			t.Run(method+"/"+tc.name, func(t *testing.T) {
				settings.values = map[string]string{SettingPaymentEnabled: "true", SettingCancelRateLimitMax: "1"}
				settings.values[tc.key] = tc.value
				_, err := s.CreateOrder(ctx, CreateOrderRequest{UserID: pending.UserID, Amount: tc.amount, PaymentType: method})
				require.Equal(t, tc.reason, infraerrors.Reason(err))
				require.Equal(t, 1, client.PaymentOrder.Query().CountX(ctx))
			})
		}
	}
}

func TestRechargePendingCapacityIsSharedAcrossMethods(t *testing.T) {
	s, db := binancePostgresTestService(t)
	ctx := context.Background()
	raw, err := migrations.FS.ReadFile("372_binance_usdt.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(raw))
	require.NoError(t, err)
	applyUSDTReuseMigration(t, db)
	u := invoiceTestUser(t, s.entClient)
	inst := s.entClient.PaymentProviderInstance.Create().SetName("chain").SetProviderKey(payment.TypeBinanceUSDT).
		SetSupportedTypes(payment.TypeBinanceUSDT).SetConfig("{}").SetEnabled(true).SaveX(ctx)
	methods := []string{payment.TypeAlipay, payment.TypeBinancePay, payment.TypeBinanceUSDT}
	create := func(method string, amount float64, max int) (*dbent.PaymentOrder, error) {
		req := CreateOrderRequest{UserID: u.ID, PaymentType: method, OrderType: payment.OrderTypeBalance}
		var sel *payment.InstanceSelection
		switch method {
		case payment.TypeBinancePay:
			sel = &payment.InstanceSelection{ProviderKey: method, InstanceID: "1", Config: map[string]string{"receiverId": "123", "amountPrefix": "1"}}
		case payment.TypeBinanceUSDT:
			req.usdtQuote = &USDTOrderDetails{Network: "BSC", Address: "receiver", CNYAmount: "10.00", CNYPayAmount: "10.00", Rate: "1"}
			sel = &payment.InstanceSelection{ProviderKey: method, InstanceID: fmt.Sprint(inst.ID), Config: map[string]string{"receiverId": "123"}}
		}
		return s.createOrderInTx(ctx, req, &User{ID: u.ID, Email: u.Email}, nil, &PaymentConfig{MaxPendingOrders: max}, 10, 10, 0, amount, 0, sel)
	}
	// The configured count permits several chain orders, rather than forcing one.
	for i := range 3 {
		_, err := create(payment.TypeBinanceUSDT, 10+float64(i)*3, 3)
		require.NoError(t, err)
	}
	for _, method := range methods {
		_, err := create(method, 100, 3)
		require.Equal(t, "TOO_MANY_PENDING", infraerrors.Reason(err))
	}
	s.entClient.PaymentOrder.Update().SetStatus(OrderStatusCancelled).ExecX(ctx)
	// Concurrent requests across all methods must consume the same capacity.
	var wg sync.WaitGroup
	errs := make(chan error, 18)
	start := make(chan struct{})
	for i := range 18 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := create(methods[i%3], 200+float64(i)*3, 3)
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	created := 0
	for err := range errs {
		if err == nil {
			created++
		} else {
			require.Equal(t, "TOO_MANY_PENDING", infraerrors.Reason(err))
		}
	}
	require.Equal(t, 3, created)
	// Wall-clock expiry releases the shared capacity even if the worker has not
	// changed PENDING to EXPIRED yet, including pending orders from other methods.
	s.entClient.PaymentOrder.Update().SetExpiresAt(time.Now().Add(-time.Second)).ExecX(ctx)
	for i, method := range methods {
		_, err := create(method, 300+float64(i)*3, 3)
		require.NoError(t, err)
	}
	_, err = create(payment.TypeAlipay, 400, 3)
	require.Equal(t, "TOO_MANY_PENDING", infraerrors.Reason(err))
}

func TestRechargeDailyLimitUsesCNYAcrossMethods(t *testing.T) {
	client, _, chainOrder := USDTLedgerTestOrder(t)
	ctx := context.Background()
	s := &PaymentService{entClient: client}
	// The account credit and USDT payment differ from the CNY charge.
	client.PaymentOrder.UpdateOneID(chainOrder.ID).SetAmount(1.5).SetPayAmount(1.52).
		SetStatus(OrderStatusCompleted).SetPaidAt(time.Now()).
		SetProviderSnapshot(map[string]any{"cny_pay_amount": "10.00"}).ExecX(ctx)
	tx, err := client.Tx(ctx)
	require.NoError(t, err)
	defer tx.Rollback()
	require.NoError(t, s.checkDailyLimit(ctx, tx, chainOrder.UserID, 5, 15))
	require.Equal(t, "DAILY_LIMIT_EXCEEDED", infraerrors.Reason(s.checkDailyLimit(ctx, tx, chainOrder.UserID, 5.01, 15)))
}
