package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

const intelligenceWorkflowKey = "intelligence_monitoring_workflow"

func readIntelligenceWorkflow(ctx context.Context, db sqlQueryer) (*service.IntelligenceWorkflow, error) {
	var raw []byte
	var w service.IntelligenceWorkflow
	err := scanSingleRow(ctx, db, `SELECT value FROM settings WHERE key=$1`, []any{intelligenceWorkflowKey}, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return &w, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &w); err != nil {
		return nil, err
	}
	// Older API clients could use the new built-in IDs for ordinary questions.
	// Give those questions stable, non-conflicting IDs before exposing the editor.
	ids := make(map[string]bool, len(w.Questions))
	for _, q := range w.Questions {
		ids[q.ID] = true
	}
	for i := range w.Questions {
		q := &w.Questions[i]
		if (q.Kind == "number" || q.Kind == "html") && (q.ID == "fingerprint" || q.ID == "capability") {
			base := "q-" + q.ID
			q.ID = base
			for n := 2; ids[q.ID]; n++ {
				q.ID = fmt.Sprintf("%s-%d", base, n)
			}
			ids[q.ID] = true
		}
	}
	return &w, w.Validate()
}

func (r *scheduledTestPlanRepository) IntelligenceWorkflow(ctx context.Context) (*service.IntelligenceWorkflow, error) {
	w, err := readIntelligenceWorkflow(ctx, r.db)
	if err != nil || w.Revision != "" {
		return w, err
	}
	return defaultIntelligenceWorkflow(ctx, r.db)
}

func defaultIntelligenceWorkflow(ctx context.Context, db sqlQueryer) (*service.IntelligenceWorkflow, error) {
	w := &service.IntelligenceWorkflow{}
	for _, key := range []string{"candy", "pelican"} {
		q := service.IntelligenceQuestion{ID: key, Enabled: true}
		if err := scanSingleRow(ctx, db, `SELECT name,output_kind,prompt,max_output_tokens
 FROM scheduled_test_definitions WHERE key=$1 AND deleted_at IS NULL`, []any{key},
			&q.Name, &q.Kind, &q.Prompt, &q.MaxOutputTokens); err != nil {
			return nil, err
		}
		if (key == "candy" && q.Kind != "number") || (key == "pelican" && q.Kind != "html") {
			return nil, fmt.Errorf("内置检测项 %s 的题型无效", key)
		}
		if key == "candy" {
			answer := float64(21)
			q.Answer = &answer
		} else {
			// Show the actual legacy prompt. User edits are sent verbatim after saving.
			q.Prompt = strings.ReplaceAll(q.Prompt, "摩托车", "自行车")
		}
		w.Questions = append(w.Questions, q)
	}
	return w, nil
}

func (r *scheduledTestPlanRepository) SetIntelligenceWorkflow(ctx context.Context, w *service.IntelligenceWorkflow) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := lockScheduledTestPlanWrites(ctx, tx); err != nil {
		return err
	}
	old, err := readIntelligenceWorkflow(ctx, tx)
	if err != nil {
		return err
	}
	if old.Revision != w.Revision {
		return fmt.Errorf("流程已被其他管理员修改，请刷新后重试")
	}
	if reflect.DeepEqual(old.Questions, w.Questions) {
		return tx.Commit()
	}
	if err := syncIntelligencePolicies(ctx, tx, w); err != nil {
		return err
	}
	next := *w
	next.Revision = uuid.NewString()
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES($1,$2)
 ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=NOW()`, intelligenceWorkflowKey, string(raw)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	w.Revision = next.Revision
	return nil
}

// The plan-write lock covers both the workflow and its per-policy snapshots.
// Rebuild each snapshot before writing any of them: a policy left with no
// questions would otherwise run the legacy pair of checks.
func syncIntelligencePolicies(ctx context.Context, tx *sql.Tx, w *service.IntelligenceWorkflow) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,name,protection->'intelligence' FROM scheduled_test_plans
 WHERE jsonb_typeof(protection->'intelligence')='object' ORDER BY id FOR NO KEY UPDATE`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type update struct {
		id           int64
		policy       service.IntelligencePolicy
		stepsChanged bool
	}
	var updates []update
	for rows.Next() {
		var u update
		var name string
		var raw []byte
		if err := rows.Scan(&u.id, &name, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &u.policy); err != nil {
			return err
		}
		before := u.policy
		if err := u.policy.ApplyWorkflow(w); err != nil {
			return fmt.Errorf("请先调整策略「%s」(#%d)：%w", name, u.id, err)
		}
		if !reflect.DeepEqual(before, u.policy) {
			u.stepsChanged = !reflect.DeepEqual(before.Questions, u.policy.Questions)
			updates = append(updates, u)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// Only policies whose snapshot changed need a new version to fence retries.
	anchors := make(map[string]int64)
	for _, u := range updates {
		key := u.policy.WorkflowAnchorKey()
		anchor, ok := anchors[key]
		if !ok {
			if err := tx.QueryRowContext(ctx, `SELECT id FROM scheduled_test_definitions WHERE key=$1 AND deleted_at IS NULL`, key).Scan(&anchor); err != nil {
				return err
			}
			anchors[key] = anchor
		}
		if u.stepsChanged {
			u.policy.Version = uuid.NewString()
		}
		raw, err := json.Marshal(u.policy)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE scheduled_test_plans SET test_definition_id=$1,
 test_definition_ids=ARRAY[$1]::bigint[], latest_run_id=CASE WHEN $4 THEN '' ELSE latest_run_id END, updated_at=NOW(),
 protection=jsonb_set(protection,'{intelligence}',$2::jsonb) WHERE id=$3`, anchor, raw, u.id, u.stepsChanged); err != nil {
			return err
		}
	}
	return nil
}
