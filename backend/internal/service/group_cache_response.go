package service

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const cacheUsageResponseKey = "group_cache_usage_response"

type cacheUsageResponse struct {
	embeddings  bool
	skip        bool
	wsRequestID string
}

// Only install a writer for an eligible OpenAI forward attempt. In particular
// neither /messages nor the image APIs should ever wrap the response writer.
func (s *OpenAIGatewayService) beginCacheUsage(c *gin.Context, account *Account, body []byte) func(**OpenAIForwardResult) {
	if c == nil || c.Request == nil || c.Request.Method != http.MethodPost || account == nil || !account.IsOpenAI() {
		return nil
	}
	ctx := c.Request.Context()
	key, ok := APIKeyForUsageContext(ctx)
	if !ok {
		key = getAPIKeyFromContext(c)
	}
	if !groupCacheControlEnabled(apiKeyGroup(key)) {
		return nil
	}
	path := c.Request.URL.Path
	requested, _ := RequestedPublicModelFromContext(ctx)
	state := &cacheUsageResponse{embeddings: strings.HasSuffix(path, "/embeddings")}
	state.skip = !cacheControlEndpointAllowed(path) || !cacheControlModelAllowed(requested) ||
		!cacheControlModelAllowed(gjson.GetBytes(body, "model").String()) || cacheControlForcesImage(body)
	if state.skip {
		return func(result **OpenAIForwardResult) {
			if *result != nil {
				(*result).skipCacheControl = true
			}
		}
	}

	requestID := resolveUsageBillingRequestID(ctx, "")
	maxLineSize := defaultMaxLineSize
	if s.cfg != nil && s.cfg.Gateway.MaxLineSize > 0 {
		maxLineSize = s.cfg.Gateway.MaxLineSize
	}
	c.Set(cacheUsageResponseKey, state)
	w := &cacheUsageWriter{ResponseWriter: c.Writer, maxLineSize: maxLineSize}
	w.rewrite = func(payload []byte) []byte {
		state.observeImageUsage(payload)
		if state.skip {
			return payload
		}
		if !bytes.Contains(payload, []byte(`"usage"`)) {
			return payload
		}
		if !cacheControlModelAllowed(c.GetString(OpsUpstreamModelKey)) || !cacheControlModelAllowed(observedUpstreamResponseModel(c)) ||
			strings.HasSuffix(GetActualOpenAIUpstreamEndpoint(c), "/messages") || strings.HasSuffix(GetOpsUpstreamEndpoint(c), "/messages") {
			state.skip = true
			return payload
		}
		id := requestID
		if state.wsRequestID != "" {
			id = state.wsRequestID
		}
		return state.rewrite(payload, key, id)
	}
	c.Writer = w
	return func(result **OpenAIForwardResult) {
		w.finish()
		c.Writer = w.ResponseWriter
		c.Set(cacheUsageResponseKey, nil)
		if *result != nil && state.skip {
			(*result).skipCacheControl = true
		}
	}
}

func cacheResponseState(c *gin.Context) *cacheUsageResponse {
	if c == nil {
		return nil
	}
	v, _ := c.Get(cacheUsageResponseKey)
	state, _ := v.(*cacheUsageResponse)
	return state
}

// Input history and tool declarations do not establish billable image usage.
// Only an explicit generation choice can exclude a request before forwarding.
func cacheControlForcesImage(request []byte) bool {
	if !bytes.Contains(request, []byte("tool_choice")) && !bytes.Contains(request, []byte(`\u`)) {
		return false
	}
	root := parseRawJSONView(request)
	return root.Get("tool_choice.type").String() == "image_generation" ||
		root.Get("response.tool_choice.type").String() == "image_generation"
}

// Protocol conversion may drop image counters. Remember the original evidence
// for both the client-facing usage and the subsequent billing decision.
func (s *cacheUsageResponse) observeImageUsage(payload []byte) {
	if s != nil && !s.skip && cacheControlHasImage(payload) {
		s.skip = true
	}
}

func cacheControlHasImage(payload []byte) bool {
	if !bytes.Contains(payload, []byte("image")) && !bytes.Contains(payload, []byte(`\u`)) {
		return false
	}
	root := parseRawJSONView(payload)
	if strings.HasPrefix(root.Get("type").String(), "response.image_generation_call.") ||
		root.Get("item.type").String() == "image_generation_call" {
		return true
	}
	for _, obj := range []gjson.Result{root, root.Get("response"), root.Get("data"), root.Get("data.response")} {
		if !obj.IsObject() {
			continue
		}
		if obj.Get(`output.#(type=="image_generation_call")`).Exists() || cacheControlHasImageTokens(obj.Get("usage")) {
			return true
		}
		// Responses can include an empty or all-zero tool summary on text turns.
		tool := obj.Get("tool_usage.image_gen")
		if tool.IsObject() && (tool.Get("images").Int() > 0 || tool.Get("input_tokens").Int() > 0 ||
			tool.Get("output_tokens").Int() > 0 || tool.Get("total_tokens").Int() > 0 || cacheControlHasImageTokens(tool)) {
			return true
		}
	}
	return false
}

func cacheControlHasImageTokens(usage gjson.Result) bool {
	if !usage.IsObject() {
		return false
	}
	for _, field := range []string{
		"input_tokens_details.image_tokens", "prompt_tokens_details.image_tokens",
		"input_tokens_details.cached_tokens_details.image_tokens", "prompt_tokens_details.cached_tokens_details.image_tokens",
		"output_tokens_details.image_tokens", "completion_tokens_details.image_tokens",
		"image_input_tokens", "image_output_tokens", "image_cache_read_tokens",
	} {
		if usage.Get(field).Int() > 0 {
			return true
		}
	}
	return false
}

func rewriteCacheUsageJSON(payload []byte, key *APIKey, requestID string) []byte {
	if !groupCacheControlEnabled(apiKeyGroup(key)) || cacheControlHasImage(payload) {
		return payload
	}
	return (&cacheUsageResponse{}).rewrite(payload, key, requestID)
}

// Only patch known usage objects. Never re-encode client content, tool
// arguments or unrelated numbers in the envelope.
func (s *cacheUsageResponse) rewrite(payload []byte, key *APIKey, requestID string) []byte {
	if !gjson.ValidBytes(payload) {
		return payload
	}
	for _, path := range []string{"usage", "response.usage", "data.usage", "data.response.usage"} {
		node := gjson.GetBytes(payload, path)
		if !node.IsObject() {
			continue
		}
		if !cacheControlModelAllowed(gjson.GetBytes(payload, strings.TrimSuffix(path, "usage")+"model").String()) {
			s.skip = true
			return payload
		}
		var u OpenAIUsage
		if s.embeddings {
			u = extractOpenAIEmbeddingsUsage(payload)
		} else {
			u, _ = openAIUsageFromGJSON(node)
		}
		before := u.CacheReadInputTokens
		u.controlCacheReads(key, requestID)
		if u.CacheReadInputTokens == before {
			return payload
		}
		updated := updateCacheAliases(node, u.CacheReadInputTokens, before-u.CacheReadInputTokens)
		if patched, err := sjson.SetRawBytes(payload, path, updated); err == nil {
			return patched
		}
		return payload
	}
	return payload
}

// Update legacy counters alongside canonical ones, retaining the original shape.
func updateCacheAliases(node gjson.Result, reads, excess int) []byte {
	out := []byte(node.Raw)
	for _, path := range []string{"input_tokens_details.cached_tokens", "prompt_tokens_details.cached_tokens",
		"cache_read_input_tokens", "cache_read_tokens", "cached_tokens", "prompt_cache_hit_tokens", "cachedContentTokenCount"} {
		value := node.Get(path)
		switch value.Type {
		case gjson.Number:
			out, _ = sjson.SetBytes(out, path, reads)
		case gjson.String:
			if _, err := strconv.Atoi(value.Str); err == nil {
				out, _ = sjson.SetBytes(out, path, strconv.Itoa(reads))
			}
		}
	}
	if miss := node.Get("prompt_cache_miss_tokens"); miss.Type == gjson.Number {
		out, _ = sjson.SetBytes(out, "prompt_cache_miss_tokens", int(miss.Int())+excess)
	}
	return out
}
