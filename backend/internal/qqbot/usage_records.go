package qqbot

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"time"
)

const UsageRecordsPageSize = 10
const usageRecordsUsage = "用法：使用记录 [今天/昨天/7天/30天/日期] [页码]，例如：使用记录 昨天 2。图片仅私发本人。"

// Deliberately no account, key or request IDs in user-supplied query options.
type UsageRecordsQuery struct {
	Start    time.Time
	End      time.Time
	Page     int
	Label    string
	Argument string
}

type UsageRecord struct {
	Time         time.Time
	Model        string
	KeyName      string
	GroupName    string
	Type         string
	Billing      string
	Input        int64
	Output       int64
	CacheRead    int64
	CacheWrite   int64
	Cost         float64
	OriginalCost float64
	Multiplier   float64
	FirstTokenMS *int
	DurationMS   *int
	Media        string
}

type UsageRecordsReport struct {
	Rows       []UsageRecord
	Total      int64
	Requests   int64
	Input      int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
	Cost       float64
}

type UsageRecordsProvider interface {
	UsageRecords(context.Context, int64, UsageRecordsQuery) (*UsageRecordsReport, error)
}

type UsageRecordsRenderer interface {
	RenderUsageRecords(context.Context, string) ([]byte, error)
}

func (s *Service) SetUsageRecordsProvider(provider UsageRecordsProvider) { s.usageRecords = provider }
func (s *Service) SetUsageRecordsRenderer(renderer UsageRecordsRenderer) {
	s.usageRecordsRenderer = renderer
}

func parseUsageRecordsQuery(arg string, now time.Time) (UsageRecordsQuery, bool) {
	local := now.In(time.FixedZone("Asia/Shanghai", 8*3600))
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	q := UsageRecordsQuery{Start: today, End: now, Page: 1, Label: "今天", Argument: "今天"}
	fields := strings.Fields(arg)
	if len(fields) > 2 {
		return q, false
	}
	if len(fields) > 0 {
		token := fields[0]
		switch token {
		case "今天", "今日":
		case "昨天":
			q.Start, q.End, q.Label, q.Argument = today.AddDate(0, 0, -1), today, "昨天", "昨天"
		case "7天", "近7天":
			q.Start, q.Label, q.Argument = today.AddDate(0, 0, -6), "近 7 天", "7天"
		case "30天", "近30天":
			q.Start, q.Label, q.Argument = today.AddDate(0, 0, -29), "近 30 天", "30天"
		default:
			if strings.Contains(token, "-") {
				at, err := time.ParseInLocation("2006-01-02", token, local.Location())
				if err != nil || at.After(today) {
					return q, false
				}
				q.Start, q.End, q.Label, q.Argument = at, at.AddDate(0, 0, 1), token, token
				if q.End.After(now) {
					q.End = now
				}
			} else {
				if len(fields) != 1 {
					return q, false
				}
				page, err := strconv.Atoi(token)
				if err != nil || page < 1 || page > 1000 {
					return q, false
				}
				q.Page = page
			}
		}
	}
	if len(fields) == 2 {
		page, err := strconv.Atoi(fields[1])
		if err != nil || page < 1 || page > 1000 {
			return q, false
		}
		q.Page = page
	}
	return q, true
}

type usageRecordIdentity struct {
	userID  int64
	boundAt time.Time
}

var errUsageIdentity = errors.New("usage identity unavailable")

// Current bot settings and the signed event determine the identity. Names,
// mentions, quoted messages and command arguments cannot supply a website user.
func (s *Service) usageRecordsIdentity(ctx context.Context, c Config, j Job) (usageRecordIdentity, error) {
	var who usageRecordIdentity
	if s.db == nil || j.AppID == "" || j.AppID != c.AppID || j.MemberID == "" || j.GroupID == "" || j.MessageID == "" || (!isGroupMessageEvent(j.EventType) && j.EventType != interactionCreate) || j.CreatedAt.IsZero() || time.Since(j.CreatedAt) >= passiveReplyWindow {
		return who, errUsageIdentity
	}
	current, err := s.Config(ctx)
	if err != nil {
		return who, err
	}
	if current.AppID != j.AppID || !current.Enabled || !current.allows(j.GroupID) {
		return who, errUsageIdentity
	}
	return boundUsageIdentity(ctx, s.db, j.AppID, j.MemberID)
}

func boundUsageIdentity(ctx context.Context, db queryRower, app, member string) (usageRecordIdentity, error) {
	var who usageRecordIdentity
	err := db.QueryRowContext(ctx, `SELECT b.user_id,b.created_at FROM qq_bot_bindings b JOIN users u ON u.id=b.user_id WHERE b.app_id=$1 AND b.member_id=$2 AND u.status='active' AND u.deleted_at IS NULL`, app, member).Scan(&who.userID, &who.boundAt)
	if err == nil && (who.userID <= 0 || who.boundAt.IsZero()) {
		err = errUsageIdentity
	}
	return who, err
}

// Revalidate after rendering, then hold shared locks through private delivery.
// A simultaneous unbind/account disable waits for an already-authorized send;
// a completed unbind/rebind (even to the same user) revokes this snapshot.
func (s *Service) deliverUsageReport(ctx context.Context, j Job, who usageRecordIdentity, text string, png []byte, seq int) error {
	deliveryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(deliveryCtx, nil)
	if err != nil {
		return errUsageIdentity
	}
	defer func() { _ = tx.Rollback() }()
	current, err := s.lockConfig(deliveryCtx, tx)
	if err != nil || current.AppID != j.AppID || !current.Enabled || !current.allows(j.GroupID) {
		return errUsageIdentity
	}
	var actual usageRecordIdentity
	err = tx.QueryRowContext(deliveryCtx, `SELECT b.user_id,b.created_at FROM qq_bot_bindings b JOIN users u ON u.id=b.user_id WHERE b.app_id=$1 AND b.member_id=$2 AND u.status='active' AND u.deleted_at IS NULL FOR SHARE OF b,u`, j.AppID, j.MemberID).Scan(&actual.userID, &actual.boundAt)
	if err != nil || actual.userID != who.userID || !actual.boundAt.Equal(who.boundAt) || time.Since(j.CreatedAt) >= passiveReplyWindow {
		return errUsageIdentity
	}
	if len(png) > 0 {
		return s.privateImageReply(deliveryCtx, current, j, png, seq)
	}
	return s.privateReply(deliveryCtx, current, j, text, seq)
}

func (s *Service) sendUsageRecords(ctx context.Context, c Config, j Job, arg string) error {
	now := time.Now()
	q, ok := parseUsageRecordsQuery(arg, now)
	if !ok {
		return s.send(ctx, c, j, usageRecordsUsage, nil, 1)
	}
	if s.usageRecords == nil {
		return s.send(ctx, c, j, "使用记录暂时不可用，请稍后重试。", nil, 1)
	}
	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	who, err := s.usageRecordsIdentity(queryCtx, c, j)
	if err != nil {
		cancel()
		if errors.Is(err, sql.ErrNoRows) {
			return s.send(ctx, c, j, bindFirst, nil, 1)
		}
		return s.send(ctx, c, j, "无法确认当前账号，请检查绑定状态后重试。", nil, 1)
	}
	report, err := s.usageRecords.UsageRecords(queryCtx, who.userID, q)
	cancel()
	if err != nil || report == nil {
		return s.send(ctx, c, j, "使用记录查询失败，请稍后重试。", nil, 1)
	}
	view := makeUsageRecordsView(report, q, now)
	text := "图片暂不可用，请稍后重试或登录网站查看使用记录。"
	var png []byte
	if int64(q.Page) > view.Pages {
		text = fmt.Sprintf("使用记录 · %s · 共 %d 页。请发送：使用记录 %s [页码]", q.Label, view.Pages, q.Argument)
	} else {
		png = s.renderReportCard(ctx, usageRecordsTemplate, view)
	}
	return s.sendUsageReport(ctx, c, j, who, text, png, 1)
}

func (s *Service) renderReportCard(ctx context.Context, tmpl *template.Template, data any) []byte {
	if s.usageRecordsRenderer == nil {
		return nil
	}
	var html bytes.Buffer
	if err := tmpl.Execute(&html, data); err != nil {
		return nil
	}
	renderCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	png, err := s.usageRecordsRenderer.RenderUsageRecords(renderCtx, html.String())
	if err != nil {
		return nil
	}
	return png
}

func (s *Service) sendUsageReport(ctx context.Context, c Config, j Job, who usageRecordIdentity, text string, png []byte, seq int) error {
	err := s.deliverUsageReport(ctx, j, who, text, png, seq)
	if errors.Is(err, errUsageIdentity) {
		return s.send(ctx, c, j, "账号状态或绑定已变化，请重新发送指令。", nil, seq+1)
	}
	if err != nil {
		return s.send(ctx, c, j, privateReplyHint(err), nil, seq+1)
	}
	return s.send(ctx, c, j, "已私发，请在 QQ 私聊中查看。", nil, seq+1)
}

//go:embed usage_records.html
var usageRecordsHTML string
var usageRecordsTemplate = template.Must(template.New("usage-records").Funcs(template.FuncMap{
	"time": func(at time.Time) string {
		return at.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("01-02 15:04:05")
	},
	"tokens": formatUsageTokens,
	"money":  func(v float64) string { return fmt.Sprintf("$%.6f", v) },
	"rate":   func(v float64) string { return fmt.Sprintf("%g×", v) },
	"latency": func(ms *int) string {
		if ms == nil {
			return "—"
		}
		return fmt.Sprintf("%.2fs", float64(*ms)/1000)
	},
}).Parse(usageRecordsHTML))

type usageRecordsView struct {
	Report  *UsageRecordsReport
	Query   UsageRecordsQuery
	Pages   int64
	Updated string
	Range   string
	Next    string
}

func makeUsageRecordsView(report *UsageRecordsReport, q UsageRecordsQuery, now time.Time) usageRecordsView {
	pages := max(int64(1), (report.Total+UsageRecordsPageSize-1)/UsageRecordsPageSize)
	v := usageRecordsView{Report: report, Query: q, Pages: pages, Updated: now.In(q.Start.Location()).Format("2006-01-02 15:04:05"), Range: q.Start.Format("01-02 15:04") + " — " + q.End.In(q.Start.Location()).Format("01-02 15:04")}
	if int64(q.Page) < pages && q.Page < 1000 {
		v.Next = fmt.Sprintf("使用记录 %s %d", q.Argument, q.Page+1)
	}
	return v
}
