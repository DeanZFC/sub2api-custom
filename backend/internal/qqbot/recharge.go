package qqbot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// RechargeMethod is one payment method the site currently accepts.
type RechargeMethod struct {
	Type     string
	Name     string
	Currency string
}

type RechargeOptions struct {
	Enabled   bool
	MinAmount float64
	MaxAmount float64
	Methods   []RechargeMethod
}

// RechargeLink is an order-scoped anonymous checkout. The URL is a private
// bearer capability; it must never be echoed to the group or recorded in logs.
type RechargeLink struct {
	OrderID   int64
	PayAmount float64
	ExpiresAt time.Time
	Currency  string
	URL       string
}

// RechargeProvider is the narrow payment surface the bot depends on. It is
// implemented by the service layer and keeps the bot free of payment internals.
type RechargeProvider interface {
	RechargeOptions(ctx context.Context) (RechargeOptions, error)
	CreateRechargeLink(ctx context.Context, userID int64, amount float64, method string) (RechargeLink, error)
}

func (s *Service) SetRechargeProvider(p RechargeProvider) { s.recharge = p }

const rechargeUsage = "用法：充值 金额 [支付方式]，例如：充值 50 支付宝"

// rechargeCommand returns whether the result must be sent privately. Option
// lists and validation hints stay in the group; checkout links never do.
func (s *Service) rechargeCommand(ctx context.Context, c Config, j Job, arg string) (string, bool, error) {
	if s.recharge == nil {
		return "充值暂未开通，请稍后再试。", false, nil
	}
	options, err := s.recharge.RechargeOptions(ctx)
	if err != nil {
		return "", false, err
	}
	if !options.Enabled || len(options.Methods) == 0 {
		return "充值暂未开通，请稍后再试。", false, nil
	}
	amountText, methodText := rechargeArguments(arg)
	if amountText == "" {
		return rechargeOptionsText(options), false, nil
	}
	amount, ok := parseRechargeAmount(amountText)
	if !ok {
		return rechargeUsage, false, nil
	}
	method, ok := matchRechargeMethod(options.Methods, methodText)
	if !ok {
		return rechargeOptionsText(options) + "\n\n" + rechargeUsage, false, nil
	}
	if amount < options.MinAmount || (options.MaxAmount > 0 && amount > options.MaxAmount) {
		return "充值金额须为 " + rechargeRangeText(options, method.Currency) + "。", false, nil
	}
	var userID int64
	err = s.db.QueryRowContext(ctx, `SELECT b.user_id FROM qq_bot_bindings b JOIN users u ON u.id=b.user_id WHERE b.app_id=$1 AND b.member_id=$2 AND u.deleted_at IS NULL AND u.status='active'`, c.AppID, j.MemberID).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return bindFirst, false, nil
	}
	if err != nil {
		return "", false, err
	}
	link, err := s.recharge.CreateRechargeLink(ctx, userID, amount, method.Type)
	if err != nil || strings.TrimSpace(link.URL) == "" {
		return "充值入口生成失败，请稍后重试。", true, nil
	}
	return rechargeLinkText(link, method), true, nil
}

func rechargeArguments(arg string) (amount, method string) {
	fields := strings.Fields(arg)
	if len(fields) == 0 {
		return "", ""
	}
	return fields[0], strings.Join(fields[1:], "")
}

func parseRechargeAmount(text string) (float64, bool) {
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0, false
	}
	value = math.Round(value*100) / 100
	if value <= 0 || math.IsInf(value, 0) || value*100 > 9007199254740991 {
		return 0, false
	}
	return value, true
}

func matchRechargeMethod(methods []RechargeMethod, text string) (RechargeMethod, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		if len(methods) == 1 {
			return methods[0], true
		}
		return RechargeMethod{}, false
	}
	for _, method := range methods {
		if strings.EqualFold(text, method.Type) || strings.EqualFold(text, method.Name) {
			return method, true
		}
	}
	return RechargeMethod{}, false
}

func rechargeRangeText(options RechargeOptions, currency string) string {
	prefix := ""
	if currency != "" {
		prefix = strings.ToUpper(currency) + " "
	}
	if options.MaxAmount <= 0 {
		return fmt.Sprintf("%s%.2f 起（无上限）", prefix, options.MinAmount)
	}
	return fmt.Sprintf("%s%.2f – %.2f", prefix, options.MinAmount, options.MaxAmount)
}

func rechargeOptionsText(options RechargeOptions) string {
	names := make([]string, 0, len(options.Methods))
	for _, method := range options.Methods {
		name := method.Name
		if method.Currency != "" {
			name += "（" + method.Currency + "）"
		}
		names = append(names, name)
	}
	return renderReply("充值",
		replySection{Lines: []string{
			renderItem("金额", rechargeRangeText(options, "")+"，币种随支付方式"),
			renderItem("方式", strings.Join(names, " / ")),
		}},
		replySection{Lines: []string{rechargeUsage, "支付链接会私发给你，无需登录网站；到账账户为当前 QQ 绑定账户。", "USDT 输入金额按 CNY 计算，付款页显示实际需转的 USDT；请按列表中的网络选项充值，例如：充值 50 USDT-BSC-7。"}},
	)
}

func rechargeLinkText(link RechargeLink, method RechargeMethod) string {
	lines := []string{
		renderItem("订单", fmt.Sprintf("#%d", link.OrderID)),
		renderItem("实付", fmt.Sprintf("%s %.2f", strings.ToUpper(link.Currency), link.PayAmount)),
		renderItem("支付", method.Name),
		renderItem("链接", link.URL),
	}
	if !link.ExpiresAt.IsZero() {
		lines = append(lines, renderItem("付款截止", link.ExpiresAt.Local().Format("01-02 15:04")))
	}
	return renderReply("充值订单",
		replySection{Lines: lines},
		replySection{Lines: []string{
			"无需登录网站，打开链接完成支付后将充值至当前 QQ 绑定账户。",
			"链接仅限此订单，请勿转发。",
		}},
	)
}
