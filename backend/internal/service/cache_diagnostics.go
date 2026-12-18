package service

import (
	"context"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var ErrCacheDiagnosticsDenied = infraerrors.Forbidden("CACHE_DIAGNOSTICS_DENIED", "Cache diagnostics require full administrator access")

// CacheDiagnostics is an allowlist of non-reversible fingerprints and usage
// evidence. Never store prompts, tools, cache keys, or original JSON here.
type CacheDiagnostics struct {
	Version            int    `json:"version"`
	ScopeHash          string `json:"scope_hash"`
	PromptCacheKeyHash string `json:"prompt_cache_key_hash,omitempty"`
	PrefixHash         string `json:"prefix_hash,omitempty"`
	PrefixBytes        int    `json:"prefix_bytes"`
	SystemHash         string `json:"system_hash,omitempty"`
	ToolsHash          string `json:"tools_hash,omitempty"`
	CompactionTrigger  bool   `json:"compaction_trigger"`
	CacheUsageReported bool   `json:"cache_usage_reported"`
	CacheReadKnown     bool   `json:"cache_read_known"`
}

// Keep the diagnostic query off the usage list, export and sync paths.
func (s *UsageService) GetCacheDiagnosticPair(ctx context.Context, id int64) (*UsageLog, *UsageLog, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, nil, ErrCacheDiagnosticsDenied
	}
	type diagnosticReader interface {
		GetCacheDiagnosticPair(context.Context, int64) (*UsageLog, *UsageLog, error)
	}
	reader, ok := s.usageRepo.(diagnosticReader)
	if !ok {
		return nil, nil, errors.New("cache diagnostics unavailable")
	}
	return reader.GetCacheDiagnosticPair(ctx, id)
}
