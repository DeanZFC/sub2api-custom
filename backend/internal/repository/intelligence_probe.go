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
	rows, err := r.db.QueryContext(ctx, `WITH entitled AS (`+intelligenceEntitledGroups+`),
 visible AS (
  SELECT x.id,x.account_id,x.kind,x.finished_at,
   date_trunc('day',x.finished_at) AS at,CASE WHEN x.kind='fingerprint' THEN x.model END AS fingerprint_model
  FROM intelligence_probe_results x JOIN entitled e ON e.id=x.group_id
  JOIN scheduled_test_plans p ON p.id=x.plan_id AND e.id=ANY(p.group_ids)
  WHERE x.group_id=$2 AND ($3='' OR x.model=$3)
   AND p.enabled AND jsonb_typeof(p.protection->'intelligence')='object'
   AND `+intelligenceRoundsVisibleSQL+`
 ), latest AS (
 SELECT DISTINCT ON (kind,at,account_id,fingerprint_model) id,kind,at
 FROM visible
 ORDER BY kind,at DESC,account_id,fingerprint_model,finished_at DESC,id DESC
 ), recent AS (
 -- Keep large evidence out of the sort, and only read it for the last 20
 -- observation days of each kind after de-duplicating per-account retries.
 SELECT *,dense_rank() OVER(PARTITION BY kind ORDER BY at DESC) AS pos FROM latest
 ), scored AS (
 SELECT r.at,x.account_id,x.kind,x.started_at,x.finished_at,
  CASE WHEN x.detail @> '{"execution_failed":true}' THEN 'unknown'
       ELSE `+intelligenceProbeStatusSQL+` END AS status,
  x.kind='fingerprint' AND (x.status='match' OR x.detail @> '{"status":"match"}') AS matched,
  CASE WHEN x.kind='capability' AND x.status IN ('pass','fail')
    AND NOT (x.detail @> '{"execution_failed":true}' OR x.detail @> '{"deferred":true}')
    AND jsonb_typeof(x.detail->'answers')='array' THEN x.detail->'answers' END AS answers
 FROM recent r JOIN intelligence_probe_results x ON x.id=r.id WHERE r.pos<=20
 ), normalized AS (
 -- Count an account once. A different model's inconclusive sample cannot
 -- erase an explicit deviation in the all-model view.
 SELECT account_id,kind,at,min(started_at) AS started_at,max(finished_at) AS finished_at,
  CASE WHEN bool_or(status='fail') THEN 'fail' WHEN bool_or(status='unknown') THEN 'unknown' ELSE 'pass' END AS status,
  bool_and(matched) AS matched,
  bool_or(q.candy) AS candy,bool_or(q.state) AS state,bool_or(q.instructions) AS instructions
 FROM scored
 -- Capability has one latest observation per account. A complete set needs
 -- exactly one scored answer in each family. Missing families yield NULL.
 LEFT JOIN LATERAL (
  SELECT bool_or(a->>'verdict'='pass') FILTER (WHERE a->>'key' LIKE 'candy-_%') AS candy,
   bool_or(a->>'verdict'='pass') FILTER (WHERE a->>'key' LIKE 'state-_%') AS state,
   bool_or(a->>'verdict'='pass') FILTER (WHERE a->>'key' LIKE 'instructions-_%') AS instructions
  FROM jsonb_array_elements(answers) a
  HAVING count(*)=3 AND count(*) FILTER (WHERE a->>'verdict' IN ('pass','fail'))=3
 ) q ON true GROUP BY account_id,kind,at
 ), graded AS (
 SELECT *,candy IS NOT NULL AND state IS NOT NULL AND instructions IS NOT NULL AS complete
 FROM normalized
 ), buckets AS (
 SELECT kind,at,
  min(started_at) AS started_at,max(finished_at) AS finished_at,
  CASE WHEN count(*)>=3 THEN count(*) FILTER(WHERE status='pass')::int ELSE 0 END AS pass_count,
  CASE WHEN count(*)>=3 THEN count(*) FILTER(WHERE status='fail')::int ELSE 0 END AS fail_count,
  CASE WHEN count(*)>=3 THEN count(*) FILTER(WHERE status='unknown')::int ELSE 0 END AS unknown_count,
  CASE WHEN count(*)<3 THEN 'unknown'
       WHEN count(*) FILTER(WHERE status='fail')>0 THEN 'fail'
       WHEN count(*) FILTER(WHERE status='unknown')>0 THEN 'unknown' ELSE 'pass' END AS status,
  CASE WHEN kind='fingerprint' AND count(*)>=3
       THEN count(*) FILTER(WHERE status='pass' AND matched) END AS matched_count,
  CASE WHEN kind='capability' AND count(*) FILTER(WHERE complete)>=3 THEN jsonb_build_object(
   'graded_count',count(*) FILTER(WHERE complete),
   'candy_correct',count(*) FILTER(WHERE complete AND candy),
   'state_correct',count(*) FILTER(WHERE complete AND state),
   'instructions_correct',count(*) FILTER(WHERE complete AND instructions),
   'perfect_count',count(*) FILTER(WHERE candy AND state AND instructions)) END AS capability
 FROM graded GROUP BY kind,at
 )
 SELECT to_char(at,'YYYY-MM-DD'),kind,status,started_at,finished_at,pass_count,fail_count,unknown_count,matched_count,capability
 FROM buckets
 ORDER BY finished_at DESC,kind`, user, group, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]service.PublicIntelligenceProbe, 0)
	for rows.Next() {
		var x service.PublicIntelligenceProbe
		var matched *int
		var capability []byte
		if err = rows.Scan(&x.Day, &x.Kind, &x.Status, &x.StartedAt, &x.FinishedAt, &x.PassCount, &x.FailCount, &x.UnknownCount, &matched, &capability); err != nil {
			return nil, err
		}
		if matched != nil {
			x.Fingerprint = &service.PublicIntelligenceFingerprint{MatchedCount: *matched, InconclusiveCount: x.PassCount - *matched}
		}
		if len(capability) != 0 {
			if err := json.Unmarshal(capability, &x.Capability); err != nil {
				return nil, err
			}
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
