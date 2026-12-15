package qqbot

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// ChatPreviewRequest deliberately accepts QQ identities, never a website user
// ID. Membership is checked against the current application's member directory.
type ChatPreviewRequest struct {
	History  []ChatPreviewExchange `json:"history,omitempty"`
	GroupID  string                `json:"group_id"`
	MemberID string                `json:"member_id,omitempty"`
	Question string                `json:"question"`
}

type ChatPreviewExchange struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}
type ChatPreviewResult struct {
	ActualCost       *float64           `json:"actual_cost,omitempty"`
	CanContinue      bool               `json:"can_continue,omitempty"`
	WebSources       []AssistantSource  `json:"web_sources,omitempty"`
	Route            string             `json:"route,omitempty"`
	Private          bool               `json:"private,omitempty"`
	Text             string             `json:"text"`
	Action           string             `json:"action"`
	InputTokens      int64              `json:"input_tokens"`
	OutputTokens     int64              `json:"output_tokens"`
	DurationMS       int64              `json:"duration_ms"`
	KnowledgeSources []KnowledgeSource  `json:"knowledge_sources"`
	Query            *SiteQueryDecision `json:"query,omitempty"`
	ChatExecution    *ChatExecution     `json:"chat_execution,omitempty"`
}

// Bound operator-funded trials per service. Entries exist only while a trial
// runs; concurrent requests fail immediately without another paid request.
var activeChatPreviews sync.Map

func validateChatPreviewRequest(req ChatPreviewRequest) error {
	for _, id := range []string{req.GroupID, req.MemberID} {
		if len(id) > 128 || strings.ContainsFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return errors.New("试问群或成员身份格式不正确")
		}
	}
	if req.GroupID == "" {
		return errors.New("请选择试问的群")
	}
	if strings.TrimSpace(req.Question) == "" || utf8.RuneCountInString(req.Question) > 6000 {
		return errors.New("试问内容长度须为 1～6000 字")
	}
	if len(req.History) > 4 {
		return errors.New("试问上下文最多 4 轮")
	}
	for _, item := range req.History {
		if strings.TrimSpace(item.Question) == "" || strings.TrimSpace(item.Answer) == "" || utf8.RuneCountInString(item.Question) > 1000 || utf8.RuneCountInString(item.Answer) > 1500 || privateCommandText(item.Question) || sensitiveAssistantText(item.Answer) {
			return errors.New("试问上下文含个人信息、指令或过长，请清空后重试")
		}
	}
	if cmd, _ := command(req.Question); cmd != "" && cmd != "帮助" {
		return errors.New("试问仅支持自然语言或“帮助”，不执行签到、抽奖、绑定、转账等指令")
	}
	return nil
}

// PreviewChat exercises the same explicit-chat model routing and read-only site
// query providers as QQ messages, without enqueuing jobs, sending messages,
// reserving member quotas, loading conversations, or executing image actions.
func (s *Service) PreviewChat(ctx context.Context, req ChatPreviewRequest) (ChatPreviewResult, error) {
	out := ChatPreviewResult{KnowledgeSources: []KnowledgeSource{}}
	req.Question = strings.TrimSpace(req.Question)
	if err := validateChatPreviewRequest(req); err != nil {
		return out, err
	}
	if _, active := activeChatPreviews.LoadOrStore(s, struct{}{}); active {
		return out, errors.New("已有试问正在运行，请等待完成后再试")
	}
	defer activeChatPreviews.Delete(s)
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	c, err := s.Config(ctx)
	if err != nil {
		return out, errors.New("读取试问配置失败，请稍后重试")
	}
	return s.previewWithConfig(ctx, c, req, false)
}

func (s *Service) previewWithConfig(ctx context.Context, c Config, req ChatPreviewRequest, lab bool) (ChatPreviewResult, error) {
	started := time.Now()
	out := ChatPreviewResult{KnowledgeSources: []KnowledgeSource{}}
	if !c.Enabled {
		return out, ErrDisabled
	}
	if !c.allows(req.GroupID) {
		return out, errors.New("试问群未在允许名单中")
	}
	if req.MemberID != "" {
		page, memberErr := s.ListMembers(ctx, MemberDirectoryFilter{AppID: c.AppID, GroupID: req.GroupID, MemberID: req.MemberID, Page: 1, PageSize: 1})
		if memberErr != nil {
			return out, errors.New("无法验证试问成员，请重新选择成员后重试")
		}
		if len(page.Items) != 1 || page.AppID != c.AppID || page.Items[0].GroupID != req.GroupID || page.Items[0].MemberID != req.MemberID {
			return out, errors.New("试问成员不在当前机器人的所选群成员目录中")
		}
	}
	c = c.forConversation(req.GroupID)
	j := Job{AppID: c.AppID, GroupID: req.GroupID, MemberID: req.MemberID, CreatedAt: started}
	cmd, arg := command(req.Question, c.CustomCommands...)
	if cmd != "" && cmd != "帮助" {
		return out, errors.New("试问不执行自定义指令")
	}
	if naturalHelpRequest(req.Question) || cmd == "帮助" {
		h, err := s.loadHelpConfig(ctx, c, req.GroupID)
		if err != nil {
			return out, errors.New("读取帮助配置失败，请稍后重试")
		}
		out.Action = "menu"
		out.Text, _ = helpResponse(h, req.GroupID, arg)
		out.DurationMS = time.Since(started).Milliseconds()
		return out, nil
	}
	if action, _ := memoryRequest(req.Question); action != "" || summaryRequest(req.Question) {
		out.Action, out.Text = "preview", "试问不读取群聊历史，不保存或修改个人偏好。"
		out.DurationMS = time.Since(started).Milliseconds()
		return out, nil
	}
	prior, err := previewHistory(req, c)
	if err != nil {
		return out, err
	}
	if lab && len(prior) > c.HistoryMessages {
		prior = prior[len(prior)-c.HistoryMessages:]
	}
	route := contextualAssistantRoute(req.Question, true, prior)
	if route.answer != "" || route.command != "" || route.query != "" {
		err = s.previewAssistantRoute(ctx, c, j, route, &out)
		out.DurationMS = time.Since(started).Milliseconds()
		return out, err
	}
	if c.ChatDisabled || c.groupPolicy(req.GroupID).DisableChat {
		return out, errors.New("当前群已停用 AI 聊天")
	}
	if c.DailyChatLimit <= 0 || c.TotalDailyChatLimit <= 0 || c.groupLimit(req.GroupID, "chat") <= 0 {
		return out, errors.New("聊天额度配置为零，请先检查成员、群及总额度配置")
	}
	if c.BaseURL == "" || c.APIKey == "" || c.ChatModel == "" {
		return out, errors.New("请先保存聊天连接和模型")
	}
	var meter *previewMeter
	if c.AIConnection == "site" && c.SiteAPIKeyID > 0 && c.SiteOwnerID > 0 {
		meter = &previewMeter{base: strings.TrimRight(c.BaseURL, "/")}
		ctx = context.WithValue(ctx, previewMeterKey{}, meter)
	}
	c.ImageEnabled, c.HistoryMessages = false, 0
	var messages []Message
	var retrieval string
	if kind, _ := assistantWebIntent(req.Question); kind == "" {
		messages, out.KnowledgeSources, retrieval = s.assistantContext(ctx, c, j, req.Question, prior)
		messages = withChatCapabilities(messages, c, j)
	}
	e := Event{ID: "admin-preview", GroupID: req.GroupID, Content: req.Question}
	e.Author.MemberID = req.MemberID
	messages = append(messages, groupUserMessage(c, e, Message{Role: "user", Content: req.Question}))
	turn, err := s.assistantTurn(ctx, c, messages, req.Question, true)
	out.WebSources = turn.Sources
	if turn.ChatExecution.WebStatus != "" {
		out.KnowledgeSources = []KnowledgeSource{}
	} else if turn.SiteQuery == nil {
		turn.ChatExecution.KnowledgeHits = len(out.KnowledgeSources)
		turn.ChatExecution.Retrieval = retrieval
	}
	out.InputTokens, out.OutputTokens = turn.InputTokens, turn.OutputTokens
	if turn.ChatExecution.Attempts > 0 || turn.ChatExecution.WebStatus != "" {
		out.ChatExecution = &turn.ChatExecution
	}
	out.DurationMS = time.Since(started).Milliseconds()
	if err != nil {
		return out, errors.New("试问模型调用失败。" + chatFailureText(turn.ChatExecution.LastErrorCode, true))
	}
	out.ActualCost = s.previewCost(ctx, c, meter)
	out.Action, out.Text = "chat", turn.Text
	out.CanContinue = turn.SiteQuery == nil && turn.Suggestion == nil && turn.ChatExecution.WebStatus == "" && !privateCommandText(req.Question, c.CustomCommands...) && !sensitiveAssistantText(turn.Text)
	if turn.ChatExecution.WebStatus != "" {
		out.Action = "web"
	}
	if turn.Suggestion != nil {
		out.Action, out.Route = "confirm", turn.Suggestion.confirm
	}
	if lab && turn.SiteQuery != nil {
		out.Action, out.Route, out.Text, out.CanContinue = "site_query", turn.SiteQuery.Kind, "模型建议查询本站。对比试问不读取个人或业务数据。", false
		out.KnowledgeSources = []KnowledgeSource{}
		return out, nil
	}
	if turn.SiteQuery != nil {
		result, queryErr := s.querySiteInfoDetailed(ctx, c, j, *turn.SiteQuery)
		if queryErr != nil {
			return out, errors.New("试问查询参数不正确，请调整问题后重试")
		}
		out.Action, out.Text, out.Query = "site_query", result.Text, &result.Decision
		out.Private = turn.SiteQuery.private()
		if result.usageCard != nil {
			out.Text = assistantCostAnalysis(result.usageCard)
		}
		// The backend result does not use static knowledge.
		out.KnowledgeSources = []KnowledgeSource{}
	}
	out.DurationMS = time.Since(started).Milliseconds()
	return out, nil
}

// A preview can resolve a read-only intent, but it cannot call the QQ message
// dispatcher. A command that may settle rewards or send mail is only described.
func (s *Service) previewAssistantRoute(ctx context.Context, c Config, j Job, r assistantRoute, out *ChatPreviewResult) error {
	out.Action, out.Text, out.Route = "guide", r.answer, r.command
	if r.confirm != "" {
		out.Action, out.Route = "confirm", r.confirm
	}
	if r.answer != "" {
		return nil
	}
	switch r.command {
	case "我的余额":
		r.query = "account_balance"
	case "今日用量":
		r.query = "today_usage"
	case "抽奖次数":
		r.query = "lottery_chances"
	case "教程":
		out.Text = tutorialText(ctx, s, c, r.arg)
		return nil
	case "报错":
		out.Text = errorGuideText(r.arg)
		return nil
	}
	if r.query != "" {
		q := siteQuery{Kind: r.query, Model: r.model, Page: 1}
		out.Private = q.private()
		out.Route = q.Kind
		result, err := s.querySiteInfoDetailed(ctx, c, j, q)
		if err != nil {
			return errors.New("试问查询参数不正确，请调整问题后重试")
		}
		out.Action, out.Text, out.Query = "site_query", result.Text, &result.Decision
		if result.usageCard != nil {
			out.Text = assistantCostAnalysis(result.usageCard)
		}
		return nil
	}
	out.Action = "preview"
	out.Route = strings.TrimSpace(r.command + " " + r.arg)
	out.Text = "实际群消息将交给「" + out.Route + "」处理。试问仅预览，不执行操作。"
	return nil
}
