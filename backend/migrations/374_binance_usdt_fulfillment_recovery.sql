-- Existing receipts are immediately eligible if their paid order needs fulfillment.
ALTER TABLE binance_usdt_receipts
    ADD COLUMN IF NOT EXISTS recovery_attempts INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS next_recovery_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_payment_orders_usdt_fulfillment_recovery
    ON payment_orders (paid_at, id)
    WHERE provider_key = 'binance_usdt' AND order_type = 'balance' AND paid_at IS NOT NULL
      AND status IN ('PAID', 'FAILED', 'RECHARGING');
