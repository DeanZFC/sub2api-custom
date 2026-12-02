-- Older versions committed a verified deposit claim before updating the order.
-- Restore that transition using its immutable receipt and exact reservation.
-- The normal fulfillment worker redeems the order's original recharge code.
WITH confirmed AS (
    UPDATE payment_orders o
    SET status = 'PAID', paid_at = r.created_at, payment_trade_no = r.transaction_id,
        failed_at = NULL, failed_reason = NULL, updated_at = NOW()
    FROM binance_usdt_receipts r
    JOIN binance_usdt_allocations a ON a.order_id = r.order_id AND a.network = r.network
    WHERE o.id = r.order_id
      AND o.payment_type = 'binance_usdt' AND o.provider_key = 'binance_usdt'
      AND o.order_type = 'balance' AND o.status IN ('PENDING', 'EXPIRED', 'CANCELLED')
      AND o.paid_at IS NULL AND o.completed_at IS NULL AND o.amount > 0 AND o.recharge_code <> ''
      AND o.failed_reason IS DISTINCT FROM 'USDT_REVIEW_REQUIRED'
      AND o.provider_snapshot->>'provider_key' = 'binance_usdt'
      AND o.provider_snapshot->>'currency' = 'USDT'
      AND NOT (o.provider_snapshot ? 'recharge_coupon_id')
      AND r.receiver_id = o.provider_snapshot->>'merchant_id' AND r.receiver_id <> ''
      AND r.network = o.provider_snapshot->>'network' AND r.network <> ''
      AND a.address = o.provider_snapshot->>'address' AND a.address <> ''
      AND a.coin = 'USDT' AND a.amount_cents = o.pay_amount * 100
      AND r.deposit_id <> '' AND r.transaction_id <> ''
      AND (o.payment_trade_no = '' OR lower(o.payment_trade_no) = r.transaction_id)
    RETURNING o.id, o.payment_trade_no
)
INSERT INTO payment_audit_logs(order_id, action, operator, detail, created_at)
SELECT id::text, 'USDT_RECEIPT_RECOVERED', 'system',
       json_build_object('tradeNo', payment_trade_no)::text, NOW()
FROM confirmed;
