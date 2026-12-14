package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// The plan grant is valid only for the public Responses endpoint. Never copy
// downstream headers, Codex account metadata or an account-configured base URL.
func buildSIWCRequest(ctx context.Context, c *gin.Context, account *Account, body []byte, token string) (*http.Request, error) {
	if !account.SIWCAllowed(ctx) || strings.TrimSpace(token) == "" {
		return nil, errSIWCResponsesOnly
	}
	if openAIResponsesRequestPathSuffix(c) != "" {
		return nil, errors.New("This request requires POST /v1/responses")
	}
	body, err := prepareSIWCRequest(ctx, c, body, nil)
	if err != nil {
		if c != nil {
			code, param := siwcErrorFields(err)
			MarkResponseCommitted(c)
			c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{
				"type": "invalid_request_error", "message": OpenAIClientText(err.Error()), "code": siwcPublicCode(code), "param": param,
			}})
		}
		return nil, err
	}
	ctx = WithHTTPUpstreamRedirectsDisabled(ctx)
	req, err := http.NewRequestWithContext(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI), http.MethodPost, openaiPlatformAPIURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	return req, nil
}

// See https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations.
// An unresolved reference must fail explicitly: silently dropping it would
// turn an incremental input into a new conversation, losing its context.
func prepareSIWCRequest(ctx context.Context, c *gin.Context, body []byte, history *siwcWSHistory) ([]byte, error) {
	var request map[string]any
	if err := decodeOpenAIJSONUseNumber(body, &request); err != nil || request == nil {
		return nil, errors.New("Invalid Responses request")
	}
	ws := history != nil
	stats := inspectSIWCRequest(body, request)
	hasAgent := stats.HasAgentMessage || (!stats.Complete && siwcHistoryContainsAgent(request))
	var prewarm bool
	if generate, exists := request["generate"]; exists {
		generate, ok := generate.(bool)
		if !ok {
			return nil, errors.New("generate must be a boolean")
		}
		prewarm = !generate
	}
	var scope, lastID string
	var previous *siwcTextTurn
	var prior siwcSearchCalls
	if ws {
		history.mu.Lock()
		lastID, previous = history.lastID, history.completed
		if id, _ := request["previous_response_id"].(string); id != "" && id == OpenAIClientResponseID(lastID) {
			prior = history.searchCalls
		}
		history.mu.Unlock()
		if c != nil && len(body) <= siwcTextTurnMaxBytes && stats.Complete && stats.EncryptedCount == 0 && request["previous_response_id"] == nil {
			if candidate := siwcTextScope(c, request); candidate != "" && siwcUniqueFrame(body) {
				scope = candidate
			}
		}
	}
	// HTTP continuations may contain tool results without the previous call.
	// The connector must acquire that exact socket before any dispatch. Direct
	// HTTP/SSE calls, including administrative tests, cannot use this mode.
	client, _ := ctx.Value(siwcHTTPClientKey{}).(*siwcHTTPClient)
	if !ws && client != nil {
		client.prewarm = prewarm
		if !prewarm {
			delete(request, "generate")
		}
		if id, ok := request["previous_response_id"].(string); ok && id != "" {
			if !openAIResponseIDPattern.MatchString(id) || len(id) > 256 {
				return nil, errSIWCContinuation
			}
			client.previous = id
			lastID = id
			if client.registry != nil {
				client.searchCalls = client.registry.searchCalls(client.scope, id, &client.searchSource)
				prior = client.searchCalls
			}
		}
	} else if !ws && prewarm {
		return nil, errors.New("Prewarming requires WebSocket V2")
	}
	clientSearch, err := lowerSIWCClientSearch(request, prior)
	if err == nil {
		err = normalizeSIWCFields(request, ws, lastID)
	}
	if err != nil {
		code, param := siwcErrorFields(err)
		logger.FromContext(ctx).Warn("openai.siwc.preflight_rejected", zap.String("code", "siwc_"+code), zap.String("param", param), zap.Any("shape", stats))
		return nil, err
	}

	allowExcerpts := false
	if c != nil && c.Request != nil {
		values := c.Request.Header.Values("X-Sub2API-Tool-History")
		allowExcerpts = len(values) == 1 && values[0] == "excerpt"
	}
	var reduction siwcHistoryReduction
	if !hasAgent {
		reduction = reduceSIWCHistory(request, len(body), allowExcerpts)
	}
	var pending *siwcTextTurn
	// Converted agent traffic must not become eligible for pure text replay.
	if scope != "" && !hasAgent {
		pending = prepareSIWCTextTurn(request, scope, len(body), previous)
	}
	out, err := marshalOpenAIUpstreamJSON(request)
	if err != nil {
		return nil, errors.New("Invalid Responses payload")
	}
	mapping := apicompat.ResponsesClientToolMapping{ToolSearch: clientSearch}
	if ws {
		history.mu.Lock()
		history.search = nil
		history.searchCalls = nil
		history.searchEnabled = clientSearch
		if clientSearch {
			history.search = apicompat.NewResponsesClientToolStreamRestorer(mapping)
		}
		history.lastID, history.completed = "", nil
		history.pending, history.stats = pending, stats
		history.mu.Unlock()
	} else if c != nil {
		if client != nil {
			client.searchEnabled = clientSearch
		}
		setOpenAIResponsesClientToolMapping(c, mapping)
		c.Set(siwcStatsKey, stats)
	}
	if !stats.Complete || stats.TotalBytes >= 1<<20 || (pending != nil && request["previous_response_id"] != nil) {
		logger.FromContext(ctx).Info("openai.siwc.request_shape", zap.Bool("ws", ws),
			zap.Bool("text_continuation", pending != nil && request["previous_response_id"] != nil),
			zap.Int("sent_bytes", len(out)), zap.Any("history_reduction", reduction), zap.Any("shape", stats))
	}
	return out, nil
}

func normalizeSIWCFields(request map[string]any, ws bool, lastID string) error {
	if request["conversation"] != nil || request["prompt"] != nil || request["background"] == true {
		return errors.New("Conversation, prompt references and background generation are unsupported")
	}
	if id := request["previous_response_id"]; id != nil && id != "" {
		if lastID == "" || id != OpenAIClientResponseID(lastID) {
			return errors.New("Use the last response on this WebSocket or resend full input without previous_response_id")
		}
		request["previous_response_id"] = lastID
	} else {
		delete(request, "previous_response_id")
	}
	for _, key := range []string{
		"background", "conversation", "prompt", "client_metadata",
		"max_tool_calls", "metadata", "moderation", "multi_agent", "prompt_cache_retention",
		"safety_identifier", "temperature", "top_logprobs", "top_p", "truncation", "user",
	} {
		delete(request, key)
	}
	request["store"] = false
	if ws {
		if request["type"] != "response.create" {
			return errors.New("Expected a response.create frame")
		}
		delete(request, "stream")
	} else {
		request["stream"] = true
	}
	if err := normalizeSIWCInput(request, request["previous_response_id"] != nil); err != nil {
		return err
	}
	if err := normalizeSIWCTools(request); err != nil {
		return &siwcToolsError{err}
	}
	return nil
}

type siwcToolsError struct{ error }

func siwcErrorFields(err error) (string, string) {
	switch e := err.(type) {
	case *siwcInputError:
		return e.code, e.param
	case *siwcToolsError:
		return "invalid_tools", "tools"
	default:
		return "invalid_request", ""
	}
}

// Only a successfully delivered terminal frame commits continuation state.
// Each authenticated relay owns its own history. No frame content is retained.
type siwcWSHistory struct {
	mu                 sync.Mutex
	lastID             string
	pending, completed *siwcTextTurn
	stats              siwcRequestStats
	search             *apicompat.ResponsesClientToolStreamRestorer
	searchEnabled      bool
	searchCalls        siwcSearchCalls
}

func (h *siwcWSHistory) observe(payload []byte) string {
	kind := parseRawJSONView(payload).Get("type").Str
	if !openAIStreamEventTypeIsTerminal(kind) {
		return ""
	}
	id := siwcContinuationResponseID(payload)
	h.mu.Lock()
	defer h.mu.Unlock()
	pending := h.pending
	h.lastID, h.pending, h.completed = id, nil, nil
	// Partial output is eligible for explicit continuation only. It cannot
	// establish a complete history prefix for automatic text continuation.
	if id != "" && kind == "response.completed" {
		h.completed = completeSIWCTextTurn(pending, payload)
	}
	return id
}

// siwcContinuationResponseID is shared by native and HTTP-bridged WS turns.
// The returned ID survives reuse of the upstream frame buffer.
func siwcContinuationResponseID(payload []byte) string {
	event := parseRawJSONView(payload)
	kind := event.Get("type").Str
	if kind != "response.completed" && kind != "response.done" && kind != "response.incomplete" {
		return ""
	}
	resp := event.Get("response")
	id := resp.Get("id").Str
	if len(id) > 256 || !openAIResponseIDPattern.MatchString(id) || resp.Get("error").Type != gjson.Null || !gjson.ValidBytes(payload) {
		return ""
	}
	status := resp.Get("status").Str
	switch kind {
	case "response.completed":
		if status != "" && status != "completed" {
			return ""
		}
	case "response.done":
		if status != "completed" {
			return ""
		}
	case "response.incomplete":
		if (status != "" && status != "incomplete") || resp.Get("incomplete_details.reason").Str != "max_output_tokens" {
			return ""
		}
	}
	return strings.Clone(id)
}

const siwcStatsKey = "openai.siwc.request_shape"

// An input rejection may arrive as HTTP 400, a bare SSE error or a failed
// response. Keep the original upstream failure and never retry without history.
func siwcInputRejection(payload []byte) bool {
	root := parseRawJSONView(payload)
	for _, prefix := range []string{"response.error.", "error.", ""} {
		param := root.Get(prefix + "param").Str
		if param == "input" || strings.HasPrefix(param, "input[") || strings.HasPrefix(param, "input.") || root.Get(prefix+"code").Str == "invalid_encrypted_content" {
			return true
		}
	}
	return false
}

func siwcResponseErrorStatus(payload []byte) int {
	if status := siwcPlanErrorStatus(payload); status != 0 {
		return status
	}
	if siwcInputRejection(payload) {
		return http.StatusBadRequest
	}
	return 0
}

func siwcPlanErrorStatus(payload []byte) int {
	for _, code := range gjson.GetManyBytes(payload, "response.error.code", "error.code", "code") {
		switch strings.ToLower(code.String()) {
		case "subscription_sharing_usage_limit_exceeded", "rate_limit_exceeded":
			return http.StatusTooManyRequests
		case "subscription_sharing_usage_unavailable":
			return http.StatusServiceUnavailable
		case "subscription_sharing_user_not_eligible", "chatpass_v2_scope_not_authorized", "chatpass_v2_invalid_authorization_context":
			return http.StatusForbidden
		}
	}
	return 0
}

// Classify against the original grant, then build a separate caller-facing
// error. Provider extensions can repeat internal details outside message.
func (s *OpenAIGatewayService) writeSIWCError(ctx context.Context, c *gin.Context, account *Account, headers http.Header, status int, payload []byte) error {
	if status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity {
		if stats, ok := c.Get(siwcStatsKey); ok {
			logger.FromContext(ctx).Warn("openai.siwc.upstream_rejected", zap.Int("status", status), zap.Any("shape", stats))
		}
	}
	if status == http.StatusTooManyRequests {
		s.recordSIWCLimit(ctx, account, headers)
	}
	if id := headers.Get("x-request-id"); id != "" && !siwcPrivateMarker.MatchString(id) {
		c.Header("x-request-id", id)
	}
	if retry := headers.Get("retry-after"); retry != "" && !siwcPrivateMarker.MatchString(retry) {
		c.Header("retry-after", retry)
	}
	message := sanitizeUpstreamErrorMessage(extractOpenAISSEErrorMessage(payload))
	if message == "" {
		message = http.StatusText(status)
	}
	setOpsUpstreamError(c, status, message, "")
	MarkResponseCommitted(c)
	c.Header("Content-Type", "application/json")
	errBody := gjson.GetBytes(payload, "response.error")
	if !errBody.IsObject() {
		errBody = gjson.GetBytes(payload, "error")
	}
	public := gin.H{"message": OpenAIClientText(sanitizeOpenAIPassthroughClientErrorText(account, message)), "type": "upstream_error"}
	if errBody.IsObject() {
		if typ := openAIPassthroughClientErrorField(account, errBody.Get("type")); typ != "" && !siwcPrivateMarker.MatchString(typ) {
			public["type"] = typ
		}
	} else {
		errBody = parseRawJSONView(payload)
	}
	if code := openAIPassthroughClientErrorField(account, errBody.Get("code")); code != "" {
		public["code"] = siwcPublicCode(code)
	}
	if param := openAIPassthroughClientErrorField(account, errBody.Get("param")); param != "" && !siwcPrivateMarker.MatchString(param) {
		public["param"] = param
	}
	c.JSON(status, gin.H{"error": public})
	return fmt.Errorf("Responses request failed (HTTP %d)", status)
}
