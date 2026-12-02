//go:build unit

package service

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func usdtRecoveryTestService(t *testing.T) (*PaymentService, *sql.DB) {
	t.Helper()
	s, db := binancePostgresTestService(t)
	for _, name := range []string{"372_binance_usdt.sql", "374_binance_usdt_fulfillment_recovery.sql", "376_binance_usdt_reusable_amounts.sql", "377_binance_usdt_amount_cooldown.sql"} {
		migration, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = db.Exec(string(migration))
		require.NoError(t, err)
	}
	return s, db
}

func applyUSDTReuseMigration(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, name := range []string{"376_binance_usdt_reusable_amounts.sql", "377_binance_usdt_amount_cooldown.sql"} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = db.Exec(string(raw))
		require.NoError(t, err)
	}
}

// Create the durable state left by confirmation if a process stops just after
// the PAID update and before issuing a redemption.
func confirmedUSDTRecoveryOrder(t *testing.T, s *PaymentService, db *sql.DB, user *dbent.User) *dbent.PaymentOrder {
	t.Helper()
	ctx := context.Background()
	o := invoiceTestOrder(t, s.entClient, user, 1.52)
	trade := fmt.Sprintf("Tx-%d", o.ID)
	o = s.entClient.PaymentOrder.UpdateOneID(o.ID).
		SetProviderKey(payment.TypeBinanceUSDT).SetPaymentType(payment.TypeBinanceUSDT).
		SetProviderSnapshot(map[string]any{"provider_key": payment.TypeBinanceUSDT, "merchant_id": "123", "network": "BSC"}).
		SetPaymentTradeNo(trade).SetRechargeCode(fmt.Sprintf("PAY-USDT-%d", o.ID)).
		SetPaidAt(time.Now().Add(-24 * time.Hour)).ClearCompletedAt().SetStatus(OrderStatusPaid).SaveX(ctx)
	_, err := db.Exec(`INSERT INTO binance_usdt_receipts (receiver_id, deposit_id, network, transaction_id, order_id)
		VALUES ('123', $1, 'BSC', $1, $2)`, strings.ToLower(trade), o.ID)
	require.NoError(t, err)
	return o
}

func TestUSDTRecoveryCreditsOnceAfterRestart(t *testing.T) {
	s, db := usdtRecoveryTestService(t)
	ctx := context.Background()
	user := invoiceTestUser(t, s.entClient)
	paid := confirmedUSDTRecoveryOrder(t, s, db, user)
	// Expiry closes first-time confirmation, not fulfillment of a payment that
	// was durably confirmed while the checkout was still valid.
	s.entClient.PaymentOrder.UpdateOneID(paid.ID).SetExpiresAt(time.Now().Add(-23 * time.Hour)).ExecX(ctx)
	var credited float64
	users := &mockUserRepo{getByIDUser: &User{ID: user.ID}}
	users.updateBalanceFn = func(_ context.Context, _ int64, value float64) error { credited += value; return nil }
	repo := &paymentFulfillmentRedeemRepo{}
	s.redeemService = NewRedeemService(repo, users, nil, &paymentFulfillmentRedeemCacheStub{}, nil, s.entClient, nil, nil)

	type result struct {
		n   int
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			n, err := s.RecoverUSDTFulfillment(ctx)
			results <- result{n, err}
		}()
	}
	a, b := <-results, <-results
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.Equal(t, 1, a.n+b.n)
	require.Equal(t, paid.Amount, credited)
	require.Equal(t, OrderStatusCompleted, s.entClient.PaymentOrder.GetX(ctx, paid.ID).Status)

	// A second crash can leave the redemption committed but the order unfinished.
	// A live lease must still be respected; once stale, finish without more credit.
	s.entClient.PaymentOrder.UpdateOneID(paid.ID).SetStatus(OrderStatusRecharging).ClearCompletedAt().ExecX(ctx)
	_, err := db.Exec(`UPDATE binance_usdt_receipts SET next_recovery_at = NULL WHERE order_id = $1`, paid.ID)
	require.NoError(t, err)
	n, err := s.RecoverUSDTFulfillment(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	s.entClient.PaymentOrder.UpdateOneID(paid.ID).SetUpdatedAt(time.Now().Add(-2 * paymentFulfillmentLeaseDuration)).ExecX(ctx)
	NewPaymentOrderExpiryService(s, time.Minute).runOnce()
	require.Equal(t, OrderStatusCompleted, s.entClient.PaymentOrder.GetX(ctx, paid.ID).Status)
	require.Equal(t, paid.Amount, credited)
	require.Len(t, repo.useCalls, 1)
}

func TestUSDTRecoveryRequiresConfirmedEvidenceAndBacksOff(t *testing.T) {
	s, db := usdtRecoveryTestService(t)
	ctx := context.Background()
	user := invoiceTestUser(t, s.entClient)
	withoutPaidAt := confirmedUSDTRecoveryOrder(t, s, db, user)
	s.entClient.PaymentOrder.UpdateOneID(withoutPaidAt.ID).ClearPaidAt().SetStatus(OrderStatusFailed).ExecX(ctx)
	wrongHash := confirmedUSDTRecoveryOrder(t, s, db, user)
	s.entClient.PaymentOrder.UpdateOneID(wrongHash.ID).SetPaymentTradeNo("different").ExecX(ctx)
	review := confirmedUSDTRecoveryOrder(t, s, db, user)
	s.entClient.PaymentOrder.UpdateOneID(review.ID).SetFailedReason(usdtReviewReason).ExecX(ctx)
	missingReceipt := confirmedUSDTRecoveryOrder(t, s, db, user)
	_, err := db.Exec(`DELETE FROM binance_usdt_receipts WHERE order_id = $1`, missingReceipt.ID)
	require.NoError(t, err)
	n, err := s.RecoverUSDTFulfillment(ctx)
	require.NoError(t, err)
	require.Zero(t, n)

	paid := confirmedUSDTRecoveryOrder(t, s, db, user)
	// An existing inconsistent redemption cannot be credited by a retry.
	repo := &paymentFulfillmentRedeemRepo{}
	require.NoError(t, repo.Create(ctx, &RedeemCode{Code: paid.RechargeCode, Type: RedeemTypeBalance, Value: paid.Amount + 1, Status: StatusUnused}))
	users := &mockUserRepo{getByIDUser: &User{ID: user.ID}}
	var credits int
	users.updateBalanceFn = func(context.Context, int64, float64) error { credits++; return nil }
	s.redeemService = NewRedeemService(repo, users, nil, &paymentFulfillmentRedeemCacheStub{}, nil, s.entClient, nil, nil)

	for i := 1; i <= usdtRecoveryAlertAttempt; i++ {
		start := time.Now()
		n, err = s.RecoverUSDTFulfillment(ctx)
		require.NoError(t, err)
		require.Zero(t, n)
		var next time.Time
		var attempts int
		err = db.QueryRow(`SELECT recovery_attempts, next_recovery_at FROM binance_usdt_receipts WHERE order_id = $1`, paid.ID).Scan(&attempts, &next)
		require.NoError(t, err)
		require.Equal(t, i, attempts)
		require.WithinDuration(t, start.Add(time.Minute<<(i-1)), next, 5*time.Second)
		n, err = s.RecoverUSDTFulfillment(ctx)
		require.NoError(t, err)
		require.Zero(t, n)
		_, err = db.Exec(`UPDATE binance_usdt_receipts SET next_recovery_at = NOW() WHERE order_id = $1`, paid.ID)
		require.NoError(t, err)
	}
	require.True(t, s.hasAuditLog(ctx, paid.ID, "USDT_FULFILLMENT_RETRY_FAILED"))
	require.Equal(t, OrderStatusFailed, s.entClient.PaymentOrder.GetX(ctx, paid.ID).Status)
	require.Zero(t, credits)
	repo.codesByCode[paid.RechargeCode].Value = paid.Amount
	n, err = s.RecoverUSDTFulfillment(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, 1, credits)
}

// USDTLedgerTestOrder supplies an isolated database and an actual reserved order
// to external-package tests using the production redeem and user repositories.
func USDTLedgerTestOrder(t *testing.T) (*dbent.Client, *sql.DB, *dbent.PaymentOrder) {
	t.Helper()
	s, db := usdtRecoveryTestService(t)
	ctx := context.Background()
	user := invoiceTestUser(t, s.entClient)
	inst := s.entClient.PaymentProviderInstance.Create().SetName("USDT").SetProviderKey(payment.TypeBinanceUSDT).
		SetConfig("{}").SetSupportedTypes(payment.TypeBinanceUSDT).SetEnabled(true).SaveX(ctx)
	sel := &payment.InstanceSelection{InstanceID: fmt.Sprint(inst.ID), ProviderKey: payment.TypeBinanceUSDT, Config: map[string]string{"receiverId": "123"}}
	req := CreateOrderRequest{UserID: user.ID, PaymentType: payment.TypeBinanceUSDT, OrderType: payment.OrderTypeBalance,
		usdtQuote: &USDTOrderDetails{Network: "BSC", Address: "receiver", ExactAmount: "1.52", CNYAmount: "10.00", CNYPayAmount: "10.00", Rate: "6.62"}}
	o, err := s.createOrderInTx(ctx, req, &User{ID: user.ID, Email: user.Email}, nil, &PaymentConfig{}, 7.5, 10, 0, 1.52, 0, sel)
	require.NoError(t, err)
	return s.entClient, db, o
}

func TestUSDTLegacyClaimRepairPreservesReviewAndConflicts(t *testing.T) {
	client, db, o := USDTLedgerTestOrder(t)
	ctx := context.Background()
	// A split confirmation from before the provider's 23-hour reconciliation window.
	_, err := db.Exec(`UPDATE payment_orders SET created_at=NOW()-INTERVAL '48 hours',
		expires_at=NOW()-INTERVAL '47 hours', status='EXPIRED' WHERE id=$1`, o.ID)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO binance_usdt_receipts(receiver_id,deposit_id,network,transaction_id,order_id)
		VALUES('123','legacy-deposit','BSC','legacy-tx',$1)`, o.ID)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("375_binance_usdt_confirm_claimed_orders.sql")
	require.NoError(t, err)
	run := func() {
		t.Helper()
		_, err := db.Exec(string(migration))
		require.NoError(t, err)
	}
	client.PaymentOrder.UpdateOneID(o.ID).SetFailedReason(usdtReviewReason).ExecX(ctx)
	run()
	require.Nil(t, client.PaymentOrder.GetX(ctx, o.ID).PaidAt)
	client.PaymentOrder.UpdateOneID(o.ID).ClearFailedReason().SetPayAmount(1.53).ExecX(ctx)
	run()
	require.Nil(t, client.PaymentOrder.GetX(ctx, o.ID).PaidAt)
	client.PaymentOrder.UpdateOneID(o.ID).SetPayAmount(o.PayAmount).SetPaymentTradeNo("other").ExecX(ctx)
	run()
	require.Nil(t, client.PaymentOrder.GetX(ctx, o.ID).PaidAt)
	client.PaymentOrder.UpdateOneID(o.ID).SetPaymentTradeNo("").ExecX(ctx)
	run()
	paid := client.PaymentOrder.GetX(ctx, o.ID)
	require.Equal(t, OrderStatusPaid, paid.Status)
	require.Equal(t, "legacy-tx", paid.PaymentTradeNo)
	require.NotNil(t, paid.PaidAt)
	run()
	require.Equal(t, paid.PaidAt, client.PaymentOrder.GetX(ctx, o.ID).PaidAt)
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM payment_audit_logs WHERE order_id=$1 AND action='USDT_RECEIPT_RECOVERED'`, fmt.Sprint(o.ID)).Scan(&n))
	require.Equal(t, 1, n)
	require.Zero(t, client.User.GetX(ctx, o.UserID).Balance)
}
