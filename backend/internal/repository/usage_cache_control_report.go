package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Use the split and pricing captured on the request, independent of subsequent
// policy, account pricing or channel membership changes. Legacy unit prices are
// only estimates: mixed turns and model selection cannot be reconstructed.
// Aggregate before joining names, with all breakdowns from one snapshot.
func (r *usageLogRepository) GetCacheControlReport(ctx context.Context, f service.CacheControlReportFilter) (*service.CacheControlReport, error) {
	model := resolveModelDimensionExpression(usagestats.ModelSourceRequested)
	query := `
WITH adjusted AS (
 SELECT (created_at AT TIME ZONE $3)::date AS day,
        COALESCE(channel_id, 0) AS channel, COALESCE(group_id, 0) AS grp, ` + model + ` AS requested,
        upstream_cache_read_tokens::bigint - cache_read_tokens AS tokens,
        cache_control_cost_delta AS recorded,
        CASE WHEN cache_control_cost_delta IS NULL AND actual_cost > 0
                  AND billing_mode = 'token' AND input_tokens > 0 AND cache_read_tokens > 0
             THEN rate_multiplier * (
                (CASE WHEN service_tier_surcharge_waived THEN (service_tier_waiver->>'input_cost')::numeric ELSE input_cost END) / input_tokens
              - (CASE WHEN service_tier_surcharge_waived THEN (service_tier_waiver->>'cache_read_cost')::numeric ELSE cache_read_cost END) / cache_read_tokens
             )
        END AS estimated_unit_delta
 FROM usage_logs
 WHERE created_at >= $1 AND created_at < $2
   AND upstream_cache_read_tokens IS NOT NULL AND upstream_cache_read_tokens <> cache_read_tokens
   AND ($4::bigint IS NULL OR COALESCE(channel_id,0) = $4)
   AND ($5::bigint IS NULL OR COALESCE(group_id,0) = $5)
   AND ($6::bigint IS NULL OR user_id = $6)
   AND ($7::text = '' OR ` + model + ` = $7)
   AND ($8::smallint IS NULL OR billing_type = $8)
), priced AS (
 SELECT *, COALESCE(recorded, CASE WHEN NOT $9::boolean THEN ROUND(tokens * estimated_unit_delta, 8) END) AS delta
 FROM adjusted
), totals AS (
 SELECT day, channel, grp, requested,
        COUNT(*) FILTER (WHERE tokens > 0) AS cap_requests,
        COALESCE(SUM(tokens) FILTER (WHERE tokens > 0), 0) AS cap_tokens,
        SUM(delta) FILTER (WHERE tokens > 0) AS cap_amount,
        COUNT(*) FILTER (WHERE tokens < 0) AS floor_requests,
        COALESCE(SUM(-tokens) FILTER (WHERE tokens < 0), 0) AS floor_tokens,
        SUM(-delta) FILTER (WHERE tokens < 0) AS floor_amount,
        SUM(delta) AS net_amount,
        COUNT(estimated_unit_delta) AS estimated,
        COUNT(*) FILTER (WHERE recorded IS NULL AND estimated_unit_delta IS NULL) AS unpriced
 FROM priced
 GROUP BY GROUPING SETS ((), (day), (channel), (grp), (requested))
)
SELECT CASE WHEN day IS NOT NULL THEN 'day' WHEN channel IS NOT NULL THEN 'channel'
            WHEN grp IS NOT NULL THEN 'group' WHEN requested IS NOT NULL THEN 'model' ELSE 'summary' END,
       COALESCE(to_char(day, 'YYYY-MM-DD'), channel::text, grp::text, requested, ''),
       COALESCE(c.name, g.name, ''),
       cap_requests, cap_tokens, cap_amount, floor_requests, floor_tokens, floor_amount, net_amount, estimated, unpriced
FROM totals
LEFT JOIN channels c ON c.id = channel
LEFT JOIN groups g ON g.id = grp
ORDER BY day DESC NULLS LAST, cap_tokens + floor_tokens DESC, 2`
	rows, err := r.sql.QueryContext(ctx, query, f.Start, f.End, f.Start.Location().String(),
		f.ChannelID, f.GroupID, f.UserID, f.Model, f.BillingType, f.ExactOnly)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	report := &service.CacheControlReport{
		Days: []service.CacheControlRow{}, Channels: []service.CacheControlRow{},
		Groups: []service.CacheControlRow{}, Models: []service.CacheControlRow{},
	}
	for rows.Next() {
		var kind string
		var row service.CacheControlRow
		if err := rows.Scan(&kind, &row.Key, &row.Name,
			&row.CapRequests, &row.CapTokens, &row.CapAmount,
			&row.FloorRequests, &row.FloorTokens, &row.FloorAmount,
			&row.NetAmount, &row.EstimatedRequests, &row.UnpricedRequests); err != nil {
			return nil, err
		}
		switch kind {
		case "day":
			report.Days = append(report.Days, row)
		case "channel":
			report.Channels = append(report.Channels, row)
		case "group":
			report.Groups = append(report.Groups, row)
		case "model":
			report.Models = append(report.Models, row)
		case "summary":
			report.Summary = row.CacheControlMetrics
		}
	}
	return report, rows.Err()
}
