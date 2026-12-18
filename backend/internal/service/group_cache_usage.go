package service

import (
	"math"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/cespare/xxhash/v2"
)

func groupCacheControlEnabled(g *Group) bool {
	return g != nil && g.Platform == PlatformOpenAI && g.CacheControlEnabled && g.CacheHitRateLimit >= 0 && g.CacheHitRateLimit < 100
}

// The billing fingerprint includes token counts and amounts. Draw once per
// request, reproducibly across response frames, detached billing and retries.
// Rates are in basis points, inclusive of both ends of the +1 point range.
func cacheLimitBasisPoints(key *APIKey, requestID string) int {
	if !groupCacheControlEnabled(apiKeyGroup(key)) {
		return 10000
	}
	base := int(math.Round(key.Group.CacheHitRateLimit * 100))
	span := min(100, 10000-base)
	seed := xxhash.Sum64String(strconv.FormatInt(key.ID, 10) + ":" + requestID)
	return base + int(seed%uint64(span+1))
}

func controlledCacheReads(key *APIKey, requestID string, prompt, reads int) int {
	if reads <= 0 || prompt < reads {
		return reads
	}
	return min(reads, scaleTokenCount(prompt, cacheLimitBasisPoints(key, requestID), 10000))
}

// Floor without overflowing when token counters come from a provider.
func scaleTokenCount(count, numerator, denominator int) int {
	hi, lo := bits.Mul64(uint64(count), uint64(numerator))
	n, _ := bits.Div64(hi, lo, uint64(denominator))
	return int(n)
}

// OpenAI-compatible routing can still reach other providers. Exclude those
// models even if the account or the client-facing model is an OpenAI alias.
func cacheControlModelAllowed(model string) bool {
	if model == "" {
		return true
	}
	name := strings.ToLower(lastOpenAIModelSegment(model))
	if isClaudeAnthropicModel(model) || isOpenAIImageGenerationModel(name) || strings.HasPrefix(name, "dall-e") {
		return false
	}
	if platform, known := DetectModelPlatform(model); known && platform != PlatformOpenAI {
		return false
	}
	platform, known := DetectModelPlatform(name)
	return known && platform == PlatformOpenAI
}

func cacheControlEndpointAllowed(path string) bool {
	path = strings.TrimRight(path, "/")
	return strings.HasSuffix(path, "/responses") || strings.HasSuffix(path, "/responses/compact") ||
		strings.HasSuffix(path, "/chat/completions") || strings.HasSuffix(path, "/embeddings")
}

func (u *OpenAIUsage) hasImageUsage() bool {
	return u.cacheReadMediaObserved || u.ImageInputTokens != 0 || u.ImageCacheReadTokens != 0 || u.ImageOutputTokens != 0
}

// OpenAI input_tokens already includes cache reads and writes. Keep the total
// intact so billingUsageTokens subtracts only the retained cached portion.
func (u *OpenAIUsage) controlCacheReads(key *APIKey, requestID string) {
	if u.CacheReadInputTokens <= 0 || !groupCacheControlEnabled(apiKeyGroup(key)) || u.hasImageUsage() {
		return
	}
	writes := u.billingUsageTokens().CacheCreationTokens
	if writes < 0 || u.InputTokens < u.CacheReadInputTokens || u.InputTokens-u.CacheReadInputTokens < writes {
		return
	}
	u.CacheReadInputTokens = controlledCacheReads(key, requestID, u.InputTokens, u.CacheReadInputTokens)
}

// Internal turns are priced separately. Split the request's retained reads
// proportionally, carrying remainders so their sum exactly matches the log.
func (r *OpenAIForwardResult) controlCacheReads(key *APIKey, requestID string) {
	if r.skipCacheControl || r.ImageEndpoint || r.ImageCount > 0 || r.VideoCount > 0 || r.AudioUsage != nil ||
		r.Usage.CacheReadInputTokens <= 0 || !groupCacheControlEnabled(apiKeyGroup(key)) ||
		!cacheControlModelAllowed(r.Model) || !cacheControlModelAllowed(r.UpstreamModel) ||
		!cacheControlModelAllowed(r.BillingModel) || !cacheControlModelAllowed(r.UpstreamResponseModel) {
		return
	}
	for i := range r.TurnUsages {
		if r.TurnUsages[i].hasImageUsage() {
			return
		}
	}
	reads := r.Usage.CacheReadInputTokens
	r.Usage.controlCacheReads(key, requestID)
	kept := r.Usage.CacheReadInputTokens
	if kept == reads || len(r.TurnUsages) == 0 {
		return
	}
	r.TurnUsages = slices.Clone(r.TurnUsages)
	for i := range r.TurnUsages {
		turn := &r.TurnUsages[i]
		n := turn.CacheReadInputTokens
		if n <= 0 || reads <= 0 {
			continue
		}
		share := scaleTokenCount(min(n, reads), kept, reads)
		turn.CacheReadInputTokens = share
		kept -= share
		reads -= n
	}
}
