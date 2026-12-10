package repository

import (
	"context"
	"database/sql"
	"errors"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type userTagRepository struct{ db *sql.DB }

func NewUserTagRepository(db *sql.DB) service.UserTagRepository { return &userTagRepository{db} }

func (r *userTagRepository) List(ctx context.Context) ([]service.UserTagConfig, error) {
	rows, err := r.db.QueryContext(ctx, `WITH members AS (
		SELECT m.tag_id, count(*) AS n FROM user_tag_members m JOIN users u ON u.id=m.user_id
		WHERE u.deleted_at IS NULL GROUP BY m.tag_id
	) SELECT t.id,t.name,t.color,coalesce(m.n,0),g.id,gr.rate_multiplier
	FROM user_tags t LEFT JOIN members m ON m.tag_id=t.id
	LEFT JOIN user_tag_group_rates gr ON gr.tag_id=t.id
	LEFT JOIN groups g ON g.id=gr.group_id AND g.deleted_at IS NULL ORDER BY t.id,g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := []service.UserTagConfig{}
	for rows.Next() {
		var tag service.UserTagConfig
		var group sql.NullInt64
		var rate sql.NullFloat64
		if err := rows.Scan(&tag.ID, &tag.Name, &tag.Color, &tag.Members, &group, &rate); err != nil {
			return nil, err
		}
		if len(tags) == 0 || tags[len(tags)-1].ID != tag.ID {
			tag.Rates = map[int64]float64{}
			tags = append(tags, tag)
		}
		if group.Valid {
			tags[len(tags)-1].Rates[group.Int64] = rate.Float64
		}
	}
	return tags, rows.Err()
}

var (
	errTagNotFound = infraerrors.NotFound("USER_TAG_NOT_FOUND", "User tag not found")
	errTagExists   = infraerrors.Conflict("USER_TAG_EXISTS", "A tag with this name already exists")
)

func (r *userTagRepository) Delete(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM user_tags WHERE id=$1`, id)
	return err
}

func (r *userTagRepository) Save(ctx context.Context, id int64, name, color string) (service.UserTag, error) {
	var row *sql.Row
	if id == 0 {
		row = r.db.QueryRowContext(ctx, `INSERT INTO user_tags(name,color) VALUES ($1,$2) RETURNING id,name,color`, name, color)
	} else {
		row = r.db.QueryRowContext(ctx, `UPDATE user_tags SET name=$1,color=$2 WHERE id=$3 RETURNING id,name,color`, name, color, id)
	}
	var t service.UserTag
	err := row.Scan(&t.ID, &t.Name, &t.Color)
	return t, translatePersistenceError(err, errTagNotFound, errTagExists)
}

func (r *userTagRepository) SetMembers(ctx context.Context, id int64, users []int64, add bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM user_tags WHERE id=$1 FOR UPDATE`, id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return errTagNotFound
	}
	if err != nil {
		return err
	}
	if add {
		var count int
		err = tx.QueryRowContext(ctx, `WITH targets AS MATERIALIZED (
			SELECT id FROM users WHERE id=ANY($2) AND deleted_at IS NULL ORDER BY id FOR SHARE
		), added AS (
			INSERT INTO user_tag_members(tag_id,user_id) SELECT $1,id FROM targets ON CONFLICT DO NOTHING
		) SELECT count(*) FROM targets`, id, pq.Array(users)).Scan(&count)
		if err == nil && count != len(users) {
			return infraerrors.BadRequest("INVALID_USER_IDS", "Some selected users no longer exist")
		}
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM user_tag_members WHERE tag_id=$1 AND user_id=ANY($2)`, id, pq.Array(users))
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *userTagRepository) SetRate(ctx context.Context, tagID, groupID int64, rate *float64) error {
	if rate == nil {
		_, err := r.db.ExecContext(ctx, `DELETE FROM user_tag_group_rates WHERE tag_id=$1 AND group_id=$2`, tagID, groupID)
		return err
	}
	result, err := r.db.ExecContext(ctx, `INSERT INTO user_tag_group_rates(tag_id,group_id,rate_multiplier)
		SELECT t.id,g.id,$3 FROM user_tags t CROSS JOIN groups g
		WHERE t.id=$1 AND g.id=$2 AND g.deleted_at IS NULL
		ON CONFLICT(tag_id,group_id) DO UPDATE SET rate_multiplier=excluded.rate_multiplier`, tagID, groupID, *rate)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return infraerrors.NotFound("TAG_GROUP_NOT_FOUND", "User tag or group not found")
	}
	return err
}

// Without group IDs return just overrides for list/display callers. A billing
// request supplies the possible group IDs so their defaults are also frozen.
func (r *userGroupRateRepository) EffectiveGroupPrices(ctx context.Context, userID int64, groupIDs ...int64) (map[int64]service.GroupPrice, error) {
	query := `SELECT group_id, rate_multiplier, CASE WHEN tag_id IS NULL THEN 'personal' ELSE 'tag' END,
		coalesce(tag_id,0), coalesce(tag_name,'') FROM user_effective_group_rates WHERE user_id=$1`
	args := []any{userID}
	if len(groupIDs) > 0 {
		query = `SELECT g.id, coalesce(r.rate_multiplier,g.rate_multiplier),
			CASE WHEN r.group_id IS NULL THEN 'group' WHEN r.tag_id IS NULL THEN 'personal' ELSE 'tag' END,
			coalesce(r.tag_id,0),coalesce(r.tag_name,'')
			FROM groups g LEFT JOIN (
				SELECT group_id,rate_multiplier,tag_id,tag_name FROM user_effective_group_rates WHERE user_id=$1 AND group_id=ANY($2)
			) r ON r.group_id=g.id WHERE g.id=ANY($2) AND g.deleted_at IS NULL`
		args = append(args, pq.Array(groupIDs))
	}
	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64]service.GroupPrice{}
	for rows.Next() {
		var group int64
		var p service.GroupPrice
		if err := rows.Scan(&group, &p.Rate, &p.Source, &p.TagID, &p.TagName); err != nil {
			return nil, err
		}
		result[group] = p
	}
	return result, rows.Err()
}
