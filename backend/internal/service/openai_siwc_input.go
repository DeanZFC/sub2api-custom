package service

import (
	"fmt"
	"strings"
)

// Only fixed strings and locally computed positions may reach these errors.
// In particular, type names, tool arguments and opaque item IDs are untrusted.
type siwcInputError struct {
	param, code, hint string
}

func (e *siwcInputError) Error() string {
	return e.param + " " + e.hint
}

func siwcInputProblem(i int, code, hint string) error {
	return &siwcInputError{fmt.Sprintf("input[%d]", i), code, hint}
}

// This operates on the private decode, never the client's byte buffer.
// An output may refer to a call in a previous turn only on a validated WS
// continuation. Never manufacture call IDs, results or tool declarations.
func normalizeSIWCInput(request map[string]any, continuation bool) error {
	var input []any
	switch v := request["input"].(type) {
	case string:
		input = []any{map[string]any{"type": "message", "role": "user", "content": v}}
	case []any:
		input = v
	case nil:
		input = []any{}
	default:
		return &siwcInputError{"input", "invalid_input", "must be a string or an array"}
	}
	request["input"] = input
	ids := make(map[string]bool)
	calls := make(map[string]string)
	var agentIDs map[string]bool
	for i, raw := range input {
		item, ok := raw.(map[string]any)
		if !ok {
			return siwcInputProblem(i, "invalid_input", "must be a Responses input item")
		}
		kind, _ := item["type"].(string)
		if kind != "item_reference" {
			if id, _ := item["id"].(string); id != "" {
				_, duplicate := ids[id]
				ids[id] = !duplicate
			}
		}
		switch kind {
		case "", "message":
			if kind == "" && item["type"] != nil {
				return siwcInputProblem(i, "invalid_input", "requires a valid type")
			}
			role, _ := item["role"].(string)
			switch role {
			case "system":
				item["role"] = "developer"
			case "developer", "user", "assistant":
			default:
				return siwcInputProblem(i, "invalid_message", "requires a user, assistant or developer role")
			}
			if err := normalizeSIWCContent(i, item["content"], role == "assistant", "content"); err != nil {
				return err
			}
		case "input_text", "input_image", "input_file", "output_text":
			// A standalone typed content part is the shorthand for a single
			// message. Keep the part intact, including file and image options.
			role := "user"
			if kind == "output_text" {
				role = "assistant"
			}
			if item["role"] != nil || item["id"] != nil || item["encrypted_content"] != nil {
				return siwcInputProblem(i, "invalid_message", "has ambiguous content. Supply a complete message")
			}
			parts := []any{item}
			if err := normalizeSIWCContent(i, parts, role == "assistant", "content"); err != nil {
				return err
			}
			input[i] = map[string]any{"type": "message", "role": role, "content": parts}
		case "tool_search_call", "tool_search_output", "tool_search_call_output":
			return siwcInputProblem(i, "tool_search_history", "requires a client tool_search declaration and paired calls and results")
		case "item_reference":
			id, _ := item["id"].(string)
			if strings.TrimSpace(id) == "" || (!ids[id] && !continuation) {
				return siwcInputProblem(i, "unresolved_reference", "cannot resolve item_reference. Resend the original item")
			}
		case "function_call", "custom_tool_call", "function_call_output", "custom_tool_call_output":
			id, _ := item["call_id"].(string)
			name, _ := item["name"].(string)
			output := strings.HasSuffix(kind, "_output")
			if output {
				if err := normalizeSIWCContent(i, item["output"], false, "output"); err != nil {
					return err
				}
				if isStandaloneNamedFunctionCallOutput(kind, id, name) {
					continue
				}
			}
			if strings.TrimSpace(id) == "" {
				return siwcInputProblem(i, "invalid_tool_pair", "requires the original call_id")
			}
			call, seen := calls[id]
			if output {
				if (!seen && !continuation) || (seen && kind != call+"_output") {
					return siwcInputProblem(i, "invalid_tool_pair", "requires the matching earlier tool call and call_id")
				}
				calls[id] = "" // disallow a second output for the same call
			} else {
				if seen {
					return siwcInputProblem(i, "invalid_tool_pair", "duplicates a tool call_id")
				}
				if kind == "function_call" {
					if args, ok := item["arguments"].(map[string]any); ok {
						// Preserve json.Number values, including integers beyond 2^53.
						encoded, err := marshalOpenAIUpstreamJSON(args)
						if err != nil {
							return siwcInputProblem(i, "invalid_tool_pair", "requires valid JSON arguments")
						}
						item["arguments"] = string(encoded)
					}
				}
				calls[id] = kind
			}
		case "reasoning", "compaction", "compaction_summary", "additional_tools", "web_search_call",
			"programmatic_tool_call", "programmatic_tool_call_output":
			// Preserve native items including valid encrypted reasoning and summaries.
		case "agent_message":
			if text, ok := siwcAgentMessageText(item); ok {
				if id, _ := item["id"].(string); id != "" {
					if agentIDs == nil {
						agentIDs = make(map[string]bool)
					}
					agentIDs[id] = true
				}
				// Neither role nor routing metadata can grant additional authority.
				input[i] = map[string]any{"type": "message", "role": "user", "content": text}
				continue
			}
			fallthrough
		case "encrypted_content":
			return siwcInputProblem(i, "opaque_history", "has agent or encrypted history. Start a new thread with a text summary")
		default:
			if item["encrypted_content"] != nil || item["encrypted_function_args"] != nil {
				return siwcInputProblem(i, "opaque_history", "has unknown encrypted history. Start a new thread with a text summary")
			}
			return siwcInputProblem(i, "unsupported_input", "has an unsupported type. Provide native Responses items")
		}
	}
	// A converted message has no upstream agent ID. Check the whole frame
	// because a continuation can also contain an earlier remote reference.
	if len(agentIDs) != 0 {
		for i, raw := range input {
			item := raw.(map[string]any)
			if item["type"] == "item_reference" {
				if id, _ := item["id"].(string); agentIDs[id] {
					return siwcInputProblem(i, "unresolved_reference", "cannot resolve item_reference. Resend the original item")
				}
			}
		}
	}
	return nil
}

func normalizeSIWCContent(index int, value any, assistant bool, field string) error {
	if _, ok := value.(string); ok {
		return nil
	}
	parts, ok := value.([]any)
	if !ok {
		return siwcInputProblem(index, "invalid_content", "requires text or a content array in "+field)
	}
	for j, raw := range parts {
		part, _ := raw.(map[string]any)
		switch part["type"] {
		case "text", "input_text", "output_text":
			if _, ok := part["text"].(string); ok {
				if part["type"] == "text" {
					part["type"] = "input_text"
					if assistant {
						part["type"] = "output_text"
					}
				}
				continue
			}
		case "input_image", "input_file":
			continue
		case "refusal":
			if assistant {
				continue
			}
		case "encrypted_content":
			return &siwcInputError{fmt.Sprintf("input[%d].%s[%d]", index, field, j), "opaque_history", "is encrypted. Resend the original text or start a new thread"}
		}
		return &siwcInputError{fmt.Sprintf("input[%d].%s[%d]", index, field, j), "invalid_content", "requires a supported text, image or file part"}
	}
	return nil
}
