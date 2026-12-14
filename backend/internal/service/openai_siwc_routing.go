package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"go.uber.org/zap"
)

// SIWCCompatibilityRoute is a request-local filter, never an account failure.
// Retain only the resolved model and the original safe preflight rejection.
type SIWCCompatibilityRoute struct {
	model, upstream      string
	agents, search       bool
	Code, Param, Message string
}

type siwcCompatibilityKey struct{}

func (r *SIWCCompatibilityRoute) Context(ctx context.Context) context.Context {
	if r == nil {
		return ctx
	}
	return context.WithValue(ctx, siwcCompatibilityKey{}, r)
}

// Allows is used during scheduling and again after account admission, which
// may refresh the account's credentials, endpoint or model mapping.
func (r *SIWCCompatibilityRoute) Allows(account *Account) bool {
	if r == nil {
		return true
	}
	if account == nil || !account.IsOpenAI() || account.IsOpenAISIWC() ||
		!account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityResponses) ||
		shouldForwardOpenAIResponsesViaRawChatCompletions(account) ||
		resolveOpenAIAccountUpstreamModelForRequest(account, r.model, false) != r.upstream {
		return false
	}
	if r.agents && !account.UsesOpenAICodexProtocol() {
		return false
	}
	if r.search && string(accountCodexToolCapabilities(account, r.upstream)["supports_search_tool"]) == "false" {
		return false
	}
	return true
}

// SIWCInitialRoute checks the selected account before credentials or dispatch.
// A valid original request must fail the actual local preflight, then pass it
// with only the recognized incompatible constructs removed from a private copy.
// Never forward that copy or attempt to transfer server-owned state.
func SIWCInitialRoute(ctx context.Context, account *Account, model string, body []byte, ws bool) *SIWCCompatibilityRoute {
	if !account.IsOpenAISIWC() || !account.SIWCAllowed(ctx) || model == "" || ctx.Err() != nil || len(body) > siwcTextTurnMaxBytes ||
		(!bytes.Contains(body, []byte(`"tool_search"`)) && !bytes.Contains(body, []byte(`"agent_message"`))) ||
		!siwcUniqueFrame(body) {
		return nil
	}
	if _, bound := openAIGuardianParentAffinityFromContext(ctx); bound {
		return nil
	}
	var req map[string]any
	if decodeOpenAIJSONUseNumber(body, &req) != nil || req["previous_response_id"] != nil ||
		(req["generate"] != nil && req["generate"] != true) || req["conversation"] != nil ||
		req["prompt"] != nil || (req["background"] != nil && req["background"] != false) || req["input"] == nil ||
		req["encrypted_content"] != nil || req["encrypted_function_args"] != nil {
		return nil
	}
	stats := inspectSIWCRequest(body, req)
	if !stats.Complete || stats.EncryptedCount != 0 {
		return nil
	}
	if client, err := lowerSIWCClientSearch(req, nil); client || err != nil {
		return nil
	}
	err := normalizeSIWCFields(req, ws, "")
	if err == nil {
		return nil
	}
	code, param := siwcErrorFields(err)
	if code != "invalid_tools" && code != "opaque_history" && code != "tool_search_history" {
		return nil
	}
	route := &SIWCCompatibilityRoute{
		model: model, upstream: resolveOpenAIAccountUpstreamModelForRequest(account, model, false),
		Code: siwcPublicCode(code), Param: param, Message: OpenAIClientText(err.Error()),
	}
	req = nil
	// WS passthrough keeps the channel model, whereas a pool or bridge may
	// apply account mappings. Only move when both paths agree.
	if route.upstream == "" || (ws && route.upstream != model) || decodeOpenAIJSONUseNumber(body, &req) != nil ||
		!route.portableInput(req) || normalizeSIWCFields(req, ws, "") != nil {
		return nil
	}
	logger.FromContext(ctx).Info("openai.siwc.compatibility_selection", zap.String("code", code), zap.String("param", param), zap.Any("shape", stats))
	return route
}

func (r *SIWCCompatibilityRoute) portableInput(req map[string]any) bool {
	// Only recognize an actual declaration. A function named tool_search,
	// malformed choice or an orphaned search result is never a routing hint.
	lists := []map[string]any{req}
	var searches []any
	items, _ := req["input"].([]any)
	kept := items[:0]
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			return false
		}
		switch item["type"] {
		case "additional_tools":
			lists = append(lists, item)
		case "agent_message":
			if !siwcPortableAgent(item) {
				return false
			}
			r.agents = true
			continue
		case "tool_search_call", "tool_search_output":
			if item["execution"] != "server" || item["status"] != "completed" {
				return false
			}
			if found, ok := item["tools"].([]any); ok {
				for _, rawTool := range found {
					tool, _ := rawTool.(map[string]any)
					if !siwcDiscoverableTool(tool) || siwcSearchNameConflict(tool) {
						return false
					}
				}
			}
			// Reuse the existing pair validator. The original server history
			// is sent unchanged and never promoted into executable tools.
			item["execution"] = "client"
			searches = append(searches, item)
			continue
		case nil, "message", "input_text", "output_text":
			parts, _ := item["content"].([]any)
			for _, part := range parts {
				p, _ := part.(map[string]any)
				if p["type"] != "text" && p["type"] != "input_text" && p["type"] != "output_text" {
					return false
				}
			}
		default:
			return false
		}
		kept = append(kept, raw)
	}
	if items != nil {
		req["input"] = kept
	}
	for _, carrier := range lists {
		tools, _ := carrier["tools"].([]any)
		keptTools := tools[:0]
		for _, raw := range tools {
			tool, _ := raw.(map[string]any)
			if tool["type"] == "tool_search" {
				if r.search || !siwcServerSearchDeclaration(tool) {
					return false
				}
				r.search = true
				continue
			}
			if siwcSearchNameConflict(tool) || !siwcDiscoverableTool(tool) {
				return false
			}
			keptTools = append(keptTools, raw)
		}
		if tools != nil {
			carrier["tools"] = keptTools
		}
	}
	if len(searches) != 0 {
		if _, _, err := siwcClientSearchHistory(searches, siwcNoUserInput, nil); err != nil || !r.search {
			return false
		}
	}
	if choice := req["tool_choice"]; choice != nil {
		obj, _ := choice.(map[string]any)
		switch {
		case choice == "tool_search" || (obj["type"] == "tool_search" && len(obj) == 1):
			if !r.search {
				return false
			}
			delete(req, "tool_choice")
		case choice == "auto", choice == "required", choice == "none":
		default:
			return false
		}
	}
	return r.agents || r.search
}

func siwcServerSearchDeclaration(tool map[string]any) bool {
	for key, value := range tool {
		switch key {
		case "type":
		case "execution":
			if value != "server" {
				return false
			}
		case "description":
			if _, ok := value.(string); !ok {
				return false
			}
		case "parameters":
			schema, _ := value.(map[string]any)
			if schema["type"] != "object" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

var siwcAgentPath = regexp.MustCompile(`^/root(?:/[a-z0-9_]+)*$`)

// Native Codex can also carry inline images. No file IDs, URLs, authority
// fields, opaque payloads or unknown structures may cross account boundaries.
func siwcPortableAgent(item map[string]any) bool {
	for key, raw := range item {
		switch key {
		case "type", "content", "author", "recipient":
		case "id":
			if _, ok := raw.(string); !ok {
				return false
			}
		default:
			return false
		}
	}
	author, _ := item["author"].(string)
	recipient, _ := item["recipient"].(string)
	if !siwcAgentPath.MatchString(author) || !siwcAgentPath.MatchString(recipient) {
		return false
	}
	if _, ok := siwcAgentMessageText(item); ok {
		return true
	}
	parts, _ := item["content"].([]any)
	hasImage := false
	for _, raw := range parts {
		part, _ := raw.(map[string]any)
		if len(part) != 2 {
			return false
		}
		switch part["type"] {
		case "input_text", "text":
			if _, ok := part["text"].(string); !ok {
				return false
			}
		case "input_image":
			url, _ := part["image_url"].(string)
			header, encoded, ok := strings.Cut(url, ";base64,")
			if !ok || !strings.HasPrefix(header, "data:image/") {
				return false
			}
			data, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil || "data:"+http.DetectContentType(data) != header {
				return false
			}
			hasImage = true
		default:
			return false
		}
	}
	return hasImage
}
