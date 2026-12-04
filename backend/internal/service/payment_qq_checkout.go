package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const qqCheckoutSnapshotKey = "qq_checkout_encrypted"
const qqCheckoutTokenKind = "qq_recharge_checkout"

// The qid claim deliberately differs from ordinary resume tokens' oid claim:
// neither token can be used as the other token's capability.
type qqCheckoutClaims struct {
	Kind      string `json:"kind"`
	OrderID   int64  `json:"qid"`
	Key       string `json:"key"`
	ExpiresAt int64  `json:"exp"`
}

type qqCheckoutMaterials struct {
	UserID               int64  `json:"user_id"`
	PayURL               string `json:"pay_url,omitempty"`
	QRCode               string `json:"qr_code,omitempty"`
	ClientSecret         string `json:"client_secret,omitempty"`
	StripePublishableKey string `json:"stripe_publishable_key,omitempty"`
	IntentID             string `json:"intent_id,omitempty"`
	CountryCode          string `json:"country_code,omitempty"`
	PaymentEnv           string `json:"payment_env,omitempty"`
}

// QQCheckoutResult exposes only the fixed order's payment details. It conveys
// no login authority and cannot create orders or change their recipient.
type QQCheckoutResult struct {
	OrderID              int64             `json:"order_id"`
	Amount               float64           `json:"amount"`
	PayAmount            float64           `json:"pay_amount"`
	FeeRate              float64           `json:"fee_rate"`
	BonusAmount          float64           `json:"bonus_amount"`
	Currency             string            `json:"currency"`
	PaymentType          string            `json:"payment_type"`
	Status               string            `json:"status"`
	ExpiresAt            time.Time         `json:"expires_at"`
	PayURL               string            `json:"pay_url,omitempty"`
	QRCode               string            `json:"qr_code,omitempty"`
	ClientSecret         string            `json:"client_secret,omitempty"`
	StripePublishableKey string            `json:"stripe_publishable_key,omitempty"`
	IntentID             string            `json:"intent_id,omitempty"`
	CountryCode          string            `json:"country_code,omitempty"`
	PaymentEnv           string            `json:"payment_env,omitempty"`
	USDT                 *USDTOrderDetails `json:"usdt,omitempty"`
}

func invalidQQCheckout() error {
	return infraerrors.BadRequest("INVALID_QQ_CHECKOUT", "payment link is invalid or has expired")
}

// prepareQQCheckout persists only encrypted, order-scoped payment materials.
// The random encryption key lives inside the signed bearer token, so even a
// generic order serializer cannot disclose Stripe/Airwallex client secrets.
func (s *PaymentService) prepareQQCheckout(ctx context.Context, userID int64, result *CreateOrderResponse) (string, error) {
	resume := s.paymentResume()
	if err := resume.ensureSigningKey(); err != nil {
		return "", err
	}
	if result == nil || result.OrderID <= 0 {
		return "", invalidQQCheckout()
	}
	order, err := s.entClient.PaymentOrder.Get(ctx, result.OrderID)
	if err != nil {
		return "", err
	}
	if order.UserID != userID || order.OrderType != payment.OrderTypeBalance || !order.ExpiresAt.After(time.Now()) {
		return "", invalidQQCheckout()
	}
	material := qqCheckoutMaterials{
		UserID: userID, PayURL: strings.TrimSpace(result.PayURL), QRCode: strings.TrimSpace(result.QRCode),
		ClientSecret: result.ClientSecret, IntentID: result.IntentID, CountryCode: result.CountryCode, PaymentEnv: result.PaymentEnv,
	}
	if order.PaymentType == payment.TypeBinanceUSDT {
		// The standard USDT PayURL points to an authenticated page.
		material.PayURL = ""
		details := PaymentOrderUSDTDetails(order)
		if details == nil || details.Address == "" || details.Network == "" || details.ExactAmount == "" {
			return "", invalidQQCheckout()
		}
	} else if result.ClientSecret != "" {
		switch order.PaymentType {
		case payment.TypeStripe:
			inst, err := s.resolveSnapshotOrderProviderInstance(ctx, order, psOrderProviderSnapshot(order))
			if err != nil || inst == nil {
				return "", invalidQQCheckout()
			}
			cfg, err := s.configService.decryptConfig(inst.Config)
			if err != nil || strings.TrimSpace(cfg["publishableKey"]) == "" {
				return "", invalidQQCheckout()
			}
			material.StripePublishableKey = cfg["publishableKey"]
		case payment.TypeAirwallex:
			if material.IntentID == "" || material.CountryCode == "" || material.PaymentEnv == "" {
				return "", invalidQQCheckout()
			}
		default:
			return "", invalidQQCheckout()
		}
	} else if material.PayURL == "" && material.QRCode == "" {
		return "", invalidQQCheckout()
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	raw, err := json.Marshal(material)
	if err != nil {
		return "", err
	}
	sealed := aead.Seal(nonce, nonce, raw, []byte(strconv.FormatInt(order.ID, 10)))
	claims := qqCheckoutClaims{Kind: qqCheckoutTokenKind, OrderID: order.ID,
		Key: base64.RawURLEncoding.EncodeToString(key), ExpiresAt: order.ExpiresAt.Add(24 * time.Hour).Unix()}
	token, err := resume.createSignedToken(claims)
	if err != nil {
		return "", err
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	query := tx.PaymentOrder.Query().Where(paymentorder.IDEQ(order.ID), paymentorder.UserIDEQ(userID))
	if s.entClient.Driver().Dialect() != dialect.SQLite {
		query.ForUpdate()
	}
	current, err := query.Only(ctx)
	if err != nil {
		return "", err
	}
	snapshot := current.ProviderSnapshot
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	snapshot[qqCheckoutSnapshotKey] = base64.RawURLEncoding.EncodeToString(sealed)
	if _, err = tx.PaymentOrder.UpdateOneID(current.ID).SetProviderSnapshot(snapshot).Save(ctx); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return token, nil
}

func (s *PaymentService) GetQQCheckout(ctx context.Context, token string) (*QQCheckoutResult, error) {
	resume := s.paymentResume()
	if err := resume.ensureSigningKey(); err != nil {
		return nil, err
	}
	var claims qqCheckoutClaims
	if len(token) > 4096 || resume.parseSignedToken(strings.TrimSpace(token), &claims) != nil ||
		claims.Kind != qqCheckoutTokenKind || claims.OrderID <= 0 || claims.ExpiresAt <= time.Now().Unix() {
		return nil, invalidQQCheckout()
	}
	key, err := base64.RawURLEncoding.DecodeString(claims.Key)
	if err != nil || len(key) != 32 {
		return nil, invalidQQCheckout()
	}
	order, err := s.entClient.PaymentOrder.Get(ctx, claims.OrderID)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, invalidQQCheckout()
		}
		return nil, err
	}
	sealed, err := base64.RawURLEncoding.DecodeString(psSnapshotStringValue(order.ProviderSnapshot[qqCheckoutSnapshotKey]))
	if err != nil {
		return nil, invalidQQCheckout()
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, invalidQQCheckout()
	}
	aead, err := cipher.NewGCM(block)
	if err != nil || len(sealed) < aead.NonceSize() {
		return nil, invalidQQCheckout()
	}
	raw, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], []byte(strconv.FormatInt(order.ID, 10)))
	var material qqCheckoutMaterials
	if err != nil || json.Unmarshal(raw, &material) != nil || material.UserID != order.UserID || order.OrderType != payment.OrderTypeBalance {
		return nil, invalidQQCheckout()
	}
	// Reuse the existing verified settlement path. Never trust the browser or
	// a redirect query parameter to declare payment successful.
	if order.Status == OrderStatusPending || order.Status == OrderStatusExpired {
		s.reconcilePaid(ctx, order)
		order, err = s.entClient.PaymentOrder.Get(ctx, order.ID)
		if err != nil {
			return nil, fmt.Errorf("reload QQ payment: %w", err)
		}
		if material.UserID != order.UserID || order.OrderType != payment.OrderTypeBalance {
			return nil, invalidQQCheckout()
		}
	}
	out := &QQCheckoutResult{OrderID: order.ID, Amount: order.Amount, PayAmount: order.PayAmount,
		FeeRate: order.FeeRate, BonusAmount: order.BonusAmount, Currency: PaymentOrderCurrency(order),
		PaymentType: order.PaymentType, Status: order.Status, ExpiresAt: order.ExpiresAt}
	if order.PaymentType == payment.TypeBinanceUSDT {
		out.Currency = "USDT"
	}
	if order.Status != OrderStatusPending {
		return out, nil
	}
	if !order.ExpiresAt.After(time.Now()) {
		out.Status = OrderStatusExpired
		return out, nil
	}
	cfg, err := s.configService.GetPaymentConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled || cfg.BalanceDisabled {
		return nil, infraerrors.Forbidden("PAYMENT_DISABLED", "balance recharge is disabled")
	}
	out.PayURL, out.QRCode = material.PayURL, material.QRCode
	out.ClientSecret, out.StripePublishableKey = material.ClientSecret, material.StripePublishableKey
	out.IntentID, out.CountryCode, out.PaymentEnv = material.IntentID, material.CountryCode, material.PaymentEnv
	out.USDT = PaymentOrderUSDTDetails(order)
	if out.USDT != nil {
		out.Currency = "USDT"
	}
	return out, nil
}
