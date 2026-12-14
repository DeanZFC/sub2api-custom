package service

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	siwcHistoryThreshold   = 8 << 20
	siwcHistoryOutputLimit = 64 << 10
	siwcHistoryItemLimit   = 16 << 10
	siwcDuplicatePrefix    = "[Duplicate historical tool output"
)

// SavedBytes counts decoded text bytes. It excludes JSON framing and escaping.
type siwcHistoryReduction struct {
	Deduplicated int `json:"deduplicated"`
	Excerpted    int `json:"excerpted"`
	SavedBytes   int `json:"saved_bytes"`
}

// Agent messages become user messages during normalization and can look like
// a new turn even when the current one is still active. If the bounded shape
// inspection stopped early, check the raw item kinds before that conversion.
func siwcHistoryContainsAgent(request map[string]any) bool {
	input, _ := request["input"].([]any)
	if len(input) > siwcHistoryItemLimit {
		return true // Cannot rule out an agent outside the inspection budget.
	}
	for _, raw := range input {
		item, _ := raw.(map[string]any)
		if item["type"] == "agent_message" {
			return true
		}
	}
	return false
}

// Operate only on the private, normalized full history. Keep the first exact
// copy in place so all duplicate markers point backwards to complete data.
// String keys compare the actual bytes and don't copy the tool output.
func reduceSIWCHistory(request map[string]any, bodyBytes int, allowExcerpts bool) (result siwcHistoryReduction) {
	input, _ := request["input"].([]any)
	if bodyBytes < siwcHistoryThreshold || request["previous_response_id"] != nil ||
		request["generate"] == false || len(input) > siwcHistoryItemLimit {
		return result
	}
	outputs := siwcHistoricalOutputs(input)
	first := make(map[string]int, len(outputs))
	retained := make(map[int]bool)
	excerptableBytes := 0
	for _, i := range outputs {
		item := input[i].(map[string]any)
		text := item["output"].(string)
		if source, ok := first[text]; ok {
			marker := fmt.Sprintf("%s, identical to input[%d].output (%d UTF-8 bytes)]", siwcDuplicatePrefix, source, len(text))
			item["output"] = marker
			result.Deduplicated++
			result.SavedBytes += len(text) - len(marker)
			if !retained[source] {
				// Never excerpt the original referenced by a duplicate.
				retained[source] = true
				excerptableBytes -= len(text)
			}
		} else {
			first[text] = i
			excerptableBytes += len(text)
		}
	}
	// Large metadata, attachments and the active turn must never authorize
	// lossy edits to a small history. Work oldest first and stop early.
	if !allowExcerpts {
		return result
	}
	for _, i := range outputs {
		if excerptableBytes < siwcHistoryThreshold {
			break
		}
		item := input[i].(map[string]any)
		text := item["output"].(string)
		if retained[i] || len(text) < siwcHistoryOutputLimit {
			continue
		}
		excerpt := siwcHistoryExcerpt(text)
		item["output"] = excerpt
		result.Excerpted++
		result.SavedBytes += len(text) - len(excerpt)
		excerptableBytes -= len(text)
	}
	return result
}

func siwcHistoricalOutputs(input []any) []int {
	refs := make(map[string]bool)
	start, latestUser := 0, -1
	for i, raw := range input {
		item, _ := raw.(map[string]any)
		switch item["type"] {
		case nil, "message":
			if item["role"] == "user" {
				latestUser = i
			}
		case "item_reference":
			id, _ := item["id"].(string)
			refs[id] = true
		case "compaction", "compaction_summary":
			// The scope of a native summary is opaque. Never infer coverage
			// or make a duplicate point across a compaction boundary.
			start = i + 1
		case "function_call_output", "custom_tool_call_output":
			if text, _ := item["output"].(string); strings.HasPrefix(text, siwcDuplicatePrefix) {
				return nil // Don't excerpt an earlier pass's retained source.
			}
		}
	}
	var outputs []int
	var pending map[string]map[string]any
	confirmed := 0
	for i := start; i <= latestUser; i++ {
		item, _ := input[i].(map[string]any)
		id, _ := item["call_id"].(string)
		switch item["type"] {
		case nil, "message":
			if item["role"] != "user" {
				continue
			}
			// Only a final reply immediately before the next user closes
			// the turn. Further tool steps may precede a steering message.
			if len(outputs) > confirmed && len(pending) == 0 {
				previous, _ := input[i-1].(map[string]any)
				if siwcHistoryFinalReply(previous) {
					confirmed = len(outputs)
				}
			}
			outputs = outputs[:confirmed]
			pending = make(map[string]map[string]any)
		case "function_call", "custom_tool_call":
			if pending != nil && id != "" {
				pending[id] = item
			}
		case "function_call_output", "custom_tool_call_output":
			call := pending[id]
			delete(pending, id)
			if call != nil && siwcHistoryPlainOutput(call, item, refs) {
				outputs = append(outputs, i)
			}
		}
	}
	return outputs
}

func siwcHistoryFinalReply(item map[string]any) bool {
	if item["role"] != "assistant" || (item["type"] != nil && item["type"] != "message") ||
		(item["status"] != nil && item["status"] != "completed") ||
		(item["phase"] != nil && item["phase"] != "final_answer") ||
		(item["status"] != "completed" && item["phase"] != "final_answer") {
		return false
	}
	switch content := item["content"].(type) {
	case string:
		return strings.TrimSpace(content) != ""
	case []any:
		for _, raw := range content {
			part, _ := raw.(map[string]any)
			text, _ := part["text"].(string)
			if part["type"] == "output_text" && strings.TrimSpace(text) != "" {
				return true
			}
		}
	}
	return false
}

func siwcHistoryPlainOutput(call, item map[string]any, refs map[string]bool) bool {
	text, _ := item["output"].(string)
	if len(text) < siwcHistoryOutputLimit {
		return false
	}
	for _, v := range []map[string]any{call, item} {
		id, _ := v["id"].(string)
		if refs[id] || v["encrypted_content"] != nil || v["encrypted_function_args"] != nil ||
			(v["status"] != nil && v["status"] != "completed") {
			return false
		}
	}
	for key := range item {
		switch key {
		case "type", "call_id", "id", "status", "output":
		default:
			return false
		}
	}
	// Be conservative with JSON, XML, data URLs and opaque payloads.
	s := strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if s == "" || strings.IndexByte("{[\"<", s[0]) >= 0 ||
		(len(s) >= 5 && strings.EqualFold(s[:5], "data:")) ||
		strings.Trim(s, "0123456789-+.eE") == "" || strings.Contains(s, "gAAAAA") {
		return false
	}
	return utf8.ValidString(text) && strings.IndexByte(text, 0) == -1 && !strings.Contains(text, "\ufffd")
}

func siwcHistoryExcerpt(text string) string {
	const edge = (siwcHistoryOutputLimit - 128) / 2 // reserve room for the marker
	head, tail := edge, len(text)-edge
	for !utf8.RuneStart(text[head]) {
		head--
	}
	for !utf8.RuneStart(text[tail]) {
		tail++
	}
	marker := fmt.Sprintf("\n[Historical tool output excerpt, %d of %d UTF-8 bytes omitted]\n", tail-head, len(text))
	return text[:head] + marker + text[tail:]
}
