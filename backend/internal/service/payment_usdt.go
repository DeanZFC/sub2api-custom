package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/provider"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const usdtReviewReason = "USDT_REVIEW_REQUIRED"
const usdtConfirmingReason = "USDT_DEPOSIT_CONFIRMING"

// Once expired, an unpaid chain order cannot be reopened by a later receipt,
// even when Binance first saw the transfer before the deadline.
func usdtOrderExpired(order *dbent.PaymentOrder, now time.Time) bool {
	return order != nil && order.PaidAt == nil &&
		(order.Status == OrderStatusExpired || !order.ExpiresAt.After(now))
}

func (s *PaymentService) expireUSDTOrder(ctx context.Context, order *dbent.PaymentOrder) (*dbent.PaymentOrder, error) {
	changed, err := s.entClient.PaymentOrder.Update().Where(
		paymentorder.IDEQ(order.ID), paymentorder.PaymentTypeEQ(payment.TypeBinanceUSDT),
		paymentorder.StatusEQ(OrderStatusPending), paymentorder.PaidAtIsNil(),
		paymentorder.ExpiresAtLTE(time.Now()),
	).SetStatus(OrderStatusExpired).Save(ctx)
	if err != nil {
		return nil, err
	}
	if changed > 0 {
		s.writeAuditLog(ctx, order.ID, "ORDER_EXPIRED", "system", map[string]any{"detail": "USDT payment deadline reached; automatic credit is closed"})
	}
	current, err := s.entClient.PaymentOrder.Get(ctx, order.ID)
	if err != nil {
		return nil, err
	}
	// A transfer still awaiting confirmation at the deadline cannot become an
	// automatic payment later. Keep that deposit visible for manual review.
	if usdtOrderExpired(current, time.Now()) && psStringValue(current.FailedReason) == usdtConfirmingReason {
		if err := s.markUSDTReview(ctx, current); err != nil {
			return nil, err
		}
		return s.entClient.PaymentOrder.Get(ctx, order.ID)
	}
	return current, nil
}

var errUSDTPostCommitFulfillment = errors.New("USDT fulfillment after confirmed payment")

type USDTCheckoutOption struct {
	ProviderID   int64  `json:"provider_id"`
	ProviderName string `json:"provider_name"`
	Rate         string `json:"rate"`
	provider.USDTNetwork
}
type USDTOrderDetails struct {
	Network         string `json:"network"`
	Address         string `json:"address"`
	ExactAmount     string `json:"exact_amount"`
	BaseAmount      string `json:"base_amount,omitempty"`
	DiscountAmount  string `json:"discount_amount,omitempty"`
	DepositDust     string `json:"-"`
	CNYAmount       string `json:"cny_amount"`
	CNYPayAmount    string `json:"cny_pay_amount"`
	Rate            string `json:"rate"`
	ReviewRequired  bool   `json:"review_required"`
	DepositDetected bool   `json:"deposit_detected,omitempty"`
}

func PaymentOrderUSDTDetails(order *dbent.PaymentOrder) *USDTOrderDetails {
	snapshot := psOrderProviderSnapshot(order)
	if snapshot == nil || snapshot.ProviderKey != payment.TypeBinanceUSDT {
		return nil
	}
	v := order.ProviderSnapshot
	return &USDTOrderDetails{
		Network:         psSnapshotStringValue(v["network"]),
		Address:         psSnapshotStringValue(v["address"]),
		ExactAmount:     decimal.NewFromFloat(order.PayAmount).StringFixed(2),
		BaseAmount:      psSnapshotStringValue(v["usdt_base_amount"]),
		DiscountAmount:  psSnapshotStringValue(v["usdt_discount_amount"]),
		DepositDust:     psSnapshotStringValue(v["usdt_deposit_dust"]),
		CNYAmount:       psSnapshotStringValue(v["cny_amount"]),
		CNYPayAmount:    psSnapshotStringValue(v["cny_pay_amount"]),
		Rate:            psSnapshotStringValue(v["usdt_cny_rate"]),
		ReviewRequired:  psStringValue(order.FailedReason) == usdtReviewReason,
		DepositDetected: psStringValue(order.FailedReason) == usdtConfirmingReason,
	}
}

// Decimal ceiling without intermediate rounding (Div rounds at finite precision).
func quoteCNYToUSDT(cny, rate string) (string, error) {
	amount, err := decimal.NewFromString(cny)
	if err != nil || !amount.IsPositive() || !amount.Equal(amount.Truncate(2)) {
		return "", fmt.Errorf("CNY amount must be positive with at most two decimals")
	}
	r, err := decimal.NewFromString(rate)
	if err != nil || !r.IsPositive() {
		return "", fmt.Errorf("invalid USDT/CNY rate")
	}
	cents, remainder := amount.Mul(decimal.NewFromInt(100)).QuoRem(r, 0)
	if remainder.IsPositive() {
		cents = cents.Add(decimal.NewFromInt(1))
	}
	if cents.GreaterThan(decimal.NewFromInt(100000000)) {
		return "", fmt.Errorf("USDT amount exceeds maximum")
	}
	return cents.Div(decimal.NewFromInt(100)).StringFixed(2), nil
}

// Fail a single unavailable channel closed without disabling Alipay checkout.
func (s *PaymentService) GetUSDTCheckoutOptions(ctx context.Context) []USDTCheckoutOption {
	options := []USDTCheckoutOption{}
	if s == nil || s.entClient == nil || s.configService == nil {
		return options
	}
	instances, err := s.entClient.PaymentProviderInstance.Query().Where(paymentproviderinstance.EnabledEQ(true), paymentproviderinstance.ProviderKeyEQ(payment.TypeBinanceUSDT)).All(ctx)
	if err != nil {
		return options
	}
	if len(instances) == 0 {
		return options
	}
	rate, err := s.GetUSDTRate(ctx)
	if err != nil {
		return options
	}
	for _, inst := range instances {
		if !payment.InstanceSupportsType(inst.SupportedTypes, payment.TypeBinanceUSDT) {
			continue
		}
		cfg, err := s.configService.decryptConfig(inst.Config)
		if err != nil {
			continue
		}
		b, err := provider.NewBinanceUSDT(strconv.FormatInt(inst.ID, 10), cfg)
		if err != nil {
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		networks, err := b.Networks(callCtx)
		cancel()
		if err != nil {
			continue
		}
		for _, n := range networks {
			options = append(options, USDTCheckoutOption{ProviderID: inst.ID, ProviderName: inst.Name, Rate: rate.Rate, USDTNetwork: n})
		}
	}
	return options
}
func (s *PaymentService) selectUSDTInstance(ctx context.Context, req CreateOrderRequest) (*payment.InstanceSelection, error) {
	if req.USDTProviderID <= 0 || req.USDTNetwork == "" {
		return nil, infraerrors.BadRequest("USDT_NETWORK_REQUIRED", "select a USDT network")
	}
	inst, err := s.entClient.PaymentProviderInstance.Get(ctx, req.USDTProviderID)
	if err != nil || !inst.Enabled || inst.ProviderKey != payment.TypeBinanceUSDT || !payment.InstanceSupportsType(inst.SupportedTypes, payment.TypeBinanceUSDT) {
		return nil, infraerrors.BadRequest("USDT_NETWORK_UNAVAILABLE", "USDT channel is unavailable")
	}
	cfg, err := s.configService.decryptConfig(inst.Config)
	if err != nil {
		return nil, err
	}
	return &payment.InstanceSelection{ConfigRevision: fmt.Sprintf("%x", sha256.Sum256([]byte(inst.Config))), InstanceID: strconv.FormatInt(inst.ID, 10), ProviderKey: inst.ProviderKey, Config: cfg, SupportedTypes: inst.SupportedTypes, PaymentMode: inst.PaymentMode}, nil
}
func (s *PaymentService) prepareUSDTQuote(ctx context.Context, req *CreateOrderRequest, sel *payment.InstanceSelection, cnyPay string) (string, float64, error) {
	rate, err := s.GetUSDTRate(ctx)
	if err != nil {
		return "", 0, err
	}
	if req.USDTRate != "" && req.USDTRate != rate.Rate {
		return "", 0, infraerrors.Conflict("USDT_RATE_CHANGED", "USDT exchange rate changed; refresh the quote and confirm again")
	}
	b, err := provider.NewBinanceUSDT(sel.InstanceID, sel.Config)
	if err != nil {
		return "", 0, err
	}
	amount, err := quoteCNYToUSDT(cnyPay, rate.Rate)
	if err != nil {
		return "", 0, err
	}
	target, err := b.PrepareDeposit(ctx, req.USDTNetwork, amount)
	if err != nil {
		return "", 0, infraerrors.ServiceUnavailable("USDT_NETWORK_UNAVAILABLE", "network unavailable or payment below minimum deposit; choose another network or amount")
	}
	req.usdtQuote = &USDTOrderDetails{Network: target.Network, Address: target.Address, ExactAmount: amount, DepositDust: target.DepositDust, CNYAmount: decimal.NewFromFloat(req.Amount).StringFixed(2), CNYPayAmount: cnyPay, Rate: rate.Rate}
	value, _ := decimal.NewFromString(amount)
	return amount, value.InexactFloat64(), nil
}

// Select the smallest available discount, in cents, capped at 1% of the
// original converted quote. Never widen the range when all amounts are held.
func usdtDiscountBounds(base int64, depositDust string) (int64, int64, error) {
	if base <= 0 || base > 100000000 {
		return 0, 0, fmt.Errorf("invalid USDT base amount")
	}
	minimum := base - base/100
	if depositDust != "" {
		dust, err := decimal.NewFromString(depositDust)
		if err != nil || dust.IsNegative() {
			return 0, 0, fmt.Errorf("invalid USDT deposit minimum")
		}
		// Binance requires strictly more than depositDust, even after discount.
		if dust.GreaterThanOrEqual(decimal.NewFromInt(base).Div(decimal.NewFromInt(100))) {
			return 0, 0, infraerrors.BadRequest("USDT_NETWORK_UNAVAILABLE", "payment below network deposit minimum")
		}
		if dustMinimum := dust.Mul(decimal.NewFromInt(100)).Floor().IntPart() + 1; dustMinimum > minimum {
			minimum = dustMinimum
		}
	}
	return minimum, base - 1, nil
}

func reserveUSDTAmount(ctx context.Context, tx *dbent.Tx, order *dbent.PaymentOrder) error {
	d := PaymentOrderUSDTDetails(order)
	if d == nil || d.Address == "" || d.Network == "" {
		return fmt.Errorf("USDT snapshot missing")
	}
	base, err := payment.AmountToMinorUnit(d.ExactAmount, "CNY")
	if err != nil {
		return err
	}
	minimum, candidate, err := usdtDiscountBounds(base, d.DepositDust)
	if err != nil {
		return err
	}
	// A separate statement ensures READ COMMITTED sees the previous allocator's
	// commit after this lock is acquired, across all instances sharing an address.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "usdt-address:"+d.Network+":"+d.Address); err != nil {
		return fmt.Errorf("lock USDT address: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT amount_cents
		FROM binance_usdt_allocations
		WHERE network=$1 AND address=$2 AND coin='USDT'
		  AND amount_cents BETWEEN $3 AND $4
		  AND (reusable_after IS NULL OR reusable_after > statement_timestamp())
		ORDER BY amount_cents DESC`, d.Network, d.Address, minimum, candidate)
	if err != nil {
		return fmt.Errorf("read USDT reservations: %w", err)
	}
	for rows.Next() {
		var held int64
		if err = rows.Scan(&held); err != nil {
			_ = rows.Close()
			return err
		}
		if held == candidate {
			candidate--
		}
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	if candidate < minimum {
		return infraerrors.Conflict("USDT_AMOUNT_OCCUPIED", "no available two-decimal payment amount within the 1% discount limit; choose another amount or network")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO binance_usdt_allocations
		(network, address, coin, amount_cents, order_id, created_at, reusable_after)
		VALUES ($1,$2,'USDT',$3,$4,$5,$6)`, d.Network, d.Address, candidate, order.ID, order.CreatedAt, order.ExpiresAt.Add(24*time.Hour))
	if err != nil {
		return fmt.Errorf("reserve USDT amount: %w", err)
	}
	amount := decimal.NewFromInt(candidate).Div(decimal.NewFromInt(100))
	snapshot := order.ProviderSnapshot
	snapshot["usdt_base_amount"] = d.ExactAmount
	snapshot["usdt_discount_amount"] = decimal.NewFromInt(base - candidate).Div(decimal.NewFromInt(100)).StringFixed(2)
	_, err = tx.PaymentOrder.UpdateOneID(order.ID).SetPayAmount(amount.InexactFloat64()).SetProviderSnapshot(snapshot).Save(ctx)
	return err
}

// Serialize per-provider capacity checks with order insertion. Limits remain CNY.
func checkUSDTInstanceLimits(ctx context.Context, tx *dbent.Tx, req CreateOrderRequest, sel *payment.InstanceSelection) error {
	if req.usdtQuote == nil {
		return fmt.Errorf("USDT quote missing")
	}
	id, err := strconv.ParseInt(sel.InstanceID, 10, 64)
	if err != nil {
		return err
	}
	inst, err := tx.PaymentProviderInstance.Query().Where(paymentproviderinstance.IDEQ(id)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if !inst.Enabled || inst.ProviderKey != payment.TypeBinanceUSDT || !payment.InstanceSupportsType(inst.SupportedTypes, payment.TypeBinanceUSDT) {
		return fmt.Errorf("USDT channel disabled")
	}
	if sel.ConfigRevision != "" && sel.ConfigRevision != fmt.Sprintf("%x", sha256.Sum256([]byte(inst.Config))) {
		return infraerrors.Conflict("USDT_NETWORK_UNAVAILABLE", "USDT configuration changed; refresh and retry")
	}
	limits, _ := pcInstanceTypeLimits(inst, payment.TypeBinanceUSDT)
	amount, err := decimal.NewFromString(req.usdtQuote.CNYPayAmount)
	if err != nil {
		return err
	}
	value := amount.InexactFloat64()
	if limits.SingleMin > 0 && value < limits.SingleMin || limits.SingleMax > 0 && value > limits.SingleMax {
		return infraerrors.BadRequest("INVALID_AMOUNT", "amount out of channel range")
	}
	if limits.DailyLimit > 0 {
		orders, err := tx.PaymentOrder.Query().Where(paymentorder.ProviderInstanceIDEQ(sel.InstanceID), paymentorder.CreatedAtGTE(psStartOfDayUTC(time.Now())), paymentorder.StatusIn(OrderStatusPending, OrderStatusPaid, OrderStatusRecharging, OrderStatusCompleted)).All(ctx)
		if err != nil {
			return err
		}
		total := amount
		for _, o := range orders {
			d := PaymentOrderUSDTDetails(o)
			if d == nil {
				return fmt.Errorf("USDT usage snapshot missing")
			}
			v, e := decimal.NewFromString(d.CNYPayAmount)
			if e != nil {
				return e
			}
			total = total.Add(v)
		}
		if total.GreaterThan(decimal.NewFromFloat(limits.DailyLimit)) {
			return infraerrors.TooManyRequests("DAILY_LIMIT_EXCEEDED", "USDT channel daily limit exceeded")
		}
	}
	return nil
}
func validateUSDTReceipt(order *dbent.PaymentOrder, metadata map[string]string) error {
	d := PaymentOrderUSDTDetails(order)
	snapshot := psOrderProviderSnapshot(order)
	if d == nil || snapshot == nil || d.ReviewRequired || metadata["currency"] != "USDT" || metadata["receiver_id"] == "" || metadata["receiver_id"] != snapshot.MerchantID || metadata["network"] != d.Network || metadata["address"] != d.Address || metadata["deposit_id"] == "" {
		return fmt.Errorf("USDT receipt identity mismatch or review required")
	}
	millis, err := strconv.ParseInt(metadata["deposit_time"], 10, 64)
	if err != nil || millis < order.CreatedAt.UnixMilli() || millis >= order.ExpiresAt.UnixMilli() {
		return fmt.Errorf("USDT deposit outside original order window")
	}
	return nil
}

// Keep the verified receipt and the PAID transition durable together. A crash
// after commit leaves all the evidence needed by the fulfillment worker.
func (s *PaymentService) confirmUSDT(ctx context.Context, oid int64, tradeNo string, paid float64, metadata map[string]string) error {
	tradeNo = strings.ToLower(strings.TrimSpace(tradeNo))
	if tradeNo == "" {
		return fmt.Errorf("USDT transaction hash missing")
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	o, err := tx.PaymentOrder.Query().Where(paymentorder.IDEQ(oid)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if o.PaymentType != payment.TypeBinanceUSDT || o.OrderType != payment.OrderTypeBalance || orderHasCoupon(o) {
		return fmt.Errorf("invalid USDT balance order")
	}
	if usdtOrderExpired(o, time.Now()) {
		if err := tx.Rollback(); err != nil {
			return err
		}
		if _, err := s.expireUSDTOrder(ctx, o); err != nil {
			return err
		}
		if err := s.markUSDTReview(ctx, o); err != nil {
			return err
		}
		return infraerrors.Conflict("USDT_ORDER_EXPIRED", "USDT order expired; payment requires manual review and will not be credited automatically")
	}
	if err := validateUSDTReceipt(o, metadata); err != nil {
		return err
	}
	if !isValidProviderAmount(paid) || paid != o.PayAmount {
		return fmt.Errorf("USDT amount must match exactly")
	}
	units, err := payment.AmountToMinorUnit(strconv.FormatFloat(paid, 'f', -1, 64), "CNY")
	if err != nil {
		return err
	}
	if (o.PaidAt != nil || o.PaymentTradeNo != "") && !strings.EqualFold(o.PaymentTradeNo, tradeNo) {
		return fmt.Errorf("USDT transaction hash differs from order")
	}
	if o.PaidAt != nil {
		// A duplicate refresh need only acknowledge the same durable receipt.
		// The original request or the recovery worker owns fulfillment.
		return verifyUSDTReceiptOwner(ctx, tx, o.ID, tradeNo, metadata, units)
	}
	switch o.Status {
	case OrderStatusPending:
	case OrderStatusCancelled:
		return infraerrors.Conflict("USDT_ORDER_CANCELLED", "USDT order cancelled; payment requires manual review and will not be credited automatically")
	default:
		return fmt.Errorf("USDT payment cannot be confirmed in status %s", o.Status)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO binance_usdt_receipts(receiver_id,deposit_id,network,transaction_id,order_id)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, metadata["receiver_id"], metadata["deposit_id"], metadata["network"], tradeNo, o.ID)
	if err != nil {
		return err
	}
	if err = verifyUSDTReceiptOwner(ctx, tx, o.ID, tradeNo, metadata, units); err != nil {
		return err
	}
	// Use database time in the atomic transition: a slow receipt query or a lock
	// wait must not admit a payment after the checkout deadline. A zero-row update
	// rolls back the receipt claim as well.
	result, err := tx.ExecContext(ctx, `UPDATE payment_orders
		SET status='PAID', payment_trade_no=$1, paid_at=statement_timestamp(),
		    failed_at=NULL, failed_reason=NULL, updated_at=statement_timestamp()
		WHERE id=$2 AND status='PENDING' AND paid_at IS NULL
		  AND expires_at > statement_timestamp()`, tradeNo, oid)
	if err != nil {
		return fmt.Errorf("update USDT order to PAID: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		if err := tx.Rollback(); err != nil {
			return err
		}
		if _, err := s.expireUSDTOrder(ctx, o); err != nil {
			return err
		}
		if err := s.markUSDTReview(ctx, o); err != nil {
			return err
		}
		return infraerrors.Conflict("USDT_ORDER_EXPIRED", "USDT order expired before payment confirmation; no automatic credit")
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := s.fulfillConfirmedPayment(ctx, o, tradeNo, paid, payment.TypeBinanceUSDT); err != nil {
		return fmt.Errorf("%w: %w", errUSDTPostCommitFulfillment, err)
	}
	return nil
}

func verifyUSDTReceiptOwner(ctx context.Context, tx *dbent.Tx, oid int64, tradeNo string, metadata map[string]string, units int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT 1 FROM binance_usdt_receipts r
		JOIN binance_usdt_allocations a ON a.order_id=r.order_id AND a.network=r.network
		WHERE r.order_id=$1 AND r.receiver_id=$2 AND r.deposit_id=$3 AND r.network=$4
		  AND r.transaction_id=$5 AND a.address=$6 AND a.coin='USDT' AND a.amount_cents=$7`,
		oid, metadata["receiver_id"], metadata["deposit_id"], metadata["network"], tradeNo, metadata["address"], units)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return err
		}
		return fmt.Errorf("USDT receipt cannot be claimed by this order")
	}
	return nil
}

func (s *PaymentService) markUSDTReview(ctx context.Context, order *dbent.PaymentOrder) error {
	changed, err := s.entClient.PaymentOrder.Update().Where(paymentorder.IDEQ(order.ID), paymentorder.Or(paymentorder.FailedReasonIsNil(), paymentorder.FailedReasonNEQ(usdtReviewReason)), paymentorder.StatusIn(OrderStatusPending, OrderStatusExpired, OrderStatusCancelled)).SetFailedReason(usdtReviewReason).Save(ctx)
	if err == nil && changed > 0 {
		s.writeAuditLog(ctx, order.ID, usdtReviewReason, payment.TypeBinanceUSDT, map[string]any{"reason": "late or ambiguous deposit; manual balance handling required"})
	}
	return err
}

// Match the provider's short history cache. This durable spacing also prevents
// staggered worker instances from checking the same orders back-to-back.
const usdtReconcileMinInterval = 10 * time.Second

func (s *PaymentService) ReconcileUSDTOrders(ctx context.Context) (int, error) {
	rows, err := s.entClient.QueryContext(ctx, `SELECT o.id
		FROM payment_orders o JOIN binance_usdt_allocations a ON a.order_id=o.id
		WHERE o.provider_key='binance_usdt' AND o.status='PENDING' AND o.paid_at IS NULL
		  AND o.expires_at>NOW() AND COALESCE(o.failed_reason,'')<>'USDT_REVIEW_REQUIRED'
		  AND (a.last_checked_at IS NULL OR a.last_checked_at <= NOW() - $1 * INTERVAL '1 second')
		ORDER BY a.last_checked_at NULLS FIRST,o.id LIMIT 100`, int64(usdtReconcileMinInterval/time.Second))
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			return count, ctx.Err()
		}
		// Claim the check atomically even if a peer selected the same row. A
		// failed/crashed check becomes eligible again after the short interval.
		result, err := s.entClient.ExecContext(ctx, `UPDATE binance_usdt_allocations
			SET last_checked_at=NOW() WHERE order_id=$1
			AND (last_checked_at IS NULL OR last_checked_at <= NOW() - $2 * INTERVAL '1 second')`, id, int64(usdtReconcileMinInterval/time.Second))
		if err != nil {
			return count, err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return count, err
		}
		if changed == 0 {
			continue
		}
		o, err := s.entClient.PaymentOrder.Get(ctx, id)
		if err != nil {
			continue
		}
		if s.reconcilePaid(ctx, o) == checkPaidResultAlreadyPaid {
			count++
		}
	}
	return count, nil
}
