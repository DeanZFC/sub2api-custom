package qqbot

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"strings"
	"time"
)

type ChannelStatusRenderer interface {
	RenderChannelStatus(context.Context, string) ([]byte, error)
}

func (s *Service) SetChannelStatusRenderer(renderer ChannelStatusRenderer) {
	s.channelStatusRenderer = renderer
}

type ChannelStatusFilteredProvider interface {
	ChannelStatusFiltered(context.Context, string, bool) (*ChannelStatusReport, error)
}

//go:embed channel_status_card.html
var channelStatusCardHTML string

var channelStatusCardTemplate = template.Must(template.New("channel-status").Funcs(template.FuncMap{
	"metric":      channelStatusCardMetric,
	"health":      channelStatusHealthLabel,
	"healthClass": channelStatusHealthClass,
	"platform":    channelStatusPlatform,
	"rate": func(rate *float64) string {
		if rate == nil {
			return ""
		}
		return fmt.Sprintf("倍率 %g×", *rate)
	},
}).Parse(channelStatusCardHTML))

type channelStatusCardView struct {
	Report  *ChannelStatusReport
	Updated string
	Scope   string
	Cards   []ChannelStatusGroup
}

func makeChannelStatusCardView(report *ChannelStatusReport) channelStatusCardView {
	result := channelStatusCardView{Report: report, Updated: "暂无数据", Scope: "全部运营商", Cards: report.Groups}
	if report.Platform != "" {
		result.Scope = channelStatusPlatform(report.Platform)
	}
	if !report.UpdatedAt.IsZero() {
		result.Updated = report.UpdatedAt.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02 15:04")
	}
	return result
}

func renderChannelStatusCardHTML(page channelStatusCardView) (string, error) {
	var out bytes.Buffer
	err := channelStatusCardTemplate.Execute(&out, page)
	return out.String(), err
}

func (s *Service) renderChannelStatusImage(ctx context.Context, data channelStatusCardView) []byte {
	if s.channelStatusRenderer == nil {
		return nil
	}
	html, err := renderChannelStatusCardHTML(data)
	if err != nil {
		return nil
	}
	renderCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	image, err := s.channelStatusRenderer.RenderChannelStatus(renderCtx, html)
	if err != nil {
		return nil
	}
	return image
}

func (s *Service) sendChannelStatusCard(ctx context.Context, c Config, j Job, report *ChannelStatusReport) error {
	data := makeChannelStatusCardView(report)
	seq := 1
	if image := s.renderChannelStatusImage(ctx, data); len(image) > 0 {
		err := s.send(ctx, c, j, channelStatusCardText(data), image, seq)
		var rejected *qqRequestError
		switch {
		case errors.Is(err, errGroupImageUpload):
			// Uploads do not publish a message or consume its sequence.
		case errors.As(err, &rejected):
			seq++
		default:
			// Also covers success, unconfirmed delivery and post-send errors.
			return err
		}
	}
	blocks := formatChannelStatus(report)
	blocks[0] = "图片暂不可用，已切换文字版。\n\n" + blocks[0]
	return s.sendQueryBlocks(ctx, c, j, blocks, seq, channelOverflowHint, false)
}

func channelStatusCardText(page channelStatusCardView) string {
	var blocks []string
	blocks = append(blocks, "**整体**\n"+formatChannelStatusMetric(page.Report.Overall, page.Report.ShowThroughput))
	if page.Report.Backfilling {
		blocks = append(blocks, "正在补齐数据")
	} else if page.Report.PartialCoverage {
		blocks = append(blocks, "仅覆盖部分时段")
	}
	for _, card := range page.Cards {
		blocks = append(blocks, "**"+replyPlainLabel(card.Name)+"**\n"+formatChannelStatusMetric(card.Metrics, page.Report.ShowThroughput))
		for _, model := range card.Models {
			blocks = append(blocks, replyPlainLabel(model.Name)+"\n"+formatChannelStatusMetric(model.Metrics, page.Report.ShowThroughput))
		}
	}
	if len(page.Cards) == 0 {
		blocks = append(blocks, "分组：暂无可展示项")
	}
	return strings.Join(blocks, "\n\n")
}

func channelStatusCardMetric(m ChannelStatusMetric, kind string) string {
	if !m.HasRequests {
		return "—"
	}
	switch kind {
	case "success":
		if m.InsufficientSamples {
			return "样本不足"
		}
		return fmt.Sprintf("%.1f%%", (1-m.ErrorRate)*100)
	case "error":
		if m.InsufficientSamples {
			return "样本不足"
		}
		return fmt.Sprintf("%.1f%%", m.ErrorRate*100)
	case "cache":
		if m.CacheRate != nil {
			return fmt.Sprintf("%.1f%%", *m.CacheRate*100)
		}
	case "ttft":
		if m.TTFTP50Ms != nil {
			return fmt.Sprintf("%.1fs", float64(*m.TTFTP50Ms)/1000)
		}
	case "tps":
		if m.OutputTPS != nil {
			return fmt.Sprintf("%.1f", *m.OutputTPS)
		}
	case "rpm":
		return fmt.Sprintf("%.1f", m.RPM)
	case "throughput":
		return fmt.Sprintf("%.1f", m.TokensPerSecond)
	}
	return "—"
}

func channelStatusHealthLabel(health string) string {
	switch health {
	case "healthy":
		return "健康"
	case "warning":
		return "波动"
	case "critical":
		return "异常"
	default:
		return "待判定"
	}
}

func channelStatusHealthClass(health string) string {
	switch health {
	case "healthy", "warning", "critical":
		return health
	}
	return "unknown"
}

func channelStatusPlatform(platform string) string {
	switch platform {
	case "openai":
		return "OpenAI"
	case "anthropic":
		return "Claude"
	case "gemini":
		return "Gemini"
	case "antigravity":
		return "Antigravity"
	default:
		return platform
	}
}
