//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestChannelTagQualityReport(t *testing.T) {
	ctx := context.Background()
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	r := &usageLogRepository{sql: tx}
	id := func(query string, args ...any) int64 {
		t.Helper()
		var n int64
		require.NoError(t, tx.QueryRowContext(ctx, query, args...).Scan(&n))
		return n
	}
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	group := func() int64 {
		return id(`INSERT INTO groups(name,platform) VALUES($1,'openai') RETURNING id`, uuid.NewString())
	}
	g1, g2 := group(), group()
	plan := id(`INSERT INTO scheduled_test_plans(group_id,group_ids,enabled,model_ids,target_mode,protection)
 VALUES($1,ARRAY[$1,$2]::bigint[],true,ARRAY['m','n'],'all_accounts','{"intelligence":{"version":"quality"}}') RETURNING id`, g1, g2)
	name := uuid.NewString()
	tag := func() int64 {
		return id(`INSERT INTO account_channel_tags(name,color) VALUES($1,'#abcdef') RETURNING id`, name)
	}
	tagA := tag()
	exec(`UPDATE account_channel_tags SET deleted_at=now(),archived=true WHERE id=$1`, tagA)
	tagB := tag()
	account := func(name string) int64 {
		// The reporting period predates today's bindings. Never use these to group probes.
		return id(`INSERT INTO accounts(name,platform,type,channel_tag_id) VALUES($1,'openai','apikey',$2) RETURNING id`, name, tagB)
	}
	a1, a2, b1, untagged := account("alpha"), account("bravo"), account("charlie"), account("delta")
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	first := time.Date(2030, 3, 10, 0, 0, 0, 0, loc)
	second := first.AddDate(0, 0, 1)
	require.Equal(t, 23*time.Hour, second.Sub(first))
	end := second.AddDate(0, 0, 1)
	write := func(at time.Time, model string, aid, label int64, kind, status string, detail any, requests, failures int, legacy, shared bool) {
		t.Helper()
		var probe *uuid.UUID
		if !legacy {
			v := uuid.New()
			probe = &v
		}
		raw, err := json.Marshal(detail)
		require.NoError(t, err)
		insert := func(group int64) {
			t.Helper()
			exec(`INSERT INTO intelligence_probe_results
 (plan_id,account_id,group_id,model,kind,status,started_at,finished_at,detail,probe_id,channel_tag_id,request_count,failed_request_count)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10,NULLIF($11::bigint,0),$12,$13)`,
				plan, aid, group, model, kind, status, at.Add(-time.Second), at, string(raw), probe, label, requests, failures)
		}
		insert(g1)
		if shared {
			insert(g2)
		}
	}
	suite := func(batch string, correct int) map[string]any {
		var answers []map[string]string
		for i, family := range []string{"candy", "instructions", "state"} {
			verdict := "fail"
			if i < correct {
				verdict = "pass"
			}
			answers = append(answers, map[string]string{"key": family + "-seed", "verdict": verdict, "answer": "private-answer"})
		}
		status := "fail"
		if correct >= 2 {
			status = "pass"
		}
		return map[string]any{"verdict": status, "answers": answers, "comparison": map[string]any{"id": batch}}
	}
	write(first, "m", a1, tagA, "capability", "pass", suite("same", 3), 3, 0, false, true)
	write(first, "m", a2, tagA, "capability", "pass", suite("same", 2), 4, 1, false, false)
	write(first, "m", b1, tagB, "capability", "fail", suite("same", 1), 3, 0, false, false)
	write(first, "m", untagged, 0, "capability", "pass", suite("same", 3), 3, 0, false, false)

	// The second channel has no graded answer in this batch. A third channel's
	// untagged observation cannot establish a cross-channel comparison either.
	beforeMidnight := second.Add(-time.Second)
	write(beforeMidnight, "m", a1, tagA, "capability", "fail", suite("solo", 1), 3, 0, false, false)
	write(beforeMidnight, "m", b1, tagB, "capability", "fail", map[string]any{
		"execution_failed": true, "comparison": map[string]string{"id": "solo"},
	}, 4, 4, false, true)
	incomplete := suite("solo", 3)
	incomplete["answers"] = "not an array"
	write(beforeMidnight, "m", b1, tagB, "capability", "pass", incomplete, 3, 0, false, false)
	write(beforeMidnight, "m", untagged, 0, "capability", "pass", suite("solo", 2), 3, 0, false, false)
	write(beforeMidnight, "m", a2, tagA, "fingerprint", "pass", map[string]string{"status": "match"}, 3, 0, false, true)
	write(second, "m", a1, tagA, "fingerprint", "fail", map[string]string{"status": "deviation"}, 3, 0, false, false)
	write(second, "m", a1, tagA, "fingerprint", "pass", map[string]string{"status": "unknown"}, 3, 0, false, false)
	write(second, "m", b1, tagB, "fingerprint", "fail", map[string]any{"execution_failed": true}, 4, 4, false, false)
	write(second, "m", a2, tagB, "fingerprint", "unknown", map[string]any{"deferred": true}, 0, 0, false, false)
	// Only an explicit historical snapshot can attribute an older observation.
	legacy := suite("past", 2)
	legacy["comparison"] = map[string]any{"id": "past", "channel_tag_id": tagA}
	write(second, "m", a2, 0, "capability", "pass", legacy, 0, 0, true, true)
	write(second, "m", a1, 0, "fingerprint", "deviation", map[string]any{}, 0, 0, true, true)
	write(second, "n", a1, tagB, "capability", "pass", suite("another-model", 3), 3, 0, false, false)
	write(end, "outside", a1, tagA, "capability", "pass", suite("later", 3), 3, 0, false, false)

	f := service.ChannelTagQualityFilter{Start: first, End: end, Timezone: loc.String(), Model: "m"}
	report, err := r.GetChannelTagQuality(ctx, f)
	require.NoError(t, err)
	require.Equal(t, []string{"m", "n"}, report.Models)
	require.EqualValues(t, 1, report.Unattributed)
	wantA := service.ChannelTagQualityRow{ChannelTagID: tagA, AccountCount: 2,
		Graded: 4, Passed: 3, Perfect: 1, MatchedGraded: 2, MatchedPassed: 2, MatchedPerfect: 1,
		MatchedBatches: 1, FingerprintDecided: 2, FingerprintDeviated: 1, Requests: 19, FailedRequests: 1}
	wantB := service.ChannelTagQualityRow{ChannelTagID: tagB, AccountCount: 1,
		Graded: 1, MatchedGraded: 1, MatchedBatches: 1, Requests: 14, FailedRequests: 8}
	wantUntagged := service.ChannelTagQualityRow{AccountCount: 1, Graded: 2, Passed: 2, Perfect: 1, Requests: 6}
	require.ElementsMatch(t, []service.ChannelTagQualityRow{wantA, wantB, wantUntagged}, report.Items)
	require.Len(t, report.Trend, 5)
	require.Contains(t, report.Trend, service.ChannelTagQualityRow{ChannelTagID: tagA, Day: "2030-03-11", AccountCount: 2,
		Graded: 1, Passed: 1, FingerprintDecided: 1, FingerprintDeviated: 1, Requests: 6})
	raw, err := json.Marshal(report)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private-answer")
	require.NotContains(t, string(raw), "alpha")

	f.ChannelTagID = &tagA
	detail, err := r.GetChannelTagQuality(ctx, f)
	require.NoError(t, err)
	require.Empty(t, detail.Trend)
	require.ElementsMatch(t, []service.ChannelTagQualityRow{
		{ChannelTagID: tagA, AccountID: a1, AccountName: "alpha", AccountCount: 1,
			Graded: 2, Passed: 1, Perfect: 1, MatchedGraded: 1, MatchedPassed: 1, MatchedPerfect: 1,
			MatchedBatches: 1, FingerprintDecided: 1, FingerprintDeviated: 1, Requests: 12},
		{ChannelTagID: tagA, AccountID: a2, AccountName: "bravo", AccountCount: 1,
			Graded: 2, Passed: 2, MatchedGraded: 1, MatchedPassed: 1, MatchedBatches: 1,
			FingerprintDecided: 1, Requests: 7, FailedRequests: 1},
	}, detail.Items)
	f.ChannelTagID = new(int64)
	detail, err = r.GetChannelTagQuality(ctx, f)
	require.NoError(t, err)
	wantUntagged.AccountID, wantUntagged.AccountName = untagged, "delta"
	require.Equal(t, []service.ChannelTagQualityRow{wantUntagged}, detail.Items)

	f.ChannelTagID, f.Model = nil, ""
	all, err := r.GetChannelTagQuality(ctx, f)
	require.NoError(t, err)
	wantB.AccountCount, wantB.Graded, wantB.Passed, wantB.Perfect, wantB.Requests = 2, 2, 1, 1, 17
	require.Contains(t, all.Items, wantB)

	f.Model = "unobserved"
	none, err := r.GetChannelTagQuality(ctx, f)
	require.NoError(t, err)
	require.Equal(t, []string{"m", "n"}, none.Models)
	require.Empty(t, none.Items)
	require.Empty(t, none.Trend)
	require.Zero(t, none.Unattributed)

	// A report covers the whole interval, not just the 500 most recent
	// observations that fit in the diagnostic evidence list.
	exec(`INSERT INTO intelligence_probe_results
 (plan_id,account_id,group_id,model,kind,status,started_at,finished_at,detail,probe_id,channel_tag_id,request_count)
 SELECT $1,$2,$3,'many','fingerprint','pass',$4,$4,'{"status":"match"}',gen_random_uuid(),$5,3
 FROM generate_series(1,550)`, plan, a1, g1, first, tagA)
	f.Model = "many"
	full, err := r.GetChannelTagQuality(ctx, f)
	require.NoError(t, err)
	require.Equal(t, []service.ChannelTagQualityRow{
		{ChannelTagID: tagA, AccountCount: 1, FingerprintDecided: 550, Requests: 1650},
	}, full.Items)
	require.Len(t, full.Trend, 1)
	require.Equal(t, "2030-03-10", full.Trend[0].Day)
}
