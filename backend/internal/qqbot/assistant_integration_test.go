//go:build integration

package qqbot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAssistantDirectRequestsKeepCommandsWithoutChat(t *testing.T) {
	ctx := context.Background()
	h := newSiteChatRetryHarness(t, "responses", http.StatusOK, func(w http.ResponseWriter, _ *http.Request, _ int32) { w.WriteHeader(401) })
	h.c.CustomCommands = []CustomCommand{{Command: "/帮我签到", Reply: "优先回复自定义指令", Enabled: true}}
	_, err := h.s.SaveConfig(ctx, h.c)
	require.NoError(t, err)
	uid := user(t, h.db)
	bind(t, h.db, uid, "member")
	h.enqueue(t, "讲个有趣的物理现象")
	h.s.runOne(ctx)
	require.Contains(t, h.sentText(), "管理员")
	before := siteQueryMutationSnapshot(t, h.db, uid)
	for i, tc := range []struct{ q, contains string }{
		{"怎么绑定", "绑定码"}, {"账户", "绑定码"}, {"账户，user@example.org", "没发邮件"},
		{"帮我来个十连抽", "抽奖 10"}, {"我想充值50块钱", "充值 50"},
		{"帮我签到", "优先回复自定义指令"}, {"/帮我签到", "优先回复自定义指令"},
		{"绑定", "绑定码"}, {"帮助", "帮助"},
	} {
		id := fmt.Sprintf("request-%d", i)
		enqueueSharedTestEvent(t, h.s, h.c, sharedTestEvent(id, "group", "member", tc.q), groupAtMessageCreate)
		h.s.runOne(ctx)
		h.mu.Lock()
		got := h.replies[len(h.replies)-1]
		h.mu.Unlock()
		require.Contains(t, got, tc.contains, tc.q)
		require.NotContains(t, got, "@example.org")
		var status, preview string
		require.NoError(t, h.db.QueryRow("SELECT status,message_preview FROM qq_bot_jobs WHERE message_id=$1", id).Scan(&status, &preview))
		require.Equal(t, "completed", status, tc.q)
		require.Empty(t, preview)
	}
	require.EqualValues(t, 1, h.calls.Load())
	require.Equal(t, before, siteQueryMutationSnapshot(t, h.db, uid))
	require.NotContains(t, sharedHistoryText(h.s.sharedHistory(ctx, h.c, Job{GroupID: "group"})), "@example.org")
}

func TestAssistantPrivateReportsNeverSettleOrLeak(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	insightsUsageTable(t, db)
	s := savedBot(t, db)
	uid := user(t, db)
	bind(t, db, uid, "member")
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	checkin, err := s.CheckinConfig(ctx)
	require.NoError(t, err)
	checkin.Enabled = true
	checkin.Growth.Tasks = []GrowthTask{{ID: "binding", Name: "已达标任务", Kind: "binding", Target: 1, Chances: 5, Enabled: true}}
	require.NoError(t, s.SaveCheckinConfig(ctx, checkin))
	_, err = db.Exec("INSERT INTO usage_logs(user_id,model,actual_cost,created_at) VALUES($1,'private-cost-model',2.5,NOW())", uid)
	require.NoError(t, err)
	var mu sync.Mutex
	replies := map[string]string{}
	private := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			fmt.Fprint(w, `{"access_token":"local","expires_in":7200}`)
			return
		}
		msg := readQQTestReply(t, r)
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/v2/groups/group/messages":
			replies[msg.MsgID] += msg.text()
		case "/v2/users/member/messages":
			private[msg.MsgID] += msg.text()
			if msg.MsgID == "blocked" {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"code":40054013}`)
				return
			}
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	defer server.Close()
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	cfg.BaseURL = server.URL + "/v1"
	cfg.CooldownSeconds = 90
	_, err = s.SaveConfig(ctx, cfg)
	require.NoError(t, err)
	before := siteQueryMutationSnapshot(t, db, uid)
	for _, tc := range []struct{ id, q, want string }{
		{"binding", "我绑定了吗", "已绑定"}, {"checkin", "我今天签到了吗", "还没签到"},
		{"growth", "看看我的成长任务", "已达标任务"}, {"reward", "看看我的奖励", "奖励"},
		{"cost", "今天怎么花了这么多钱", "private-cost-model"},
		{"blocked", "再查一次", "private-cost-model"},
	} {
		enqueueSharedTestEvent(t, s, cfg, sharedTestEvent(tc.id, "group", "member", tc.q), groupAtMessageCreate)
		s.runOne(ctx)
		mu.Lock()
		sent, public := private[tc.id], replies[tc.id]
		mu.Unlock()
		require.Contains(t, sent, tc.want, tc.id)
		require.NotContains(t, public, tc.want)
		require.NotContains(t, public, "2.5000")
		require.NotEmpty(t, public)
		if tc.id != "blocked" {
			require.Contains(t, public, "已私发")
		} else {
			require.NotContains(t, public, "已私发")
		}
		var status, preview, result, queryStatus string
		require.NoError(t, db.QueryRow(`SELECT status,message_preview,result_text,site_query->>'status' FROM qq_bot_jobs WHERE message_id=$1`, tc.id).Scan(&status, &preview, &result, &queryStatus))
		require.Equal(t, "completed", status)
		require.Equal(t, "succeeded", queryStatus, tc.id)
		require.Empty(t, result)
		require.Empty(t, preview)
	}
	require.Equal(t, before, siteQueryMutationSnapshot(t, db, uid))
	require.NotContains(t, sharedHistoryText(s.sharedHistory(ctx, cfg, Job{GroupID: "group"})), "private-cost-model")
}

func TestAssistantPreferencesIsolationAndShortTermHistory(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	c.Assistant.MemberMemory = true
	c.HistoryMessages = 5
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	j := Job{AppID: c.AppID, MemberID: "alice", GroupID: "group"}
	memory := func(text string) string {
		action, p := memoryRequest(text)
		result, err := s.assistantMemory(ctx, c, j, action, p)
		require.NoError(t, err)
		return result.answer
	}
	prefs := func(j Job) string { return sharedHistoryText(s.withAssistantPreferences(ctx, c, j, nil)) }
	require.Contains(t, memory("记住我用 Mac"), "确认记住")
	require.Empty(t, prefs(j))
	memory("确认记住 macOS")
	require.Contains(t, prefs(j), "macOS")
	j.Personalized = true
	j.MessageID = "personalized-turn"
	require.NoError(t, s.rememberSentMessage(ctx, c, j, []byte(`{"id":"personalized-reply"}`), "你的系统可以用终端设置", false, true))
	require.NotContains(t, sharedHistoryText(s.sharedHistory(ctx, c, Job{GroupID: "group"})), "你的系统可以用终端设置")
	own := sharedHistoryText(s.history(ctx, c, j))
	require.Contains(t, own, "你的系统可以用终端设置")
	require.NotContains(t, own, "member_only")
	require.Contains(t, memory("我的偏好"), "macOS")
	require.Empty(t, prefs(Job{AppID: c.AppID, MemberID: "bob", GroupID: "group"}))
	require.Empty(t, prefs(Job{AppID: c.AppID, MemberID: "alice", GroupID: "other-group"}))
	require.NoError(t, s.recordGroupEvent(ctx, c, sharedTestEvent("first", "group", "alice", "这段程序运行在本机")))
	require.NoError(t, s.appendGroupHistory(ctx, c, "group", "alice", "assistant:first", groupHistoryEntry{Speaker: "机器人", Text: "你用哪个系统？"}.message("assistant"), time.Now(), "first"))
	for i := 0; i < 15; i++ {
		require.NoError(t, s.recordGroupEvent(ctx, c, sharedTestEvent(fmt.Sprintf("b-%d", i), "group", "bob", "其他成员的发言")))
	}
	history := sharedHistoryText(s.history(ctx, c, j))
	require.Contains(t, history, "这段程序运行在本机")
	require.Contains(t, history, "你用哪个系统")
	require.NotContains(t, history, "其他成员的发言")
	memory("清除上下文")
	require.NotContains(t, sharedHistoryText(s.history(ctx, c, j)), "这段程序")
	require.Contains(t, prefs(j), "macOS")
	memory("忘记我")
	require.Empty(t, prefs(j))
	memory("确认记住 Windows")
	c.Assistant.MemberMemory = false
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	var n int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM qq_bot_assistant_preferences").Scan(&n))
	require.Zero(t, n)
}

func TestAssistantFallbackConfigSecrets(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	version := c.Public().SectionVersions["chat"]
	const key = "test-only-rescue"
	c.Assistant.FallbackURL = "https://example.invalid/rescue/v1"
	c.Assistant.FallbackModel = "spare"
	c.FallbackAPIKey = key
	pub, err := s.SaveConfigSection(ctx, "chat", version, c)
	require.NoError(t, err)
	require.True(t, pub.FallbackAPIKeySet)
	require.Empty(t, pub.FallbackAPIKey)
	var stored string
	require.NoError(t, db.QueryRow("SELECT value FROM settings WHERE key=$1", configKey).Scan(&stored))
	require.Contains(t, stored, "encrypted:"+key)
	history, err := s.ConfigHistory(ctx)
	require.NoError(t, err)
	raw, _ := json.Marshal(history)
	require.NotContains(t, string(raw), key)
	pub.Assistant.FallbackURL = "https://different.invalid/v1"
	_, err = s.SaveConfigSection(ctx, "chat", pub.SectionVersions["chat"], pub)
	require.Error(t, err)
	pub.Assistant.FallbackURL = ""
	pub.ClearFallbackAPIKey = true
	pub, err = s.SaveConfigSection(ctx, "chat", pub.SectionVersions["chat"], pub)
	require.NoError(t, err)
	require.False(t, pub.FallbackAPIKeySet)
	saved, err := s.Config(ctx)
	require.NoError(t, err)
	require.Empty(t, saved.FallbackAPIKey)
}

func TestAssistantSummaryUsesOnlyPublicGroupMessages(t *testing.T) {
	ctx := context.Background()
	h := newSiteChatRetryHarness(t, "chat_completions", http.StatusOK, func(w http.ResponseWriter, r *http.Request, _ int32) {
		body, _ := io.ReadAll(r.Body)
		for _, excluded := range []string{"other-group-fact", "user@example.org", "我的余额", "个人偏好", "昵称-", "\"tools\""} {
			if strings.Contains(string(body), excluded) {
				t.Errorf("included private material %s", excluded)
			}
		}
		if !strings.Contains(string(body), "开会时间改到周一") {
			t.Error("public message missing")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"最近提到周一开会。"}}]}`)
	})
	h.c.Assistant.GroupSummary = true
	_, err := h.s.SaveConfig(ctx, h.c)
	require.NoError(t, err)
	for i, tc := range []struct{ group, q string }{{"group", "开会时间改到周一"}, {"group", "我的余额"}, {"group", "邮箱是user@example.org"}, {"other-group", "other-group-fact"}} {
		require.NoError(t, h.s.recordGroupEvent(ctx, h.c, sharedTestEvent(fmt.Sprintf("public-%d", i), tc.group, "someone", tc.q)))
	}
	h.enqueue(t, "总结一下群聊")
	h.s.runOne(ctx)
	require.EqualValues(t, 1, h.calls.Load())
	require.Contains(t, h.sentText(), "周一开会")
}

func TestAssistantImageEditImplicitSourceScope(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO qq_bot_jobs(id,app_id,event_key,event_type,group_id,member_id,payload,kind,status,result_image)
        VALUES('original','app','original','GROUP_AT_MESSAGE_CREATE','group','alice','{}','image','completed',$1)`, testInputPNG(t))
	require.NoError(t, err)
	j := Job{ID: "request", AppID: "app", MemberID: "alice", GroupID: "group", CreatedAt: time.Now()}
	input := Message{Role: "user", Content: "换成蓝色背景"}
	result, err := s.withLastAssistantImage(ctx, c, j, input)
	require.NoError(t, err)
	require.Len(t, result.Images, 1)
	for _, other := range []Job{
		{AppID: "app", MemberID: "other", GroupID: "group", CreatedAt: j.CreatedAt},
		{AppID: "app", MemberID: "alice", GroupID: "other-group", CreatedAt: j.CreatedAt},
		{AppID: "app", MemberID: "alice", GroupID: "group", CreatedAt: j.CreatedAt.Add(11 * time.Minute)},
	} {
		result, err = s.withLastAssistantImage(ctx, c, other, input)
		require.NoError(t, err)
		require.Empty(t, result.Images)
	}
}

func TestAssistantRequestLocalChecksBeforeQuotas(t *testing.T) {
	ctx := context.Background()
	h := newSiteChatRetryHarness(t, "responses", http.StatusOK, func(w http.ResponseWriter, r *http.Request, _ int32) {
		t.Errorf("unexpected model request %s", r.URL.Path)
		w.WriteHeader(400)
	})
	h.c.ImageEnabled = true
	h.c.ImageModel = "test-image-model"
	h.c.Assistant.EmbeddingModel = "fake-embedding"
	h.c.SiteKnowledge = SiteKnowledgeConfig{Enabled: true, Entries: []SiteKnowledgeEntry{{ID: "a", Enabled: true, Title: "接入", Content: "公开接入"}}}
	_, err := h.s.SaveConfig(ctx, h.c)
	require.NoError(t, err)
	for i, tc := range []struct{ q, want string }{
		{"今天 OpenAI 发布了什么？", "暂未开启联网搜索"},
		{"帮我总结 https://example.org/test 讲了什么", "暂未开启网页阅读"},
		{"换成蓝色背景", "重新发送原图"},
		{"总结一下群聊", "暂未开启群聊总结"},
	} {
		enqueueSharedTestEvent(t, h.s, h.c, sharedTestEvent(fmt.Sprintf("local-%d", i), "group", "member", tc.q), groupAtMessageCreate)
		h.s.runOne(ctx)
		require.Contains(t, h.sentText(), tc.want)
	}
	var n int
	require.NoError(t, h.db.QueryRow("SELECT COUNT(*) FROM qq_bot_daily_usage").Scan(&n))
	require.Zero(t, n)
	require.Zero(t, h.calls.Load())
}

func TestAssistantAmbientSelectsHelpAndEndsGracefully(t *testing.T) {
	h := newAutoHarness(t)
	h.c.Autonomous.ReplyMode = "assistant"
	h.c.Autonomous.SamplePercent = 100
	h.c.Assistant.AmbientModel = "lightweight"
	h.save(t)
	h.enqueue(t, "off-topic", "我刚刚下班准备去吃饭了", "alice")
	h.run()
	require.Zero(t, h.calls.Load())
	h.enqueue(t, "help-needed", "有没有人知道这个站怎么绑定 QQ？", "bob")
	h.run()
	require.EqualValues(t, 1, h.calls.Load())
	require.EqualValues(t, 1, h.sends.Load())
	require.Contains(t, h.request.Load().(string), "lightweight")
	require.Contains(t, h.request.Load().(string), "助手模式")
	h.enqueue(t, "thanks", "谢谢你！", "bob")
	h.run()
	require.EqualValues(t, 1, h.calls.Load())
	require.EqualValues(t, 1, h.sends.Load())
}

func TestAssistantFollowupUsesOnlyTheCurrentMembersModelName(t *testing.T) {
	ctx := context.Background()
	h := newSiteChatRetryHarness(t, "chat_completions", http.StatusOK, func(w http.ResponseWriter, r *http.Request, _ int32) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "gpt-5-local") || strings.Contains(string(body), "price-must-stay-local") {
			t.Error("missing model name or leaked a price")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"打开 Cursor 的模型设置。"}}]}`)
	})
	h.s.SetModelPriceProvider(siteModelPriceFunc(func(context.Context, string, int64, time.Time) ([]string, error) {
		return []string{"price-must-stay-local"}, nil
	}))
	question := "这个模型怎么在 Cursor 里用？"
	for i, q := range []string{"价格 gpt-5-local", "GPT-5-local 怎么收费的？"} {
		enqueueSharedTestEvent(t, h.s, h.c, sharedTestEvent(fmt.Sprintf("price-%d", i), "group", "member", q), groupAtMessageCreate)
		h.s.runOne(ctx)
		j := Job{ID: "current", AppID: h.c.AppID, GroupID: "group", MemberID: "member", CreatedAt: time.Now()}
		require.Contains(t, sharedHistoryText(h.s.withRecentModel(ctx, h.c, j, question, nil)), "gpt-5-local")
		require.Empty(t, h.s.withRecentModel(ctx, h.c, j, "猫是什么动物？", nil))
		j.MemberID = "other"
		require.Empty(t, h.s.withRecentModel(ctx, h.c, j, question, nil))
		j.MemberID, j.GroupID = "member", "other-group"
		require.Empty(t, h.s.withRecentModel(ctx, h.c, j, question, nil))
		j.GroupID, j.CreatedAt = "group", time.Now().Add(12*time.Minute)
		require.Empty(t, h.s.withRecentModel(ctx, h.c, j, question, nil))
		enqueueSharedTestEvent(t, h.s, h.c, sharedTestEvent(fmt.Sprintf("follow-%d", i), "group", "member", question), groupAtMessageCreate)
		h.s.runOne(ctx)
	}
	require.EqualValues(t, 2, h.calls.Load())
	require.Contains(t, h.sentText(), "打开 Cursor")
}
