//go:build integration

package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestConversationClarificationKeepsCommandsAndGroupLimits(t *testing.T) {
	h := newAutoHarness(t)
	h.c.GroupPolicies = []GroupPolicy{{GroupID: "group", Persona: "技术支持小助手", EmojiStyle: "none", ReplyLength: "short", NamePolicy: "direct", ReplyMode: "assistant", KnowledgeScope: "categories", KnowledgeCategories: []string{"技术"}}}
	h.c.SiteKnowledge = SiteKnowledgeConfig{Enabled: true, Content: "不可跨分类的通用材料", Entries: []SiteKnowledgeEntry{
		{ID: "tech", Title: "客户端安装", Category: "技术", Content: "技术专用材料", Enabled: true},
		{ID: "vip", Title: "客户端安装", Category: "售后", Content: "售后专用材料", Enabled: true},
	}}
	h.save(t)
	h.output.Store("想了解账户还是模型价格？")
	at := func(id, member, text string) {
		enqueueSharedTestEvent(t, h.s, h.c, sharedTestEvent(id, "group", member, text), groupAtMessageCreate)
		h.run()
	}
	at("first", "alice", "请介绍客户端安装")
	require.EqualValues(t, 1, h.calls.Load())
	request := h.request.Load().(string)
	require.Contains(t, request, "技术支持小助手")
	require.Contains(t, request, "技术专用材料")
	require.NotContains(t, request, "售后专用材料")
	require.NotContains(t, request, "不可跨分类的通用材料")
	at("other", "bob", "账户")
	require.Contains(t, h.sent.Load(), "绑定码")
	require.EqualValues(t, 1, h.calls.Load())
	h.output.Store("接着介绍账户如何使用")
	at("clarify", "alice", "账户")
	require.EqualValues(t, 2, h.calls.Load())
	require.Contains(t, h.request.Load(), "想了解账户还是模型价格")
	require.Contains(t, h.sent.Load(), "接着介绍账户")
	at("cmd", "alice", "/帮助")
	require.EqualValues(t, 2, h.calls.Load())
	h.enqueue(t, "passing", "CTAV 刚才说的那个方法不错", "bob")
	var jobs int
	require.NoError(t, h.db.QueryRow("SELECT COUNT(*) FROM qq_bot_jobs WHERE message_id='passing'").Scan(&jobs))
	require.Zero(t, jobs)
	h.enqueue(t, "called", "CTAV，请帮我看下客户端安装", "bob")
	require.Equal(t, "name", h.job(t, "called").TriggerReason)
	h.run()
	require.EqualValues(t, 3, h.calls.Load())
	at("new", "alice", "换个话题，讲个故事")
	require.NotContains(t, h.request.Load(), "接着介绍账户如何使用")
	at("continue-story", "alice", "继续")
	require.Contains(t, h.request.Load(), "讲个故事")
	require.NotContains(t, h.request.Load(), "想了解账户还是模型价格")
}

func TestConversationSandboxSwitchCancelsQueuedAndLateEvents(t *testing.T) {
	h := newAutoHarness(t)
	ctx := context.Background()
	previous := h.c
	enqueueSharedTestEvent(t, h.s, previous, sharedTestEvent("queued", "group", "alice", "旧环境排队问题"), groupAtMessageCreate)
	first := h.job(t, "queued")
	require.Equal(t, &previous.Sandbox, first.ConversationSandbox)
	require.Equal(t, "queued", first.Status)
	scope := Job{AppID: h.c.AppID, GroupID: "group", MemberID: "alice"}
	require.Contains(t, sharedHistoryText(h.s.history(ctx, previous, scope)), "旧环境排队问题")
	h.c.Sandbox = !previous.Sandbox
	h.save(t)
	require.Equal(t, "cancelled", h.job(t, "queued").Status)
	// A webhook accepted before the switch can finish enqueuing afterwards.
	enqueueSharedTestEvent(t, h.s, previous, sharedTestEvent("late", "group", "alice", "旧环境延迟回调"), groupAtMessageCreate)
	require.Equal(t, "queued", h.job(t, "late").Status)
	h.run()
	require.Equal(t, "cancelled", h.job(t, "late").Status)
	require.Zero(t, h.calls.Load())
	require.Zero(t, h.sends.Load())
	require.NotContains(t, sharedHistoryText(h.s.history(ctx, h.c, scope)), "旧环境")
	h.output.Store("新环境正常回答")
	enqueueSharedTestEvent(t, h.s, h.c, sharedTestEvent("now", "group", "alice", "今天怎么安排"), groupAtMessageCreate)
	h.run()
	require.EqualValues(t, 1, h.calls.Load())
	require.EqualValues(t, 1, h.sends.Load())
	require.NotContains(t, h.request.Load().(string), "旧环境")
	require.Equal(t, &h.c.Sandbox, h.job(t, "now").ConversationSandbox)
}

func TestConversationSandboxIsolatesQuotesAndFollowups(t *testing.T) {
	h := newAutoHarness(t)
	ctx := context.Background()
	previous := h.c
	h.output.Store("旧环境的回答")
	enqueueSharedTestEvent(t, h.s, previous, sharedTestEvent("old", "group", "alice", "帮我安排今天的学习"), groupAtMessageCreate)
	h.run()
	j := h.job(t, "old")
	require.Equal(t, "completed", j.Status)
	_, err := h.db.Exec(`UPDATE qq_bot_jobs SET site_query='{"kind":"model_price","model":"example","status":"succeeded"}' WHERE id=$1`, j.ID)
	require.NoError(t, err)
	img := sharedTestEvent("photo", "group", "alice", "")
	img.Attachments = []Attachment{{ContentType: "image/png", URL: "https://example.invalid/old.png"}}
	previous.ImageEnabled = true
	require.NoError(t, h.s.rememberIncomingImages(ctx, previous, img))
	quote := sharedTestEvent("quote", "group", "alice", "这张图片")
	quote.MessageReference.MessageID = img.ID
	check := func(c Config, same bool) {
		t.Helper()
		ref, err := h.s.referencedMessage(ctx, c, "group", "reply-1")
		require.NoError(t, err)
		require.Equal(t, same, ref != nil)
		_, images, err := h.s.referencedImageSources(ctx, c, quote, nil)
		require.NoError(t, err)
		require.Equal(t, same, len(images) == 1)
		query, err := h.s.lastDeliveredSiteQuery(ctx, c, Job{AppID: c.AppID, GroupID: "group", MemberID: "alice", CreatedAt: j.CreatedAt.Add(time.Second)})
		require.NoError(t, err)
		require.Equal(t, same, query != nil)
	}
	check(previous, true)
	h.c.Sandbox = !previous.Sandbox
	h.save(t)
	check(h.c, false)
}

func TestDirectBatchOneTurnMemberScopeAndRedelivery(t *testing.T) {
	ctx := context.Background()
	h := newAutoHarness(t)
	h.c.Autonomous.Enabled = false
	h.c.Assistant.DirectMergeSeconds = 2
	h.save(t)
	first := sharedTestEvent("first", "group", "alice", "<@!this-bot> 帮我看看这个问题")
	enqueueSharedTestEvent(t, h.s, h.c, first, groupAtMessageCreate)
	h.run()
	require.Zero(t, h.calls.Load(), "not ready yet")
	h.enqueue(t, "wrong", "另一个人的消息", "bob")
	enqueueSharedTestEvent(t, h.s, h.c, sharedTestEvent("wrong-group", "other-group", "alice", "其他群消息"), groupMessageCreate)
	second := sharedTestEvent("second", "group", "alice", "配置后启动失败")
	for _, kind := range []string{groupMessageCreate, groupAtMessageCreate, groupMessageCreate, groupAtMessageCreate} {
		enqueueSharedTestEvent(t, h.s, h.c, second, kind)
	}
	var data AutonomousExecution
	job := h.job(t, "first")
	require.NoError(t, json.Unmarshal(job.AutonomousData, &data))
	require.Equal(t, 2, data.BatchMessages)
	require.Contains(t, string(job.Payload), "配置后启动失败")
	require.NotContains(t, string(job.Payload), "另一个人")
	require.NotContains(t, string(job.Payload), "其他群")
	_, err := h.db.Exec(`UPDATE qq_bot_jobs SET autonomous_ready_at=NOW() WHERE id=$1`, job.ID)
	require.NoError(t, err)
	h.output.Store("请提供报错截图")
	h.run()
	h.run()
	require.EqualValues(t, 1, h.calls.Load())
	require.EqualValues(t, 1, h.sends.Load())
	require.Equal(t, 1, strings.Count(h.request.Load().(string), "配置后启动失败"))
	var count int
	require.NoError(t, h.db.QueryRowContext(ctx, `SELECT count FROM qq_bot_daily_usage WHERE scope='member:alice' AND kind='chat'`).Scan(&count))
	require.Equal(t, 1, count)
	// Redelivery after the job finished cannot reinsert the second fragment
	// into a later conversation or create a second model call.
	enqueueSharedTestEvent(t, h.s, h.c, second, groupAtMessageCreate)
	h.run()
	require.EqualValues(t, 1, h.calls.Load())
	require.NoError(t, h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM qq_bot_group_messages WHERE member_id='alice' AND content LIKE '%配置后启动失败%'`).Scan(&count))
	require.Equal(t, 1, count)
}

func TestDirectBatchScreenshotAndCommandBypass(t *testing.T) {
	h := newAutoHarness(t)
	h.c.Assistant.DirectMergeSeconds = 2
	h.save(t)
	enqueueSharedTestEvent(t, h.s, h.c, sharedTestEvent("ask", "group", "alice", "帮我看这张图"), groupAtMessageCreate)
	img := sharedTestEvent("shot", "group", "alice", "")
	img.Attachments = []Attachment{{ContentType: "image/png", URL: "https://example.invalid/screen.png"}}
	enqueueSharedTestEvent(t, h.s, h.c, img, groupMessageCreate)
	h.enqueue(t, "command", "/帮助", "alice")
	var payload Event
	require.NoError(t, json.Unmarshal(h.job(t, "ask").Payload, &payload))
	require.Len(t, payload.Attachments, 1)
	require.NotContains(t, payload.Content, "帮助")
	j, err := h.s.claimJob(context.Background())
	require.NoError(t, err)
	require.Equal(t, "command", j.MessageID)
	require.Zero(t, h.calls.Load())
	h.s.finish(j, "completed", "")
	h.enqueue(t, "later", "不要合并到更早的一轮", "alice")
	require.NotContains(t, string(h.job(t, "ask").Payload), "更早的一轮")
}

func TestAssistantQualityPublicQuoteOnlyAndRetention(t *testing.T) {
	ctx := context.Background()
	h := newAutoHarness(t)
	scope := ReviewScope{AppID: h.c.AppID, Sandbox: h.c.Sandbox, GroupID: "group"}
	h.output.Store("先检查本地配置。")
	enqueueSharedTestEvent(t, h.s, h.c, sharedTestEvent("original", "group", "alice", "如何安装客户端 13812345678"), groupAtMessageCreate)
	h.run()
	feedback := func(id, member, reason string) {
		e := sharedTestEvent(id, "group", member, reason)
		e.MessageReference.MessageID = "reply-1"
		enqueueSharedTestEvent(t, h.s, h.c, e, groupMessageCreate)
		h.run()
	}
	feedback("r1", "alice", "答非所问")
	feedback("r2", "alice", "这个回答不错")
	feedback("r3", "bob", "太啰嗦了")
	require.EqualValues(t, 1, h.calls.Load())
	report, err := h.s.AnswerQuality(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, 2, report.Answers)
	require.Equal(t, map[string]int{"helpful": 1, "verbose": 1}, report.Counts)
	require.Len(t, report.Reviews, 2)
	require.Contains(t, report.Reviews[0].Answer, "本地配置")
	raw, _ := json.Marshal(report)
	require.NotContains(t, string(raw), "13812345678")
	require.NotContains(t, string(raw), "alice")
	other := scope
	other.GroupID = "other-group"
	empty, err := h.s.AnswerQuality(ctx, other)
	require.NoError(t, err)
	require.Empty(t, empty.Reviews)
	other.Sandbox = !other.Sandbox
	_, err = h.s.AnswerQuality(ctx, other)
	require.Error(t, err)
	_, err = h.db.Exec("UPDATE qq_bot_message_references SET shareable=false WHERE message_id='reply-1'")
	require.NoError(t, err)
	feedback("r4", "other", "没解决")
	empty, err = h.s.AnswerQuality(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, 2, empty.Answers)
	require.Empty(t, empty.Reviews)
	_, err = h.db.Exec("UPDATE qq_bot_jobs SET created_at=NOW()-INTERVAL '25 hours'; UPDATE qq_bot_message_references SET shareable=true")
	require.NoError(t, err)
	empty, err = h.s.AnswerQuality(ctx, scope)
	require.NoError(t, err)
	require.Empty(t, empty.Reviews)
	require.Equal(t, 2, empty.Answers)
}

func TestAssistantLabLocalDraftAndConfirmedComparison(t *testing.T) {
	ctx := context.Background()
	h := newAutoHarness(t)
	h.output.Store("示例答案")
	h.c.Autonomous.ReplyMode = "assistant"
	h.save(t)
	scope := ReviewScope{AppID: h.c.AppID, Sandbox: h.c.Sandbox, GroupID: "group"}
	c, err := h.s.Config(ctx)
	require.NoError(t, err)
	prompt := "这只是草稿"
	req := AssistantLabRequest{ReviewScope: scope, Versions: configVersions(c), Draft: &ConversationDraft{Prompt: &prompt, Routing: &LabRouting{Code: "code-draft", Vision: "vision-draft"}}}
	for _, spec := range []struct{ q, scene, expected string }{
		{"如何写 Python 函数", "direct", "chat"}, {"帮我解读", "image", "chat"}, {"/签到", "direct", "command"}, {"CTAV 刚才说的不错", "ambient", "silence"}, {"谢谢，解决了", "ambient", "silence"}, {"我想充值50块钱", "direct", "confirm"}, {"账户", "direct", "chat"},
	} {
		req.Cases = append(req.Cases, LabScenario{ReviewCase: ReviewCase{Question: spec.q, Scene: spec.scene, Expected: spec.expected}})
	}
	req.Cases[6].History = []ChatPreviewExchange{{Question: "你们有什么服务", Answer: "想了解账户还是价格？"}}
	result, err := h.s.AssistantLab(ctx, req)
	require.NoError(t, err)
	require.Len(t, result, 7)
	for i, row := range result {
		require.True(t, *row.Saved.Match, fmt.Sprint(i, ": ", row))
		require.True(t, *row.Draft.Match)
	}
	require.Equal(t, "code-draft", result[0].Draft.Model)
	require.Equal(t, "vision-draft", result[1].Draft.Model)
	require.Equal(t, 1, result[6].Draft.HistoryTurns)
	require.Zero(t, h.calls.Load())
	req.ConfirmLive = true
	_, err = h.s.AssistantLab(ctx, req)
	require.Error(t, err)
	req.Cases = req.Cases[:1]
	req.Cases[0].History = []ChatPreviewExchange{{Question: "我遇到错误", Answer: "验证码是 123456"}}
	_, err = h.s.AssistantLab(ctx, req)
	require.Error(t, err)
	require.Zero(t, h.calls.Load())
	req.Cases[0].History = nil
	req.Cases[0].ExpectedText = "示例"
	result, err = h.s.AssistantLab(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, result[0].Draft.Answer)
	require.True(t, *result[0].Draft.TextMatch)
	require.Contains(t, h.request.Load(), prompt)
	require.EqualValues(t, 2, h.calls.Load())
	require.Zero(t, h.sends.Load())
	after, err := h.s.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, c.SystemPrompt, after.SystemPrompt)
	var jobs int
	require.NoError(t, h.db.QueryRow("SELECT COUNT(*) FROM qq_bot_jobs").Scan(&jobs))
	require.Zero(t, jobs)
	req.Versions["chat"] = "stale"
	_, err = h.s.AssistantLab(ctx, req)
	require.ErrorIs(t, err, ErrConfigConflict)
	require.EqualValues(t, 2, h.calls.Load())
}

func TestAssistantReviewedCasesAndMeterIsolation(t *testing.T) {
	ctx := context.Background()
	h := newAutoHarness(t)
	scope := ReviewScope{AppID: h.c.AppID, Sandbox: h.c.Sandbox, GroupID: "group"}
	item := ReviewCase{Question: "能解释一下 Python 吗", Scene: "direct", Expected: "chat"}
	require.NoError(t, h.s.UpdateReviewCase(ctx, scope, item, false))
	for _, question := range []string{"绑定 12345678", "我的邮箱是 a@example.com", "sk-secret-key-content", "https://example.invalid/test", "验证码是 654321", "密码 abc123", "联系方式 138 1234 5678", "支付口令 1234"} {
		bad := item
		bad.Question = question
		require.Error(t, h.s.UpdateReviewCase(ctx, scope, bad, false))
	}
	report, err := h.s.AnswerQuality(ctx, scope)
	require.NoError(t, err)
	require.Len(t, report.Cases, 1)
	require.NoError(t, h.s.UpdateReviewCase(ctx, scope, report.Cases[0], true))
	report, err = h.s.AnswerQuality(ctx, scope)
	require.NoError(t, err)
	require.Empty(t, report.Cases)
	_, err = h.db.Exec("CREATE TABLE usage_logs(request_id text,actual_cost numeric,user_id bigint,api_key_id bigint); INSERT INTO usage_logs VALUES('client:a',0.2,7,4),('client:b',0.4,7,4),('client:a',10,7,8),('client:unrelated',3,7,4)")
	require.NoError(t, err)
	h.c.SiteAPIKeyID, h.c.SiteOwnerID = 4, 7
	m := &previewMeter{ids: []string{"client:a", "client:b"}}
	cost := h.s.previewCost(ctx, h.c, m)
	require.NotNil(t, cost)
	require.InDelta(t, 0.6, *cost, 1e-8)
	m.incomplete = true
	require.Nil(t, h.s.previewCost(ctx, h.c, m))
}

func TestAssistantBatchSkipsSensitiveAndExpired(t *testing.T) {
	c := DefaultConfig()
	c.Enabled = true
	for i, text := range []string{"签到", "/abc", "帮我签到", "我的余额", "绑定码", "user@example.com", "我想充值10元", "抽奖 1", "绑定 xxxxx"} {
		e := sharedTestEvent(fmt.Sprint(i), "group", "member", text)
		require.False(t, directFragment(c, e, true), text)
	}
	e := sharedTestEvent("stale", "group", "member", "我补充个截图")
	e.Timestamp, _ = json.Marshal(time.Now().Add(-time.Hour))
	require.False(t, directFragment(c, e, false))
	h := newAutoHarness(t)
	_, err := h.s.claimJob(context.Background())
	require.ErrorIs(t, err, sql.ErrNoRows)
}
