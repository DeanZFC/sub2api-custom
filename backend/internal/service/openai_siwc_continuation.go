package service

import (
	"crypto/sha256"
	"encoding/json"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const siwcTextTurnMaxBytes = 1 << 20

// The normalizer sees the last copy of duplicate keys, while other JSON
// readers may see the first. Only consider small, unambiguous frames.
func siwcUniqueFrame(body []byte) bool {
	if len(body) > siwcTextTurnMaxBytes || !utf8.Valid(body) || !json.Valid(body) {
		return false
	}
	nodes := siwcNodeLimit
	var unique func(gjson.Result, int) bool
	unique = func(v gjson.Result, depth int) bool {
		nodes--
		if nodes < 0 || depth > siwcDepthLimit {
			return false
		}
		if !v.IsObject() && !v.IsArray() {
			return true
		}
		seen := map[string]bool{}
		ok := true
		v.ForEach(func(k, child gjson.Result) bool {
			if k.Type == gjson.String {
				if seen[k.Str] {
					ok = false
					return false
				}
				seen[k.Str] = true
			}
			ok = unique(child, depth+1)
			return ok
		})
		return ok
	}
	root := parseRawJSONView(body)
	return root.IsObject() && unique(root, 0)
}

// A session can include several agents and threads. Require an explicit
// user turn and agreement across every supplied source of identity.
func siwcTextScope(c *gin.Context, request map[string]any) string {
	if c == nil || c.Request == nil {
		return ""
	}
	h := c.Request.Header
	meta, ok := request["client_metadata"].(map[string]any)
	if (!ok && request["client_metadata"] != nil) || len(h.Values("session-id")) != 1 {
		return ""
	}
	sources := []map[string]any{meta}
	headers := map[string]any{}
	names := []string{openAIWSThreadIDHeader, "thread_id", openAIWSWindowIDHeader, openAIWSTurnMetadataHeader, openAISubagentHeader, codexParentThreadIDHeader}
	for _, name := range append(names, explicitOpenAIHeaderSessionNames...) {
		if values := h.Values(name); len(values) > 1 {
			return ""
		} else if len(values) == 1 {
			headers[name] = values[0]
		}
	}
	sources = append(sources, headers)
	for _, source := range sources {
		if value, exists := source[openAIWSTurnMetadataHeader]; exists {
			raw, _ := value.(string)
			var nested map[string]any
			if len(raw) > 8192 || !siwcUniqueFrame([]byte(raw)) || json.Unmarshal([]byte(raw), &nested) != nil {
				return ""
			}
			sources = append(sources, nested)
		}
	}
	identity := map[string]string{}
	for _, source := range sources {
		for key, raw := range source {
			field := strings.ReplaceAll(strings.ToLower(key), "-", "_")
			switch field {
			case "x_openai_subagent", "x_codex_parent_thread_id", "subagent", "subagent_kind", "parent_thread_id":
				return ""
			case "thread_source":
				if raw != "user" {
					return ""
				}
			case "x_session_affinity", "x_session_id", "x_opencode_session", "x_conversation_id", "conversation_id":
				field = "session_id"
			case "x_codex_window_id":
				field = "window_id"
			case "session_id", "thread_id", "request_kind", "window_id":
			default:
				continue
			}
			value, _ := raw.(string)
			if value == "" || len(value) > 256 || strings.TrimSpace(value) != value || strings.ContainsAny(value, ",\x00\r\n\ufffd") ||
				(identity[field] != "" && identity[field] != value) {
				return ""
			}
			identity[field] = value
		}
	}
	thread, window := identity["thread_id"], identity["window_id"]
	if thread == "" || identity["request_kind"] != openAIWSRequestKindTurn || (window != "" && !strings.HasPrefix(window, thread+":")) {
		return ""
	}
	hash := sha256.Sum256([]byte(identity["session_id"] + "\x00" + thread + "\x00" + window))
	return string(hash[:])
}

// The chain starts with scope and all normalized options, then adds one
// canonical message at a time, including every field of every output item.
// Never keep a reference to a decoded request or upstream frame.
type siwcTextTurn struct {
	digest [sha256.Size]byte
	bytes  int
	id     string
}

func (t *siwcTextTurn) add(value any) bool {
	raw, err := marshalOpenAIUpstreamJSON(value)
	if err != nil {
		return false
	}
	h := sha256.New()
	h.Write(t.digest[:])
	h.Write(raw)
	h.Sum(t.digest[:0])
	t.bytes += len(raw)
	return true
}

func siwcPlainMessage(raw any) string {
	msg, _ := raw.(map[string]any)
	role, _ := msg["role"].(string)
	if role != "user" && role != "developer" && role != "assistant" {
		return ""
	}
	for key, value := range msg {
		switch key {
		case "type":
			if value != "message" {
				return ""
			}
		case "role", "content":
		case "id", "phase", "status":
			s, ok := value.(string)
			if role != "assistant" || !ok || s == "" || (key == "status" && s != "completed") {
				return ""
			}
		default:
			return ""
		}
	}
	kind := "input_text"
	if role == "assistant" {
		if msg["type"] != "message" {
			return ""
		}
		kind = "output_text"
	} else if s, ok := msg["content"].(string); ok && s != "" {
		return role
	}
	parts, _ := msg["content"].([]any)
	if len(parts) == 0 {
		return ""
	}
	for _, rawPart := range parts {
		part, _ := rawPart.(map[string]any)
		text, _ := part["text"].(string)
		if part["type"] != kind || text == "" {
			return ""
		}
		for key, value := range part {
			if key != "text" && key != "type" {
				list, ok := value.([]any)
				if role != "assistant" || (key != "annotations" && key != "logprobs") || !ok || len(list) != 0 {
					return ""
				}
			}
		}
	}
	return role
}

func prepareSIWCTextTurn(request map[string]any, scope string, size int, previous *siwcTextTurn) *siwcTextTurn {
	input, _ := request["input"].([]any)
	model, _ := request["model"].(string)
	if scope == "" || size <= 0 || size > siwcTextTurnMaxBytes || model == "" || len(input) == 0 || len(input) > siwcInputLimit {
		return nil
	}
	options := maps.Clone(request)
	delete(options, "input")
	for key, value := range options {
		switch key {
		case "type", "store", "model", "parallel_tool_calls":
		case "max_output_tokens":
			n, ok := value.(json.Number)
			if !ok {
				return nil
			}
			if limit, err := n.Int64(); err != nil || limit <= 0 {
				return nil
			}
		case "instructions", "prompt_cache_key", "service_tier":
			if _, ok := value.(string); !ok {
				return nil
			}
		case "text":
			text, ok := value.(map[string]any)
			if !ok {
				return nil
			}
			for field, item := range text {
				if _, ok := item.(string); field == "verbosity" && ok {
					continue
				}
				format, _ := item.(map[string]any)
				if field != "format" || len(format) != 1 || format["type"] != "text" {
					return nil
				}
			}
		case "tools", "include":
			if list, ok := value.([]any); !ok || len(list) > 0 {
				return nil
			}
		case "tool_choice":
			if value != "none" && value != "auto" {
				return nil
			}
		default:
			return nil
		}
	}
	next := &siwcTextTurn{digest: sha256.Sum256([]byte(scope))}
	if !next.add(options) {
		return nil
	}
	next.bytes = 0
	last := ""
	match := false
	for i, raw := range input {
		role := siwcPlainMessage(raw)
		if role == "" || (role == "developer" && last != "" && last != "developer") ||
			(role == "assistant" && last != "user" && last != "assistant") || (role == "user" && last == "user") {
			return nil
		}
		if i == len(input)-1 {
			if role != "user" {
				return nil
			}
			// Seed the next turn from the full input, even on a hit.
			match = last == "assistant" && previous != nil && previous.id != "" &&
				next.digest == previous.digest && next.bytes >= 1024+len(previous.id)+32
		}
		if !next.add(raw) {
			return nil
		}
		last = role
	}
	if match {
		request["previous_response_id"] = previous.id
		request["input"] = input[len(input)-1:]
	}
	return next
}

func completeSIWCTextTurn(pending *siwcTextTurn, payload []byte) *siwcTextTurn {
	if pending == nil || pending.id != "" || !siwcUniqueFrame(payload) {
		return nil
	}
	event := parseRawJSONView(payload)
	resp := event.Get("response")
	id := resp.Get("id").Str
	reasoning := resp.Get("usage.output_tokens_details.reasoning_tokens")
	if event.Get("type").Str != "response.completed" || resp.Get("status").Str != "completed" ||
		len(id) > 256 || !openAIResponseIDPattern.MatchString(id) || resp.Get("error").Type != gjson.Null ||
		resp.Get("incomplete_details").Type != gjson.Null || (reasoning.Exists() && reasoning.Raw != "0") {
		return nil
	}
	var output []any
	if decodeOpenAIJSONUseNumber([]byte(resp.Get("output").Raw), &output) != nil || len(output) == 0 || len(output) > siwcInputLimit {
		return nil
	}
	done := *pending
	for _, item := range output {
		if siwcPlainMessage(item) != "assistant" || !done.add(item) {
			return nil
		}
	}
	done.id = strings.Clone(id)
	return &done
}
