-- NULL means an unresolved payment keeps this allocation reserved indefinitely.
-- Persist the deadline on the allocation so deleting an order cannot release it.
ALTER TABLE binance_usdt_allocations
    ADD COLUMN IF NOT EXISTS reusable_after TIMESTAMPTZ;

CREATE OR REPLACE FUNCTION binance_usdt_reuse_deadline(o payment_orders)
RETURNS TIMESTAMPTZ LANGUAGE SQL STABLE AS $$
    SELECT CASE
        WHEN o.failed_reason IN ('USDT_DEPOSIT_CONFIRMING', 'USDT_REVIEW_REQUIRED') THEN NULL
        WHEN o.status = 'COMPLETED' AND o.paid_at IS NOT NULL AND o.completed_at IS NOT NULL
            AND EXISTS (
                SELECT 1 FROM binance_usdt_receipts r
                JOIN binance_usdt_allocations a ON a.order_id = r.order_id AND a.network = r.network
                WHERE r.order_id = o.id AND r.receiver_id = o.provider_snapshot->>'merchant_id'
                  AND r.network = o.provider_snapshot->>'network'
                  AND a.address = o.provider_snapshot->>'address'
                  AND a.amount_cents = o.pay_amount * 100
                  AND r.transaction_id = lower(o.payment_trade_no)
                  AND r.deposit_id <> '' AND r.transaction_id <> ''
            ) THEN GREATEST(o.completed_at, o.paid_at) + INTERVAL '1 hour'
        WHEN o.paid_at IS NOT NULL OR EXISTS (
            SELECT 1 FROM binance_usdt_receipts r WHERE r.order_id = o.id
        ) THEN NULL
        WHEN o.status IN ('PENDING', 'EXPIRED') THEN o.expires_at + INTERVAL '24 hours'
        WHEN o.status = 'CANCELLED' THEN o.updated_at + INTERVAL '24 hours'
        ELSE NULL
    END
$$;

-- Old allocations without an order remain held: their terminal state is unknown.
UPDATE binance_usdt_allocations a
SET reusable_after = binance_usdt_reuse_deadline(o)
FROM payment_orders o WHERE o.id = a.order_id;

CREATE OR REPLACE FUNCTION binance_usdt_sync_reuse_deadline()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.payment_type <> 'binance_usdt' THEN
        RETURN NEW;
    END IF;
    IF ROW(NEW.status, NEW.expires_at, NEW.failed_reason, NEW.paid_at, NEW.completed_at, NEW.payment_trade_no)
        IS DISTINCT FROM
       ROW(OLD.status, OLD.expires_at, OLD.failed_reason, OLD.paid_at, OLD.completed_at, OLD.payment_trade_no) THEN
        UPDATE binance_usdt_allocations
        SET reusable_after = binance_usdt_reuse_deadline(NEW)
        WHERE order_id = NEW.id;
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS binance_usdt_order_cooldown ON payment_orders;
CREATE TRIGGER binance_usdt_order_cooldown
AFTER UPDATE OF status, expires_at, failed_reason, paid_at, completed_at, payment_trade_no ON payment_orders
FOR EACH ROW EXECUTE FUNCTION binance_usdt_sync_reuse_deadline();

CREATE INDEX IF NOT EXISTS idx_binance_usdt_allocation_cooldown
    ON binance_usdt_allocations (network, address, coin, amount_cents, reusable_after);
