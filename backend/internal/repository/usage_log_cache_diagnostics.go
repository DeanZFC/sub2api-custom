package repository

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Keep diagnostic data out of the common usage list, export and reporting paths.
// A missing fingerprint must never prevent a usage record from being billed.
func cacheDiagnosticsJSON(d *service.CacheDiagnostics) any {
	if d == nil {
		return nil
	}
	b, err := json.Marshal(d)
	if err != nil {
		return nil
	}
	return string(b)
}

const cacheDiagnosticColumns = `
	id, created_at, COALESCE(user_id, 0) AS user_id, COALESCE(api_key_id, 0) AS api_key_id,
	group_id, account_id, NULLIF(BTRIM(session_id), '') AS session_id,
	model, COALESCE(NULLIF(BTRIM(requested_model), ''), model) AS requested_model,
	upstream_model, NULLIF(BTRIM(inbound_endpoint), '') AS inbound_endpoint, upstream_endpoint,
	upstream_request_id, native_compaction_v2, input_tokens, cache_creation_tokens, cache_read_tokens,
	output_tokens, duration_ms, cache_diagnostics`

// Read both rows from one snapshot. The previous lookup uses the existing
// (api_key_id, created_at) index. Do not match two unrelated keyless records or
// silently substitute another session when an explicit session has no history.
const cacheDiagnosticPairSQL = `
	WITH anchor AS (
		SELECT ` + cacheDiagnosticColumns + ` FROM usage_logs WHERE id = $1
	)
	SELECT * FROM anchor
	UNION ALL
	SELECT prev.* FROM anchor a
	CROSS JOIN LATERAL (
		SELECT ` + cacheDiagnosticColumns + ` FROM usage_logs p
		WHERE a.user_id > 0 AND a.api_key_id > 0
		  AND p.user_id = a.user_id AND p.api_key_id = a.api_key_id
		  AND p.created_at >= a.created_at - INTERVAL '24 hours'
		  AND (p.created_at, p.id) < (a.created_at, a.id)
		  AND COALESCE(NULLIF(BTRIM(p.requested_model), ''), p.model) = a.requested_model
		  AND NULLIF(BTRIM(p.session_id), '') IS NOT DISTINCT FROM a.session_id
		  AND (a.session_id IS NOT NULL OR BTRIM(p.inbound_endpoint) = a.inbound_endpoint)
		ORDER BY p.created_at DESC, p.id DESC
		LIMIT 1
	) prev
	ORDER BY created_at DESC, id DESC`

func (r *usageLogRepository) GetCacheDiagnosticPair(ctx context.Context, id int64) (*service.UsageLog, *service.UsageLog, error) {
	rows, err := r.sql.QueryContext(ctx, cacheDiagnosticPairSQL, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var current, previous *service.UsageLog
	for rows.Next() {
		var log service.UsageLog
		var diagnostics []byte
		if err := rows.Scan(
			&log.ID, &log.CreatedAt, &log.UserID, &log.APIKeyID,
			&log.GroupID, &log.AccountID, &log.SessionID,
			&log.Model, &log.RequestedModel, &log.UpstreamModel, &log.InboundEndpoint, &log.UpstreamEndpoint,
			&log.UpstreamRequestID, &log.NativeCompactionV2, &log.InputTokens, &log.CacheCreationTokens, &log.CacheReadTokens,
			&log.OutputTokens, &log.DurationMs, &diagnostics,
		); err != nil {
			return nil, nil, err
		}
		if len(diagnostics) > 0 {
			if err := json.Unmarshal(diagnostics, &log.CacheDiagnostics); err != nil {
				return nil, nil, err
			}
		}
		if current == nil {
			current = &log
		} else {
			previous = &log
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if current == nil {
		return nil, nil, service.ErrUsageLogNotFound
	}
	return current, previous, nil
}
