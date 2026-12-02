package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

const (
	usdtRecoveryBatchSize    = 50
	usdtRecoveryAlertAttempt = 3
)

// Claim one order at a time. The durable retry time prevents a crashed worker
// or a failing order from monopolising the batch. The normal fulfillment lease
// still arbitrates with an administrator or the original confirmation path.
func (s *PaymentService) claimNextUSDTRecovery(ctx context.Context) (orderID int64, attempt int, err error) {
	rows, err := s.entClient.QueryContext(ctx, `
		WITH candidate AS (
			SELECT r.order_id
			FROM payment_orders o
			JOIN binance_usdt_receipts r ON r.order_id = o.id
			WHERE o.provider_key = 'binance_usdt' AND o.order_type = 'balance'
			  AND o.paid_at IS NOT NULL
			  AND r.transaction_id = lower(o.payment_trade_no)
			  AND r.receiver_id = o.provider_snapshot->>'merchant_id'
			  AND r.network = o.provider_snapshot->>'network'
			  AND o.failed_reason IS DISTINCT FROM $1
			  AND (o.status IN ('PAID', 'FAILED') OR
			       (o.status = 'RECHARGING' AND o.updated_at <= $2))
			  AND (r.next_recovery_at IS NULL OR r.next_recovery_at <= NOW())
			ORDER BY r.next_recovery_at NULLS FIRST, o.paid_at, o.id
			LIMIT 1 FOR UPDATE OF r SKIP LOCKED
		)
		UPDATE binance_usdt_receipts r
		SET recovery_attempts = r.recovery_attempts + 1,
		    next_recovery_at = NOW() + INTERVAL '1 minute' * LEAST(60, 1 << LEAST(r.recovery_attempts, 6))
		FROM candidate c WHERE r.order_id = c.order_id
		RETURNING r.order_id, r.recovery_attempts`, usdtReviewReason, time.Now().Add(-paymentFulfillmentLeaseDuration))
	if err != nil {
		return 0, 0, fmt.Errorf("claim USDT fulfillment recovery: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, 0, rows.Err()
	}
	err = rows.Scan(&orderID, &attempt)
	return orderID, attempt, err
}

// RecoverUSDTFulfillment uses the already claimed receipt. It needs no current
// provider credentials and can recover orders beyond the deposit lookup window.
func (s *PaymentService) RecoverUSDTFulfillment(ctx context.Context) (int, error) {
	completed := 0
	for range usdtRecoveryBatchSize {
		id, attempt, err := s.claimNextUSDTRecovery(ctx)
		if err != nil || id == 0 {
			return completed, err
		}
		if err := s.ExecuteBalanceFulfillment(ctx, id); err != nil {
			if ctx.Err() != nil {
				return completed, ctx.Err()
			}
			slog.Warn("USDT balance fulfillment retry failed", "orderID", id, "attempt", attempt, "error", err)
			if attempt >= usdtRecoveryAlertAttempt && !s.hasAuditLog(ctx, id, "USDT_FULFILLMENT_RETRY_FAILED") {
				s.writeAuditLog(ctx, id, "USDT_FULFILLMENT_RETRY_FAILED", "system", map[string]any{
					"attempt": attempt, "error": psErrMsg(err),
				})
			}
			continue
		}
		completed++
	}
	return completed, nil
}
