package qqbot

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Only the authenticated sender's current text enters this router. Fixed
// commands (including custom ones) always win. Never parse quoted instructions,
// the model's output or another member's history into a write operation.
type assistantRoute struct {
	command string
	arg     string
	answer  string
	confirm string
	query   string
	model   string
}

const bindingSteps = "打开网站「个人资料」生成绑定码，在群里发「绑定 你的绑定码」，再回网站刷新并确认。这样不用公开邮箱。\n也可以发「绑定 你的注册邮箱」，收到邮件后在 10 分钟内打开链接确认。"

const bindingTarget = `(?:(?:网站|本站|qq)?(?:账号|账户|邮箱)|qq)`
const bindingHow = `(?:怎么|如何|怎样|咋)(?:才能|可以)?绑(?:定)?`

var (
	bindingQuestion = regexp.MustCompile(`^(?:请问[，,\s]*)?(?:我(?:要|想)?)?(?:` +
		bindingHow + `(?:我的?)?` + bindingTarget + `?|` +
		bindingTarget + bindingHow + `|绑定` + bindingTarget + `|绑定教程)(?:呀|啊|呢|吗)?$`)
	// This is a privacy hint, not address validation. An address alone never
	// claims a binding or sends email. The real command validates separately.
	bindingAddress     = regexp.MustCompile(`^(?:(?:我的?|本人(?:的)?)?(?:(?:注册|网站|本站)?(?:账号|账户|邮箱)|绑定(?:账号|账户|邮箱)?)\s*(?:是|为|[，,：:])?\s*)?[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}$`)
	assistantEmail     = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}`)
	assistantSecret    = regexp.MustCompile(`(?i)(?:\b(?:sk|sess|ghp|gho)[-_][a-z0-9_.-]{8,}|(?:bearer\s+|(?:api[_ -]?key|access[_ -]?token|password|密码|验证码|绑定码|密钥)\s*["']?\s*[:=：]\s*["']?)[a-z0-9_+./=-]{4,})`)
	assistantUsage     = regexp.MustCompile(`^(?:请|麻烦)?(?:帮我|给我)?(?:查一下|查查|查看|看看|看下|查询|看一看)?(?:我|我的)?(今天|今日|昨天|近7天|近30天|最近一周|过去一周|最近一个月)?的?(?:使用记录|调用记录|消费记录|请求明细|用量明细|消费明细)(?:呢|吧)?$`)
	assistantDraw      = regexp.MustCompile(`^(?:请|麻烦)?你?(?:帮我|给我|我想|我要)?(?:来个|来|抽奖?|来一次)?([一二三四五六七八九十]|10|[1-9])(?:次|连抽|抽)$`)
	assistantModelName = regexp.MustCompile(`(?i)^(?:(?:[a-z0-9_-]+/)?(?:gpt|chatgpt|grok|gemini|claude|deepseek|qwen|kimi|llama|mistral|glm|codex|doubao|hunyuan|seedream|flux|dall-e)(?:[-.0-9]|$)|o[1-9](?:-|$))`)
	assistantPrice     = regexp.MustCompile(`(?i)^(?:请问|帮我查(?:一下|下)?|查一下)?\s*([a-z][a-z0-9._:/-]{1,199})\s*(?:的)?(?:多少钱|怎么(?:收费|计费)的?|价格是多少|价格多少|价格|报价)(?:呢|呀|啊)?$`)
	assistantRecharge  = regexp.MustCompile(`^(?:请|麻烦)?(?:帮我|给我|我想|我要|想要)?(?:用)?(微信支付|微信|支付宝)?充(?:值)?([0-9]{1,7}(?:\.[0-9]{1,2})?)(?:块钱|块|元|人民币)?(微信支付|微信|支付宝)?$`)
)

func sensitiveAssistantText(text string) bool {
	if assistantEmail.MatchString(text) || assistantSecret.MatchString(text) {
		return true
	}
	for _, link := range assistantLink.FindAllString(text, -1) {
		if privateAssistantLink(link) {
			return true
		}
	}
	return false
}

func redactAssistantText(text string) string {
	text = assistantLink.ReplaceAllStringFunc(text, func(link string) string {
		if privateAssistantLink(link) {
			return "[已隐藏私密链接]"
		}
		return link
	})
	text = assistantSecret.ReplaceAllString(text, "[已隐藏凭据]")
	return assistantEmail.ReplaceAllString(text, "[已隐藏邮箱]")
}

func assistantQuestion(text string, names []string) string {
	text = strings.TrimSpace(mentionPrefix.ReplaceAllString(strings.TrimSpace(text), ""))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" && len(text) > len(name) && strings.EqualFold(text[:len(name)], name) {
			rest := strings.TrimLeftFunc(text[len(name):], func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("，,：:", r) })
			if rest != "" {
				return rest
			}
		}
	}
	return text
}

func naturalAssistantRoute(raw string, direct bool) assistantRoute {
	text := normalizeGuideText(raw)
	if text == "" {
		return assistantRoute{}
	}
	if bindingAddress.MatchString(text) {
		return assistantRoute{answer: "只发邮箱还没发起绑定，我也没发邮件。\n" + bindingSteps}
	}
	short := strings.Join(strings.Fields(text), "")
	if bindingQuestion.MatchString(short) {
		return assistantRoute{answer: bindingSteps}
	}
	if naturalHelpRequest(raw) {
		return assistantRoute{command: "帮助"}
	}
	switch short {
	case "账户", "账号", "邮箱", "绑定码", "网站账号", "qq账号":
		return assistantRoute{answer: "要把 QQ 和网站账号关联起来，可以这样操作。\n" + bindingSteps}
	case "新人报到", "新人求带", "新手怎么开始", "我是新来的", "第一次用怎么上手", "新人怎么用":
		return assistantRoute{answer: "欢迎！直接 @我 就能问问题、发截图或让我写代码。用网站前可以先发「教程 接入」，要查个人用量就先绑定账号。\n" + bindingSteps + "\n发「帮助」可以看本群开放的功能。"}
	}
	if !direct {
		return assistantRoute{}
	}
	if cmd := naturalAccountCommand(raw); cmd != "" {
		return assistantRoute{command: cmd}
	}
	if r := naturalAssistantAction(text, short); r != (assistantRoute{}) {
		return r
	}
	if arg, ok := naturalErrorArgument(raw); ok {
		return assistantRoute{command: "报错", arg: arg}
	}
	if topic, ok := naturalTutorialRequest(raw); ok {
		return assistantRoute{command: "教程", arg: topic}
	}
	if topic, ok := naturalRecommendationRequest(raw); ok {
		return assistantRoute{command: "推荐", arg: topic}
	}
	return assistantRoute{}
}

// Exact site requests are also excluded from shared history. Keep guide,
// recommendation and API error matching off the per-line privacy path.
func naturalAssistantAction(text, short string) assistantRoute {
	if cmd, arg := naturalReadOnlyCommand(short); cmd != "" {
		switch cmd {
		case "我的订单":
			return assistantRoute{query: "recent_orders"}
		case "我的奖励":
			return assistantRoute{query: "reward_summary"}
		case "我的邀请":
			return assistantRoute{query: "invite_progress"}
		case "成长任务":
			return assistantRoute{query: "growth_progress"}
		case "渠道状态":
			if arg == "" {
				return assistantRoute{query: "channel_status"}
			}
		}
		return assistantRoute{command: cmd, arg: arg}
	}
	if m := assistantPrice.FindStringSubmatch(text); m != nil && !sensitiveAssistantText(text) && assistantModelName.MatchString(m[1]) {
		return assistantRoute{query: "model_price", model: m[1]}
	}
	switch short {
	case "哪个模型稳定", "最近哪个模型比较稳定", "现在哪个模型最稳", "哪个模型最稳定", "目前哪个模型比较稳定":
		return assistantRoute{query: "stable_models"}
	case "写代码用哪个比较划算", "写代码用哪个模型比较划算", "编程哪个模型性价比高", "写代码哪个性价比高":
		return assistantRoute{query: "coding_options"}
	case "我今天签到没", "我今天签到了吗", "今天签到没", "今天签到了吗", "我今天签过了吗", "今天签过了吗", "我签到了吗", "我今天签过到了吗", "查一下签到状态", "我的签到状态", "我签到过了吗":
		return assistantRoute{query: "checkin_status"}
	case "我绑定了吗", "我绑定了没", "我绑定账号了吗", "我绑定了哪个账号", "我绑定了哪个账户", "我的绑定状态", "查一下绑定状态":
		return assistantRoute{query: "binding_status"}
	case "为什么我今天扣费这么快", "今天为什么扣费这么快", "我今天怎么花了这么多钱", "今天怎么花了这么多钱", "今天花在哪了", "我今天的钱都花哪了", "帮我分析今天的消费", "分析今天的消费", "我今天哪个模型最贵", "今日消费分析", "今天哪个模型花钱最多":
		return assistantRoute{query: "cost_analysis"}
	case "帮我签到", "帮我签到一下", "请帮我签到", "给我签到", "麻烦帮我签到", "签到一下", "帮我签个到", "帮我签一下到", "帮我今天签到", "我要签到", "我想签到", "签个到":
		return assistantRoute{command: "签到"}
	case "帮我喂一下群宠", "喂一下群宠", "帮我喂群宠", "给群宠喂食", "喂喂群宠", "喂群宠":
		return assistantRoute{command: "群宠", arg: "喂食"}
	case "陪群宠玩一会", "陪群宠玩", "摸摸群宠":
		return assistantRoute{command: "群宠", arg: "陪玩"}
	case "帮我抽奖", "我想抽奖", "我要抽奖", "来一发", "来个单抽":
		return assistantRoute{confirm: "抽奖 1", answer: "单抽会消耗 1 次抽奖机会。确认后发送「抽奖 1」。"}
	case "我要充值", "我想充值", "我想充钱", "怎么充钱", "有哪些支付方式", "支持哪些支付方式":
		return assistantRoute{command: "充值"}
	case "我要转账", "我想转账", "帮我转账", "怎么转账":
		return assistantRoute{answer: "转账需要本人确认。发「帮助 转账」查看格式和操作步骤，请勿在群里转发确认邮件。", confirm: "帮助 转账"}
	}
	if m := assistantDraw.FindStringSubmatch(short); m != nil && (strings.Contains(short, "抽") || strings.Contains(short, "来")) {
		n, _ := strconv.Atoi(m[1])
		if n == 0 {
			for i, v := range []rune("一二三四五六七八九十") {
				if string(v) == m[1] {
					n = i + 1
					break
				}
			}
		}
		cmd := "抽奖 " + strconv.Itoa(n)
		return assistantRoute{answer: fmt.Sprintf("会消耗 %d 次抽奖机会。确认后发送「%s」。", n, cmd), confirm: cmd}
	}
	if m := assistantRecharge.FindStringSubmatch(short); m != nil && (m[1] == "" || m[3] == "") {
		if _, ok := parseRechargeAmount(m[2]); !ok {
			return assistantRoute{answer: rechargeUsage}
		}
		cmd := strings.TrimSpace("充值 " + m[2] + " " + m[1] + m[3])
		return assistantRoute{answer: "还没有下单。核对后发送「" + cmd + "」，支付链接只会私发给你。", confirm: cmd}
	}
	return assistantRoute{}
}

func naturalReadOnlyCommand(short string) (string, string) {
	switch short {
	case "我今天花了多少", "我今天用了多少", "我今天消费了多少", "我今天用了多少token", "今天消耗了多少token", "今天花了多少钱", "我今天花了多少钱":
		return "今日用量", ""
	case "我还能抽几次", "还能抽几次", "我还有几次抽奖", "我还有几次抽奖机会", "我还能抽几次奖":
		return "抽奖次数", ""
	case "查下我的订单", "查一下我的订单", "看看我的订单", "帮我看看我的订单", "我的订单在哪", "我刚刚充值了怎么没到账", "我刚充值了怎么还没到账", "我的充值到账了吗", "我刚充的钱到账了吗", "我充值了怎么没到账", "我的充值记录":
		return "我的订单", ""
	case "看看我的奖励", "帮我看看我的奖励", "我拿了多少奖励", "我有哪些奖励", "我领了哪些奖励", "我的奖励有哪些", "查一下我的奖励":
		return "我的奖励", ""
	case "我的邀请记录", "我邀请了几个人", "我的邀请进度", "我邀请了多少人":
		return "我的邀请", ""
	case "抽奖有什么奖品", "看看奖池", "奖池里有什么", "现在能抽到什么", "抽奖概率是多少":
		return "抽奖活动", ""
	case "今天谁排第一", "今天的排行榜", "今天的排名", "看看今天的排行榜", "看看排行榜":
		return "今日排行榜", ""
	case "看看群宠", "群宠怎么样了", "群宠现在怎么样", "群宠吃饱了吗":
		return "群宠", "查看"
	case "我的成长任务", "看看我的成长任务", "成长任务进度", "还有什么任务可以做":
		return "成长任务", ""
	case "渠道正常吗", "现在哪个渠道稳定", "现在渠道怎么样", "看看渠道状态":
		return "渠道状态", ""
	}
	if m := assistantUsage.FindStringSubmatch(short); m != nil {
		period := m[1]
		switch period {
		case "最近一周", "过去一周":
			period = "7天"
		case "最近一个月":
			period = "30天"
		}
		return "使用记录", period
	}
	for _, name := range []string{"openai", "claude", "gemini", "antigravity", "grok"} {
		for _, suffix := range []string{"稳不稳", "稳定吗", "正常吗", "还能用吗", "渠道状态怎么样"} {
			if strings.TrimPrefix(short, "现在") == name+suffix {
				return "渠道状态", name
			}
		}
	}
	return "", ""
}

func (r assistantRoute) button() *messageKeyboard {
	if r.confirm == "" {
		return nil
	}
	return helpKeyboard([]keyboardButton{helpCommandButton("填入指令", "assistant_confirm", r.confirm)})
}
