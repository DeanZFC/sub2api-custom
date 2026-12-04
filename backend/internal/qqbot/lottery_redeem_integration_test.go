//go:build integration

package qqbot

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLotteryBalanceRedemptionsNeverGrantDraws(t *testing.T) {
	ctx := context.Background()
	s, db, c, uid, _ := lotteryFixture(t, 0)
	_, err := db.Exec(`INSERT INTO redeem_codes(code,type,value,status,used_by,used_at) VALUES
 ('historical','balance',20,'used',$1,NOW()-INTERVAL '1 year'),
 ('new-redemption','balance',20,'unused',NULL,NULL)`, uid)
	require.NoError(t, err)
	for range 2 {
		state, err := s.LotteryState(ctx, uid)
		require.NoError(t, err)
		require.Zero(t, state.Earned)
		require.Zero(t, state.Remaining)
		_, err = db.Exec(`UPDATE redeem_codes SET status='used',used_by=$1,used_at=NOW() WHERE code='new-redemption'`, uid)
		require.NoError(t, err)
	}
	reply, err := s.drawLottery(ctx, c, Job{ID: "redeemed-draw", MemberID: "member", GroupID: "group"})
	require.NoError(t, err)
	require.Contains(t, reply, "抽奖次数不足")
}

func TestRechargePaymentCodesNeverDuplicateOrdersOrBypassRefunds(t *testing.T) {
	ctx := context.Background()
	_, db, _, uid, _ := lotteryFixture(t, 0)
	_, err := db.Exec(`INSERT INTO payment_orders(user_id,amount,bonus_amount,recharge_code) VALUES($1,20,5,'online')`, uid)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO redeem_codes(code,type,value,status,used_by,used_at) VALUES
 ('online','balance',20,'used',$1,NOW()),
 ('standalone','balance',5,'used',$1,NOW())`, uid)
	require.NoError(t, err)
	for _, tc := range []struct {
		name      string
		status    string
		refund    float64
		paid      bool
		completed bool
		total     float64
	}{
		{"completed", "COMPLETED", 0, true, true, 20},
		{"refund-failed", "REFUND_FAILED", 0, true, true, 20},
		{"partial-refund", "PARTIALLY_REFUNDED", 10, true, true, 12.5},
		{"refunded", "REFUNDED", 20, true, true, 5},
		{"refund-requested", "REFUND_REQUESTED", 20, true, true, 5},
		{"refunding", "REFUNDING", 20, true, true, 5},
		{"refund-pending", "REFUND_PENDING", 20, true, true, 5},
		{"pending", "PENDING", 0, false, false, 5},
		{"recharging", "RECHARGING", 0, true, false, 5},
		{"failed", "FAILED", 0, true, true, 5},
		{"missing-paid-time", "COMPLETED", 0, false, true, 5},
		{"missing-completed-time", "COMPLETED", 0, true, false, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := db.Exec(`UPDATE payment_orders SET status=$2,refund_amount=$3,
 paid_at=CASE WHEN $4 THEN NOW() ELSE NULL END,completed_at=CASE WHEN $5 THEN NOW() ELSE NULL END
 WHERE user_id=$1 AND recharge_code='online'`, uid, tc.status, tc.refund, tc.paid, tc.completed)
			require.NoError(t, err)
			total, err := rechargeSum(ctx, db, uid, nil, false)
			require.NoError(t, err)
			require.Equal(t, tc.total, total.InexactFloat64())
		})
	}
}

func TestRechargeAccumulatesOrderAndRedeemDecimalsExactly(t *testing.T) {
	ctx := context.Background()
	_, db, _, uid, _ := lotteryFixture(t, 0)
	_, err := db.Exec(`INSERT INTO payment_orders(user_id,amount) VALUES($1,0.1)`, uid)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO redeem_codes(code,type,value,status,used_by,used_at)
 VALUES('decimal','balance',0.2,'used',$1,NOW())`, uid)
	require.NoError(t, err)
	total, err := rechargeSum(ctx, db, uid, nil, false)
	require.NoError(t, err)
	require.Equal(t, 0.3, total.InexactFloat64())
}
