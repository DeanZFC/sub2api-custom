package qqbot

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"
)

// Empty fields inherit the original chat configuration. Extra calls, external
// sources and long-term storage must be explicitly enabled by an operator.
type AssistantConfig struct {
	DirectMergeSeconds int    `json:"direct_merge_seconds"`
	GeneralModel       string `json:"general_model"`
	CodeModel          string `json:"code_model"`
	ReasoningModel     string `json:"reasoning_model"`
	VisionModel        string `json:"vision_model"`
	AmbientModel       string `json:"ambient_model"`
	FallbackModel      string `json:"fallback_model"`
	FallbackURL        string `json:"fallback_url"`
	FallbackProtocol   string `json:"fallback_protocol"`
	HistoryTokens      int    `json:"history_tokens"`
	MemberMemory       bool   `json:"member_memory"`
	GroupSummary       bool   `json:"group_summary"`
	WebSearch          bool   `json:"web_search"`
	WebRead            bool   `json:"web_read"`
	EmbeddingModel     string `json:"embedding_model"`
}

func (c Config) validateAssistant() error {
	a := c.Assistant
	if a.DirectMergeSeconds < 0 || a.DirectMergeSeconds > 2 {
		return errors.New("点名消息合并窗口应为 0～2 秒")
	}
	for _, model := range []string{a.GeneralModel, a.CodeModel, a.ReasoningModel, a.VisionModel, a.AmbientModel, a.FallbackModel, a.EmbeddingModel} {
		if len(model) > 200 || strings.IndexFunc(model, unicode.IsSpace) >= 0 || strings.IndexFunc(model, unicode.IsControl) >= 0 || sensitiveAssistantText(model) {
			return errors.New("助手模型名须在 200 字节以内，不能包含空白或敏感信息")
		}
	}
	if a.HistoryTokens != 0 && (a.HistoryTokens < 512 || a.HistoryTokens > 16384) {
		return errors.New("历史上下文预算应为 512～16384 Token，留空使用默认值")
	}
	if a.FallbackProtocol != "" && a.FallbackProtocol != "responses" && a.FallbackProtocol != "chat_completions" {
		return errors.New("备用模型协议不正确")
	}
	if a.FallbackURL != "" && (validateURL(a.FallbackURL) != nil || len(a.FallbackURL) > 2048 || sensitiveAssistantText(a.FallbackURL)) {
		return errors.New("备用地址须为有效的 HTTP(S) 地址，不能含认证信息、参数或片段")
	}
	if a.FallbackURL != "" && (a.FallbackModel == "" || c.FallbackAPIKey == "") {
		return errors.New("填写独立备用地址时需同时配置备用模型和专用密钥")
	}
	if c.FallbackAPIKey != "" && a.FallbackURL == "" {
		return errors.New("独立备用密钥须对应独立备用地址，复用聊天连接时请清除备用密钥")
	}
	return nil
}

func assistantPrompt(messages []Message) string {
	if len(messages) == 0 {
		return ""
	}
	message := messages[len(messages)-1]
	var entry groupHistoryEntry
	if json.Unmarshal([]byte(message.Content), &entry) == nil && entry.Speaker != "" {
		return entry.Text
	}
	return message.Content
}

func assistantRouteModel(c Config, messages []Message) (Config, string) {
	prompt := strings.ToLower(assistantPrompt(messages))
	if len(messages) > 1 && continuesConversation(prompt) && !newConversation(prompt) {
		prompt = strings.ToLower(retrievalQuestion(prompt, messages[:len(messages)-1]))
	}
	a := c.Assistant
	var model, route string
	switch {
	case len(currentChatImages(messages)) > 0:
		model, route = a.VisionModel, "vision"
	case containsWord(prompt, []string{"代码", "编程", "调试", "函数", "报错", "写个脚本", "程序", "python", "golang", "javascript", "typescript", "sql ", "```", "traceback", "stack trace", "debug", "rust ", "vue "}):
		model, route = a.CodeModel, "code"
	case len([]rune(prompt)) > 500 || containsWord(prompt, []string{"推理", "推导", "证明", "分析一下", "详细分析", "深入分析", "对比", "比较一下", "方案设计", "架构", "数学题", "分步骤", "权衡", "规划", "最优解", "群聊总结", "总结一下群"}):
		model, route = a.ReasoningModel, "reasoning"
	default:
		model, route = a.GeneralModel, "general"
	}
	if model != "" {
		c.ChatModel = model
	}
	return c, route
}

func assistantFallback(c Config, code string) (Config, bool) {
	a := c.Assistant
	if a.FallbackModel == "" {
		return c, false
	}
	independent := a.FallbackURL != "" && c.FallbackAPIKey != ""
	switch code {
	case "http_401", "http_403", "auth":
		if !independent || c.APIKey == c.FallbackAPIKey {
			return c, false
		}
	case "http_404", "http_408", "http_425", "http_429", "transport", "timeout", "incomplete_response", "empty_response", "upstream_transient", "upstream_failed", "missing_action":
	default:
		if !strings.HasPrefix(code, "http_5") {
			return c, false
		}
	}
	next := c
	if independent {
		next.BaseURL, next.APIKey = a.FallbackURL, c.FallbackAPIKey
	}
	next.ChatModel = a.FallbackModel
	if a.FallbackProtocol != "" {
		next.ChatProtocol = a.FallbackProtocol
	}
	return next, next.ChatModel != c.ChatModel || next.BaseURL != c.BaseURL || next.APIKey != c.APIKey || next.ChatProtocol != c.ChatProtocol
}

func chatFailureText(code string, admin bool) string {
	switch code {
	case "http_401", "http_403", "auth":
		if admin {
			return "聊天连接鉴权失败，请核对连接状态和分组权限，更新后重新测试。"
		}
		return "AI 聊天连接需要管理员检查。签到、余额、帮助等指令仍可使用。"
	case "http_402", "quota":
		return "AI 聊天额度暂时不足，请联系管理员。固定指令仍可使用。"
	case "http_404":
		return "当前聊天模型或接口不可用，请管理员检查模型名和协议。固定指令仍可使用。"
	case "http_429":
		return "现在提问有点多，稍后再问我吧。固定指令仍可使用。"
	case "output_limit":
		return "这次回答超出了长度限制，可以指定要点或分开问。"
	case "content_filter":
		return "这个请求没能生成可发送的回答，请换个问题或调整内容。"
	case "timeout", "transport":
		return "这次没能及时连上聊天服务，请稍后再试。"
	}
	return "回复生成失败，请稍后重试。"
}
