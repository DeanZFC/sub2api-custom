package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// CacheDiagnostics serves a single comparison on demand. Do not expose the
// full UsageLog, raw session identifier, user agent or related account data.
func (h *UsageHandler) CacheDiagnostics(c *gin.Context) {
	if _, ok := fullUsageAdmin(c, service.ErrCacheDiagnosticsDenied); !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		response.BadRequest(c, "Invalid usage ID")
		return
	}
	current, previous, err := h.usageService.GetCacheDiagnosticPair(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if current == nil || current.UserID <= 0 || current.APIKeyID <= 0 {
		response.ErrorFrom(c, service.ErrUsageLogNotFound)
		return
	}
	scope := "api_key"
	if current.SessionID != nil && *current.SessionID != "" {
		scope = "session"
	}
	response.Success(c, gin.H{
		"current":          cacheDiagnosticRow(current),
		"previous":         cacheDiagnosticRow(previous),
		"comparison_scope": scope,
	})
}

func cacheDiagnosticRow(row *service.UsageLog) gin.H {
	if row == nil {
		return nil
	}
	value := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return gin.H{
		"id":                    row.ID,
		"created_at":            row.CreatedAt,
		"account_id":            row.AccountID,
		"model":                 firstNonEmpty(row.RequestedModel, row.Model),
		"upstream_model":        firstNonEmpty(value(row.UpstreamModel), row.Model),
		"inbound_endpoint":      value(row.InboundEndpoint),
		"upstream_endpoint":     value(row.UpstreamEndpoint),
		"input_tokens":          row.InputTokens,
		"cache_creation_tokens": row.CacheCreationTokens,
		"cache_read_tokens":     row.CacheReadTokens,
		"output_tokens":         row.OutputTokens,
		"duration_ms":           row.DurationMs,
		"native_compaction_v2":  row.NativeCompactionV2,
		"upstream_request_id":   row.UpstreamRequestID,
		"diagnostics":           row.CacheDiagnostics,
	}
}
