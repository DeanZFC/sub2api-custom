package qqbot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPrivateReplyUsesGroupMessageAndMember(t *testing.T) {
	var path string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
			return
		}
		path = r.URL.Path
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		_, _ = w.Write([]byte(`{"id":"private"}`))
	}))
	defer server.Close()
	s := New(nil, nil, false, nil)
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	c := DefaultConfig()
	c.Enabled = true
	j := Job{GroupID: "group", MemberID: "member", MessageID: "msg"}
	require.NoError(t, s.privateReply(context.Background(), c, j, "余额：USD 1.00", 1))
	require.Equal(t, "/v2/users/member/messages", path)
	require.Equal(t, float64(2), body["msg_type"])
	require.Equal(t, "msg", body["msg_id"])
	require.Equal(t, float64(1), body["msg_seq"])
	markdown, ok := body["markdown"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, markdown["content"], "USD 1.00")
}

func TestSendPrivateAnswerNeverLeaksToGroup(t *testing.T) {
	var groupText string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
		case r.URL.Path == "/v2/users/member/messages":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":40054004,"message":"no friend"}`))
		case r.URL.Path == "/v2/groups/group/messages":
			reply := readQQTestReply(t, r)
			groupText = reply.Markdown.Content
			_, _ = w.Write([]byte(`{"id":"sent"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s := New(nil, nil, false, nil)
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	c := DefaultConfig()
	c.Enabled = true
	j := Job{EventType: groupMessageCreate, GroupID: "group", MemberID: "member", MessageID: "msg", CreatedAt: time.Now()}
	require.NoError(t, s.sendPrivateAnswer(context.Background(), c, j, "余额：USD 9.99"))
	require.Contains(t, groupText, "添加机器人为好友")
	require.NotContains(t, groupText, "9.99", "personal data must never fall back to the group")
	require.NotContains(t, groupText, "余额", "the hint must not echo the query")
}

func TestSendPrivateAnswerConfirmsInGroup(t *testing.T) {
	var groupText string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
		case r.URL.Path == "/v2/users/member/messages":
			_, _ = w.Write([]byte(`{"id":"private"}`))
		case r.URL.Path == "/v2/groups/group/messages":
			groupText = readQQTestReply(t, r).Markdown.Content
			_, _ = w.Write([]byte(`{"id":"sent"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s := New(nil, nil, false, nil)
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	c := DefaultConfig()
	c.Enabled = true
	j := Job{EventType: groupMessageCreate, GroupID: "group", MemberID: "member", MessageID: "msg", CreatedAt: time.Now()}
	require.NoError(t, s.sendPrivateAnswer(context.Background(), c, j, "余额：USD 9.99"))
	require.Contains(t, groupText, "已私发")
	require.NotContains(t, groupText, "9.99")
}

func TestPrivateReplyHintExplainsAccountLevelFailures(t *testing.T) {
	for _, tc := range []struct {
		code int
		want string
	}{
		{qqCodeNoFriend, "添加机器人为好友"},
		{qqCodeFriendCheck, "添加机器人为好友"},
		{qqCodeNoPermission, "添加机器人为好友"},
		{qqCodeUserRefused, "关闭机器人私信"},
		{40034005, "稍后重试"},
	} {
		require.Contains(t, privateReplyHint(&qqRequestError{StatusCode: http.StatusBadRequest, Code: tc.code}), tc.want)
	}
	require.Contains(t, privateReplyHint(errors.New("network")), "稍后重试")
}

func TestOrderLabels(t *testing.T) {
	require.Equal(t, "支付宝", orderMethodLabel("alipay"))
	require.Equal(t, "USDT", orderMethodLabel("USDT"))
	require.Equal(t, "已完成", orderStatusLabel("COMPLETED"))
	require.Equal(t, "退款中", orderStatusLabel("REFUND_PENDING"))
	require.Equal(t, "UNKNOWN", orderStatusLabel("UNKNOWN"))
}
