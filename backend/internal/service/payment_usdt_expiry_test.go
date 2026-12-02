//go:build unit

package service

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func usdtExpiryReceipt(o *dbent.PaymentOrder) map[string]string {
	return map[string]string{"currency": "USDT", "receiver_id": "123", "network": "BSC", "address": "receiver",
		"deposit_id": "expiry-deposit", "deposit_time": strconv.FormatInt(o.CreatedAt.UnixMilli(), 10)}
}

func TestUSDTOrderUsesConfiguredTimeout(t *testing.T) {
	client, _, previous := USDTLedgerTestOrder(t)
	ctx := context.Background()
	s := &PaymentService{entClient: client}
	user := client.User.GetX(ctx, previous.UserID)
	sel := &payment.InstanceSelection{InstanceID: *previous.ProviderInstanceID, ProviderKey: payment.TypeBinanceUSDT, Config: map[string]string{"receiverId": "123"}}
	for i, timeout := range []int{0, 5, 30, 120} {
		client.PaymentOrder.UpdateOneID(previous.ID).SetStatus(OrderStatusCancelled).ExecX(ctx)
		req := CreateOrderRequest{UserID: user.ID, PaymentType: payment.TypeBinanceUSDT, OrderType: payment.OrderTypeBalance,
			usdtQuote: &USDTOrderDetails{Network: "BSC", Address: "receiver", CNYAmount: "10.00", CNYPayAmount: "10.00", Rate: "6.62"}}
		o, err := s.createOrderInTx(ctx, req, &User{ID: user.ID, Email: user.Email}, nil,
			&PaymentConfig{OrderTimeoutMin: timeout}, 7.5, 10, 0, 5+3*float64(i), 0, sel)
		require.NoError(t, err)
		expected := timeout
		if expected <= 0 {
			expected = defaultOrderTimeoutMin
		}
		require.WithinDuration(t, o.CreatedAt.Add(time.Duration(expected)*time.Minute), o.ExpiresAt, time.Second)
		previous = o
	}
}

func TestUSDTExpiredOrderNeverClaimsReceipt(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		elapsed      bool
	}{
		{"expired status is final", OrderStatusExpired, false},
		{"pending before worker runs", OrderStatusPending, true},
		{"cancelled then elapsed", OrderStatusCancelled, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, db, o := USDTLedgerTestOrder(t)
			ctx := context.Background()
			s := &PaymentService{entClient: client}
			update := client.PaymentOrder.UpdateOneID(o.ID).SetStatus(tc.status)
			if tc.elapsed {
				_, err := db.Exec(`UPDATE payment_orders SET created_at=NOW()-INTERVAL '16 minutes' WHERE id=$1`, o.ID)
				require.NoError(t, err)
				update.SetExpiresAt(time.Now().Add(-time.Minute))
			}
			o = update.SaveX(ctx)
			// The deposit was first recorded before the deadline. It is still too
			// late for its first successful confirmation now.
			metadata := usdtExpiryReceipt(o)
			for range 2 {
				err := s.confirmPayment(ctx, o.ID, "late-tx", o.PayAmount, payment.TypeBinanceUSDT, metadata)
				require.Equal(t, "USDT_ORDER_EXPIRED", infraerrors.Reason(err))
				require.Error(t, s.RetryFulfillment(ctx, o.ID))
				n, err := s.RecoverUSDTFulfillment(ctx)
				require.NoError(t, err)
				require.Zero(t, n)
			}
			current := client.PaymentOrder.GetX(ctx, o.ID)
			require.Nil(t, current.PaidAt)
			require.Empty(t, current.PaymentTradeNo)
			require.True(t, PaymentOrderUSDTDetails(current).ReviewRequired)
			if tc.status != OrderStatusCancelled {
				require.Equal(t, OrderStatusExpired, current.Status)
			}
			var receipts, reservations int
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM binance_usdt_receipts WHERE order_id=$1`, o.ID).Scan(&receipts))
			require.Zero(t, receipts)
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM binance_usdt_allocations WHERE order_id=$1`, o.ID).Scan(&reservations))
			require.Equal(t, 1, reservations)
			require.Zero(t, client.User.GetX(ctx, o.UserID).Balance)
		})
	}
}

func TestUSDTExpiryDoesNotDependOnUpstream(t *testing.T) {
	for _, detected := range []bool{false, true} {
		t.Run(fmt.Sprint("deposit detected=", detected), func(t *testing.T) {
			client, db, o := USDTLedgerTestOrder(t)
			ctx := context.Background()
			s := &PaymentService{entClient: client, loadBalancer: payment.NewDefaultLoadBalancer(client, nil)}
			_, err := db.Exec(`UPDATE payment_orders SET created_at=NOW()-INTERVAL '16 minutes' WHERE id=$1`, o.ID)
			require.NoError(t, err)
			update := client.PaymentOrder.UpdateOneID(o.ID).SetExpiresAt(time.Now().Add(-time.Minute))
			if detected {
				update.SetFailedReason(usdtConfirmingReason)
			}
			o = update.SaveX(ctx)
			queries := 0
			stub := &usdtCancelQueryStub{paymentOrderLifecycleQueryProvider: paymentOrderLifecycleQueryProvider{key: payment.TypeBinanceUSDT}}
			stub.query = func(payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
				queries++
				return &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, TradeNo: "late-tx", Amount: o.PayAmount, Metadata: usdtExpiryReceipt(o)}, nil
			}
			t.Cleanup(replacePaymentProviderFactoryForTest(t, stub))
			n, err := s.ExpireTimedOutOrders(ctx)
			require.NoError(t, err)
			require.Equal(t, 1, n)
			require.Zero(t, queries, "expiration must not wait for Binance availability")
			require.Equal(t, OrderStatusExpired, client.PaymentOrder.GetX(ctx, o.ID).Status)
			for range 2 {
				current, err := s.VerifyOrderByOutTradeNo(ctx, o.OutTradeNo, o.UserID)
				require.NoError(t, err)
				require.Equal(t, OrderStatusExpired, current.Status)
				require.Equal(t, detected, PaymentOrderUSDTDetails(current).ReviewRequired)
				require.Nil(t, current.PaidAt)
				n, err = s.ReconcileUSDTOrders(ctx)
				require.NoError(t, err)
				require.Zero(t, n)
			}
			require.Zero(t, queries, "closed orders must not query deposits or reopen")
			var receipts int
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM binance_usdt_receipts`).Scan(&receipts))
			require.Zero(t, receipts)
			require.Zero(t, client.User.GetX(ctx, o.UserID).Balance)
		})
	}
}

func TestUSDTReceiptLockCannotCrossDeadline(t *testing.T) {
	client, db, o := USDTLedgerTestOrder(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := &PaymentService{entClient: client}
	// Updating the deadline also updates the durable allocation cooldown, which
	// checks receipt ownership. Set it before blocking the receipt table.
	o = client.PaymentOrder.UpdateOneID(o.ID).SetExpiresAt(time.Now().Add(2 * time.Second)).SaveX(ctx)
	lock, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer lock.Rollback()
	_, err = lock.ExecContext(ctx, `LOCK TABLE binance_usdt_receipts IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		done <- s.confirmPayment(ctx, o.ID, "waiting-tx", o.PayAmount, payment.TypeBinanceUSDT, usdtExpiryReceipt(o))
	}()
	// Confirm the first deadline check passed and receipt insertion is blocked.
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_locks WHERE relation='binance_usdt_receipts'::regclass AND NOT granted`).Scan(&waiting)
		return err == nil && waiting > 0
	}, time.Second, 10*time.Millisecond)
	<-time.After(time.Until(o.ExpiresAt) + 20*time.Millisecond)
	require.NoError(t, lock.Commit())
	require.Equal(t, "USDT_ORDER_EXPIRED", infraerrors.Reason(<-done))
	current := client.PaymentOrder.GetX(ctx, o.ID)
	require.Equal(t, OrderStatusExpired, current.Status)
	require.Nil(t, current.PaidAt)
	var receipts int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM binance_usdt_receipts`).Scan(&receipts))
	require.Zero(t, receipts, "the uncommitted receipt must be rolled back")
}

func TestUSDTUpstreamConfirmationCannotCrossDeadline(t *testing.T) {
	client, db, o := USDTLedgerTestOrder(t)
	ctx := context.Background()
	s := &PaymentService{entClient: client, loadBalancer: payment.NewDefaultLoadBalancer(client, nil)}
	o = client.PaymentOrder.UpdateOneID(o.ID).SetExpiresAt(time.Now().Add(time.Second)).SaveX(ctx)
	stub := &usdtCancelQueryStub{paymentOrderLifecycleQueryProvider: paymentOrderLifecycleQueryProvider{key: payment.TypeBinanceUSDT}}
	stub.query = func(payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
		<-time.After(time.Until(o.ExpiresAt) + 20*time.Millisecond)
		return &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, TradeNo: "slow-query-tx", Amount: o.PayAmount, Metadata: usdtExpiryReceipt(o)}, nil
	}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, stub))
	current, err := s.VerifyOrderByOutTradeNo(ctx, o.OutTradeNo, o.UserID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusExpired, current.Status)
	require.Nil(t, current.PaidAt)
	require.True(t, PaymentOrderUSDTDetails(current).ReviewRequired)
	var receipts int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM binance_usdt_receipts`).Scan(&receipts))
	require.Zero(t, receipts)
}
