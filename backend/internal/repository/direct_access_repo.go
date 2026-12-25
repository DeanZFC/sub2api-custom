package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type directAccessRepository struct{ db *sql.DB }

func NewDirectAccessRepository(db *sql.DB) service.DirectAccessRepository {
	return &directAccessRepository{db: db}
}

var (
	errDirectNotFound = infraerrors.NotFound("DIRECT_ACCESS_NOT_FOUND", "Direct access request not found")
	errDirectConflict = infraerrors.Conflict("DIRECT_ACCESS_CONFLICT", "Direct access already changed. Refresh and try again")
	errDirectPending  = infraerrors.Conflict("DIRECT_ACCESS_PENDING", "There is already a pending direct access request")
	errDirectInactive = infraerrors.Forbidden("DIRECT_ACCESS_USER_INACTIVE", "The user is not active")
)

const directAccessConfigSQL = `SELECT enabled, endpoint, max_ips, instructions FROM direct_access_config WHERE singleton`

func scanDirectConfig(row *sql.Row) (*service.DirectAccessConfig, error) {
	var c service.DirectAccessConfig
	if err := row.Scan(&c.Enabled, &c.Endpoint, &c.MaxIPs, &c.Instructions); err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *directAccessRepository) Config(ctx context.Context) (*service.DirectAccessConfig, error) {
	return scanDirectConfig(r.db.QueryRowContext(ctx, directAccessConfigSQL))
}

func (r *directAccessRepository) SaveConfig(ctx context.Context, c service.DirectAccessConfig) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO direct_access_config(singleton, enabled, endpoint, max_ips, instructions)
		VALUES (TRUE, $1, $2, $3, $4) ON CONFLICT (singleton) DO UPDATE
		SET enabled=excluded.enabled, endpoint=excluded.endpoint, max_ips=excluded.max_ips, instructions=excluded.instructions`,
		c.Enabled, c.Endpoint, c.MaxIPs, c.Instructions)
	return err
}

// The gateway precheck (userID == 0) can only reject an address. Once a key is
// known, the caller must check again with its owner. Both use the primary DB.
func (r *directAccessRepository) Allowed(ctx context.Context, userID int64, ip, host string) (bool, error) {
	addr, err := netip.ParseAddr(ip)
	if userID < 0 || host == "" || err != nil || !addr.Is4() {
		return false, nil
	}
	query := `SELECT EXISTS (SELECT 1 FROM direct_access_config WHERE singleton AND enabled AND endpoint=$1)
		AND EXISTS (SELECT 1 FROM direct_access_grants g JOIN users u ON u.id=g.user_id
			WHERE g.ip=$2 AND u.status='active' AND u.deleted_at IS NULL`
	args := []any{"https://" + strings.ToLower(host), ip}
	if userID != 0 {
		query += " AND g.user_id=$3"
		args = append(args, userID)
	}
	var allowed bool
	err = r.db.QueryRowContext(ctx, query+")", args...).Scan(&allowed)
	return allowed, err
}

const directRequestFields = `r.id, r.user_id, u.email, r.ips, r.previous_ips, r.reason, r.status, r.note,
	r.reviewer_id, r.created_at, r.reviewed_at, r.revoked_at, r.revoked_by, r.revoke_reason`

func scanDirectRequest(row rowScanner, admin bool) (service.DirectAccessRequest, error) {
	var req service.DirectAccessRequest
	fields := []any{&req.ID, &req.UserID, &req.UserEmail, pq.Array(&req.IPs), pq.Array(&req.PreviousIPs),
		&req.Reason, &req.Status, &req.Note, &req.ReviewerID, &req.CreatedAt, &req.ReviewedAt,
		&req.RevokedAt, &req.RevokedBy, &req.RevokeReason}
	var shared []byte
	if admin {
		fields = append(fields, &shared)
	}
	if err := row.Scan(fields...); err != nil {
		return req, err
	}
	if len(shared) > 0 {
		if err := json.Unmarshal(shared, &req.SharedIPCounts); err != nil {
			return req, err
		}
	}
	return req, nil
}

// Keep enablement, URL and grant in one snapshot. A revoked request may be
// older than the change request it cancelled, so sort by the last decision.
func (r *directAccessRepository) State(ctx context.Context, userID int64) (*service.DirectAccessState, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	cfg, err := scanDirectConfig(tx.QueryRowContext(ctx, directAccessConfigSQL))
	if err != nil {
		return nil, err
	}
	state := &service.DirectAccessState{Config: *cfg}
	rows, err := tx.QueryContext(ctx, `SELECT `+directRequestFields+`
		FROM direct_access_requests r JOIN users u ON u.id=r.user_id
		WHERE r.user_id=$1 AND u.status='active' AND u.deleted_at IS NULL
			AND (r.status='approved' OR r.id=(
			SELECT id FROM direct_access_requests WHERE user_id=$1
			ORDER BY COALESCE(revoked_at, reviewed_at, created_at) DESC, id DESC LIMIT 1))
		ORDER BY COALESCE(r.revoked_at, r.reviewed_at, r.created_at) DESC, r.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		req, err := scanDirectRequest(rows, false)
		if err != nil {
			return nil, err
		}
		if state.Latest == nil {
			state.Latest = &req
		}
		if req.Status == "approved" {
			state.Active = &req
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return state, tx.Commit()
}

// Called inside the writer transaction, so a concurrent config edit cannot
// disable approvals or lower the submission cap halfway through a decision.
func checkDirectConfig(ctx context.Context, tx *sql.Tx, n int) error {
	cfg, err := scanDirectConfig(tx.QueryRowContext(ctx, directAccessConfigSQL+" FOR SHARE"))
	if err != nil {
		return err
	}
	if !cfg.Enabled {
		return infraerrors.Forbidden("DIRECT_ACCESS_DISABLED", "Direct access is disabled")
	}
	if n < 1 || n > cfg.MaxIPs {
		return infraerrors.BadRequest("DIRECT_ACCESS_IP_LIMIT", "Invalid number of IP addresses")
	}
	return nil
}

// All mutations lock the owner first, even for an initial application with no
// existing request to lock. This also serializes revocation with resubmission.
func (r *directAccessRepository) Submit(ctx context.Context, userID int64, ips []string, reason string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT status='active' AND deleted_at IS NULL FROM users
		WHERE id=$1 FOR NO KEY UPDATE`, userID).Scan(&active); err != nil {
		return translatePersistenceError(err, errDirectNotFound, nil)
	}
	if !active {
		return errDirectInactive
	}
	if err := checkDirectConfig(ctx, tx, len(ips)); err != nil {
		return err
	}

	var previousID sql.NullInt64
	var previous []string
	var unchanged bool
	err = tx.QueryRowContext(ctx, `SELECT id, ips, ips @> $2::text[] AND ips <@ $2::text[]
		FROM direct_access_requests WHERE user_id=$1 AND status='approved'`, userID, pq.Array(ips)).
		Scan(&previousID, pq.Array(&previous), &unchanged)
	if errors.Is(err, sql.ErrNoRows) {
		previous = []string{}
	} else if err != nil {
		return err
	} else if unchanged {
		return infraerrors.BadRequest("DIRECT_ACCESS_UNCHANGED", "No changes to the approved IP addresses")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO direct_access_requests(user_id, previous_id, previous_ips, ips, reason)
		VALUES ($1, $2, $3, $4, $5)`, userID, previousID, pq.Array(previous), pq.Array(ips), reason)
	if err != nil {
		return translatePersistenceError(err, nil, errDirectPending)
	}
	return tx.Commit()
}

func (r *directAccessRepository) Decide(ctx context.Context, id, actorID int64, action, note string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var userID int64
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT u.id, u.status='active' AND u.deleted_at IS NULL
		FROM users u JOIN direct_access_requests r ON r.user_id=u.id
		WHERE r.id=$1 AND ($2 <> 'withdraw' OR u.id=$3) FOR NO KEY UPDATE OF u`,
		id, action, actorID).Scan(&userID, &active)
	if err != nil {
		return translatePersistenceError(err, errDirectNotFound, nil)
	}

	switch action {
	case "approve":
		if !active {
			return errDirectInactive
		}
		if err := approveDirectAccess(ctx, tx, userID, id, actorID, note); err != nil {
			return err
		}
	case "reject", "withdraw":
		status := "rejected"
		if action == "withdraw" {
			status = "withdrawn"
		}
		err = tx.QueryRowContext(ctx, `UPDATE direct_access_requests
			SET status=$2, reviewer_id=$3, note=$4, reviewed_at=statement_timestamp()
			WHERE id=$1 AND status='pending' RETURNING id`, id, status, actorID, note).Scan(&id)
		if err != nil {
			return translatePersistenceError(err, errDirectConflict, nil)
		}
	case "revoke":
		// Cancel any change first. If id is stale, the transaction rolls back
		// both updates, including the cancellation of a later pending change.
		if _, err = tx.ExecContext(ctx, `UPDATE direct_access_requests
			SET status='withdrawn', reviewed_at=statement_timestamp(), reviewer_id=$2, note=$3
			WHERE user_id=$1 AND status='pending'`, userID, actorID, note); err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `UPDATE direct_access_requests
			SET status='revoked', revoked_at=statement_timestamp(), revoked_by=$2, revoke_reason=$3
			WHERE id=$1 AND status='approved' RETURNING id`, id, actorID, note).Scan(&id)
		if err != nil {
			return translatePersistenceError(err, errDirectConflict, nil)
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM direct_access_grants WHERE user_id=$1`, userID); err != nil {
			return err
		}
	default:
		return infraerrors.BadRequest("DIRECT_ACCESS_INVALID_ACTION", "Invalid direct access action")
	}
	return tx.Commit()
}

func approveDirectAccess(ctx context.Context, tx *sql.Tx, userID, id, actorID int64, note string) error {
	var previousID, currentID sql.NullInt64
	var count int
	err := tx.QueryRowContext(ctx, `SELECT previous_id, cardinality(ips)
		FROM direct_access_requests WHERE id=$1 AND status='pending' FOR UPDATE`, id).Scan(&previousID, &count)
	if err != nil {
		return translatePersistenceError(err, errDirectConflict, nil)
	}
	if err := checkDirectConfig(ctx, tx, count); err != nil {
		return err
	}

	// The previous decision remains an audit record. Never approve an edit
	// based on an authorization that has since been replaced or revoked.
	err = tx.QueryRowContext(ctx, `UPDATE direct_access_requests SET status='superseded'
		WHERE user_id=$1 AND status='approved' RETURNING id`, userID).Scan(&currentID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if currentID != previousID {
		return errDirectConflict
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM direct_access_grants WHERE user_id=$1`, userID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `WITH approved AS (
		UPDATE direct_access_requests SET status='approved', reviewer_id=$2,
			note=$3, reviewed_at=statement_timestamp()
		WHERE id=$1 AND status='pending' RETURNING user_id, id, ips
	) INSERT INTO direct_access_grants (user_id, request_id, ip)
		SELECT user_id, id, unnest(ips)::inet FROM approved`, id, actorID, note)
	return err
}

func (r *directAccessRepository) List(ctx context.Context, f service.DirectAccessFilter) ([]service.DirectAccessRequest, int64, error) {
	var where string
	switch f.View {
	case "pending":
		where = "r.status='pending'"
	case "active":
		where = "r.status='approved'"
	case "history":
		where = "r.status <> 'pending'"
	default:
		return nil, 0, infraerrors.BadRequest("DIRECT_ACCESS_INVALID_VIEW", "Invalid direct access view")
	}
	var args []any
	if q := strings.TrimSpace(f.Search); q != "" {
		if addr, err := netip.ParseAddr(q); err == nil {
			where += " AND r.ips @> ARRAY[$1]::text[]"
			args = append(args, addr.String())
		} else if id, err := strconv.ParseInt(q, 10, 64); err == nil {
			where += " AND r.user_id=$1"
			args = append(args, id)
		} else {
			where += " AND strpos(lower(u.email), lower($1))>0"
			args = append(args, q)
		}
	}
	from := " FROM direct_access_requests r JOIN users u ON u.id=r.user_id WHERE " + where
	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT count(*)"+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Apply pagination before counting other owners sharing each requested
	// address. Counts are available only on the admin path.
	query := `WITH page AS (
		SELECT ` + directRequestFields + from + fmt.Sprintf(" ORDER BY r.id DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2) + `
	) SELECT r.*,
		(SELECT jsonb_object_agg(ip, n) FROM (
			SELECT host(g.ip) AS ip, count(*) AS n
			FROM direct_access_grants g JOIN users owner ON owner.id=g.user_id
			WHERE g.user_id<>r.user_id AND g.ip=ANY(r.ips::inet[])
				AND owner.status='active' AND owner.deleted_at IS NULL
			GROUP BY g.ip
		) counts)
	FROM page r ORDER BY r.id DESC`
	args = append(args, f.PageSize, (f.Page-1)*f.PageSize)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []service.DirectAccessRequest{}
	for rows.Next() {
		req, err := scanDirectRequest(rows, true)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, req)
	}
	return items, total, rows.Err()
}
