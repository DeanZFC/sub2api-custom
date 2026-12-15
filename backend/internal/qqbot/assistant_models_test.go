package qqbot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestAssistantRouteModelsAndBudget(t *testing.T) {
	c := DefaultConfig()
	c.ChatModel = "primary"
	c.Assistant = AssistantConfig{GeneralModel: "fast", CodeModel: "coder", ReasoningModel: "reason", VisionModel: "vision", FallbackModel: "backup"}
	for _, tc := range []struct {
		question, model string
		image           bool
	}{
		{"你好", "fast", false}, {"请写个 Python 函数", "coder", false}, {"请证明费马小定理", "reason", false}, {"这个代码哪里不对", "vision", true},
	} {
		input := Message{Content: tc.question}
		if tc.image {
			input.Images = []string{"data:image/png;base64,test"}
		}
		got, _ := assistantRouteModel(c, []Message{{Role: "system", Content: "代码"}, groupUserMessage(c, Event{}, input)})
		require.Equal(t, tc.model, got.ChatModel)
	}
	for _, code := range []string{"http_401", "http_403", "http_400", "http_402", "canceled", "content_filter", "model_policy", "quota", "output_limit", "invalid_response"} {
		_, ok := assistantFallback(c, code)
		require.False(t, ok, code)
	}
	changed, ok := assistantFallback(c, "http_503")
	require.True(t, ok)
	require.Equal(t, "backup", changed.ChatModel)
	require.Equal(t, "primary", c.ChatModel)
	c.Assistant.FallbackURL = "https://example.org/v1"
	require.Error(t, c.validateAssistant(), "never reuse the primary secret on another URL")
	c.FallbackAPIKey = "fallback-dummy"
	require.NoError(t, c.validateAssistant())
	public := c.Public()
	require.Empty(t, public.FallbackAPIKey)
	require.True(t, public.FallbackAPIKeySet)
	serialized, _ := json.Marshal(publicSection(c, "chat"))
	require.NotContains(t, string(serialized), "fallback-dummy")
	require.NotContains(t, string(serialized), "fallback_api_key")
}

func TestAssistantPlainChatWithImageToolsAndFallback(t *testing.T) {
	for _, protocol := range []string{"chat_completions", "responses"} {
		t.Run(protocol, func(t *testing.T) {
			var attempts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				var body map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.Equal(t, "auto", body["tool_choice"])
				if strings.HasPrefix(r.URL.Path, "/main/") {
					require.Equal(t, "Bearer main-dummy", r.Header.Get("Authorization"))
					require.Equal(t, "fast", body["model"])
					w.WriteHeader(http.StatusUnauthorized)
					fmt.Fprint(w, "DO_NOT_RETURN")
					return
				}
				require.Equal(t, "Bearer backup-dummy", r.Header.Get("Authorization"))
				require.Equal(t, "backup", body["model"])
				if protocol == "responses" {
					fmt.Fprint(w, `{"status":"completed","output_text":"今天做碗番茄面吧。","usage":{"input_tokens":12,"output_tokens":4}}`)
				} else {
					fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":"今天做碗番茄面吧。"}}],"usage":{"prompt_tokens":12,"completion_tokens":4}}`)
				}
			}))
			defer server.Close()
			c := DefaultConfig()
			c.BaseURL, c.APIKey, c.ChatModel, c.ChatProtocol, c.ImageEnabled = server.URL+"/main/v1", "main-dummy", "primary", protocol, true
			c.Assistant.GeneralModel = "fast"
			c.Assistant.FallbackModel = "backup"
			c.Assistant.FallbackURL = server.URL + "/other/v1"
			c.FallbackAPIKey = "backup-dummy"
			turn, err := New(nil, nil, false, nil).siteChatTurn(context.Background(), c, []Message{{Role: "user", Content: "今天吃什么"}})
			require.NoError(t, err)
			require.Equal(t, "今天做碗番茄面吧。", turn.Text)
			require.Empty(t, turn.ImagePrompt)
			require.Equal(t, 2, turn.ChatExecution.Attempts)
			require.Equal(t, "http_401", turn.ChatExecution.PrimaryError)
			require.True(t, turn.ChatExecution.Fallback)
			require.Equal(t, "backup", turn.ChatExecution.Model)
			require.EqualValues(t, 12, turn.InputTokens)
			require.EqualValues(t, 2, attempts.Load())
		})
	}
}

func TestAssistantWebIntentAndBoundaries(t *testing.T) {
	for _, q := range []string{"今天 OpenAI 发布了什么？", "最新的 Claude 模型是什么？", "帮我搜一下 Go 官方文档", "联网查一下明天北京天气", "最近 GitHub 有什么更新", "现在有哪些好用的 AI 编程工具？", "明天杭州天气怎么样", "帮我查一下这个 GitHub 项目", "这个报错网上有没有解决方案"} {
		kind, query := assistantWebIntent(q)
		require.Equal(t, "search", kind, q)
		require.NotEmpty(t, query)
	}
	for _, q := range []string{"帮我查询今天用量", "我家 wifi 连不上", "不要联网搜索最新消息", "查一下我的订单", "帮我搜一下 person@example.org", "搜索 sk-dummy-dummy-test", "帮我查一下本站最新价格", "怎么用", "翻译一下 https://example.org", "帮我写一篇今天的新闻稿", "把最新的版本翻译成英文", "教我如何创建 GitHub 仓库", "什么是官方文档"} {
		k, _ := assistantWebIntent(q)
		require.Empty(t, k, q)
	}
	for _, u := range []string{"http://example.org/", "https://127.0.0.1/", "https://[::1]/", "https://a:b@example.org/", "https://example.org:8181/", "https://example.org/?auth=foo", "https://example.org/#anchor", "https://example.org/checkout/test", "https://intranet.local/doc", "file:///guide"} {
		require.False(t, assistantPublicLink(u, true), u)
	}
	require.True(t, assistantPublicLink("https://example.org/docs/start", true))
	for _, raw := range []string{"https://example.org/?access_token=test-only", "https://example.org/?sig=dummy", "https://example.org/?user=lee%40example.org", "https://example.org/checkout/test-only", "https://example.org/#access_token=unsafe"} {
		require.False(t, assistantPublicLink(raw, false))
		require.True(t, privateCommandText(raw))
		require.NotContains(t, redactAssistantText("请看看 "+raw), "example.org")
	}
	require.Equal(t, "教程 公开正文", strings.Join(strings.Fields(assistantHTMLText([]byte("<html><script>bad</script><style>secret</style><nav>menu</nav><h1>教程</h1><p>公开正文</p></html>"))), " "))
}

func TestAssistantWebUsesCurrentQuestionOnlyAndDisablesActions(t *testing.T) {
	ctx := context.Background()
	c := DefaultConfig()
	c.Assistant.WebRead, c.Assistant.WebSearch = true, true
	s := New(nil, nil, false, nil)
	var searches, reads, chats atomic.Int32
	s.SetAssistantSearch(func(_ context.Context, q string) ([]AssistantSource, error) {
		searches.Add(1)
		require.Equal(t, "Go 官方文档", q)
		return []AssistantSource{{URL: "https://example.org/docs", Title: "官方说明", Text: "测试公开正文"}, {URL: "https://example.org/docs", Title: "dup", Text: "duplicate"}, {URL: "http://localhost", Title: "private", Text: "not_allowed"}}, nil
	})
	s.assistantReader = func(_ context.Context, u string) (AssistantSource, error) {
		reads.Add(1)
		return AssistantSource{Title: "项目说明", URL: u, Text: "测试公开正文"}, nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chats.Add(1)
		raw, _ := io.ReadAll(r.Body)
		require.NotContains(t, string(raw), "hidden-history")
		require.NotContains(t, string(raw), "not_allowed")
		require.NotContains(t, string(raw), `"tools"`)
		require.Contains(t, string(raw), "测试公开正文")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"这里是官方说明 [1]。"}}]}`)
	}))
	defer server.Close()
	c.BaseURL, c.ChatModel = server.URL, "mock"
	for _, q := range []string{"帮我搜一下 Go 官方文档", "帮我看看 https://example.org/docs 讲了什么"} {
		turn, err := s.assistantTurn(ctx, c, []Message{{Role: "user", Content: "hidden-history"}}, q, true)
		require.NoError(t, err)
		require.Contains(t, turn.Text, "https://example.org/docs")
		require.Len(t, turn.Sources, 1)
		require.Empty(t, turn.Sources[0].Text)
		require.Equal(t, 1, turn.ChatExecution.SourceCount)
		require.Nil(t, turn.SiteQuery)
	}
	c.Assistant.WebRead, c.Assistant.WebSearch = false, false
	turn, err := s.assistantTurn(ctx, c, nil, "联网搜索 Go 文档", true)
	require.NoError(t, err)
	require.Equal(t, "search_disabled", turn.ChatExecution.WebStatus)
	require.EqualValues(t, 1, searches.Load())
	require.EqualValues(t, 1, reads.Load())
	require.EqualValues(t, 2, chats.Load())
}

func TestAssistantKnowledgeHybridCachesOnlyDocumentsAndFallsBack(t *testing.T) {
	var documents, questions atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/embeddings", r.URL.Path)
		var req struct {
			Input []string `json:"input"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.NotContains(t, strings.Join(req.Input, " "), "disabled-content")
		if len(req.Input) > 1 {
			documents.Add(1)
			fmt.Fprint(w, `{"data":[{"index":1,"embedding":[1,0]},{"index":0,"embedding":[0,1]}]}`)
		} else {
			if questions.Add(1) > 2 {
				w.WriteHeader(503)
				return
			}
			fmt.Fprint(w, `{"data":[{"index":0,"embedding":[1,0]}]}`)
		}
	}))
	defer server.Close()
	c := DefaultConfig()
	c.BaseURL, c.Assistant.EmbeddingModel = server.URL+"/v1", "embedding"
	c.SiteKnowledge = SiteKnowledgeConfig{Enabled: true, Entries: []SiteKnowledgeEntry{
		{Enabled: true, ID: "a", Title: "充值说明", Content: "请在网站支付"},
		{Enabled: true, ID: "b", Title: "模型接入", Content: "在 Cursor 里配置"},
		{ID: "c", Title: "草稿", Content: "disabled-content"},
	}}
	s := New(nil, nil, false, nil)
	for _, q := range []string{"如何让编辑器工作", "怎样让开发工具工作"} {
		items, mode := s.assistantKnowledge(context.Background(), c, q)
		require.Equal(t, "hybrid", mode)
		require.Len(t, items, 1)
		require.Equal(t, "b", items[0].ID)
	}
	local, mode := s.assistantKnowledge(context.Background(), c, "支持哪些付款方式呢")
	require.Equal(t, "local_fallback", mode)
	require.Equal(t, "a", local[0].ID)
	require.EqualValues(t, 1, documents.Load())
	for _, q := range []string{"我的余额", "绑定 somebody@example.org", "我的充值记录", "怎么充钱"} {
		_, mode = s.assistantKnowledge(context.Background(), c, q)
		require.Equal(t, "local", mode)
	}
	require.EqualValues(t, 3, questions.Load())
	require.Equal(t, "b", siteKnowledgeSourcesForQuestion(c.SiteKnowledge, "如何设置 Cursor")[0].ID)
}

func TestAssistantPreviewIsolatedMultiTurn(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	c := previewTestConfig()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		require.Contains(t, string(body), "我用的是 Mac")
		require.Contains(t, string(body), "那 Windows 呢")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"在 Windows 上…"}}]}`)
	}))
	defer server.Close()
	c.BaseURL = server.URL
	expectPreviewConfig(t, mock, c)
	s := New(db, previewEncryptor{}, true, nil)
	out, err := s.PreviewChat(context.Background(), ChatPreviewRequest{GroupID: "group", Question: "那 Windows 呢", History: []ChatPreviewExchange{{Question: "我用的是 Mac", Answer: "macOS 配置步骤"}}})
	require.NoError(t, err)
	require.True(t, out.CanContinue)
	require.Contains(t, out.Text, "Windows")
	require.NoError(t, mock.ExpectationsWereMet(), "No reads of real history, no jobs and no usage mutations.")
}

func TestAssistantPendingPlanDoesNotForceOrdinaryChat(t *testing.T) {
	c := DefaultConfig()
	c.ImageEnabled = true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "auto", body["tool_choice"])
		fmt.Fprint(w, `{"choices":[{"message":{"content":"可以试试番茄鸡蛋面。"}}]}`)
	}))
	defer server.Close()
	c.BaseURL = server.URL + "/v1"
	s := New(nil, nil, false, nil)
	pending := withPendingImagePlan(nil, &pendingImagePlan{Prompt: "猫咪图", Action: chatImageToolName})
	require.True(t, confirmsImagePlan(append(pending, Message{Role: "user", Content: "就这个吧"})))
	turn, err := s.siteChatTurn(context.Background(), c, append(pending, Message{Role: "user", Content: "今天晚饭吃什么？"}))
	require.NoError(t, err)
	require.Contains(t, turn.Text, "番茄")
	require.Empty(t, turn.ImagePrompt)
}

func TestAssistantRecoversOnExplicitUnsupportedToolsOnly(t *testing.T) {
	require.False(t, unsupportedChatTools([]byte(`{"error":{"code":"invalid_request","param":"tools","message":"invalid schema"}}`)))
	require.False(t, unsupportedChatTools([]byte(`{"error":{"code":"unsupported_parameter","param":"max_tokens"}}`)))
	require.True(t, unsupportedChatTools([]byte(`{"error":{"message":"This model does not support function calling."}}`)))
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if calls.Add(1) == 1 {
			if !strings.Contains(string(data), siteQueryToolName) {
				t.Error("first turn should offer site tools")
			}
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"code":"unsupported_parameter","param":"tools","message":"private error"}}`)
			return
		}
		if strings.Contains(string(data), "\"tools\"") || strings.Contains(string(data), "真实指令清单 JSON") || !strings.Contains(string(data), "本轮仅可文字回答") {
			t.Error("invalid text-only downgrade")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"太阳光经过水滴的折射与反射，形成彩虹。"}}]}`)
	}))
	defer server.Close()
	c := DefaultConfig()
	c.BaseURL = server.URL + "/v1"
	messages := withChatCapabilities([]Message{{Role: "user", Content: "为什么有彩虹？"}}, c, Job{})
	result, err := New(nil, nil, false, nil).siteChatTurn(context.Background(), c, messages)
	require.NoError(t, err)
	require.EqualValues(t, 2, calls.Load())
	require.Contains(t, result.Text, "水滴")
	require.Nil(t, result.SiteQuery)
	require.Equal(t, "tools_unsupported", result.ChatExecution.LastErrorCode)
	require.Equal(t, 2, result.ChatExecution.Attempts)
}

func TestConversationKeepsOnlyCurrentTopicForRouting(t *testing.T) {
	c := DefaultConfig()
	c.Assistant.CodeModel, c.Assistant.GeneralModel = "coder", "general"
	turn := func(text string) Message { return groupHistoryEntry{Speaker: "member", Text: text}.message("user") }
	prior := []Message{{Role: "system", Content: "instructions"}, turn("Python 函数为什么没结果"), {Role: "assistant", Content: "参考方案一和二"}, turn("第二个"), {Role: "assistant", Content: "先启动调试器"}}
	m, _ := assistantRouteModel(c, append(prior, turn("还是不行")))
	require.Equal(t, "coder", m.ChatModel)
	for _, question := range []string{"为什么天空是蓝色的", "换个话题，说说天气", "这本书怎么用来学英语", "明天去哪里吃饭呢"} {
		m, _ = assistantRouteModel(c, append(prior, turn(question)))
		require.Equal(t, "general", m.ChatModel)
		require.Equal(t, question, retrievalQuestion(question, prior))
	}
	prior = append(prior, turn("换个话题，讲个故事"), Message{Role: "assistant", Content: "从前有座山"})
	result := conversationMessages("继续", prior, Job{})
	require.Len(t, result, 3)
	require.Equal(t, "instructions", result[0].Content)
	require.Contains(t, result[1].Content, "讲个故事")
	require.NotContains(t, retrievalQuestion("继续", result), "Python")
	require.Len(t, conversationMessages("另一个问题", result, Job{}), 1)
}
