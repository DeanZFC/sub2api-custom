-- Retain allocation history for receipt ownership, but only live orders reserve
-- an amount. The service serializes reservations by network/address.
-- Keep order_id unique so receipt ownership and fulfillment remain immutable.
ALTER TABLE binance_usdt_allocations
    DROP CONSTRAINT IF EXISTS binance_usdt_allocations_pkey;

CREATE INDEX IF NOT EXISTS idx_binance_usdt_allocation_amount_history
    ON binance_usdt_allocations (network, address, coin, amount_cents);
