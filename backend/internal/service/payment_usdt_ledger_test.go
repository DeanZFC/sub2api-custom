//go:build unit

package service_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/ent/redeemcode"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUSDTLedgerDuplicateNotificationsAndInterruptedFulfillment(t *testing.T) {
	ctx := context.Background()
	client, db, o := service.USDTLedgerTestOrder(t)
	startBalance := client.User.GetX(ctx, o.UserID)
	newService := func() *service.PaymentService {
		users := repository.NewUserRepository(client, db)
		redeem := service.NewRedeemService(repository.NewRedeemCodeRepository(client), users, nil, nil, nil, client, nil, nil)
		return service.NewPaymentService(client, payment.NewRegistry(), nil, redeem, nil, nil, users, nil, nil)
	}
	svc := newService()
	notification := &payment.PaymentNotification{
		OrderID: o.OutTradeNo, TradeNo: "USDT-Hash", Amount: o.PayAmount, Status: payment.NotificationStatusSuccess,
		Metadata: map[string]string{"receiver_id": "123", "currency": "USDT", "network": "BSC", "address": "receiver",
			"deposit_id": "deposit-id", "deposit_time": fmt.Sprint(o.CreatedAt.UnixMilli())},
	}
	notify := func() error { return svc.HandlePaymentNotification(ctx, notification, payment.TypeBinanceUSDT) }
	race := func(f func(int) error) []error {
		const workers = 16
		start, done := make(chan struct{}), make(chan error, workers)
		for i := range workers {
			go func() {
				<-start
				done <- f(i)
			}()
		}
		close(start)
		errs := make([]error, workers)
		for i := range errs {
			errs[i] = <-done
		}
		return errs
	}
	assertLedger := func(credit float64, receipts int) {
		t.Helper()
		account := client.User.GetX(ctx, o.UserID)
		require.Equal(t, startBalance.Balance+credit, account.Balance)
		require.Equal(t, startBalance.TotalRecharged+credit, account.TotalRecharged)
		var count int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM binance_usdt_receipts WHERE order_id=$1`, o.ID).Scan(&count))
		require.Equal(t, receipts, count)
	}

	// Force the order update to fail after the receipt insert.
	_, err := db.Exec(`CREATE FUNCTION fail_order_transition() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'simulated process failure at %', NEW.status; END $$;
		CREATE TRIGGER fail_payment BEFORE UPDATE ON payment_orders FOR EACH ROW
		WHEN (NEW.status='PAID') EXECUTE FUNCTION fail_order_transition()`)
	require.NoError(t, err)
	require.ErrorContains(t, notify(), "simulated process failure at PAID")
	assertLedger(0, 0)
	require.Nil(t, client.PaymentOrder.GetX(ctx, o.ID).PaidAt)
	client.PaymentOrder.UpdateOneID(o.ID).SetStatus(service.OrderStatusFailed).ExecX(ctx)
	require.Error(t, notify(), "an unpaid FAILED order is ineligible")
	assertLedger(0, 0)
	client.PaymentOrder.UpdateOneID(o.ID).SetStatus(service.OrderStatusPending).ExecX(ctx)

	// Let redemption commit, but stop before COMPLETED can be written.
	_, err = db.Exec(`DROP TRIGGER fail_payment ON payment_orders;
		CREATE TRIGGER fail_completion BEFORE UPDATE ON payment_orders FOR EACH ROW
		WHEN (NEW.status='COMPLETED') EXECUTE FUNCTION fail_order_transition()`)
	require.NoError(t, err)
	var failures int
	for _, err := range race(func(int) error { return notify() }) {
		if err != nil {
			require.ErrorContains(t, err, "simulated process failure at COMPLETED")
			failures++
		}
	}
	require.Equal(t, 1, failures)
	assertLedger(o.Amount, 1)
	interrupted := client.PaymentOrder.GetX(ctx, o.ID)
	require.NotNil(t, interrupted.PaidAt)
	require.Equal(t, service.OrderStatusFailed, interrupted.Status)
	require.Equal(t, "usdt-hash", interrupted.PaymentTradeNo)
	_, err = db.Exec(`DROP TRIGGER fail_completion ON payment_orders`)
	require.NoError(t, err)

	// Recreate the service and race repeated notifications with recovery workers.
	svc = newService()
	errs := race(func(i int) error {
		if i%2 == 0 {
			return notify()
		}
		_, err := svc.RecoverUSDTFulfillment(ctx)
		return err
	})
	for _, err := range errs {
		require.NoError(t, err)
	}
	assertLedger(o.Amount, 1)
	require.Equal(t, service.OrderStatusCompleted, client.PaymentOrder.GetX(ctx, o.ID).Status)
	code := client.RedeemCode.Query().Where(redeemcode.CodeEQ(o.RechargeCode)).OnlyX(ctx)
	require.Equal(t, o.UserID, *code.UsedBy)
	require.Equal(t, service.StatusUsed, code.Status)
	require.Equal(t, o.Amount, code.Value)
}
