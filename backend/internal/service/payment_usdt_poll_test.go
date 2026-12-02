//go:build unit

package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestUSDTBackgroundReconcileSpacesChecksAcrossInstances(t *testing.T) {
	client, db, order := USDTLedgerTestOrder(t)
	ctx := context.Background()
	s := &PaymentService{entClient: client, loadBalancer: payment.NewDefaultLoadBalancer(client, nil)}
	peer := &PaymentService{entClient: client, loadBalancer: payment.NewDefaultLoadBalancer(client, nil)}
	var polls atomic.Int32
	stub := &usdtCancelQueryStub{paymentOrderLifecycleQueryProvider: paymentOrderLifecycleQueryProvider{key: payment.TypeBinanceUSDT}}
	stub.query = func(q payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
		polls.Add(1)
		return &payment.QueryOrderResponse{Status: payment.ProviderStatusPending}, nil
	}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, stub))
	check := func(s *PaymentService, want int32) {
		t.Helper()
		n, err := s.ReconcileUSDTOrders(ctx)
		require.NoError(t, err)
		require.Zero(t, n)
		require.Equal(t, want, polls.Load())
	}
	check(s, 1)
	check(peer, 1)
	_, err := db.Exec(`UPDATE binance_usdt_allocations SET last_checked_at=NOW()-INTERVAL '11 seconds' WHERE order_id=$1`, order.ID)
	require.NoError(t, err)
	check(peer, 2)

	// Even if two workers selected a due order together, only one claims it.
	_, err = db.Exec(`UPDATE binance_usdt_allocations SET last_checked_at=NULL WHERE order_id=$1`, order.ID)
	require.NoError(t, err)
	start, done := make(chan struct{}), make(chan error, 8)
	for range 8 {
		go func() {
			<-start
			_, err := peer.ReconcileUSDTOrders(ctx)
			done <- err
		}()
	}
	close(start)
	for range 8 {
		require.NoError(t, <-done)
	}
	require.EqualValues(t, 3, polls.Load())

	// Shutdown/cancelled callers must not issue any more upstream requests.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = s.ReconcileUSDTOrders(cancelled)
	require.Error(t, err)
	require.EqualValues(t, 3, polls.Load())
}

func TestUSDTBackgroundReconcileSkipsClosedAndReviewOrders(t *testing.T) {
	client, db, order := USDTLedgerTestOrder(t)
	ctx := context.Background()
	s := &PaymentService{entClient: client, loadBalancer: payment.NewDefaultLoadBalancer(client, nil)}
	polls := 0
	stub := &usdtCancelQueryStub{paymentOrderLifecycleQueryProvider: paymentOrderLifecycleQueryProvider{key: payment.TypeBinanceUSDT}}
	stub.query = func(payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
		polls++
		return &payment.QueryOrderResponse{Status: payment.ProviderStatusPending}, nil
	}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, stub))
	for _, state := range []string{OrderStatusCancelled, OrderStatusExpired, OrderStatusCompleted, OrderStatusPaid, "review", "timed_out", "paid_timestamp"} {
		t.Run(state, func(t *testing.T) {
			update := client.PaymentOrder.UpdateOneID(order.ID).SetStatus(OrderStatusPending).
				SetExpiresAt(time.Now().Add(time.Minute))
			if state != "review" {
				update.ClearFailedReason()
			}
			if state != "paid_timestamp" {
				update.ClearPaidAt()
			}
			switch state {
			case "review":
				update.SetFailedReason(usdtReviewReason)
			case "timed_out":
				update.SetExpiresAt(time.Now().Add(-time.Second))
			case "paid_timestamp":
				update.SetPaidAt(time.Now())
			default:
				update.SetStatus(state)
			}
			update.ExecX(ctx)
			_, err := db.Exec(`UPDATE binance_usdt_allocations SET last_checked_at=NULL WHERE order_id=$1`, order.ID)
			require.NoError(t, err)
			n, err := s.ReconcileUSDTOrders(ctx)
			require.NoError(t, err)
			require.Zero(t, n)
			require.Zero(t, polls, "no eligible orders must mean no Binance requests")
		})
	}
	// A transfer still confirming must remain eligible until its deadline.
	client.PaymentOrder.UpdateOneID(order.ID).SetStatus(OrderStatusPending).ClearPaidAt().
		SetFailedReason(usdtConfirmingReason).SetExpiresAt(time.Now().Add(time.Minute)).ExecX(ctx)
	_, err := s.ReconcileUSDTOrders(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, polls)
}

func TestUSDTBackgroundReconcileCreditsOnce(t *testing.T) {
	client, _, order := USDTLedgerTestOrder(t)
	ctx := context.Background()
	credited := 0.0
	users := &mockUserRepo{getByIDUser: &User{ID: order.UserID}}
	users.updateBalanceFn = func(_ context.Context, _ int64, amount float64) error {
		credited += amount
		return nil
	}
	s := &PaymentService{entClient: client, userRepo: users, loadBalancer: payment.NewDefaultLoadBalancer(client, nil)}
	s.redeemService = NewRedeemService(&paymentFulfillmentRedeemRepo{}, users, nil, &paymentFulfillmentRedeemCacheStub{}, nil, client, nil, nil)
	stub := &usdtCancelQueryStub{paymentOrderLifecycleQueryProvider: paymentOrderLifecycleQueryProvider{key: payment.TypeBinanceUSDT}}
	stub.query = func(payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
		return &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, TradeNo: "polled-tx", Amount: order.PayAmount, Metadata: usdtExpiryReceipt(order)}, nil
	}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, stub))
	n, err := s.ReconcileUSDTOrders(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, order.Amount, credited)
	require.Equal(t, OrderStatusCompleted, client.PaymentOrder.GetX(ctx, order.ID).Status)
	n, err = s.ReconcileUSDTOrders(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	require.Equal(t, order.Amount, credited)
}
