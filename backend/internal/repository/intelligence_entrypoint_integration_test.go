//go:build integration

package repository_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

type intelligenceTestReply struct {
	status int
	text   string
}

type intelligenceIntegrationUpstream struct {
	mu      sync.Mutex
	calls   map[int64]int
	replies map[int64][]intelligenceTestReply
	paths   map[int64]string
}

func (up *intelligenceIntegrationUpstream) Do(req *http.Request, _ string, account int64, _ int) (*http.Response, error) {
	up.mu.Lock()
	index := up.calls[account]
	up.calls[account]++
	up.mu.Unlock()
	if want := up.paths[account]; want != "" && !strings.HasSuffix(req.URL.Path, want) {
		return nil, fmt.Errorf("expected %s, got %s", want, req.URL.Path)
	}
	if index >= len(up.replies[account]) {
		return nil, fmt.Errorf("unexpected probe %d for account %d", index+1, account)
	}
	reply := up.replies[account][index]
	header := make(http.Header)
	body := reply.text
	if reply.status == http.StatusOK {
		header.Set("Content-Type", "text/event-stream")
		data, err := json.Marshal(reply.text)
		if err != nil {
			return nil, err
		}
		switch {
		case strings.HasSuffix(req.URL.Path, "/messages"):
			body = fmt.Sprintf("data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":%s}}\n\ndata: {\"type\":\"message_stop\"}\n\n", data)
		case strings.HasSuffix(req.URL.Path, ":streamGenerateContent"):
			body = fmt.Sprintf("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":%s}]},\"finishReason\":\"STOP\"}]}\n\n", data)
		default:
			body = fmt.Sprintf("data: {\"type\":\"response.output_text.delta\",\"delta\":%s}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":20,\"output_tokens\":10}}}\n\n", data)
		}
	} else {
		header.Set("Content-Type", "application/json")
	}
	return &http.Response{Request: req, StatusCode: reply.status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
}
func (up *intelligenceIntegrationUpstream) DoWithTLS(req *http.Request, proxy string, account int64, concurrent int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return up.Do(req, proxy, account, concurrent)
}

// Exercise the minimal administrator request through real production services and
// PostgreSQL. Only upstream HTTP responses are simulated.
func TestIntelligenceStandardAdminCreateAndRun(t *testing.T) {
	ctx := context.Background()
	db, client := repository.IntegrationTestDatabase()
	id := func(q string, args ...any) int64 {
		t.Helper()
		var v int64
		require.NoError(t, db.QueryRowContext(ctx, q, args...).Scan(&v))
		return v
	}
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	group := func(exclusive bool) int64 {
		return id(`INSERT INTO groups(name,is_exclusive,platform) VALUES($1,$2,'openai') RETURNING id`, uuid.NewString(), exclusive)
	}
	account := func() int64 {
		return id(`INSERT INTO accounts(name,type,platform,credentials) VALUES($1,'oauth','openai','{"access_token":"fixture-only"}') RETURNING id`, uuid.NewString())
	}
	g1, g2 := group(false), group(true)
	both, private, imageOnly := account(), account(), account()
	groupIDs := []int64{g1, g2}
	accountIDs := []int64{both, private, imageOnly}
	user := id(`INSERT INTO users(email,password_hash) VALUES($1,'test') RETURNING id`, uuid.NewString()+"@example.invalid")
	t.Cleanup(func() {
		accounts := pq.Array(accountIDs)
		exec(`WITH used AS (
 DELETE FROM quality_budget_days WHERE account_id=ANY($1) RETURNING day,requests,tokens,unknown_requests
), totals AS (SELECT day,sum(requests) requests,sum(tokens) tokens,sum(unknown_requests) unknown_requests FROM used GROUP BY day)
 UPDATE quality_budget_days d SET requests=d.requests-t.requests,tokens=d.tokens-t.tokens,unknown_requests=d.unknown_requests-t.unknown_requests
 FROM totals t WHERE d.day=t.day AND d.account_id=0`, accounts)
		exec(`DELETE FROM quality_probe_attempts WHERE account_id=ANY($1)`, accounts)
		exec(`DELETE FROM users WHERE id=$1`, user)
		exec(`DELETE FROM accounts WHERE id=ANY($1)`, accounts)
		exec(`DELETE FROM groups WHERE id=ANY($1)`, pq.Array(groupIDs))
	})
	exec(`INSERT INTO account_groups(account_id,group_id) VALUES($1,$4),($1,$5),($2,$5),($3,$4),($3,$5)`, both, private, imageOnly, g1, g2)
	// Shared API-key accounts must pass the same two checks as direct OAuth accounts.
	exec(`UPDATE accounts SET type='apikey', rate_multiplier=0.25, credentials='{"api_key":"fixture-only"}' WHERE id=$1`, both)
	exec(`UPDATE accounts SET credentials = credentials || '{"model_mapping":{"gpt-image-1":"gpt-image-1"}}'::jsonb WHERE id=$1`, imageOnly)
	exec(`UPDATE groups SET model_allowlist='{"enabled":true,"models":["gpt-6.2-astra","gpt-6.2-sol"]}' WHERE id=$1`, g1)
	exec(`UPDATE groups SET model_allowlist='{"enabled":true,"models":["gpt-6.2-astra"]}' WHERE id=$1`, g2)
	exec(`UPDATE groups SET model_pricing='[{"models":["gpt-6.2-astra"],"input_price":0.00001,"output_price":0.00002}]' WHERE id=$1`, g1)
	plans := repository.NewScheduledTestPlanRepository(db)
	results := repository.NewScheduledTestResultRepository(db)
	cfg := &config.Config{}
	accounts := repository.NewAccountRepository(client, db, nil)
	svc := service.ProvideScheduledTestService(plans, results, repository.NewScheduledTestDefinitionRepository(db), accounts)
	correct := intelligenceTestReply{http.StatusOK, "21"}
	wrong := intelligenceTestReply{http.StatusOK, "19"}
	art := intelligenceTestReply{http.StatusOK, `<html><body><svg><circle r="10"/></svg></body></html>`}
	limited := intelligenceTestReply{http.StatusTooManyRequests, `{"error":{"message":"rate limited"}}`}
	up := &intelligenceIntegrationUpstream{calls: map[int64]int{}, replies: map[int64][]intelligenceTestReply{
		both:    {correct, art, limited, limited, limited},
		private: {wrong, correct, art, correct, art},
	}}
	pricing := service.NewModelPricingResolver(nil, service.NewBillingService(cfg, nil))
	at := service.ProvideAccountTestService(accounts, repository.NewQualityOperationsRepository(db), pricing, nil, nil, nil, nil, up, cfg, nil, nil, service.NewSettingService(repository.NewSettingRepository(client), cfg), nil)
	t.Cleanup(at.StopAstraScheduling)
	runner := service.NewScheduledTestRunnerService(plans, svc, at, accounts, nil, cfg)
	t.Cleanup(runner.Stop)
	ran := make(chan struct{})
	svc.SetRunFunc(func(ctx context.Context, plan *service.ScheduledTestPlan) { runner.RunPlanNow(ctx, plan); close(ran) })
	router := gin.New()
	handler := admin.NewScheduledTestHandler(svc)
	router.POST("/admin/scheduled-test-plans", handler.Create)
	router.PUT("/admin/scheduled-test-plans/:id", handler.Update)
	create := func(model string, groups ...int64) *httptest.ResponseRecorder {
		if len(groups) == 0 {
			groups = []int64{g1, g2}
		}
		selected, err := json.Marshal(groups)
		require.NoError(t, err)
		body := fmt.Sprintf(`{"group_ids":%s,"model_ids":[%q],"protection":{"intelligence":{"auto_isolate":true}}}`, selected, model)
		req := httptest.NewRequest(http.MethodPost, "/admin/scheduled-test-plans", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	require.Equal(t, http.StatusBadRequest, create("gpt-6.2-sol").Code)
	w := create("gpt-6.2-astra")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var plan service.ScheduledTestPlan
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &plan))
	require.Positive(t, plan.ID)
	t.Cleanup(func() { exec(`DELETE FROM scheduled_test_plans WHERE id=$1`, plan.ID) })
	require.NotNil(t, plan.Protection.Intelligence)
	require.NotEmpty(t, plan.Protection.Intelligence.Version)
	require.Equal(t, 60, plan.Protection.Intelligence.IntervalMinutes)
	require.Equal(t, 2, plan.Protection.Intelligence.RecoveryPasses)
	require.Equal(t, "high", plan.ReasoningEffort)
	require.NoError(t, svc.RunNow(ctx, plan.ID))
	select {
	case <-ran:
	case <-time.After(30 * time.Second):
		t.Fatal("runner did not finish")
	}
	overview, err := svc.IntelligenceOverview(ctx, plan.ID)
	require.NoError(t, err)
	require.Len(t, overview.Results, 2, "%+v", overview)
	require.Len(t, overview.States, 1, "%+v", overview)
	require.Equal(t, private, overview.States[0].AccountID)
	require.True(t, overview.States[0].Blocked)
	initialRound := overview.States[0].HoldRound
	require.NotNil(t, initialRound)
	require.Equal(t, service.IntelligenceCheck{Key: "candy", Status: "fail", Detail: "回答 19，参考答案 21"}, initialRound.Checks[0])
	activeHold := func(account int64) *service.IntelligenceProtectionDetail {
		t.Helper()
		holds, err := svc.AccountProtectionDetails(ctx, account)
		require.NoError(t, err)
		require.Len(t, holds, 1)
		require.Equal(t, "intelligence", holds[0].Mode)
		require.Equal(t, plan.ModelID, holds[0].ModelID)
		require.Equal(t, plan.ID, holds[0].PlanID)
		require.NotNil(t, holds[0].Intelligence)
		require.NotNil(t, holds[0].Intelligence.HoldRound)
		return holds[0].Intelligence
	}
	require.Equal(t, initialRound, activeHold(private).HoldRound)
	for _, row := range overview.Results {
		require.NotNil(t, row.Evidence)
		require.Len(t, row.Evidence.Checks, 2)
		require.Equal(t, "candy", row.Evidence.Checks[0].Key)
		require.Equal(t, "http_429", row.Evidence.Checks[1].Key)
	}
	up.mu.Lock()
	counts := map[int64]int{both: up.calls[both], private: up.calls[private], imageOnly: up.calls[imageOnly]}
	up.mu.Unlock()
	require.Equal(t, map[int64]int{both: 2, private: 1, imageOnly: 0}, counts, "%+v", overview)
	// Each upstream call has one site-funded usage row, including the failed intelligence check.
	require.EqualValues(t, 3, id(`SELECT count(*) FROM usage_logs WHERE account_id=ANY($1)`, pq.Array([]int64{both, private})))
	require.EqualValues(t, 2, id(`SELECT count(*) FROM usage_logs WHERE account_id=$1 AND group_id=$2 AND inbound_endpoint='/internal/channel-quality'
 AND billing_mode='token' AND input_tokens=20 AND input_cost=0.0002 AND output_tokens=10 AND output_cost=0.0002
 AND COALESCE(account_stats_cost,total_cost)*account_rate_multiplier=0.0001 AND actual_cost=0 AND user_id IS NULL AND api_key_id IS NULL`, both, g1))
	require.EqualValues(t, 1, id(`SELECT count(*) FROM usage_logs WHERE account_id=$1 AND group_id=$2 AND inbound_endpoint='/internal/channel-quality'
 AND total_cost>0 AND actual_cost=0 AND user_id IS NULL AND api_key_id IS NULL`, private, g2))
	// The plan has run and the administrator already sees the results. User
	// publication is a separate setting that must be explicitly enabled.
	settings := admin.NewSettingHandler(service.NewSettingService(repository.NewSettingRepository(client), cfg), nil, nil, nil, nil, nil, nil)
	router.GET("/admin/settings/intelligence-visibility", settings.GetIntelligenceVisibility)
	router.PUT("/admin/settings/intelligence-visibility", settings.UpdateIntelligenceVisibility)
	t.Cleanup(func() { exec(`DELETE FROM settings WHERE key=$1`, service.SettingKeyIntelligenceRoundsVisible) })
	visibilityRequest := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/admin/settings/intelligence-visibility", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	getVisibility := func(want bool) {
		t.Helper()
		w := visibilityRequest(http.MethodGet, "")
		require.Equal(t, http.StatusOK, w.Code)
		var state struct{ Data struct{ Enabled *bool } }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &state))
		require.NotNil(t, state.Data.Enabled)
		require.Equal(t, want, *state.Data.Enabled)
	}
	getVisibility(false)
	require.Equal(t, http.StatusBadRequest, visibilityRequest(http.MethodPut, `{}`).Code)
	require.Equal(t, http.StatusOK, visibilityRequest(http.MethodPut, `{"enabled":true}`).Code)
	getVisibility(true)
	pub, err := svc.PublicIntelligence()
	require.NoError(t, err)
	publicRound, err := pub.PublicIntelligenceRounds(ctx, user, g1, "")
	require.NoError(t, err)
	require.Len(t, publicRound, 1)
	require.Equal(t, "pass", publicRound[0].State)
	hidden, err := pub.PublicIntelligenceRounds(ctx, user, g2, "")
	require.NoError(t, err)
	require.Empty(t, hidden)
	exec(`INSERT INTO user_allowed_groups(user_id,group_id) VALUES($1,$2)`, user, g2)
	merged, err := pub.PublicIntelligenceRounds(ctx, user, g2, "")
	require.NoError(t, err)
	require.Len(t, merged, 1)
	require.Equal(t, "pass", merged[0].State)
	var artwork int64
	for _, r := range overview.Results {
		if r.AccountID == both {
			artwork = r.ResultID
		}
	}
	detail, err := pub.PublicIntelligenceRoundDetails(ctx, user, g2, "", merged[0].ID)
	require.NoError(t, err)
	require.Len(t, detail.Samples, 1)
	require.Contains(t, detail.Samples[0].OutputHTML, "<svg")
	exec(`DELETE FROM user_allowed_groups WHERE user_id=$1 AND group_id=$2`, user, g2)
	_, err = pub.PublicIntelligenceRoundDetails(ctx, user, g2, "", merged[0].ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
	// An administrator can correct the automatically accepted artwork. Both
	// the same public round and this target's scheduling reflect the decision.
	require.NoError(t, svc.ReviewIntelligenceArt(ctx, artwork, user, "fail", "invalid drawing"))
	veto := activeHold(both).HoldRound
	require.Equal(t, artwork, veto.ResultID)
	require.True(t, veto.ArtworkVeto)
	require.Equal(t, "invalid drawing", veto.ReviewReason)
	reviewed, err := pub.PublicIntelligenceRounds(ctx, user, g1, "")
	require.NoError(t, err)
	require.Equal(t, "degraded", reviewed[0].State)
	require.EqualValues(t, 1, id(`SELECT count(*) FROM accounts WHERE id=$1 AND status='quality_paused'`, both))
	require.NoError(t, svc.ReviewIntelligenceArt(ctx, artwork, user, "pass", "corrected review"))
	corrected, err := pub.PublicIntelligenceRounds(ctx, user, g1, "")
	require.NoError(t, err)
	require.Equal(t, "pass", corrected[0].State)
	require.EqualValues(t, 1, id(`SELECT count(*) FROM accounts WHERE id=$1 AND status='active'`, both))
	require.EqualValues(t, 1, id(`SELECT count(*) FROM accounts WHERE id=$1 AND status='quality_paused'`, private))
	require.EqualValues(t, 3, id(`SELECT count(*) FROM quality_probe_attempts WHERE intelligence_probe AND account_id=ANY($1)`, pq.Array([]int64{both, private, imageOnly})))

	up.paths = map[int64]string{}
	t.Run("independent capability compares only due accounts without isolating", func(t *testing.T) {
		first, second := group(false), group(true)
		groupIDs = append(groupIDs, first, second)
		shared, other := account(), account()
		accountIDs = append(accountIDs, shared, other)
		tag := id(`INSERT INTO account_channel_tags(name,color) VALUES($1,'#123456') RETURNING id`, uuid.NewString())
		t.Cleanup(func() {
			exec(`UPDATE accounts SET channel_tag_id=NULL WHERE id=$1`, shared)
			exec(`DELETE FROM account_channel_tags WHERE id=$1`, tag)
		})
		exec(`UPDATE accounts SET channel_tag_id=$1 WHERE id=$2`, tag, shared)
		exec(`INSERT INTO account_groups(account_id,group_id) VALUES($1,$3),($1,$4),($2,$4)`, shared, other, first, second)
		for _, aid := range []int64{shared, other} {
			up.replies[aid] = slices.Repeat([]intelligenceTestReply{{http.StatusOK, "incorrect"}}, 3)
		}
		probe, err := svc.CreatePlan(ctx, &service.ScheduledTestPlan{
			GroupIDs: []int64{first, second}, ModelIDs: []string{"gpt-5.4"}, Enabled: true,
			Protection: service.ScheduledTestProtectionConfig{Intelligence: &service.IntelligencePolicy{
				AutoIsolate: true, CapabilityProbeEnabled: true, CapabilityIntervalHours: 24,
			}},
		})
		require.NoError(t, err)
		t.Cleanup(func() { exec(`DELETE FROM scheduled_test_plans WHERE id=$1`, probe.ID) })
		probe.IntelligenceProbeOnly = true
		runner.RunPlanNow(ctx, probe)
		runner.RunPlanNow(ctx, probe)
		require.Equal(t, 3, up.calls[shared])
		require.Equal(t, 3, up.calls[other])
		exec(`UPDATE accounts SET channel_tag_id=NULL WHERE id=$1`, shared)
		require.EqualValues(t, 2, id(`SELECT count(DISTINCT probe_id) FROM intelligence_probe_results WHERE plan_id=$1`, probe.ID))
		require.EqualValues(t, 2, id(`SELECT count(*) FROM intelligence_probe_results
 WHERE plan_id=$1 AND account_id=$2 AND channel_tag_id=$3 AND request_count=3 AND failed_request_count=0`, probe.ID, shared, tag))
		require.EqualValues(t, 1, id(`SELECT count(*) FROM intelligence_probe_results
 WHERE plan_id=$1 AND account_id=$2 AND channel_tag_id IS NULL AND probe_id IS NOT NULL`, probe.ID, other))
		// Read the actual diagnostic payload through the reporting query. The
		// account is now untagged, but its two group projections still belong to
		// the same original channel and must charge exactly three requests.
		usage := service.NewUsageService(repository.NewUsageLogRepository(client, db), nil, nil, nil)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: user})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
		now := time.Now().UTC()
		c.Request = httptest.NewRequest(http.MethodGet, fmt.Sprintf(
			"/admin/usage/channel-tag-quality?start_date=%s&end_date=%s&timezone=UTC&model=gpt-5.4&channel_tag_id=%d&breakdown=accounts",
			now.Add(-time.Hour).Format(time.DateOnly), now.Format(time.DateOnly), tag), nil)
		admin.NewUsageHandler(usage, nil, nil, nil).ChannelTagQuality(c)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var report struct {
			Data service.ChannelTagQualityReport
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &report))
		require.Len(t, report.Data.Items, 1)
		item := report.Data.Items[0]
		require.Equal(t, shared, item.AccountID)
		require.EqualValues(t, 1, item.Graded)
		require.EqualValues(t, 3, item.Requests)
		require.Zero(t, item.FailedRequests)
		require.Zero(t, item.MatchedGraded)
		got, err := svc.IntelligenceOverview(ctx, probe.ID)
		require.NoError(t, err)
		require.Empty(t, got.States)
		require.Empty(t, got.Results)
		require.Len(t, got.Probes, 3)
		require.Len(t, got.CapabilityComparisons, 1)
		var seed string
		for _, obs := range got.Probes {
			var detail service.QualityCapabilityResult
			require.NoError(t, json.Unmarshal(obs.Detail, &detail))
			require.NotEmpty(t, detail.Seed)
			if seed == "" {
				seed = detail.Seed
			}
			require.Equal(t, seed, detail.Seed)
			c := got.CapabilityComparisons[obs.ComparisonID]
			require.NotNil(t, c)
			require.Equal(t, "independent", c.Source)
			require.Equal(t, service.PlatformOpenAI, c.Platform)
			require.Equal(t, service.APIProtocolResponses, c.Protocol)
			require.Equal(t, service.IntelligenceCapabilityCounts{Failed: 2}, c.IntelligenceCapabilityCounts)
		}
	})
	t.Run("independent fingerprint usage and account state", func(t *testing.T) {
		first, second := group(false), group(true)
		groupIDs = append(groupIDs, first, second)
		shared, unauthorized, throttled := account(), account(), account()
		accountIDs = append(accountIDs, shared, unauthorized, throttled)
		exec(`INSERT INTO account_groups(account_id,group_id) VALUES($1,$4),($1,$5),($2,$4),($3,$4)`, shared, unauthorized, throttled, first, second)
		up.replies[shared] = []intelligenceTestReply{correct, correct, correct}
		up.replies[unauthorized] = slices.Repeat([]intelligenceTestReply{{http.StatusUnauthorized, `{"error":{"message":"unauthorized"}}`}}, 4)
		up.replies[throttled] = slices.Repeat([]intelligenceTestReply{limited}, 4)
		probe, err := svc.CreatePlan(ctx, &service.ScheduledTestPlan{
			GroupIDs: []int64{first, second}, ModelIDs: []string{"gpt-5.4"}, Enabled: true,
			Protection: service.ScheduledTestProtectionConfig{Intelligence: &service.IntelligencePolicy{
				AutoIsolate: true, FingerprintProbeEnabled: true, FingerprintIntervalHours: 24,
			}},
		})
		require.NoError(t, err)
		t.Cleanup(func() { exec(`DELETE FROM scheduled_test_plans WHERE id=$1`, probe.ID) })
		probe.IntelligenceProbeOnly = true
		runner.RunPlanNow(ctx, probe)
		runner.RunPlanNow(ctx, probe) // No duplicate requests during this interval.
		require.Equal(t, 3, up.calls[shared])
		require.Equal(t, 4, up.calls[unauthorized])
		require.Equal(t, 4, up.calls[throttled])
		ids := pq.Array([]int64{shared, unauthorized, throttled})
		require.EqualValues(t, 3, id(`SELECT count(DISTINCT probe_id) FROM intelligence_probe_results WHERE plan_id=$1`, probe.ID))
		require.EqualValues(t, 2, id(`SELECT count(*) FROM intelligence_probe_results
 WHERE plan_id=$1 AND account_id<>$2 AND request_count=4 AND failed_request_count=4`, probe.ID, shared))
		require.EqualValues(t, 3, id(`SELECT count(*) FROM accounts WHERE id=ANY($1) AND status='active' AND rate_limit_reset_at IS NULL`, ids))
		require.EqualValues(t, 11, id(`SELECT count(*) FROM quality_probe_attempts WHERE intelligence_probe AND account_id=ANY($1)`, ids))
		require.EqualValues(t, 11, id(`SELECT count(*) FROM usage_logs WHERE account_id=ANY($1) AND actual_cost=0 AND user_id IS NULL AND api_key_id IS NULL`, ids))
		require.EqualValues(t, 3, id(`SELECT count(*) FROM usage_logs WHERE account_id=$1 AND group_id=$2 AND input_tokens=20 AND output_tokens=10 AND total_cost>0`, shared, first))
		got, err := svc.IntelligenceOverview(ctx, probe.ID)
		require.NoError(t, err)
		require.Empty(t, got.Results)
		require.Empty(t, got.States)
		require.Len(t, got.Probes, 4) // One observation for each account/group binding.
		for _, observation := range got.Probes {
			require.NotEmpty(t, observation.Reason)
			if observation.AccountID == shared {
				require.Equal(t, "pass", observation.Status)
				continue
			}
			require.Equal(t, "fail", observation.Status)
			var detail struct {
				ExecutionFailed bool `json:"execution_failed"`
			}
			require.NoError(t, json.Unmarshal(observation.Detail, &detail))
			require.True(t, detail.ExecutionFailed)
		}
	})
	for _, tc := range []struct{ platform, model, path string }{
		{"anthropic", "claude-sonnet-4-5", "/messages"},
		{"gemini", "gemini-2.5-flash", "/gemini-2.5-flash:streamGenerateContent"},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			gid := id(`INSERT INTO groups(name,platform) VALUES($1,$2) RETURNING id`, uuid.NewString(), tc.platform)
			groupIDs = append(groupIDs, gid)
			// Even an empty group should pick the platform's default effort.
			w := create(tc.model, gid)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var native service.ScheduledTestPlan
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &native))
			t.Cleanup(func() { exec(`DELETE FROM scheduled_test_plans WHERE id=$1`, native.ID) })
			require.Empty(t, native.ReasoningEffort)
			aid := id(`INSERT INTO accounts(name,type,platform,credentials) VALUES($1,'apikey',$2,'{"api_key":"fixture-only"}') RETURNING id`, uuid.NewString(), tc.platform)
			accountIDs = append(accountIDs, aid)
			exec(`INSERT INTO account_groups(account_id,group_id) VALUES($1,$2)`, aid, gid)
			up.paths[aid] = tc.path
			up.replies[aid] = []intelligenceTestReply{correct, art}
			runner.RunPlanNow(ctx, &native)
			got, err := svc.IntelligenceOverview(ctx, native.ID)
			require.NoError(t, err)
			require.Len(t, got.Results, 1)
			require.Equal(t, aid, got.Results[0].AccountID)
			require.Equal(t, tc.model, got.Results[0].Model)
			require.Equal(t, "pass", got.Results[0].Verdict, "%+v", got.Results[0])
			require.Equal(t, "default", got.Results[0].Artwork)
			require.Equal(t, 2, up.calls[aid])
			rounds, err := pub.PublicIntelligenceRounds(ctx, user, gid, tc.model)
			require.NoError(t, err)
			require.Len(t, rounds, 1)
			require.Equal(t, "pass", rounds[0].State)
		})
	}

	require.Equal(t, http.StatusOK, visibilityRequest(http.MethodPut, `{"enabled":false}`).Code)
	getVisibility(false)
	unpublished, err := pub.PublicIntelligenceRounds(ctx, user, g1, "")
	require.NoError(t, err)
	require.Empty(t, unpublished)

	// Advance only the persisted due time to exercise the real runner without
	// a 30-minute wait. Both the delay and account status are verified first.
	checkState := func(account int64, verdict string, passes, minutes int, status string) {
		t.Helper()
		var actualVerdict, actualStatus string
		var actualPasses int
		var delay sql.NullFloat64
		require.NoError(t, db.QueryRowContext(ctx, `SELECT s.verdict,s.passes,a.status,extract(epoch FROM s.next_check-o.finished_at)
 FROM intelligence_model_states s JOIN accounts a ON a.id=s.account_id JOIN intelligence_observations o ON o.result_id=s.last_result_id
 WHERE s.plan_id=$1 AND s.account_id=$2 AND s.model_key=$3`, plan.ID, account, plan.ModelID).Scan(&actualVerdict, &actualPasses, &actualStatus, &delay))
		require.Equal(t, verdict, actualVerdict)
		require.Equal(t, passes, actualPasses)
		require.Equal(t, status, actualStatus)
		require.Equal(t, minutes > 0, delay.Valid)
		if delay.Valid {
			require.InDelta(t, minutes*60, delay.Float64, 0.01)
		}
	}
	advance := func() {
		exec(`UPDATE intelligence_model_states SET next_check=clock_timestamp() WHERE plan_id=$1 AND next_check IS NOT NULL`, plan.ID)
	}
	run := func(retest bool, want ...service.IntelligenceTarget) {
		t.Helper()
		current, err := svc.GetPlan(ctx, plan.ID)
		require.NoError(t, err)
		if retest {
			current.IntelligenceRetest = true
			current.IntelligenceTargets, err = plans.(service.IntelligenceRetestRepository).DueIntelligenceTargets(ctx, plan.ID, time.Now())
			require.NoError(t, err)
			require.ElementsMatch(t, want, current.IntelligenceTargets)
		}
		runner.RunPlanNow(ctx, current)
	}

	checkState(private, "confirmed", 0, 30, "quality_paused")
	t.Run("diagnostic settings preserve isolation and recovery", func(t *testing.T) {
		current, err := svc.GetPlan(ctx, plan.ID)
		require.NoError(t, err)
		version := current.Protection.Intelligence.Version
		for _, hours := range []int{24, 48, 0} {
			cfg := current.Protection.Intelligence
			cfg.FingerprintProbeEnabled = hours > 0
			cfg.FingerprintIntervalHours = hours
			current, err = svc.UpdatePlan(ctx, current)
			require.NoError(t, err)
			require.Equal(t, hours, current.Protection.Intelligence.FingerprintIntervalHours)
			require.Equal(t, version, current.Protection.Intelligence.Version)
			require.Equal(t, initialRound, activeHold(private).HoldRound)
			checkState(private, "confirmed", 0, 30, "quality_paused")
		}
	})
	advance()
	run(false)
	checkState(private, "pass", 1, 5, "quality_paused")
	recovering := activeHold(private)
	require.Equal(t, 1, recovering.Passes)
	require.Equal(t, initialRound, recovering.HoldRound)
	checkState(both, "suspect", 0, 5, "active")
	advance()
	run(true, service.IntelligenceTarget{AccountID: private, Model: plan.ModelID}, service.IntelligenceTarget{AccountID: both, Model: plan.ModelID})
	checkState(private, "pass", 2, 0, "active")
	checkState(both, "suspect", 0, 5, "active")
	advance()
	run(true, service.IntelligenceTarget{AccountID: both, Model: plan.ModelID})
	checkState(both, "confirmed", 0, 30, "quality_paused")
	require.EqualValues(t, 3, id(`SELECT count(DISTINCT run_id) FROM scheduled_test_results
 WHERE plan_id=$1 AND account_id=$2 AND execution_info->'intelligence'->>'candy_http_status'='429'`, plan.ID, both))
	// This targeted retest has no public-round snapshot. Its isolation reason
	// must still be readable after routine result retention.
	require.NoError(t, results.PruneOldResults(ctx, plan.ID, 0))
	limitedRound := activeHold(both).HoldRound
	require.Equal(t, service.IntelligenceCheck{Key: "http_429", Status: "fail", Detail: "连续限流 3/3"}, limitedRound.Checks[1])
	require.NoError(t, svc.ReleaseIntelligenceHold(ctx, plan.ID, both, plan.ModelID, user))
	require.NoError(t, results.PruneOldResults(ctx, plan.ID, 0))
	require.Zero(t, id(`SELECT count(*) FROM scheduled_test_results WHERE id=$1`, limitedRound.ResultID))

	router.GET("/admin/intelligence/workflow", handler.GetIntelligenceWorkflow)
	router.PUT("/admin/intelligence/workflow", handler.SetIntelligenceWorkflow)
	workflowRequest := func(method string, body any, status int) service.IntelligenceWorkflow {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, "/admin/intelligence/workflow", strings.NewReader(string(payload)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		var response struct{ Data service.IntelligenceWorkflow }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		return response.Data
	}
	t.Cleanup(func() { exec(`DELETE FROM settings WHERE key='intelligence_monitoring_workflow'`) })
	initial := workflowRequest(http.MethodGet, nil, 200)
	require.Len(t, initial.Questions, 2)
	require.Equal(t, "candy", initial.Questions[0].ID)
	require.Contains(t, initial.Questions[1].Prompt, "自行车")
	require.Equal(t, http.StatusOK, visibilityRequest(http.MethodPut, `{"enabled":true}`).Code)
	picture := initial.Questions[1]
	picture.Prompt = "请画摩托车"
	number := initial.Questions[0]
	answer := float64(7)
	custom := service.IntelligenceQuestion{ID: "custom", Name: "Seven", Kind: "number", Prompt: "3 + 4?", Answer: &answer, Enabled: true}
	otherArt := service.IntelligenceQuestion{ID: "second-art", Name: "Second picture", Kind: "html", Prompt: "画一只猫", Enabled: true}
	t.Run("ordered workflow preserves old custom questions with built-in IDs", func(t *testing.T) {
		legacy := service.IntelligenceWorkflow{Revision: "legacy", Questions: []service.IntelligenceQuestion{custom, otherArt, number}}
		legacy.Questions[0].ID = "fingerprint"
		legacy.Questions[1].ID = "capability"
		legacy.Questions[2].ID = "q-fingerprint"
		raw, err := json.Marshal(legacy)
		require.NoError(t, err)
		exec(`INSERT INTO settings(key,value) VALUES('intelligence_monitoring_workflow',$1)`, string(raw))
		t.Cleanup(func() { exec(`DELETE FROM settings WHERE key='intelligence_monitoring_workflow'`) })
		legacy.Questions[0].ID = "q-fingerprint-2"
		legacy.Questions[1].ID = "q-capability"
		require.Equal(t, legacy, workflowRequest(http.MethodGet, nil, http.StatusOK))
	})
	flow := initial
	seven := intelligenceTestReply{200, "7"}
	t.Run("policy switches filter the workflow without changing other groups", func(t *testing.T) {
		// The built-in pair is selectable before the first site workflow save.
		local, err := svc.CreatePlan(ctx, &service.ScheduledTestPlan{
			GroupIDs: []int64{g1}, ModelIDs: []string{plan.ModelID}, Enabled: true,
			Protection: service.ScheduledTestProtectionConfig{Intelligence: &service.IntelligencePolicy{
				DisabledQuestionIDs: []string{"pelican"}, FingerprintProbeEnabled: true, CapabilityProbeEnabled: true,
			}},
		})
		require.NoError(t, err)
		t.Cleanup(func() { exec(`DELETE FROM scheduled_test_plans WHERE id=$1`, local.ID) })
		require.Equal(t, []service.IntelligenceQuestion{number}, local.Protection.Intelligence.Questions)
		candyID := id(`SELECT id FROM scheduled_test_definitions WHERE key='candy' AND deleted_at IS NULL`)
		require.Equal(t, []int64{candyID}, local.TestDefinitionIDs)
		load := func(policyID int64) *service.ScheduledTestPlan {
			t.Helper()
			p, err := svc.GetPlan(ctx, policyID)
			require.NoError(t, err)
			return p
		}

		fp := service.IntelligenceQuestion{ID: "fingerprint", Kind: "fingerprint", Name: "Fingerprint", Enabled: true}
		capability := service.IntelligenceQuestion{ID: "capability", Kind: "capability", Name: "Capability", Enabled: true}
		flow.Questions = []service.IntelligenceQuestion{number, fp, capability, picture}
		flow = workflowRequest(http.MethodPut, flow, http.StatusOK)
		local = load(local.ID)
		require.Equal(t, flow.Questions[:3], local.Protection.Intelligence.Questions)
		require.Equal(t, flow.Questions, load(plan.ID).Protection.Intelligence.Questions)

		// A suspended independent timer must not take over when its workflow step is switched off.
		update := func(settings string, status int) {
			t.Helper()
			body := fmt.Sprintf(`{"protection":{"intelligence":%s}}`, settings)
			req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/admin/scheduled-test-plans/%d", local.ID), strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, status, w.Code, w.Body.String())
		}
		update(`{"disabled_question_ids":["fingerprint","capability","pelican"],"fingerprint_probe_enabled":true,"capability_probe_enabled":true}`, http.StatusOK)
		update(`{"disabled_question_ids":["candy","fingerprint","capability","pelican"]}`, http.StatusBadRequest)
		update(`{"disabled_question_ids":["unknown"]}`, http.StatusBadRequest)
		update(`{"disabled_question_ids":["candy","candy"]}`, http.StatusBadRequest)
		filtered := load(local.ID)
		cfg := filtered.Protection.Intelligence
		require.NotEqual(t, local.Protection.Intelligence.Version, cfg.Version)
		require.Equal(t, []service.IntelligenceQuestion{number}, cfg.Questions)
		require.False(t, cfg.FingerprintProbeEnabled)
		require.False(t, cfg.CapabilityProbeEnabled)
		due, err := plans.(service.IntelligenceProbeDueRepository).HasDueIntelligenceProbes(ctx, local.ID, time.Now())
		require.NoError(t, err)
		require.False(t, due)
		up.calls[both], up.replies[both] = 0, []intelligenceTestReply{correct}
		runner.RunPlanNow(ctx, filtered)
		require.Equal(t, 1, up.calls[both])
		got, err := svc.IntelligenceOverview(ctx, local.ID)
		require.NoError(t, err)
		require.Len(t, got.Results, 1)
		require.Equal(t, "pass", got.Results[0].Verdict)
		require.Len(t, got.Results[0].Evidence.Checks, 1)
		require.Empty(t, got.Probes)

		// An older client changing the interval must not re-enable skipped steps.
		update(`{"interval_minutes":30}`, http.StatusOK)
		require.Equal(t, cfg.Questions, load(local.ID).Protection.Intelligence.Questions)

		invalid := service.IntelligenceWorkflow{Revision: flow.Revision, Questions: []service.IntelligenceQuestion{picture}}
		workflowRequest(http.MethodPut, invalid, http.StatusBadRequest)
		require.Equal(t, flow, workflowRequest(http.MethodGet, nil, http.StatusOK))
		require.Equal(t, flow.Questions, load(plan.ID).Protection.Intelligence.Questions)
		for _, enabled := range []bool{false, true} {
			fp.Enabled = enabled
			flow.Questions = []service.IntelligenceQuestion{picture, capability, custom, fp, number}
			flow = workflowRequest(http.MethodPut, flow, http.StatusOK)
			current := load(local.ID)
			require.ElementsMatch(t, []string{"fingerprint", "capability", "pelican"}, current.Protection.Intelligence.DisabledQuestionIDs)
			require.Equal(t, []service.IntelligenceQuestion{custom, number}, current.Protection.Intelligence.Questions)
			require.Equal(t, []int64{candyID}, current.TestDefinitionIDs)
			require.Equal(t, flow.Selected(), load(plan.ID).Protection.Intelligence.Questions)
		}
		// Removing a skipped question from the bank prunes only its ID, without
		// invalidating an unchanged execution or its retry history.
		version := load(local.ID).Protection.Intelligence.Version
		flow.Questions = flow.Questions[1:]
		flow = workflowRequest(http.MethodPut, flow, http.StatusOK)
		current := load(local.ID).Protection.Intelligence
		require.Equal(t, version, current.Version)
		require.ElementsMatch(t, []string{"fingerprint", "capability"}, current.DisabledQuestionIDs)
		update(`{"disabled_question_ids":[]}`, http.StatusOK)
		require.Equal(t, flow.Questions, load(local.ID).Protection.Intelligence.Questions)
	})
	for _, tc := range []struct {
		name      string
		questions []service.IntelligenceQuestion
		replies   []intelligenceTestReply
		artwork   string
	}{
		{"numeric only", []service.IntelligenceQuestion{custom}, []intelligenceTestReply{seven}, "not_selected"},
		{"artwork only", []service.IntelligenceQuestion{picture}, []intelligenceTestReply{art}, "default"},
		{"four ordered questions", []service.IntelligenceQuestion{picture, custom, number, otherArt}, []intelligenceTestReply{art, seven, correct, art}, "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, err := svc.GetPlan(ctx, plan.ID)
			require.NoError(t, err)
			flow.Questions = tc.questions
			flow = workflowRequest(http.MethodPut, flow, 200)
			current, err := svc.GetPlan(ctx, plan.ID)
			require.NoError(t, err)
			require.NotEqual(t, old.Protection.Intelligence.Version, current.Protection.Intelligence.Version)
			require.Equal(t, tc.questions, current.Protection.Intelligence.Questions)
			require.Equal(t, plan.GroupIDs, current.GroupIDs)
			require.True(t, current.Protection.Intelligence.AutoIsolate)
			newPlan := create("gpt-6.2-astra")
			require.Equal(t, 200, newPlan.Code, newPlan.Body.String())
			var created service.ScheduledTestPlan
			require.NoError(t, json.Unmarshal(newPlan.Body.Bytes(), &created))
			require.Equal(t, tc.questions, created.Protection.Intelligence.Questions)
			t.Cleanup(func() { exec(`DELETE FROM scheduled_test_plans WHERE id=$1`, created.ID) })
			for _, account := range []int64{both, private} {
				up.calls[account] = 0
				up.replies[account] = tc.replies
			}
			run(false)
			require.Equal(t, len(tc.questions), up.calls[both])
			require.Equal(t, len(tc.questions), up.calls[private])
			admin, err := svc.IntelligenceOverview(ctx, plan.ID)
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(admin.Results), 2)
			for _, res := range admin.Results[:2] {
				require.Equal(t, "pass", res.Verdict)
				require.Len(t, res.Evidence.Checks, len(tc.questions))
				require.Equal(t, tc.artwork, res.Artwork)
				require.Empty(t, res.Evidence.ArtworkHTML, "overview omits artwork bodies")
				for i, name := range res.Evidence.ArtworkNames {
					require.NotEmpty(t, name)
					html, err := svc.IntelligenceArtwork(ctx, res.ResultID, i)
					require.NoError(t, err)
					require.Contains(t, html, "<svg")
				}
			}
			var runID string
			require.NoError(t, db.QueryRow(`SELECT run_id FROM scheduled_test_results WHERE id=$1`, admin.Results[0].ResultID).Scan(&runID))
			rounds, err := pub.PublicIntelligenceRounds(ctx, user, g1, "")
			require.NoError(t, err)
			var state string
			for _, row := range rounds {
				if row.ID == runID {
					state = row.State
				}
			}
			require.Equal(t, "pass", state)
			detail, err := pub.PublicIntelligenceRoundDetails(ctx, user, g1, "", runID)
			require.NoError(t, err)
			require.Len(t, detail.Samples, 1)
			require.Len(t, detail.Samples[0].Checks, len(tc.questions))
			require.Equal(t, tc.artwork, detail.Samples[0].ArtworkStatus)
			for i, q := range tc.questions {
				require.Equal(t, q.Name, detail.Samples[0].Checks[i].Name)
			}
		})
	}
	t.Run("ordered probes retry only a failed request and gate artwork", func(t *testing.T) {
		fp := service.IntelligenceQuestion{ID: "fingerprint", Kind: "fingerprint", Name: "模型行为指纹", Enabled: true}
		capability := service.IntelligenceQuestion{ID: "capability", Kind: "capability", Name: "随机能力检测", Enabled: true}
		flow.Questions = []service.IntelligenceQuestion{number, fp, capability, picture}
		flow = workflowRequest(http.MethodPut, flow, http.StatusOK)
		require.Equal(t, flow, workflowRequest(http.MethodGet, nil, http.StatusOK))
		current, err := svc.GetPlan(ctx, plan.ID)
		require.NoError(t, err)
		require.Equal(t, flow.Questions, current.Protection.Intelligence.Questions)

		// The second fingerprint request needs one retry. Nonempty wrong
		// answers to the random questions are graded once, never retried.
		temporary := intelligenceTestReply{http.StatusBadGateway, `{"error":{"message":"temporarily unavailable"}}`}
		incorrect := intelligenceTestReply{http.StatusOK, "incorrect"}
		up.calls[both], up.calls[private] = 0, 0
		up.replies[both] = []intelligenceTestReply{correct, correct, temporary, correct, correct, incorrect, incorrect, incorrect}
		up.replies[private] = []intelligenceTestReply{wrong}
		runner.RunPlanNow(ctx, current)
		require.Equal(t, 8, up.calls[both])
		require.Equal(t, 1, up.calls[private], "failed candy must skip both diagnostics and the artwork")
		admin, err := svc.IntelligenceOverview(ctx, plan.ID)
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(admin.Results), 2)
		for _, res := range admin.Results[:2] {
			require.Equal(t, "confirmed", res.Verdict)
			require.Equal(t, "skipped", res.Artwork)
			require.NotNil(t, res.Evidence)
			require.Len(t, res.Evidence.Checks, 4)
			want := []string{"pass", "pass", "fail", "skipped"}
			if res.AccountID == private {
				want = []string{"fail", "skipped", "skipped", "skipped"}
			}
			for i, check := range res.Evidence.Checks {
				require.Equal(t, flow.Questions[i].ID, check.Key)
				require.Equal(t, want[i], check.Status)
			}
		}
		require.Equal(t, "fail", activeHold(both).HoldRound.Checks[2].Status)
		require.Equal(t, "fail", activeHold(private).HoldRound.Checks[0].Status)
		// The shared account generated one observation per probe per group.
		// Both projections retain the link to the same workflow result.
		require.Len(t, admin.Probes, 4)
		require.EqualValues(t, 4, id(`SELECT count(*) FROM intelligence_probe_results x
 JOIN scheduled_test_results s ON s.id=x.source_result_id AND s.account_id=x.account_id
 WHERE x.plan_id=$1`, plan.ID))
		require.Len(t, admin.CapabilityComparisons, 1)
		require.EqualValues(t, 2, id(`SELECT count(DISTINCT probe_id) FROM intelligence_probe_results WHERE plan_id=$1`, plan.ID))
		require.EqualValues(t, 2, id(`SELECT count(*) FROM intelligence_probe_results
 WHERE plan_id=$1 AND kind='fingerprint' AND request_count=4 AND failed_request_count=1`, plan.ID))
		require.EqualValues(t, 2, id(`SELECT count(*) FROM intelligence_probe_results
 WHERE plan_id=$1 AND kind='capability' AND request_count=3 AND failed_request_count=0`, plan.ID))
		for _, observation := range admin.Probes {
			require.Equal(t, both, observation.AccountID)
			require.Equal(t, map[string]string{"fingerprint": "pass", "capability": "fail"}[observation.Kind], observation.Status)
			if observation.Kind == "capability" {
				c := admin.CapabilityComparisons[observation.ComparisonID]
				require.NotNil(t, c)
				require.Equal(t, "workflow", c.Source)
				require.Equal(t, service.IntelligenceCapabilityCounts{Failed: 1}, c.IntelligenceCapabilityCounts)
			} else {
				require.Empty(t, observation.ComparisonID)
			}
		}
		for _, gid := range []int64{g1, g2} {
			require.EqualValues(t, 2, id(`SELECT count(DISTINCT kind) FROM intelligence_probe_results WHERE plan_id=$1 AND group_id=$2`, plan.ID, gid))
		}
		probes, err := pub.PublicIntelligenceProbes(ctx, user, g1, plan.ModelID)
		require.NoError(t, err)
		require.Len(t, probes, 2)
		for _, probe := range probes {
			require.Len(t, probe.Samples, 1)
			sample := probe.Samples[0]
			require.Equal(t, plan.ModelID, sample.Model)
			if probe.Kind == "fingerprint" {
				require.Equal(t, "pass", sample.Status)
				require.NotNil(t, sample.Fingerprint)
				require.Equal(t, "inconclusive", sample.Fingerprint.Conclusion)
				require.Len(t, sample.Fingerprint.Sequences, 3)
			} else {
				require.Equal(t, "fail", sample.Status)
				require.NotNil(t, sample.Capability)
				require.Len(t, sample.Capability.Questions, 3)
				for _, question := range sample.Capability.Questions {
					require.NotEmpty(t, question.Prompt)
					require.NotEmpty(t, question.Expected)
					require.Empty(t, question.Answer, "free-form replies stay private")
					require.Equal(t, "fail", question.Verdict)
				}
			}
		}
	})
	t.Run("diagnostic only workflow keeps execution failure separate from isolation", func(t *testing.T) {
		for _, account := range []int64{both, private} {
			require.NoError(t, svc.ReleaseIntelligenceHold(ctx, plan.ID, account, plan.ModelID, user))
			up.calls[account] = 0
		}
		flow.Questions = []service.IntelligenceQuestion{{ID: "fingerprint", Kind: "fingerprint", Name: "模型行为指纹", Enabled: true}}
		flow = workflowRequest(http.MethodPut, flow, http.StatusOK)
		current, err := svc.GetPlan(ctx, plan.ID)
		require.NoError(t, err)
		require.True(t, current.Protection.Intelligence.AutoIsolate)
		// A supported alias without a reference stays inconclusive. No diagnostic
		// prompt should be sent, and a missing detail must still be persistable.
		exec(`UPDATE accounts SET credentials=credentials || '{"model_mapping":{"gpt-6.2-astra":"unlisted-text-model"}}'::jsonb WHERE id=$1`, private)
		up.replies[both] = slices.Repeat([]intelligenceTestReply{{http.StatusBadGateway, "temporary failure"}}, 4)
		up.replies[private] = nil
		runner.RunPlanNow(ctx, current)
		require.Equal(t, 4, up.calls[both])
		require.Zero(t, up.calls[private])
		admin, err := svc.IntelligenceOverview(ctx, plan.ID)
		require.NoError(t, err)
		require.Empty(t, admin.States)
		require.GreaterOrEqual(t, len(admin.Results), 2)
		for _, res := range admin.Results[:2] {
			require.Len(t, res.Evidence.Checks, 1)
			require.Equal(t, "fingerprint", res.Evidence.Checks[0].Key)
			if res.AccountID == both {
				require.Equal(t, "unknown", res.Verdict)
				require.Equal(t, "fail", res.Evidence.Checks[0].Status)
				require.Contains(t, res.ErrorMessage, "重试 3 次")
			} else {
				require.Equal(t, "pass", res.Verdict)
			}
		}
	})
	workflowRequest(http.MethodPut, initial, 400) // stale revision
	invalid := flow
	invalid.Questions = nil
	workflowRequest(http.MethodPut, invalid, 400)
	require.Equal(t, flow, workflowRequest(http.MethodGet, nil, 200))
}
