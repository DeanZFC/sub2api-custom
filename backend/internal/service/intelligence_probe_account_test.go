//go:build unit

package service

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type independentProbeAccounts struct {
	openAIAccountTestRepo
	account *Account
}

func (r *independentProbeAccounts) GetByID(context.Context, int64) (*Account, error) {
	return r.account, nil
}

func TestIndependentIntelligenceProbeProtectsAccountsAndRecordsUsage(t *testing.T) {
	const completed = `data: {"type":"response.output_text.delta","delta":"21"}

data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":100,"output_tokens":10}}}

`
	for _, tc := range []struct {
		name, kind, accountType, client string
		httpStatus, calls               int
		want                            string
	}{
		{"unauthorized", "fingerprint", AccountTypeAPIKey, "", 401, 4, "fail"},
		{"rate limited", "fingerprint", AccountTypeAPIKey, "", 429, 4, "fail"},
		{"OAuth quota", "fingerprint", AccountTypeOAuth, "", 429, 4, "fail"},
		{"SIWC cooldown", "fingerprint", AccountTypeOAuth, "siwc", 429, 4, "fail"},
		{"inconclusive samples", "fingerprint", AccountTypeAPIKey, "", 200, 3, "pass"},
		{"capability retries exhausted", "capability", AccountTypeAPIKey, "", 401, 4, "fail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Account{ID: 42, Platform: PlatformOpenAI, Type: tc.accountType, Status: StatusActive, Schedulable: true, GroupIDs: []int64{7, 8},
				Credentials: map[string]any{"api_key": "test", "access_token": "test", "base_url": "https://upstream.example.com", "oauth_client": tc.client},
				Extra:       map[string]any{openai_compat.ExtraKeyResponsesSupported: true}}
			accounts := &independentProbeAccounts{account: a}
			up := &queuedHTTPUpstream{}
			for range tc.calls {
				body := `{"error":{"message":"probe failed"}}`
				if tc.httpStatus == http.StatusOK {
					body = completed
				}
				response := newJSONResponse(tc.httpStatus, body)
				response.Header.Set("x-codex-primary-used-percent", "100")
				response.Header.Set("x-codex-primary-window-minutes", "300")
				response.Header.Set("x-codex-primary-reset-after-seconds", "300")
				up.responses = append(up.responses, response)
			}
			var reservations int64
			var runID string
			ops := &qualityOperationsStub{reserve: func(_ context.Context, accountID, _ int64, _ bool, session string) (*QualityProbeReservation, error) {
				require.Equal(t, a.ID, accountID)
				require.True(t, strings.HasPrefix(session, "intelligence:probe:"))
				if runID == "" {
					runID = session
				}
				require.Equal(t, runID, session)
				reservations++
				return &QualityProbeReservation{ID: reservations, AccountID: accountID}, nil
			}}
			cfg := &config.Config{}
			runner := &ScheduledTestRunnerService{automaticRetryBaseDelay: time.Nanosecond, accountTestSvc: &AccountTestService{
				accountRepo: accounts, httpUpstream: up, cfg: cfg, qualityOperations: ops,
				qualityPricing: NewModelPricingResolver(nil, NewBillingService(cfg, nil)),
			}}
			plan := &ScheduledTestPlan{ID: 3, GroupIDs: []int64{7}, Protection: ScheduledTestProtectionConfig{
				Intelligence: &IntelligencePolicy{FingerprintProbeEnabled: true, CapabilityProbeEnabled: true},
			}}
			got := runner.runIndependentProbe(context.Background(), plan, a.ID, 7, "gpt-5.4", "gpt-5.4", tc.kind)
			require.False(t, plan.IntelligenceProbeOnly)
			require.Equal(t, tc.want, got.Status)
			require.Equal(t, tc.calls, got.RequestCount)
			if tc.httpStatus == http.StatusOK {
				require.Zero(t, got.FailedRequestCount)
			} else {
				require.Equal(t, tc.calls, got.FailedRequestCount)
			}
			require.NotEmpty(t, got.Reason)
			require.Len(t, up.requests, tc.calls)
			require.Zero(t, accounts.setErrorID)
			require.Zero(t, accounts.clearedErrorID)
			require.Zero(t, accounts.rateLimitedID)
			require.Empty(t, accounts.updatedExtra)
			require.Len(t, ops.outcomes, tc.calls)
			require.Len(t, ops.usage, tc.calls)
			for i, usage := range ops.usage {
				require.EqualValues(t, i+1, usage.ReservationID)
				require.Equal(t, a.ID, usage.AccountID)
				require.Equal(t, []int64{7}, usage.GroupIDs)
				require.Equal(t, tc.httpStatus, usage.Attempt.HTTPStatus)
				require.Zero(t, usage.Cost.ActualCost)
				if tc.httpStatus == 200 {
					require.Equal(t, 100, usage.Tokens.InputTokens)
					require.Equal(t, 10, usage.Tokens.OutputTokens)
					require.Positive(t, usage.Cost.TotalCost)
					require.Equal(t, "unknown", gjson.GetBytes(got.Detail, "status").String())
				} else {
					require.NotEmpty(t, usage.Attempt.FailureKind)
				}
			}
		})
	}
}

func TestIndependentIntelligenceFingerprintExecutionFailures(t *testing.T) {
	plan := &ScheduledTestPlan{ID: 3, GroupIDs: []int64{7}, Protection: ScheduledTestProtectionConfig{
		Intelligence: &IntelligencePolicy{FingerprintProbeEnabled: true},
	}}
	a := &Account{ID: 42, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		GroupIDs: []int64{7}, Credentials: map[string]any{"access_token": "test"}}
	for _, tc := range []struct {
		name, target, want string
		calls              int
	}{
		{"unsupported model", "", "pass", 0},
		{"no reference", "custom-unknown-model", "pass", 0},
		{"expired deadline", "gpt-5.4", "unknown", 0},
		{"transport error", "gpt-5.4", "fail", 4},
		{"empty response", "gpt-5.4", "fail", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.name == "expired deadline" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
			}
			up := &queuedHTTPUpstream{}
			if tc.name == "empty response" {
				for range tc.calls {
					up.responses = append(up.responses, newJSONResponse(200, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"))
				}
			}
			runner := &ScheduledTestRunnerService{automaticRetryBaseDelay: time.Nanosecond, accountTestSvc: &AccountTestService{
				accountRepo: &independentProbeAccounts{account: a}, httpUpstream: up, cfg: &config.Config{},
			}}
			got := runner.runIndependentProbe(ctx, plan, a.ID, 7, "gpt-5.4", tc.target, "fingerprint")
			require.Equal(t, tc.want, got.Status)
			require.Equal(t, tc.want == "fail", gjson.GetBytes(got.Detail, "execution_failed").Bool())
			require.NotEmpty(t, got.Reason)
			require.Len(t, up.requests, tc.calls)
		})
	}
}
