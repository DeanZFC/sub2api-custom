# USDT on-chain recharge via a personal Binance account

This provider (`binance_usdt`) accepts a CNY balance recharge and collects USDT on-chain into a Binance account. It is the only USDT method offered for new payments. The former personal Binance Pay (`binance_pay`) implementation remains for historical order reconciliation. The on-chain provider never trades, transfers or withdraws funds.

## Configure

Enable **USDT 链上充值 / On-chain USDT** in payment settings, then create its provider instance:

- `apiKey`, `secretKey`: a Binance API key with reading permission only. Other trading, transfer and withdrawal permissions must be off. Prefer a server IP whitelist.
- `receiverId`: the account's Binance UID, checked against `/api/v3/account` before issuing payment instructions.
- The USDT/CNY buy reference rate is fetched automatically from Binance Express and cached for up to one minute. The checkout fetches the rate for validation and submits it as `usdt_rate`; a changed rate requires a fresh confirmation. Before confirmation, no USDT amount, rate or credit summary is displayed and no amount is reserved. The final quote appears in the order dialog after the create transaction commits. Rate lookup failure pauses new payments, while existing orders keep their saved rate and continue reconciliation. A legacy `usdtCnyRate` configuration is no longer used to price new orders.
- `networks`: choose BNB Smart Chain (`BSC`/BEP20), TRON (`TRX`/TRC20), Ethereum (`ETH`/ERC20), or Polygon (`MATIC`) in the admin form. The selection is stored as comma-separated Binance network codes. Only configured networks currently accepting USDT deposits are offered. A resetting address is not offered.
- All provider limits and recharge inputs are **CNY**. Existing balance conversion, bonus/discount and fee rules apply in CNY before conversion. Coupons and subscription purchases are not supported by this provider. Refunds are manual.

The user selects the provider/network explicitly. The server retrieves the receiving address from Binance; neither the user nor the frontend supplies it. A QR encodes that address only: the sender must select the displayed USDT network and exact **net** amount, paying network fees separately.

For an order with ¥10.00 payable and a rate of 6.62, the undiscounted quote is **1.52 USDT** and the first candidate is **1.52 USDT** (zero discount), followed by **1.51 USDT**. Decimal integer division rounds upward once at the cent boundary before allocation. The original CNY amount, payable CNY, rate, recipient, network, address, undiscounted USDT and allocated discount are saved in the order snapshot. The allocation discount reduces payment only; the original account credit and existing CNY bonus/fee rules are unchanged. Later rate changes do not reprice an existing order.

## New-order safeguards

The create-order endpoint has a dedicated Redis-backed limit across payment methods: **5 attempts per account per minute** and **30 attempts per public IP per minute** (IPv6 addresses share their /64 budget). Rejected or invalid attempts count too. These limits apply independently of the general panel limit and are shared by service instances. Internal/unresolved proxy addresses are excluded from the IP bucket to avoid pooling every customer; the account limit still applies. Configure trusted proxies correctly. If Redis is unavailable, only new order creation is paused; the limiter is not applied to order verification, cancellation or notifications.

The configured pending-order capacity is checked before upstream pricing or address requests, then checked again under the transaction's user lock. The early check saves upstream calls, while the transaction check prevents concurrent requests from exceeding the configured capacity. Expired pending records do not consume either check's capacity.

USDT/CNY prices must be between **5 and 9 CNY per USDT**, inclusive. Each refreshed quote must also stay within **5% of the last accepted quote**. Out-of-range or abrupt prices pause new USDT orders with `USDT_RATE_ABNORMAL` for at least 30 seconds before retry. Rejected quotes never replace the reference, and an expired quote is never served as a fallback. Existing orders keep their locked rate and can still settle. The change comparison uses the last accepted quote in the current process; absolute bounds also apply after a restart. Thresholds are defined in `payment_binance_rate.go` and should be reviewed deliberately if market conditions change.

## Ownership and late-payment limitations

On-chain USDT orders use the site's configured pending-order limit and timeout, like other payment methods. The limit is per user across methods, not site-wide. Expired pending records no longer consume capacity even before the expiry worker updates their status. Users can return to an order from their order list; its network, address, rate and final amount remain fixed.

The final USDT amount uses two decimal places. On confirmation, the server searches downward from **the undiscounted base**, taking the largest available amount within a **1% maximum discount**. A 10.00 USDT base offers 10.00 through 9.90 inclusive (11 amounts). Every new allocation searches from the top again, so 10.00 is preferred once its cooldown ends. The discount budget is rounded down to whole cents; bases below 1.00 USDT offer only their original amount because even a one-cent discount would exceed 1%. Candidates must also remain strictly above Binance's `depositDust`. When none is available, `USDT_AMOUNT_OCCUPIED` asks the customer to change amount/network or retry later; the server never widens the discount or reuses an amount that is still held.

Allocation and order creation commit atomically under a network/address advisory lock shared across provider instances. Only exact matching amounts are held; the former +/-2 USDT exclusion interval no longer applies. Concurrent users cannot receive the same held amount. The existing account/IP creation limits and pending-order limits still apply; no additional identity checks or indefinite per-user ownership are introduced.

Migration `377_binance_usdt_amount_cooldown.sql` persists `reusable_after` on each allocation and maintains it with a payment-order update trigger:

- **Completed**: reusable one hour after completion, only with a paid timestamp, completion timestamp and matching immutable receipt. Paid orders awaiting balance fulfillment, including failed fulfillment, stay held.
- **Cancelled and unpaid**: reusable 24 hours after cancellation. Unrelated order edits do not restart that cooldown.
- **Expired and unpaid**: reusable 24 hours after the original expiry, including when the expiry worker has not yet changed PENDING to EXPIRED.
- **Detected/confirming or manual review**: held indefinitely until explicitly resolved. Expiry and deletion cannot release the hold.
- Deleting an order preserves its allocation and deadline. Existing orphan allocations with unknown state stay held. Receipt history is never recycled with the amount.

The migration backfills existing order states without repricing existing orders. Migration 376 still retains allocation history and immutable receipt ownership. During deployment, stop old writers before applying the new policy: an old service version does not honor these holds.

A Binance address QR does not identify an order. These finite cooldowns reduce, but cannot eliminate, misattribution: after a cooldown, A can still send a **new transfer** using an old QR while B owns the recycled amount. This residual risk is accepted for both completed and unpaid closed orders. Transaction and deposit uniqueness prevent A's already-claimed receipt from crediting B. Closed orders never reopen automatically.

Use receiving addresses dedicated to this site. Do not share the same receiving address/network between independent databases, test and production, or other payment collection systems: this database cannot lock or recognize another system's orders. Distinct API keys on the same Binance account do not provide address isolation. Do not clear allocation history or receipt tables. Reliably identifying late payments from old orders would require per-order addresses or a payment provider that identifies each order.

## Verification and operations

New on-chain USDT orders use the site's configured payment timeout. Existing orders retain their saved deadlines. For automatic credit, both the first recorded deposit time and the server's initial payment confirmation must be strictly before the saved deadline. Unpaid `EXPIRED` and `CANCELLED` orders cannot be reopened even if their saved deadlines are still in the future. The expiry worker does not depend on Binance being available, and confirmation enforces the deadline even before the worker updates the order status.

The server polls `GET /sapi/v1/capital/deposit/hisrec` and accepts only exact USDT amount/network/address matches, external transfers (`transferType=0`) or Binance internal deposits to the same selected receiving address (`transferType=1`), success (`status=1`), and funds ready to use (`travelRuleStatus=0`). Status 0 (pending), 6 (credited but locked), and 8 (waiting for user confirmation) keep the order under observation only until the payment deadline. If the server has not confirmed payment before expiry, **no automatic balance credit is allowed**, even when the transfer was sent or first recorded before expiry. The customer must allow time for network confirmation and polling. History is read in bounded, recursively split windows so a full response page cannot silently omit ambiguity. Concurrent polls share a brief credential-specific cache.

The server claims the immutable deposit ID and normalized network/transaction hash in the same database transaction that marks the order paid. One deposit can credit one order. Binance can internally settle a withdrawal to another Binance receiving address; such a deposit has `transferType=1` and may use a descriptive `Off-chain transfer` transaction reference. These deposits retain all amount/network/address/time/status checks. Their receipt transaction key is `binance-internal:` plus SHA-256 of the receiver UID, a zero byte and the immutable deposit ID, so a descriptive transaction reference cannot collide across deposits. This does not enable arbitrary UID/Pay transfers without a matching deposit-history record. A retry after the balance has been credited finds the original used recharge code and completes the order without crediting it again. Migration `375_binance_usdt_confirm_claimed_orders.sql` repairs orders left between receipt and payment confirmation by older versions when the receipt, reservation and original order agree.

USDT receipt checks run immediately on startup and then on an independent **15-second** schedule, without waiting for the minute worker's recovery, legacy Binance Pay or other payment checks. Each pass has a 30-second context deadline, never overlaps the next pass in the same process, and is cancelled at shutdown. A separate leader lock coordinates concurrent worker instances. The database atomically spaces checks of an individual order by at least 10 seconds, including across restarts and staggered instances. Each pass rotates up to 100 eligible orders, oldest checked first. With no eligible orders, it makes no Binance requests. Normal history reads for the same credentials share the existing 10-second in-process cache across orders and networks; errors are cached too. Chain confirmation, API delays, cache age and large queues can still increase settlement latency beyond the scheduling interval.

The worker rotates unexpired pending orders only. Closed orders are no longer polled. During the hold, no new order can reserve that exact amount. Payments to closed orders require manual handling; after the hold expires, a new transfer may credit a matching active order as described above. Refreshing, reconciliation and fulfillment retries cannot revive them. An explicit cancellation checks current Binance history, bypassing the normal history cache and background spacing. A matching transfer awaiting confirmation hides payment instructions and blocks cancellation; it requires manual review if it remains unconfirmed at the deadline. Checkout also hides payment instructions for expired, cancelled and review orders. A deposit first recorded at or after the deadline, or ambiguous records, requires manual review. A query already in progress when cancellation or expiry occurs still cannot confirm payment afterward.

After receipt verification, a separate recovery step in the minute worker checks orders with a matching claimed receipt and a paid timestamp. Payments confirmed before the deadline continue balance fulfillment after it; the deadline only closes first-time payment confirmation. Recovery retries paid orders, stale recharge leases and failed fulfillment regardless of age, but excludes orders marked for manual review. Migration `374_binance_usdt_fulfillment_recovery.sql` records retry counts and deadlines across restarts. Repeated failures back off to at most one attempt per hour and appear in the order audit log under `USDT_FULFILLMENT_RETRY_FAILED`.

For manual review, the administrator sees `USDT_REVIEW_REQUIRED`, plus the original network/address/CNY/rate in the order detail and audit trail. Compare the customer's order and hash with Binance's actual deposit record before making a separate, audited balance correction or manual refund. There is no unverified “mark paid” action. Wrong-amount deposits cannot be reliably assigned to an order; users must contact support with the order number and transaction hash. Check Binance history directly for payments made after cancellation or expiry.

API documentation verified against the official Binance connector:
- https://developers.binance.com/en/docs/catalog/core-trading-wallet/api/rest-api/capital#deposit-history
- https://github.com/binance/binance-connector-python/tree/master/clients/wallet

## Local verification

Provider unit tests use an HTTP stub; service tests use an isolated PostgreSQL schema:

```sh
BINANCE_TEST_POSTGRES_DSN='postgres://postgres@127.0.0.1:PORT/binance_test?sslmode=disable' \
  go test -tags=unit ./internal/payment/... ./internal/service -run 'TestUSDT|TestBinance' -count=1
```

Never commit keys, API responses containing account data, or production connection credentials. Interface tests and simulated deposits do not establish that a real transfer has settled.
