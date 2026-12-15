package qqbot

import (
	"context"
	"fmt"
	"html"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	helpColumns      = 2
	helpQuickActions = 8 // Keep the keyboard to four rows; all commands appear in the text.
	helpActionPrefix = "qqhelp:v3:"
)

type messageKeyboard struct {
	Content keyboardContent `json:"content"`
}
type keyboardContent struct {
	Rows []keyboardRow `json:"rows"`
}
type keyboardRow struct {
	Buttons []keyboardButton `json:"buttons"`
}
type keyboardButton struct {
	ID         string             `json:"id"`
	RenderData keyboardRenderData `json:"render_data"`
	Action     keyboardAction     `json:"action"`
}
type keyboardRenderData struct {
	Label        string `json:"label"`
	VisitedLabel string `json:"visited_label"`
	Style        int    `json:"style"`
}
type keyboardAction struct {
	Type            int                `json:"type"`
	Permission      keyboardPermission `json:"permission"`
	Data            string             `json:"data"`
	UnsupportedTips string             `json:"unsupport_tips"`
}
type keyboardPermission struct {
	Type int `json:"type"`
}

type helpItem struct {
	action, label, description, command, usage string
	section                                    string
	aliases, examples, related                 []string
	input                                      bool
	private                                    bool // answer is delivered by private message; the group only gets a hint
}

// These settings live outside Config and must be read for each help request so
// saving an activity switch takes effect without restarting the bot.
type helpConfig struct {
	Config
	checkin         CheckinConfig
	lottery         LotteryConfig
	recommendations RecommendationConfig
	rechargeEnabled bool
	petAdopted      bool
}

func (s *Service) loadHelpConfig(ctx context.Context, c Config, group string) (helpConfig, error) {
	h := helpConfig{Config: c, checkin: CheckinConfig{Enabled: c.CheckinReward > 0}}
	if s.db != nil {
		var err error
		if h.checkin, err = loadCheckinConfig(ctx, s.db, c.CheckinReward); err != nil {
			return h, fmt.Errorf("读取帮助签到配置失败: %w", err)
		}
		if h.lottery, err = loadLotteryConfig(ctx, s.db); err != nil {
			return h, fmt.Errorf("读取帮助抽奖配置失败: %w", err)
		}
		if h.recommendations, err = readRecommendationConfig(ctx, s.db); err != nil {
			return h, fmt.Errorf("读取帮助推荐配置失败: %w", err)
		}
	}
	if s.db != nil && c.Enabled && c.allows(group) && !c.groupPolicy(group).DisablePet {
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM qq_bot_group_pets WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND adopted)`, c.AppID, c.Sandbox, group).Scan(&h.petAdopted); err != nil {
			return h, err
		}
	}
	if s.recharge != nil {
		options, err := s.recharge.RechargeOptions(ctx)
		if err != nil {
			return h, fmt.Errorf("读取帮助充值配置失败: %w", err)
		}
		h.rechargeEnabled = options.Enabled && len(options.Methods) > 0
	}
	return h, nil
}

func (c helpConfig) growthEnabled() bool {
	for _, tasks := range [][]GrowthTask{c.checkin.Growth.tasks(), c.checkin.Growth.PeriodicTasks} {
		for _, task := range tasks {
			if !task.retiredLotteryRecharge && task.Enabled && task.reward().enabled() {
				return true
			}
		}
	}
	return false
}

// commandRegistry is the single source of truth for user-facing commands.
// Help, suggestions and the chat capability list read it directly, and custom
// commands cannot reuse any name listed here. Items are ordered by section and
// then by expected usage; the help keyboard takes the first enabled entries.
func commandRegistry() []helpItem {
	return []helpItem{
		// 查询
		{action: "balance", label: "我的余额", description: "账户余额", command: "我的余额", aliases: []string{"余额"}, related: []string{"今日用量", "我的奖励"}, section: "查询"},
		{action: "today_usage", label: "今日用量", description: "今日用量图片（私发）", command: "今日用量", section: "查询"},
		{action: "usage_records", label: "使用记录", description: "本人使用记录图片（私发）", command: "使用记录", usage: "使用记录 [日期/时段] [页码]", examples: []string{"使用记录", "使用记录 昨天", "使用记录 7天 2", "使用记录 2026-12-04"}, related: []string{"今日用量", "绑定"}, section: "查询"},
		{action: "orders", label: "我的订单", description: "最近充值订单", command: "我的订单", aliases: []string{"订单"}, usage: "我的订单 [页码]", section: "查询"},
		{action: "rewards", label: "我的奖励", description: "累计活动奖励图片", command: "我的奖励", section: "查询"},
		{action: "prices", label: "模型价格", description: "查模型价格", command: "价格", usage: "价格 模型名", input: true, examples: []string{"价格 模型名"}, section: "查询"},
		{action: "channels", label: "渠道状态", description: "按运营商查看渠道状态图，可选 OpenAI、Claude、Gemini、Antigravity、Grok", command: "渠道状态", usage: "渠道状态 运营商", input: true, examples: []string{"渠道状态 OpenAI", "渠道状态 Claude"}, section: "查询"},
		{action: "recommendations", label: "模型推荐", description: "按场景挑选模型", command: "推荐", usage: "推荐 [场景] [页码]", input: true, examples: []string{"推荐", "推荐 代码", "推荐 2", "推荐 代码 2"}, related: []string{"价格", "渠道状态"}, section: "查询"},
		// 账户
		{action: "bind", label: "绑定账号", description: "绑定网站账号", command: "绑定", usage: "绑定 邮箱或绑定码", input: true, examples: []string{"绑定 你的网站邮箱", "绑定 网站生成的绑定码"}, related: []string{"我的余额"}, section: "账户"},
		{action: "recharge", label: "充值", description: "生成支付链接（私发）", command: "充值", usage: "充值 金额 [支付方式]", input: true, examples: []string{"充值 50 支付宝"}, related: []string{"我的订单"}, section: "账户"},
		{action: "checkin", label: "每日签到", description: "领取今日奖励", command: "签到", section: "账户"},
		{action: "invite_rewards", label: "邀请奖励", description: "邀请规则", command: "邀请奖励", aliases: []string{"邀请活动"}, section: "账户"},
		{action: "invites", label: "我的邀请", description: "邀请进度", command: "我的邀请", section: "账户"},
		{action: "transfer", label: "余额转账", description: "转账申请，经邮件确认后到账", command: "转账", usage: "转账 金额 邮箱", input: true, examples: []string{"转账 1 收款人邮箱"}, section: "账户"},
		// 活动
		{action: "lottery", label: "抽奖一次", description: "默认 1 次，最多 10 次；次数不足不抽", command: "抽奖", usage: "抽奖 [次数]", examples: []string{"抽奖", "抽奖 5"}, related: []string{"抽奖次数", "抽奖活动"}, section: "活动"},
		{action: "lottery_count", label: "抽奖次数", description: "剩余抽奖次数", command: "抽奖次数", aliases: []string{"我的抽奖"}, related: []string{"抽奖活动"}, section: "活动"},
		{action: "lottery_info", label: "抽奖活动", description: "查看奖池与中奖概率图", command: "抽奖活动", usage: "抽奖活动 [页码]", section: "活动"},
		{action: "growth", label: "成长任务", description: "查看任务进度与奖励图", command: "成长任务", usage: "成长任务 [页码]", examples: []string{"成长任务", "成长任务 2"}, section: "活动"},
		{action: "rankings", label: "今日排行榜", description: "查看今日 Token 与消费双榜", command: "今日排行榜", aliases: []string{"今日排行版"}, section: "活动"},
		// 工具
		{action: "group_pet", label: "群宠", description: "查看本群宠物、喂食、训练和换装", command: "群宠", usage: "群宠 [操作]", examples: []string{"群宠", "群宠 喂食", "群宠 换装 蓝色外套"}, section: "工具"},
		{action: "image", label: "生成图片", description: "生成图片，支持 GIF", command: "生图", usage: "生图 图片描述", input: true, examples: []string{"生图 一只穿宇航服的小猫", "生图 --gif 奔跑的小猫"}, section: "工具"},
		// 帮助
		{action: "tutorial", label: "使用教程", description: "绑定、接入、充值分步说明", command: "教程", usage: "教程 [主题]", input: true, examples: []string{"教程", "教程 接入"}, section: "帮助"},
		{action: "error_guide", label: "报错诊断", description: "常见接口报错排查", command: "报错", usage: "报错 [状态码或报错内容]", input: true, examples: []string{"报错 401", "报错 模型不存在"}, related: []string{"渠道状态", "推荐"}, section: "帮助"},
	}
}

func helpItems(c Config) []helpItem {
	items := commandRegistry()
	for _, custom := range c.CustomCommands {
		if custom.Enabled && !isBuiltinCommand(strings.TrimPrefix(custom.Command, "/")) && !isRetiredCommand(strings.TrimPrefix(custom.Command, "/")) {
			items = append(items, helpItem{action: "custom:" + custom.Command, label: strings.TrimPrefix(custom.Command, "/"), description: "自定义回复", command: strings.TrimPrefix(custom.Command, "/"), section: "自定义指令"})
		}
	}
	return items
}

func helpButtonID(action string) string { return "help_" + codeHash(action)[:16] }

func helpCommandButton(label, action, command string) keyboardButton {
	label = limitText(label, 9)
	return keyboardButton{
		ID:         helpButtonID(action),
		RenderData: keyboardRenderData{Label: label, VisitedLabel: label, Style: 1},
		// Group callbacks always show QQ's result toast. Command buttons avoid
		// that callback; group clients require the user to send the filled command.
		Action: keyboardAction{Type: 2, Permission: keyboardPermission{Type: 2}, Data: command, UnsupportedTips: "请升级 QQ，或手动发送对应指令"},
	}
}

// Only explicitly listed, parameter-free actions can execute from a callback.
// Resolve custom commands by name, so an old card cannot run a different item
// after the administrator reorders or disables commands.
func helpActionCommand(c Config, action string) (string, bool) {
	for _, item := range helpItems(c) {
		if !item.input && item.action == action {
			return item.command, true
		}
	}
	return "", false
}

func helpDisabledReason(c helpConfig, group string, item helpItem) string {
	switch item.action {
	case "checkin", "lottery", "lottery_count", "lottery_info", "growth", "invite_rewards", "invites":
		if c.groupPolicy(group).DisableActivities {
			return "本群活动奖励已停用"
		}
	}
	switch item.action {
	case "group_pet":
		if !c.petAdopted {
			return "本群尚未领养群宠"
		}
	case "image":
		if !c.ImageEnabled || c.groupPolicy(group).DisableImages {
			return "生图已停用"
		}
		if c.DailyImageLimit == 0 || c.TotalDailyImageLimit == 0 || c.groupLimit(group, "image") == 0 {
			return "生图额度为零"
		}
	case "transfer":
		if !c.TransferEnabled {
			return "转账已停用"
		}
	case "checkin":
		if !c.checkin.Enabled {
			return "签到活动未开启"
		}
	case "invite_rewards", "invites":
		if !c.InviteEnabled || !c.inviteHasReward() || c.InviteDailyLimit <= 0 {
			return "邀请奖励未开启"
		}
	case "lottery", "lottery_count", "lottery_info":
		if !c.lottery.Enabled {
			return "抽奖活动未开启"
		}
	case "growth":
		if !c.growthEnabled() {
			return "成长任务未开启"
		}
	case "recommendations":
		if !c.recommendations.Enabled || len(enabledRecommendations(c.recommendations)) == 0 {
			return "模型推荐未开启"
		}
	case "recharge":
		if !c.rechargeEnabled {
			return "充值暂未开通"
		}
	}
	return ""
}

// Only enabled commands are advertised, with no empty section headings.
func helpText(c helpConfig, group string) string {
	sections := []replySection{}
	for _, item := range helpItems(c.Config) {
		if helpDisabledReason(c, group, item) != "" {
			continue
		}
		usage := item.command
		if item.usage != "" {
			usage = item.usage
		}
		if strings.HasPrefix(item.action, "custom:") {
			usage = replyPlainLabel(usage)
		}
		if len(sections) == 0 || sections[len(sections)-1].Title != item.section {
			sections = append(sections, replySection{Title: item.section})
		}
		last := &sections[len(sections)-1]
		last.Lines = append(last.Lines, renderItem(usage, item.description))
	}
	footer := "发送「帮助 指令名」查看用法。"
	if !c.ChatDisabled && !c.groupPolicy(group).DisableChat && c.DailyChatLimit > 0 && c.TotalDailyChatLimit > 0 && c.groupLimit(group, "chat") > 0 {
		footer += "聊天请 @机器人 + 问题。可以直接问日常问题、写代码、翻译，或问「我今天用了多少？」"
		var examples []string
		if c.HistoryMessages > 0 {
			if c.Assistant.MemberMemory {
				examples = append(examples, "记住我用 Mac", "我的偏好", "忘记我")
			}
			if c.Assistant.GroupSummary {
				examples = append(examples, "群聊总结")
			}
		}
		if c.Assistant.WebSearch {
			examples = append(examples, "联网搜索 Go 官方文档")
		}
		if c.Assistant.WebRead {
			examples = append(examples, "总结这个链接 + 网址")
		}
		if len(examples) > 0 {
			footer += "\n还可以 @我 说「" + strings.Join(examples, "」「") + "」。"
		}
	}
	sections = append(sections, replySection{Lines: []string{footer}})
	return renderReply("指令", sections...)
}

func findHelpItem(c Config, name string) (helpItem, bool) {
	name = strings.TrimPrefix(strings.TrimSpace(name), "/")
	for _, item := range helpItems(c) {
		if item.command == name || slices.Contains(item.aliases, name) {
			return item, true
		}
	}
	return helpItem{}, false
}

func helpDetail(c helpConfig, group string, item helpItem) string {
	usage := item.command
	if item.usage != "" {
		usage = item.usage
	}
	if strings.HasPrefix(item.action, "custom:") {
		usage = replyPlainLabel(usage)
	}
	text := "**" + replyPlainLabel(item.label) + "**\n" + item.description + "\n\n▍用法\n　" + usage
	if len(item.examples) > 0 {
		text += "\n\n▍示例\n　" + strings.Join(item.examples, "\n　")
	}
	if len(item.aliases) > 0 {
		text += "\n\n也可以发送「" + strings.Join(item.aliases, "」「") + "」。"
	}
	text += "\n\n" + chatCommandStatus(c.Config, Job{GroupID: group}, item.action)
	return text
}

func helpResponse(c helpConfig, group, arg string) (string, *messageKeyboard) {
	arg = strings.TrimSpace(arg)
	if arg != "" && arg != "全部" {
		item, ok := findHelpItem(c.Config, arg)
		if !ok {
			return "用法：帮助 [指令名或全部]", nil
		}
		if helpDisabledReason(c, group, item) != "" {
			return "该功能未开启，请发送 帮助 查看当前可用指令。", helpKeyboard([]keyboardButton{helpCommandButton("全部帮助", "help", "帮助")})
		}
		command := item.command
		if item.input {
			command += " "
		}
		buttons := []keyboardButton{helpCommandButton(item.label, item.action, command)}
		for _, related := range item.related {
			relatedItem, ok := findHelpItem(c.Config, related)
			if !ok || helpDisabledReason(c, group, relatedItem) != "" {
				continue
			}
			buttons = append(buttons, helpCommandButton(related, "help:"+related, "帮助 "+related))
		}
		buttons = append(buttons, helpCommandButton("全部帮助", "help", "帮助"))
		return helpDetail(c, group, item), helpKeyboard(buttons)
	}
	buttons := []keyboardButton{}
	for _, item := range helpItems(c.Config) {
		if helpDisabledReason(c, group, item) != "" {
			continue
		}
		if len(buttons) == helpQuickActions {
			break
		}
		buttons = append(buttons, helpCommandButton(item.label, item.action, item.command))
	}
	return helpText(c, group), helpKeyboard(buttons)
}

func helpKeyboard(buttons []keyboardButton) *messageKeyboard {
	keyboard := &messageKeyboard{}
	for i, button := range buttons {
		if i%helpColumns == 0 {
			keyboard.Content.Rows = append(keyboard.Content.Rows, keyboardRow{})
		}
		row := &keyboard.Content.Rows[len(keyboard.Content.Rows)-1]
		row.Buttons = append(row.Buttons, button)
	}
	return keyboard
}

func (s *Service) sendHelp(ctx context.Context, c Config, j Job, arg string) error {
	h, err := s.loadHelpConfig(ctx, c, j.GroupID)
	if err != nil {
		return err
	}
	text, keyboard := helpResponse(h, j.GroupID, arg)
	budget := 1800
	if (j.EventType == groupMessageCreate || j.EventType == interactionCreate) && j.MemberID != "" && !j.SuppressMention {
		budget -= utf8.RuneCountInString(`<qqbot-at-user id="` + html.EscapeString(j.MemberID) + `" />` + "\n")
	}
	chunks := []string{text}
	if utf8.RuneCountInString(text) > budget {
		chunks = splitReply(text, 5)
	}
	for i, chunk := range chunks {
		var buttons *messageKeyboard
		if i == len(chunks)-1 {
			buttons = keyboard
		}
		if err := s.sendFormattedWithKeyboard(ctx, c, j, chunk, nil, i+1, buttons); err != nil {
			return err
		}
	}
	return nil
}

// Suggestions only open help. Original arguments are never copied into a button.
func (s *Service) sendUnknownCommand(ctx context.Context, c Config, j Job, cmd string) error {
	buttons := []keyboardButton{}
	if !isRetiredCommand(cmd) {
		h, err := s.loadHelpConfig(ctx, c, j.GroupID)
		if err != nil {
			return err
		}
		for _, item := range helpItems(c) {
			if helpDisabledReason(h, j.GroupID, item) == "" && similarHelpCommand(cmd, item.command) {
				buttons = append(buttons, helpCommandButton(item.command, "help:"+item.command, "帮助 "+item.command))
				if len(buttons) == 3 {
					break
				}
			}
		}
	}
	if len(buttons) == 0 {
		return s.send(ctx, c, j, "未知指令，请发送 帮助。", nil, 1)
	}
	return s.sendFormattedWithKeyboard(ctx, c, j, "未找到这条指令。可以点击下方按钮查看相近指令的用法。", nil, 1, helpKeyboard(buttons))
}

// Match one insertion, deletion or substitution in short command names.
func similarHelpCommand(input, command string) bool {
	a, b := []rune(input), []rune(command)
	if len(a) < 2 || len(a) > 32 || len(a)-len(b) > 1 || len(b)-len(a) > 1 {
		return false
	}
	i, j, edits := 0, 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			i++
			j++
			continue
		}
		edits++
		if edits > 1 {
			return false
		}
		if len(a) >= len(b) {
			i++
		}
		if len(b) >= len(a) {
			j++
		}
	}
	return edits+len(a)-i+len(b)-j == 1
}
