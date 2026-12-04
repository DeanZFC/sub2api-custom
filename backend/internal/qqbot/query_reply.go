package qqbot

import (
	"context"
	"html/template"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	priceOverflowHint   = "报价较多，更多档位请在网站查看。"
	channelOverflowHint = "分组较多，更多明细请在网站查看。"
)

var queryMarkdown = regexp.MustCompile(`\\(.)|\*\*`)

var queryDetailsTemplate = template.Must(template.New("query-details").Funcs(template.FuncMap{
	"plain": func(block string) string { return queryMarkdown.ReplaceAllString(block, "$1") },
}).Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><style>
*{box-sizing:border-box}body{margin:0;padding:32px;background:#f1f5f7;color:#172033;font:20px/1.5 sans-serif}
main{display:grid;grid-template-columns:repeat(auto-fit,minmax(400px,1fr));align-items:start;gap:16px}
article{padding:20px;background:white;border-radius:12px;white-space:pre-wrap;overflow-wrap:anywhere}
article:only-child{font-size:28px}
</style><main>{{range .}}<article>{{plain .}}</article>{{end}}</main></html>`))

// Pack complete provider blocks into QQ's remaining passive replies. Reserve
// the last slot for the remaining detail if it exceeds the text budget.
func (s *Service) sendQueryBlocks(ctx context.Context, c Config, j Job, blocks []string, seq int, overflowHint string, allowImage bool) error {
	const width = 1500 // Leave room for QQ's mention prefix and an overflow notice.
	for len(blocks) > 0 {
		n, size := 0, 0
		for n < len(blocks) {
			next := utf8.RuneCountInString(blocks[n])
			if n > 0 {
				next += 2
			}
			if size+next > width {
				break
			}
			size += next
			n++
		}
		text := strings.Join(blocks[:n], "\n\n")
		if n == 0 || (seq == 5 && n < len(blocks)) {
			if allowImage {
				if png := s.renderReportCard(ctx, queryDetailsTemplate, blocks); len(png) > 0 {
					return s.send(ctx, c, j, strings.Join(blocks, "\n\n"), png, seq)
				}
			}
			return s.send(ctx, c, j, strings.TrimSpace(text+"\n\n"+overflowHint), nil, seq)
		}
		if err := s.send(ctx, c, j, text, nil, seq); err != nil {
			return err
		}
		seq++
		blocks = blocks[n:]
	}
	return nil
}
