package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

func beijingDayStart(at time.Time) time.Time {
	local := at.In(time.FixedZone("Asia/Shanghai", 8*3600))
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
}

type rankingEntry struct {
	Kind   string
	Rank   int
	UserID int64
	Email  string
}

// Compute both rankings in a single database snapshot. Fetch emails only for
// the winners; callers must mask them before displaying them in group replies.
func dailyRankingEntries(ctx context.Context, tx *sql.Tx, start, end time.Time) ([]rankingEntry, error) {
	rows, err := tx.QueryContext(ctx, `WITH daily AS (
 SELECT l.user_id,
   SUM(COALESCE(l.input_tokens,0)::numeric+COALESCE(l.output_tokens,0)::numeric+COALESCE(l.cache_creation_tokens,0)::numeric+COALESCE(l.cache_read_tokens,0)::numeric) AS tokens,
   SUM(COALESCE(l.actual_cost,0)) AS amount,
   MAX(l.created_at) FILTER(WHERE COALESCE(l.input_tokens,0)::numeric+COALESCE(l.output_tokens,0)::numeric+COALESCE(l.cache_creation_tokens,0)::numeric+COALESCE(l.cache_read_tokens,0)::numeric > 0) AS token_at,
   MAX(l.created_at) FILTER(WHERE l.actual_cost > 0) AS amount_at
 FROM usage_logs l JOIN users u ON u.id=l.user_id
 WHERE u.status='active' AND u.deleted_at IS NULL AND l.created_at >= $1 AND l.created_at < $2
 GROUP BY l.user_id
), tokens AS (
 SELECT user_id,ROW_NUMBER() OVER(ORDER BY tokens DESC,token_at ASC,user_id ASC) AS position FROM daily WHERE tokens>0
), amount AS (
 SELECT user_id,ROW_NUMBER() OVER(ORDER BY amount DESC,amount_at ASC,user_id ASC) AS position FROM daily WHERE amount>0
)
SELECT ranked.kind,ranked.position,ranked.user_id,u.email
FROM (
 SELECT 'tokens' AS kind,position,user_id FROM tokens WHERE position <= $3
 UNION ALL SELECT 'amount',position,user_id FROM amount WHERE position <= $3
) ranked JOIN users u ON u.id=ranked.user_id
ORDER BY 1,2`, start, end, rankingTopN)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var entries []rankingEntry
	for rows.Next() {
		var entry rankingEntry
		if err = rows.Scan(&entry.Kind, &entry.Rank, &entry.UserID, &entry.Email); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func maskRankingEmail(email string) string {
	email = strings.TrimSpace(email)
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") || strings.ContainsAny(email, "\r\n\t ") {
		return "邮箱不可用"
	}
	name := []rune(local)
	// Short names must still hide at least one character. Names of one or two
	// characters are hidden completely rather than exposing the whole address.
	if len(name) <= 2 {
		return "****@" + domain
	}
	prefix, suffix := 1, 1
	if len(name) > 5 {
		prefix, suffix = 3, 2
	}
	return string(name[:prefix]) + "****" + string(name[len(name)-suffix:]) + "@" + domain
}

func rankingTitle(kind string) string {
	if kind == "tokens" {
		return "Token 消耗榜"
	}
	return "消费金额榜"
}

type rankingBoard struct {
	Title string
	Rows  []SiteRankingRow
}

type SiteRankingRow struct {
	Rank  int    `json:"rank"`
	Email string `json:"email"` // Already masked before the row reaches any renderer.
}

type SiteRankings struct {
	Date   string           `json:"date"`
	Tokens []SiteRankingRow `json:"tokens"`
	Amount []SiteRankingRow `json:"amount"`
}

func (r SiteRankings) clone() SiteRankings {
	r.Tokens = slices.Clone(r.Tokens)
	r.Amount = slices.Clone(r.Amount)
	return r
}

// Share one short-lived, masked result between website and bot queries.
// Settlement always recomputes the complete day in its own transaction.
type rankingCache struct {
	once sync.Once
	gate chan struct{}
	at   time.Time
	data SiteRankings
}

func (s *Service) SiteRankings(ctx context.Context) (SiteRankings, error) {
	return s.siteRankingsAt(ctx, time.Now())
}

func (s *Service) siteRankingsAt(ctx context.Context, now time.Time) (SiteRankings, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cache := &s.rankings
	cache.once.Do(func() { cache.gate = make(chan struct{}, 1) })
	select {
	case cache.gate <- struct{}{}:
		defer func() { <-cache.gate }()
	case <-ctx.Done():
		return SiteRankings{}, ctx.Err()
	}
	date := day(now)
	if cache.data.Date == date && !now.Before(cache.at) && now.Sub(cache.at) < 30*time.Second {
		return cache.data.clone(), nil
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SiteRankings{}, err
	}
	defer func() { _ = tx.Rollback() }()
	entries, err := dailyRankingEntries(ctx, tx, beijingDayStart(now), now)
	if err != nil {
		return SiteRankings{}, err
	}
	cache.at, cache.data = now, makeSiteRankings(date, entries)
	return cache.data.clone(), nil
}

func makeSiteRankings(date string, entries []rankingEntry) SiteRankings {
	r := SiteRankings{Date: date, Tokens: []SiteRankingRow{}, Amount: []SiteRankingRow{}}
	for _, entry := range entries {
		row := SiteRankingRow{Rank: entry.Rank, Email: maskRankingEmail(entry.Email)}
		switch entry.Kind {
		case "tokens":
			r.Tokens = append(r.Tokens, row)
		case "amount":
			r.Amount = append(r.Amount, row)
		}
	}
	return r
}

func (s *Service) todayRankings(ctx context.Context, now time.Time) (activityReport, error) {
	rankings, err := s.siteRankingsAt(ctx, now)
	if err != nil {
		return activityReport{}, err
	}
	return rankings.report(), nil
}

func (r SiteRankings) report() activityReport {
	return activityReport{
		Title: "今日排行榜", Command: "今日排行榜", Subtitle: r.Date + " · 前 10 名（北京时间）", Footer: "仅展示脱敏邮箱和名次；已开启的奖励次日 00:10（北京时间）自动发放。",
		Boards: []rankingBoard{
			{Title: rankingTitle("tokens"), Rows: r.Tokens},
			{Title: rankingTitle("amount"), Rows: r.Amount},
		},
	}
}

func (s *Service) startRankingMonitor(ctx context.Context) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		scan := func() {
			q, cancel := context.WithTimeout(ctx, 45*time.Second)
			err := s.settleDueRankings(q, time.Now())
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.Warn("qqbot daily ranking settlement failed", "error", err)
			}
		}
		scan()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				scan()
			}
		}
	}()
}

func (s *Service) settleDueRankings(ctx context.Context, now time.Time) error {
	c, err := activitySettings(ctx, s.db)
	if err != nil {
		return err
	}
	// Allow ten minutes for asynchronous usage records to finish arriving.
	cutoff := beijingDayStart(now.Add(-10*time.Minute)).AddDate(0, 0, -1)
	rows, err := s.db.QueryContext(ctx, `SELECT d::date::text FROM generate_series(
 (SELECT MIN(effective_day)::timestamp FROM qq_bot_ranking_config_versions WHERE app_id=''),$1::date::timestamp,INTERVAL '1 day') d
 WHERE NOT EXISTS(SELECT 1 FROM qq_bot_ranking_settlements s WHERE s.ranking_day=d::date)
 ORDER BY d LIMIT 7`, cutoff.Format("2006-01-02"))
	if err != nil {
		return err
	}
	var dates []string
	for rows.Next() {
		var date string
		if err = rows.Scan(&date); err != nil {
			_ = rows.Close()
			return err
		}
		dates = append(dates, date)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, date := range dates {
		if err = s.settleRankingDay(ctx, c.AppID, date, now); err != nil {
			return err
		}
	}
	return s.settlePendingRankingRewards(ctx, c, now)
}

func (s *Service) settleRankingDay(ctx context.Context, appID, date string, now time.Time) error {
	start, err := time.ParseInLocation("2006-01-02", date, time.FixedZone("Asia/Shanghai", 8*3600))
	if err != nil {
		return err
	}
	if now.Before(start.AddDate(0, 0, 1).Add(10 * time.Minute)) {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := lockActivitySettings(ctx, tx)
	if err != nil {
		return err
	}
	if c.AppID != appID {
		return nil
	}
	// Keep binding metadata stable and use the same lock order as other grants.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,272))`, appID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, rankingConfigLock); err != nil {
		return err
	}
	cfg, err := rankingRulesForDay(ctx, tx, date)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	// Recheck under the site-wide lock. A different bot may already have
	// settled this day, including before the site schedule was introduced.
	result, err := tx.ExecContext(ctx, `INSERT INTO qq_bot_ranking_settlements(app_id,ranking_day,rules,settled_at)
 SELECT $1,$2::date,$3::jsonb,$4 WHERE NOT EXISTS (SELECT 1 FROM qq_bot_ranking_settlements WHERE ranking_day=$2::date)
 ON CONFLICT DO NOTHING`, appID, date, string(raw), now)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	if !cfg.RewardsEnabled {
		return tx.Commit()
	}
	entries, err := dailyRankingEntries(ctx, tx, start, start.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	prizeFor := func(entry rankingEntry) GrowthReward {
		prizes := cfg.TokenRewards
		if entry.Kind == "amount" {
			prizes = cfg.AmountRewards
		}
		for _, prize := range prizes {
			if prize.Rank == entry.Rank {
				return prize.Reward
			}
		}
		return GrowthReward{}
	}
	// Lock accounts in a fixed order even if the two boards have different winners.
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].UserID < entries[j].UserID })
	// Lock the full, already sorted recipient set before coupon template locks.
	// Admin batch issuance uses the same order, preventing user/template deadlocks.
	for _, entry := range entries {
		if _, err = tx.ExecContext(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, entry.UserID); err != nil {
			return err
		}
	}
	grants := 0
	var invalidations []int64
	for _, entry := range entries {
		reward := prizeFor(entry)
		if !reward.enabled() {
			continue
		}
		var uid int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL FOR UPDATE`, entry.UserID).Scan(&uid)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		key := fmt.Sprintf("site-ranking:%s:%s:%d", date, entry.Kind, uid)
		if err = reward.validate(); err != nil {
			return err
		}
		rewardJSON, marshalErr := json.Marshal(reward)
		if marshalErr != nil {
			return marshalErr
		}
		result, err = tx.ExecContext(ctx, `INSERT INTO qq_bot_ranking_claims(app_id,ranking_day,ranking_kind,rank,user_id,source_key,reward,created_at,claimed_at)
 SELECT $1,$2::date,$3,$4,$5,$6,$7::jsonb,$8,$8 WHERE NOT EXISTS (
   SELECT 1 FROM qq_bot_ranking_claims WHERE ranking_day=$2::date AND ranking_kind=$3 AND user_id=$5)
 ON CONFLICT DO NOTHING`, appID, date, entry.Kind, entry.Rank, uid, key, string(rewardJSON), now)
		if err != nil {
			return err
		}
		count, err = result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
			continue
		}
		job, jobErr := rankingRewardJob(ctx, tx, appID, uid)
		if jobErr != nil {
			return jobErr
		}
		granted, grantErr := grantActivityReward(ctx, tx, c, job, uid, key, "ranking", rankingClaimName(date, entry.Kind, entry.Rank), reward, now)
		if grantErr != nil {
			return grantErr
		}
		if granted {
			if err = enqueueRankingRewardNotification(ctx, tx, c, job, key, date, entry.Kind, entry.Rank, reward); err != nil {
				return err
			}
		}
		if granted && reward.Type == "balance" {
			invalidations = append(invalidations, uid)
		}
		grants += int(count)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE qq_bot_ranking_settlements SET reward_count=$3 WHERE app_id=$1 AND ranking_day=$2`, appID, date, grants); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for _, uid := range invalidations {
		s.invalidate(ctx, uid)
	}
	return nil
}
