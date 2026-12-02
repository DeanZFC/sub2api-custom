//go:build unit

package service

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/provider"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type usdtCancelQueryStub struct {
	paymentOrderLifecycleQueryProvider
	query func(payment.OrderQueryRequest) (*payment.QueryOrderResponse, error)
}

func (p *usdtCancelQueryStub) QueryPaymentOrder(_ context.Context, q payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
	return p.query(q)
}

func TestUSDTExplicitCancellationChecksDeposits(t *testing.T) {
	ctx := context.Background()
	client := newPaymentOrderLifecycleTestClient(t)
	s := &PaymentService{entClient: client, loadBalancer: payment.NewDefaultLoadBalancer(client, nil)}
	user := invoiceTestUser(t, client)
	inst := client.PaymentProviderInstance.Create().SetName("USDT").SetProviderKey(payment.TypeBinanceUSDT).
		SetSupportedTypes(payment.TypeBinanceUSDT).SetConfig("{}").SaveX(ctx)
	instanceID := strconv.FormatInt(inst.ID, 10)
	newOrder := func() *dbent.PaymentOrder {
		o := invoiceTestOrder(t, client, user, 10)
		return client.PaymentOrder.UpdateOne(o).SetStatus(OrderStatusPending).ClearCompletedAt().
			SetPaymentType(payment.TypeBinanceUSDT).SetProviderKey(payment.TypeBinanceUSDT).
			SetProviderInstanceID(instanceID).SetProviderSnapshot(map[string]any{
			"provider_key": payment.TypeBinanceUSDT, "provider_instance_id": instanceID,
			"currency": "USDT", "merchant_id": "123", "network": "BSC", "address": "receiver",
		}).SaveX(ctx)
	}
	stub := &usdtCancelQueryStub{paymentOrderLifecycleQueryProvider: paymentOrderLifecycleQueryProvider{key: payment.TypeBinanceUSDT}}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, stub))

	o := newOrder()
	stub.query = func(q payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
		require.True(t, q.Fresh)
		return nil, errors.New("upstream temporarily unavailable")
	}
	_, err := s.CancelOrder(ctx, o.ID, user.ID)
	require.Equal(t, "USDT_VERIFICATION_UNAVAILABLE", infraerrors.Reason(err))
	require.Equal(t, OrderStatusPending, client.PaymentOrder.GetX(ctx, o.ID).Status)

	stub.query = func(q payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
		require.True(t, q.Fresh)
		return &payment.QueryOrderResponse{Status: provider.BinanceUSDTConfirming}, nil
	}
	_, err = s.CancelOrder(ctx, o.ID, user.ID)
	require.Equal(t, usdtConfirmingReason, infraerrors.Reason(err))
	require.True(t, PaymentOrderUSDTDetails(client.PaymentOrder.GetX(ctx, o.ID)).DepositDetected)
	_, err = s.AdminCancelOrder(ctx, o.ID)
	require.Equal(t, usdtConfirmingReason, infraerrors.Reason(err))

	stub.query = func(q payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
		require.False(t, q.Fresh)
		return &payment.QueryOrderResponse{Status: provider.BinanceUSDTReview}, nil
	}
	reloaded, err := s.VerifyOrderByOutTradeNo(ctx, o.OutTradeNo, user.ID)
	require.NoError(t, err)
	require.True(t, PaymentOrderUSDTDetails(reloaded).ReviewRequired)
	_, err = s.CancelOrder(ctx, o.ID, user.ID)
	require.Equal(t, usdtReviewReason, infraerrors.Reason(err))

	o = newOrder()
	stub.query = func(q payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
		require.True(t, q.Fresh)
		return &payment.QueryOrderResponse{Status: payment.ProviderStatusPending}, nil
	}
	_, err = s.CancelOrder(ctx, o.ID, user.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusCancelled, client.PaymentOrder.GetX(ctx, o.ID).Status)
}

func TestUSDTCheckPaidRequiresCommittedReceipt(t *testing.T) {
	ctx := context.Background()
	client, _, o := USDTLedgerTestOrder(t)
	repo := &paymentFulfillmentRedeemRepo{}
	users := &mockUserRepo{getByIDUser: &User{ID: o.UserID}}
	s := &PaymentService{entClient: client, loadBalancer: payment.NewDefaultLoadBalancer(client, nil),
		redeemService: NewRedeemService(repo, users, nil, nil, nil, client, nil, nil)}
	// A mismatched pre-existing code forces a fulfillment error only after confirmation.
	require.NoError(t, repo.Create(ctx, &RedeemCode{Code: o.RechargeCode, Type: RedeemTypeBalance, Value: o.Amount + 1, Status: StatusUnused}))
	metadata := map[string]string{"currency": "USDT", "receiver_id": "123", "network": "BSC", "address": "wrong",
		"deposit_id": "deposit", "deposit_time": strconv.FormatInt(o.CreatedAt.UnixMilli(), 10)}
	stub := &usdtCancelQueryStub{paymentOrderLifecycleQueryProvider: paymentOrderLifecycleQueryProvider{key: payment.TypeBinanceUSDT}}
	stub.query = func(q payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
		require.True(t, q.Fresh)
		return &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, TradeNo: "verified-tx", Amount: o.PayAmount, Metadata: metadata}, nil
	}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, stub))
	result, err := s.CancelOrder(ctx, o.ID, o.UserID)
	require.Equal(t, "USDT_VERIFICATION_UNAVAILABLE", infraerrors.Reason(err))
	require.Empty(t, result)
	require.Nil(t, client.PaymentOrder.GetX(ctx, o.ID).PaidAt)
	metadata["address"] = "receiver"
	result, err = s.CancelOrder(ctx, o.ID, o.UserID)
	require.NoError(t, err)
	require.Equal(t, checkPaidResultAlreadyPaid, result)
	reloaded := client.PaymentOrder.GetX(ctx, o.ID)
	require.NotNil(t, reloaded.PaidAt)
	require.Equal(t, OrderStatusFailed, reloaded.Status)
	require.Zero(t, client.User.GetX(ctx, o.UserID).Balance)
}

func TestUSDTCancelledOrderNeverClaimsReceipt(t *testing.T) {
	for _, cancelDuringQuery := range []bool{false, true} {
		name := "already_cancelled"
		if cancelDuringQuery {
			name = "cancelled_during_query"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			client, db, o := USDTLedgerTestOrder(t)
			s := &PaymentService{entClient: client, loadBalancer: payment.NewDefaultLoadBalancer(client, nil)}
			metadata := usdtExpiryReceipt(o)
			require.True(t, o.ExpiresAt.After(time.Now()))
			if !cancelDuringQuery {
				client.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusCancelled).ExecX(ctx)
				err := s.confirmPayment(ctx, o.ID, "cancelled-tx", o.PayAmount, payment.TypeBinanceUSDT, metadata)
				require.Equal(t, "USDT_ORDER_CANCELLED", infraerrors.Reason(err))
			}
			stub := &usdtCancelQueryStub{paymentOrderLifecycleQueryProvider: paymentOrderLifecycleQueryProvider{key: payment.TypeBinanceUSDT}}
			stub.query = func(payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
				if cancelDuringQuery {
					client.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusCancelled).ExecX(ctx)
				}
				return &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, TradeNo: "cancelled-tx", Amount: o.PayAmount, Metadata: metadata}, nil
			}
			t.Cleanup(replacePaymentProviderFactoryForTest(t, stub))
			for range 2 {
				current, err := s.VerifyOrderByOutTradeNo(ctx, o.OutTradeNo, o.UserID)
				require.NoError(t, err)
				require.Equal(t, OrderStatusCancelled, current.Status)
				require.Nil(t, current.PaidAt)
				require.Empty(t, current.PaymentTradeNo)
				require.Error(t, s.RetryFulfillment(ctx, o.ID))
			}
			var receipts int
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM binance_usdt_receipts WHERE order_id=$1`, o.ID).Scan(&receipts))
			require.Zero(t, receipts)
			require.Zero(t, client.User.GetX(ctx, o.UserID).Balance)
		})
	}
}
