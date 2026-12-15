package qqbot

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Only public reports may be published to the group by a model-selected query.
// New query kinds default to private delivery.
func (q siteQuery) private() bool {
	switch q.Kind {
	case "activity_rules", "channel_status", "model_price", "stable_models":
		return false
	default:
		return true
	}
}

func privateAssistantRequest(text string) bool {
	normalized := normalizeGuideText(text)
	if normalized == "" {
		return false
	}
	short := strings.Join(strings.Fields(normalized), "")
	if containsWord(short, []string{"我的订单", "我的余额", "我的用量", "我的消费", "我的账单", "我的钱包", "我的充值", "我的绑定", "扣费", "支付链接", "我的邮箱", "我的密钥", "我的账号", "我的账户", "我的密码", "我的验证码", "我的银行卡", "我的手机号", "我的绑定码", "我的偏好", "记住我", "忘记我", "清除记忆", "转账给"}) {
		return true
	}
	if memoryPrefix.MatchString(short) || bindingQuestion.MatchString(short) || summaryRequest(short) {
		return true
	}
	switch short {
	case "账户", "账号", "邮箱", "绑定码", "网站账号", "qq账号", "再查一次", "重新查询", "刷新查询", "再查一下":
		return true
	}
	if len(short) > 800 {
		return false
	}
	if action, _ := memoryRequest(short); action != "" {
		return true
	}
	return naturalAssistantAction(normalized, short) != (assistantRoute{})
}

func (s *Service) sendAssistantQuery(ctx context.Context, c Config, j *Job, q siteQuery) error {
	j.ShareHistory = false
	result, err := s.querySiteInfoDetailed(ctx, c, *j, q)
	if err != nil {
		return s.send(ctx, c, *j, "没能完成查询，请核对问题后重试。", nil, 1)
	}
	if err = s.recordSiteQuery(ctx, j, result.Decision); err != nil {
		return err
	}
	if result.Decision.ErrorCode == "binding_required" {
		return s.send(ctx, c, *j, bindingSteps, nil, 1)
	}
	if q.private() {
		return s.sendPrivateAnswer(ctx, c, *j, result.Text)
	}
	if len(result.blocks) > 0 {
		hint := channelOverflowHint
		if q.Kind == "model_price" {
			hint = priceOverflowHint
		}
		return s.sendQueryBlocks(ctx, c, *j, result.blocks, 1, hint, true)
	}
	return s.sendFormatted(ctx, c, *j, result.Text, nil, 1)
}

func (s *Service) assistantAccountStatus(ctx context.Context, c Config, j Job, kind string, at time.Time) (string, error) {
	uid, err := boundUser(ctx, s.db, c.AppID, j.MemberID)
	if err != nil {
		return "", err
	}
	switch kind {
	case "binding_status":
		return "当前 QQ 已绑定有效的网站账号。可在网站个人资料里核对账号。", nil
	case "recent_orders":
		t, err := s.ordersForUser(ctx, uid, 1)
		if err == nil {
			t += "\n\n如果已付款但还未到账，先别重复支付。已支付或充值中可稍后刷新，已完成请核对账户流水。仍有疑问请私下向客服提供订单号，勿在群里发付款截图。"
		}
		return t, err
	case "reward_summary":
		summary, e := s.readRewardSummary(ctx, uid)
		if e != nil {
			return "", e
		}
		return summary.text(), nil
	case "checkin_status":
		var done bool
		err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM qq_bot_rewards WHERE app_id=$1 AND user_id=$2 AND kind='checkin' AND (created_at AT TIME ZONE 'Asia/Shanghai')::date=$3::date)`, c.AppID, uid, day(at)).Scan(&done)
		if err != nil {
			return "", err
		}
		if done {
			return "今天已经签过到啦，明天北京时间零点后再来。", nil
		}
		if c.groupPolicy(j.GroupID).DisableActivities {
			return "今天尚未签到。本群活动已停用。", nil
		}
		checkin, e := loadCheckinConfig(ctx, s.db, c.CheckinReward)
		if e != nil {
			return "", e
		}
		if !checkin.Enabled {
			return "今天尚未签到，签到活动暂未开启。", nil
		}
		return "今天还没签到。发送「签到」即可参加，是否符合条件以签到结果为准。", nil
	case "growth_progress":
		if c.groupPolicy(j.GroupID).DisableActivities {
			return "本群活动已停用。", nil
		}
		preview, e := s.PreviewActivities(ctx, uid)
		if e != nil {
			return "", e
		}
		// The admin preview also includes disabled tasks. Publish only tasks
		// enabled for members and never run the claim/settlement path.
		checkin, e := loadCheckinConfig(ctx, s.db, c.CheckinReward)
		if e != nil {
			return "", e
		}
		enabled := map[string]bool{}
		for _, t := range checkin.Growth.tasks() {
			enabled[t.ID] = t.Enabled && t.reward().enabled() && !t.retiredLotteryRecharge
		}
		for _, t := range checkin.Growth.PeriodicTasks {
			enabled["periodic:"+t.ID] = t.Enabled && t.reward().enabled() && !t.retiredLotteryRecharge
		}
		var lines []string
		for _, t := range preview.Tasks {
			if enabled[t.ID] && len(lines) < 6 {
				lines = append(lines, replyPlainLabel(t.Name)+" · "+t.Progress)
			}
		}
		if len(lines) == 0 {
			return "目前没有开放的成长任务。", nil
		}
		return "当前成长任务进度（最多显示 6 项）\n" + strings.Join(lines, "\n") + "\n发送「成长任务」可查看详情并结算达标奖励。", nil
	}
	return "", errors.New("不支持的个人查询")
}

func assistantCostAnalysis(r *todayUsageReport) string {
	if r.Records == 0 {
		return "今天（北京时间）还没有用量记录。如果余额有变化，请核对网站账户流水。"
	}
	lines := []string{fmt.Sprintf("今天（北京时间）共 %d 条记录，实际费用 $%.4f，其中余额 $%.4f，订阅 $%.4f。", r.Records, r.Cost, r.Wallet, r.Subscription)}
	if r.Cost > 0 {
		for _, m := range r.Models[:min(3, len(r.Models))] {
			if m.Cost > 0 {
				lines = append(lines, fmt.Sprintf("%s · $%.4f（%.1f%%）", replyPlainLabel(m.Name), m.Cost, 100*m.Cost/r.Cost))
			}
		}
	}
	lines = append(lines, fmt.Sprintf("输入 %s，输出 %s，缓存读取 %s Token。", formatUsageTokens(r.Input), formatUsageTokens(r.Output), formatUsageTokens(r.CacheRead)))
	if r.CacheHitRate != nil {
		lines = append(lines, fmt.Sprintf("缓存命中率 %.1f%%。", *r.CacheHitRate*100))
	}
	switch {
	case r.Cost <= 0:
		lines = append(lines, "这些记录暂未产生实际费用。")
	case r.Input > r.Output*3 && r.Input > 10000:
		lines = append(lines, "输入量较大。可以先精简反复附带的长文档或历史对话，再对比费用。")
	case r.Output > r.Input && r.Output > 10000:
		lines = append(lines, "输出量较大。无需长文时可以要求简答，或设置输出上限。")
	}
	return strings.Join(lines, "\n") + "\n发「使用记录 今天」可核对每笔请求。"
}

type assistantModelMetric struct {
	model, group string
	failure      float64
}

func assistantModelMetrics(report *ChannelStatusReport) []assistantModelMetric {
	var options []assistantModelMetric
	if report == nil {
		return nil
	}
	for _, g := range report.Groups {
		for _, m := range g.Models {
			if m.Name != "" && m.Metrics.HasRequests && !m.Metrics.InsufficientSamples {
				options = append(options, assistantModelMetric{m.Name, g.Name, m.Metrics.ErrorRate})
			}
		}
	}
	sort.SliceStable(options, func(i, j int) bool { return options[i].failure < options[j].failure })
	return options
}
func (s *Service) assistantModelOptions(ctx context.Context, c Config, j Job, kind string, at time.Time) SiteQueryResult {
	var report *ChannelStatusReport
	if s.channelStatus != nil {
		if v, e := s.channelStatus.ChannelStatus(ctx); e == nil {
			report = v
		}
	}
	options := assistantModelMetrics(report)
	if kind == "stable_models" {
		if len(options) == 0 {
			return siteQueryOutcome("近 90 分钟没有可比较的模型样本，暂时无法判断哪个更稳。", "unavailable", "insufficient_samples")
		}
		lines := []string{"近 90 分钟，按有足够请求样本的模型和分组成功率排序"}
		for _, o := range options[:min(5, len(options))] {
			lines = append(lines, o.label())
		}
		if report.PartialCoverage || report.Backfilling {
			lines = append(lines, "监控数据尚不完整，仅供参考。")
		}
		return siteQueryOutcome(strings.Join(lines, "\n"), "succeeded", "")
	}
	if s.db == nil {
		return siteQueryOutcome("暂无编程推荐。", "unavailable", "storage_unavailable")
	}
	rec, err := s.RecommendationConfig(ctx)
	if err != nil || !rec.Enabled {
		return siteQueryOutcome("编程推荐暂未开放。发「价格 模型名」可核对报价。", "unavailable", "recommendations_unavailable")
	}
	lines := []string{"本站编程推荐 · 价格展示首个分组，成功率为近 90 分钟同模型中样本足够的分组，仅供参考。"}
	for _, item := range enabledRecommendations(rec) {
		if !recommendationMatches(item, "代码 编程 开发 coding code") {
			continue
		}
		line := replyPlainLabel(item.Model) + " · " + limitText(replyPlainLabel(item.Note), 80)
		price := s.querySiteModelPrice(ctx, c, j, siteQuery{Kind: "model_price", Model: item.Model}, at)
		if len(price.blocks) > 0 {
			line += "\n" + limitText(price.blocks[0], 250)
		} else {
			line += "\n暂无报价"
		}
		stability := "暂无可靠稳定性样本"
		for _, o := range options {
			if strings.EqualFold(item.Model, o.model) {
				stability = o.label()
				break
			}
		}
		lines = append(lines, line+"\n"+stability)
		if len(lines) == 4 {
			break
		}
	}
	if len(lines) == 1 {
		return siteQueryOutcome("暂未配置编程场景推荐，发「推荐」可看其他场景。", "not_found", "no_data")
	}
	return siteQueryOutcome(strings.Join(lines, "\n\n"), "succeeded", "")
}

func (o assistantModelMetric) label() string {
	return fmt.Sprintf("%s（%s）成功率 %.2f%%", replyPlainLabel(o.model), replyPlainLabel(o.group), (1-o.failure)*100)
}
