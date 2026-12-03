//go:build unit

package service

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func newUSDTDiscountOrder(t *testing.T, s *PaymentService, previous *dbent.PaymentOrder, base float64) (*dbent.PaymentOrder, error) {
	t.Helper()
	user := invoiceTestUser(t, s.entClient)
	req := CreateOrderRequest{UserID: user.ID, PaymentType: payment.TypeBinanceUSDT, OrderType: payment.OrderTypeBalance,
		usdtQuote: &USDTOrderDetails{Network: "BSC", Address: "receiver", CNYAmount: "66.20", CNYPayAmount: "66.20", Rate: "6.62"}}
	return s.createOrderInTx(context.Background(), req, &User{ID: user.ID}, nil, &PaymentConfig{MaxPendingOrders: 1}, 10, 66.2, 0, base, 0,
		&payment.InstanceSelection{InstanceID: *previous.ProviderInstanceID, ProviderKey: payment.TypeBinanceUSDT, Config: map[string]string{"receiverId": "123"}})
}

func recordUSDTTestReceipt(t *testing.T, db *sql.DB, orderID int64) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO binance_usdt_receipts(receiver_id,deposit_id,network,transaction_id,order_id)
		VALUES ('123',$1,'BSC',$1,$2)`, fmt.Sprintf("old-%d", orderID), orderID)
	require.NoError(t, err)
}

func TestUSDTAmountCooldownByState(t *testing.T) {
	for _, tc := range []struct {
		name, update      string
		receipt, reusable bool
	}{
		{"pending", `status='PENDING'`, false, false},
		{"cancelled within 24h", `status='CANCELLED', updated_at=NOW()-INTERVAL '23 hours'`, false, false},
		{"cancelled after 24h", `status='CANCELLED', updated_at=NOW()-INTERVAL '25 hours'`, false, true},
		{"expired within 24h", `status='EXPIRED', expires_at=NOW()-INTERVAL '23 hours'`, false, false},
		{"expired after 24h", `status='EXPIRED', expires_at=NOW()-INTERVAL '25 hours'`, false, true},
		{"expiry worker delayed", `status='PENDING', expires_at=NOW()-INTERVAL '25 hours'`, false, true},
		{"confirming past expiry", `expires_at=NOW()-INTERVAL '30 days', failed_reason='USDT_DEPOSIT_CONFIRMING'`, false, false},
		{"review past cooldown", `status='CANCELLED', updated_at=NOW()-INTERVAL '30 days', failed_reason='USDT_REVIEW_REQUIRED'`, false, false},
		{"paid not fulfilled", `status='PAID', paid_at=NOW()-INTERVAL '30 days'`, true, false},
		{"fulfillment failed", `status='FAILED', paid_at=NOW()-INTERVAL '30 days'`, true, false},
		{"completed missing receipt", `status='COMPLETED', paid_at=NOW()-INTERVAL '3 hours', completed_at=NOW()-INTERVAL '2 hours'`, false, false},
		{"completed within 1h", `status='COMPLETED', paid_at=NOW()-INTERVAL '3 hours', completed_at=NOW()-INTERVAL '30 minutes'`, true, false},
		{"completed after 1h", `status='COMPLETED', paid_at=NOW()-INTERVAL '3 hours', completed_at=NOW()-INTERVAL '2 hours'`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, db, previous := USDTLedgerTestOrder(t)
			s := &PaymentService{entClient: client}
			old, err := newUSDTDiscountOrder(t, s, previous, 10)
			require.NoError(t, err)
			require.Equal(t, 10.0, old.PayAmount)
			if tc.receipt {
				recordUSDTTestReceipt(t, db, old.ID)
			}
			_, err = db.Exec(`UPDATE payment_orders SET `+tc.update+`, payment_trade_no=$1 WHERE id=$2`, fmt.Sprintf("old-%d", old.ID), old.ID)
			require.NoError(t, err)
			// An unrelated later edit must not restart a cancellation cooldown.
			client.PaymentOrder.UpdateOneID(old.ID).SetUserNotes("edited notes").ExecX(context.Background())
			// Both allocation and its release deadline must survive order deletion.
			client.PaymentOrder.DeleteOneID(old.ID).ExecX(context.Background())
			current, err := newUSDTDiscountOrder(t, s, previous, 10)
			require.NoError(t, err)
			want := 9.99
			if tc.reusable {
				want = 10.0
			}
			require.Equal(t, want, current.PayAmount)
		})
	}
}

func TestUSDTDiscountExhaustionAndPreferredReuse(t *testing.T) {
	client, db, previous := USDTLedgerTestOrder(t)
	s := &PaymentService{entClient: client}
	var first *dbent.PaymentOrder
	for i := 0; i <= 10; i++ {
		o, err := newUSDTDiscountOrder(t, s, previous, 10)
		require.NoError(t, err)
		require.InDelta(t, 10-float64(i)/100, o.PayAmount, 1e-9)
		require.Equal(t, 10.0, o.Amount)
		require.Equal(t, "10.00", PaymentOrderUSDTDetails(o).BaseAmount)
		require.Equal(t, fmt.Sprintf("0.%02d", i), PaymentOrderUSDTDetails(o).DiscountAmount)
		if first == nil {
			first = o
		}
		client.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusCancelled).ExecX(context.Background())
	}
	_, err := newUSDTDiscountOrder(t, s, previous, 10)
	require.Equal(t, "USDT_AMOUNT_OCCUPIED", infraerrors.Reason(err))
	// Reuse the highest available amount, not a monotonic sequence of discounts.
	recordUSDTTestReceipt(t, db, first.ID)
	_, err = db.Exec(`UPDATE payment_orders SET status='COMPLETED', paid_at=NOW()-INTERVAL '3 hours',
		completed_at=NOW()-INTERVAL '2 hours', payment_trade_no=$1 WHERE id=$2`, fmt.Sprintf("old-%d", first.ID), first.ID)
	require.NoError(t, err)
	reused, err := newUSDTDiscountOrder(t, s, previous, 10)
	require.NoError(t, err)
	require.Equal(t, 10.0, reused.PayAmount)
	metadata := usdtExpiryReceipt(reused)
	metadata["deposit_id"] = fmt.Sprintf("old-%d", first.ID)
	require.Error(t, s.confirmPayment(context.Background(), reused.ID, metadata["deposit_id"], reused.PayAmount, payment.TypeBinanceUSDT, metadata), "recycling an amount must not recycle its receipt")
	require.Nil(t, client.PaymentOrder.GetX(context.Background(), reused.ID).PaidAt)

	// A genuinely new receipt can fulfill the new order exactly once.
	var credited float64
	users := &mockUserRepo{getByIDUser: &User{ID: reused.UserID}}
	users.updateBalanceFn = func(_ context.Context, userID int64, amount float64) error {
		require.Equal(t, reused.UserID, userID)
		credited += amount
		return nil
	}
	s.userRepo = users
	s.redeemService = NewRedeemService(&paymentFulfillmentRedeemRepo{}, users, nil, &paymentFulfillmentRedeemCacheStub{}, nil, client, nil, nil)
	metadata["deposit_id"] = "new-receipt"
	for range 2 {
		require.NoError(t, s.confirmPayment(context.Background(), reused.ID, "new-tx", reused.PayAmount, payment.TypeBinanceUSDT, metadata))
	}
	require.Equal(t, 10.0, credited)
	complete := client.PaymentOrder.GetX(context.Background(), reused.ID)
	require.Equal(t, OrderStatusCompleted, complete.Status)
	var deadline time.Time
	require.NoError(t, db.QueryRow(`SELECT reusable_after FROM binance_usdt_allocations WHERE order_id=$1`, reused.ID).Scan(&deadline))
	require.WithinDuration(t, complete.CompletedAt.Add(time.Hour), deadline, time.Millisecond)
}

func TestUSDTDiscountBounds(t *testing.T) {
	for _, tc := range []struct {
		base     int64
		dust     string
		min, max int64
	}{
		{1000, "0.01", 990, 1000}, {1099, "0", 1089, 1099}, {100, "", 99, 100},
		{152, "0.01", 151, 152}, // a CNY 10 quote at 6.62 has two candidates
		{99, "", 99, 99},        // less than one cent of permitted discount: original amount only
		{1000, "9.95", 996, 1000}, {1000, "9.999", 1000, 1000},
	} {
		minimum, maximum, err := usdtDiscountBounds(tc.base, tc.dust)
		require.NoError(t, err)
		require.Equal(t, tc.min, minimum)
		require.Equal(t, tc.max, maximum)
	}
	for _, dust := range []string{"invalid", "-0.01", "10.00"} {
		_, _, err := usdtDiscountBounds(1000, dust)
		require.Error(t, err)
	}
}

func TestUSDTLegacyAllocationCooldownMigration(t *testing.T) {
	client, db, old := USDTLedgerTestOrder(t)
	ctx := context.Background()
	client.PaymentOrder.UpdateOneID(old.ID).SetStatus(OrderStatusCancelled).ExecX(ctx)
	applyUSDTReuseMigration(t, db)
	var deadline time.Time
	require.NoError(t, db.QueryRow(`SELECT reusable_after FROM binance_usdt_allocations WHERE order_id=$1`, old.ID).Scan(&deadline))
	require.WithinDuration(t, time.Now().Add(24*time.Hour), deadline, 5*time.Second)
	// Never free orphaned historical reservations on a migration retry.
	client.PaymentOrder.DeleteOneID(old.ID).ExecX(ctx)
	applyUSDTReuseMigration(t, db)
	var after time.Time
	require.NoError(t, db.QueryRow(`SELECT reusable_after FROM binance_usdt_allocations WHERE order_id=$1`, old.ID).Scan(&after))
	require.Equal(t, deadline, after)
}
