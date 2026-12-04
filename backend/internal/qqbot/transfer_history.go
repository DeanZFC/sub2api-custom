package qqbot

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type TransferReceipt struct {
	FromName   string    `json:"from_name,omitempty"`
	ToName     string    `json:"to_name,omitempty"`
	ID         int64     `json:"id"`
	FromUserID int64     `json:"from_user_id"`
	ToUserID   int64     `json:"to_user_id"`
	FromEmail  string    `json:"from_email"`
	ToEmail    string    `json:"to_email"`
	Amount     string    `json:"amount"`
	Fee        string    `json:"fee"`
	NetAmount  string    `json:"net_amount"`
	CreatedAt  time.Time `json:"created_at"`
}
type TransferHistory struct {
	Items    []TransferReceipt `json:"items"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

func (s *Service) TransferHistory(ctx context.Context, search string, page int) (TransferHistory, error) {
	out := TransferHistory{Items: []TransferReceipt{}, Page: page, PageSize: 20}
	if page < 1 || page > 100000 || len(search) > 254 {
		return out, errors.New("查询参数不正确")
	}
	c, err := s.Config(ctx)
	if err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	where := ` FROM qq_bot_transfer_history h
 LEFT JOIN users sender ON sender.id=h.from_user_id
 LEFT JOIN users recipient ON recipient.id=h.to_user_id
 LEFT JOIN qq_bot_bindings sb ON sb.app_id=h.app_id AND sb.user_id=h.from_user_id AND sb.member_id=h.from_member_id
 LEFT JOIN qq_bot_bindings rb ON rb.app_id=h.app_id AND rb.user_id=h.to_user_id
 WHERE h.app_id=$1 AND ($2='' OR from_email ILIKE '%'||$2||'%' OR to_email ILIKE '%'||$2||'%' OR from_user_id::text=$2 OR to_user_id::text=$2
 OR strpos(lower(COALESCE(NULLIF(sb.nickname,''),sender.username,'')),lower($2))>0
 OR strpos(lower(COALESCE(NULLIF(rb.nickname,''),recipient.username,'')),lower($2))>0)`
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*)`+where, c.AppID, search).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT h.id,from_user_id,to_user_id,from_email,to_email,amount::text,fee::text,net_amount::text,h.created_at,
 COALESCE(NULLIF(sb.nickname,''),sender.username,''), COALESCE(NULLIF(rb.nickname,''),recipient.username,'')`+where+` ORDER BY h.created_at DESC,h.id DESC LIMIT 20 OFFSET $3`, c.AppID, search, (page-1)*20)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r TransferReceipt
		if err = rows.Scan(&r.ID, &r.FromUserID, &r.ToUserID, &r.FromEmail, &r.ToEmail, &r.Amount, &r.Fee, &r.NetAmount, &r.CreatedAt, &r.FromName, &r.ToName); err != nil {
			return out, err
		}
		out.Items = append(out.Items, r)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
