package qqbot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

// Exercise the complete follow-up path: the account SELECT succeeds, then a
// later write fails. The error must never publish the already-read result.
func TestPersonalQueryWriteFailuresNeverPublishResults(t *testing.T) {
	for _, kind := range []string{"account_balance", "today_usage"} {
		for _, failure := range []string{"audit", "plan_cleanup", "result_save"} {
			t.Run(kind+"/"+failure, func(t *testing.T) {
				db, mock, err := sqlmock.New()
				require.NoError(t, err)
				t.Cleanup(func() { _ = db.Close() })
				c := accountQueryConfig()
				c.HistoryMessages, c.ImageEnabled = 0, false
				j := Job{ID: "current", AppID: c.AppID, EventType: groupAtMessageCreate, GroupID: "group", MemberID: "trusted-member", MessageID: "message", CreatedAt: time.Now()}
				mock.ExpectBegin()
				mock.ExpectExec("SELECT pg_advisory_xact_lock_shared").WillReturnResult(sqlmock.NewResult(0, 1))
				expectAccountQueryConfig(t, mock, c)
				mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
				for range 3 {
					mock.ExpectQuery("INSERT INTO qq_bot_daily_usage").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
				}
				mock.ExpectExec("UPDATE qq_bot_jobs SET kind").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
				previous, err := json.Marshal(SiteQueryDecision{Kind: kind, Page: 1, Status: "succeeded"})
				require.NoError(t, err)
				mock.ExpectQuery("SELECT site_query,status").WillReturnRows(sqlmock.NewRows([]string{"site_query", "status"}).AddRow(previous, "completed"))
				expectAccountQueryConfig(t, mock, c)
				if kind == "account_balance" {
					mock.ExpectQuery("SELECT u.balance").WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(12.5))
				} else {
					mock.ExpectBegin()
					mock.ExpectQuery("SELECT b.user_id FROM qq_bot_bindings").WithArgs(c.AppID, j.MemberID).WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(7))
					mock.ExpectQuery(regexp.QuoteMeta("SELECT " + qualifyingUsageCountSQL + ",COALESCE(SUM(input_tokens)")).WillReturnRows(sqlmock.NewRows([]string{"count", "input", "output", "write", "read", "cost", "wallet", "subscription", "records"}).AddRow(7, 100, 50, 0, 0, 12.5, 12.5, 0, 1))
					mock.ExpectQuery("SELECT model,").WillReturnRows(sqlmock.NewRows([]string{"model", "count", "cost"}).AddRow("private-model-name", 7, 12.5))
					mock.ExpectRollback()
				}
				writeErr := errors.New("test write failed: " + failure)
				audit := mock.ExpectExec("UPDATE qq_bot_jobs SET decision_reason")
				if failure == "audit" {
					audit.WillReturnError(writeErr)
				} else {
					audit.WillReturnResult(sqlmock.NewResult(0, 1))
					cleanup := mock.ExpectExec("DELETE FROM qq_bot_pending_image_plans")
					if failure == "plan_cleanup" {
						cleanup.WillReturnError(writeErr)
					} else {
						cleanup.WillReturnResult(sqlmock.NewResult(0, 1))
						mock.ExpectExec("UPDATE qq_bot_jobs SET result_text").WillReturnError(writeErr)
					}
				}
				if failure != "result_save" {
					mock.ExpectExec("UPDATE qq_bot_jobs SET error").WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectExec("INSERT INTO qq_bot_message_references").WillReturnResult(sqlmock.NewResult(0, 1))
				}
				var groupReplies []string
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/token":
						_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
					case "/v2/groups/group/messages":
						groupReplies = append(groupReplies, readQQTestReply(t, r).text())
						_, _ = w.Write([]byte(`{"id":"sent"}`))
					default:
						t.Errorf("failed query unexpectedly called %s", r.URL.Path)
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				t.Cleanup(server.Close)
				s := New(db, nil, false, nil)
				s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
				err = s.message(context.Background(), c, &j, Event{Content: "再查一次"})
				if failure == "result_save" {
					require.ErrorContains(t, err, "结果保存失败")
					require.Empty(t, groupReplies)
				} else {
					require.ErrorIs(t, err, writeErr)
					require.Equal(t, []string{"账户信息查询未完成，请稍后重试。"}, groupReplies)
				}
				require.False(t, j.ShareHistory)
				require.NoError(t, mock.ExpectationsWereMet())
			})
		}
	}
}
