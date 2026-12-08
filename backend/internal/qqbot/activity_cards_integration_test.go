//go:build integration

package qqbot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestActivityCommandsSendGroupCardsAndPageControls(t *testing.T) {
	ctx := context.Background()
	s, db, c, uid, lottery := lotteryFixture(t, 0)
	insightsUsageTable(t, db)
	_, err := db.Exec(`UPDATE users SET email='privateuser@example.org' WHERE id=$1`, uid)
	require.NoError(t, err)
	require.NoError(t, s.SaveCheckinConfig(WithCheckinSection(ctx, "tasks"), CheckinConfig{
		Growth: GrowthConfig{Tasks: []GrowthTask{
			{ID: "binding", Name: "账号绑定", Kind: "binding", Target: 1, Enabled: true, Chances: 2},
			{ID: "requests", Name: "两次请求", Kind: "usage_count", Target: 2, Enabled: true, Chances: 1},
		}},
	}))
	rankingUsage(t, db, uid, 123456, "0.125", time.Now())
	lottery.GuaranteeEnabled = true
	lottery.Prizes = nil
	for i, bps := range []int{5000, 1000, 1000, 1000, 1000, 1000} {
		lottery.Prizes = append(lottery.Prizes, LotteryPrize{Name: fmt.Sprintf("奖项 %d", i+1), Chances: 1, ProbabilityBPS: bps})
	}
	require.NoError(t, s.SaveLotteryConfig(ctx, lottery))

	png := []byte("\x89PNG\r\n\x1a\ntest-card")
	var html string
	s.SetUsageRecordsRenderer(usageRecordsRendererFunc(func(_ context.Context, content string) ([]byte, error) {
		html = content
		return png, nil
	}))
	var replies []qqTestReply
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			fmt.Fprint(w, `{"access_token":"test-only","expires_in":7200}`)
		case "/v2/groups/group/files":
			var upload struct {
				Data []byte `json:"file_data"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&upload))
			require.Equal(t, png, upload.Data)
			fmt.Fprint(w, `{"file_info":"activity-image"}`)
		case "/v2/groups/group/messages":
			replies = append(replies, readQQTestReply(t, r))
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected QQ endpoint %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	query := func(cmd, member string) {
		t.Helper()
		replies, html = nil, ""
		j := Job{AppID: c.AppID, GroupID: "group", MemberID: member, EventType: groupMessageCreate, MessageID: cmd, CreatedAt: time.Now()}
		require.NoError(t, s.message(ctx, c, &j, Event{Content: cmd}))
		require.NotEmpty(t, replies)
		for i, reply := range replies {
			require.Equal(t, cmd, reply.MsgID)
			require.Equal(t, i+1, reply.Sequence)
		}
	}
	expectImage := func() {
		t.Helper()
		require.Equal(t, 7, replies[0].MsgType)
		require.Equal(t, "activity-image", replies[0].Media.FileInfo)
	}
	query("今日排行榜", "unbound")
	require.Len(t, replies, 1)
	expectImage()
	require.Contains(t, html, "Token 消耗榜")
	require.Contains(t, html, "消费金额榜")
	require.Contains(t, html, "pri****er@example.org")
	require.NotContains(t, html, "privateuser")
	require.NotContains(t, html, "123456")

	for _, cmd := range []string{"成长任务", "成长任务 1"} {
		query(cmd, "member")
		require.Len(t, replies, 1)
		expectImage()
		require.Contains(t, html, "等待生效后绑定")
		require.Contains(t, html, `<progress value="50" max="100">`)
	}
	for _, tc := range []struct{ cmd, section, prize, probability, button, absent string }{
		{"抽奖活动", "普通奖池", "奖项 6", "概率 50.00%", "抽奖活动 2", "保底奖池"},
		{"抽奖活动 2", "保底奖池", "保底奖励", "概率 100.00%", "抽奖活动 1", "奖项 6"},
	} {
		query(tc.cmd, "member")
		require.Len(t, replies, 2)
		expectImage()
		for _, value := range []string{tc.section, tc.prize, tc.probability, "每 10 抽保底"} {
			require.Contains(t, html, value)
		}
		require.NotContains(t, html, tc.absent)
		require.Equal(t, 2, replies[1].MsgType)
		require.NotNil(t, replies[1].Keyboard)
		require.Equal(t, tc.button, replies[1].Keyboard.Content.Rows[0].Buttons[0].Action.Data)
	}
	query("成长任务", "unbound")
	require.Empty(t, html)
	require.Contains(t, replies[0].text(), bindFirst)

	s.SetUsageRecordsRenderer(usageRecordsRendererFunc(func(context.Context, string) ([]byte, error) {
		return nil, errors.New("renderer unavailable")
	}))
	query("抽奖活动 2", "member")
	require.Len(t, replies, 1)
	require.Contains(t, replies[0].text(), "保底奖励")
	require.NotContains(t, replies[0].text(), "奖项 6")
	require.NotNil(t, replies[0].Keyboard)
	require.Equal(t, "抽奖活动 1", replies[0].Keyboard.Content.Rows[0].Buttons[0].Action.Data)
	state, err := s.LotteryState(ctx, uid)
	require.NoError(t, err)
	require.Zero(t, state.Remaining, "binding before task activation does not grant chances")
	require.Zero(t, state.Used)
}
