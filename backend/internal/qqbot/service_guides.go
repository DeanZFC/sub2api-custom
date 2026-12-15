package qqbot

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Tutorials are deterministic onboarding text, not model output. They never
// contain credentials and never echo user input, so they are safe to post in
// the group. The site address is only used for navigation hints.
type tutorialTopic struct {
	id      string
	title   string
	keyword string
	aliases []string
}

var tutorialTopics = []tutorialTopic{
	{id: "bind", title: "绑定账号", keyword: "绑定", aliases: []string{"绑定", "账号", "账户", "邮箱"}},
	{id: "access", title: "接入调用", keyword: "接入", aliases: []string{"接入", "调用", "api", "key", "密钥", "获取密钥"}},
	{id: "recharge", title: "充值", keyword: "充值", aliases: []string{"充值", "支付", "付款"}},
	{id: "activity", title: "活动玩法", keyword: "活动", aliases: []string{"活动", "签到", "抽奖", "邀请", "成长"}},
	{id: "faq", title: "常见问题", keyword: "常见问题", aliases: []string{"常见问题", "问题", "私发", "私聊", "faq"}},
}

func (s *Service) siteBaseURL(ctx context.Context) string {
	if s.bindingEmail == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(s.bindingEmail.FrontendURL(ctx)), "/")
}

func tutorialIndexText() string {
	lines := make([]string, 0, len(tutorialTopics))
	for _, topic := range tutorialTopics {
		lines = append(lines, renderItem(topic.title, "教程 "+topic.keyword))
	}
	return renderReply("教程",
		replySection{Title: "新手入门", Lines: lines},
		replySection{Lines: []string{"发送「教程 主题」查看步骤，例如「教程 接入」。"}},
		replySection{Lines: []string{"个人余额、订单、用量只私发；群里只提示已私发。"}},
	)
}

func tutorialTopicByName(name string) (tutorialTopic, bool) {
	name = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "/")))
	if name == "" {
		return tutorialTopic{}, false
	}
	for _, topic := range tutorialTopics {
		if topic.id == name || strings.EqualFold(topic.title, name) {
			return topic, true
		}
		for _, alias := range topic.aliases {
			if strings.EqualFold(alias, name) {
				return topic, true
			}
		}
	}
	return tutorialTopic{}, false
}

func tutorialText(ctx context.Context, s *Service, c Config, arg string) string {
	if strings.TrimSpace(arg) == "" {
		return tutorialIndexText()
	}
	topic, ok := tutorialTopicByName(arg)
	if !ok {
		return tutorialIndexText() + "\n\n未找到该教程主题，已列出全部主题。"
	}
	site := s.siteBaseURL(ctx)
	switch topic.id {
	case "bind":
		return renderReply("教程 · 绑定账号",
			replySection{Title: "任选一种方式", Lines: strings.Split(bindingSteps, "\n")},
			replySection{Title: "说明", Lines: []string{
				"绑定后余额、订单、用量等只私发给你。",
				"一个 QQ 只能绑定一个账号，一个账号也只能绑定一个 QQ。",
				"收不到邮件请检查垃圾箱；邮箱已绑定其他 QQ 时请联系管理员。",
			}},
		)
	case "access":
		steps := []string{}
		if site != "" {
			steps = append(steps, "1. 登录 "+site+"，在控制台创建 API 密钥")
		} else {
			steps = append(steps, "1. 登录站点控制台，创建 API 密钥")
		}
		base := "站点地址/v1"
		if site != "" {
			base = site + "/v1"
		}
		steps = append(steps,
			"2. 接口地址使用站点的 OpenAI 兼容地址（通常为 "+base+"）",
			"3. 请求头携带 Authorization: Bearer 你的密钥",
			"4. 模型名以站点模型列表为准，可发送「价格 模型名」核对",
		)
		return renderReply("教程 · 接入调用",
			replySection{Title: "步骤", Lines: steps},
			replySection{Title: "示例", Lines: []string{
				"POST " + base + "/chat/completions",
				`{"model":"模型名","messages":[{"role":"user","content":"你好"}]}`,
			}},
			replySection{Title: "注意", Lines: []string{
				"密钥只放在自己的客户端，不要发到群里或截图。",
				"接入地址与参数以站点文档为准；报错请发送「报错 报错内容」自查。",
			}},
		)
	case "recharge":
		return renderReply("教程 · 充值",
			replySection{Title: "步骤", Lines: []string{
				"1. 先完成账号绑定，再发送「充值」查看可用方式及币种",
				"2. 发送「充值 金额 支付方式」，例如「充值 50 支付宝」；USDT 按列表选择网络",
				"3. 打开私发的付款链接，核对金额后支付，无需登录网站",
				"4. 发送「我的订单」查看到账状态",
			}},
			replySection{Title: "说明", Lines: []string{
				"充值固定到账至当前 QQ 绑定的网站账号。",
				"USDT 指令金额按人民币计算，付款页会显示实际需转的 USDT 数量与网络。",
				"支付链接有时效，过期后重新发送充值指令。",
				"订单、余额、支付信息只私发；群里只提示已私发。",
				"不要转发付款链接，也不要在群里发送订单号、支付截图或密钥。",
			}},
		)
	case "activity":
		lines := []string{
			renderItem("签到", "每日一次，奖励进入网站余额"),
			renderItem("成长任务", "查看任务、进度与奖励"),
			renderItem("抽奖", "抽奖、抽奖次数、抽奖活动"),
			renderItem("邀请", "邀请奖励、我的邀请"),
			renderItem("排行榜", "今日排行榜"),
		}
		if c.ImageEnabled {
			lines = append(lines, renderItem("生图", "生图 图片描述"))
		}
		return renderReply("教程 · 活动玩法",
			replySection{Title: "可参与", Lines: lines},
			replySection{Title: "说明", Lines: []string{
				"需先绑定网站账号；活动开关与规则以机器人当前显示为准。",
				"奖励查询：「我的奖励」；抽奖规则：「抽奖活动」。",
			}},
		)
	case "faq":
		lines := []string{
			renderItem("收不到私发", "先加机器人为好友，或在 QQ 隐私设置中允许接收私聊"),
			renderItem("提示未绑定", "发送「绑定 你的网站邮箱」，按邮件提示确认"),
			renderItem("额度不足", "发送「我的余额」「今日用量」查看；额度由管理员配置"),
			renderItem("接口报错", "发送「报错 状态码或报错内容」，按步骤排查"),
			renderItem("其他问题", "发送「帮助」查看全部指令；仍无法解决请联系群管理员"),
		}
		if c.TransferEnabled {
			lines = append(lines, renderItem("余额转账", "转账 金额 邮箱；需独立邮件确认"))
		}
		return renderReply("教程 · 常见问题",
			replySection{Lines: lines},
			replySection{Title: "隐私", Lines: []string{
				"不要在群里发送密钥、订单号或支付截图。",
			}},
		)
	}
	return tutorialIndexText()
}

func (s *Service) sendTutorial(ctx context.Context, c Config, j Job, arg string) error {
	if utf8.RuneCountInString(arg) > 200 {
		arg = ""
	}
	return s.send(ctx, c, j, tutorialText(ctx, s, c, arg), nil, 1)
}

type errorGuide struct {
	code     string
	title    string
	codes    []string
	keywords []string
	cause    string
	steps    []string
}

// Order Matters: a specific cause (insufficient_quota) must win over a shared
// status code (429 rate limit), and context overflow over generic 400 parsing.
var errorGuides = []errorGuide{
	{
		code: "401", title: "密钥无效或未正确携带",
		codes:    []string{"401"},
		keywords: []string{"invalid_api_key", "incorrect api key", "unauthorized", "authentication", "invalid token", "api key is invalid", "密钥无效", "令牌无效", "key无效", "key 无效"},
		cause:    "密钥错误、已被删除或重置，或请求没有携带 Authorization 请求头。",
		steps: []string{
			"到站点控制台重新复制或创建 API 密钥。",
			"确认请求头为 Authorization: Bearer 你的密钥，前面没有多余字符。",
			"确认密钥、引号、换行没有被完整复制或截断。",
			"确认请求发往本站地址，而不是其他服务商。",
		},
	},
	{
		code: "402", title: "余额或额度不足",
		codes:    []string{"402"},
		keywords: []string{"insufficient_quota", "insufficient balance", "insufficient credit", "insufficient_credits", "out of credit", "quota exceeded", "余额不足", "额度不足", "额度已用完", "欠费", "没有额度"},
		cause:    "账户余额不足，或当前密钥的额度已用完。",
		steps: []string{
			"发送「我的余额」确认剩余余额。",
			"发送「充值 金额 支付方式」获取充值链接。",
			"到账后重新发送请求；仍未恢复请发送「报错」并提供状态码。",
		},
	},
	{
		code: "403", title: "无权限、分组不支持或无可用渠道",
		codes:    []string{"403"},
		keywords: []string{"forbidden", "permission denied", "not allowed", "no available channel", "no available channels", "无可用渠道", "无权使用", "无权限", "分组不支持", "model_not_allowed", "access denied"},
		cause:    "密钥所属分组未开通该模型，或该模型当前没有可用渠道。",
		steps: []string{
			"发送「价格 模型名」核对模型名称与分组信息。",
			"换用同分组内的其他模型测试。",
			"发送「渠道状态 运营商」查看分组近期可用性。",
			"持续提示无可用渠道时，把模型名和请求时间发给管理员。",
		},
	},
	{
		code: "404", title: "模型名不存在或接口路径错误",
		codes:    []string{"404"},
		keywords: []string{"model_not_found", "model not found", "does not exist", "no such model", "unknown model", "模型不存在", "不存在的模型", "模型未找到"},
		cause:    "模型名称不完整或拼写错误，或请求路径不是站点支持的接口。",
		steps: []string{
			"发送「价格 模型名」核对完整模型名（注意版本后缀与大小写）。",
			"到站点模型列表复制准确名称后重试。",
			"确认接口路径为 /v1/chat/completions 或站点文档给出的路径。",
		},
	},
	{
		code: "400", title: "上下文超长或请求参数错误",
		codes:    []string{"400", "413", "422"},
		keywords: []string{"context_length_exceeded", "context length", "maximum context", "too many tokens", "token limit", "max_tokens", "上下文超长", "上下文过长", "超出上下文", "token 超限", "token超限"},
		cause:    "本次请求的上下文或输出长度超过模型限制。",
		steps: []string{
			"减少历史消息、附件或粘贴的长文本。",
			"降低 max_tokens，或换用上下文更长的模型。",
			"把长任务拆成多轮请求。",
		},
	},
	{
		code: "429", title: "请求过于频繁或触发限流",
		codes:    []string{"429"},
		keywords: []string{"rate_limit", "rate limit", "too many requests", "requests per minute", "rpm", "tpm", "请求过于频繁", "请求太频繁", "限流", "并发过高"},
		cause:    "短时间请求过多，超过账号或分组的频率限制。",
		steps: []string{
			"降低并发和发送频率，稍等后重试。",
			"使用指数退避重试，避免连续立即重发。",
			"避免同一密钥在多个客户端同时高频调用。",
			"持续触发时联系管理员确认分组限速。",
		},
	},
	{
		code: "5xx", title: "上游服务异常",
		codes:    []string{"500", "502", "503", "504"},
		keywords: []string{"internal server error", "bad gateway", "service unavailable", "gateway timeout", "upstream", "overloaded", "server error", "上游异常", "渠道异常", "服务不可用"},
		cause:    "模型上游或中转服务短时异常，通常与本地请求内容无关。",
		steps: []string{
			"等待几十秒后重试，或换用其他模型。",
			"发送「渠道状态 运营商」查看分组近期表现。",
			"持续出现时，把状态码、模型名、请求时间和 request id 发给管理员（不要带密钥）。",
		},
	},
	{
		code: "网络", title: "连接、超时或证书错误",
		codes:    []string{"408"},
		keywords: []string{"timeout", "timed out", "deadline exceeded", "connection refused", "connection reset", "no such host", "dns", "x509", "certificate", "tls", "socket", "unexpected eof", "连接失败", "连接超时", "连不上", "网络错误", "请求超时", "证书"},
		cause:    "本地网络、代理、DNS、证书或接口地址配置有问题，也可能是流式连接中断。",
		steps: []string{
			"确认接口地址完整、可访问，且没有多余路径或空格。",
			"切换或关闭代理后重试，检查 DNS 与系统时间。",
			"先用非流式请求验证；流式中断可重试或临时关闭流式。",
			"换网络（如手机热点）测试，排除本地网络问题。",
		},
	},
	{
		code: "审核", title: "内容审核未通过",
		keywords: []string{"content_filter", "content policy", "safety", "moderation", "内容审核", "敏感内容", "安全策略"},
		cause:    "请求或生成内容触发了模型或上游的安全审核。",
		steps: []string{
			"调整提示词或被引用的内容后重试。",
			"换用其他模型验证是否为单一上游策略。",
			"确认不是账号风控；持续误判请联系管理员。",
		},
	},
	{
		code: "400", title: "请求格式或参数不正确",
		keywords: []string{"invalid_request_error", "invalid request", "bad request", "missing required", "invalid parameter", "invalid json", "json parse", "请求参数", "参数错误", "请求体"},
		cause:    "请求体不是合法 JSON，或字段名、字段类型不符合接口要求。",
		steps: []string{
			"确认请求体是合法 JSON，字段名与文档一致。",
			"确认 messages 为数组，role 与 content 字段完整。",
			"用最小请求测试，再逐步加回参数。",
		},
	},
}

var errorStatusPattern = regexp.MustCompile(`(?:^|[^0-9])((?:400|401|402|403|404|408|409|413|422|429|500|502|503|504))(?:[^0-9]|$)`)

func errorStatusCodes(text string) map[string]bool {
	codes := map[string]bool{}
	for _, match := range errorStatusPattern.FindAllStringSubmatch(text, -1) {
		codes[match[1]] = true
	}
	return codes
}

// The input may contain a pasted key or private prompt. Match against it but
// never include any part of it in the reply.
func errorGuideFor(input string) (errorGuide, bool) {
	text := strings.ToLower(strings.TrimSpace(input))
	if utf8.RuneCountInString(text) > 4000 {
		text = string([]rune(text)[:4000])
	}
	if text == "" {
		return errorGuide{}, false
	}
	codes := errorStatusCodes(text)
	best, bestScore := -1, 0
	for i := range errorGuides {
		guide := &errorGuides[i]
		score := 0
		for _, keyword := range guide.keywords {
			if strings.Contains(text, keyword) {
				// Longer identifiers are stronger evidence than short words.
				score += 3 + utf8.RuneCountInString(keyword)/8
			}
		}
		for _, code := range guide.codes {
			if codes[code] {
				score++
			}
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return errorGuide{}, false
	}
	return errorGuides[best], true
}

func errorGuideIndexText() string {
	return renderReply("报错诊断",
		replySection{Title: "常见状态码", Lines: []string{
			renderItem("401", "密钥无效或未携带"),
			renderItem("402", "余额或额度不足"),
			renderItem("403", "无权限、分组不支持或无可用渠道"),
			renderItem("404", "模型名不存在或路径错误"),
			renderItem("400", "参数错误或上下文超长"),
			renderItem("429", "请求过于频繁或触发限流"),
			renderItem("5xx", "上游异常或超时"),
		}},
		replySection{Title: "怎么用", Lines: []string{
			"发送「报错 401」，或直接粘贴报错内容。",
			"诊断只做只读排查，不会复述你粘贴的内容。",
		}},
	)
}

func errorGuideText(input string) string {
	if strings.TrimSpace(input) == "" {
		return errorGuideIndexText()
	}
	guide, ok := errorGuideFor(input)
	if !ok {
		return renderReply("报错诊断",
			replySection{Title: "未识别具体错误", Lines: []string{
				"请先确认状态码、模型名和请求地址。",
				"可发送「报错 401」「报错 429」查看常见原因。",
				"仍无法解决时，把状态码、模型名、请求时间和完整报错（去掉密钥）发给管理员。",
			}},
			replySection{Title: "提示", Lines: []string{
				"诊断不会复述你粘贴的内容，避免密钥泄漏。",
			}},
		)
	}
	steps := make([]string, len(guide.steps))
	for i, step := range guide.steps {
		steps[i] = strconv.Itoa(i+1) + ". " + step
	}
	return renderReply("报错诊断",
		replySection{Title: "识别结果", Lines: []string{"**" + guide.code + "**　" + guide.title}},
		replySection{Title: "可能原因", Lines: []string{guide.cause}},
		replySection{Title: "处理步骤", Lines: steps},
		replySection{Title: "提示", Lines: []string{
			"诊断不会复述你粘贴的内容，避免密钥泄漏。",
			"仍未解决：把状态码、模型名、请求时间和完整报错（去掉密钥）发给管理员。",
		}},
	)
}

func (s *Service) sendErrorGuide(ctx context.Context, c Config, j Job, arg string) error {
	return s.send(ctx, c, j, errorGuideText(arg), nil, 1)
}

var naturalTutorialPhrases = map[string]string{
	"怎么绑定": "绑定", "如何绑定": "绑定", "怎么绑定账号": "绑定", "如何绑定账号": "绑定", "绑定教程": "绑定",
	"怎么接入": "接入", "如何接入": "接入", "怎么调用": "接入", "如何调用": "接入",
	"api怎么使用": "接入", "如何使用api": "接入", "怎么用api": "接入", "如何用api": "接入",
	"怎么获取key": "接入", "如何获取key": "接入", "怎么获取密钥": "接入", "如何获取密钥": "接入",
	"怎么获取api密钥": "接入", "如何获取api密钥": "接入", "key怎么用": "接入", "api怎么用": "接入",
	"怎么充值": "充值", "如何充值": "充值", "充值教程": "充值",
	"有哪些活动": "活动", "活动怎么玩": "活动", "怎么签到": "活动", "怎么抽奖": "活动",
	"怎么邀请": "活动", "邀请怎么用": "活动",
	"常见问题": "常见问题", "为什么收不到私聊": "常见问题", "怎么接收私发": "常见问题",
}

func normalizeGuideText(text string) string {
	text = strings.TrimSpace(mentionPrefix.ReplaceAllString(strings.TrimSpace(text), ""))
	text = strings.TrimSpace(strings.TrimPrefix(text, "/"))
	text = strings.ToLower(text)
	return strings.TrimRightFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("。.!！?？～~，,", r)
	})
}

func naturalTutorialRequest(text string) (string, bool) {
	normalized := normalizeGuideText(text)
	if bindingQuestion.MatchString(strings.Join(strings.Fields(normalized), "")) {
		return "绑定", true
	}
	topic, ok := naturalTutorialPhrases[normalized]
	return topic, ok
}

var recommendationTopicWords = []struct {
	topic string
	words []string
}{
	{"代码", []string{"代码", "编程", "开发", "写代码", "程序"}},
	{"写作", []string{"写作", "翻译", "长文", "文档", "总结", "文案"}},
	{"图片", []string{"图片", "画图", "生图", "图像", "视觉"}},
	{"便宜", []string{"便宜", "省钱", "性价比", "低价", "实惠"}},
	{"速度", []string{"速度", "低延迟", "响应快", "最快"}},
	{"日常", []string{"日常", "聊天", "对话", "通用"}},
}

func recommendationTopicFromText(text string) string {
	text = strings.ToLower(text)
	for _, entry := range recommendationTopicWords {
		for _, word := range entry.words {
			if strings.Contains(text, word) {
				return entry.topic
			}
		}
	}
	return ""
}

func naturalRecommendationRequest(text string) (string, bool) {
	normalized := normalizeGuideText(text)
	if normalized == "" {
		return "", false
	}
	direct := map[string]bool{
		"推荐模型": true, "模型推荐": true, "推荐个模型": true, "推荐一个模型": true,
		"用什么模型": true, "哪个模型好": true, "哪个模型好用": true,
		"模型怎么选": true, "怎么选模型": true, "便宜模型": true, "哪个模型便宜": true,
		"有没有便宜的模型": true, "推荐模型列表": true,
	}
	if direct[normalized] {
		return recommendationTopicFromText(normalized), true
	}
	for _, suffix := range []string{"用什么模型", "该用什么模型", "哪个模型好", "哪个模型便宜", "推荐的模型"} {
		if strings.HasSuffix(normalized, suffix) && utf8.RuneCountInString(normalized) <= 30 {
			return recommendationTopicFromText(normalized), true
		}
	}
	return "", false
}

var naturalErrorStrong = []string{
	"invalid_api_key", "insufficient_quota", "insufficient balance", "rate_limit", "rate limit exceeded",
	"context_length", "model_not_found", "overloaded_error", "no available channel", "无可用渠道",
	"接口报错", "调用报错", "请求报错", "api报错", "api 报错", "api错误", "api 错误", "余额不足",
}
var naturalErrorSymptoms = []string{"bad gateway", "unauthorized", "forbidden", "超时", "连不上", "连接失败", "overloaded", "rate limit"}
var naturalErrorWriting = []string{"翻译", "译成", "帮我写", "怎么写", "写一个", "写个", "编写", "实现", "示例代码", "写一段", "用法", "造句"}

var naturalErrorWeak = []string{"报错", "错误", "失败", "异常", "报错了", "出错"}

var naturalErrorAsk = []string{
	"怎么办", "怎么回事", "怎么解决", "如何解决", "怎么处理", "什么意思", "什么原因",
	"为什么会", "为什么", "为啥", "如何排查", "怎么排查", "帮我看看", "帮我看下", "诊断",
}

var naturalErrorAPIContext = []string{"本站", "网站", "站点", "http", "调用", "接口", "api", "模型", "token", "密钥", "key", "请求"}

var naturalErrorCodeContext = []string{"http", "status", "状态码", "错误码", "报错", "错误", "失败", "异常", "接口", "请求", "调用", "api", "模型", "token", "error"}

var naturalErrorStatusOnly = regexp.MustCompile(`^(?:(?:http|状态码|错误码)\s*)?\d{3}$`)

func containsWord(text string, words []string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

func looksLikePastedError(text string) bool {
	return strings.Contains(text, `"error"`) || strings.Contains(text, "error:") || strings.Contains(text, "exception") ||
		strings.Contains(text, "traceback") || strings.Contains(text, "status code") ||
		strings.Contains(text, `"code":`) || strings.Contains(text, "stack trace")
}

// Only route complete, explicitly addressed messages. The reply never echoes
// the argument, so a pasted key cannot leak back into the group.
func naturalErrorArgument(text string) (string, bool) {
	normalized := normalizeGuideText(text)
	if normalized == "" || utf8.RuneCountInString(normalized) > 4000 {
		return "", false
	}
	// Preserve diagnostic handling of pasted errors. A translation, story,
	// function or an unrelated device problem should get a normal answer.
	symptom := containsWord(normalized, naturalErrorSymptoms)
	strong := containsWord(normalized, naturalErrorStrong)
	weak := containsWord(normalized, naturalErrorWeak)
	status := len(errorStatusCodes(normalized)) > 0
	// A stack trace or programming assignment needs an explanation of the
	// actual code. Reserve canned responses for recognizable API incidents.
	if !strong && !sensitiveAssistantText(normalized) && containsWord(normalized, []string{"traceback (most recent", "typeerror:", "syntaxerror:", "valueerror:", "referenceerror:", "nullpointerexception", "indexerror:", "panic:", "编译错误", "代码报错", "调试这段", "代码有问题", "代码哪里错", "帮我改这段", "帮我修复这段"}) {
		return "", false
	}
	if containsWord(normalized, naturalErrorWriting) && !sensitiveAssistantText(normalized) {
		return "", false
	}
	if (status || symptom || strong || weak) && (looksLikePastedError(normalized) || sensitiveAssistantText(normalized)) {
		return text, true
	}
	if status && (naturalErrorStatusOnly.MatchString(normalized) || containsWord(normalized, naturalErrorCodeContext) || symptom) {
		return text, true
	}
	if strong || slices.Contains(naturalErrorSymptoms, normalized) || (containsWord(normalized, naturalErrorAPIContext) && (symptom || weak && containsWord(normalized, naturalErrorAsk))) {
		return text, true
	}
	return "", false
}
