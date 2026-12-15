package qqbot

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Only a single revision of public document vectors is kept in process. Never
// cache user queries. Concurrent refreshes for that revision share the result.
type assistantVectorIndex struct {
	mu       sync.RWMutex
	revision string
	vectors  [][]float64
	flight   singleflight.Group
}

func (s *Service) assistantEmbeddings(ctx context.Context, c Config, inputs []string) ([][]float64, error) {
	body := map[string]any{"model": c.Assistant.EmbeddingModel, "input": inputs, "encoding_format": "float"}
	raw, _, err := s.request(ctx, "POST", endpoint(c.BaseURL, "/embeddings"), c.APIKey, body, 16<<20)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	bad := errors.New("知识向量响应无效")
	if json.Unmarshal(raw, &response) != nil || len(response.Data) != len(inputs) {
		return nil, bad
	}
	vectors := make([][]float64, len(inputs))
	for _, item := range response.Data {
		if item.Index < 0 || item.Index >= len(inputs) || vectors[item.Index] != nil || len(item.Embedding) == 0 || len(item.Embedding) > 8192 || len(item.Embedding) != len(response.Data[0].Embedding) {
			return nil, bad
		}
		var norm float64
		for _, v := range item.Embedding {
			norm += v * v
		}
		if norm <= 0 || math.IsInf(norm, 0) || math.IsNaN(norm) {
			return nil, bad
		}
		norm = math.Sqrt(norm)
		for i := range item.Embedding {
			item.Embedding[i] /= norm
		}
		vectors[item.Index] = item.Embedding
	}
	return vectors, nil
}

func (s *Service) assistantIndex(ctx context.Context, c Config, items []SiteKnowledgeEntry) ([][]float64, error) {
	idx := &s.knowledgeIndex
	inputs := make([]string, len(items))
	for i, e := range items {
		inputs[i] = limitText(redactAssistantText(strings.Join([]string{e.Title, e.Category, strings.Join(e.Keywords, " "), e.Content}, "\n")), 600)
	}
	raw, _ := json.Marshal([]any{c.AppID, c.BaseURL, c.Assistant.EmbeddingModel, inputs})
	key := codeHash(string(raw))
	idx.mu.RLock()
	cache, ok := idx.vectors, idx.revision == key
	idx.mu.RUnlock()
	if ok {
		return cache, nil
	}
	result, err, _ := idx.flight.Do(key, func() (any, error) {
		values, e := s.assistantEmbeddings(ctx, c, inputs)
		if e != nil {
			return nil, e
		}
		idx.mu.Lock()
		idx.revision, idx.vectors = key, values
		idx.mu.Unlock()
		return values, nil
	})
	if err != nil {
		return nil, err
	}
	return result.([][]float64), nil
}

func (s *Service) assistantKnowledge(ctx context.Context, c Config, question string) ([]SiteKnowledgeEntry, string) {
	lexical := selectSiteKnowledgeEntries(c.SiteKnowledge, question, false)
	if !c.SiteKnowledge.Enabled || c.Assistant.EmbeddingModel == "" || len(c.SiteKnowledge.Entries) == 0 || strings.TrimSpace(question) == "" || privateCommandText(question, c.CustomCommands...) {
		return lexical, "local"
	}
	var items []SiteKnowledgeEntry
	for _, e := range c.SiteKnowledge.Entries {
		if e.Enabled && e.Title != "" && e.Content != "" {
			items = append(items, e)
		}
	}
	if len(items) == 0 {
		return lexical, "local"
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	vectors, err := s.assistantIndex(ctx, c, items)
	if err != nil {
		return lexical, "local_fallback"
	}
	query, err := s.assistantEmbeddings(ctx, c, []string{limitText(redactAssistantText(question), 600)})
	if err != nil || len(query[0]) != len(vectors[0]) {
		return lexical, "local_fallback"
	}
	type rank struct {
		entry SiteKnowledgeEntry
		score float64
	}
	var ranks []rank
	for i, row := range vectors {
		score := 0.0
		for k, v := range row {
			score += v * query[0][k]
		}
		for n, match := range lexical {
			if match.ID == items[i].ID {
				score = math.Max(0.55, score) + 0.25/float64(n+1)
				break
			}
		}
		if score >= 0.55 {
			ranks = append(ranks, rank{items[i], score})
		}
	}
	sort.SliceStable(ranks, func(i, j int) bool { return ranks[i].score > ranks[j].score })
	var selected []SiteKnowledgeEntry
	for _, r := range ranks[:min(len(ranks), maxKnowledgeMatches)] {
		selected = append(selected, r.entry)
	}
	return selected, "hybrid"
}

func retrievalQuestion(question string, messages []Message) string {
	if !continuesConversation(question) {
		return question
	}
	// Look through a bounded chain of short answers ("第二个", "还是不行")
	// to recover the subject. Do not carry an answer or private data into retrieval.
	parts := []string{question}
	for i := len(messages) - 1; i >= 0 && len(parts) < 4; i-- {
		if messages[i].Role != "user" {
			continue
		}
		var entry groupHistoryEntry
		if json.Unmarshal([]byte(messages[i].Content), &entry) != nil || entry.Text == "" || privateCommandText(entry.Text) {
			break
		}
		parts = append(parts, limitText(entry.Text, 160))
		if !continuesConversation(entry.Text) {
			break
		}
	}
	return strings.Join(parts, "\n")
}

// Limit material placed in a single prompt, independently of library capacity.
func boundedKnowledgeEntries(entries []SiteKnowledgeEntry, question string) []SiteKnowledgeEntry {
	if len(entries) == 0 {
		return nil
	}
	result := make([]SiteKnowledgeEntry, 0, len(entries))
	budget := 7200
	for _, entry := range entries {
		space := min(budget, 2400)
		if space <= 0 {
			break
		}
		content := []rune(entry.Content)
		start := 0
		if len(content) > space {
			// Keep the passage containing a matched term, including a small lead-in.
			for _, word := range strings.FieldsFunc(question, func(r rune) bool { return strings.ContainsRune(" \n,，。？！?！:：", r) }) {
				if len([]rune(word)) < 2 {
					continue
				}
				pos := strings.Index(strings.ToLower(entry.Content), strings.ToLower(word))
				if pos >= 0 {
					start = min(len(content)-space, max(0, len([]rune(strings.ToLower(entry.Content)[:pos]))-180))
					break
				}
			}
		}
		entry.Content = limitText(string(content[start:]), space)
		budget -= len([]rune(entry.Content))
		result = append(result, entry)
	}
	return result
}

func (s *Service) assistantContext(ctx context.Context, c Config, j Job, question string, prior []Message) ([]Message, []KnowledgeSource, string) {
	historyConfig := c
	historyConfig.SiteKnowledge = SiteKnowledgeConfig{}
	messages := append(s.loadHistory(ctx, historyConfig, j, false), prior...)
	messages = conversationMessages(question, messages, j)
	retrieval := retrievalQuestion(question, messages)
	entries, mode := s.assistantKnowledge(ctx, c, retrieval)
	entries = boundedKnowledgeEntries(entries, retrieval)
	sources := make([]KnowledgeSource, 0, len(entries))
	for _, e := range entries {
		sources = append(sources, KnowledgeSource{ID: e.ID, Title: e.Title, URL: e.URL, UpdatedAt: e.UpdatedAt})
	}
	if message, ok := siteKnowledgeMessageWithEntries(c.SiteKnowledge, entries); ok {
		messages = insertAssistantContext(messages, message)
	}
	return messages, sources, mode
}

// Prefer explicit titles and tags. Body terms and equivalent expressions are
// weaker signals, useful for questions that use different words from the docs.
func knowledgeBodyScore(question string, e SiteKnowledgeEntry) int {
	if question == "" {
		return 0
	}
	body := strings.ToLower(e.Content)
	all := strings.ToLower(e.Title+" "+e.Category+" "+strings.Join(e.Keywords, " ")) + " " + body
	score := 0
	for _, terms := range [][]string{
		{"充值", "充钱", "支付方式", "付款方式", "怎么付款", "加余额"},
		{"没到账", "未到账", "没有到账", "没有入账", "充值异常"},
		{"绑定", "关联账号", "关联账户", "绑定码", "关联qq"},
		{"密钥", "api key", "apikey", "api_key", "访问令牌"},
		{"接入地址", "接口地址", "base url", "base_url", "反代地址", "api地址"},
		{"限流", "并发限制", "请求过多", "访问太频繁", "429"},
		{"计费", "如何收费", "价格说明", "定价", "收费规则"},
		{"私发", "私聊", "私信", "添加好友"},
		{"上下文", "对话历史", "历史消息", "长文本"},
		{"人工支持", "人工客服", "联系客服", "售后服务"},
	} {
		if containsWord(question, terms) && containsWord(all, terms) {
			score += 4
		}
	}
	for _, word := range strings.FieldsFunc(question, func(r rune) bool {
		return r > 127 || !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) {
		if len(word) >= 3 && containsKnowledgeWord(body, word) {
			score += 3
		}
	}
	return min(12, score)
}
