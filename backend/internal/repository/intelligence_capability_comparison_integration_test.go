//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestIntelligenceCapabilityComparisonCoversFullBatch(t *testing.T) {
	ctx := context.Background()
	r := &scheduledTestResultRepository{db: integrationDB}
	id := func(q string, args ...any) int64 {
		t.Helper()
		var v int64
		require.NoError(t, r.db.QueryRowContext(ctx, q, args...).Scan(&v))
		return v
	}
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := r.db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	group := id(`INSERT INTO groups(name,platform) VALUES($1,'openai') RETURNING id`, uuid.NewString())
	var accounts, tags []int64
	t.Cleanup(func() {
		exec(`DELETE FROM accounts WHERE id=ANY($1)`, pq.Array(accounts))
		exec(`DELETE FROM account_channel_tags WHERE id=ANY($1)`, pq.Array(tags))
		exec(`DELETE FROM groups WHERE id=$1`, group)
	})
	plan := id(`INSERT INTO scheduled_test_plans(group_id,group_ids,enabled,model_ids,target_mode,protection)
 VALUES($1,ARRAY[$1]::bigint[],true,ARRAY['model'],'all_accounts','{"intelligence":{"version":"comparison"}}') RETURNING id`, group)
	t.Cleanup(func() { exec(`DELETE FROM scheduled_test_plans WHERE id=$1`, plan) })
	for range 5 {
		account := id(`INSERT INTO accounts(name,platform,type) VALUES($1,'openai','apikey') RETURNING id`, uuid.NewString())
		accounts = append(accounts, account)
		exec(`INSERT INTO account_groups(account_id,group_id) VALUES($1,$2)`, account, group)
	}
	name := uuid.NewString()
	newTag := func() int64 {
		tag := id(`INSERT INTO account_channel_tags(name,color) VALUES($1,'#abcdef') RETURNING id`, name)
		tags = append(tags, tag)
		return tag
	}
	old := newTag()
	now := time.Now().UTC().Truncate(time.Second)
	record := func(index int, tag int64, status string, offset int, extra map[string]any) {
		t.Helper()
		extra["comparison"] = map[string]any{
			"id": "batch", "source": "workflow", "mapped_model": "upstream", "reasoning_effort": "high", "channel_tag_id": tag,
		}
		raw, err := json.Marshal(extra)
		require.NoError(t, err)
		at := now.Add(time.Duration(offset) * time.Second)
		require.NoError(t, r.RecordIntelligenceProbe(ctx, service.IntelligenceProbeRecord{
			PlanID: plan, AccountID: accounts[index], GroupID: group, Model: "model", Kind: "capability",
			Status: status, StartedAt: at, FinishedAt: at, Detail: raw,
		}))
	}
	answer := func(status string) map[string]any {
		return map[string]any{"verdict": status, "answers": []map[string]string{
			{"key": "candy-a", "verdict": status}, {"key": "state-b", "verdict": status}, {"key": "instructions-c", "verdict": status},
		}}
	}
	record(0, old, "pass", 0, answer("pass"))
	exec(`UPDATE account_channel_tags SET deleted_at=now(),archived=true WHERE id=$1`, old)
	replacement := newTag()
	exec(`UPDATE accounts SET channel_tag_id=$1 WHERE id=$2`, replacement, accounts[0])
	// Keep the first passing account outside the 500-row result page.
	exec(`INSERT INTO intelligence_probe_results(plan_id,account_id,group_id,model,kind,status,started_at,finished_at)
 SELECT $1,$2,$3,'model','fingerprint','pass',$4,$4 FROM generate_series(1,500)`, plan, accounts[0], group, now.Add(time.Second))
	record(1, replacement, "fail", 2, answer("fail"))
	record(1, replacement, "fail", 2, answer("fail"))
	record(2, 0, "fail", 3, map[string]any{"execution_failed": true})
	record(3, 0, "unknown", 4, map[string]any{"deferred": true})
	record(4, 0, "pass", 5, map[string]any{"verdict": "pass", "answers": []string{}})
	overview, err := r.IntelligenceOverview(ctx, plan)
	require.NoError(t, err)
	require.Len(t, overview.Probes, 500)
	for _, p := range overview.Probes {
		require.NotContains(t, string(p.Detail), "comparison")
		if p.Kind == "capability" {
			require.NotEqual(t, accounts[0], p.AccountID)
			require.Equal(t, "batch", p.ComparisonID)
		}
	}
	c := overview.CapabilityComparisons["batch"]
	require.NotNil(t, c)
	require.Equal(t, "upstream", c.MappedModel)
	require.Equal(t, "high", c.ReasoningEffort)
	require.Equal(t, service.IntelligenceCapabilityCounts{Passed: 1, Failed: 1, Unknown: 3}, c.IntelligenceCapabilityCounts)
	require.ElementsMatch(t, []service.IntelligenceCapabilityChannel{
		{ChannelTagID: old, ChannelTagName: name, IntelligenceCapabilityCounts: service.IntelligenceCapabilityCounts{Passed: 1}},
		{ChannelTagID: replacement, ChannelTagName: name, IntelligenceCapabilityCounts: service.IntelligenceCapabilityCounts{Failed: 1}},
		{IntelligenceCapabilityCounts: service.IntelligenceCapabilityCounts{Unknown: 3}},
	}, c.Channels)
	restricted, err := r.IntelligenceOverview(adminaccess.WithPrincipal(ctx, &adminaccess.Principal{}), plan)
	require.NoError(t, err)
	raw, err := json.Marshal(restricted)
	require.NoError(t, err)
	require.NotContains(t, string(raw), name)
	require.NotContains(t, string(raw), "channel_tag")
}
