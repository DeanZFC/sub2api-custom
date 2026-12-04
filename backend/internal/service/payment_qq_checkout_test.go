//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func qqCheckoutFixture(t *testing.T, method string) (*PaymentService, *dbent.PaymentOrder, *CreateOrderResponse) {
	t.Helper()
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	user := client.User.Create().SetEmail("checkout@example.test").SetPasswordHash("test").SaveX(ctx)
	snapshot := map[string]any{"currency": "CNY"}
	result := &CreateOrderResponse{PayAmount: 50, Currency: "CNY", QRCode: "weixin://test-only"}
	if method == payment.TypeStripe {
		instance := client.PaymentProviderInstance.Create().SetName("Stripe").SetProviderKey(payment.TypeStripe).
			SetConfig(`{"publishableKey":"pk_test_only","currency":"USD"}`).SetSupportedTypes("card").SetEnabled(true).SaveX(ctx)
		snapshot["provider_key"], snapshot["provider_instance_id"], snapshot["currency"] = payment.TypeStripe, strconv.FormatInt(instance.ID, 10), "USD"
		result.Currency, result.ClientSecret, result.QRCode = "USD", "pi_test_secret_order_only", ""
	}
	if method == payment.TypeBinanceUSDT {
		snapshot["provider_key"], snapshot["network"], snapshot["address"] = payment.TypeBinanceUSDT, "BSC", "test-deposit-address"
		snapshot["cny_amount"], snapshot["cny_pay_amount"], snapshot["usdt_cny_rate"] = "50.00", "50.00", "7.00"
		result.PayAmount, result.Currency, result.PayURL = 7.15, "USDT", "/payment/usdt?order_id=1"
	}
	order := client.PaymentOrder.Create().SetUserID(user.ID).SetUserEmail(user.Email).SetUserName("private-name").
		SetAmount(25).SetPayAmount(result.PayAmount).SetRechargeCode("test-recharge").SetPaymentType(method).
		SetPaymentTradeNo("").SetClientIP("127.0.0.1").SetSrcHost("site.example.test").
		SetProviderSnapshot(snapshot).SetExpiresAt(time.Now().Add(time.Hour)).SaveX(ctx)
	result.OrderID, result.ExpiresAt = order.ID, order.ExpiresAt
	settings := &paymentConfigSettingRepoStub{values: map[string]string{SettingPaymentEnabled: "true"}}
	svc := &PaymentService{entClient: client, registry: payment.NewRegistry(), providersLoaded: true,
		configService: &PaymentConfigService{entClient: client, settingRepo: settings},
		resumeService: NewPaymentResumeService([]byte("test-only-signing-key")),
		// Empty provider config ensures no external queries can be made in these tests.
		loadBalancer: &captureLoadBalancer{}}
	return svc, order, result
}

func TestQQCheckoutTokenBindsOrderAndHidesStoredSecrets(t *testing.T) {
	ctx := context.Background()
	svc, order, result := qqCheckoutFixture(t, payment.TypeStripe)
	token, err := svc.prepareQQCheckout(ctx, order.UserID, result)
	require.NoError(t, err)
	require.Less(t, len(token), 500)
	stored := svc.entClient.PaymentOrder.GetX(ctx, order.ID)
	raw, err := json.Marshal(stored.ProviderSnapshot)
	require.NoError(t, err)
	require.NotContains(t, string(raw), result.ClientSecret)
	require.NotContains(t, string(raw), "pk_test_only")
	body, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[0])
	require.NoError(t, err)
	require.NotContains(t, string(body), "user_id")
	require.NotContains(t, string(body), "private-name")
	require.NotContains(t, string(body), result.ClientSecret)
	checkout, err := svc.GetQQCheckout(ctx, token)
	require.NoError(t, err)
	require.Equal(t, order.ID, checkout.OrderID)
	require.Equal(t, result.ClientSecret, checkout.ClientSecret)
	require.Equal(t, "pk_test_only", checkout.StripePublishableKey)
	require.Equal(t, "USD", checkout.Currency)
	require.Equal(t, 25.0, checkout.Amount)
	require.Equal(t, 50.0, checkout.PayAmount)

	_, err = svc.paymentResume().ParseToken(token)
	require.Error(t, err, "QQ capability must not become a normal order resume token")
	legacy, err := svc.paymentResume().CreateToken(ResumeTokenClaims{OrderID: order.ID})
	require.NoError(t, err)
	_, err = svc.GetQQCheckout(ctx, legacy)
	require.Error(t, err)
	_, err = svc.GetQQCheckout(ctx, token+"tampered")
	require.Error(t, err)

	var claims qqCheckoutClaims
	require.NoError(t, svc.paymentResume().parseSignedToken(token, &claims))
	for _, change := range []func(*qqCheckoutClaims){
		func(c *qqCheckoutClaims) { c.Kind = "other-purpose" },
		func(c *qqCheckoutClaims) { c.ExpiresAt = time.Now().Add(-time.Second).Unix() },
		func(c *qqCheckoutClaims) { c.Key = base64.RawURLEncoding.EncodeToString(make([]byte, 32)) },
	} {
		mutated := claims
		change(&mutated)
		invalid, err := svc.paymentResume().createSignedToken(mutated)
		require.NoError(t, err)
		_, err = svc.GetQQCheckout(ctx, invalid)
		require.Error(t, err)
	}
	other := svc.entClient.User.Create().SetEmail("other@example.test").SetPasswordHash("test").SaveX(ctx)
	svc.entClient.PaymentOrder.UpdateOneID(order.ID).SetUserID(other.ID).ExecX(ctx)
	_, err = svc.GetQQCheckout(ctx, token)
	require.Error(t, err, "token cannot follow an order reassigned to another account")
}

func TestQQCheckoutRejectsCrossOrderCiphertext(t *testing.T) {
	ctx := context.Background()
	svc, order, result := qqCheckoutFixture(t, payment.TypeWxpay)
	token, err := svc.prepareQQCheckout(ctx, order.UserID, result)
	require.NoError(t, err)
	stored := svc.entClient.PaymentOrder.GetX(ctx, order.ID)
	other := svc.entClient.PaymentOrder.Create().SetUserID(order.UserID).SetUserEmail(order.UserEmail).SetUserName(order.UserName).
		SetAmount(90).SetPayAmount(90).SetRechargeCode("other").SetPaymentType(payment.TypeWxpay).
		SetPaymentTradeNo("").SetClientIP("").SetSrcHost("").SetProviderSnapshot(stored.ProviderSnapshot).
		SetExpiresAt(time.Now().Add(time.Hour)).SaveX(ctx)
	var claims qqCheckoutClaims
	require.NoError(t, svc.paymentResume().parseSignedToken(token, &claims))
	claims.OrderID = other.ID
	crossOrder, err := svc.paymentResume().createSignedToken(claims)
	require.NoError(t, err)
	_, err = svc.GetQQCheckout(ctx, crossOrder)
	require.Error(t, err, "even a signed token cannot copy a ciphertext to another order")
}

func TestQQCheckoutClosedOrdersNeverReturnPaymentMaterials(t *testing.T) {
	for _, status := range []string{OrderStatusCompleted, OrderStatusPaid, OrderStatusCancelled, OrderStatusFailed, OrderStatusExpired, "deadline"} {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			svc, order, result := qqCheckoutFixture(t, payment.TypeStripe)
			token, err := svc.prepareQQCheckout(ctx, order.UserID, result)
			require.NoError(t, err)
			update := svc.entClient.PaymentOrder.UpdateOneID(order.ID)
			if status == "deadline" {
				update.SetExpiresAt(time.Now().Add(-time.Minute))
			} else {
				update.SetStatus(status)
			}
			update.ExecX(ctx)
			checkout, err := svc.GetQQCheckout(ctx, token)
			require.NoError(t, err)
			if status == "deadline" {
				require.Equal(t, OrderStatusExpired, checkout.Status)
			} else {
				require.Equal(t, status, checkout.Status)
			}
			require.Empty(t, checkout.PayURL)
			require.Empty(t, checkout.QRCode)
			require.Empty(t, checkout.ClientSecret)
			require.Empty(t, checkout.StripePublishableKey)
			require.Nil(t, checkout.USDT)
		})
	}
}

func TestQQCheckoutUSDTKeepsExactAmountAndCurrencyAfterCompletion(t *testing.T) {
	ctx := context.Background()
	svc, order, result := qqCheckoutFixture(t, payment.TypeBinanceUSDT)
	token, err := svc.prepareQQCheckout(ctx, order.UserID, result)
	require.NoError(t, err)
	checkout, err := svc.GetQQCheckout(ctx, token)
	require.NoError(t, err)
	require.Empty(t, checkout.PayURL, "internal authenticated USDT route is never emitted")
	require.Equal(t, "BSC", checkout.USDT.Network)
	require.Equal(t, "7.15", checkout.USDT.ExactAmount)
	require.Equal(t, "50.00", checkout.USDT.CNYAmount)
	require.Equal(t, "USDT", checkout.Currency)
	svc.entClient.PaymentOrder.UpdateOneID(order.ID).SetStatus(OrderStatusCompleted).ExecX(ctx)
	checkout, err = svc.GetQQCheckout(ctx, token)
	require.NoError(t, err)
	require.Equal(t, "USDT", checkout.Currency)
	require.Equal(t, 7.15, checkout.PayAmount)
	require.Nil(t, checkout.USDT)
}

func TestQQCheckoutHonorsRechargeDisabled(t *testing.T) {
	ctx := context.Background()
	svc, order, result := qqCheckoutFixture(t, payment.TypeWxpay)
	token, err := svc.prepareQQCheckout(ctx, order.UserID, result)
	require.NoError(t, err)
	svc.configService.settingRepo.(*paymentConfigSettingRepoStub).values[SettingBalancePayDisabled] = "true"
	_, err = svc.GetQQCheckout(ctx, token)
	require.Error(t, err)
}

func TestQQRechargeCreatesUsableQRWithoutReusingCreditedAmount(t *testing.T) {
	ctx := context.Background()
	var calls int
	var unusable bool
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/mapi.php", r.URL.Path)
		calls++
		if unusable {
			_, _ = w.Write([]byte(`{"code":1}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":1,"qrcode":"weixin://mock-qr-only"}`))
	}))
	defer gateway.Close()
	client := newPaymentConfigServiceTestClient(t)
	user := client.User.Create().SetEmail("qq@example.test").SetPasswordHash("test").SetUsername("qq-user").SaveX(ctx)
	providerConfig, err := json.Marshal(map[string]string{"pid": "test", "pkey": "test-only", "apiBase": gateway.URL,
		"notifyUrl": "https://site.example.test/notify", "returnUrl": "https://site.example.test/payment/result"})
	require.NoError(t, err)
	client.PaymentProviderInstance.Create().SetName("Mock QR").SetProviderKey(payment.TypeEasyPay).
		SetConfig(string(providerConfig)).SetSupportedTypes("alipay").SetEnabled(true).SaveX(ctx)
	settings := &paymentConfigSettingRepoStub{values: map[string]string{SettingPaymentEnabled: "true", SettingMaxRechargeAmount: "0",
		SettingBalanceRechargeMult: "0.5", SettingKeyFrontendURL: "https://site.example.test"}}
	configService := &PaymentConfigService{entClient: client, settingRepo: settings}
	svc := &PaymentService{entClient: client, configService: configService, registry: payment.NewRegistry(),
		loadBalancer: payment.NewDefaultLoadBalancer(client, nil), resumeService: NewPaymentResumeService([]byte("test-only-signing-key")),
		userRepo: &mockUserRepo{getByIDUser: &User{ID: user.ID, Email: user.Email, Username: user.Username, Status: "active"}}}
	adapter := &qqBotRecharge{payments: svc, settings: &SettingService{settingRepo: settings, cfg: &config.Config{}}}
	options, err := adapter.RechargeOptions(ctx)
	require.NoError(t, err)
	require.Len(t, options.Methods, 1, "enabled instance works without legacy EnabledTypes")
	require.Equal(t, 0.0, options.MaxAmount)
	first, err := adapter.CreateRechargeLink(ctx, user.ID, 100, "alipay")
	require.NoError(t, err)
	second, err := adapter.CreateRechargeLink(ctx, user.ID, 50, "alipay")
	require.NoError(t, err)
	require.NotEqual(t, first.OrderID, second.OrderID)
	require.Equal(t, 100.0, first.PayAmount)
	require.Equal(t, 50.0, second.PayAmount)
	require.Equal(t, "CNY", second.Currency)
	require.Equal(t, 2, calls)
	firstOrder := client.PaymentOrder.GetX(ctx, first.OrderID)
	require.Equal(t, 50.0, firstOrder.Amount)
	secondOrder := client.PaymentOrder.GetX(ctx, second.OrderID)
	require.Equal(t, 25.0, secondOrder.Amount)
	parsed, err := url.Parse(second.URL)
	require.NoError(t, err)
	require.Equal(t, "/payment/qq", parsed.Path)
	require.Empty(t, parsed.RawQuery)
	fragment, err := url.ParseQuery(parsed.Fragment)
	require.NoError(t, err)
	require.NotEmpty(t, fragment.Get("token"))
	require.Contains(t, secondOrder.ProviderSnapshot, qqCheckoutSnapshotKey)
	require.Contains(t, *secondOrder.QrCode, "weixin://mock-qr-only")
	// Configuration failures are rejected before another provider/order call.
	settings.values[SettingKeyFrontendURL] = "javascript:bad"
	_, err = adapter.CreateRechargeLink(ctx, user.ID, 10, "alipay")
	require.Error(t, err)
	require.Equal(t, 2, calls)
	require.Equal(t, 2, client.PaymentOrder.Query().CountX(ctx))
	settings.values[SettingKeyFrontendURL] = "https://site.example.test"
	svc.resumeService = NewPaymentResumeService(nil)
	_, err = adapter.CreateRechargeLink(ctx, user.ID, 10, "alipay")
	require.Error(t, err)
	require.Equal(t, 2, calls, "missing signing key must not create a gateway order")
	svc.resumeService = NewPaymentResumeService([]byte("test-only-signing-key"))
	settings.values[SettingBalancePayDisabled] = "true"
	_, err = adapter.CreateRechargeLink(ctx, user.ID, 10, "alipay")
	require.Error(t, err)
	require.Equal(t, 2, calls, "disabled recharge must not create a gateway order")
	settings.values[SettingBalancePayDisabled] = "false"
	_, err = adapter.CreateRechargeLink(ctx, user.ID, 10, "unsupported")
	require.Error(t, err)
	require.Equal(t, 2, calls)
	unusable = true
	_, err = adapter.CreateRechargeLink(ctx, user.ID, 10, "alipay")
	require.Error(t, err)
	require.Equal(t, 3, calls)
	require.Equal(t, 2, client.PaymentOrder.Query().Where(paymentorder.StatusEQ(OrderStatusPending)).CountX(ctx))
	require.Equal(t, 1, client.PaymentOrder.Query().Where(paymentorder.StatusEQ(OrderStatusFailed)).CountX(ctx), "undeliverable order releases pending capacity")
}

func TestQQCheckoutKeepsAirwallexMaterialsScopedToOrder(t *testing.T) {
	ctx := context.Background()
	svc, order, result := qqCheckoutFixture(t, payment.TypeAirwallex)
	result.QRCode, result.ClientSecret = "", "airwallex-order-secret"
	result.IntentID, result.CountryCode, result.PaymentEnv = "int_test_order", "HK", "demo"
	token, err := svc.prepareQQCheckout(ctx, order.UserID, result)
	require.NoError(t, err)
	checkout, err := svc.GetQQCheckout(ctx, token)
	require.NoError(t, err)
	require.Equal(t, result.ClientSecret, checkout.ClientSecret)
	require.Equal(t, result.IntentID, checkout.IntentID)
	require.Equal(t, result.CountryCode, checkout.CountryCode)
	require.Equal(t, result.PaymentEnv, checkout.PaymentEnv)
	raw, err := json.Marshal(svc.entClient.PaymentOrder.GetX(ctx, order.ID).ProviderSnapshot)
	require.NoError(t, err)
	require.NotContains(t, string(raw), result.ClientSecret)
}
