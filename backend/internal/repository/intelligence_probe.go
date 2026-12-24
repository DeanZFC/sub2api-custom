package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.IntelligenceProbeResultWriter = (*scheduledTestResultRepository)(nil)
var _ service.IntelligenceProbeLatestReader = (*scheduledTestResultRepository)(nil)
var _ service.IntelligenceProbeDueRepository = (*scheduledTestPlanRepository)(nil)
var _ service.IntelligenceProbeResultsRepository = (*scheduledTestResultRepository)(nil)

func (r *scheduledTestResultRepository) RecordIntelligenceProbe(ctx context.Context, p service.IntelligenceProbeRecord) error {
	p.Kind = strings.TrimSpace(p.Kind)
	p.Status = strings.TrimSpace(p.Status)
	p.Model = strings.TrimSpace(p.Model)
	if p.PlanID <= 0 || p.AccountID <= 0 || p.GroupID <= 0 || p.Model == "" ||
		(p.Kind != "fingerprint" && p.Kind != "capability") ||
		(p.Status != "pass" && p.Status != "fail" && p.Status != "unknown" && p.Status != "match" && p.Status != "deviation") ||
		p.StartedAt.IsZero() || p.FinishedAt.Before(p.StartedAt) {
		return errors.New("invalid intelligence probe record")
	}
	detail := p.Detail
	if len(detail) == 0 || !json.Valid(detail) {
		detail = json.RawMessage(`{}`)
	}
	result, err := r.db.ExecContext(ctx, `INSERT INTO intelligence_probe_results
 (plan_id,account_id,group_id,model,kind,status,reason,started_at,finished_at,detail,
  probe_id,channel_tag_id,request_count,failed_request_count)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13,$14
 WHERE EXISTS(SELECT 1 FROM scheduled_test_plans p WHERE p.id=$1 AND $3=ANY(p.group_ids))
 AND EXISTS(SELECT 1 FROM account_groups ag WHERE ag.group_id=$3 AND ag.account_id=$2)`,
		p.PlanID, p.AccountID, p.GroupID, p.Model, p.Kind, p.Status, p.Reason,
		p.StartedAt, p.FinishedAt, string(detail), p.ProbeID, p.ChannelTagID, p.RequestCount, p.FailedRequestCount)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *scheduledTestResultRepository) LatestIntelligenceProbeAt(ctx context.Context, plan, account, group int64, model, kind string) (time.Time, bool, error) {
	var at time.Time
	err := r.db.QueryRowContext(ctx, `SELECT finished_at FROM intelligence_probe_results
 WHERE plan_id=$1 AND account_id=$2 AND group_id=$3 AND model=$4 AND kind=$5
 ORDER BY finished_at DESC,id DESC LIMIT 1`, plan, account, group, model, kind).Scan(&at)
	if err == sql.ErrNoRows {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}

func (r *scheduledTestPlanRepository) HasDueIntelligenceProbes(ctx context.Context, plan int64, at time.Time) (bool, error) {
	return hasDueIntelligenceProbes(ctx, r.db, plan, at)
}

func hasDueIntelligenceProbes(ctx context.Context, q qualityQuery, plan int64, at time.Time) (bool, error) {
	var due bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM scheduled_test_plans p WHERE p.id=$2 AND p.enabled AND `+intelligenceProbeDuePlan+`)`, at, plan).Scan(&due)
	return due, err
}

// Apply the same verdict to historical samples without rewriting raw evidence.
const intelligenceProbeStatusSQL = `CASE
 WHEN x.kind='fingerprint' AND x.status='unknown' AND NOT (x.detail @> '{"deferred":true}') THEN 'pass'
 WHEN x.status='match' THEN 'pass'
 WHEN x.status='deviation' THEN 'fail'
 ELSE x.status END`

func (r *scheduledTestResultRepository) IntelligenceProbeResults(ctx context.Context, plan int64) ([]service.IntelligenceProbeAdminResult, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT x.id,x.account_id,a.name,x.group_id,g.name,x.model,x.kind,`+intelligenceProbeStatusSQL+`,x.reason,x.started_at,x.finished_at,
 CASE WHEN x.kind='capability' AND x.detail ? 'comparison' THEN x.detail-'comparison' ELSE x.detail END,
 COALESCE(CASE WHEN x.kind='capability' THEN x.detail #>> '{comparison,id}' END,'')
 FROM intelligence_probe_results x JOIN accounts a ON a.id=x.account_id JOIN groups g ON g.id=x.group_id
 WHERE x.plan_id=$1 ORDER BY x.finished_at DESC,x.id DESC LIMIT 500`, plan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]service.IntelligenceProbeAdminResult, 0)
	for rows.Next() {
		var x service.IntelligenceProbeAdminResult
		var detail []byte
		if err = rows.Scan(&x.ID, &x.AccountID, &x.Account, &x.GroupID, &x.Group, &x.Model, &x.Kind, &x.Status, &x.Reason, &x.StartedAt, &x.FinishedAt, &detail, &x.ComparisonID); err != nil {
			return nil, err
		}
		x.Detail = append(json.RawMessage(nil), detail...)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r *scheduledTestResultRepository) PublicIntelligenceProbes(ctx context.Context, user, group int64, model string) ([]service.PublicIntelligenceProbe, error) {
	return r.publicIntelligenceProbes(ctx, user, group, model, "", false)
}

func (r *scheduledTestResultRepository) PublicIntelligenceProbeRounds(ctx context.Context, user, group int64, model string) ([]service.PublicIntelligenceProbe, error) {
	return r.publicIntelligenceProbes(ctx, user, group, model, "", true)
}

func (r *scheduledTestResultRepository) PublicIntelligenceRoundProbes(ctx context.Context, user, group int64, model, run string) ([]service.PublicIntelligenceProbe, error) {
	if run == "" {
		return nil, sql.ErrNoRows
	}
	return r.publicIntelligenceProbes(ctx, user, group, model, run, false)
}

// Prefer a passing observation, using the artwork selection to break ties.
// A selected round can include a same-day independent check. In the full
// history only exact result links can place a sample under a round heading.
func (r *scheduledTestResultRepository) publicIntelligenceProbes(ctx context.Context, user, group int64, model, run string, byRound bool) ([]service.PublicIntelligenceProbe, error) {
	rows, err := r.db.QueryContext(ctx, publicIntelligenceWindow+`, published AS MATERIALIZED (
 SELECT b.run_id,b.plan_id,b.finished_at,s.model,s.result_id,r.account_id
 FROM recent b `+publicIntelligenceSampleJoins+`
 WHERE s.result_id IS NOT NULL AND ($4='' OR b.run_id=$4)
 ), linked AS (
 -- A diagnostic can finish even if a later step fails or no artwork was
 -- requested. Use the frozen round roster and only prefer published artwork.
 SELECT b.run_id,b.finished_at AS period,x.id,x.kind,x.model,x.account_id,x.plan_id,x.source_result_id,x.finished_at,
  a.finished_at AS selected_at,true AS exact_result
 FROM recent b JOIN targets t ON t.run_id=b.run_id
 JOIN intelligence_probe_results x ON x.source_result_id=t.result_id AND x.group_id=$2
  AND x.plan_id=b.plan_id AND x.model=t.model
 JOIN scheduled_test_results r ON r.id=t.result_id AND r.account_id=x.account_id
 LEFT JOIN published a ON a.run_id=b.run_id AND a.result_id=t.result_id
 WHERE $5
 ), eligible AS (
 SELECT plan_id,finished_at,model,result_id,account_id,true AS selected FROM published
 UNION ALL
 -- An independent diagnostic may have passed on another eligible account.
 SELECT a.plan_id,a.finished_at,a.model,t.result_id,r.account_id,false
 FROM published a JOIN targets t ON t.run_id=a.run_id AND t.model=a.model
 JOIN scheduled_test_results r ON r.id=t.result_id
 WHERE $4<>'' AND t.result_id<>a.result_id AND `+publicIntelligencePassingTarget+`
 ), visible AS (
 SELECT x.id,x.kind,x.model,x.account_id,x.plan_id,x.source_result_id,x.finished_at,
  date_trunc('day',x.finished_at) AS day
 FROM intelligence_probe_results x JOIN entitled e ON e.id=x.group_id
 JOIN scheduled_test_plans p ON p.id=x.plan_id AND e.id=ANY(p.group_ids)
 WHERE x.group_id=$2 AND ($3='' OR x.model=$3) AND `+intelligencePlanVisible+`
 AND (NOT $5 OR (x.source_result_id IS NULL AND NOT EXISTS (SELECT 1 FROM linked l WHERE l.kind=x.kind)))
 -- Do not rotate through a partially finished roster as results arrive.
 AND NOT EXISTS (
  SELECT 1 FROM intelligence_round_targets t JOIN intelligence_rounds b USING(run_id)
  WHERE t.result_id=x.source_result_id AND t.group_id=x.group_id AND b.finished_at IS NULL
 )
 ), candidates AS (
 SELECT * FROM linked
 UNION ALL
 -- Preserve daily history for independent or legacy kinds without a round link.
 SELECT '' AS run_id,x.day AS period,x.id,x.kind,x.model,x.account_id,x.plan_id,x.source_result_id,x.finished_at,
  CASE WHEN a.selected THEN a.finished_at END AS selected_at,
  x.source_result_id IS NOT NULL AND a.result_id IS NOT NULL AS exact_result
 FROM visible x LEFT JOIN eligible a
   ON a.plan_id=x.plan_id AND a.model=x.model AND a.account_id=x.account_id
  AND (a.result_id=x.source_result_id OR
       (x.source_result_id IS NULL AND date_trunc('day',a.finished_at)=x.day))
 WHERE $4='' OR a.result_id IS NOT NULL
 ), latest AS (
 -- Retain the latest retry per source. Independent checks and distinct
 -- workflow rounds compete on their own merits, even on the same account.
 SELECT DISTINCT ON (kind,period,run_id,model,account_id,plan_id,source_result_id)
  id,kind,period,run_id,model,account_id,exact_result,selected_at,
  dense_rank() OVER (PARTITION BY kind ORDER BY period DESC) AS recency
 FROM candidates ORDER BY kind,period DESC,run_id,model,account_id,plan_id,source_result_id,
  finished_at DESC,id DESC,selected_at DESC NULLS LAST
 ), scored AS (
 SELECT l.*,CASE WHEN x.detail @> '{"execution_failed":true}' OR x.detail @> '{"deferred":true}'
  THEN 'unknown' ELSE `+intelligenceProbeStatusSQL+` END AS status
 FROM latest l JOIN intelligence_probe_results x ON x.id=l.id WHERE l.recency<=20
 ), chosen AS (
 SELECT DISTINCT ON (kind,period,run_id,model) kind,period,run_id,model,id,status
 FROM scored ORDER BY kind,period,run_id,model,
  CASE status WHEN 'pass' THEN 0 WHEN 'fail' THEN 1 ELSE 2 END,
  (selected_at IS NOT NULL) DESC,exact_result DESC,selected_at DESC NULLS LAST,
  md5($2::bigint::text || ':' || to_char(period,'YYYY-MM-DD') || ':' || account_id::text),id DESC
 ), samples AS (
 SELECT *,row_number() OVER (PARTITION BY kind,period,run_id ORDER BY (status='pass') DESC,model) AS slot FROM chosen
 )
 SELECT s.run_id,to_char(s.period,'YYYY-MM-DD'),s.kind,s.model,s.status,x.started_at,x.finished_at,x.status,x.detail
 FROM samples s JOIN intelligence_probe_results x ON x.id=s.id
 WHERE s.slot<=2 ORDER BY s.period DESC,s.run_id DESC,s.kind,s.model`, user, group, model, run, byRound)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]service.PublicIntelligenceProbe, 0)
	for rows.Next() {
		var runID, day, kind, originalStatus string
		var sample service.PublicIntelligenceProbeSample
		var detail []byte
		if err = rows.Scan(&runID, &day, &kind, &sample.Model, &sample.Status, &sample.StartedAt, &sample.FinishedAt, &originalStatus, &detail); err != nil {
			return nil, err
		}
		if sample.Status != "unknown" {
			switch kind {
			case "fingerprint":
				sample.Fingerprint = service.NewPublicIntelligenceFingerprint(originalStatus, detail)
			case "capability":
				sample.Capability = service.NewPublicIntelligenceCapability(detail)
			}
		}
		if len(out) == 0 || out[len(out)-1].RunID != runID || out[len(out)-1].Day != day || out[len(out)-1].Kind != kind {
			out = append(out, service.PublicIntelligenceProbe{RunID: runID, Day: day, Kind: kind})
		}
		current := &out[len(out)-1]
		current.Samples = append(current.Samples, sample)
	}
	return out, rows.Err()
}
