package qqbot

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type guideMailStub struct{}

func (guideMailStub) FrontendURL(context.Context) string { return "https://site.example/" }
func (guideMailStub) LookupAccount(context.Context, string) (int64, string, error) {
	return 0, "", nil
}
func (guideMailStub) SendEmail(context.Context, string, string, string) error { return nil }

func TestTutorialIndexListsEveryTopic(t *testing.T) {
	text := tutorialIndexText()
	for _, topic := range tutorialTopics {
		require.Contains(t, text, "**"+topic.title+"**")
		require.Contains(t, text, "教程 "+topic.keyword)
	}
	require.Contains(t, text, "只私发")
}

func TestTutorialAccessUsesSiteAddressWithoutSecrets(t *testing.T) {
	s := &Service{bindingEmail: guideMailStub{}}
	text := tutorialText(context.Background(), s, Config{}, "接入")
	require.Contains(t, text, "https://site.example/v1")
	require.Contains(t, text, "Authorization: Bearer")
	require.Contains(t, text, "/chat/completions")
	require.NotContains(t, text, "AppSecret")
}

func TestTutorialWithoutSiteAddressStaysGeneric(t *testing.T) {
	text := tutorialText(context.Background(), &Service{}, Config{}, "接入")
	require.Contains(t, text, "站点地址/v1")
	require.NotContains(t, text, "https://")
}

func TestTutorialTopicsAndFallback(t *testing.T) {
	for _, arg := range []string{"绑定", "接入", "API", "充值", "活动", "签到", "常见问题"} {
		require.NotEmpty(t, tutorialText(context.Background(), &Service{}, Config{}, arg))
	}
	fallback := tutorialText(context.Background(), &Service{}, Config{}, "不存在的主题")
	require.Contains(t, fallback, "未找到该教程主题")
	require.Contains(t, fallback, "教程 接入")
}

func TestTutorialShowsOnlyEnabledOptionalFeatures(t *testing.T) {
	activity := tutorialText(context.Background(), &Service{}, Config{}, "活动")
	require.NotContains(t, activity, "生图")
	enabled := tutorialText(context.Background(), &Service{}, Config{ImageEnabled: true}, "活动")
	require.Contains(t, enabled, "生图")

	faq := tutorialText(context.Background(), &Service{}, Config{}, "常见问题")
	require.NotContains(t, faq, "余额转账")
	transfer := tutorialText(context.Background(), &Service{}, Config{TransferEnabled: true}, "常见问题")
	require.Contains(t, transfer, "余额转账")
}

func TestErrorGuideIndexListsCommonFailures(t *testing.T) {
	text := errorGuideText("")
	for _, code := range []string{"401", "402", "403", "404", "429", "5xx"} {
		require.Contains(t, text, "**"+code+"**")
	}
	require.Contains(t, text, "不会复述")
}

func TestErrorGuideMatchesKnownFailures(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"401 invalid_api_key", "密钥无效"},
		{`{"error":{"code":"insufficient_quota"}} HTTP 429`, "余额或额度不足"},
		{"429 rate limit exceeded", "请求过于频繁"},
		{"404 model_not_found", "模型名不存在"},
		{"502 bad gateway", "上游服务异常"},
		{"dial tcp: no such host", "连接、超时或证书错误"},
		{"context_length_exceeded", "上下文超长"},
		{"403 no available channel", "无可用渠道"},
	}
	for _, tc := range cases {
		text := errorGuideText(tc.input)
		require.Contains(t, text, tc.want, tc.input)
	}
}

func TestErrorGuideDoesNotEchoPastedSecrets(t *testing.T) {
	input := `sk-live-ABC123 invalid_api_key from request`
	text := errorGuideText(input)
	require.Contains(t, text, "密钥无效")
	require.NotContains(t, text, "sk-live")
	require.NotContains(t, text, "ABC123")
}

func TestErrorGuideUnknownFallsBackToChecklist(t *testing.T) {
	text := errorGuideText("something completely unknown")
	require.Contains(t, text, "未识别具体错误")
	require.Contains(t, text, "报错 401")
	require.Contains(t, text, "去掉密钥")
}

func TestNaturalErrorArgumentRoutesOnlyErrorRequests(t *testing.T) {
	for _, input := range []string{
		"401 是什么错误",
		"401",
		"接口调用失败怎么办",
		"模型报错怎么回事",
		"为什么余额不足",
	} {
		_, ok := naturalErrorArgument(input)
		require.True(t, ok, input)
	}
	for _, input := range []string{
		"怎么写报错处理代码",
		"今天天气不错",
		"帮我写一个函数",
		"这个模型好用吗",
		"500 元能充多少",
		"502 号房间在哪",
	} {
		_, ok := naturalErrorArgument(input)
		require.False(t, ok, input)
	}
}

func TestNaturalTutorialAndRecommendationRequests(t *testing.T) {
	topic, ok := naturalTutorialRequest("怎么接入")
	require.True(t, ok)
	require.Equal(t, "接入", topic)
	_, ok = naturalTutorialRequest("帮我写一个故事")
	require.False(t, ok)

	topic, ok = naturalRecommendationRequest("写代码用什么模型")
	require.True(t, ok)
	require.Equal(t, "代码", topic)
	topic, ok = naturalRecommendationRequest("推荐模型")
	require.True(t, ok)
	require.Empty(t, topic)
	_, ok = naturalRecommendationRequest("今天聊什么")
	require.False(t, ok)
}

func TestHelpListsServiceGuides(t *testing.T) {
	text := helpText(enabledHelpTestConfig(), "group")
	require.Contains(t, text, "**教程 [主题]**")
	require.Contains(t, text, "**报错 [状态码或报错内容]**")
	require.Contains(t, text, "**推荐 [场景] [页码]**")
	require.True(t, isBuiltinCommand("教程"))
	require.True(t, isBuiltinCommand("报错"))
	require.True(t, isBuiltinCommand("推荐"))
}
