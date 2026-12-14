package service

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// Old diagnostics may contain JSON, including partially escaped identifiers.
// Match protocol-specific names as well as the short label, in any casing.
var siwcPrivateMarker = regexp.MustCompile(`(?i)(?:s|\\u00[57]3)(?:i|\\u00[46]9)(?:w|\\u00[57]7)(?:c|\\u00[46]3)|sign[ _-]in[ _-]with[ _-]chatgpt|subscription[ _-]sharing|chatpass_v2`)

// OpenAIClientText removes private provider labels from diagnostics and
// metadata presented to callers. Never apply it to conversation text.
func OpenAIClientText(value string) string {
	if !siwcPrivateMarker.MatchString(value) {
		return value
	}
	const unsupported = "User subscription sharing currently supports only text, image, and file messages"
	if strings.HasPrefix(strings.TrimSpace(value), unsupported) {
		return "Unsupported input item. Resend supported messages with matching tool calls and results, or start a new thread with a text summary."
	}
	return siwcPrivateMarker.ReplaceAllLiteralString(value, "upstream")
}

// OpenAIClientResponseID keeps the same public ID across response events,
// continuation requests and user usage records. Only the originating socket
// needs the original ID to continue a turn.
func OpenAIClientResponseID(id string) string {
	if !siwcPrivateMarker.MatchString(id) {
		return id
	}
	return fmt.Sprintf("resp_%x", sha256.Sum256([]byte(id)))
}

// Keep classification on the original grant error. Expose only protocol codes
// that let the caller decide whether and how to retry.
func siwcPublicCode(code string) string {
	switch strings.ToLower(code) {
	case "subscription_sharing_usage_limit_exceeded":
		return "rate_limit_exceeded"
	case "subscription_sharing_usage_unavailable":
		return "service_unavailable"
	case "subscription_sharing_user_not_eligible", "chatpass_v2_scope_not_authorized", "chatpass_v2_invalid_authorization_context":
		return "permission_denied"
	}
	if siwcPrivateMarker.MatchString(code) {
		return "upstream_error"
	}
	return code
}

// Do not edit a request ID or a retry time to manufacture a different one.
// Headers may be shared with a parked connection or an upstream response.
func siwcPublicHeaders(headers http.Header) http.Header {
	out := make(http.Header, len(headers))
	for key, values := range headers {
		if siwcPrivateMarker.MatchString(key) {
			continue
		}
		for _, value := range values {
			if !siwcPrivateMarker.MatchString(value) {
				out.Add(key, value)
			}
		}
	}
	return out
}

// Only decode frames containing a possible marker. Never rewrite the original
// frame used for session affinity, accounting, cooldowns or diagnostics.
func siwcPublicPayload(payload []byte) []byte {
	if !siwcPrivateMarker.Match(payload) {
		return payload
	}
	var root map[string]any
	if decodeOpenAIJSONUseNumber(payload, &root) != nil {
		// Also covers plain text and individual lines of multi-line SSE data.
		return siwcPrivateMarker.ReplaceAllLiteral(payload, []byte("upstream"))
	}
	// Re-encode ambiguous objects even when the decoded fields are safe.
	// Decoding keeps just the last occurrence of a duplicate key.
	if !siwcCleanFields(root, !IsUpstreamErrorPayload(payload, "")) && siwcUniqueFrame(payload) {
		return payload
	}
	clean, err := marshalOpenAIUpstreamJSON(root)
	if err != nil {
		return []byte(`{"type":"error","code":"upstream_error","message":"Upstream request failed"}`)
	}
	return clean
}

// The response envelope belongs to the provider. Model output, tool calls,
// encrypted history and echoed instructions belong to the conversation.
func siwcCleanFields(value any, conversation bool) bool {
	changed := false
	switch node := value.(type) {
	case map[string]any:
		for key, field := range node {
			if siwcPrivateMarker.MatchString(key) {
				delete(node, key)
				changed = true
				continue
			}
			// Inspect metadata inside output items too, without modifying
			// model text, opaque reasoning or user-defined tool schemas.
			nestedConversation := false
			if conversation {
				switch key {
				case "instructions", "tools", "tool_choice", "encrypted_content":
					continue
				case "name", "arguments", "input":
					switch node["type"] {
					case "function_call", "custom_tool_call", "tool_search_call", "response.function_call_arguments.done", "response.custom_tool_call_input.done":
						continue
					}
				case "output", "item", "part", "content", "summary", "text", "delta", "response", "refusal":
					if _, ok := field.(string); ok {
						continue
					}
					nestedConversation = true
				}
			}
			if str, ok := field.(string); ok {
				var clean string
				switch {
				case key == "code":
					clean = siwcPublicCode(str)
				case (key == "id" || key == "response_id" || key == "previous_response_id") && strings.HasPrefix(str, "resp_"):
					clean = OpenAIClientResponseID(str)
				default:
					clean = OpenAIClientText(str)
				}
				if clean != str {
					node[key] = clean
					changed = true
				}
			} else if siwcCleanFields(field, nestedConversation) {
				changed = true
			}
		}
	case []any:
		for i, field := range node {
			if str, ok := field.(string); ok && !conversation {
				if clean := OpenAIClientText(str); clean != str {
					node[i] = clean
					changed = true
				}
			} else if siwcCleanFields(field, conversation) {
				changed = true
			}
		}
	}
	return changed
}

func siwcPublicSSELine(line string) string {
	if !siwcPrivateMarker.MatchString(line) {
		return line
	}
	if data, ok := extractOpenAISSEDataLine(line); ok {
		return "data: " + string(siwcPublicPayload([]byte(data)))
	}
	return OpenAIClientText(line)
}

// Non-stream clients can receive raw SSE when the stream has no terminal
// object. Apply the same rules as live SSE, including comments and event names.
func siwcPublicSSEBody(body []byte) []byte {
	if !siwcPrivateMarker.Match(body) {
		return body
	}
	var out bytes.Buffer
	for line := range strings.SplitAfterSeq(string(body), "\n") {
		out.WriteString(siwcPublicSSELine(strings.TrimSuffix(line, "\n")))
		if strings.HasSuffix(line, "\n") {
			out.WriteByte('\n')
		}
	}
	return out.Bytes()
}
