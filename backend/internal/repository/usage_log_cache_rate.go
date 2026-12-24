package repository

import "github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"

const usageLogCacheNumeratorSQL = usagestats.CacheNumeratorSQL
const usageLogCacheDenominatorSQL = usagestats.CacheDenominatorSQL
const usageLogCacheRateSQL = usagestats.CacheRateSQL

// A cache adjustment moves tokens only between ordinary input and reads.
// Old and unchanged rows have no override. Keep explicit upstream zeroes.
const (
	upstreamInputSQL = "COALESCE(input_tokens + (cache_read_tokens - upstream_cache_read_tokens), input_tokens)"
	upstreamReadsSQL = "COALESCE(upstream_cache_read_tokens, cache_read_tokens)"
	upstreamInputUL  = "COALESCE(ul.input_tokens + (ul.cache_read_tokens - ul.upstream_cache_read_tokens), ul.input_tokens)"
	upstreamReadsUL  = "COALESCE(ul.upstream_cache_read_tokens, ul.cache_read_tokens)"
)

// Account and channel analyses measure upstream usage. Customer reports keep
// the billed split, including the general usage dashboard and user exports.
func usageCacheExpressions(f UsageLogFilters) (input, reads, rate string) {
	if f.AccountID > 0 || f.HasTagFilter() || f.ModelFilterSource == usagestats.ModelSourceUpstream {
		return upstreamInputSQL, upstreamReadsSQL, usagestats.UpstreamCacheRateSQL
	}
	return "input_tokens", "cache_read_tokens", usageLogCacheRateSQL
}
