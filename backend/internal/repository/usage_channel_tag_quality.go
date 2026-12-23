package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

var _ service.UsageChannelTagQualityRepository = (*usageLogRepository)(nil)

// Select one physical row per diagnostic before reading the large JSON evidence.
// Before probe_id was recorded every group projection shared the same timestamps.
// A NULL tag in the report means no historical snapshot, zero means untagged.
const channelTagQualitySQL = `WITH picked AS (
 SELECT max(id) AS id
 FROM intelligence_probe_results
 WHERE finished_at >= $1 AND finished_at < $2 AND ($3 = '' OR model = $3)
 GROUP BY probe_id, CASE WHEN probe_id IS NULL THEN (plan_id,account_id,model,kind,started_at,finished_at) END
), observations AS (
 SELECT x.*,
   CASE WHEN kind='capability' THEN NULLIF(detail #>> '{comparison,id}','') END AS batch,
   NOT (detail @> '{"execution_failed":true}' OR detail @> '{"deferred":true}') AS completed
 FROM picked JOIN intelligence_probe_results x USING(id)
), scored AS (
 SELECT plan_id,model,account_id,finished_at,batch,request_count,failed_request_count,
   CASE WHEN probe_id IS NOT NULL THEN COALESCE(channel_tag_id,0)
        WHEN batch IS NOT NULL THEN COALESCE((detail #>> '{comparison,channel_tag_id}')::bigint,0)
   END AS tag_id,
   CASE WHEN kind='fingerprint' AND completed THEN
     CASE WHEN status IN ('match','deviation') THEN status
          WHEN status='pass' AND detail->>'status'='match' THEN 'match'
          WHEN status='fail' AND detail->>'status'='deviation' THEN 'deviation' END
   END AS fingerprint,
   CASE WHEN kind='capability' AND completed AND status IN ('pass','fail')
         AND detail->>'verdict'=status AND jsonb_typeof(detail->'answers')='array' THEN (
     SELECT count(*) FILTER (WHERE a->>'verdict'='pass')
     FROM jsonb_array_elements(detail->'answers') a
     HAVING count(*)=3 AND count(*) FILTER (WHERE a->>'verdict' IN ('pass','fail'))=3
       AND bool_or(a->>'key' LIKE 'candy-_%') AND bool_or(a->>'key' LIKE 'state-_%')
       AND bool_or(a->>'key' LIKE 'instructions-_%')
   ) END AS correct
 FROM observations
), shared AS (
 -- Test cross-tag participation before narrowing an account drill-down to one tag.
 SELECT plan_id,model,batch
 FROM scored WHERE batch IS NOT NULL AND correct IS NOT NULL AND tag_id>0
 GROUP BY plan_id,model,batch HAVING count(DISTINCT tag_id)>1
), samples AS (
 SELECT s.*,
   CASE WHEN s.tag_id>0 AND s.correct IS NOT NULL THEN shared.batch END AS matched,
   CASE WHEN $5::bigint IS NOT NULL THEN account_id END AS detail_account,
   CASE WHEN $5::bigint IS NULL AND tag_id IS NOT NULL THEN
     to_char(finished_at AT TIME ZONE $4,'YYYY-MM-DD') END AS day
 FROM scored s LEFT JOIN shared USING(plan_id,model,batch)
 WHERE ($5::bigint IS NULL OR tag_id=$5)
   AND (tag_id IS NULL OR request_count>0 OR correct IS NOT NULL OR fingerprint IS NOT NULL)
), totals AS (
 SELECT tag_id, detail_account, day, count(*) AS observations, count(DISTINCT account_id) AS accounts,
   count(correct) AS graded, count(*) FILTER (WHERE correct>=2) AS passed,
   count(*) FILTER (WHERE correct=3) AS perfect, count(matched) AS matched_graded,
   count(matched) FILTER (WHERE correct>=2) AS matched_passed,
   count(matched) FILTER (WHERE correct=3) AS matched_perfect,
   count(DISTINCT matched) AS matched_batches, count(fingerprint) AS decided,
   count(*) FILTER (WHERE fingerprint='deviation') AS deviated,
   sum(request_count) AS requests, sum(failed_request_count) AS failed_requests
 FROM samples
 GROUP BY GROUPING SETS ((tag_id,detail_account),(tag_id,day))
 HAVING GROUPING(day)=1 OR day IS NOT NULL
)
SELECT t.*,COALESCE(a.name,'') FROM totals t LEFT JOIN accounts a ON a.id=t.detail_account
ORDER BY t.day NULLS FIRST, t.graded DESC, t.tag_id, t.detail_account`

func (r *usageLogRepository) GetChannelTagQuality(ctx context.Context, f service.ChannelTagQualityFilter) (*service.ChannelTagQualityReport, error) {
	out := &service.ChannelTagQualityReport{
		Models: []string{}, Items: []service.ChannelTagQualityRow{}, Trend: []service.ChannelTagQualityRow{},
	}
	// Keep the model selector independent of the currently selected model.
	if f.ChannelTagID == nil {
		const models = `SELECT ARRAY(SELECT DISTINCT model FROM intelligence_probe_results
 WHERE finished_at >= $1 AND finished_at < $2 ORDER BY model)`
		if err := scanSingleRow(ctx, r.sql, models, []any{f.Start, f.End}, pq.Array(&out.Models)); err != nil {
			return nil, err
		}
	}
	rows, err := r.sql.QueryContext(ctx, channelTagQualitySQL, f.Start, f.End, f.Model, f.Timezone, f.ChannelTagID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v service.ChannelTagQualityRow
		var tag, account sql.NullInt64
		var day sql.NullString
		var observations int64
		if err := rows.Scan(&tag, &account, &day, &observations, &v.AccountCount,
			&v.Graded, &v.Passed, &v.Perfect, &v.MatchedGraded, &v.MatchedPassed, &v.MatchedPerfect,
			&v.MatchedBatches, &v.FingerprintDecided, &v.FingerprintDeviated, &v.Requests, &v.FailedRequests,
			&v.AccountName); err != nil {
			return nil, err
		}
		if !tag.Valid {
			out.Unattributed = observations
			continue
		}
		v.ChannelTagID, v.AccountID, v.Day = tag.Int64, account.Int64, day.String
		if day.Valid {
			out.Trend = append(out.Trend, v)
		} else {
			out.Items = append(out.Items, v)
		}
	}
	return out, rows.Err()
}
