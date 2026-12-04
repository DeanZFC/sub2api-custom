package qqbot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	recommendationConfigKey  = "qq_bot_recommendation_config"
	recommendationConfigLock = 71427304
	maxRecommendationItems   = 30
)

// RecommendationItem is an operator-curated suggestion. The bot never invents
// model names, prices or capabilities: only enabled items are shown, and price
// or availability must still be checked with the live query commands.
type RecommendationItem struct {
	ID       string `json:"id"`
	Scenario string `json:"scenario"`
	Model    string `json:"model"`
	Note     string `json:"note"`
	Enabled  bool   `json:"enabled"`
}

type RecommendationConfig struct {
	Enabled bool                 `json:"enabled"`
	Intro   string               `json:"intro"`
	Items   []RecommendationItem `json:"items"`
}

func defaultRecommendationConfig() RecommendationConfig {
	return RecommendationConfig{Items: []RecommendationItem{}}
}

func readRecommendationConfig(ctx context.Context, db queryRower) (RecommendationConfig, error) {
	c := defaultRecommendationConfig()
	_, err := readActivityConfig(ctx, db, recommendationConfigKey, &c)
	if c.Items == nil {
		c.Items = []RecommendationItem{}
	}
	return c, err
}

func (s *Service) RecommendationConfig(ctx context.Context) (RecommendationConfig, error) {
	return readRecommendationConfig(ctx, s.db)
}

var recommendationIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func validateRecommendationConfig(c RecommendationConfig) error {
	if utf8.RuneCountInString(strings.TrimSpace(c.Intro)) > 300 {
		return errors.New("推荐说明最多 300 个字符")
	}
	if len(c.Items) > maxRecommendationItems {
		return errors.New("模型推荐最多 30 条")
	}
	seen := make(map[string]bool, len(c.Items))
	enabled := 0
	for i := range c.Items {
		item := &c.Items[i]
		item.ID = strings.TrimSpace(item.ID)
		item.Scenario = strings.TrimSpace(item.Scenario)
		item.Model = strings.TrimSpace(item.Model)
		item.Note = strings.TrimSpace(item.Note)
		if !recommendationIDPattern.MatchString(item.ID) {
			return errors.New("推荐条目标识须为 1～64 位字母、数字、下划线或短横线")
		}
		if seen[item.ID] {
			return errors.New("推荐条目标识重复")
		}
		seen[item.ID] = true
		if item.Scenario == "" || utf8.RuneCountInString(item.Scenario) > 40 {
			return errors.New("推荐场景需为 1～40 个字符")
		}
		if item.Model == "" || utf8.RuneCountInString(item.Model) > 200 || strings.IndexFunc(item.Model, unicode.IsControl) >= 0 {
			return errors.New("推荐模型名需为 1～200 个字符，且不能包含控制字符")
		}
		if utf8.RuneCountInString(item.Note) > 200 {
			return errors.New("推荐说明最多 200 个字符")
		}
		if item.Enabled {
			enabled++
		}
	}
	if c.Enabled && enabled == 0 {
		return errors.New("开启模型推荐时，至少需要一条启用的推荐")
	}
	return nil
}

func (s *Service) SaveRecommendationConfig(ctx context.Context, c RecommendationConfig) error {
	if err := validateRecommendationConfig(c); err != nil {
		return err
	}
	if c.Items == nil {
		c.Items = []RecommendationItem{}
	}
	return s.saveActivityConfig(ctx, recommendationConfigKey, recommendationConfigLock, c)
}

func enabledRecommendations(c RecommendationConfig) []RecommendationItem {
	items := make([]RecommendationItem, 0, len(c.Items))
	for _, item := range c.Items {
		if item.Enabled {
			items = append(items, item)
		}
	}
	return items
}

func recommendationMatches(item RecommendationItem, query string) bool {
	haystack := strings.ToLower(item.Scenario + " " + item.Model + " " + item.Note)
	for _, token := range strings.Fields(strings.ToLower(query)) {
		if token != "" && strings.Contains(haystack, token) {
			return true
		}
	}
	return false
}

func recommendationSections(c RecommendationConfig, arg string) []replySection {
	if !c.Enabled {
		return []replySection{{Lines: []string{
			"模型推荐尚未开启。",
			"可发送「价格 模型名」查询价格，或发送「渠道状态 运营商」查看分组情况。",
		}}}
	}
	items := enabledRecommendations(c)
	if len(items) == 0 {
		return []replySection{{Lines: []string{
			"暂未配置可推荐的模型。",
			"可发送「价格 模型名」查询价格，或联系管理员。",
		}}}
	}
	query := strings.TrimSpace(arg)
	if query != "" {
		if utf8.RuneCountInString(query) > 100 {
			query = string([]rune(query)[:100])
		}
		matched := make([]RecommendationItem, 0, len(items))
		for _, item := range items {
			if recommendationMatches(item, query) {
				matched = append(matched, item)
			}
		}
		if len(matched) == 0 {
			if topic := recommendationTopicFromText(query); topic != "" {
				for _, item := range items {
					if recommendationMatches(item, topic) {
						matched = append(matched, item)
					}
				}
			}
		}
		if len(matched) == 0 {
			return []replySection{{Title: "没有找到匹配的推荐", Lines: []string{
				"发送「推荐」查看全部推荐。",
				"发送「价格 模型名」查询具体价格。",
			}}}
		}
		items = matched
	}
	sections := []replySection{}
	if intro := strings.TrimSpace(c.Intro); intro != "" {
		sections = append(sections, replySection{Lines: []string{replyPlainLabel(intro)}})
	}
	for i, item := range items {
		section := replySection{Lines: []string{renderItem(replyPlainLabel(item.Scenario), replyPlainLabel(item.Model))}}
		if i == 0 {
			section.Title = "推荐"
		}
		if item.Note != "" {
			section.Lines = append(section.Lines, "　"+replyPlainLabel(item.Note))
		}
		sections = append(sections, section)
	}
	return append(sections, replySection{Title: "说明", Lines: []string{
		"推荐由管理员维护；价格与可用性以「价格 模型名」「渠道状态 运营商」为准。",
		"发送「推荐 场景」可按场景筛选。",
	}})
}

func recommendationText(c RecommendationConfig, arg string) string {
	return renderReply("模型推荐", recommendationSections(c, arg)...)
}

const recommendationUsage = "用法：推荐 [场景] [页码]，例如：推荐 2、推荐 代码 2"

var recommendationPageToken = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)

func recommendationArguments(arg string) (string, int, bool) {
	fields := strings.Fields(arg)
	page := 1
	if len(fields) > 0 && recommendationPageToken.MatchString(fields[len(fields)-1]) {
		var ok bool
		page, ok = commandPageNumber(fields[len(fields)-1])
		if !ok {
			return "", 0, false
		}
		fields = fields[:len(fields)-1]
	}
	query := strings.Join(fields, " ")
	if utf8.RuneCountInString(query) > 100 {
		return "", 0, false
	}
	return query, page, true
}

// Each section is an indivisible recommendation or a bounded intro/footer.
// Measure escaped and normalized Markdown, including the actual QQ mention,
// before packing, so the generic sender never needs to truncate a valid item.
func recommendationChunks(c RecommendationConfig, query string, j *Job) []string {
	budget := 1800
	// Use the same budget with and without an explicit @, keeping page contents
	// stable when a member changes how they address the next page request.
	if j.MemberID != "" && !j.SuppressMention {
		budget -= utf8.RuneCountInString(`<qqbot-at-user id="` + html.EscapeString(j.MemberID) + `" />` + "\n")
	}
	heading := "## 模型推荐"
	sections := recommendationSections(c, query)
	for _, section := range sections {
		if utf8.RuneCountInString(heading)+2+utf8.RuneCountInString(normalizeReplyLineBreaks(renderReply("", section))) > budget {
			// A highly escaped member ID can consume more space than a complete
			// valid item. Omit the optional mention rather than cut that item.
			j.SuppressMention = true
			budget = 1800
			break
		}
	}
	chunks := []string{}
	current := heading
	for _, section := range sections {
		block := normalizeReplyLineBreaks(renderReply("", section))
		if current != heading && utf8.RuneCountInString(current)+2+utf8.RuneCountInString(block) > budget {
			chunks = append(chunks, current)
			current = heading
		}
		current += "\n\n" + block
	}
	return append(chunks, current)
}

func (s *Service) sendRecommendations(ctx context.Context, c Config, j Job, arg string) error {
	query, page, ok := recommendationArguments(arg)
	if !ok {
		return s.send(ctx, c, j, recommendationUsage, nil, 1)
	}
	cfg, err := s.RecommendationConfig(ctx)
	if err != nil {
		return s.send(ctx, c, j, "模型推荐暂时不可用，请稍后重试。", nil, 1)
	}
	chunks := recommendationChunks(cfg, query, &j)
	// Reserve the fifth passive reply for navigation only when pagination is
	// needed. A full-length item plus navigation might not fit one QQ message.
	perPage, pages := 5, 1
	if len(chunks) > perPage {
		perPage = 4
		pages = (len(chunks) + perPage - 1) / perPage
	}
	command := "推荐"
	if query != "" {
		command += " " + query
	}
	if page > pages {
		return s.send(ctx, c, j, fmt.Sprintf("共 %d 页，请发送「%s 页码」。", pages, replyPlainLabel(command)), nil, 1)
	}
	start, end := (page-1)*perPage, min(page*perPage, len(chunks))
	for i := start; i < end; i++ {
		if err := s.sendFormatted(ctx, c, j, chunks[i], nil, i-start+1); err != nil {
			return err
		}
	}
	if pages == 1 {
		return nil
	}
	text := fmt.Sprintf("第 %d/%d 页", page, pages)
	buttons := []keyboardButton{}
	for _, dest := range []int{page - 1, page + 1} {
		if dest < 1 || dest > pages {
			continue
		}
		label := "下一页"
		if dest < page {
			label = "上一页"
		}
		jump := command + " " + strconv.Itoa(dest)
		text += "\n" + label + "：" + replyPlainLabel(jump)
		buttons = append(buttons, helpCommandButton(label, jump, jump))
	}
	return s.sendFormattedWithKeyboard(ctx, c, j, text, nil, end-start+1, helpKeyboard(buttons))
}
