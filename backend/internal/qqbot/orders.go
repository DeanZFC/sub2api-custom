package qqbot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const orderPageSize = 5

// myOrders lists the bound account's recent recharge orders. The result is
// always delivered through sendPrivateAnswer.
func (s *Service) myOrders(ctx context.Context, c Config, j *Job, arg string) (string, error) {
	page, ok := commandPageNumber(arg)
	if !ok {
		return "用法：我的订单 [页码]", nil
	}
	var userID int64
	err := s.db.QueryRowContext(ctx, `SELECT user_id FROM qq_bot_bindings WHERE app_id=$1 AND member_id=$2`, c.AppID, j.MemberID).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return bindFirst, nil
	}
	if err != nil {
		return "", err
	}
	return s.ordersForUser(ctx, userID, page)
}

func (s *Service) ordersForUser(ctx context.Context, userID int64, page int) (string, error) {
	var err error
	var total int
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM payment_orders WHERE user_id=$1`, userID).Scan(&total); err != nil {
		return "", err
	}
	if total == 0 {
		return "暂无订单。", nil
	}
	pages := (total + orderPageSize - 1) / orderPageSize
	if page > pages {
		return fmt.Sprintf("共 %d 页，请发送「我的订单 页码」。", pages), nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,amount,status,payment_type,created_at FROM payment_orders WHERE user_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3`, userID, orderPageSize, (page-1)*orderPageSize)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	lines := []string{}
	for rows.Next() {
		var id int64
		var amount float64
		var status, method string
		var created time.Time
		if err = rows.Scan(&id, &amount, &status, &method, &created); err != nil {
			return "", err
		}
		lines = append(lines, fmt.Sprintf("#%d　%s　%s %.2f　%s", id, created.Local().Format("01-02 15:04"), orderMethodLabel(method), amount, orderStatusLabel(status)))
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	return renderReply("我的订单", replySection{Title: fmt.Sprintf("第 %d/%d 页", page, pages), Lines: lines}), nil
}

func orderMethodLabel(method string) string {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "alipay":
		return "支付宝"
	case "usdt":
		return "USDT"
	case "wxpay", "wechat":
		return "微信支付"
	case "":
		return "未知方式"
	}
	return strings.ToUpper(method)
}

func orderStatusLabel(status string) string {
	switch status {
	case "PENDING":
		return "待支付"
	case "PAID":
		return "已支付"
	case "RECHARGING":
		return "充值中"
	case "COMPLETED":
		return "已完成"
	case "EXPIRED":
		return "已过期"
	case "CANCELLED":
		return "已取消"
	case "FAILED":
		return "失败"
	case "REFUND_REQUESTED":
		return "退款申请中"
	case "REFUNDING", "REFUND_PENDING":
		return "退款中"
	case "PARTIALLY_REFUNDED":
		return "部分退款"
	case "REFUNDED":
		return "已退款"
	case "REFUND_FAILED":
		return "退款失败"
	}
	return status
}
