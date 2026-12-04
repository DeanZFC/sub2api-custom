package qqbot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrChannelStatusDisabled = errors.New("channel status disabled")
var ErrChannelStatusUnsupported = errors.New("channel status requires passive monitoring")

// ChannelStatusProvider returns only the fields safe to publish in a group chat.
// The host adapter owns monitoring configuration, aggregation and visibility.
type ChannelStatusProvider interface {
	ChannelStatus(context.Context) (*ChannelStatusReport, error)
}

type ChannelStatusMetric struct {
	OutputTPS           *float64
	HasRequests         bool
	InsufficientSamples bool
	ErrorRate           float64
	CacheRate           *float64
	TTFTP50Ms           *int64
	RPM                 float64
	TokensPerSecond     float64
}

type ChannelStatusGroup struct {
	Name           string
	Platform       string
	RateMultiplier *float64
	Health         string
	History        []string
	Models         []ChannelStatusModel
	Metrics        ChannelStatusMetric
}

type ChannelStatusModel struct {
	Name    string
	Metrics ChannelStatusMetric
}

type ChannelStatusReport struct {
	Platform        string
	UpdatedAt       time.Time
	PartialCoverage bool
	Backfilling     bool
	ShowThroughput  bool
	BucketMinutes   int
	Overall         ChannelStatusMetric
	Groups          []ChannelStatusGroup
}

// SetChannelStatusProvider must be called before Start.
func (s *Service) SetChannelStatusProvider(provider ChannelStatusProvider) {
	s.channelStatus = provider
}

func (s *Service) sendChannelStatus(ctx context.Context, c Config, j Job, arg string) error {
	platform := channelStatusCommandPlatform(arg)
	if platform == "" {
		return s.send(ctx, c, j, "用法：渠道状态 运营商\n可选：OpenAI、Claude、Gemini、Antigravity、Grok\n示例：渠道状态 OpenAI", nil, 1)
	}
	if s.channelStatus == nil {
		return s.send(ctx, c, j, "渠道状态暂时不可用，请稍后重试。", nil, 1)
	}
	provider, ok := s.channelStatus.(ChannelStatusFilteredProvider)
	if !ok {
		return s.send(ctx, c, j, "暂不支持按运营商查询渠道状态。", nil, 1)
	}
	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	report, err := provider.ChannelStatusFiltered(queryCtx, platform, s.channelStatusRenderer != nil)
	cancel()
	if err != nil || report == nil {
		text := "渠道状态查询失败，请稍后重试。"
		switch {
		case errors.Is(err, ErrChannelStatusDisabled):
			text = "渠道监控未开启。"
		case errors.Is(err, ErrChannelStatusUnsupported):
			text = "被动监控未开启。"
		}
		return s.send(ctx, c, j, text, nil, 1)
	}
	return s.sendChannelStatusCard(ctx, c, j, report)
}

func formatChannelStatus(report *ChannelStatusReport) []string {
	updated := "暂无数据"
	if !report.UpdatedAt.IsZero() {
		updated = report.UpdatedAt.In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02 15:04") + "（北京时间）"
	}
	header := "📊 **渠道状态**"
	if report.Platform != "" {
		header += " · " + channelStatusPlatform(report.Platform)
	}
	header += " · 近 90 分钟\n更新：" + updated
	if report.Backfilling {
		header += "\n正在补齐数据"
	} else if report.PartialCoverage {
		header += "\n仅覆盖部分时段"
	}
	text := header + "\n\n**整体**\n" + formatChannelStatusMetric(report.Overall, report.ShowThroughput)
	if len(report.Groups) == 0 {
		return []string{text + "\n\n分组：暂无可展示项"}
	}
	var chunks []string
	for i, group := range report.Groups {
		// Names stay on one line and cannot introduce Markdown markup.
		block := fmt.Sprintf("**%d. %s**\n%s", i+1, replyPlainLabel(group.Name), formatChannelStatusMetric(group.Metrics, report.ShowThroughput))
		if utf8.RuneCountInString(text)+utf8.RuneCountInString(block)+2 > 1400 {
			chunks = append(chunks, text)
			text = header + "\n分组（续）"
		}
		text += "\n\n" + block
	}
	return append(chunks, text)
}

func formatChannelStatusMetric(metric ChannelStatusMetric, throughput bool) string {
	if !metric.HasRequests {
		return "暂无请求数据"
	}
	// Do not present sparse traffic as a definitive outage (or perfect health).
	var text string
	if !metric.InsufficientSamples {
		// Match the web dashboard's success KPI, including ignored error categories.
		text = fmt.Sprintf("成功率：%.2f%% · 错误率：%.2f%%", (1-metric.ErrorRate)*100, metric.ErrorRate*100)
	} else {
		text = "成功率/错误率：样本不足"
	}
	if metric.CacheRate == nil {
		text += "\n缓存率：-"
	} else {
		text += fmt.Sprintf("\n缓存率：%.2f%%", *metric.CacheRate*100)
	}
	if metric.TTFTP50Ms == nil {
		text += "\n首 Token 暂无数据"
	} else {
		text += fmt.Sprintf("\n首 Token P50：%.2f 秒", float64(*metric.TTFTP50Ms)/1000)
	}
	if metric.OutputTPS == nil {
		text += " · 输出 TPS：暂无数据"
	} else {
		text += fmt.Sprintf(" · 输出 TPS：%.2f token/s", *metric.OutputTPS)
	}
	if throughput {
		text += fmt.Sprintf("\nRPM：%.2f · 总吞吐：%.2f token/s", metric.RPM, metric.TokensPerSecond)
	}
	return text
}

func channelStatusCommandPlatform(arg string) string {
	platform := strings.ToLower(strings.TrimSpace(arg))
	switch platform {
	case "openai", "anthropic", "gemini", "antigravity", "grok":
		return platform
	case "claude":
		return "anthropic"
	case "google":
		return "gemini"
	default:
		return ""
	}
}
