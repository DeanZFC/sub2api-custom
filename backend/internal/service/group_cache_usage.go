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
	return g != nil && g.Platform == PlatformOpenAI && g.CacheControlEnabled &&
		g.CacheHitRateFloor >= 0 && g.CacheHitRateFloor <= g.CacheHitRateLimit && g.CacheHitRateLimit <= 100 &&
		(g.CacheHitRateFloor > 0 || g.CacheHitRateLimit < 100)
}

// The billing fingerprint includes token counts and amounts. Draw once per
// request, reproducibly across response frames, detached billing and retries.
// Rates are in basis points, inclusive of both ends of the jitter range.
func jitteredCacheRate(key *APIKey, requestID string, base, ceiling int) int {
	span := min(int(math.Round(key.Group.CacheHitRateJitterOrDefault()*100)), ceiling-base)
	if span <= 0 {
		return base
	}
	seed := xxhash.Sum64String(strconv.FormatInt(key.ID, 10) + ":" + requestID)
	return base + int(seed%uint64(span+1))
}

func controlledCacheReads(key *APIKey, requestID string, prompt, reads int) int {
	if prompt <= 0 || reads < 0 || prompt < reads || !groupCacheControlEnabled(apiKeyGroup(key)) {
		return reads
	}
	floor := int(math.Round(key.Group.CacheHitRateFloor * 100))
	limit := int(math.Round(key.Group.CacheHitRateLimit * 100))
	// Subtracting the floored complement gives a ceiling without overflow.
	minReads := prompt - scaleTokenCount(prompt, 10000-floor, 10000)
	if reads < minReads {
		if reads == 0 && !key.Group.CacheCompensateZero {
			return reads
		}
		// Jitter only when the actual rate breaches the configured floor.
		rate := jitteredCacheRate(key, requestID, floor, limit)
		// For a tiny prompt there may be no whole token in the interval.
		// Prefer the minimum in that case, consistently on repeated calls.
		return min(prompt-scaleTokenCount(prompt, 10000-rate, 10000), max(minReads, scaleTokenCount(prompt, limit, 10000)))
	}
	if limit == 10000 {
		return reads
	}
	maxReads := scaleTokenCount(prompt, jitteredCacheRate(key, requestID, limit, 10000), 10000)
	return min(reads, max(minReads, maxReads))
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

// OpenAI input_tokens already includes cache reads and writes. Only exchange
// ordinary input and cache reads, preserving totals and all cache writes.
func (u *OpenAIUsage) controlCacheReads(key *APIKey, requestID string) {
	if u.InputTokens <= 0 || u.CacheReadInputTokens < 0 || u.hasImageUsage() {
		return
	}
	writes := u.billingUsageTokens().CacheCreationTokens
	if writes < 0 || u.InputTokens < u.CacheReadInputTokens || u.InputTokens-u.CacheReadInputTokens < writes {
		return
	}
	adjusted := controlledCacheReads(key, requestID, u.InputTokens, u.CacheReadInputTokens)
	// Missing or ambiguous counters may still be parsed for legacy billing.
	// They never constitute evidence of a low (or zero) hit rate.
	if adjusted > u.CacheReadInputTokens && !u.CacheReadKnown {
		return
	}
	u.CacheReadInputTokens = min(adjusted, u.InputTokens-writes)
}

// Internal turns are priced separately. Retain reads in proportion to the
// original reads, or add them in proportion to each turn's ordinary input.
// Carry remainders so the sum exactly matches the request's adjusted usage.
func (r *OpenAIForwardResult) controlCacheReads(key *APIKey, requestID string) {
	if r.skipCacheControl || r.ImageEndpoint || r.ImageCount > 0 || r.VideoCount > 0 || r.AudioUsage != nil ||
		!groupCacheControlEnabled(apiKeyGroup(key)) ||
		!cacheControlModelAllowed(r.Model) || !cacheControlModelAllowed(r.UpstreamModel) ||
		!cacheControlModelAllowed(r.BillingModel) || !cacheControlModelAllowed(r.UpstreamResponseModel) {
		return
	}
	if r.cacheControlRequestID != "" {
		requestID = r.cacheControlRequestID
	}
	adjusted := r.Usage
	adjusted.controlCacheReads(key, requestID)
	remaining := r.Usage.CacheReadInputTokens
	target := adjusted.CacheReadInputTokens
	if target == remaining {
		return
	}
	if len(r.TurnUsages) == 0 {
		r.Usage = adjusted
		return
	}
	adding := target > remaining
	if adding {
		target -= remaining
		remaining = r.Usage.billingUsageTokens().InputTokens
	}
	turns := slices.Clone(r.TurnUsages)
	for i := range turns {
		turn := &turns[i]
		if turn.hasImageUsage() {
			return
		}
		n := turn.CacheReadInputTokens
		if adding {
			n = turn.billingUsageTokens().InputTokens
		}
		if n < 0 || n > remaining {
			return
		}
		if n == 0 {
			continue
		}
		share := scaleTokenCount(n, target, remaining)
		if adding {
			turn.CacheReadInputTokens += share
		} else {
			turn.CacheReadInputTokens = share
		}
		target -= share
		remaining -= n
	}
	if remaining == 0 {
		r.Usage = adjusted
		r.TurnUsages = turns
	}
}
