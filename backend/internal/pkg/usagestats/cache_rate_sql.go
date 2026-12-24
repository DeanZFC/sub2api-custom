package usagestats

// Cache eligibility for usage reports, which also contain non-streaming requests.
const cacheEligible = "(COALESCE(request_type, 0) NOT IN (1, 4, 6) AND (stream = TRUE OR openai_ws_mode = TRUE) AND (api_key_id IS NOT NULL OR (quality_usage->>'cache_read_tokens' IS NOT NULL AND quality_usage->>'input_tokens' IS NOT NULL)))"
const CacheNumeratorSQL = "COALESCE(SUM(GREATEST(cache_read_tokens, 0)) FILTER (WHERE " + cacheEligible + "), 0)"
const CacheDenominatorSQL = "COALESCE(SUM(GREATEST(input_tokens::bigint - COALESCE(image_input_tokens, 0), 0) + GREATEST(cache_creation_tokens, 0) + GREATEST(cache_read_tokens, 0)) FILTER (WHERE " + cacheEligible + "), 0)"
const CacheRateSQL = CacheNumeratorSQL + "::double precision / NULLIF(" + CacheDenominatorSQL + ", 0)"

// The eligible prompt total is unchanged by cache control. Substitute only the
// numerator for upstream reports and keep the same eligibility as billing.
const UpstreamCacheRateSQL = "COALESCE(SUM(GREATEST(COALESCE(upstream_cache_read_tokens, cache_read_tokens), 0)) FILTER (WHERE " + cacheEligible + "), 0)::double precision / NULLIF(" + CacheDenominatorSQL + ", 0)"
