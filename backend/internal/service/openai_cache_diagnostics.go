package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const cacheDiagnosticPrefixBytes = 4096

// These fingerprints describe the JSON sent to the immediate upstream. They
// do not estimate token boundaries or the provider's internal cache key.
func (s *OpenAIGatewayService) cacheDiagnosticsForRequest(c *gin.Context, body []byte) *CacheDiagnostics {
	return s.cacheDiagnosticsForKey(getAPIKeyIDFromContext(c), body)
}

func (s *OpenAIGatewayService) cacheDiagnosticsForKey(apiKeyID int64, body []byte) *CacheDiagnostics {
	if s == nil || s.cfg == nil || s.cfg.JWT.Secret == "" || apiKeyID <= 0 || len(body) == 0 {
		return nil
	}
	root := openAIRequestPayloadView(body)
	if !root.IsObject() {
		return nil
	}

	// Domain separation and a per-key scope prevent cross-customer comparisons
	// and offline guessing of low-entropy system prompts. A rotation produces
	// a different scope marker, not a spurious "all fields changed" result.
	derive := hmac.New(sha256.New, []byte(s.cfg.JWT.Secret))
	derive.Write([]byte("sub2api/cache-diagnostics/v1\x00" + strconv.FormatInt(apiKeyID, 10)))
	key := derive.Sum(nil)
	d := &CacheDiagnostics{Version: 1, ScopeHash: cacheDigest(key, "scope", "v1")}
	system := hmac.New(sha256.New, key)
	tools := hmac.New(sha256.New, key)
	var hasSystem, hasTools bool
	var input gjson.Result
	// Parse the envelope once. No slices referencing the request escape this call.
	root.ForEach(func(k, v gjson.Result) bool {
		if v.Type == gjson.Null {
			return true
		}
		switch k.Str {
		case "input":
			input = v
		case "messages":
			if !input.Exists() {
				input = v
			}
		case "prompt_cache_key":
			if v.Type == gjson.String && strings.TrimSpace(v.Str) != "" {
				d.PromptCacheKeyHash = cacheDigest(key, "prompt_cache_key", v.Str)
			}
		case "instructions", "system":
			writeCachePart(system, k.Str, v.Raw)
			hasSystem = true
		case "tools", "functions":
			writeCachePart(tools, k.Str, v.Raw)
			hasTools = true
		}
		return true
	})
	if input.Exists() {
		d.PrefixBytes = min(len(input.Raw), cacheDiagnosticPrefixBytes)
		d.PrefixHash = cacheDigest(key, "prefix", input.Raw[:d.PrefixBytes])
	}
	if input.IsArray() {
		input.ForEach(func(_, item gjson.Result) bool {
			if !item.IsObject() {
				return true
			}
			if item.Get("type").Str == "compaction_trigger" {
				d.CompactionTrigger = true
			}
			switch role := item.Get("role").Str; role {
			case "system", "developer":
				writeCachePart(system, role, item.Raw)
				hasSystem = true
			}
			return true
		})
	}
	if hasSystem {
		d.SystemHash = cacheDigestHex(system)
	}
	if hasTools {
		d.ToolsHash = cacheDigestHex(tools)
	}
	return d
}

// Frame each part so adjacent messages cannot be confused with a single one.
func writeCachePart(h hash.Hash, label, value string) {
	h.Write([]byte(label))
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(value)))
	h.Write(size[:])
	h.Write([]byte(value))
}

func cacheDigest(key []byte, label, value string) string {
	h := hmac.New(sha256.New, key)
	writeCachePart(h, label, value)
	return cacheDigestHex(h)
}

func cacheDigestHex(h hash.Hash) string {
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// Copy the per-attempt snapshot before adding the terminal usage evidence.
// Never infer an explicit zero from a missing or ambiguous provider counter.
func (r *OpenAIForwardResult) usageCacheDiagnostics() *CacheDiagnostics {
	if r.CacheDiagnostics == nil {
		return nil
	}
	d := *r.CacheDiagnostics
	d.CacheUsageReported = r.Usage.CacheUsageReported || r.Usage.CacheReadKnown
	d.CacheReadKnown = r.Usage.CacheReadKnown
	return &d
}
