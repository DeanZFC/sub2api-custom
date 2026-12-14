package service

import (
	"errors"
	"fmt"
	"maps"
	"strings"
)

const siwcSearchHint = "Disable tool_search and declare tools explicitly."

// SIWC has no tool discovery. Materialize only declarations supplied by the
// caller. Never mine past search results for tools or rewrite call history.
func normalizeSIWCTools(request map[string]any) error {
	if siwcSearchChoice(request["tool_choice"]) {
		return errors.New("SIWC tool_choice cannot select tool_search. " + siwcSearchHint)
	}
	var state siwcToolDeclarations
	var kept, moved []any
	tools, ok := request["tools"].([]any)
	if !ok && request["tools"] != nil {
		return errors.New("SIWC tools must be an array")
	}
	for i, raw := range tools {
		tool, err := state.explicit(raw)
		if err != nil {
			return fmt.Errorf("SIWC tools[%d] %w", i, err)
		}
		if tool == nil {
			continue
		}
		switch tool["type"] {
		case "function", "custom":
			moved = append(moved, tool)
		default:
			kept = append(kept, tool)
		}
	}

	// Copy only the carrier objects. The merge helper updates its first
	// carrier in place, and a failed conversion must leave the original intact.
	input, _ := request["input"].([]any)
	cloned := false
	var searchOnly []int
	for i, raw := range input {
		item, _ := raw.(map[string]any)
		if item["type"] != "additional_tools" {
			continue
		}
		declarations, ok := item["tools"].([]any)
		if !ok {
			return fmt.Errorf("SIWC input[%d] additional_tools.tools must be an array", i)
		}
		if !cloned {
			input = append([]any(nil), input...)
			cloned = true
		}
		explicit := make([]any, 0, len(declarations))
		for j, declaration := range declarations {
			tool, err := state.explicit(declaration)
			if err != nil {
				return fmt.Errorf("SIWC input[%d].tools[%d] %w", i, j, err)
			}
			if tool != nil {
				explicit = append(explicit, tool)
			}
		}
		item = maps.Clone(item)
		item["tools"] = explicit
		input[i] = item
		if len(declarations) > 0 && len(explicit) == 0 {
			searchOnly = append(searchOnly, i)
		}
	}
	if state.search && !state.static {
		return errors.New("SIWC cannot resolve tool_search without explicit tools. " + siwcSearchHint)
	}
	if len(moved) > 0 || cloned {
		var err error
		source := request["input"]
		if cloned {
			source = input
		}
		input, err = appendOpenAIResponsesLiteAdditionalTools(source, moved)
		if err != nil {
			// The shared helper includes caller-provided tool names in errors.
			return errors.New("SIWC has conflicting tool declarations. Supply a single definition per tool.")
		}
		// A former search-only carrier may now contain merged functions.
		// Remove only empty groups without an ID or other metadata.
		keptInput, start := input[:0], 0
		for _, i := range searchOnly {
			item := input[i].(map[string]any)
			if len(item["tools"].([]any)) > 0 {
				continue
			}
			for key := range item {
				if key != "tools" && key != "type" && !(key == "role" && item[key] == "developer") {
					return fmt.Errorf("SIWC input[%d] cannot remove a referenced tool_search group. Start a new session.", i)
				}
			}
			keptInput = append(keptInput, input[start:i]...)
			start = i + 1
		}
		request["input"] = append(keptInput, input[start:]...)
	}
	if len(tools) > 0 {
		if len(kept) == 0 {
			delete(request, "tools")
		} else {
			request["tools"] = kept
		}
	}
	return nil
}

func siwcSearchChoice(raw any) bool {
	choice, _ := raw.(map[string]any)
	if raw == "tool_search" || choice["type"] == "tool_search" {
		return true
	}
	allowed, _ := choice["tools"].([]any)
	for _, entry := range allowed {
		tool, _ := entry.(map[string]any)
		if entry == "tool_search" || tool["type"] == "tool_search" {
			return true
		}
	}
	return false
}

type siwcToolDeclarations struct {
	search bool
	static bool
}

func (s *siwcToolDeclarations) explicit(raw any) (map[string]any, error) {
	tool, _ := raw.(map[string]any)
	switch tool["type"] {
	case "tool_search":
		for key, value := range tool {
			if key != "type" && !(key == "execution" && value == "server") {
				return nil, errors.New("uses dynamic discovery. " + siwcSearchHint)
			}
		}
		s.search = true
		return nil, nil
	case "web_search", "web_search_preview":
		return tool, nil
	case "namespace", "function", "custom":
		name, _ := tool["name"].(string)
		if strings.TrimSpace(name) == "" {
			return nil, errors.New("requires a tool name")
		}
	default:
		return nil, errors.New("is unsupported. Use functions, custom tools, namespaces or web search.")
	}
	if flag, ok := tool["defer_loading"]; ok {
		if _, ok := flag.(bool); !ok {
			return nil, errors.New("requires boolean defer_loading")
		}
		tool = maps.Clone(tool)
		delete(tool, "defer_loading")
	}
	if tool["type"] != "namespace" {
		s.static = true
		return tool, nil
	}
	members, ok := tool["tools"].([]any)
	if !ok || len(members) == 0 {
		return nil, errors.New("requires explicit namespace tools")
	}
	explicit := make([]any, len(members))
	for i, raw := range members {
		member, _ := raw.(map[string]any)
		if member["type"] != "function" && member["type"] != "custom" {
			return nil, fmt.Errorf("namespace[%d] unsupported. Disable tool_search.", i)
		}
		var err error
		explicit[i], err = s.explicit(member)
		if err != nil {
			return nil, fmt.Errorf("namespace tools[%d] %w", i, err)
		}
	}
	tool = maps.Clone(tool)
	tool["tools"] = explicit
	return tool, nil
}
