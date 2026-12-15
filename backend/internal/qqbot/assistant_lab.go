package qqbot

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Only non-credential fields can be previewed. Connection, billing account,
// provider URLs, backup/embedding credentials and allowed groups stay saved.
type ConversationDraft struct {
	Prompt          *string              `json:"system_prompt,omitempty"`
	ChatModel       *string              `json:"chat_model,omitempty"`
	MaxOutputTokens *int                 `json:"max_output_tokens,omitempty"`
	HistoryMessages *int                 `json:"history_messages,omitempty"`
	Routing         *LabRouting          `json:"routing,omitempty"`
	Knowledge       *SiteKnowledgeConfig `json:"site_knowledge,omitempty"`
	Autonomous      *AutonomousConfig    `json:"autonomous,omitempty"`
	Policy          *GroupPolicy         `json:"policy,omitempty"`
	Commands        *[]CustomCommand     `json:"custom_commands,omitempty"`
}

type LabRouting struct {
	General       string `json:"general_model"`
	Code          string `json:"code_model"`
	Reasoning     string `json:"reasoning_model"`
	Vision        string `json:"vision_model"`
	Ambient       string `json:"ambient_model"`
	HistoryTokens int    `json:"history_tokens"`
}

type LabScenario struct {
	ReviewCase
	History []ChatPreviewExchange `json:"history,omitempty"`
}

type AssistantLabRequest struct {
	ReviewScope
	Cases       []LabScenario      `json:"cases"`
	Draft       *ConversationDraft `json:"draft,omitempty"`
	Versions    map[string]string  `json:"versions,omitempty"`
	ConfirmLive bool               `json:"confirm_live,omitempty"`
}

type LabTrace struct {
	Action       string             `json:"action"`
	Reason       string             `json:"reason,omitempty"`
	Route        string             `json:"route,omitempty"`
	Command      string             `json:"command,omitempty"`
	Model        string             `json:"model,omitempty"`
	Knowledge    []string           `json:"knowledge,omitempty"`
	HistoryTurns int                `json:"history_turns"`
	Match        *bool              `json:"match,omitempty"`
	TextMatch    *bool              `json:"text_match,omitempty"`
	Answer       *ChatPreviewResult `json:"answer,omitempty"`
	Error        string             `json:"error,omitempty"`
}

type LabComparison struct {
	Saved LabTrace  `json:"saved"`
	Draft *LabTrace `json:"draft,omitempty"`
}

func validScenario(scene, expected string) bool {
	return slices.Contains([]string{"direct", "ambient", "image"}, scene) && slices.Contains([]string{"", "chat", "silence", "command", "query", "confirm", "guide", "web", "ambient", "memory", "summary"}, expected)
}

func (d ConversationDraft) apply(c Config, group string) (Config, error) {
	if d.Prompt != nil {
		c.SystemPrompt = *d.Prompt
	}
	if d.ChatModel != nil {
		c.ChatModel = strings.TrimSpace(*d.ChatModel)
	}
	if d.MaxOutputTokens != nil {
		c.MaxOutputTokens = *d.MaxOutputTokens
	}
	if d.HistoryMessages != nil {
		c.HistoryMessages = *d.HistoryMessages
	}
	if d.Routing != nil {
		a := d.Routing
		c.Assistant.GeneralModel, c.Assistant.CodeModel, c.Assistant.ReasoningModel = a.General, a.Code, a.Reasoning
		c.Assistant.VisionModel, c.Assistant.AmbientModel, c.Assistant.HistoryTokens = a.Vision, a.Ambient, a.HistoryTokens
	}
	if d.Knowledge != nil {
		c.SiteKnowledge = *d.Knowledge
	}
	if d.Autonomous != nil {
		c.Autonomous = normalizeAutonomous(c.Autonomous, *d.Autonomous)
	}
	if d.Commands != nil {
		c.CustomCommands = normalizeCustomCommands(*d.Commands)
	}
	if d.Policy != nil {
		if d.Policy.GroupID != group {
			return c, errors.New("单群草稿与试问群不匹配")
		}
		// The group is already authorized against the saved configuration.
		c.GroupPolicies = []GroupPolicy{*d.Policy}
	}
	if sensitiveAssistantText(c.ChatModel) || strings.ContainsAny(c.ChatModel, "\r\n\t") {
		return c, errors.New("试问模型名称无效")
	}
	if err := validateConfig(c); err != nil {
		return c, err
	}
	return c, nil
}

func previewHistory(req ChatPreviewRequest, c Config) ([]Message, error) {
	var prior []Message
	for _, item := range req.History {
		if privateCommandText(item.Question, c.CustomCommands...) {
			return nil, errors.New("试问上下文不能包含指令")
		}
		prior = append(prior, groupHistoryEntry{Speaker: groupSpeaker(c.AppID, req.GroupID, req.MemberID), Text: item.Question}.message("user"), Message{Role: "assistant", Content: item.Answer})
	}
	return prior, nil
}

func labRoute(c Config, group string, item LabScenario) (out LabTrace) {
	c = c.forConversation(group)
	text := strings.TrimSpace(item.Question)
	defer func() {
		if item.Expected != "" {
			ok := item.Expected == out.Action
			out.Match = &ok
		}
	}()
	out.Action = "silence"
	image := item.Scene == "image"
	ambient := item.Scene == "ambient"
	event := Event{Content: text, GroupID: group}
	if cmd, _ := command(text, c.CustomCommands...); cmd != "" {
		if !ambient || unmentionedGroupCommand(event, c.CustomCommands...) {
			out.Action = "command"
			if isBuiltinOrCustomCommand(event, c.CustomCommands) {
				out.Command = cmd
			} else {
				out.Reason = "unknown_command"
			}
		} else {
			out.Reason = "not_addressed"
		}
		return
	}
	if ambient {
		if !c.autonomousGroup(group) {
			out.Reason = "ambient_off"
			return
		}
		if !botNameCall(c.Autonomous, event) {
			t, reason := autonomousPolicyText(c.Autonomous, event, c.CustomCommands...)
			if directNameOnly(c.Autonomous) && containsBotName(c.Autonomous, text) {
				reason = "addressed_elsewhere"
			}
			continuing := len(item.History) > 0 && c.HistoryMessages > 0 && c.Autonomous.FollowupSeconds > 0 && followupText(text)
			if continuing && reason == "low_information" {
				t, reason = text, ""
			}
			if reason != "" {
				out.Reason = reason
				return
			}
			if replyMode(c.Autonomous) == "assistant" && !continuing && !assistantHelpSignal(t) {
				out.Reason = "not_help_request"
				return
			}
			if c.Autonomous.DailyCalls == 0 || c.Autonomous.DailyReplies == 0 || c.Autonomous.HourlyReplies == 0 || c.TotalDailyChatLimit == 0 {
				out.Reason = "quota_off"
				return
			}
			if !autonomousActive(c.Autonomous, time.Now()) {
				out.Reason = "quiet_hours"
				return
			}
			if !continuing && replyMode(c.Autonomous) != "always" && !questionText(t) && replyMode(c.Autonomous) != "assistant" && c.Autonomous.SamplePercent == 0 {
				out.Reason = "not_sampled"
				return
			}
			out.Action, out.Reason, out.Route = "ambient", "candidate", "ambient"
			out.Model = c.Assistant.AmbientModel
			if out.Model == "" {
				out.Model = c.ChatModel
			}
			if continuing {
				out.HistoryTurns = len(item.History)
			}
			out.Knowledge = localKnowledge(c, t)
			return
		}
		text = assistantQuestion(text, c.Autonomous.Names)
	}
	prior, _ := previewHistory(ChatPreviewRequest{GroupID: group, History: item.History}, c)
	prior = conversationMessages(text, prior, Job{})
	if len(prior) > c.HistoryMessages {
		prior = prior[len(prior)-c.HistoryMessages:]
	}
	if !image {
		if naturalHelpRequest(text) {
			out.Action, out.Command = "command", "帮助"
			return
		}
		if act, _ := memoryRequest(text); !ambient && act != "" {
			out.Action = "memory"
			return
		}
		if !ambient && summaryRequest(text) {
			out.Action = "summary"
			return
		}
		r := contextualAssistantRoute(text, !ambient, prior)
		switch {
		case r.confirm != "":
			out.Action = "confirm"
			out.Command = strings.Fields(r.confirm)[0]
			return
		case r.query != "":
			out.Action, out.Route = "query", r.query
			return
		case r.command != "":
			out.Action, out.Command = "command", r.command
			if slices.Contains([]string{"我的余额", "今日用量", "抽奖次数"}, r.command) {
				out.Action = "query"
			}
			return
		case r.answer != "":
			out.Action = "guide"
			return
		}
	}
	if c.groupLimit(group, "chat") <= 0 || c.DailyChatLimit <= 0 || c.TotalDailyChatLimit <= 0 {
		out.Reason = "quota_off"
		return
	}
	if kind, query := assistantWebIntent(text); kind != "" && !image && !ambient {
		out.Action, out.Route, out.Reason = "web", kind, assistantWebCheck(c.Assistant, kind, query)
		if out.Reason == "" {
			out.Model = c.ChatModel
		}
		return
	}
	out.Action = "chat"
	out.HistoryTurns = (len(prior) + 1) / 2
	input := Message{Role: "user", Content: text}
	if image {
		input.Images = []string{"simulated"}
	}
	model, route := assistantRouteModel(c, append(prior, input))
	out.Model, out.Route = redactAssistantText(model.ChatModel), route
	out.Knowledge = localKnowledge(c, retrievalQuestion(text, prior))
	return
}

func localKnowledge(c Config, text string) []string {
	msg, ok := siteKnowledgeMessageForQuestion(c.SiteKnowledge, text)
	if !ok {
		return nil
	}
	return knowledgeTitlesFromPrompt([]Message{msg})
}

var labModules = []string{"chat", "groups", "knowledge", "commands", "autonomous", "connection", "limits"}

func labChanged(before, current Config) bool {
	for _, module := range labModules {
		if sectionVersion(before, module) != sectionVersion(current, module) {
			return true
		}
	}
	return false
}

// The default operation is a local routing test. It never calls
// embeddings, search, a model, a site query or any QQ command handler.
func (s *Service) AssistantLab(ctx context.Context, req AssistantLabRequest) ([]LabComparison, error) {
	if len(req.Cases) == 0 || len(req.Cases) > 60 || req.ConfirmLive && (len(req.Cases) != 1 || req.Cases[0].Scene != "direct") {
		return nil, errors.New("每次可检查 1～60 条题目，真实试问每次只接受一个直接提问")
	}
	c, err := s.Config(ctx)
	if err != nil {
		return nil, err
	}
	if err = req.ReviewScope.check(c); err != nil {
		return nil, err
	}
	for _, module := range labModules {
		if v := req.Versions[module]; v != "" && v != sectionVersion(c, module) {
			return nil, ErrConfigConflict
		}
	}
	versions := []Config{c}
	if req.Draft != nil {
		draft, e := req.Draft.apply(c, req.GroupID)
		if e != nil {
			return nil, e
		}
		versions = append(versions, draft)
	}
	if req.ConfirmLive {
		if !c.Enabled || c.groupLimit(req.GroupID, "chat") <= 0 || c.DailyChatLimit <= 0 || c.TotalDailyChatLimit <= 0 {
			return nil, errors.New("请先启用本群 AI 聊天并配置可用额度")
		}
		if _, active := activeChatPreviews.LoadOrStore(s, struct{}{}); active {
			return nil, errors.New("已有试问正在运行，请等待完成后再试")
		}
		defer activeChatPreviews.Delete(s)
	}
	out := make([]LabComparison, 0, len(req.Cases))
	for _, item := range req.Cases {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		item.Question = strings.TrimSpace(item.Question)
		if item.Question == "" || utf8.RuneCountInString(item.Question) > 6000 || !validScenario(item.Scene, item.Expected) || utf8.RuneCountInString(item.ExpectedText) > 120 || len(item.History) > 4 {
			return nil, errors.New("测试题或预期格式不正确")
		}
		question := ChatPreviewRequest{GroupID: req.GroupID, Question: item.Question, History: item.History}
		check := question
		check.Question = "检查上下文"
		if err = validateChatPreviewRequest(check); err != nil {
			return nil, err
		}
		if req.ConfirmLive {
			for _, turn := range question.History {
				if qualityIdentifiers.MatchString(turn.Question) || qualityIdentifiers.MatchString(turn.Answer) {
					return nil, errors.New("请先移除试问上下文中的个人信息、凭据或链接")
				}
			}
		}
		for _, cfg := range versions {
			if _, err = previewHistory(question, cfg); err != nil {
				return nil, err
			}
		}
		row := LabComparison{}
		for index, cfg := range versions {
			trace := labRoute(cfg, req.GroupID, item)
			if req.ConfirmLive && (trace.Action == "chat" || trace.Action == "web") {
				if sensitiveAssistantText(item.Question) || privateCommandText(item.Question, c.CustomCommands...) || (trace.Action != "web" && qualityIdentifiers.MatchString(item.Question)) {
					return nil, errors.New("对比试问仅接受已脱敏的公开问题")
				}
				if err = validateChatPreviewRequest(question); err != nil {
					return nil, err
				}
				// No member identity, private lookup or group history in the lab.
				if index > 0 {
					fresh, e := s.Config(ctx)
					if e != nil || labChanged(c, fresh) {
						trace.Error = "配置已变化，已停止后续试问"
					} else if row.Saved.Error != "" {
						trace.Error = "当前配置试问失败，已停止对比"
					}
				}
				if trace.Error == "" {
					trial, cancel := context.WithTimeout(ctx, 90*time.Second)
					result, e := s.previewWithConfig(trial, cfg, question, true)
					cancel()
					if e != nil {
						trace.Error = e.Error()
					} else {
						trace.Answer = &result
						if item.ExpectedText != "" {
							match := strings.Contains(result.Text, item.ExpectedText)
							trace.TextMatch = &match
						}
					}
				}
			}
			if index == 0 {
				row.Saved = trace
			} else {
				row.Draft = &trace
			}
		}
		out = append(out, row)
	}
	return out, nil
}
