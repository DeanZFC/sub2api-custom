-- No expiry-driven recycling: an old QR/address can still be paid after timeout.
-- These tombstones survive order deletion and successful payment as well.
CREATE TABLE IF NOT EXISTS binance_usdt_allocations (
    network TEXT NOT NULL,
    address TEXT NOT NULL,
    coin TEXT NOT NULL CHECK (coin = 'USDT'),
    amount_cents BIGINT NOT NULL CHECK (amount_cents > 0),
    order_id BIGINT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_checked_at TIMESTAMPTZ,
    PRIMARY KEY (network, address, coin, amount_cents)
);
CREATE TABLE IF NOT EXISTS binance_usdt_receipts (
    receiver_id TEXT NOT NULL,
    deposit_id TEXT NOT NULL,
    network TEXT NOT NULL,
    transaction_id TEXT NOT NULL,
    order_id BIGINT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (receiver_id, deposit_id),
    UNIQUE (network, transaction_id)
);
