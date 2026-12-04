package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
)

// qqBotRecharge creates orders for the QQ-bound account and provides an
// anonymous, order-scoped checkout link only through a private reply.
type qqBotRecharge struct {
	payments *PaymentService
	settings *SettingService
}

func (r *qqBotRecharge) RechargeOptions(ctx context.Context) (qqbot.RechargeOptions, error) {
	return r.rechargeOptions(ctx, true)
}

func (r *qqBotRecharge) rechargeOptions(ctx context.Context, expandUSDT bool) (qqbot.RechargeOptions, error) {
	cfg, err := r.payments.configService.GetPaymentConfig(ctx)
	if err != nil {
		return qqbot.RechargeOptions{}, err
	}
	out := qqbot.RechargeOptions{Enabled: cfg.Enabled && !cfg.BalanceDisabled, MinAmount: cfg.MinAmount, MaxAmount: cfg.MaxAmount}
	if !out.Enabled {
		return out, nil
	}
	limits, err := r.payments.configService.GetAvailableMethodLimits(ctx)
	if err != nil {
		return qqbot.RechargeOptions{}, err
	}
	for method, limit := range limits.Methods {
		if method == payment.TypeBinanceUSDT && expandUSDT {
			for _, option := range r.payments.GetUSDTCheckoutOptions(ctx) {
				out.Methods = append(out.Methods, qqbot.RechargeMethod{
					Type: qqUSDTMethod(option), Name: qqUSDTMethod(option), Currency: "CNY",
				})
			}
			continue
		}
		name := strings.TrimSpace(limit.DisplayName)
		if name == "" {
			name = qqBotPaymentName(method)
		}
		out.Methods = append(out.Methods, qqbot.RechargeMethod{Type: method, Name: name, Currency: limit.Currency})
	}
	sort.Slice(out.Methods, func(i, j int) bool { return out.Methods[i].Type < out.Methods[j].Type })
	return out, nil
}

func (r *qqBotRecharge) CreateRechargeLink(ctx context.Context, userID int64, amount float64, method string) (qqbot.RechargeLink, error) {
	// Requested currency amounts cannot be matched against order.Amount,
	// which stores credited USD after conversion and bonuses. Create normally
	// and let the payment service enforce its per-user pending order limit.
	if userID <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 || amount*100 > 9007199254740991 {
		return qqbot.RechargeLink{}, errors.New("充值金额无效")
	}
	amount = math.Round(amount*100) / 100
	options, err := r.rechargeOptions(ctx, false)
	if err != nil {
		return qqbot.RechargeLink{}, err
	}
	if !options.Enabled || amount <= 0 || amount < options.MinAmount || (options.MaxAmount > 0 && amount > options.MaxAmount) {
		return qqbot.RechargeLink{}, errors.New("当前无法使用该充值金额")
	}
	currency := ""
	methodType := method
	if strings.HasPrefix(method, "USDT-") {
		methodType = payment.TypeBinanceUSDT
	}
	for _, available := range options.Methods {
		if available.Type == methodType {
			currency = available.Currency
			break
		}
	}
	if currency == "" || method == payment.TypeBinanceUSDT {
		return qqbot.RechargeLink{}, errors.New("该支付方式当前不可用")
	}
	checkoutURL, err := url.Parse(strings.TrimSpace(r.settings.GetFrontendURL(ctx)))
	if err != nil || checkoutURL.Hostname() == "" || checkoutURL.User != nil || (checkoutURL.Scheme != "https" && checkoutURL.Scheme != "http") {
		return qqbot.RechargeLink{}, errors.New("网站充值地址未正确配置")
	}
	if err := r.payments.paymentResume().ensureSigningKey(); err != nil {
		return qqbot.RechargeLink{}, err
	}
	returnURL := *checkoutURL
	returnURL.Path, returnURL.RawPath = "/payment/result", ""
	returnURL.RawQuery, returnURL.Fragment, returnURL.RawFragment = "", "", ""
	request := CreateOrderRequest{UserID: userID, Amount: amount, PaymentType: method,
		OrderType: payment.OrderTypeBalance, PaymentSource: PaymentSourceHostedRedirect, ReturnURL: returnURL.String(),
		SrcHost: returnURL.Host, SrcURL: returnURL.Scheme + "://" + returnURL.Host}
	if strings.HasPrefix(method, "USDT-") {
		found := false
		for _, option := range r.payments.GetUSDTCheckoutOptions(ctx) {
			if qqUSDTMethod(option) == method {
				request.PaymentType = payment.TypeBinanceUSDT
				request.USDTProviderID, request.USDTNetwork, request.USDTRate = option.ProviderID, option.Network, option.Rate
				found = true
				break
			}
		}
		if !found {
			return qqbot.RechargeLink{}, errors.New("该 USDT 网络当前不可用")
		}
	}
	result, err := r.payments.CreateOrder(ctx, request)
	if err != nil {
		return qqbot.RechargeLink{}, err
	}
	token, err := r.payments.prepareQQCheckout(ctx, userID, result)
	if err != nil {
		// No payment details have been delivered. Do not leave an unusable
		// order occupying pending capacity; never overwrite a settled order.
		if result != nil && result.OrderID > 0 && !result.ReusedOrder {
			_, _ = r.payments.entClient.PaymentOrder.Update().Where(
				paymentorder.IDEQ(result.OrderID), paymentorder.UserIDEQ(userID),
				paymentorder.StatusEQ(OrderStatusPending), paymentorder.PaidAtIsNil(),
			).SetStatus(OrderStatusFailed).SetFailedAt(time.Now()).SetFailedReason("QQ_CHECKOUT_UNAVAILABLE").Save(ctx)
		}
		return qqbot.RechargeLink{}, err
	}
	checkoutURL.Path = path.Join(checkoutURL.Path, "payment/qq")
	checkoutURL.RawPath = ""
	checkoutURL.Fragment, checkoutURL.RawFragment = "", ""
	checkoutURL.ForceQuery = false
	checkoutURL.RawQuery = ""
	checkoutURL.Fragment = url.Values{"token": {token}}.Encode()
	payCurrency := strings.TrimSpace(result.Currency)
	if request.PaymentType == payment.TypeBinanceUSDT {
		payCurrency = "USDT"
	} else if payCurrency == "" {
		payCurrency = currency
	}
	return qqbot.RechargeLink{OrderID: result.OrderID, PayAmount: result.PayAmount, Currency: payCurrency,
		URL: checkoutURL.String(), ExpiresAt: result.ExpiresAt}, nil
}

func qqUSDTMethod(option USDTCheckoutOption) string {
	return fmt.Sprintf("USDT-%s-%d", option.Network, option.ProviderID)
}

func qqBotPaymentName(method string) string {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "alipay":
		return "支付宝"
	case "usdt", "binance_usdt":
		return "USDT"
	case "wxpay", "wechat":
		return "微信支付"
	case "stripe":
		return "Stripe"
	}
	return strings.ToUpper(method)
}
