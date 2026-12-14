package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type qqPriceGroupRepo struct {
	GroupRepository
	groups []Group
}

func (p qqPriceGroupRepo) ListActive(context.Context) ([]Group, error) { return p.groups, nil }

type qqPriceUserRepo struct {
	UserRepository
	user *User
}

func (p qqPriceUserRepo) GetByID(context.Context, int64) (*User, error) { return p.user, nil }

type qqPriceChannelRepo struct{ ChannelRepository }

func (qqPriceChannelRepo) ListAll(context.Context) ([]Channel, error) { return nil, nil }
func (qqPriceChannelRepo) GetGroupPlatforms(context.Context, []int64) (map[int64]string, error) {
	return map[int64]string{}, nil
}

func TestQQBotModelPriceBindingOnlyChangesGroupVisibility(t *testing.T) {
	price, exclusivePrice := 1e-6, 4e-6
	groups := qqPriceGroupRepo{groups: []Group{
		{
			ID: 1, Name: "public", Platform: PlatformOpenAI, Status: StatusActive, RateMultiplier: 2,
			SubscriptionType: SubscriptionTypeSubscription, PeakRateEnabled: true, PeakStart: "00:00", PeakEnd: "23:59", PeakRateMultiplier: 3,
			ModelPricing: []ChannelModelPricing{{Models: []string{"gpt-5"}, InputPrice: &price, OutputPrice: &price}},
		},
		{
			ID: 2, Name: "exclusive", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true, RateMultiplier: 3,
			ModelPricing: []ChannelModelPricing{{Models: []string{"gpt-5"}, InputPrice: &exclusivePrice}},
		},
		{ID: 3, Name: "disabled", Platform: PlatformOpenAI, Status: StatusDisabled, RateMultiplier: 4},
	}}
	billing := NewBillingService(&config.Config{}, nil)
	channels := NewChannelService(qqPriceChannelRepo{}, groups, nil, nil, nil)
	user := &User{ID: 1, Status: StatusActive, RestrictPublicGroups: true, AllowedGroups: []int64{1}, GroupRates: map[int64]float64{1: .5}}
	p := qqBotModelPrices{groups: groups, users: qqPriceUserRepo{user: user}, channels: channels, billing: billing, resolver: NewModelPricingResolver(channels, billing)}
	at := time.Date(2026, 10, 21, 2, 0, 0, 0, time.UTC)
	public, err := p.ModelPrice(context.Background(), "gpt-5", 0, at)
	require.NoError(t, err)
	require.Len(t, public, 1)
	require.Contains(t, public[0], "默认价格（不含倍率）")
	require.Contains(t, public[0], "分组：public")
	require.Contains(t, public[0], "使用需有效订阅")
	require.Contains(t, public[0], "输入：1.000000")
	require.Contains(t, public[0], "输出：1.000000")
	require.NotContains(t, public[0], "倍率：")

	bound, err := p.ModelPrice(context.Background(), "gpt-5", user.ID, at)
	require.NoError(t, err)
	require.Equal(t, public, bound)

	user.AllowedGroups = []int64{2}
	bound, err = p.ModelPrice(context.Background(), "gpt-5", user.ID, at)
	require.NoError(t, err)
	require.Len(t, bound, 1)
	require.Contains(t, bound[0], "分组：exclusive")
	require.Contains(t, bound[0], "输入：4.000000")
	require.NotContains(t, bound[0], "本人报价")

	user.Status = StatusDisabled
	_, err = p.ModelPrice(context.Background(), "gpt-5", user.ID, at)
	require.ErrorIs(t, err, ErrUserNotFound)
	blocks, err := p.ModelPrice(context.Background(), "made-up-claude-model", 0, at)
	require.NoError(t, err)
	require.Empty(t, blocks)
}

func TestQQBotModelPricePerRequestIgnoresGroupAndMediaRates(t *testing.T) {
	for _, mode := range []BillingMode{BillingModePerRequest, BillingModeImage, BillingModeVideo} {
		t.Run(string(mode), func(t *testing.T) {
			base, tier := .25, .75
			groups := qqPriceGroupRepo{groups: []Group{{
				ID: 1, Name: "public", Platform: PlatformOpenAI, Status: StatusActive, RateMultiplier: 2,
				ImageRateIndependent: true, ImageRateMultiplier: 3, VideoRateIndependent: true, VideoRateMultiplier: 4,
				ModelPricing: []ChannelModelPricing{{
					Models: []string{"custom"}, BillingMode: mode, PerRequestPrice: &base,
					Intervals: []PricingInterval{{TierLabel: "HD", PerRequestPrice: &tier}},
				}},
			}}}
			billing := NewBillingService(&config.Config{}, nil)
			channels := NewChannelService(qqPriceChannelRepo{}, groups, nil, nil, nil)
			p := qqBotModelPrices{groups: groups, channels: channels, billing: billing, resolver: NewModelPricingResolver(channels, billing)}
			blocks, err := p.ModelPrice(context.Background(), "custom", 0, time.Now())
			require.NoError(t, err)
			require.Len(t, blocks, 1)
			require.Contains(t, blocks[0], "默认：USD 0.250000 / 次")
			require.Contains(t, blocks[0], "HD：USD 0.750000 / 次")
			require.NotContains(t, blocks[0], "倍率：")
		})
	}
}

func TestQQBotPriceQuotesKeepTierPricesWithoutChannelTimeMultiplier(t *testing.T) {
	billing := NewBillingService(&config.Config{}, nil)
	resolver := NewModelPricingResolver(nil, billing)
	p := qqBotModelPrices{billing: billing, resolver: resolver}
	in, out, read, write := 2e-6, 4e-6, .2e-6, 2.5e-6
	boundary := 100
	g := Group{ID: 1, LongContextPricingEnabled: true}
	r := &ResolvedPricing{Mode: BillingModeToken, Source: PricingSourceChannel, BasePricing: &ModelPricing{InputPricePerToken: 1e-6, OutputPricePerToken: 2e-6, CacheReadPricePerToken: .1e-6}, longContextPricingEnabled: true,
		Intervals:      []PricingInterval{{MinTokens: 0, MaxTokens: &boundary}, {MinTokens: 100, InputPrice: &in, OutputPrice: &out, CacheReadPrice: &read, CacheWritePrice: &write}},
		channelPricing: &ChannelModelPricing{TimePricing: &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{{StartTime: "09:00", EndTime: "12:00", Multiplier: 2}}}},
	}
	at := time.Date(2026, 10, 21, 2, 0, 0, 0, time.UTC)
	lines, err := p.quotePriceLines(context.Background(), &g, "custom", r, at)
	require.NoError(t, err)
	require.Len(t, lines, 2)
	require.Contains(t, lines[0], "输入：1.000000")
	require.Contains(t, lines[1], "上下文 101 Token 起")
	require.Contains(t, lines[1], "输入：2.000000")
	require.Contains(t, lines[1], "输出：4.000000")
	require.Contains(t, lines[1], "缓存读取：0.200000")
	require.Contains(t, lines[1], "缓存写入（默认时长）：2.500000")

	// 同一张价卡用于实际计费时，渠道分时和请求倍率仍然生效。
	cost, err := billing.CalculateCostUnified(CostInput{Model: "custom", Tokens: UsageTokens{InputTokens: 1}, RateMultiplier: 3, PricingAt: at, Resolver: resolver, Resolved: r})
	require.NoError(t, err)
	require.InDelta(t, 6e-6, cost.ActualCost, 1e-12)

	g.LongContextPricingEnabled = false
	r.longContextPricingEnabled = false
	lines, err = p.quotePriceLines(context.Background(), &g, "custom", r, at)
	require.NoError(t, err)
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], "输入：1.000000")
}

func TestQQBotPriceQuoteDeepSeekAndLongContext(t *testing.T) {
	billing := NewBillingService(&config.Config{}, nil)
	resolver := NewModelPricingResolver(nil, billing)
	p := qqBotModelPrices{billing: billing, resolver: resolver}
	g := Group{ID: 1, LongContextPricingEnabled: true}
	r := resolver.Resolve(context.Background(), PricingInput{Model: "deepseek-v4-flash", Group: &g})
	peak := time.Date(2026, 10, 21, 2, 0, 0, 0, time.UTC)
	lines, err := p.quotePriceLines(context.Background(), &g, "deepseek-v4-flash", r, peak)
	require.NoError(t, err)
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], "输入：0.150000")
	offPeakLines, err := p.quotePriceLines(context.Background(), &g, "deepseek-v4-flash", r, peak.Add(12*time.Hour))
	require.NoError(t, err)
	require.Equal(t, lines, offPeakLines)

	r = &ResolvedPricing{Mode: BillingModeToken, Source: PricingSourceChannel, BasePricing: &ModelPricing{InputPricePerToken: 1e-6, OutputPricePerToken: 2e-6, LongContextInputThreshold: 100, LongContextInputMultiplier: 2, LongContextOutputMultiplier: 3}, longContextPricingEnabled: true}
	lines, err = p.quotePriceLines(context.Background(), &g, "custom", r, peak)
	require.NoError(t, err)
	require.Len(t, lines, 2)
	require.Contains(t, lines[1], "输入：2.000000")
	require.Contains(t, lines[1], "输出：6.000000")
}
