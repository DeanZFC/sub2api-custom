package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// The 500-row admin history is a list of observations, not the sample population.
// Read all members of just the displayed batches, counting a shared account once
// across group projections. Never reconstruct a historical tag from accounts.
func (r *scheduledTestResultRepository) intelligenceCapabilityComparisons(ctx context.Context, planID int64, probes []service.IntelligenceProbeAdminResult) (map[string]*service.IntelligenceCapabilityComparison, error) {
	seen := make(map[string]bool)
	var ids []string
	for _, p := range probes {
		if p.ComparisonID != "" && !seen[p.ComparisonID] {
			seen[p.ComparisonID] = true
			ids = append(ids, p.ComparisonID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `WITH observed AS (
 SELECT DISTINCT ON (detail #>> '{comparison,id}', account_id)
  detail->'comparison' AS sample, status, detail
 FROM intelligence_probe_results
 WHERE plan_id=$1 AND kind='capability' AND detail ? 'comparison'
   AND detail #>> '{comparison,id}' = ANY($2::text[])
 ORDER BY detail #>> '{comparison,id}', account_id, finished_at DESC, id DESC
), scored AS (
 SELECT sample->>'id' AS batch, sample->>'source' AS source, sample->>'mapped_model' AS mapped_model,
  COALESCE(sample->>'platform','') AS platform, COALESCE(sample->>'protocol','') AS protocol,
  sample->>'reasoning_effort' AS effort, (sample->>'channel_tag_id')::bigint AS tag_id,
  CASE WHEN status IN ('pass','fail') AND detail->>'verdict'=status
    AND NOT (detail @> '{"execution_failed":true}' OR detail @> '{"deferred":true}')
    AND CASE WHEN jsonb_typeof(detail->'answers')='array' THEN jsonb_array_length(detail->'answers')=3
      AND (SELECT count(*) FROM jsonb_array_elements(detail->'answers') a WHERE a->>'verdict' IN ('pass','fail'))=3
      ELSE false END
    THEN status ELSE 'unknown' END AS grade
 FROM observed
)
 SELECT batch,source,mapped_model,effort,platform,protocol,COALESCE(tag_id,0),COALESCE(t.name,''),
  count(*) FILTER (WHERE grade='pass'),count(*) FILTER (WHERE grade='fail'),count(*) FILTER (WHERE grade='unknown')
 FROM scored LEFT JOIN account_channel_tags t ON t.id=tag_id
 GROUP BY batch,source,mapped_model,effort,platform,protocol,tag_id,t.name
 ORDER BY batch,count(*) DESC,tag_id`, planID, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]*service.IntelligenceCapabilityComparison, len(ids))
	for rows.Next() {
		var id string
		var meta service.IntelligenceCapabilityComparison
		var channel service.IntelligenceCapabilityChannel
		if err := rows.Scan(&id, &meta.Source, &meta.MappedModel, &meta.ReasoningEffort, &meta.Platform, &meta.Protocol,
			&channel.ChannelTagID, &channel.ChannelTagName, &channel.Passed, &channel.Failed, &channel.Unknown); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = &meta
		}
		c := out[id]
		c.Passed += channel.Passed
		c.Failed += channel.Failed
		c.Unknown += channel.Unknown
		c.Channels = append(c.Channels, channel)
	}
	return out, rows.Err()
}
