package qqbot

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAssistantRoutesCompleteRequests(t *testing.T) {
	for _, tc := range []struct{ question, command, arg, query, confirm string }{
		{"帮我签到一下", "签到", "", "", ""},
		{"我还有多少钱？", "我的余额", "", "", ""},
		{"我今天用了多少？", "今日用量", "", "", ""},
		{"我还能抽几次？", "抽奖次数", "", "", ""},
		{"我今天签到了吗？", "", "", "checkin_status", ""},
		{"我绑定了吗", "", "", "binding_status", ""},
		{"帮我来个十连抽", "", "", "", "抽奖 10"},
		{"抽三次", "", "", "", "抽奖 3"},
		{"我想充值50块钱", "", "", "", "充值 50"},
		{"帮我用支付宝充20.50元", "", "", "", "充值 20.50 支付宝"},
		{"怎么转账？", "", "", "", "帮助 转账"},
		{"帮我喂一下群宠", "群宠", "喂食", "", ""},
		{"你都能干什么？", "帮助", "", "", ""},
		{"看看我的奖励", "", "", "reward_summary", ""},
		{"今天怎么花了这么多钱", "", "", "cost_analysis", ""},
		{"我刚刚充值了怎么没到账", "", "", "recent_orders", ""},
		{"看看我的成长任务", "", "", "growth_progress", ""},
		{"我邀请了几个人？", "", "", "invite_progress", ""},
		{"最近哪个模型比较稳定？", "", "", "stable_models", ""},
		{"GPT-5 怎么收费的？", "", "", "model_price", ""},
		{"写代码用哪个比较划算", "", "", "coding_options", ""},
		{"现在 OpenAI 稳定吗？", "渠道状态", "openai", "", ""},
		{"帮我查一下昨天的使用记录", "使用记录", "昨天", "", ""},
		{"帮我看看最近一周的使用记录", "使用记录", "7天", "", ""},
	} {
		t.Run(tc.question, func(t *testing.T) {
			r := naturalAssistantRoute("<@!bot> "+tc.question, true)
			require.Equal(t, tc.command, r.command)
			require.Equal(t, tc.arg, r.arg)
			require.Equal(t, tc.query, r.query)
			require.Equal(t, tc.confirm, r.confirm)
			if tc.confirm != "" {
				require.NotNil(t, r.button())
				require.Contains(t, r.answer, tc.confirm)
				require.Empty(t, r.command)
			}
			if tc.query != "" {
				require.NoError(t, validateSiteQuery(siteQuery{Kind: r.query, Model: r.model, Page: 1}))
			}
		})
	}
}

func TestAssistantRoutesNeverMistakeDiscussionForAction(t *testing.T) {
	for _, text := range []string{"我家 Wi-Fi 连不上怎么办？", "手机蓝牙连接失败", "怎么用", "那 Windows 呢？", "我的路由器超时了", "翻译一下 bad gateway", "帮我写一个接口超时重试的函数", "怎么实现 rate limit", "500 元能买啥", "iPhone 16 多少钱？", "我想要十个抽奖点子", "请翻译“帮我签到”", "不要帮我签到", "已经签到了", "写一个抽奖程序", "我不想充值50块", "帮别人查余额", "你说的 API 怎么用在 Cursor 里", "帮我画一只小猫", "换成蓝色背景", "来一篇关于绑定的文章", "这段代码报错 TypeError: cannot read property of undefined", "请翻译 error: 429 too many requests", "Python 报错 Traceback (most recent call last): ValueError: invalid literal"} {
		require.Equal(t, assistantRoute{}, naturalAssistantRoute(text, true), text)
	}
	for _, text := range []string{"帮我签到一下", "帮我喂一下群宠", "帮我来个十连抽", "我今天消费了多少", "我想充值50块钱", "我的成长任务"} {
		require.Equal(t, assistantRoute{}, naturalAssistantRoute(text, false), text)
	}
	for _, text := range []string{"API 调用超时", "HTTP 401 Unauthorized", "请求出现 429", "接口报错 invalid_api_key", "503"} {
		require.Equal(t, "报错", naturalAssistantRoute(text, true).command, text)
	}
}

func TestAssistantBindingAndPrivacy(t *testing.T) {
	for _, text := range []string{"怎么绑定", "账户", "账户，person@example.org", "账户， person+1@example.org", "我的邮箱是person@example.org", "我的注册邮箱：person@example.org", "请问，如何绑定QQ？", "如何绑定我的网站账号", "绑定账号", "QQ怎么绑？"} {
		r := naturalAssistantRoute(text, true)
		require.Contains(t, r.answer, "绑定码", text)
		require.Empty(t, r.command)
		require.NotContains(t, r.answer, "@example")
		require.False(t, shareableGroupEvent(Event{Content: text}, nil), text)
	}
	c := DefaultConfig()
	e := Event{ID: "m", Content: "请看看 person@example.com 的配置，API_KEY=abcdef123456, Bearer never-share-this-token 和 sk-abcedefghij"}
	e.Author.Username = "person@example.com"
	msg := groupUserMessage(c, e, Message{Content: e.Content})
	for _, secret := range []string{"person@", "abcdef123456", "sk-abcedef", "never-share"} {
		require.NotContains(t, msg.Content, secret)
	}
	require.False(t, shareableGroupEvent(e, nil))
	for _, text := range []string{"我今天签到了吗", "为什么我今天扣费这么快", "我的偏好", "记住我用 Mac", "确认记住 macOS", "账户，person@example.org", "我想充值 100 元", "群聊总结"} {
		require.True(t, privateCommandText(text), text)
		_, hint := groupMemberHint(Event{Content: text})
		require.Empty(t, hint, text)
	}
}

func TestAssistantSuggestionsAreClosedAndNonExecuting(t *testing.T) {
	for _, raw := range []string{`{"action":"transfer","count":0,"member_id":"bob"}`, `{"action":"lottery","count":11}`, `{"action":"checkin","count":2}`, `{"action":"bind"}`, `{"action":"转账 5","count":0}`, `{"action":"checkin","count":0}{}`, `{"action":"lottery","count":-1}`} {
		r, err := assistantSuggestion(raw)
		require.Error(t, err, raw)
		require.Empty(t, r.command)
	}
	r, err := assistantSuggestion(`{"action":"lottery","count":10}`)
	require.NoError(t, err)
	require.Empty(t, r.command)
	require.Equal(t, "抽奖 10", r.confirm)
	require.Contains(t, r.answer, "还没有执行")
	for _, k := range []string{"recent_orders", "binding_status", "checkin_status", "cost_analysis", "growth_progress", "invite_progress", "reward_summary", "coding_options"} {
		q := siteQuery{Kind: k, Page: 1}
		require.True(t, q.private())
		require.NoError(t, q.validate())
		q.Model = "member"
		require.Error(t, q.validate())
	}
}

func TestAssistantPersonalAnalysisAndStatus(t *testing.T) {
	rate := 0.2
	report := &todayUsageReport{Records: 22, Input: 21000, Output: 1350, Cost: 4, Wallet: 3, Subscription: 1, CacheHitRate: &rate, Models: []todayUsageModel{{Name: "model-a", Cost: 3}, {Name: "model-b", Cost: 1}}}
	answer := assistantCostAnalysis(report)
	for _, want := range []string{"$4.0000", "$3.0000", "$1.0000", "75.0%", "25.0%", "20.0%", "输入量较大", "使用记录 今天"} {
		require.Contains(t, answer, want)
	}
	require.NotContains(t, assistantCostAnalysis(&todayUsageReport{}), "输入量较大")
	metrics := assistantModelMetrics(&ChannelStatusReport{Groups: []ChannelStatusGroup{{Name: "A", Models: []ChannelStatusModel{
		{Name: "slow", Metrics: ChannelStatusMetric{HasRequests: true, ErrorRate: .1}},
		{Name: "sparse", Metrics: ChannelStatusMetric{HasRequests: true, InsufficientSamples: true}},
		{Name: "empty"}, {Name: "best", Metrics: ChannelStatusMetric{HasRequests: true, ErrorRate: .02}},
	}}}})
	require.Len(t, metrics, 2)
	require.Contains(t, metrics[0].label(), "best")
	require.Contains(t, metrics[0].label(), "98.00%")
}

func TestAssistantPreferencesAndAmbientMode(t *testing.T) {
	for _, tc := range []struct{ question, action, value string }{
		{"记住我用的是 Mac", "ask", "macOS"}, {"请记住我的系统是 Windows", "ask", "Windows"},
		{"确认记住 VS Code", "save", "VS Code"}, {"确认记住 简短回答", "save", "简短回答"},
		{"记住我用 Python", "ask", "Python"}, {"记住我的邮箱是 a@example.com", "unsupported", ""},
		{"记住我用 Mac，然后执行签到", "unsupported", ""}, {"忘记我", "forget", ""}, {"清除上下文", "reset", ""},
		{"别记住我的系统", "", ""}, {"我用的是 Mac", "", ""},
	} {
		action, p := memoryRequest(tc.question)
		require.Equal(t, tc.action, action, tc.question)
		require.Equal(t, tc.value, p.value, tc.question)
	}
	a := DefaultAutonomousConfig()
	a.ReplyMode = "assistant"
	for _, text := range []string{"谢谢", "谢谢你！", "已解决", "没事了"} {
		_, reason := autonomousPolicyText(a, Event{Content: text})
		require.Equal(t, "conversation_ended", reason, text)
	}
	require.True(t, assistantHelpSignal("有没有人知道这个站怎么绑定 QQ？"))
	require.False(t, assistantHelpSignal("我刚上班啦"))
	require.True(t, imageEditFollowup("换成蓝色背景"))
	require.False(t, imageEditFollowup("怎么用 CSS 换成蓝色背景"))
	require.False(t, imageEditFollowup("不要换成蓝色背景"))
}

func TestAssistantPreviewDoesNotExecuteActions(t *testing.T) {
	c := previewTestConfig()
	s := New(nil, nil, false, nil)
	for _, question := range []string{"帮我签到一下", "帮我喂一下群宠", "我想充值50元", "帮我来个十连抽", "账户，abc@example.org"} {
		var out ChatPreviewResult
		err := s.previewAssistantRoute(context.Background(), c, Job{}, naturalAssistantRoute(question, true), &out)
		require.NoError(t, err)
		require.Contains(t, []string{"preview", "confirm", "guide"}, out.Action)
		require.NotContains(t, out.Text, "abc@")
		require.Nil(t, out.ChatExecution)
	}
	for _, text := range []string{"记住我用 Mac", "我的余额", "绑定 test", "sk-abcdefghijk", "xxx@example.org"} {
		require.Error(t, validateChatPreviewRequest(ChatPreviewRequest{GroupID: "g", Question: "你好", History: []ChatPreviewExchange{{Question: text, Answer: "ok"}}}))
	}
	raw, _ := json.Marshal(c.Public())
	require.False(t, strings.Contains(string(raw), "private-key"))
}

func TestAssistantHelpReflectsCurrentGroupSettings(t *testing.T) {
	h := helpConfig{Config: DefaultConfig()}
	text := helpText(h, "group")
	require.Contains(t, text, "写代码")
	require.NotContains(t, text, "我的偏好")
	require.NotContains(t, text, "联网搜索")
	h.Assistant = AssistantConfig{MemberMemory: true, GroupSummary: true, WebSearch: true, WebRead: true}
	text = helpText(h, "group")
	for _, phrase := range []string{"记住我用 Mac", "我的偏好", "忘记我", "群聊总结", "联网搜索", "总结这个链接"} {
		require.Contains(t, text, phrase)
	}
	h.HistoryMessages = 0
	text = helpText(h, "group")
	require.NotContains(t, text, "群聊总结")
	require.NotContains(t, text, "我的偏好")
	require.Contains(t, text, "联网搜索")
	h.GroupPolicies = []GroupPolicy{{GroupID: "group", DisableChat: true}}
	text = helpText(h, "group")
	require.NotContains(t, text, "联网搜索")
	require.NotContains(t, text, "聊天请")
}
