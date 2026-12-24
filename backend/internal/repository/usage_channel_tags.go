package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// The effective label is only evaluated on admin pages. Active ranges for an
// account cannot overlap. Projecting only distinct account IDs from each batch
// and checking transaction visibility keeps every log in exactly one bucket.
const taggedUsageLogs = `(
 SELECT l.*, COALESCE(l.channel_tag_id, bf.tag_id, 0) AS effective_channel_tag_id
 FROM usage_logs l
 LEFT JOIN (
    SELECT unnest(account_ids) AS aid, channel_tag_id AS tag_id, start_at, end_at, log_snapshot
    FROM usage_channel_tag_backfills WHERE revoked_at IS NULL
 ) bf ON l.channel_tag_id IS NULL AND bf.aid=l.account_id
    AND l.created_at>=bf.start_at AND l.created_at<bf.end_at
    AND (l.sync_xid IS NULL OR txid_visible_in_snapshot(l.sync_xid,bf.log_snapshot))
)`

func usageTagTable(id *int64, alias string) string {
	table := "usage_logs"
	if id != nil {
		table = taggedUsageLogs
		if alias == "" {
			alias = "usage_logs"
		}
	}
	if alias != "" {
		table += " " + alias
	}
	return table
}

func appendUsageTagConditions(conditions []string, args []any, f UsageLogFilters, prefix string) ([]string, []any) {
	if f.ChannelTagID != nil {
		args = append(args, *f.ChannelTagID)
		conditions = append(conditions, fmt.Sprintf("%seffective_channel_tag_id = $%d", prefix, len(args)))
	}
	if f.AccountTagID != nil {
		// Match the live account list, including shadows that inherit their parent's tag.
		// A deleted account has no current binding, even for the untagged selection.
		match := "IS NULL"
		if *f.AccountTagID != 0 {
			args = append(args, *f.AccountTagID)
			match = fmt.Sprintf("= $%d", len(args))
		}
		conditions = append(conditions, prefix+`account_id IN (
			SELECT a.id FROM accounts a
			JOIN accounts owner ON owner.id = COALESCE(a.parent_account_id, a.id)
			WHERE a.deleted_at IS NULL AND owner.deleted_at IS NULL AND owner.channel_tag_id `+match+")")
	}
	return conditions, args
}

func (r *usageLogRepository) GetChannelTagUsage(ctx context.Context, f UsageLogFilters, byAccount bool) ([]service.ChannelTagUsage, error) {
	conditions, args := usageLogConditions(f)
	// Pre-aggregate at account granularity so names are joined only for the
	// requested drill-down. No per-tag/per-account query or client-side totals.
	cols, join, group := "0::bigint, ''::text", "", ""
	if byAccount {
		cols = "s.account_id, COALESCE(a.name, '')"
		join = " LEFT JOIN accounts a ON a.id=s.account_id"
		group = ", s.account_id, a.name"
	}
	query := `WITH scoped AS (
   SELECT effective_channel_tag_id AS tag_id, account_id, COUNT(*) AS requests,
   SUM(` + upstreamInputSQL + `) AS inputs, SUM(output_tokens) AS outputs,
   SUM(cache_creation_tokens + ` + upstreamReadsSQL + `) AS cache_tokens,
   SUM(actual_cost) AS actual_cost,
   SUM(COALESCE(account_stats_cost,total_cost)*COALESCE(account_rate_multiplier,1)) AS account_cost
   FROM ` + taggedUsageLogs + ` t ` + buildWhere(conditions) + `
   GROUP BY effective_channel_tag_id, account_id
 )
 SELECT s.tag_id, ` + cols + `, COUNT(*), SUM(s.requests), SUM(s.inputs), SUM(s.outputs),
  SUM(s.cache_tokens), SUM(s.actual_cost), SUM(s.account_cost)
 FROM scoped s` + join + ` GROUP BY s.tag_id` + group + ` ORDER BY SUM(s.account_cost) DESC, s.tag_id`
	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]service.ChannelTagUsage, 0)
	for rows.Next() {
		var v service.ChannelTagUsage
		if err := rows.Scan(&v.ChannelTagID, &v.AccountID, &v.AccountName, &v.AccountCount, &v.Requests, &v.InputTokens, &v.OutputTokens, &v.CacheTokens, &v.ActualCost, &v.AccountCost); err != nil {
			return nil, err
		}
		v.TotalTokens = v.InputTokens + v.OutputTokens + v.CacheTokens
		items = append(items, v)
	}
	return items, rows.Err()
}

// A nil expected count is a dry run. Serialize only writers to the small
// overlay table, never the gateway or usage log inserts. Both the count and the
// membership snapshot come from the very same SQL statement.
func (r *usageLogRepository) BackfillUsageTags(ctx context.Context, b service.UsageTagBackfill, actor int64, expected *int64) (*service.UsageTagBackfillResult, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if expected != nil {
		if _, err = tx.ExecContext(ctx, "LOCK TABLE usage_channel_tag_backfills IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return nil, err
		}
	}
	if err = lockActiveChannelTag(ctx, tx, b.ChannelTagID); err != nil {
		return nil, err
	}
	ids := pq.Array(b.AccountIDs)
	var overlap bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM usage_channel_tag_backfills
  WHERE revoked_at IS NULL AND account_ids && $1::bigint[] AND start_at<$3 AND end_at>$2)`, ids, b.Start, b.End).Scan(&overlap); err != nil {
		return nil, err
	}
	if overlap {
		return nil, service.ErrUsageTagOverlap
	}
	var result service.UsageTagBackfillResult
	var snapshot string
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(actual_cost),0),
  COALESCE(SUM(COALESCE(account_stats_cost,total_cost)*COALESCE(account_rate_multiplier,1)),0),
  txid_current_snapshot()::text
 FROM usage_logs WHERE channel_tag_id IS NULL AND account_id=ANY($1)
  AND created_at >= $2 AND created_at < $3`, ids, b.Start, b.End).Scan(&result.Requests, &result.ActualCost, &result.AccountCost, &snapshot)
	if err != nil {
		return nil, err
	}
	if expected == nil {
		return &result, nil
	}
	if result.Requests == 0 || *expected != result.Requests {
		return nil, service.ErrUsageTagPreviewChanged
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO usage_channel_tag_backfills
 (channel_tag_id,account_ids,start_at,end_at,timezone,log_snapshot,requests,created_by)
 VALUES($1,$2,$3,$4,$5,$6::txid_snapshot,$7,$8) RETURNING id`, b.ChannelTagID, ids, b.Start, b.End, b.Timezone, snapshot, result.Requests, actor).Scan(&result.ID)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *usageLogRepository) ListUsageTagBackfills(ctx context.Context, beforeID int64) ([]service.UsageTagBackfill, error) {
	rows, err := r.sql.QueryContext(ctx, `SELECT id,channel_tag_id,account_ids,start_at,end_at,timezone,requests,created_at
 FROM usage_channel_tag_backfills WHERE revoked_at IS NULL AND ($1::bigint = 0 OR id < $1) ORDER BY id DESC LIMIT 50`, beforeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []service.UsageTagBackfill{}
	for rows.Next() {
		var v service.UsageTagBackfill
		if err := rows.Scan(&v.ID, &v.ChannelTagID, pq.Array(&v.AccountIDs), &v.Start, &v.End, &v.Timezone, &v.Requests, &v.CreatedAt); err != nil {
			return nil, err
		}
		loc, err := time.LoadLocation(v.Timezone)
		if err != nil {
			return nil, err
		}
		v.StartDate = v.Start.In(loc).Format(time.DateOnly)
		v.EndDate = v.End.In(loc).AddDate(0, 0, -1).Format(time.DateOnly)
		items = append(items, v)
	}
	return items, rows.Err()
}

func (r *usageLogRepository) RevokeUsageTagBackfill(ctx context.Context, id, actor int64) error {
	res, err := r.sql.ExecContext(ctx, `UPDATE usage_channel_tag_backfills SET revoked_by=$1,revoked_at=NOW() WHERE id=$2 AND revoked_at IS NULL`, actor, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return service.ErrUsageTagBatchNotFound
	}
	return nil
}
