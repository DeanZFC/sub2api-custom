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
	defs := &scheduledTestDefinitionRepository{db: r.db}
	for _, key := range []string{"candy", "pelican"} {
		d, err := defs.GetByKey(ctx, key)
		if err != nil {
			return nil, err
		}
		q := service.IntelligenceQuestion{ID: key, Name: d.Name, Kind: d.OutputKind, Prompt: d.Prompt, Enabled: true, MaxOutputTokens: d.MaxOutputTokens}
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
	selected := w.Selected()
	if !reflect.DeepEqual(old.Selected(), selected) {
		kind := (&service.IntelligencePolicy{Questions: selected}).WorkflowAnchorKey()
		var anchor int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM scheduled_test_definitions WHERE key=$1 AND deleted_at IS NULL`, kind).Scan(&anchor); err != nil {
			return err
		}
		raw, err := json.Marshal(selected)
		if err != nil {
			return err
		}
		// Install the ordered questions atomically and fence previous-version retries.
		if _, err := tx.ExecContext(ctx, `UPDATE scheduled_test_plans SET test_definition_id=$1,
 test_definition_ids=ARRAY[$1]::bigint[], latest_run_id='', updated_at=NOW(),
 protection=jsonb_set(protection,'{intelligence}',((protection->'intelligence') - ARRAY['candy_prompt','candy_max_output_tokens','artwork_prompt','artwork_max_output_tokens'])
 || jsonb_build_object('questions',$2::jsonb,'version',gen_random_uuid()::text))
 WHERE jsonb_typeof(protection->'intelligence')='object'`, anchor, raw); err != nil {
			return err
		}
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
