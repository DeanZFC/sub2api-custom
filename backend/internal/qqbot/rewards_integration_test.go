//go:build integration

package qqbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQQBotMyRewardsSummarizesHistoryByCategory(t *testing.T) {
	db := testDB(t)
	s := savedBot(t, db)
	ctx := context.Background()
	c, err := s.Config(ctx)
	require.NoError(t, err)
	uid, otherUser := user(t, db), user(t, db)
	bind(t, db, uid, "member")
	job := Job{MemberID: "member"}
	info, err := s.myRewards(ctx, c, job)
	require.NoError(t, err)
	require.Equal(t, "🎁 **累计奖励**\n合计：USD 0.00", info.text())
	_, err = db.Exec(`INSERT INTO qq_bot_rewards(reward_key,app_id,group_id,member_id,user_id,kind,amount,created_at) VALUES
 ('lottery-1','app','group','member',$1,'lottery',2.50,NOW()-INTERVAL '60 days'),
 ('lottery-2','app','other-group','member',$1,'lottery',0.75,NOW()),
 ('lottery-zero','app','group','member',$1,'lottery',0,NOW()),
 ('invite','app','group','member',$1,'invite',2.50,NOW()),
 ('checkin-1','app','group','member',$1,'checkin',0.10,NOW()-INTERVAL '1 day'),
 ('checkin-2','app','other-group','member',$1,'checkin',0.20,NOW()),
 ('growth','app','group','member',$1,'growth',1.25,NOW()),
 ('streak','app','group','member',$1,'streak',0.50,NOW()),
 ('ranking','app','group','member',$1,'ranking',0.75,NOW()),
 ('other-user','app','group','someone-else',$2,'lottery',99,NOW())`, uid, otherUser)
	require.NoError(t, err)
	info, err = s.myRewards(ctx, c, job)
	require.NoError(t, err)
	require.Equal(t, "🎁 **累计奖励**\n合计：USD 8.55\n抽奖：USD 3.25\n邀请：USD 2.50\n签到：USD 0.30\n成长：USD 1.25\n连签：USD 0.50\n排行：USD 0.75", info.text())

	_, err = db.Exec(`INSERT INTO qq_bot_rewards(reward_key,app_id,group_id,member_id,user_id,kind,amount) VALUES('historical','app','group','member',$1,'redemption',2)`, uid)
	require.NoError(t, err)
	info, err = s.myRewards(ctx, c, job)
	require.NoError(t, err)
	require.Contains(t, info.text(), "历史奖励：USD 2.00")
	require.Contains(t, info.text(), "合计：USD 10.55")

	info, err = s.myRewards(ctx, c, Job{MemberID: "unbound"})
	require.NoError(t, err)
	require.Nil(t, info)
	_, err = db.Exec(`UPDATE users SET status='disabled' WHERE id=$1`, uid)
	require.NoError(t, err)
	info, err = s.myRewards(ctx, c, job)
	require.NoError(t, err)
	require.Nil(t, info)
}

func TestQQBotMyRewardsCommandSettlesInvitesWithoutDuplicatePayouts(t *testing.T) {
	db := testDB(t)
	insightsUsageTable(t, db)
	s := savedBot(t, db)
	ctx := context.Background()
	c, err := s.Config(ctx)
	require.NoError(t, err)
	inviter := user(t, db)
	bind(t, db, inviter, "inviter")
	for _, member := range []string{"first-invitee", "second-invitee"} {
		bind(t, db, user(t, db), member)
	}
	var reply qqTestReply
	var uploads int
	png := []byte("\x89PNG\r\n\x1a\nfixture")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
		case "/v2/groups/group/files":
			var payload struct {
				Name string `json:"file_name"`
				Data []byte `json:"file_data"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			require.Equal(t, "ctav.png", payload.Name)
			require.Equal(t, png, payload.Data)
			uploads++
			_, _ = w.Write([]byte(`{"file_info":"reward-card"}`))
		case "/v2/groups/group/messages":
			reply = readQQTestReply(t, r)
			_, _ = w.Write([]byte(`{"id":"sent"}`))
		default:
			t.Errorf("reward command called unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	query := func(id, member string) {
		t.Helper()
		e := Event{ID: id, GroupID: "group", Content: "/我的奖励"}
		e.Author.MemberID = member
		raw, marshalErr := json.Marshal(e)
		require.NoError(t, marshalErr)
		require.NoError(t, s.Enqueue(ctx, c, Payload{ID: id, Type: groupMessageCreate, Data: raw}))
		s.runOne(ctx)
		require.Equal(t, id, reply.MsgID)
		require.Equal(t, 1, reply.Sequence)
	}
	addInvite := func(group, member string) {
		t.Helper()
		_, insertErr := db.Exec(`INSERT INTO qq_bot_members(app_id,group_id,member_id,inviter_id,invited_at,joined_at) VALUES('app',$1,$2,'inviter',NOW()-INTERVAL '1 minute',NOW())`, group, member)
		require.NoError(t, insertErr)
	}
	addInvite("group", "first-invitee")
	query("invitee-query", "first-invitee")
	require.NotContains(t, reply.text(), "邀请：USD 0.00")
	require.Equal(t, 2, reply.MsgType)
	require.Contains(t, reply.text(), "合计：USD 0.00")
	var balance float64
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=$1`, inviter).Scan(&balance))
	require.Equal(t, c.InviteReward, balance)

	// The inviter can retry eligible invitations from another allowed group too.
	addInvite("other-group", "second-invitee")
	renders := 0
	s.SetUsageRecordsRenderer(usageRecordsRendererFunc(func(_ context.Context, html string) ([]byte, error) {
		renders++
		require.Contains(t, html, "累计奖励金额")
		require.Contains(t, html, ">邀请</span>")
		require.Contains(t, html, "</span> 2.00")
		require.NotContains(t, html, ">签到</span>")
		return png, nil
	}))
	for _, id := range []string{"inviter-query", "repeat-query"} {
		query(id, "inviter")
		require.Equal(t, 7, reply.MsgType)
		require.Equal(t, "reward-card", reply.Media.FileInfo)
	}
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=$1`, inviter).Scan(&balance))
	require.Equal(t, 2*c.InviteReward, balance)
	require.Equal(t, 2, renders)
	require.Equal(t, 2, uploads)
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM qq_bot_rewards WHERE kind='invite' AND user_id=$1`, inviter).Scan(&count))
	require.Equal(t, 2, count)
}
