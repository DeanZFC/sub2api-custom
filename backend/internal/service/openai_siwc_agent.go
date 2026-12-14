package service

import (
	"regexp"
	"strings"
	"unicode"
)

// The chat bridge can skip unknown parts. SIWC must preserve the whole turn
// or reject it, including when an opaque part follows readable text.
func siwcAgentMessageText(item map[string]any) (string, bool) {
	for key, value := range item {
		switch key {
		case "type", "content":
		case "id", "author", "recipient", "role":
			if _, ok := value.(string); !ok {
				return "", false
			}
		default:
			return "", false
		}
	}
	if text, ok := item["content"].(string); ok {
		return text, strings.TrimSpace(text) != ""
	}
	parts, _ := item["content"].([]any)
	// Codex multi_agent_v2 on custom providers (#6887) can put a plaintext
	// task in an encrypted_content field after a separate input_text header.
	if len(parts) == 2 {
		first, _ := parts[0].(map[string]any)
		last, _ := parts[1].(map[string]any)
		if last["type"] == "encrypted_content" {
			header, _ := first["text"].(string)
			payload, _ := last["encrypted_content"].(string)
			if len(first) != 2 || first["type"] != "input_text" || len(last) != 2 ||
				!siwcPlainAgentPayload(item, header, payload) {
				return "", false
			}
			return header + payload, true
		}
	}
	var text strings.Builder
	for _, raw := range parts {
		part, _ := raw.(map[string]any)
		value, ok := part["text"].(string)
		if len(part) != 2 || !ok {
			return "", false
		}
		switch part["type"] {
		case "input_text", "output_text", "text":
			text.WriteString(value)
		default:
			return "", false
		}
	}
	return text.String(), strings.TrimSpace(text.String()) != ""
}

var (
	siwcAgentEnvelope = regexp.MustCompile(`^Message Type: (?:NEW_TASK|MESSAGE|FINAL_ANSWER)\nTask name: (/root(?:/[a-z0-9_]+)*)\nSender: (/root(?:/[a-z0-9_]+)*)\nPayload:\n$`)
	siwcAgentProse    = regexp.MustCompile(`^(?:\p{L}{2,}[ \t]+\p{L}{2,}(?:$|\P{L})|[\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}]{2,})`)
)

// Only recognize the exact envelope and positive signs of prose. Ambiguous
// single tokens, encoded blobs and non-printing data stay opaque. This does
// not attempt decryption and never applies to native reasoning items.
func siwcPlainAgentPayload(item map[string]any, header, payload string) bool {
	match := siwcAgentEnvelope.FindStringSubmatch(header)
	if match == nil || match[1] != item["recipient"] || match[2] != item["author"] ||
		!siwcAgentProse.MatchString(strings.TrimSpace(payload)) || strings.Contains(payload, "gAAAAA") {
		return false
	}
	for _, r := range payload {
		if r == unicode.ReplacementChar || (!unicode.IsPrint(r) && r != '\n' && r != '\r' && r != '\t') {
			return false
		}
	}
	return true
}
