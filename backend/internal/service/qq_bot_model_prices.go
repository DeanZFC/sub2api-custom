package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

type qqBotModelPrices struct {
	groups   GroupRepository
	users    UserRepository
	channels *ChannelService
	billing  *BillingService
	resolver *ModelPricingResolver
}

func qqPriceLabel(s string) string {
	return strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "~", `\~`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "$", `\$`).Replace(strings.Join(strings.Fields(s), " "))
}

func (p *qqBotModelPrices) ModelPrice(ctx context.Context, model string, uid int64, at time.Time) ([]string, error) {
	groups, err := p.groups.ListActive(ctx)
	if err != nil {
		return nil, err
	}
	// 绑定身份只决定可见分组，群内报价不读取个人倍率。
	var user *User
	if uid > 0 {
		user, err = p.users.GetByID(ctx, uid)
		if err != nil {
			return nil, err
		}
		if user == nil || !user.IsActive() || user.DeletedAt != nil {
			return nil, ErrUserNotFound
		}
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	var blocks []string
	for _, g := range groups {
		if !g.IsActive() || !g.ModelAllowlist.Allows(model) {
			continue
		}
		if user == nil {
			if g.IsExclusive {
				continue
			}
		} else if !user.CanBindGroup(g.ID, g.IsExclusive) {
			continue
		}
		lookup, err := p.channels.lookupGroupChannel(ctx, g.ID)
		if err != nil {
			return nil, err
		}
		billingModel := model
		note := ""
		configured := matchGroupModelPricing(&g, model) != nil
		if lookup != nil {
			mapping := resolveMapping(lookup, g.ID, model)
			if mapping.BillingModelSource == BillingModelSourceChannelMapped && mapping.Mapped {
				billingModel = mapping.MappedModel
			}
			if mapping.BillingModelSource == BillingModelSourceUpstream || mapping.BillingModelSource == BillingModelSourceResponse {
				note = "\n参考价：渠道按最终模型计费。"
			}
			if checkRestricted(lookup, g.ID, billingModel) {
				continue
			}
			configured = configured || p.resolver.lookupChannelPricingNormalized(ctx, g.ID, billingModel) != nil || mapping.Mapped
		}
		if !configured {
			platform, known := DetectModelPlatform(model)
			if !known || (g.Platform != platform && g.Platform != PlatformAntigravity) {
				continue
			}
			if !p.billing.HasIdentifiedTokenPricing(billingModel) {
				continue
			}
		}
		resolved := p.resolver.Resolve(ctx, PricingInput{Model: billingModel, GroupID: &g.ID, Group: &g})
		if resolved.Source != PricingSourceGroup && resolved.Source != PricingSourceChannel && !p.billing.HasIdentifiedTokenPricing(billingModel) {
			continue
		}
		if resolved.BasePricing == nil && resolved.Mode == BillingModeToken {
			continue
		}
		header := fmt.Sprintf("💰 **默认价格（不含倍率）**\n模型：%s\n分组：%s", qqPriceLabel(model), qqPriceLabel(g.Name))
		if billingModel != model {
			header += "\n计费模型：" + qqPriceLabel(billingModel)
		}
		if g.IsSubscriptionType() {
			header += "\n使用需有效订阅。"
		}
		lines, err := p.quotePriceLines(ctx, &g, billingModel, resolved, at)
		if err != nil {
			return nil, err
		}
		footer := "\n\n标准服务层级、默认推理等级\n图片/音频及工具费另计\n更新：" + at.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("01-02 15:04（北京时间）") + note
		chunk := header
		for _, line := range lines {
			if len([]rune(chunk+line+footer)) > 1450 && chunk != header {
				blocks = append(blocks, chunk+footer)
				chunk = header + "（续）"
			}
			chunk += "\n\n" + line
		}
		blocks = append(blocks, chunk+footer)
	}
	return blocks, nil
}

func (p *qqBotModelPrices) quotePriceLines(ctx context.Context, g *Group, model string, r *ResolvedPricing, at time.Time) ([]string, error) {
	if r.Mode != BillingModeToken {
		base := CostInput{Ctx: ctx, Model: model, Group: g, GroupID: &g.ID, RateMultiplier: 1, RequestCount: 1, Resolver: p.resolver, Resolved: r}
		cost, err := p.billing.CalculateCostUnified(base)
		if err != nil {
			return nil, err
		}
		lines := []string{fmt.Sprintf("默认：USD %.6f / 次", cost.TotalCost)}
		for _, tier := range r.RequestTiers {
			q := base
			q.SizeTier = tier.TierLabel
			q.Tokens.InputTokens = max(1, tier.MinTokens+1)
			cost, err = p.billing.CalculateCostUnified(q)
			if err != nil {
				return nil, err
			}
			label := qqPriceLabel(tier.TierLabel)
			if label == "" {
				label = fmt.Sprintf("上下文 %d Token 起", tier.MinTokens+1)
			}
			lines = append(lines, fmt.Sprintf("%s：USD %.6f / 次", label, cost.TotalCost))
		}
		return lines, nil
	}

	// 复用价卡的上下文档位和缓存计价，跳过统一计费入口叠加的渠道分时和 DeepSeek 峰谷倍率。
	plan := p.billing.contextPricingBreakpoints(p.resolver, r, model)
	applyLongContext := r.longContextPricingEnabled && len(r.Intervals) == 0
	var lines []string
	for _, segment := range buildContextSegments(plan.bounds) {
		n := segment.min + 1
		pricing := p.resolver.GetIntervalPricing(r, n)
		if pricing == nil {
			return nil, ErrModelPricingUnavailable
		}
		pricing = p.billing.applyModelSpecificPricingPolicyEx(model, pricing, r.Source == PricingSourceLiteLLM, at)
		// 每次使用相同的上下文长度，避免把缓存 Token 加到输入上后跨档。
		text := p.billing.computeTokenBreakdown(pricing, UsageTokens{InputTokens: n, OutputTokens: n}, 1, "", applyLongContext)
		read := p.billing.computeTokenBreakdown(pricing, UsageTokens{CacheReadTokens: n}, 1, "", applyLongContext)
		write := p.billing.computeTokenBreakdown(pricing, UsageTokens{CacheCreationTokens: n}, 1, "", applyLongContext)
		perMillion := 1e6 / float64(n)
		label := "基础档"
		if n > 1 {
			label = fmt.Sprintf("上下文 %d Token 起", n)
		}
		lines = append(lines, fmt.Sprintf("**%s**\n单位：USD / 百万 Token\n输入：%.6f\n输出：%.6f\n缓存读取：%.6f\n缓存写入（默认时长）：%.6f", label,
			text.InputCost*perMillion, text.OutputCost*perMillion, read.CacheReadCost*perMillion, write.CacheCreationCost*perMillion))
	}
	return lines, nil
}
