package service

const (
	siwcDetailLimit = 32
	siwcInputLimit  = 512
	siwcNodeLimit   = 4096
	siwcDepthLimit  = 12
)

type siwcInputStats struct {
	Index     int    `json:"index"`
	Type      string `json:"type"`
	Encrypted bool   `json:"encrypted"`
	Bytes     int    `json:"bytes"`
}

// TotalBytes is the wire body size. Other sizes count decoded UTF-8 string
// values, excluding keys, escaping and JSON syntax. Complete covers aggregate
// counts; only the first siwcDetailLimit items are listed individually.
type siwcRequestStats struct {
	HasAgentMessage  bool             `json:"has_agent_message,omitempty"`
	TotalBytes       int              `json:"total_bytes"`
	Complete         bool             `json:"complete"`
	InputCount       int              `json:"input_count"`
	InputBytes       int              `json:"input_bytes"`
	AttachmentBytes  int              `json:"attachment_bytes"`
	ToolOutputBytes  int              `json:"tool_output_bytes"`
	TextBytes        int              `json:"text_bytes"`
	InstructionBytes int              `json:"instruction_bytes"`
	ToolBytes        int              `json:"tool_bytes"`
	EncryptedCount   int              `json:"encrypted_count"`
	EncryptedBytes   int              `json:"encrypted_bytes"`
	Items            []siwcInputStats `json:"items,omitempty"`
}

// Always return a constant, even for a known type. The stats must not keep
// strings backed by the decoded request alive or expose custom type names.
func siwcDiagnosticType(raw any) string {
	item, _ := raw.(map[string]any)
	if item["type"] == nil && item["role"] != nil {
		return "message"
	}
	kind, _ := item["type"].(string)
	for _, known := range [...]string{
		"message", "input_text", "output_text", "input_image", "input_file", "input_audio",
		"reasoning", "compaction", "compaction_summary", "agent_message", "configuration_update",
		"encrypted_content", "programmatic_tool_call", "programmatic_tool_call_output", "compaction_trigger", "item_reference", "additional_tools",
		"function_call", "function_call_output", "custom_tool_call", "custom_tool_call_output",
		"tool_search_call", "tool_search_output", "web_search_call", "file_search_call",
		"computer_call", "computer_call_output", "code_interpreter_call", "image_generation_call",
		"local_shell_call", "local_shell_call_output", "shell_call", "shell_call_output",
		"apply_patch_call", "apply_patch_call_output", "mcp_call", "mcp_list_tools",
		"mcp_approval_request", "mcp_approval_response",
	} {
		if kind == known {
			return known
		}
	}
	return "unknown"
}

type siwcInspection struct {
	siwcRequestStats
	remaining int
}

// Reuse the required normalization decode. Never scan body, parse string
// contents (including data URLs or tool output), or re-encode a subtree.
func inspectSIWCRequest(body []byte, request map[string]any) siwcRequestStats {
	d := siwcInspection{remaining: siwcNodeLimit}
	d.TotalBytes, d.Complete = len(body), request != nil
	switch input := request["input"].(type) {
	case string:
		d.InputCount, d.InputBytes, d.TextBytes = 1, len(input), len(input)
		d.Items = []siwcInputStats{{Type: "input_text", Bytes: len(input)}}
	case []any:
		d.InputCount = len(input)
		d.Items = make([]siwcInputStats, 0, min(len(input), siwcDetailLimit))
		for i, raw := range input {
			if i >= siwcInputLimit || !d.Complete {
				d.Complete = false
				break
			}
			item := siwcInputStats{Index: i, Type: siwcDiagnosticType(raw)}
			d.HasAgentMessage = d.HasAgentMessage || item.Type == "agent_message"
			item.Bytes = d.measure(raw, 0, nil, &item)
			d.InputBytes += item.Bytes
			if item.Encrypted {
				d.EncryptedCount++
			}
			if i < siwcDetailLimit {
				d.Items = append(d.Items, item)
			}
		}
	case nil:
	default:
		d.Complete = false
	}
	if instructions := request["instructions"]; instructions != nil && d.Complete {
		d.InstructionBytes = d.measure(instructions, 0, nil, nil)
	}
	if tools := request["tools"]; tools != nil && d.Complete {
		d.ToolBytes += d.measure(tools, 0, nil, nil)
	}
	return d.siwcRequestStats
}

func (d *siwcInspection) measure(value any, depth int, category *int, item *siwcInputStats) int {
	if d.remaining == 0 || depth > siwcDepthLimit {
		d.Complete = false
		return 0
	}
	d.remaining--
	n := 0
	switch v := value.(type) {
	case string:
		n = len(v)
		if category != nil {
			*category += n
		}
	case []any:
		for _, child := range v {
			n += d.measure(child, depth+1, category, item)
			if !d.Complete {
				break
			}
		}
	case map[string]any:
		for key, child := range v {
			next := category
			if item != nil && category != &d.ToolBytes {
				switch key {
				case "encrypted_content", "encrypted_function_args":
					if child != nil && child != "" {
						item.Encrypted = true
					}
					next = &d.EncryptedBytes
				case "file_data", "file_url", "image_url", "input_audio", "audio_url", "image_data":
					next = &d.AttachmentBytes
				case "tools":
					next = &d.ToolBytes
				case "output", "stdout", "stderr":
					next = &d.ToolOutputBytes
				case "text", "content":
					if _, ok := child.(string); ok && category == nil {
						next = &d.TextBytes
					}
				}
			}
			n += d.measure(child, depth+1, next, item)
			if !d.Complete {
				break
			}
		}
	}
	return n
}
