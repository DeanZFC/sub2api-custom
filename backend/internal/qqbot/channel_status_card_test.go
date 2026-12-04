package qqbot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type channelStatusRendererFunc func(context.Context, string) ([]byte, error)

func (f channelStatusRendererFunc) RenderChannelStatus(ctx context.Context, html string) ([]byte, error) {
	return f(ctx, html)
}

func TestChannelStatusCardEscapesLabelsAndPreservesMissingSamples(t *testing.T) {
	report := channelStatusFixture()
	report.Groups[0].Name = `<script>alert('private')</script>`
	report.Groups[0].Metrics.InsufficientSamples = true
	report.Groups[0].Models = []ChannelStatusModel{{Name: `<img src="https://invalid.test/">`, Metrics: report.Groups[0].Metrics}}
	html, err := renderChannelStatusCardHTML(makeChannelStatusCardView(report))
	require.NoError(t, err)
	require.NotContains(t, html, "<script>")
	require.NotContains(t, html, `<img src=`)
	require.Contains(t, html, "&lt;script&gt;")
	require.Contains(t, html, "样本不足")
	require.Contains(t, html, "暂无请求数据")
	require.NotContains(t, html, "总吞吐")
	require.Equal(t, "—", channelStatusCardMetric(ChannelStatusMetric{}, "success"))
	require.Equal(t, "—", channelStatusCardMetric(ChannelStatusMetric{HasRequests: true}, "cache"))
	zero := 0.0
	require.Equal(t, "0.0%", channelStatusCardMetric(ChannelStatusMetric{HasRequests: true, CacheRate: &zero}, "cache"))
	require.Equal(t, "0.0%", channelStatusCardMetric(ChannelStatusMetric{HasRequests: true, ErrorRate: 1}, "success"))
}

func TestChannelStatusCardKeepsAllGroupsAndModelsInOneImage(t *testing.T) {
	report := channelStatusFixture()
	report.Groups = nil
	for i := 0; i < 10; i++ {
		group := ChannelStatusGroup{Name: fmt.Sprintf("group-%02d", i), Platform: "openai", Metrics: report.Overall}
		for n := 0; n < 9; n++ {
			group.Models = append(group.Models, ChannelStatusModel{Name: fmt.Sprintf("model-%02d-%02d", i, n), Metrics: report.Overall})
		}
		report.Groups = append(report.Groups, group)
	}
	data := makeChannelStatusCardView(report)
	require.Len(t, data.Cards, 10)
	html, err := renderChannelStatusCardHTML(data)
	require.NoError(t, err)
	for _, group := range report.Groups {
		require.Equal(t, 1, strings.Count(html, group.Name))
		for _, model := range group.Models {
			require.Equal(t, 1, strings.Count(html, model.Name))
		}
	}
}

func TestChannelStatusCommandRejectsMissingOrExtraArguments(t *testing.T) {
	s, replies := channelStatusSender(t, 0)
	p := &filteredChannelStatusProvider{report: channelStatusFixture()}
	s.SetChannelStatusProvider(p)
	s.SetChannelStatusRenderer(channelStatusRendererFunc(func(context.Context, string) ([]byte, error) {
		t.Fatal("invalid command reached renderer")
		return nil, nil
	}))
	for _, arg := range []string{"", "  ", "文字", "图片", "OpenAI 文字", "图片 OpenAI", "OpenAI 图片", "OpenAI Gemini", "openai 文字 图片", "OpenAI 2", "24h", "Unknown"} {
		j := Job{GroupID: "group", MessageID: "query", CreatedAt: time.Now()}
		require.NoError(t, s.message(context.Background(), DefaultConfig(), &j, Event{Content: "渠道状态 " + arg}))
		reply := (*replies)[len(*replies)-1]
		require.Equal(t, 2, reply.MsgType, arg)
		require.Contains(t, reply.Content, "用法：渠道状态 运营商", arg)
		require.Contains(t, reply.Content, "示例：渠道状态 OpenAI", arg)
		require.Empty(t, p.platform, arg)
	}
}

func TestChannelStatusCardUploadsAndSendsPassiveImage(t *testing.T) {
	for _, scenario := range []string{"success", "upload failed", "invalid upload", "image rejected", "delivery unknown"} {
		t.Run(scenario, func(t *testing.T) {
			var messages []map[string]any
			uploads := 0
			png := []byte("image-fixture")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/token":
					_, _ = w.Write([]byte(`{"access_token":"test","expires_in":7200}`))
				case "/v2/groups/group/files":
					uploads++
					var input map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&input))
					require.Equal(t, base64.StdEncoding.EncodeToString(png), input["file_data"])
					require.Equal(t, false, input["srv_send_msg"])
					switch scenario {
					case "upload failed":
						w.WriteHeader(http.StatusBadGateway)
					case "invalid upload":
						_, _ = w.Write([]byte(`{}`))
					default:
						_, _ = w.Write([]byte(`{"file_info":"uploaded"}`))
					}
				case "/v2/groups/group/messages":
					var body map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					messages = append(messages, body)
					if scenario == "delivery unknown" {
						panic(http.ErrAbortHandler)
					}
					if scenario == "image rejected" && body["msg_type"] == float64(7) {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					_, _ = w.Write([]byte(`{"id":"sent"}`))
				default:
					t.Errorf("unexpected endpoint %s", r.URL.Path)
				}
			}))
			defer server.Close()
			s := New(nil, nil, false, nil)
			s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
			s.SetChannelStatusProvider(&filteredChannelStatusProvider{report: channelStatusFixture()})
			s.SetChannelStatusRenderer(channelStatusRendererFunc(func(_ context.Context, html string) ([]byte, error) {
				require.Contains(t, html, "OpenAI 标准组")
				require.NotContains(t, html, "文字版")
				return png, nil
			}))
			j := Job{EventType: groupMessageCreate, GroupID: "group", MemberID: "member", MessageID: "query", CreatedAt: time.Now()}
			err := s.message(context.Background(), DefaultConfig(), &j, Event{Content: "渠道状态 OpenAI"})
			require.Equal(t, 1, uploads)
			if scenario == "delivery unknown" {
				require.Error(t, err)
				require.Len(t, messages, 1)
				return
			}
			require.NoError(t, err)
			require.NotEmpty(t, messages)
			require.Equal(t, "query", messages[0]["msg_id"])
			require.EqualValues(t, 1, messages[0]["msg_seq"])
			switch scenario {
			case "success":
				require.Len(t, messages, 1)
				require.EqualValues(t, 7, messages[0]["msg_type"])
				require.Equal(t, "uploaded", messages[0]["media"].(map[string]any)["file_info"])
				return
			case "image rejected":
				require.Len(t, messages, 2)
				require.EqualValues(t, 7, messages[0]["msg_type"])
				require.EqualValues(t, 2, messages[1]["msg_seq"])
			default:
				require.Len(t, messages, 1)
			}
			fallback := messages[len(messages)-1]
			require.EqualValues(t, 2, fallback["msg_type"])
			text := fallback["markdown"].(map[string]any)["content"].(string)
			require.Contains(t, text, "图片暂不可用")
			require.Contains(t, text, "OpenAI 标准组")
		})
	}
}

type filteredChannelStatusProvider struct {
	platform string
	cards    bool
	report   *ChannelStatusReport
}

func (p *filteredChannelStatusProvider) ChannelStatus(context.Context) (*ChannelStatusReport, error) {
	return p.report, nil
}
func (p *filteredChannelStatusProvider) ChannelStatusFiltered(_ context.Context, platform string, cards bool) (*ChannelStatusReport, error) {
	p.platform, p.cards = platform, cards
	copy := *p.report
	copy.Platform = platform
	return &copy, nil
}

func TestChannelStatusPlatformMatchingIsCaseInsensitive(t *testing.T) {
	for _, name := range []string{"OpenAI", "openai", "OPENAI", "oPeNaI"} {
		t.Run(name, func(t *testing.T) {
			s, replies := channelStatusSender(t, 0)
			p := &filteredChannelStatusProvider{report: channelStatusFixture()}
			s.SetChannelStatusProvider(p)
			rendered := false
			s.SetChannelStatusRenderer(channelStatusRendererFunc(func(_ context.Context, html string) ([]byte, error) {
				rendered = true
				require.Contains(t, html, "渠道状态 · OpenAI")
				return nil, errors.New("offline")
			}))
			j := Job{GroupID: "group", MessageID: "query", CreatedAt: time.Now()}
			require.NoError(t, s.sendChannelStatus(context.Background(), DefaultConfig(), j, name))
			require.True(t, rendered)
			require.Equal(t, "openai", p.platform)
			require.True(t, p.cards)
			require.Contains(t, (*replies)[0].Content, "OpenAI")
		})
	}
	for name, platform := range map[string]string{
		"Claude": "anthropic", "Anthropic": "anthropic", "Gemini": "gemini",
		" GOOGLE ": "gemini", "Antigravity": "antigravity", "Grok": "grok",
	} {
		require.Equal(t, platform, channelStatusCommandPlatform(name))
	}
}
