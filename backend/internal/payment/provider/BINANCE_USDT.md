# USDT on-chain recharge via a personal Binance account

This provider (`binance_usdt`) is separate from personal Binance Pay (`binance_pay`). It accepts a CNY balance recharge and collects USDT on-chain. It never trades, transfers or withdraws funds.

## Configure

Enable **USDT 链上充值 / On-chain USDT** in payment settings, then create its provider instance:

- `apiKey`, `secretKey`: a Binance API key with reading permission only. Other trading, transfer and withdrawal permissions must be off. Prefer a server IP whitelist.
- `receiverId`: the account's Binance UID, checked against `/api/v3/account` before issuing payment instructions.
- `usdtCnyRate`: the site's fixed exchange rate, expressed as CNY per USDT. No default or live market rate is invented. Supports up to eight decimal places.
- `networks`: comma-separated Binance network codes: `BSC`, `MATIC`, `TRX`, `ETH`. Only configured networks currently accepting USDT deposits are offered. A resetting address is not offered.
- All provider limits and recharge inputs are **CNY**. Existing balance conversion, bonus/discount and fee rules apply in CNY before conversion. Coupons and subscription purchases are not supported by this provider. Refunds are manual.

The user selects the provider/network explicitly. The server retrieves the receiving address from Binance; neither the user nor the frontend supplies it. A QR encodes that address only: the sender must select the displayed USDT network and exact **net** amount, paying network fees separately.

For an order with ¥10.00 payable and a rate of 6.62, the final payment is **1.52 USDT**. ¥6.62 is exactly **1.00 USDT**. Decimal integer division rounds upward once at the cent boundary. The original CNY amount, payable CNY, rate, recipient, network and address are saved in the order snapshot. Later rate changes do not reprice an existing order.

## Ownership and late-payment limitations

Each user can have one unexpired pending on-chain USDT order. Another checkout opens that order with its original network, address, rate and final amount. Users can return to it from their order list. To change the amount or network, cancel the original order or wait for it to expire. If historical data contains multiple pending orders, the checkout resumes one at a time.

The final USDT amount is quoted to two decimal places. On the same network and receiving address, the minimum separation from orders created in the last 23 hours is **2.01 USDT**. For example, a 15.11 USDT order protects every amount from 13.11 through 17.11 inclusive. The server checks and reserves the amount in one transaction across provider instances sharing the database. Cancellation, expiry and successful settlement all preserve this interval until 23 hours after creation. A conflict lets the customer choose another recharge amount or network.

**The exact two-decimal amount remains reserved permanently**, including after order deletion. Migration `372_binance_usdt.sql` stores this reservation. The 23-hour limit applies only to surrounding amounts. A payment to an old QR can arrive long after its order expired.

Use receiving addresses dedicated to this site. Do not share the same receiving address/network between independent databases, test and production, or other payment collection systems: this database cannot lock another system's orders. Distinct API keys on the same Binance account do not provide address isolation. Do not clear reservation/receipt tables. Scalable repeated amounts require a different address-allocation or merchant-order solution.

## Verification and operations

New on-chain USDT orders expire **15 minutes after creation**, independently of the general payment timeout. Existing orders retain their saved deadlines. Both the first recorded deposit time and the server's initial payment confirmation must be strictly before the saved deadline. An unpaid order in `EXPIRED` status cannot be reopened even if its saved deadline is still in the future. The expiry worker does not depend on Binance being available, and confirmation enforces the deadline even before the worker updates the order status.

The server polls `GET /sapi/v1/capital/deposit/hisrec` and accepts only exact USDT amount/network/address matches, external transfers (`transferType=0`), success (`status=1`), and funds ready to use (`travelRuleStatus=0`). Status 0 (pending), 6 (credited but locked), and 8 (waiting for user confirmation) keep the order under observation only until the payment deadline. If the server has not confirmed payment before expiry, **no automatic balance credit is allowed**, even when the transfer was sent or first recorded before expiry. The customer must allow time for network confirmation and polling. History is read in bounded, recursively split windows so a full response page cannot silently omit ambiguity. Concurrent polls share a brief credential-specific cache.

The server claims the immutable deposit ID and normalized network/transaction hash in the same database transaction that marks the order paid. One deposit can credit one order. A retry after the balance has been credited finds the original used recharge code and completes the order without crediting it again. Migration `375_binance_usdt_confirm_claimed_orders.sql` repairs orders left between receipt and payment confirmation by older versions when the receipt, reservation and original order agree.

The worker rotates recent pending, cancelled and expired orders for 23 hours. Late deposits and confirmations are flagged for manual review; refreshing, reconciliation and fulfillment retries cannot revive an unpaid expired order. An explicit cancellation checks current Binance history. A matching transfer awaiting confirmation hides payment instructions and blocks cancellation; it requires manual review if it remains unconfirmed at the deadline. Checkout also hides payment instructions for expired, cancelled and review orders. A deposit first recorded at or after the deadline, ambiguous records or a verification request older than 23 hours requires manual review. Expiry preserves all amount reservations: reusing the exact amount on a shared address would still let an old customer's late payment match a new order.

After receipt verification, a separate recovery step in the minute worker checks orders with a matching claimed receipt and a paid timestamp. Payments confirmed before the deadline continue balance fulfillment after it; the deadline only closes first-time payment confirmation. Recovery retries paid orders, stale recharge leases and failed fulfillment, including paid orders older than the 23-hour deposit lookup window. Migration `374_binance_usdt_fulfillment_recovery.sql` records retry counts and deadlines across restarts. Repeated failures back off to at most one attempt per hour and appear in the order audit log under `USDT_FULFILLMENT_RETRY_FAILED`.

For manual review, the administrator sees `USDT_REVIEW_REQUIRED` plus the original network/address/CNY/rate in the order detail and audit trail. Compare the customer's order and hash with Binance's actual deposit record before making a separate, audited balance correction or manual refund. There is no automatic release or unverified “mark paid” action. Wrong-amount deposits cannot be reliably assigned to an order; users must contact support with the order number and transaction hash. Check Binance history directly for deposits beyond the automatic 23-hour window.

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
