package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.PublicIntelligenceRepository = (*scheduledTestResultRepository)(nil)

// Qualify the source group against today's entitlements. Joining current
// account_groups here would move historical results to another user's pool.
const intelligenceEntitledGroups = `SELECT g.id,g.name FROM groups g
 WHERE g.deleted_at IS NULL AND g.status='active' AND (
 (NOT g.is_exclusive AND g.subscription_type<>'subscription')
 OR EXISTS(SELECT 1 FROM user_allowed_groups ag WHERE ag.user_id=$1 AND ag.group_id=g.id)
 OR EXISTS(SELECT 1 FROM user_subscriptions s WHERE s.user_id=$1 AND s.group_id=g.id
 AND s.deleted_at IS NULL AND s.status='active' AND s.starts_at<=NOW() AND s.expires_at>NOW()))`

// Read the opt-in in the same database snapshot as the result, including direct
// requests for a previously visible round.
const intelligenceRoundsVisibleSQL = `EXISTS (SELECT 1 FROM settings WHERE key='` + service.SettingKeyIntelligenceRoundsVisible + `' AND value='true')`
const intelligencePlanVisible = intelligenceRoundsVisibleSQL + ` AND p.enabled AND jsonb_typeof(p.protection->'intelligence')='object'`

func (r *scheduledTestResultRepository) PublicIntelligenceDirectory(ctx context.Context, user int64) (*service.PublicIntelligenceDirectory, error) {
	// The established legacy projector performs account and plan visibility checks.
	// Selecting just the group ID lets Postgres omit all output and diagnostic fields.
	var dir service.PublicIntelligenceDirectory
	var raw []byte
	err := r.db.QueryRowContext(ctx, scheduledTestVisibleProjectionCTE+scheduledTestVisibleAccessCTE+`,
 legacy AS (SELECT DISTINCT group_id FROM visible_results WHERE status IN ('success','passed','failed','error')),
 entitled_groups AS (`+intelligenceEntitledGroups+`),
 selected AS (SELECT g.id, models.model FROM entitled_groups g
 JOIN scheduled_test_plans p ON g.id=ANY(p.group_ids) AND `+intelligencePlanVisible+`
 CROSS JOIN LATERAL unnest(CASE WHEN cardinality(p.model_ids)>0 THEN p.model_ids ELSE ARRAY[p.model_id] END) models(model)), visible_groups AS (
 SELECT g.id,g.name,COALESCE(array_agg(DISTINCT sel.model ORDER BY sel.model) FILTER (WHERE sel.model IS NOT NULL),'{}'::text[]) AS models,
 l.group_id IS NOT NULL AS has_legacy_results FROM entitled_groups g LEFT JOIN selected sel ON sel.id=g.id LEFT JOIN legacy l ON l.group_id=g.id
 WHERE sel.id IS NOT NULL OR l.group_id IS NOT NULL GROUP BY g.id,g.name,l.group_id)
 SELECT `+intelligenceRoundsVisibleSQL+`, COALESCE(json_agg(g ORDER BY g.name,g.id),'[]'::json) FROM visible_groups g`, user).Scan(&dir.RoundsVisible, &raw)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &dir.Groups); err != nil {
		return nil, err
	}
	return &dir, nil
}

// Select completed runs before projecting their results so each model filter
// has its own recent history and cannot expose a partially completed run.
const publicIntelligenceWindow = `WITH entitled AS (` + intelligenceEntitledGroups + `),
 recent AS MATERIALIZED (SELECT b.run_id,b.started_at,b.finished_at
 FROM intelligence_rounds b JOIN scheduled_test_plans p ON p.id=b.plan_id
 JOIN entitled eg ON eg.id=$2 AND eg.id=ANY(p.group_ids)
 WHERE ` + intelligencePlanVisible + ` AND b.finished_at IS NOT NULL
 AND EXISTS(SELECT 1 FROM intelligence_round_targets t WHERE t.run_id=b.run_id AND t.group_id=$2 AND ($3='' OR t.model=$3))
 ORDER BY b.finished_at DESC,b.run_id DESC LIMIT 20),
 results AS (
 SELECT b.run_id,t.alias,t.model,t.effort,r.id AS result_id,r.status,
 r.execution_info->'intelligence'->>'auto_verdict' AS auto_verdict,
 CASE WHEN rv.verdict='fail' AND r.execution_info->'intelligence'->>'artwork'='default' AND r.output_kind='html' AND octet_length(r.output_html)>0 THEN 'veto'
 WHEN r.execution_info->'intelligence'->>'auto_verdict' IS DISTINCT FROM 'pass' THEN 'skipped'
 WHEN r.execution_info->'intelligence'->>'artwork'='not_selected' THEN 'not_selected'
 WHEN r.execution_info->'intelligence'->>'artwork' IS DISTINCT FROM 'default'
   OR r.output_kind<>'html' OR octet_length(r.output_html)=0 THEN 'missing'
 WHEN rv.verdict='pass' THEN 'approved' ELSE 'default' END AS artwork
 FROM recent b JOIN intelligence_round_targets t ON t.run_id=b.run_id AND t.group_id=$2 AND ($3='' OR t.model=$3)
 LEFT JOIN scheduled_test_results r ON r.id=t.result_id
 LEFT JOIN intelligence_artwork_reviews rv ON rv.result_id=t.result_id),
 targets AS (
 SELECT results.*,
 CASE WHEN artwork='veto' THEN 3
 WHEN status IN ('failed','error') THEN 1
 WHEN auto_verdict='confirmed' THEN 3
 WHEN auto_verdict='suspect' THEN 2
 WHEN artwork IN ('approved','default','not_selected') THEN 0 ELSE 1 END AS severity
 FROM results)`

// Each account contributes its worst conclusive result per model. A model
// passes if at least one account passed it. Only the round state is public.
func (r *scheduledTestResultRepository) PublicIntelligenceRounds(ctx context.Context, user, group int64, model string) ([]service.PublicIntelligenceRound, error) {
	rows, err := r.db.QueryContext(ctx, publicIntelligenceWindow+`, model_accounts AS (
 SELECT run_id,model,alias,MAX(severity) FILTER (WHERE severity IN (0,3)) AS decided
 FROM targets GROUP BY run_id,model,alias),
 models AS (SELECT run_id,model,MIN(decided) AS decided FROM model_accounts GROUP BY run_id,model)
 SELECT b.run_id,b.started_at,b.finished_at,
 CASE WHEN bool_or(m.decided=0) AND bool_or(m.decided=3) THEN 'partial'
 WHEN bool_or(m.decided IS NULL) THEN 'unknown'
 WHEN bool_or(m.decided=0) THEN 'pass' ELSE 'degraded' END
 FROM recent b JOIN models m ON m.run_id=b.run_id
 GROUP BY b.run_id,b.started_at,b.finished_at ORDER BY b.finished_at,b.run_id`, user, group, model)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.PublicIntelligenceRound{}
	for rows.Next() {
		var round service.PublicIntelligenceRound
		if err := rows.Scan(&round.ID, &round.StartedAt, &round.FinishedAt, &round.State); err != nil {
			return nil, err
		}
		out = append(out, round)
	}
	return out, rows.Err()
}

func publicChecks(raw []byte) ([]service.PublicIntelligenceCheck, error) {
	var data struct {
		Ordered        bool                              `json:"ordered"`
		Checks         []service.PublicIntelligenceCheck `json:"checks"`
		Consecutive429 int                               `json:"consecutive_429"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &data); err != nil {
			return nil, err
		}
	}
	if data.Ordered {
		return data.Checks, nil
	}
	recorded := make(map[string]service.PublicIntelligenceCheck, len(data.Checks))
	for _, check := range data.Checks {
		recorded[check.Key] = check
	}
	out := make([]service.PublicIntelligenceCheck, 0, 4)
	for _, k := range []string{"fingerprint", "codex_state", "candy", "http_429"} {
		c, ok := recorded[k]
		// Only historical rounds can have the two retired checks.
		if !ok && (k == "fingerprint" || k == "codex_state") {
			continue
		}
		if !ok || (c.Status != "pass" && c.Status != "fail" && c.Status != "unknown") {
			c = service.PublicIntelligenceCheck{Key: k, Status: "unknown"}
		}
		if k == "http_429" {
			c.Key = "rate_limit"
			if data.Consecutive429 > 0 {
				c.Detail = fmt.Sprintf("%d/3", data.Consecutive429)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// Randomize successful samples per model using the run ID as a seed. Reopening
// a round or filtering it by model cannot cycle through the group's accounts.
func (r *scheduledTestResultRepository) PublicIntelligenceRoundDetails(ctx context.Context, user, group int64, model, run string) (*service.PublicIntelligenceRoundDetails, error) {
	rows, err := r.db.QueryContext(ctx, publicIntelligenceWindow+`, model_samples AS (
 SELECT DISTINCT ON (model) run_id,model,effort,result_id,artwork
 FROM targets WHERE run_id=$4 AND status IN ('success','passed') AND severity=0
 ORDER BY model,md5(run_id || ':' || result_id::text),result_id),
 samples AS (SELECT * FROM model_samples ORDER BY model LIMIT 2)
 SELECT s.model,COALESCE(s.effort,''),COALESCE(s.artwork,''),(r.execution_info->'intelligence') - 'responses' - 'candy_response_text' - 'candy_error_message',COALESCE(r.output_html,'')
 FROM recent b LEFT JOIN samples s ON s.run_id=b.run_id LEFT JOIN scheduled_test_results r ON r.id=s.result_id
 WHERE b.run_id=$4 ORDER BY s.model`, user, group, model, run)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := &service.PublicIntelligenceRoundDetails{Samples: []service.PublicIntelligenceSample{}}
	visible := false
	for rows.Next() {
		var sample service.PublicIntelligenceSample
		var sampleModel sql.NullString
		var raw []byte
		if err := rows.Scan(&sampleModel, &sample.Effort, &sample.ArtworkStatus, &raw, &sample.OutputHTML); err != nil {
			return nil, err
		}
		visible = true
		if !sampleModel.Valid {
			continue // The authorized round has no successful artwork.
		}
		sample.Model = sampleModel.String
		sample.Verdict = "pass"
		sample.Checks, err = publicChecks(raw)
		if err != nil {
			return nil, err
		}
		var art struct {
			Names []string `json:"artwork_names"`
			HTML  []string `json:"artwork_html"`
		}
		if err := json.Unmarshal(raw, &art); err != nil {
			return nil, err
		}
		for i, name := range art.Names {
			if i < len(art.HTML) {
				sample.Artworks = append(sample.Artworks, service.PublicIntelligenceArtwork{Name: name, HTML: art.HTML[i]})
			}
		}
		out.Samples = append(out.Samples, sample)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !visible {
		return nil, sql.ErrNoRows
	}
	return out, nil
}
