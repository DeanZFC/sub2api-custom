package qqbot

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

type channelStatusProviderFunc func(context.Context) (*ChannelStatusReport, error)

func (f channelStatusProviderFunc) ChannelStatus(ctx context.Context) (*ChannelStatusReport, error) {
	return f(ctx)
}

type channelStatusCommandProvider struct{ channelStatusProviderFunc }

func (p channelStatusCommandProvider) ChannelStatusFiltered(ctx context.Context, platform string, cards bool) (*ChannelStatusReport, error) {
	return p.ChannelStatus(ctx)
}

func channelStatusFixture() *ChannelStatusReport {
	cache, ttft, tps := .7625, int64(1280), 42.5
	metric := ChannelStatusMetric{OutputTPS: &tps, HasRequests: true, ErrorRate: .0032, CacheRate: &cache, TTFTP50Ms: &ttft, RPM: 12.34, TokensPerSecond: 56.78}
	return &ChannelStatusReport{
		UpdatedAt: time.Date(2026, 10, 16, 6, 30, 0, 0, time.UTC),
		Overall:   metric,
		Groups:    []ChannelStatusGroup{{Name: "OpenAI 标准组", Metrics: metric}, {Name: "Gemini 分组"}},
	}
}

func TestFormatChannelStatus(t *testing.T) {
	report := channelStatusFixture()
	chunks := formatChannelStatus(report)
	require.Equal(t, []string{`📊 **渠道状态** · 近 90 分钟
更新：2026-10-16 14:30（北京时间）

**整体**
成功率：99.68% · 错误率：0.32%
缓存率：76.25%
首 Token P50：1.28 秒 · 输出 TPS：42.50 token/s

**1. OpenAI 标准组**
成功率：99.68% · 错误率：0.32%
缓存率：76.25%
首 Token P50：1.28 秒 · 输出 TPS：42.50 token/s

**2. Gemini 分组**
暂无请求数据`}, chunks)
	require.NotContains(t, chunks[0], "RPM")
	require.NotContains(t, chunks[0], "总吞吐")
	require.Contains(t, chunks[0], "输出 TPS：42.50 token/s")
	report.ShowThroughput = true
	text := strings.Join(formatChannelStatus(report), "")
	require.Equal(t, 2, strings.Count(text, "RPM：12.34 · 总吞吐：56.78 token/s"))
}

func TestChannelStatusMissingSamplesAreNotZeroOrPerfectSuccess(t *testing.T) {
	report := &ChannelStatusReport{PartialCoverage: true}
	text := formatChannelStatus(report)[0]
	require.Contains(t, text, "更新：暂无数据")
	require.Contains(t, text, "暂无请求数据")
	require.Contains(t, text, "分组：暂无可展示项")
	require.Contains(t, text, "部分时段")
	require.NotContains(t, text, "100.00%")
	report.Backfilling = true
	require.Contains(t, formatChannelStatus(report)[0], "正在补齐数据")
	report.Overall = ChannelStatusMetric{HasRequests: true, ErrorRate: 1}
	text = formatChannelStatus(report)[0]
	require.Contains(t, text, "成功率：0.00% · 错误率：100.00%")
	require.Contains(t, text, "缓存率：-\n首 Token 暂无数据")
	zero := 0.0
	report.Overall.CacheRate = &zero
	require.Contains(t, formatChannelStatus(report)[0], "缓存率：0.00%")
}

func TestChannelStatusInsufficientSamplesDoNotReportExtremeRates(t *testing.T) {
	for _, errorRate := range []float64{0, 1} {
		metric := ChannelStatusMetric{HasRequests: true, InsufficientSamples: true, ErrorRate: errorRate}
		text := formatChannelStatusMetric(metric, false)
		require.Contains(t, text, "成功率/错误率：样本不足")
		require.Contains(t, text, "缓存率：-")
		require.NotContains(t, text, "0.00%")
		require.NotContains(t, text, "暂无请求数据")
	}
	// Enough failed requests are a real outage and must remain visible.
	text := formatChannelStatusMetric(ChannelStatusMetric{HasRequests: true, ErrorRate: 1}, false)
	require.Contains(t, text, "成功率：0.00% · 错误率：100.00%")
}

func TestChannelStatusSplitsWithoutLosingOrBreakingGroups(t *testing.T) {
	report := channelStatusFixture()
	report.ShowThroughput = true
	report.Groups = nil
	for i := 1; i <= 100; i++ {
		report.Groups = append(report.Groups, ChannelStatusGroup{Name: fmt.Sprintf("分组%03d%s", i, strings.Repeat("中", 90)), Metrics: report.Overall})
	}
	chunks := formatChannelStatus(report)
	require.Greater(t, len(chunks), 5)
	for _, chunk := range chunks {
		require.LessOrEqual(t, utf8.RuneCountInString(chunk), 1400)
		require.True(t, utf8.ValidString(chunk))
		require.NotContains(t, chunk, "截断")
	}
	for i, group := range report.Groups {
		block := fmt.Sprintf("**%d. %s**\n%s", i+1, group.Name, formatChannelStatusMetric(group.Metrics, true))
		count := 0
		for _, chunk := range chunks {
			count += strings.Count(chunk, block)
		}
		require.Equal(t, 1, count, group.Name)
	}
}

type channelStatusReply struct {
	Content  string `json:"content"`
	Sequence int    `json:"msg_seq"`
	MsgType  int    `json:"msg_type"`
}

func channelStatusSender(t *testing.T, failAt int) (*Service, *[]channelStatusReply) {
	t.Helper()
	var replies []channelStatusReply
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
		case "/v2/groups/group/files":
			_, _ = w.Write([]byte(`{"file_info":"uploaded"}`))
		case "/v2/groups/group/messages":
			message := readQQTestReply(t, r)
			body := channelStatusReply{Content: message.text(), Sequence: message.Sequence, MsgType: message.MsgType}
			replies = append(replies, body)
			if failAt > 0 && body.Sequence == failAt {
				w.WriteHeader(500)
				return
			}
			_, _ = w.Write([]byte(`{"id":"sent"}`))
		default:
			t.Errorf("channel status unexpectedly called %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	// A nil database proves this command does not require binding, reserve
	// model quota, or write model history. Only monitor and QQ calls are allowed.
	s := New(nil, nil, false, nil)
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	return s, &replies
}

func TestQueryReplyDeliversOverflowInLastAvailableSlot(t *testing.T) {
	s, replies := channelStatusSender(t, 0)
	var blocks []string
	for i := range 7 {
		blocks = append(blocks, fmt.Sprintf("**档位%d** %s", i, strings.Repeat("价", 800)))
	}
	blocks[6] += replyPlainLabel(" <tag>*")
	renders := 0
	s.SetUsageRecordsRenderer(usageRecordsRendererFunc(func(_ context.Context, html string) ([]byte, error) {
		renders++
		require.NotContains(t, html, "档位2")
		for i := 3; i < 7; i++ {
			require.Contains(t, html, fmt.Sprintf("<article>档位%d ", i))
		}
		require.Contains(t, html, "&lt;tag&gt;*")
		return []byte("image"), nil
	}))
	j := Job{GroupID: "group", MessageID: "query", CreatedAt: time.Now()}
	require.NoError(t, s.sendQueryBlocks(context.Background(), DefaultConfig(), j, blocks, 2, priceOverflowHint, true))
	require.Len(t, *replies, 4)
	for i, reply := range (*replies)[:3] {
		require.Equal(t, i+2, reply.Sequence)
		require.Equal(t, blocks[i], reply.Content)
	}
	require.Equal(t, 1, renders)
	require.Equal(t, 7, (*replies)[3].MsgType)
	require.Equal(t, 5, (*replies)[3].Sequence)
}

func TestChannelStatusCommandMentionModesAndHelp(t *testing.T) {
	s, replies := channelStatusSender(t, 0)
	calls := 0
	s.SetChannelStatusProvider(channelStatusCommandProvider{func(ctx context.Context) (*ChannelStatusReport, error) {
		calls++
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.LessOrEqual(t, time.Until(deadline), 15*time.Second)
		return channelStatusFixture(), nil
	}})
	for _, eventType := range []string{groupMessageCreate, groupAtMessageCreate} {
		e := Event{Content: "/渠道状态 OpenAI"}
		require.True(t, shouldQueueGroupMessage(eventType, e))
		j := Job{EventType: eventType, GroupID: "group", MemberID: "member", MessageID: eventType, CreatedAt: time.Now()}
		require.NoError(t, s.message(context.Background(), DefaultConfig(), &j, e))
	}
	require.Equal(t, 2, calls)
	require.Len(t, *replies, 2)
	require.True(t, strings.HasPrefix((*replies)[0].Content, `<qqbot-at-user id="member" />`))
	require.NotContains(t, (*replies)[1].Content, "qqbot-at-user")
	require.False(t, unmentionedGroupCommand(Event{Content: "<@other> /渠道状态"}))
	j := Job{GroupID: "group", MessageID: "help", CreatedAt: time.Now()}
	require.NoError(t, s.message(context.Background(), DefaultConfig(), &j, Event{Content: "/帮助"}))
	require.Contains(t, (*replies)[2].Content, "渠道状态")
}

func TestChannelStatusCommandFailures(t *testing.T) {
	for _, tt := range []struct {
		name, arg, want string
		provider        ChannelStatusProvider
	}{
		{name: "not wired", arg: "OpenAI", want: "渠道状态暂时不可用"},
		{name: "missing provider", want: "用法：渠道状态"},
		{name: "unfiltered provider", arg: "OpenAI", provider: channelStatusProviderFunc(func(context.Context) (*ChannelStatusReport, error) {
			t.Fatal("unexpected unfiltered query")
			return nil, nil
		}), want: "暂不支持按运营商"},
		{name: "invalid page", arg: "0", want: "用法：渠道状态"},
		{name: "invalid argument", arg: "24h", want: "用法：渠道状态"},
		{name: "overflow", arg: strings.Repeat("9", 30), want: "用法：渠道状态"},
		{name: "disabled", arg: "OpenAI", provider: channelStatusCommandProvider{func(context.Context) (*ChannelStatusReport, error) { return nil, ErrChannelStatusDisabled }}, want: "渠道监控未开启"},
		{name: "v1", arg: "OpenAI", provider: channelStatusCommandProvider{func(context.Context) (*ChannelStatusReport, error) { return nil, ErrChannelStatusUnsupported }}, want: "被动监控未开启"},
		{name: "query failed", arg: "OpenAI", provider: channelStatusCommandProvider{func(context.Context) (*ChannelStatusReport, error) {
			return nil, errors.New("internal database detail")
		}}, want: "渠道状态查询失败"},
		{name: "nil report", arg: "OpenAI", provider: channelStatusCommandProvider{func(context.Context) (*ChannelStatusReport, error) { return nil, nil }}, want: "渠道状态查询失败"},
		{name: "obsolete page argument", arg: "99", provider: channelStatusProviderFunc(func(context.Context) (*ChannelStatusReport, error) { return channelStatusFixture(), nil }), want: "用法：渠道状态"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, replies := channelStatusSender(t, 0)
			s.SetChannelStatusProvider(tt.provider)
			j := Job{GroupID: "group", MessageID: "query", CreatedAt: time.Now()}
			require.NoError(t, s.sendChannelStatus(context.Background(), DefaultConfig(), j, tt.arg))
			require.Len(t, *replies, 1)
			require.Contains(t, (*replies)[0].Content, tt.want)
			require.NotContains(t, (*replies)[0].Content, "internal database detail")
		})
	}
}

func TestChannelStatusTextHonorsQQReplyLimitAndDeliveryFailure(t *testing.T) {
	report := channelStatusFixture()
	report.Groups = nil
	for i := 0; i < 100; i++ {
		report.Groups = append(report.Groups, ChannelStatusGroup{Name: fmt.Sprintf("分组%03d", i), Metrics: report.Overall})
	}
	chunks := formatChannelStatus(report)
	require.Greater(t, len(chunks), 5)
	provider := channelStatusCommandProvider{func(context.Context) (*ChannelStatusReport, error) { return report, nil }}
	s, replies := channelStatusSender(t, 0)
	s.SetChannelStatusProvider(provider)
	j := Job{EventType: groupMessageCreate, GroupID: "group", MemberID: strings.Repeat("m", 128), MessageID: "query", CreatedAt: time.Now()}
	require.NoError(t, s.sendChannelStatus(context.Background(), DefaultConfig(), j, "OpenAI"))
	require.Len(t, *replies, 5)
	for i, reply := range *replies {
		require.Equal(t, i+1, reply.Sequence)
		require.LessOrEqual(t, utf8.RuneCountInString(reply.Content), 1800)
		require.Contains(t, reply.Content, chunks[i])
		require.NotContains(t, reply.Content, "页")
	}
	require.Contains(t, (*replies)[4].Content, channelOverflowHint)
	s, replies = channelStatusSender(t, 2)
	s.SetChannelStatusProvider(provider)
	require.Error(t, s.sendChannelStatus(context.Background(), DefaultConfig(), j, "OpenAI"))
	require.Len(t, *replies, 2)
}
