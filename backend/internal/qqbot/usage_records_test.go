package qqbot

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

type usageRecordsProviderFunc func(context.Context, int64, UsageRecordsQuery) (*UsageRecordsReport, error)

func (f usageRecordsProviderFunc) UsageRecords(ctx context.Context, uid int64, q UsageRecordsQuery) (*UsageRecordsReport, error) {
	return f(ctx, uid, q)
}

type usageRecordsRendererFunc func(context.Context, string) ([]byte, error)

func (f usageRecordsRendererFunc) RenderUsageRecords(ctx context.Context, html string) ([]byte, error) {
	return f(ctx, html)
}

func TestUsageRecordsArgumentsOnlyPermitDateRangeAndPage(t *testing.T) {
	now := time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC)
	for _, tc := range []struct {
		arg   string
		start string
		end   string
		page  int
	}{
		{"", "2026-12-04 00:00", "2026-12-04 09:02", 1},
		{"2", "2026-12-04 00:00", "2026-12-04 09:02", 2},
		{"昨天 2", "2026-12-03 00:00", "2026-12-04 00:00", 2},
		{"7天", "2026-11-28 00:00", "2026-12-04 09:02", 1},
		{"30天", "2026-11-05 00:00", "2026-12-04 09:02", 1},
		{"2026-11-29 3", "2026-11-29 00:00", "2026-11-30 00:00", 3},
	} {
		q, ok := parseUsageRecordsQuery(tc.arg, now)
		require.True(t, ok, tc.arg)
		require.Equal(t, tc.start, q.Start.Format("2006-01-02 15:04"))
		require.Equal(t, tc.end, q.End.In(q.Start.Location()).Format("2006-01-02 15:04"))
		require.Equal(t, tc.page, q.Page)
	}
	for _, arg := range []string{"user_id=42", "<@someone>", "今天 user=99", "key=100", "0", "-1", "1001", "999999999999999999999999", "2026-02-30", "2026-12-05", "今天 1 2", "7天 2 SELECT", "今天 1;DROP", "2 3"} {
		_, ok := parseUsageRecordsQuery(arg, now)
		require.False(t, ok, arg)
	}
}

func TestUsageRecordsTemplateEscapesUserControlledLabels(t *testing.T) {
	q, _ := parseUsageRecordsQuery("今天", time.Now())
	r := &UsageRecordsReport{Total: 11, Rows: []UsageRecord{{Model: `<script>fetch('private')</script>`, GroupName: `<img src="file:///secret">`, KeyName: `{{.Secret}}`}}}
	var rendered bytes.Buffer
	require.NoError(t, usageRecordsTemplate.Execute(&rendered, makeUsageRecordsView(r, q, time.Now())))
	html := rendered.String()
	require.Contains(t, html, "&lt;script&gt;")
	require.NotContains(t, html, "<script>")
	require.NotContains(t, html, "<img src=")
	require.Contains(t, html, "使用记录 今天 2")
	require.Contains(t, html, "{{.Secret}}")
	require.True(t, privateCommandText("使用记录 7天 2"))
	require.True(t, unmentionedGroupCommand(Event{Content: "使用记录 昨天"}))
	cmd, arg := command("/使用记录 昨天 2")
	require.Equal(t, "使用记录", cmd)
	require.Equal(t, "昨天 2", arg)
}

func usageRecordsTestJob(c Config) Job {
	return Job{AppID: c.AppID, EventType: groupMessageCreate, GroupID: "group", MemberID: "trusted-member", MessageID: "query", CreatedAt: time.Now()}
}
func expectUsageIdentity(mock sqlmock.Sqlmock, c Config, uid int64, at time.Time) {
	mock.ExpectQuery("SELECT b.user_id,b.created_at FROM qq_bot_bindings").WithArgs(c.AppID, "trusted-member").WillReturnRows(sqlmock.NewRows([]string{"user_id", "created_at"}).AddRow(uid, at))
}
func expectUsageDelivery(t *testing.T, mock sqlmock.Sqlmock, c Config, uid int64, at time.Time) {
	t.Helper()
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock_shared").WillReturnResult(sqlmock.NewResult(0, 1))
	expectAccountQueryConfig(t, mock, c)
	mock.ExpectQuery("SELECT b.user_id,b.created_at FROM qq_bot_bindings .* FOR SHARE OF b,u").WithArgs(c.AppID, "trusted-member").WillReturnRows(sqlmock.NewRows([]string{"user_id", "created_at"}).AddRow(uid, at))
	mock.ExpectRollback()
}

type usageDeliveryLog struct {
	paths   []string
	group   []string
	private []string
	uploads int
	media   int
}

func usageRecordsTestServer(t *testing.T, s *Service, fail string, png []byte) *usageDeliveryLog {
	t.Helper()
	log := &usageDeliveryLog{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.paths = append(log.paths, r.URL.Path)
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"test","expires_in":7200}`))
		case "/v2/users/trusted-member/files":
			log.uploads++
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Equal(t, false, body["srv_send_msg"])
			require.Equal(t, base64.StdEncoding.EncodeToString(png), body["file_data"])
			if fail == "upload" {
				w.WriteHeader(403)
				_, _ = w.Write([]byte(`{"code":40054004}`))
				return
			}
			_, _ = w.Write([]byte(`{"file_info":"private-file-info"}`))
		case "/v2/users/trusted-member/messages":
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Equal(t, "query", body["msg_id"])
			require.EqualValues(t, 1, body["msg_seq"])
			if body["msg_type"] == float64(7) {
				log.media++
				require.Equal(t, "private-file-info", body["media"].(map[string]any)["file_info"])
			} else {
				log.private = append(log.private, body["markdown"].(map[string]any)["content"].(string))
			}
			if fail == "send" {
				w.WriteHeader(403)
				_, _ = w.Write([]byte(`{"code":40054013}`))
				return
			}
			_, _ = w.Write([]byte(`{}`))
		case "/v2/groups/group/messages":
			msg := readQQTestReply(t, r)
			require.EqualValues(t, 2, msg.MsgType)
			log.group = append(log.group, msg.text())
			// No message ID means no generic acknowledgement reference write.
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected delivery endpoint: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(server.Close)
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	return log
}

func TestUsageRecordsPrivateImageNeverLeaksOnFailure(t *testing.T) {
	for _, failure := range []string{"", "upload", "send", "render"} {
		t.Run(failure, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			c := accountQueryConfig()
			j := usageRecordsTestJob(c)
			at := time.Now().Add(-time.Hour)
			expectAccountQueryConfig(t, mock, c)
			expectUsageIdentity(mock, c, 42, at)
			expectUsageDelivery(t, mock, c, 42, at)
			s := New(db, nil, false, nil)
			s.SetUsageRecordsProvider(usageRecordsProviderFunc(func(_ context.Context, uid int64, q UsageRecordsQuery) (*UsageRecordsReport, error) {
				require.Equal(t, int64(42), uid)
				require.Equal(t, 1, q.Page)
				return &UsageRecordsReport{Total: 1, Cost: 987.654, Rows: []UsageRecord{{Model: "private-personal-model", Cost: 987.654}}}, nil
			}))
			png := []byte("test-private-image")
			s.SetUsageRecordsRenderer(usageRecordsRendererFunc(func(_ context.Context, html string) ([]byte, error) {
				require.Contains(t, html, "private-personal-model")
				if failure == "render" {
					return png, errors.New("private renderer diagnostic")
				}
				return png, nil
			}))
			log := usageRecordsTestServer(t, s, failure, png)
			require.NoError(t, s.message(context.Background(), c, &j, Event{Content: "使用记录"}))
			require.Len(t, log.group, 1)
			for _, secret := range []string{"987.654", "private-personal-model", "test-private-image", "private-file-info", "private renderer diagnostic"} {
				require.NotContains(t, log.group[0], secret)
			}
			if failure == "render" {
				require.Zero(t, log.uploads)
				require.Zero(t, log.media)
				require.Contains(t, log.private[0], "图片暂不可用")
			} else {
				require.Equal(t, 1, log.uploads)
			}
			if failure == "upload" {
				require.Zero(t, log.media)
				require.Contains(t, log.group[0], "添加机器人为好友")
			}
			if failure == "send" {
				require.Equal(t, 1, log.media)
				require.Contains(t, log.group[0], "关闭机器人私信")
			}
			if failure == "" {
				require.Equal(t, 1, log.media)
				require.Contains(t, log.group[0], "已私发")
			}
			require.Empty(t, j.ResultText)
			require.Empty(t, j.Image)
			require.False(t, j.ShareHistory)
			require.NoError(t, mock.ExpectationsWereMet(), "no report/history/key writes may run")
		})
	}
}

func TestUsageRecordsRejectsForgedAndStaleIdentityBeforeQuery(t *testing.T) {
	c := accountQueryConfig()
	for _, change := range []func(*Job){
		func(j *Job) { j.AppID = "other-app" }, func(j *Job) { j.MemberID = "" }, func(j *Job) { j.GroupID = "" }, func(j *Job) { j.MessageID = "" }, func(j *Job) { j.EventType = "untrusted" }, func(j *Job) { j.CreatedAt = time.Now().Add(-passiveReplyWindow) },
	} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		s := New(db, nil, false, nil)
		j := usageRecordsTestJob(c)
		change(&j)
		_, err = s.usageRecordsIdentity(context.Background(), c, j)
		require.ErrorIs(t, err, errUsageIdentity)
		require.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	}
}

func TestUsageRecordsRevalidatesBindingAndCurrentConfigBeforeUpload(t *testing.T) {
	for _, scenario := range []string{"other-user", "rebound-same-user", "unbound-or-disabled", "bot-disabled", "group-disabled", "bot-changed"} {
		t.Run(scenario, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			c := accountQueryConfig()
			j := usageRecordsTestJob(c)
			at := time.Now().Add(-time.Hour)
			expectAccountQueryConfig(t, mock, c)
			expectUsageIdentity(mock, c, 42, at)
			mock.ExpectBegin()
			mock.ExpectExec("SELECT pg_advisory_xact_lock_shared").WillReturnResult(sqlmock.NewResult(0, 1))
			current := c
			switch scenario {
			case "bot-disabled":
				current.Enabled = false
			case "group-disabled":
				current.AllowedGroups = nil
			case "bot-changed":
				current.AppID = "other-app"
			}
			expectAccountQueryConfig(t, mock, current)
			if scenario == "other-user" || scenario == "rebound-same-user" || scenario == "unbound-or-disabled" {
				query := mock.ExpectQuery("SELECT b.user_id,b.created_at FROM qq_bot_bindings .* FOR SHARE OF b,u").WithArgs(c.AppID, j.MemberID)
				switch scenario {
				case "other-user":
					query.WillReturnRows(sqlmock.NewRows([]string{"user_id", "created_at"}).AddRow(99, at))
				case "rebound-same-user":
					query.WillReturnRows(sqlmock.NewRows([]string{"user_id", "created_at"}).AddRow(42, at.Add(time.Second)))
				default:
					query.WillReturnError(sql.ErrNoRows)
				}
			}
			mock.ExpectRollback()
			s := New(db, nil, false, nil)
			s.SetUsageRecordsProvider(usageRecordsProviderFunc(func(context.Context, int64, UsageRecordsQuery) (*UsageRecordsReport, error) {
				return &UsageRecordsReport{Total: 1}, nil
			}))
			s.SetUsageRecordsRenderer(usageRecordsRendererFunc(func(context.Context, string) ([]byte, error) { return []byte("private-report"), nil }))
			log := usageRecordsTestServer(t, s, "", nil)
			require.NoError(t, s.sendUsageRecords(context.Background(), c, j, ""))
			require.Zero(t, log.uploads)
			require.Zero(t, log.media)
			require.Empty(t, log.private)
			require.Contains(t, log.group[0], "绑定已变化")
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestUsageRecordsQueryFailureAndInvalidArgumentsDoNotRenderOrLeak(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	c := accountQueryConfig()
	j := usageRecordsTestJob(c)
	s := New(db, nil, false, nil)
	calls := 0
	s.SetUsageRecordsProvider(usageRecordsProviderFunc(func(context.Context, int64, UsageRecordsQuery) (*UsageRecordsReport, error) {
		calls++
		return nil, errors.New("private-db-password")
	}))
	s.SetUsageRecordsRenderer(usageRecordsRendererFunc(func(context.Context, string) ([]byte, error) { t.Fatal("must not render"); return nil, nil }))
	log := usageRecordsTestServer(t, s, "", nil)
	require.NoError(t, s.sendUsageRecords(context.Background(), c, j, "user_id=99"))
	require.Zero(t, calls)
	expectAccountQueryConfig(t, mock, c)
	expectUsageIdentity(mock, c, 42, time.Now())
	require.NoError(t, s.sendUsageRecords(context.Background(), c, j, ""))
	require.Equal(t, 1, calls)
	require.NotContains(t, strings.Join(log.group, ""), "private-db-password")
	require.Zero(t, log.uploads)
	require.Empty(t, log.private)
	require.NoError(t, mock.ExpectationsWereMet())
}
