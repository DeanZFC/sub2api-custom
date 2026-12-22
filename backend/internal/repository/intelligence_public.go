package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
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
 -- A diagnostics-only run would disclose the probe verdict even if the
 -- public diagnostic summary suppressed it for lack of distinct accounts.
 r.execution_info->'intelligence'->>'ordered'='true' AND NOT jsonb_path_exists(
   r.execution_info->'intelligence', '$.checks[*] ? (@.key != "fingerprint" && @.key != "capability")'
 ) AS probes_only,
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
 CASE WHEN probes_only THEN 1
 WHEN artwork='veto' THEN 3
 WHEN status IN ('failed','error') THEN 1
 WHEN auto_verdict='confirmed' THEN 3
 WHEN auto_verdict='suspect' THEN 2
 WHEN artwork IN ('approved','default','not_selected') THEN 0 ELSE 1 END AS severity
 FROM results)`

// Use the same two public samples for the tab names and the visible results.
// The run ID seeds the selection so reopening a round keeps the same accounts.
const publicIntelligenceSampleJoins = ` LEFT JOIN LATERAL (
 SELECT DISTINCT ON (t.model) t.model,t.effort,t.result_id,t.artwork
 FROM targets t WHERE t.run_id=b.run_id AND t.status IN ('success','passed') AND t.severity=0
 ORDER BY t.model,md5(t.run_id || ':' || t.result_id::text),t.result_id LIMIT 2
 ) s ON true LEFT JOIN scheduled_test_results r ON r.id=s.result_id `

// Each account contributes its worst conclusive result per model. A model
// passes if at least one account passed it.
func (r *scheduledTestResultRepository) PublicIntelligenceRounds(ctx context.Context, user, group int64, model string) ([]service.PublicIntelligenceRound, error) {
	rows, err := r.db.QueryContext(ctx, publicIntelligenceWindow+`, model_accounts AS (
 SELECT run_id,model,alias,MAX(severity) FILTER (WHERE severity IN (0,3)) AS decided
 FROM targets GROUP BY run_id,model,alias),
 models AS (SELECT run_id,model,MIN(decided) AS decided FROM model_accounts GROUP BY run_id,model),
 states AS (SELECT run_id,
 CASE WHEN bool_or(decided=0) AND bool_or(decided=3) THEN 'partial'
 WHEN bool_or(decided IS NULL) THEN 'unknown'
 WHEN bool_or(decided=0) THEN 'pass' ELSE 'degraded' END AS state FROM models GROUP BY run_id)
 SELECT b.run_id,b.started_at,b.finished_at,m.state,
 CASE WHEN s.result_id IS NOT NULL THEN jsonb_build_object('ordered',r.execution_info->'intelligence'->'ordered',
 'checks',r.execution_info->'intelligence'->'checks') END
 FROM recent b JOIN states m ON m.run_id=b.run_id `+publicIntelligenceSampleJoins+`
 ORDER BY b.finished_at,b.run_id,s.model`, user, group, model)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.PublicIntelligenceRound{}
	for rows.Next() {
		var round service.PublicIntelligenceRound
		var raw []byte
		if err := rows.Scan(&round.ID, &round.StartedAt, &round.FinishedAt, &round.State, &raw); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != round.ID {
			out = append(out, round)
		}
		if len(raw) > 0 {
			var evidence publicIntelligenceEvidence
			if err := json.Unmarshal(raw, &evidence); err != nil {
				return nil, err
			}
			current := &out[len(out)-1]
			checks := evidence.checksForDisplay()
			// Legacy rounds stored their pelican separately from the checks.
			if !evidence.Ordered {
				checks = append(checks, service.PublicIntelligenceCheck{Key: "pelican"})
			}
			for _, check := range checks {
				if !slices.ContainsFunc(current.Types, func(t service.PublicIntelligenceType) bool { return t.Key == check.Key }) {
					current.Types = append(current.Types, service.PublicIntelligenceType{Key: check.Key, Name: check.Name})
				}
			}
		}
	}
	return out, rows.Err()
}

type publicIntelligenceEvidence struct {
	Ordered        bool                              `json:"ordered"`
	Checks         []service.PublicIntelligenceCheck `json:"checks"`
	Consecutive429 int                               `json:"consecutive_429"`
	ArtworkNames   []string                          `json:"artwork_names"`
	ArtworkHTML    []string                          `json:"artwork_html"`
}

func (data *publicIntelligenceEvidence) checksForDisplay() []service.PublicIntelligenceCheck {
	if data.Ordered {
		// Only PublicIntelligenceProbes may publish these diagnostics after
		// aggregating distinct accounts. Legacy fingerprint checks predate it.
		out := make([]service.PublicIntelligenceCheck, 0, len(data.Checks))
		for _, check := range data.Checks {
			if check.Key != "fingerprint" && check.Key != "capability" {
				out = append(out, check)
			}
		}
		return out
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
	return out
}

func (r *scheduledTestResultRepository) PublicIntelligenceRoundDetails(ctx context.Context, user, group int64, model, run string) (*service.PublicIntelligenceRoundDetails, error) {
	rows, err := r.db.QueryContext(ctx, publicIntelligenceWindow+`
 SELECT s.model,COALESCE(s.effort,''),COALESCE(s.artwork,''),(r.execution_info->'intelligence') - 'responses' - 'candy_response_text' - 'candy_error_message',COALESCE(r.output_html,''),
 ARRAY(SELECT jsonb_object_keys(NULLIF(r.execution_info->'intelligence'->'responses','null'::jsonb)))
 FROM recent b `+publicIntelligenceSampleJoins+`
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
		var numericKeys pq.StringArray
		if err := rows.Scan(&sampleModel, &sample.Effort, &sample.ArtworkStatus, &raw, &sample.OutputHTML, &numericKeys); err != nil {
			return nil, err
		}
		visible = true
		if !sampleModel.Valid {
			continue // The authorized round has no successful artwork.
		}
		sample.Model = sampleModel.String
		sample.Verdict = "pass"
		var evidence publicIntelligenceEvidence
		if err := json.Unmarshal(raw, &evidence); err != nil {
			return nil, err
		}
		sample.Checks = evidence.checksForDisplay()
		if evidence.Ordered && len(sample.Checks) == 0 {
			continue // A probe-only round has no individual public sample.
		}
		// Every passed numeric question records a response under its key.
		// The remaining visible ordered checks produced the artworks, in execution order.
		for _, check := range sample.Checks {
			i := len(sample.Artworks)
			if i >= len(evidence.ArtworkNames) || i >= len(evidence.ArtworkHTML) {
				break
			}
			if !slices.Contains(numericKeys, check.Key) && check.Name == evidence.ArtworkNames[i] {
				sample.Artworks = append(sample.Artworks, service.PublicIntelligenceArtwork{Key: check.Key, Name: check.Name, HTML: evidence.ArtworkHTML[i]})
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
