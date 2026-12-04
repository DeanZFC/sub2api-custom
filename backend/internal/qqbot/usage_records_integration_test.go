//go:build integration

package qqbot

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestUsageRecordsDeliveryLocksBindingAndActiveUser(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db := testDB(t)
	s := savedBot(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	j := usageRecordsTestJob(c)
	j.MemberID = "member"
	who, err := s.usageRecordsIdentity(ctx, c, j)
	require.NoError(t, err)
	require.Equal(t, uid, who.userID)
	entered := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"test","expires_in":7200}`))
		case "/v2/users/member/files":
			requests.Add(1)
			_, _ = w.Write([]byte(`{"file_info":"private"}`))
		case "/v2/users/member/messages":
			requests.Add(1)
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	done := make(chan error, 1)
	go func() { done <- s.deliverUsageReport(ctx, j, who, "", []byte("private-png"), 1) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("private delivery did not start")
	}
	for _, statement := range []string{`DELETE FROM qq_bot_bindings WHERE user_id=$1`, `UPDATE users SET status='disabled' WHERE id=$1`} {
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout='150ms'`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, statement, uid)
		var pg *pq.Error
		require.True(t, errors.As(err, &pg), "authorized delivery must hold the row lock")
		require.Equal(t, "55P03", string(pg.Code))
		require.NoError(t, tx.Rollback())
	}
	close(release)
	require.NoError(t, <-done)
	_, err = db.ExecContext(ctx, `DELETE FROM qq_bot_bindings WHERE user_id=$1`, uid)
	require.NoError(t, err)
	require.ErrorIs(t, s.deliverUsageReport(ctx, j, who, "", []byte("private-png"), 1), errUsageIdentity)
	require.EqualValues(t, 2, requests.Load(), "a revoked snapshot must not upload or send")
}

func TestUsageRecordsRealBindingCannotSwitchReportOwner(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	a, b := user(t, db), user(t, db)
	bind(t, db, a, "member")
	c, err := s.Config(ctx)
	require.NoError(t, err)
	j := usageRecordsTestJob(c)
	j.MemberID = "member"
	original, err := s.usageRecordsIdentity(ctx, c, j)
	require.NoError(t, err)
	require.Equal(t, a, original.userID)
	_, err = db.Exec(`UPDATE qq_bot_bindings SET user_id=$1,created_at=clock_timestamp() WHERE app_id=$2 AND member_id=$3`, b, c.AppID, j.MemberID)
	require.NoError(t, err)
	s.qqURL = "http://127.0.0.1:1" // Any attempt to deliver would fail with a different error.
	require.ErrorIs(t, s.deliverUsageReport(ctx, j, original, "old report", nil, 1), errUsageIdentity)
	current, err := s.usageRecordsIdentity(ctx, c, j)
	require.NoError(t, err)
	require.Equal(t, b, current.userID)
	_, err = db.Exec(`UPDATE users SET status='disabled' WHERE id=$1`, b)
	require.NoError(t, err)
	require.ErrorIs(t, s.deliverUsageReport(ctx, j, current, "new report", nil, 1), errUsageIdentity)
}
