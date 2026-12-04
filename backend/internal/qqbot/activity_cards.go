package qqbot

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"strings"
	"unicode/utf8"
)

//go:embed activity_cards.html
var activityCardHTML string
var activityCardTemplate = template.Must(template.New("activity-card").Funcs(template.FuncMap{
	"plain": func(label string) string { return queryMarkdown.ReplaceAllString(label, "$1") },
}).Parse(activityCardHTML))

// Labels and rewards are already escaped for QQ Markdown by their producers.
// The HTML template converts them back to literal text and escapes HTML itself.
type activityRow struct {
	Section, Name, Detail, Value string
	Percent                      int // -1 when this row has no measurable task progress
	Done                         bool
}

type activityReport struct {
	Command, Title, Subtitle, Footer string
	Rows                             []activityRow
	Notice                           string // Binding, disabled activity or other text-only result.
	Page, Pages                      int
	Boards                           []rankingBoard
}

func (r activityReport) text() string {
	if r.Notice != "" {
		return r.Notice
	}
	var b strings.Builder
	fmt.Fprintf(&b, "**%s**", r.Title)
	if r.Subtitle != "" {
		fmt.Fprint(&b, "\n", r.Subtitle)
	}
	section := ""
	for _, row := range r.Rows {
		if row.Section != section {
			section = row.Section
			fmt.Fprintf(&b, "\n\n**%s**", section)
		}
		if r.Command == "抽奖活动" {
			fmt.Fprintf(&b, "\n%s：%s（%s）", row.Name, row.Detail, row.Value)
			continue
		}
		fmt.Fprintf(&b, "\n\n**%s**\n%s", row.Name, row.Detail)
		if row.Value != "" {
			fmt.Fprint(&b, " · ", row.Value)
		}
	}
	for _, board := range r.Boards {
		fmt.Fprintf(&b, "\n\n**%s**", board.Title)
		for _, row := range board.Rows {
			fmt.Fprintf(&b, "\n%d. %s", row.Rank, replyPlainLabel(row.Email))
		}
		if len(board.Rows) == 0 {
			fmt.Fprint(&b, "\n暂无上榜账号。")
		}
	}
	if r.Footer != "" {
		fmt.Fprint(&b, "\n\n", r.Footer)
	}
	return b.String()
}

// Page boundaries apply to both the image and the text fallback. Keep each
// task/prize intact, including its section when it continues on a new page.
func (r activityReport) pages() []activityReport {
	const maxRows = 6
	base := r
	base.Rows = nil
	page := base
	size := utf8.RuneCountInString(base.text())
	var pages []activityReport
	for _, row := range r.Rows {
		n := utf8.RuneCountInString(row.Section+row.Name+row.Detail+row.Value) + 16
		if len(page.Rows) > 0 && (len(page.Rows) >= maxRows || size+n > 1450) {
			pages = append(pages, page)
			page = base
			size = utf8.RuneCountInString(base.text())
		}
		page.Rows = append(page.Rows, row)
		size += n
	}
	pages = append(pages, page)
	for i := range pages {
		pages[i].Page, pages[i].Pages = i+1, len(pages)
	}
	return pages
}

func (s *Service) sendActivityPage(ctx context.Context, c Config, j Job, report activityReport, arg string) error {
	if report.Notice != "" {
		return s.send(ctx, c, j, report.Notice, nil, 1)
	}
	n, ok := commandPageNumber(arg)
	if !ok {
		return s.send(ctx, c, j, "用法："+report.Command+" [页码]", nil, 1)
	}
	pages := report.pages()
	if n > len(pages) {
		return s.send(ctx, c, j, fmt.Sprintf("共 %d 页，请发送 %s 页码。", len(pages), report.Command), nil, 1)
	}
	page := pages[n-1]
	body := page.text()
	png := s.renderReportCard(ctx, activityCardTemplate, page)
	if page.Pages == 1 {
		return s.send(ctx, c, j, body, png, 1)
	}
	hint := fmt.Sprintf("第 %d/%d 页\n翻页：%s 页码", n, page.Pages, page.Command)
	keyboard := commandPageKeyboard(page.Command, n, page.Pages)
	if len(png) == 0 {
		return s.sendFormattedWithKeyboard(ctx, c, j, normalizeReplyLineBreaks(body+"\n\n"+hint), nil, 1, keyboard)
	}
	// QQ accepts a keyboard on Markdown messages, so send it after the image.
	if err := s.send(ctx, c, j, body, png, 1); err != nil {
		return err
	}
	return s.sendFormattedWithKeyboard(ctx, c, j, normalizeReplyLineBreaks(hint), nil, 2, keyboard)
}
