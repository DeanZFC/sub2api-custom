package qqbot

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Only the authenticated site entry points supply a user ID. A QQ callback
// always resolves the current binding under the same locks as reward writes.
type activityActor struct {
	siteUserID int64
	appID      string
	job        Job
}

func qqActor(c Config, j Job) activityActor {
	return activityActor{appID: c.AppID, job: j}
}

var ErrActivityAccount = errors.New("网站账号不存在或已停用")

func siteMember(ctx context.Context, db queryRower, appID string, uid int64) (string, error) {
	var member string
	err := db.QueryRowContext(ctx, `SELECT COALESCE(b.member_id,'') FROM users u
 LEFT JOIN qq_bot_bindings b ON b.app_id=$1 AND b.user_id=u.id
 WHERE u.id=$2 AND u.status='active' AND u.deleted_at IS NULL`, appID, uid).Scan(&member)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrActivityAccount
	}
	return member, err
}

func lockActivitySettings(ctx context.Context, tx *sql.Tx) (Config, error) {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared(71427101)`); err != nil {
		return Config{}, err
	}
	return activitySettings(ctx, tx)
}

// Lock order is shared by both channels and by administrative unbinding.
// A website check-in keeps the current member ID for rebind protection, but
// never assigns a group or trusts a caller-supplied QQ identity.
func (a *activityActor) resolve(ctx context.Context, tx *sql.Tx) (Config, int64, string, error) {
	c, err := lockActivitySettings(ctx, tx)
	if err != nil {
		return c, 0, "", err
	}
	if a.siteUserID == 0 && (!c.Enabled || a.appID != c.AppID || !c.allows(a.job.GroupID) || c.groupPolicy(a.job.GroupID).DisableActivities) {
		return c, 0, "当前群未启用机器人。", nil
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,272))`, c.AppID); err != nil {
		return c, 0, "", err
	}
	if a.siteUserID != 0 {
		a.job.MemberID, err = siteMember(ctx, tx, c.AppID, a.siteUserID)
		return c, a.siteUserID, "", err
	}
	uid, err := boundUser(ctx, tx, c.AppID, a.job.MemberID)
	if errors.Is(err, sql.ErrNoRows) {
		return c, 0, bindFirst, nil
	}
	return c, uid, "", err
}

// The website account owns attendance across all apps. Also guard the same
// bound QQ identity against signing twice after an administrative rebind.
// An empty member ID must never match other website users.
func checkinToday(ctx context.Context, db queryRower, uid int64, appID, member string, at time.Time) (done, counted bool, err error) {
	start := beijingDayStart(at)
	err = db.QueryRowContext(ctx, `SELECT COUNT(*)>0,COALESCE(BOOL_OR(checkin_counted AND user_id=$1),false)
 FROM qq_bot_rewards WHERE kind='checkin' AND created_at >= $4 AND created_at < $5
 AND (user_id=$1 OR ($3<>'' AND app_id=$2 AND member_id=$3))`, uid, appID, member, start, start.AddDate(0, 0, 1)).Scan(&done, &counted)
	return
}
