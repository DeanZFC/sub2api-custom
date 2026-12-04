package qqbot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

type siteModelPriceFunc func(context.Context, string, int64, time.Time) ([]string, error)

func (f siteModelPriceFunc) ModelPrice(ctx context.Context, model string, id int64, at time.Time) ([]string, error) {
	return f(ctx, model, id, at)
}

func TestSiteQueryRejectsInvalidArgumentsBeforeReading(t *testing.T) {
	s := New(nil, nil, false, nil)
	for _, q := range []siteQuery{
		{Kind: "balance"}, {Kind: "transfer"}, {Kind: "model_price"},
		{Kind: "model_price", Model: "gpt-5\n/转账"},
		{Kind: "model_price", Model: strings.Repeat("x", 201)},
		{Kind: "model_price", Model: "gpt-5", Page: 2}, {Kind: "channel_status", Page: 2},
		{Kind: "channel_status", Page: -1}, {Kind: "channel_status", Page: 10001},
		{Kind: "activity_rules", Activity: "settle"},
		{Kind: "model_price", Model: "gpt-5", Activity: "all"},
		{Kind: "channel_status", Model: "private-token"},
		{Kind: "channel_status", Activity: "all"},
		{Kind: "activity_rules", Model: "gpt-5"},
		{Kind: "account_balance", Model: "private-user"},
		{Kind: "today_usage", Activity: "all"},
		{Kind: "lottery_chances", Page: 2},
	} {
		_, err := s.querySiteInfo(context.Background(), DefaultConfig(), Job{}, q)
		require.Error(t, err, "%+v", q)
	}
}

func TestSiteQueryModelPriceUsesBoundIdentityAndAllTiers(t *testing.T) {
	for _, bound := range []bool{false, true} {
		t.Run(map[bool]string{true: "bound", false: "public"}[bound], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			rows := sqlmock.NewRows([]string{"user_id"})
			uid := int64(0)
			if bound {
				uid = 42
				rows.AddRow(uid)
			}
			mock.ExpectQuery("SELECT b.user_id FROM qq_bot_bindings").WithArgs("trusted-app", "trusted-member").WillReturnRows(rows)
			s := New(db, nil, false, nil)
			s.SetModelPriceProvider(siteModelPriceFunc(func(ctx context.Context, model string, id int64, at time.Time) ([]string, error) {
				require.Equal(t, uid, id)
				require.Equal(t, "gpt-5", model)
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), 15*time.Second)
				return []string{"group1", "group2", "group3", "group4", "group5", "group6: complete tier 1\ncomplete tier 2"}, nil
			}))
			c := DefaultConfig()
			c.AppID = "trusted-app"
			text, err := s.querySiteInfo(context.Background(), c, Job{MemberID: "trusted-member"}, siteQuery{Kind: "model_price", Model: "gpt-5"})
			require.NoError(t, err)
			require.Contains(t, text, "group6: complete tier 1\ncomplete tier 2")
			require.Contains(t, text, "group1\n\ngroup2\n\ngroup3\n\ngroup4\n\ngroup5")
			require.NotContains(t, text, "页")
			require.Contains(t, text, "查询时间：")
			require.Contains(t, text, "北京时间")
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestModelPriceCommandRepliesWithImageOrTextFallback(t *testing.T) {
	for _, tc := range []struct {
		name      string
		renderErr error
		msgType   int
	}{
		{"image", nil, 7},
		{"renderer offline", errors.New("renderer offline"), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, replies := channelStatusSender(t, 0)
			mock := helpTestDatabase(t, s)
			c := DefaultConfig()
			c.AppID = "app"
			j := Job{EventType: groupMessageCreate, GroupID: "group", MemberID: "member", MessageID: "query", CreatedAt: time.Now()}
			mock.ExpectQuery("SELECT b.user_id FROM qq_bot_bindings").WithArgs(c.AppID, j.MemberID).
				WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
			blocks := []string{"**公开报价**\n标准组 USD 1.00", "**公开报价**\n订阅组 USD 0.50"}
			s.SetModelPriceProvider(siteModelPriceFunc(func(_ context.Context, model string, uid int64, _ time.Time) ([]string, error) {
				require.Equal(t, "gpt-5", model)
				require.Zero(t, uid)
				return blocks, nil
			}))
			s.SetUsageRecordsRenderer(usageRecordsRendererFunc(func(_ context.Context, html string) ([]byte, error) {
				require.Contains(t, html, "标准组 USD 1.00")
				require.Contains(t, html, "订阅组 USD 0.50")
				return []byte("image"), tc.renderErr
			}))
			mock.ExpectExec("INSERT INTO qq_bot_message_references").WillReturnResult(sqlmock.NewResult(0, 1))
			require.NoError(t, s.message(context.Background(), c, &j, Event{Content: "价格 gpt-5"}))
			require.Len(t, *replies, 1)
			reply := (*replies)[0]
			require.Equal(t, tc.msgType, reply.MsgType)
			require.Equal(t, 1, reply.Sequence)
			if tc.renderErr != nil {
				require.Contains(t, reply.Content, strings.Join(blocks, "\n\n"))
			}
		})
	}
}

func TestSiteQueryFailureResultsNeverExposeProviderErrors(t *testing.T) {
	s := New(nil, nil, false, nil)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{ErrChannelStatusDisabled, "渠道监控未开启"},
		{ErrChannelStatusUnsupported, "被动监控未开启"},
		{errors.New("secret-provider-token"), "渠道状态查询失败"},
	} {
		s.SetChannelStatusProvider(channelStatusProviderFunc(func(context.Context) (*ChannelStatusReport, error) { return nil, tc.err }))
		text, err := s.querySiteInfo(context.Background(), DefaultConfig(), Job{}, siteQuery{Kind: "channel_status"})
		require.NoError(t, err)
		require.Contains(t, text, tc.want)
		require.NotContains(t, text, "secret-provider-token")
	}
	s.SetChannelStatusProvider(channelStatusProviderFunc(func(context.Context) (*ChannelStatusReport, error) { return nil, nil }))
	text, err := s.querySiteInfo(context.Background(), DefaultConfig(), Job{}, siteQuery{Kind: "channel_status"})
	require.NoError(t, err)
	require.Contains(t, text, "查询失败")
}

func TestSiteQueryChannelStatusPreservesSampleAndVisibilitySemantics(t *testing.T) {
	s := New(nil, nil, false, nil)
	report := channelStatusFixture()
	report.Overall = ChannelStatusMetric{HasRequests: true, InsufficientSamples: true, RPM: 123.45}
	report.Groups[0].Metrics.CacheRate = new(float64)
	s.SetChannelStatusProvider(channelStatusProviderFunc(func(context.Context) (*ChannelStatusReport, error) { return report, nil }))
	text, err := s.querySiteInfo(context.Background(), DefaultConfig(), Job{}, siteQuery{Kind: "channel_status"})
	require.NoError(t, err)
	require.Contains(t, text, "近 90 分钟")
	require.Contains(t, text, "更新：2026-10-16 14:30（北京时间）")
	require.Contains(t, text, "成功率/错误率：样本不足")
	require.Contains(t, text, "缓存率：-\n首 Token 暂无数据")
	require.Contains(t, text, "缓存率：0.00%")
	require.NotContains(t, text, "RPM")
	require.NotContains(t, text, "总吞吐")
}

func TestSiteQueryRulesKeepRewardPrecisionAndDoNotPromiseExecution(t *testing.T) {
	c := CheckinConfig{Enabled: true, MinAmount: .00000001, MaxAmount: .00000002, StreakDays: 7, StreakChances: 3}
	text := siteCheckinRules(c)
	require.Contains(t, text, "USD 0.00000001～USD 0.00000002")
	require.Contains(t, text, "连续签到每 7 天奖励：3 次抽奖机会")
	require.NotContains(t, text, "已到账")
	lottery := defaultLotteryConfig()
	lottery.Enabled, lottery.GuaranteeEnabled = true, true
	text = siteLotteryRules(lottery)
	require.Contains(t, text, "保底奖池")
	require.Contains(t, text, "普通中奖不重置保底进度")
	require.NotContains(t, siteLotteryRules(lottery), "累计有效充值")
	text = siteGrowthRules(GrowthConfig{
		PeriodicTasks: []GrowthTask{{
			Name: "充值送抽奖次数", Kind: "recharge_total", Enabled: true, Target: 50,
			retiredLotteryRecharge: true, Reward: &GrowthReward{Type: "chances", Quantity: 2},
		}},
	})
	require.NotContains(t, text, "累计有效充值")
	require.Contains(t, text, "暂无已开启的成长任务")
	text = siteGrowthRules(GrowthConfig{Tasks: []GrowthTask{
		{ID: "active", Name: "公开任务", Kind: "usage_tokens", Target: 1000, Chances: 1, Enabled: true},
		{ID: "disabled", Name: "停用任务", Kind: "binding", Target: 1, Chances: 1},
	}})
	require.Contains(t, text, "累计消耗 1000 Token")
	require.NotContains(t, text, "停用任务")
	require.NotContains(t, text, "已到账")
}

func TestSiteActivityRulesPagination(t *testing.T) {
	require.Contains(t, siteActivityRulesPage([]string{"one"}, 2).Text, "共 1 页")
	require.Contains(t, siteActivityRulesPage([]string{strings.Repeat("长", 10001)}, 1).Text, "请指定活动")
	require.Contains(t, siteActivityRulesPage([]string{"1", "2", "3", "4", "5", "6"}, 1).Text, "可继续查询第 2 页")
}
