package qqbot

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
)

// Narrow group overrides to style and participation. A group cannot enable
// a disabled service, change billing, select a different provider or add tools.
func (c Config) forConversation(group string) Config {
	p := c.groupPolicy(group)
	if p.ReplyMode != "" {
		c.Autonomous.ReplyMode = p.ReplyMode
	}
	if p.NamePolicy != "" {
		c.Autonomous.NamePolicy = p.NamePolicy
	}
	if text := strings.TrimSpace(p.Persona); text != "" {
		c.SystemPrompt += "\n本群的角色与语气：" + text
	}
	switch p.ReplyLength {
	case "short":
		c.SystemPrompt += "\n默认一到三句，先给结论。需要详细步骤时再展开。"
		c.Autonomous.MaxChars = min(c.Autonomous.MaxChars, 80)
	case "detailed":
		c.SystemPrompt += "\n需要说明时给出具体步骤和示例。简单问题仍然简短回答。"
	}
	switch p.EmojiStyle {
	case "none":
		c.SystemPrompt += "\n不主动使用表情符号。"
	case "casual":
		c.SystemPrompt += "\n轻松聊天时可以自然地使用少量表情，严肃问题直接说明。"
	}
	switch p.KnowledgeScope {
	case "off":
		c.SiteKnowledge = SiteKnowledgeConfig{}
	case "categories":
		// The general note has no category. A deleted category never broadens scope.
		scoped := SiteKnowledgeConfig{Enabled: c.SiteKnowledge.Enabled}
		for _, entry := range c.SiteKnowledge.Entries {
			if slices.Contains(p.KnowledgeCategories, entry.Category) {
				scoped.Entries = append(scoped.Entries, entry)
			}
		}
		c.SiteKnowledge = scoped
	}
	return c
}

func (p GroupPolicy) validateConversation() error {
	if len([]rune(p.Persona)) > 800 || sensitiveAssistantText(p.Persona) {
		return errors.New("单群人设限 800 字，请勿填写邮箱、凭据或私密链接")
	}
	if !slices.Contains([]string{"", "short", "detailed"}, p.ReplyLength) ||
		!slices.Contains([]string{"", "none", "casual"}, p.EmojiStyle) ||
		!slices.Contains([]string{"", "direct", "any"}, p.NamePolicy) ||
		!slices.Contains([]string{"", "quiet", "assistant", "natural", "active", "always"}, p.ReplyMode) ||
		!slices.Contains([]string{"", "off", "categories"}, p.KnowledgeScope) {
		return errors.New("单群对话策略不正确")
	}
	if len(p.KnowledgeCategories) > maxKnowledgeEntries || (p.KnowledgeScope == "categories" && len(p.KnowledgeCategories) == 0) {
		return errors.New("请至少选择一个本群可用的知识分类")
	}
	seen := map[string]bool{}
	for _, category := range p.KnowledgeCategories {
		if seen[category] || strings.TrimSpace(category) == "" || len([]rune(category)) > 60 || strings.IndexFunc(category, unicode.IsControl) >= 0 {
			return errors.New("本群知识分类重复或格式无效")
		}
		seen[category] = true
	}
	return nil
}

func directNameOnly(a AutonomousConfig) bool {
	return a.NamePolicy == "direct" || a.NamePolicy == "" && replyMode(a) == "assistant"
}

// Keep explicit name calls, but do not treat a passing mention or an
// attribution as a question. Actual QQ mentions are handled independently.
func nameAddressesBot(a AutonomousConfig, text string) bool {
	if !directNameOnly(a) {
		return containsBotName(a, text)
	}
	text = strings.TrimSpace(strings.ToLower(text))
	for _, name := range a.Names {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" || !strings.HasPrefix(text, name) {
			continue
		}
		rest := text[len(name):]
		if rest == "" {
			return true
		}
		question := strings.TrimLeft(rest, " ，,、:：!！?？。\n\t")
		if question == "" {
			return true
		}
		if strings.HasPrefix(question, "刚才说") || strings.HasPrefix(question, "刚刚说") || strings.HasPrefix(question, "说的") ||
			strings.HasPrefix(question, "之前说") || strings.HasPrefix(question, "的") || strings.HasPrefix(question, "又在") {
			continue
		}
		if rest != question || assistantHelpSignal(question) || containsWord(question, []string{"在吗", "你好", "帮我", "帮忙", "请", "讲讲", "能否", "来个", "看看", "解释", "写个", "给我", "翻译", "说说"}) {
			return true
		}
	}
	return false
}

func ambiguousAccountWord(question string) bool {
	switch strings.Join(strings.Fields(normalizeGuideText(question)), "") {
	case "账号", "账户", "邮箱", "绑定码", "网站账号", "qq账号":
		return true
	}
	return false
}

func continuesConversation(question string) bool {
	t := normalizeGuideText(question)
	if len([]rune(t)) > 32 || newConversation(t) {
		return false
	}
	switch t {
	case "为什么", "为什么呢", "这是为什么", "那是为什么", "然后呢", "接下来呢", "还有呢", "怎么用", "如何用", "怎么配置", "怎么设置", "怎么接入", "有例子吗", "能举例吗", "再来一个", "具体点", "能展开吗":
		return true
	}
	if ambiguousAccountWord(t) {
		return true
	}
	// A new standalone "为什么天空是蓝色的" is not a continuation of a
	// programming question. Require a reference rather than a generic word.
	for _, prefix := range []string{"第一个", "第二个", "第三个", "前者", "后者", "上一条", "上一种", "上一个", "这样呢", "还是不行", "仍然不行", "还是报错", "没解决", "换一个", "换一种", "继续", "再详细", "说具体", "那怎么", "试过了", "不太懂", "改成", "照做了", "换成", "刚才", "这个怎么", "再解释", "再说说"} {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	return strings.HasPrefix(t, "那") && strings.HasSuffix(t, "呢")
}

func newConversation(question string) bool {
	text := normalizeGuideText(question)
	for _, prefix := range []string{"换个话题", "换一个话题", "另外一个问题", "换个问题", "另一个问题", "新问题：", "新问题:"} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// A clarification may suppress a canned hint, never construct a command,
// identity or argument from history. Only use the most recent assistant turn.
func contextualAssistantRoute(question string, direct bool, history []Message) assistantRoute {
	if ambiguousAccountWord(question) && len(history) > 0 {
		last := history[len(history)-1]
		if last.Role == "assistant" && containsWord(last.Content, []string{"？", "?", "还是", "选择", "哪一", "哪个", "请问", "请告诉我", "想了解", "想查", "指的", "具体是"}) {
			return assistantRoute{}
		}
	}
	return naturalAssistantRoute(question, direct)
}

func (s *Service) conversationRoute(ctx context.Context, c Config, j Job, question string, direct bool, ref *botMessageReference) assistantRoute {
	if !ambiguousAccountWord(question) {
		return naturalAssistantRoute(question, direct)
	}
	if ref != nil && ref.Shareable {
		return contextualAssistantRoute(question, direct, []Message{{Role: "assistant", Content: ref.Content}})
	}
	if c.HistoryMessages <= 0 || j.MemberID == "" || s.db == nil {
		return naturalAssistantRoute(question, direct)
	}
	c.SiteKnowledge = SiteKnowledgeConfig{}
	return contextualAssistantRoute(question, direct, s.history(ctx, c, j))
}

func conversationMessages(question string, messages []Message, j Job) []Message {
	var meta AutonomousExecution
	if len(j.AutonomousData) > 0 {
		_ = json.Unmarshal(j.AutonomousData, &meta)
	}
	// Keep the most recent topic boundary on subsequent follow-ups too.
	// Iterate in order and keep all system instructions, even on a reset.
	fresh := newConversation(question)
	out := make([]Message, 0, len(messages))
	for _, m := range messages {
		if fresh && (m.Role == "assistant" || m.Role == "user") {
			continue
		}
		if m.Role == "user" {
			var entry groupHistoryEntry
			text := m.Content
			if json.Unmarshal([]byte(m.Content), &entry) == nil && entry.Speaker != "" {
				if slices.Contains(meta.MergedHistoryIDs, entry.ID) {
					continue
				}
				text = entry.Text
			}
			if newConversation(text) {
				out = slices.DeleteFunc(out, func(old Message) bool { return old.Role == "user" || old.Role == "assistant" })
			}
		}
		out = append(out, m)
	}
	return out
}
