package repository

import (
	"context"
	"database/sql"
	"errors"

	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

var _ service.AccountChannelTagManager = (*accountRepository)(nil)

func (r *accountRepository) ListAccountChannelTags(ctx context.Context, includeDeleted bool) ([]service.AccountChannelTag, error) {
	rows, err := r.sql.QueryContext(ctx, `SELECT t.id,t.name,t.color,t.archived,t.deleted_at IS NOT NULL,COUNT(a.id)
 FROM account_channel_tags t
 LEFT JOIN accounts a ON a.channel_tag_id=t.id AND a.deleted_at IS NULL
 WHERE t.deleted_at IS NULL OR $1
 GROUP BY t.id ORDER BY t.deleted_at IS NOT NULL, t.archived, lower(t.name), t.id`, includeDeleted)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	tags := []service.AccountChannelTag{}
	for rows.Next() {
		var t service.AccountChannelTag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.Archived, &t.Deleted, &t.AccountCount); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, rows.Err()
}

func (r *accountRepository) SaveAccountChannelTag(ctx context.Context, tag service.AccountChannelTag) (*service.AccountChannelTag, error) {
	if tag.ID == 0 {
		err := scanSingleRow(ctx, r.sql, `INSERT INTO account_channel_tags(name,color) VALUES ($1,$2) RETURNING id`, []any{tag.Name, tag.Color}, &tag.ID)
		if err != nil {
			return nil, translatePersistenceError(err, nil, service.ErrChannelTagConflict)
		}
		return &tag, nil
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Hold the tag lock before reading live bindings. Concurrent assignments hold
	// FOR SHARE, so the next statement sees everything committed before this lock.
	if err = scanSingleRow(ctx, tx.Client(), `SELECT id FROM account_channel_tags WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, []any{tag.ID}, &tag.ID); err != nil {
		return nil, translatePersistenceError(err, service.ErrChannelTagNotFound, nil)
	}
	if err = scanSingleRow(ctx, tx.Client(), `SELECT COUNT(*) FROM accounts WHERE channel_tag_id=$1 AND deleted_at IS NULL`, []any{tag.ID}, &tag.AccountCount); err != nil {
		return nil, err
	}
	if tag.Archived && tag.AccountCount > 0 {
		return nil, service.ErrChannelTagInUse
	}
	if _, err = tx.Client().ExecContext(ctx, `UPDATE account_channel_tags SET name=$2,color=$3,archived=$4,updated_at=NOW() WHERE id=$1`, tag.ID, tag.Name, tag.Color, tag.Archived); err != nil {
		return nil, translatePersistenceError(err, nil, service.ErrChannelTagConflict)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &tag, nil
}

func (r *accountRepository) DeleteAccountChannelTag(ctx context.Context, id, expectedCount int64) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Serialize with assignments and backfills before taking a fresh snapshot
	// of the live bindings. A stale confirmation rolls back the entire change.
	exec := tx.Client()
	err = scanSingleRow(ctx, exec, `UPDATE account_channel_tags
 SET deleted_at=NOW(), archived=TRUE, updated_at=NOW()
 WHERE id=$1 AND deleted_at IS NULL RETURNING id`, []any{id}, &id)
	if err != nil {
		return translatePersistenceError(err, service.ErrChannelTagNotFound, nil)
	}
	var ids []int64
	err = scanSingleRow(ctx, exec, `SELECT ARRAY(
 SELECT id FROM accounts WHERE channel_tag_id=$1 AND deleted_at IS NULL ORDER BY id FOR UPDATE
)`, []any{id}, pq.Array(&ids))
	if err != nil {
		return err
	}
	if int64(len(ids)) != expectedCount {
		return service.ErrChannelTagBindingsChanged
	}
	return r.commitChannelTagBindings(ctx, tx, ids, 0)
}

func lockActiveChannelTag(ctx context.Context, exec sqlExecutor, id int64) error {
	if id == 0 {
		return nil
	}
	var found int64
	err := scanSingleRow(ctx, exec, `SELECT id FROM account_channel_tags WHERE id=$1 AND deleted_at IS NULL AND NOT archived FOR SHARE`, []any{id}, &found)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrChannelTagInvalid
	}
	return err
}

// Only the parent stores a binding. This also avoids a race with creation of a
// new shadow during a batch reassignment.
func setAccountChannelTag(ctx context.Context, exec sqlExecutor, accountID, tagID int64) error {
	if err := lockActiveChannelTag(ctx, exec, tagID); err != nil {
		return err
	}
	res, err := exec.ExecContext(ctx, `UPDATE accounts SET channel_tag_id=NULLIF($2::bigint,0)
 WHERE id=$1 AND deleted_at IS NULL AND parent_account_id IS NULL`, accountID, tagID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return service.ErrAccountNotFound
	}
	return nil
}

// Load a whole page or scheduler bucket in one query. For a shadow, resolve the
// parent's binding directly, including when the parent is outside this page.
func (r *accountRepository) loadChannelTagIDs(ctx context.Context, ids []int64) (map[int64]*int64, error) {
	out := map[int64]*int64{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT a.id,owner.channel_tag_id FROM accounts a
 JOIN accounts owner ON owner.id=COALESCE(a.parent_account_id,a.id)
 WHERE a.id=ANY($1) AND owner.deleted_at IS NULL AND owner.channel_tag_id IS NOT NULL`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, tagID int64
		if err = rows.Scan(&id, &tagID); err != nil {
			return nil, err
		}
		out[id] = &tagID
	}
	return out, rows.Err()
}

func filterAccountChannelTag(ctx context.Context, q *dbent.AccountQuery) *dbent.AccountQuery {
	id, ok := service.AccountChannelTagFilter(ctx)
	if !ok {
		return q
	}
	return q.Where(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			b.WriteString("COALESCE(").Ident(s.C("parent_account_id")).WriteString(", ").Ident(s.C("id"))
			b.WriteString(") IN (SELECT id FROM accounts WHERE deleted_at IS NULL AND channel_tag_id ")
			if id == 0 {
				b.WriteString("IS NULL")
			} else {
				b.WriteString("= ").Arg(id)
			}
			b.WriteString(")")
		}))
	})
}

// Return shadow IDs so both the scheduler outbox and the synchronous Redis
// refresh see a changed attribution, even if the shadow belongs to another group.
func channelTagShadowIDs(ctx context.Context, exec sqlExecutor, ids []int64) ([]int64, error) {
	rows, err := exec.QueryContext(ctx, `SELECT id FROM accounts WHERE parent_account_id=ANY($1) AND deleted_at IS NULL`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var shadows []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		shadows = append(shadows, id)
	}
	return shadows, rows.Err()
}

func (r *accountRepository) AssignAccountChannelTag(ctx context.Context, req service.AccountChannelTagAssignment) (*service.AccountChannelTagAssignmentResult, error) {
	tagID := *req.ChannelTagID
	preview := *req.Preview
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	exec := tx.Client()
	if err := lockActiveChannelTag(ctx, exec, tagID); err != nil {
		return nil, err
	}
	query := `SELECT id,COALESCE(channel_tag_id,0) FROM accounts
 WHERE id=ANY($1) AND parent_account_id IS NULL AND deleted_at IS NULL ORDER BY id`
	if !preview {
		query += " FOR UPDATE"
	}
	rows, err := exec.QueryContext(ctx, query, pq.Array(req.AccountIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := &service.AccountChannelTagAssignmentResult{}
	ids := make([]int64, 0, len(req.AccountIDs))
	for rows.Next() {
		var id, current int64
		if err = rows.Scan(&id, &current); err != nil {
			return nil, err
		}
		result.Matched++
		if current == tagID || (req.OnlyUntagged && current != 0) {
			continue
		}
		if current != 0 {
			result.Overwritten++
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result.Changed = len(ids)
	if preview || result.Changed == 0 {
		return result, nil
	}
	if err := r.commitChannelTagBindings(ctx, tx, ids, tagID); err != nil {
		return nil, err
	}
	return result, nil
}

// The caller holds row locks on the affected accounts in id order.
func (r *accountRepository) commitChannelTagBindings(ctx context.Context, tx *dbent.Tx, ids []int64, tagID int64) error {
	if len(ids) == 0 {
		return tx.Commit()
	}
	exec := tx.Client()
	if _, err := exec.ExecContext(ctx, `UPDATE accounts SET channel_tag_id=NULLIF($2::bigint,0),updated_at=NOW() WHERE id=ANY($1)`, pq.Array(ids), tagID); err != nil {
		return err
	}
	shadows, err := channelTagShadowIDs(ctx, exec, ids)
	if err != nil {
		return err
	}
	ids = append(ids, shadows...)
	if err := enqueueSchedulerOutbox(ctx, exec, service.SchedulerOutboxEventAccountBulkChanged, nil, nil, map[string]any{"account_ids": ids}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.syncSchedulerAccountSnapshots(ctx, ids)
	return nil
}
