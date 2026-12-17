package qqbot

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/coupon"
	"github.com/shopspring/decimal"
)

type LotteryState struct {
	UserID              int64 `json:"user_id"`
	Earned              int64 `json:"earned"`
	BonusChances        int64 `json:"bonus_chances"`
	Used                int64 `json:"used"`
	Remaining           int64 `json:"remaining"`
	GuaranteeEvery      int64 `json:"guarantee_every"`
	DrawsUntilGuarantee int64 `json:"draws_until_guarantee"`
}
type LotteryDraw struct {
	CouponTemplateID int64     `json:"coupon_template_id,omitempty"`
	CouponQuantity   int       `json:"coupon_quantity,omitempty"`
	ID               int64     `json:"id"`
	UserID           int64     `json:"user_id"`
	Email            string    `json:"email"`
	MemberID         string    `json:"member_id"`
	PrizeName        string    `json:"prize_name"`
	IsGuaranteed     bool      `json:"is_guaranteed"`
	Amount           float64   `json:"amount"`
	Chances          int       `json:"chances"`
	Remaining        int64     `json:"remaining"`
	CreatedAt        time.Time `json:"created_at"`
}
type LotteryDrawsPage struct {
	Items    []LotteryDraw `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
}

const lotteryMaxDrawCount = 10

const lotteryDrawUsage = "用法：抽奖 [1–10]，默认 1 次。"

func lotteryDrawCount(arg string) (int, bool) {
	if arg == "" {
		return 1, true
	}
	for _, digit := range arg {
		if digit < '0' || digit > '9' {
			return 0, false
		}
	}
	count, err := strconv.Atoi(arg)
	return count, err == nil && count >= 1 && count <= lotteryMaxDrawCount
}

type lotteryOutcome struct {
	prize      LotteryPrize
	guaranteed bool
}

func lotteryResult(cfg LotteryConfig, state LotteryState, draws []lotteryOutcome) string {
	return lotteryReceiptText(cfg, state, draws, false)
}

func lotteryReceiptText(cfg LotteryConfig, state LotteryState, draws []lotteryOutcome, site bool) string {
	var b strings.Builder
	if len(draws) == 1 {
		draw := draws[0]
		amount := fmt.Sprintf("%.2f", draw.prize.Amount)
		if site {
			amount = activityAmount(draw.prize.Amount)
		}
		fmt.Fprintf(&b, "🎉 **抽奖结果 · %s**\n到账：USD %s", replyPlainLabel(draw.prize.Name), amount)
		if draw.prize.Chances > 0 {
			fmt.Fprintf(&b, "\n获赠抽奖：%d 次", draw.prize.Chances)
		}
		fmt.Fprintf(&b, "\n剩余抽奖：%d 次", state.Remaining-1+int64(draw.prize.Chances))
		if draw.guaranteed {
			_, _ = b.WriteString("\n触发保底")
		}
	} else {
		fmt.Fprintf(&b, "🎉 **连抽结果（%d次）**", len(draws))
		names := make([]string, 0, len(draws))
		counts := make(map[string]int, len(draws))
		total := decimal.Zero
		bonus := int64(0)
		guaranteed := 0
		for _, draw := range draws {
			if counts[draw.prize.Name] == 0 {
				names = append(names, draw.prize.Name)
			}
			counts[draw.prize.Name]++
			total = total.Add(decimal.NewFromFloat(draw.prize.Amount))
			bonus += int64(draw.prize.Chances)
			if draw.guaranteed {
				guaranteed++
			}
		}
		for _, name := range names {
			fmt.Fprintf(&b, "\n%s × %d", replyPlainLabel(name), counts[name])
		}
		amount := total.StringFixed(2)
		if site {
			amount = activityAmount(total.InexactFloat64())
		}
		fmt.Fprintf(&b, "\n合计到账：USD %s", amount)
		if bonus > 0 {
			fmt.Fprintf(&b, "\n合计获赠抽奖：%d 次", bonus)
		}
		fmt.Fprintf(&b, "\n剩余抽奖：%d 次", state.Remaining-int64(len(draws))+bonus)
		if guaranteed > 0 {
			fmt.Fprintf(&b, "\n触发保底 %d 次", guaranteed)
		}
	}
	if cfg.GuaranteeEnabled {
		fmt.Fprintf(&b, "\n距保底 %d 次", cfg.drawsUntilGuarantee(state.Used+int64(len(draws))))
	}
	couponCount := 0
	for _, d := range draws {
		couponCount += d.prize.CouponQuantity
	}
	if couponCount > 0 {
		fmt.Fprintf(&b, "\n优惠券 %d 张 · 可在网站充值页使用", couponCount)
	}
	return b.String()
}

// Only persisted activity grants fund new draws. Historical recharge-funded
// draws retain their lifetime count without consuming those grants.
func lotteryState(ctx context.Context, db queryRower, c LotteryConfig, uid int64) (LotteryState, error) {
	out := LotteryState{UserID: uid}
	var bonusUsed int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(bonus_chances_used),0) FROM qq_bot_lottery_draws WHERE user_id=$1`, uid).Scan(&out.Used, &bonusUsed); err != nil {
		return out, err
	}
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(chances),0) FROM qq_bot_lottery_chance_grants WHERE user_id=$1`, uid).Scan(&out.BonusChances); err != nil {
		return out, err
	}
	out.DrawsUntilGuarantee = c.drawsUntilGuarantee(out.Used)
	if out.DrawsUntilGuarantee > 0 {
		out.GuaranteeEvery = c.GuaranteeEvery
	}
	// Earned includes already spent historical chances for a consistent
	// lifetime earned/used display. Unspent retired entitlements are excluded.
	out.Earned = out.BonusChances + out.Used - bonusUsed
	if out.Earned > 1e12 {
		return out, errors.New("抽奖次数超出支持范围，请联系管理员")
	}
	out.Remaining = max(out.BonusChances-bonusUsed, 0)
	return out, nil
}

func (s *Service) LotteryState(ctx context.Context, uid int64) (LotteryState, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return LotteryState{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND deleted_at IS NULL)`, uid).Scan(&exists); err != nil {
		return LotteryState{}, err
	}
	if !exists {
		return LotteryState{}, errors.New("网站账号不存在")
	}
	c, err := loadLotteryConfig(ctx, tx)
	if err != nil {
		return LotteryState{}, err
	}
	out, err := lotteryState(ctx, tx, c, uid)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func (s *Service) ListLotteryDraws(ctx context.Context, search string, page, pageSize int) (LotteryDrawsPage, error) {
	out := LotteryDrawsPage{Items: []LotteryDraw{}, Page: page, PageSize: pageSize}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	const filter = ` FROM qq_bot_lottery_draws d JOIN users u ON u.id=d.user_id WHERE ($1='' OR d.user_id::text=$1 OR strpos(lower(u.email),lower($1))>0 OR strpos(lower(d.member_id),lower($1))>0)`
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*)`+filter, search).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT d.id,d.user_id,u.email,d.member_id,d.prize_name,d.amount,d.remaining,d.created_at,COALESCE(d.config_snapshot->'is_guaranteed'='true'::jsonb,false),COALESCE((d.config_snapshot->>'awarded_chances')::integer,0),COALESCE((d.config_snapshot->>'coupon_template_id')::bigint,0),COALESCE((d.config_snapshot->>'coupon_quantity')::integer,0)`+filter+` ORDER BY d.id DESC LIMIT $2 OFFSET $3`, search, pageSize, (page-1)*pageSize)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var d LotteryDraw
		if err = rows.Scan(&d.ID, &d.UserID, &d.Email, &d.MemberID, &d.PrizeName, &d.Amount, &d.Remaining, &d.CreatedAt, &d.IsGuaranteed, &d.Chances, &d.CouponTemplateID, &d.CouponQuantity); err != nil {
			return out, err
		}
		out.Items = append(out.Items, d)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func (s *Service) lotteryInfo(ctx context.Context, c Config, j Job, showRules bool) (activityReport, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return activityReport{}, err
	}
	defer func() { _ = tx.Rollback() }()
	cfg, err := loadLotteryConfig(ctx, tx)
	if err != nil {
		return activityReport{}, err
	}
	if !cfg.Enabled {
		return activityReport{Notice: "抽奖活动未开启。"}, nil
	}
	var uid int64
	err = tx.QueryRowContext(ctx, `SELECT b.user_id FROM qq_bot_bindings b JOIN users u ON u.id=b.user_id WHERE b.app_id=$1 AND b.member_id=$2 AND u.status='active' AND u.deleted_at IS NULL`, c.AppID, j.MemberID).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return activityReport{Notice: bindFirst}, nil
	}
	if err != nil {
		return activityReport{}, err
	}
	if showRules {
		return lotteryRulesReport(cfg), tx.Commit()
	}
	state, err := lotteryState(ctx, tx, cfg, uid)
	if err != nil {
		return activityReport{}, err
	}
	result := fmt.Sprintf("🎟 **抽奖次数**\n剩余抽奖：%d 次", state.Remaining)
	if state.DrawsUntilGuarantee > 0 {
		result += fmt.Sprintf("\n距保底 %d 次", state.DrawsUntilGuarantee)
	}
	return activityReport{Notice: result}, tx.Commit()
}
func lotteryRulesReport(cfg LotteryConfig) activityReport {
	report := activityReport{Command: "抽奖活动", Title: replyPlainLabel(cfg.Title), Subtitle: "每抽消耗 1 次"}
	appendPool := func(name string, prizes []LotteryPrize) {
		for _, p := range prizes {
			report.Rows = append(report.Rows, activityRow{Section: name, Name: replyPlainLabel(p.Name), Detail: p.description(), Value: fmt.Sprintf("概率 %.2f%%", float64(p.ProbabilityBPS)/100), Percent: -1})
		}
	}
	appendPool("普通奖池", cfg.Prizes)
	if cfg.GuaranteeEnabled {
		report.Subtitle += fmt.Sprintf(" · 每 %d 抽保底（含历史，普通中奖不重置）", cfg.GuaranteeEvery)
		appendPool("保底奖池", cfg.GuaranteePrizes)
	}
	return report
}

func (s *Service) drawLottery(ctx context.Context, c Config, j Job) (string, error) {
	return s.drawLotteryCount(ctx, c, j, 1)
}

func (s *Service) drawLotteryCount(ctx context.Context, c Config, j Job, count int) (string, error) {
	receipt, err := s.drawForActor(ctx, qqActor(c, j), count, j.ID)
	return receipt.Message, err
}

// A site receipt identifies the actual pool entry even for repeated labels.
// Persist the whole batch on the first draw for exact idempotent replay.
type LotteryReceipt struct {
	Message string     `json:"message"`
	Draws   []SiteDraw `json:"draws,omitempty"`
}
type SiteDraw struct {
	Name         string `json:"name"`
	IsGuaranteed bool   `json:"is_guaranteed"`
	PrizeIndex   int    `json:"prize_index"`
}

func (s *Service) SiteLottery(ctx context.Context, uid int64, count int, requestID string) (LotteryReceipt, error) {
	if uid <= 0 {
		return LotteryReceipt{}, ErrActivityAccount
	}
	if strings.TrimSpace(requestID) == "" || len(requestID) > 128 {
		return LotteryReceipt{}, errors.New("无效的抽奖请求标识")
	}
	receipt, err := s.drawForActor(ctx, activityActor{siteUserID: uid}, count, requestID)
	receipt.Message = queryMarkdown.ReplaceAllString(receipt.Message, "$1")
	return receipt, err
}

func (s *Service) drawForActor(ctx context.Context, actor activityActor, count int, requestID string) (LotteryReceipt, error) {
	if count < 1 || count > lotteryMaxDrawCount {
		return LotteryReceipt{Message: lotteryDrawUsage}, nil
	}
	if requestID == "" {
		return LotteryReceipt{}, errors.New("缺少抽奖请求标识")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LotteryReceipt{}, err
	}
	defer func() { _ = tx.Rollback() }()
	c, uid, notice, err := actor.resolve(ctx, tx)
	if err != nil || notice != "" {
		return LotteryReceipt{Message: notice}, err
	}
	j := actor.job
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared($1)`, lotteryConfigLock); err != nil {
		return LotteryReceipt{}, err
	}
	cfg, err := loadLotteryConfig(ctx, tx)
	if err != nil {
		return LotteryReceipt{}, err
	}
	// User-level serialization also protects lifetime usage across AppID changes.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,274))`, strconv.FormatInt(uid, 10)); err != nil {
		return LotteryReceipt{}, err
	}
	requestKey := c.AppID + ":" + j.ID
	if actor.siteUserID > 0 {
		// The retry namespace survives QQ app changes and binding changes.
		j.MemberID = ""
		requestKey = fmt.Sprintf("site:draw:%d:%s", uid, codeHash(requestID))
	} else if j.MessageID != "" {
		requestKey = c.AppID + ":message:" + j.MessageID
	}
	var receipt LotteryReceipt
	var replay []byte
	err = tx.QueryRowContext(ctx, `SELECT result_text,config_snapshot->'site_draws' FROM qq_bot_lottery_draws WHERE request_key=$1 AND user_id=$2 AND member_id=$3`, requestKey, uid, j.MemberID).Scan(&receipt.Message, &replay)
	if err == nil {
		if len(replay) > 0 {
			if err = json.Unmarshal(replay, &receipt.Draws); err != nil {
				return LotteryReceipt{}, err
			}
		}
		if err = saveQQDrawResult(ctx, tx, j.ID, receipt.Message); err != nil {
			return LotteryReceipt{}, err
		}
		return receipt, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return LotteryReceipt{}, err
	}
	if !cfg.Enabled {
		return LotteryReceipt{Message: "抽奖活动未开启。"}, nil
	}
	if err = validateLottery(cfg); err != nil {
		return LotteryReceipt{}, err
	}
	state, err := lotteryState(ctx, tx, cfg, uid)
	if err != nil {
		return LotteryReceipt{}, err
	}
	if state.Remaining < int64(count) {
		if count > 1 {
			return LotteryReceipt{Message: fmt.Sprintf("抽奖次数不足，本次未抽奖\n需 %d 次 · 剩余 %d 次", count, state.Remaining)}, nil
		}
		return LotteryReceipt{Message: "抽奖次数不足"}, nil
	}
	draws := make([]lotteryOutcome, count)
	for i := range draws {
		n, err := rand.Int(rand.Reader, big.NewInt(10000))
		if err != nil {
			return LotteryReceipt{}, err
		}
		guaranteed := cfg.drawsUntilGuarantee(state.Used+int64(i)) == 1
		pool := cfg.Prizes
		if guaranteed {
			pool = cfg.GuaranteePrizes
		}
		index := lotteryPrizeIndex(pool, n.Int64())
		draws[i] = lotteryOutcome{prize: pool[index], guaranteed: guaranteed}
		if actor.siteUserID > 0 {
			receipt.Draws = append(receipt.Draws, SiteDraw{Name: pool[index].Name, PrizeIndex: index, IsGuaranteed: guaranteed})
		}
	}
	totalReward := 0.0
	totalChances := int64(0)
	for _, draw := range draws {
		totalReward = math.Round((totalReward+draw.prize.Amount)*1e8) / 1e8
		totalChances += int64(draw.prize.Chances)
	}
	if state.Earned+totalChances > 1e12 {
		return LotteryReceipt{}, errors.New("抽奖次数超出支持范围，请联系管理员")
	}
	rewardAt := time.Now()
	if err = checkRewardBudget(ctx, tx, c, totalReward, rewardAt); err != nil {
		if errors.Is(err, ErrRewardBudget) {
			return LotteryReceipt{Message: err.Error()}, nil
		}
		return LotteryReceipt{}, err
	}
	receipt.Message = lotteryReceiptText(cfg, state, draws, actor.siteUserID > 0)
	awardedChances := int64(0)
	for i, draw := range draws {
		prize, guaranteed := draw.prize, draw.guaranteed
		if prize.CouponQuantity > 0 {
			if _, err = coupon.Issue(ctx, tx, prize.CouponTemplateID, uid, prize.CouponQuantity, "qq_lottery", fmt.Sprintf("lottery-coupon:%s:%d", codeHash(requestKey), i), rewardAt); err != nil {
				return LotteryReceipt{}, err
			}
		}
		awardedChances += int64(prize.Chances)
		// Keep the guarantee classification in the immutable configuration snapshot.
		// Historical records without is_guaranteed are treated as non-guaranteed.
		var batch []SiteDraw
		if i == 0 {
			batch = receipt.Draws
		}
		snapshot, err := json.Marshal(struct {
			SiteDraws []SiteDraw `json:"site_draws,omitempty"`
			LotteryConfig
			IsGuaranteed     bool  `json:"is_guaranteed"`
			DrawNumber       int64 `json:"draw_number"`
			AwardedChances   int   `json:"awarded_chances"`
			CouponTemplateID int64 `json:"coupon_template_id,omitempty"`
			CouponQuantity   int   `json:"coupon_quantity,omitempty"`
		}{
			LotteryConfig:    cfg,
			SiteDraws:        batch,
			IsGuaranteed:     guaranteed,
			DrawNumber:       state.Used + int64(i) + 1,
			AwardedChances:   prize.Chances,
			CouponTemplateID: prize.CouponTemplateID,
			CouponQuantity:   prize.CouponQuantity,
		})
		if err != nil {
			return LotteryReceipt{}, err
		}
		var drawID int64
		// The first draw retains the original key for replaying the whole result.
		// Additional draws use a separate namespace from incoming message/job IDs.
		drawKey := requestKey
		if i > 0 {
			drawKey = fmt.Sprintf("%s:lottery-batch:%s:%d", c.AppID, codeHash(requestKey), i+1)
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO qq_bot_lottery_draws(request_key,app_id,member_id,group_id,user_id,prize_name,amount,config_snapshot,recharge_total,earned,remaining,result_text) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`, drawKey, c.AppID, j.MemberID, j.GroupID, uid, prize.Name, prize.Amount, string(snapshot), 0, state.Earned+awardedChances, state.Remaining-int64(i)-1+awardedChances, receipt.Message).Scan(&drawID)
		if err != nil {
			return LotteryReceipt{}, err
		}
		if prize.Chances > 0 {
			if _, err = tx.ExecContext(ctx, `INSERT INTO qq_bot_lottery_chance_grants(source_key,user_id,chances) VALUES($1,$2,$3)`, fmt.Sprintf("qq-lottery:%d", drawID), uid, prize.Chances); err != nil {
				return LotteryReceipt{}, err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO qq_bot_rewards(reward_key,app_id,group_id,member_id,user_id,kind,amount,created_at) VALUES($1,$2,$3,$4,$5,'lottery',$6,$7)`, fmt.Sprintf("lottery:%d", drawID), c.AppID, j.GroupID, j.MemberID, uid, prize.Amount, rewardAt); err != nil {
			return LotteryReceipt{}, err
		}
		updated, err := tx.ExecContext(ctx, `UPDATE users SET balance=balance+$1,updated_at=NOW() WHERE id=$2 AND status='active' AND deleted_at IS NULL`, prize.Amount, uid)
		if err != nil {
			return LotteryReceipt{}, err
		}
		updatedCount, err := updated.RowsAffected()
		if err != nil {
			return LotteryReceipt{}, err
		}
		if updatedCount != 1 {
			return LotteryReceipt{}, errors.New("账户不可用")
		}
		if prize.Amount > 0 {
			if _, err = tx.ExecContext(ctx, `INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,notes) VALUES($1,'admin_balance',$2,'used',$3,NOW(),$4)`, "QQ"+randomID(), prize.Amount, uid, fmt.Sprintf("Activity lottery reward #%d: %s", drawID, prize.Name)); err != nil {
				return LotteryReceipt{}, err
			}
		}
	}
	// Persist the result before delivery for auditing and message deduplication.
	if err = saveQQDrawResult(ctx, tx, j.ID, receipt.Message); err != nil {
		return LotteryReceipt{}, err
	}
	if err = tx.Commit(); err != nil {
		return LotteryReceipt{}, err
	}
	s.invalidate(ctx, uid)
	return receipt, nil
}

// Website draws have no message to deliver or job to update.
func saveQQDrawResult(ctx context.Context, tx *sql.Tx, jobID, result string) error {
	if jobID == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE qq_bot_jobs SET kind='lottery',result_text=$2 WHERE id=$1`, jobID, result)
	return err
}
