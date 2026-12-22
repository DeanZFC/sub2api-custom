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
 (plan_id,account_id,group_id,model,kind,status,reason,started_at,finished_at,detail)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb
 WHERE EXISTS(SELECT 1 FROM scheduled_test_plans p WHERE p.id=$1 AND $3=ANY(p.group_ids))
 AND EXISTS(SELECT 1 FROM account_groups ag WHERE ag.group_id=$3 AND ag.account_id=$2)`,
		p.PlanID, p.AccountID, p.GroupID, p.Model, p.Kind, p.Status, p.Reason,
		p.StartedAt, p.FinishedAt, string(detail))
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
	rows, err := r.db.QueryContext(ctx, `SELECT x.id,x.account_id,a.name,x.group_id,g.name,x.model,x.kind,`+intelligenceProbeStatusSQL+`,x.reason,x.started_at,x.finished_at,x.detail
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
		if err = rows.Scan(&x.ID, &x.AccountID, &x.Account, &x.GroupID, &x.Group, &x.Model, &x.Kind, &x.Status, &x.Reason, &x.StartedAt, &x.FinishedAt, &detail); err != nil {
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
  SELECT x.id,x.account_id,x.kind,
   CASE WHEN x.detail @> '{"execution_failed":true}' THEN 'unknown'
        ELSE `+intelligenceProbeStatusSQL+` END AS status,x.started_at,x.finished_at,
   date_trunc('day',x.finished_at) AS at,CASE WHEN x.kind='fingerprint' THEN x.model END AS fingerprint_model
  FROM intelligence_probe_results x JOIN entitled e ON e.id=x.group_id
  JOIN scheduled_test_plans p ON p.id=x.plan_id AND e.id=ANY(p.group_ids)
  WHERE x.group_id=$2 AND ($3='' OR x.model=$3)
   AND p.enabled AND jsonb_typeof(p.protection->'intelligence')='object'
   AND `+intelligenceRoundsVisibleSQL+`
 ), latest AS (
 SELECT DISTINCT ON (kind,at,account_id,fingerprint_model) account_id,kind,at,status,started_at,finished_at
 FROM visible
 ORDER BY kind,at,account_id,fingerprint_model,finished_at DESC,id DESC
 ), normalized AS (
 -- Count an account once. A different model's inconclusive sample cannot
 -- erase an explicit deviation in the all-model view.
 SELECT account_id,kind,at,min(started_at) AS started_at,max(finished_at) AS finished_at,
  CASE WHEN bool_or(status='fail') THEN 'fail' WHEN bool_or(status='unknown') THEN 'unknown' ELSE 'pass' END AS status
 FROM latest GROUP BY account_id,kind,at
 ), buckets AS (
 SELECT kind,at,
  min(started_at) AS started_at,max(finished_at) AS finished_at,
  CASE WHEN count(*)>=3 THEN count(*) FILTER(WHERE status='pass')::int ELSE 0 END AS pass_count,
  CASE WHEN count(*)>=3 THEN count(*) FILTER(WHERE status='fail')::int ELSE 0 END AS fail_count,
  CASE WHEN count(*)>=3 THEN count(*) FILTER(WHERE status='unknown')::int ELSE 0 END AS unknown_count,
  CASE WHEN count(*)<3 THEN 'unknown'
       WHEN count(*) FILTER(WHERE status='fail')>0 THEN 'fail'
       WHEN count(*) FILTER(WHERE status='unknown')>0 THEN 'unknown' ELSE 'pass' END AS status
 FROM normalized GROUP BY kind,at
 ), recent AS (
 SELECT *,row_number() OVER(PARTITION BY kind ORDER BY at DESC) AS pos FROM buckets
 )
 SELECT kind,status,started_at,finished_at,pass_count,fail_count,unknown_count FROM recent WHERE pos<=20
 ORDER BY finished_at DESC,kind`, user, group, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]service.PublicIntelligenceProbe, 0)
	for rows.Next() {
		var x service.PublicIntelligenceProbe
		if err = rows.Scan(&x.Kind, &x.Status, &x.StartedAt, &x.FinishedAt, &x.PassCount, &x.FailCount, &x.UnknownCount); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
