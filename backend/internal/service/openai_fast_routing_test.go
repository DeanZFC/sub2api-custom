//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func fastRoutingContext(policy, tier string) (context.Context, *Group) {
	g := &Group{ID: 7, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true,
		FreeOpenAIFast: true, OpenAIFastRoutingPolicy: policy}
	ctx := context.WithValue(context.Background(), ctxkey.Group, g)
	return WithOpenAIRequestedServiceTier(ctx, tier), g
}

func fastRoutingAccount(id int64, free bool) Account {
	return Account{ID: id, GroupIDs: []int64{7}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Status: StatusActive, Schedulable: true, Concurrency: 3,
		Credentials: map[string]any{"api_key": "sk-test"},
		Extra:       map[string]any{OpenAIFreeFastCostEnabledKey: free, "openai_responses_supported": true}}
}

func TestFreeFastRoutingSelection(t *testing.T) {
	defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
	for _, advanced := range []string{"false", "true"} {
		for _, tc := range []struct {
			name, policy, raw               string
			force, disabled, onlyPaid, busy bool
			want                            int64
		}{
			{name: "prefer even over paid sticky", policy: "prefer_free", raw: "fast", want: 2},
			{name: "only free even over paid sticky", policy: "free_only", raw: "priority", want: 2},
			{name: "preserve", policy: "preserve", raw: "priority", want: 1},
			{name: "old snapshot default", raw: "fast", want: 1},
			{name: "prefer falls back after exclusion", policy: "prefer_free", raw: "priority", onlyPaid: true, want: 1},
			{name: "strict never reintroduces paid", policy: "free_only", raw: "fast", onlyPaid: true},
			{name: "prefer busy free spills over", policy: "prefer_free", raw: "fast", busy: true, want: 1},
			{name: "strict busy free waits", policy: "free_only", raw: "priority", busy: true, want: 2},
			{name: "normal", policy: "free_only", want: 1},
			{name: "explicit standard", policy: "prefer_free", raw: "default", want: 1},
			{name: "ordinary forced to Fast", policy: "free_only", force: true, want: 2},
			{name: "ultrafast unaffected", policy: "free_only", raw: "ultrafast", want: 1},
			{name: "flex unaffected", policy: "prefer_free", raw: "flex", want: 1},
			{name: "waiver disabled", policy: "free_only", raw: "priority", disabled: true, want: 1},
		} {
			t.Run("advanced="+advanced+"/"+tc.name, func(t *testing.T) {
				ctx, g := fastRoutingContext(tc.policy, tc.raw)
				g.ForceOpenAIFast, g.FreeOpenAIFast = tc.force, !tc.disabled
				paid, free := fastRoutingAccount(1, false), fastRoutingAccount(2, true)
				cache := &stubGatewayCache{sessionBindings: map[string]int64{"openai:sticky": paid.ID}}
				svc := &OpenAIGatewayService{
					cfg: &config.Config{}, cache: cache,
					accountRepo:        stubOpenAIAccountRepo{accounts: []Account{paid, free}},
					concurrencyService: NewConcurrencyService(stubConcurrencyCache{acquireResults: map[int64]bool{2: !tc.busy}}),
					rateLimitService:   newOpenAIAdvancedSchedulerRateLimitService(advanced, "false", "false"),
				}
				var excluded map[int64]struct{}
				if tc.onlyPaid {
					excluded = map[int64]struct{}{2: {}}
				}
				sel, _, err := svc.SelectAccountWithScheduler(ctx, &g.ID, "", "sticky", "gpt-5.5", excluded, OpenAIUpstreamTransportAny, false)
				if tc.want == 0 {
					require.ErrorIs(t, err, ErrNoAvailableAccounts)
					require.Nil(t, sel)
					require.Equal(t, paid.ID, cache.sessionBindings["openai:sticky"])
					return
				}
				require.NoError(t, err)
				require.NotNil(t, sel)
				if sel.ReleaseFunc != nil {
					defer sel.ReleaseFunc()
				}
				require.Equal(t, tc.want, sel.Account.ID)
				if tc.busy && tc.want == 2 {
					require.NotNil(t, sel.WaitPlan)
				} else {
					require.True(t, sel.Acquired)
				}
				require.Empty(t, cache.deletedSessions)
			})
		}
	}
}

func TestFreeFastRoutingOutbound(t *testing.T) {
	for _, tc := range []struct {
		name, policy, raw, want        string
		free, force, disabled, blocked bool
	}{
		{name: "legacy paid", raw: "fast", want: "priority"},
		{name: "preserve paid", policy: "preserve", raw: "priority", want: "priority"},
		{name: "prefer paid", policy: "prefer_free", raw: "fast"},
		{name: "prefer free", policy: "prefer_free", raw: "fast", free: true, want: "priority"},
		{name: "only paid", policy: "free_only", raw: "priority", blocked: true},
		{name: "only free", policy: "free_only", raw: "priority", free: true, want: "priority"},
		{name: "inactive", policy: "free_only", raw: "fast", disabled: true, want: "priority"},
		{name: "forced paid", policy: "prefer_free", force: true},
		{name: "forced free", policy: "free_only", force: true, free: true, want: "priority"},
		{name: "forced overrides flex", policy: "prefer_free", force: true, raw: "flex"},
		{name: "ordinary", policy: "free_only"},
		{name: "ultrafast", policy: "free_only", raw: "ultrafast", want: "ultrafast"},
		{name: "flex", policy: "prefer_free", raw: "flex", want: "flex"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, g := fastRoutingContext(tc.policy, tc.raw)
			g.ForceOpenAIFast, g.FreeOpenAIFast = tc.force, !tc.disabled
			acc := fastRoutingAccount(1, tc.free)
			body := []byte(`{"model":"gpt-5.5","input":"hello","stream":false}`)
			if tc.raw != "" {
				body = []byte(`{"model":"gpt-5.5","input":"hello","stream":false,"service_tier":"` + tc.raw + `"}`)
			}
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"resp_fast","object":"response","status":"completed","model":"gpt-5.5","output":[],"usage":{"input_tokens":1,"output_tokens":1}}`))}}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			result, err := svc.Forward(ctx, c, &acc, body)
			if tc.blocked {
				require.ErrorAs(t, err, new(*OpenAIFastBlockedError))
				require.Nil(t, upstream.lastBody)
			} else {
				require.NoError(t, err)
				require.NotEmpty(t, upstream.lastBody)
				tier := gjson.GetBytes(upstream.lastBody, "service_tier")
				require.Equal(t, tc.want != "", tier.Exists())
				require.Equal(t, tc.want, tier.String())
				require.Equal(t, tc.want, optionalStringValue(result.ServiceTier))
			}
			// A later WS turn can have a different tier than the initial frame.
			frame := bytes.Replace(body, []byte("{"), []byte(`{"type":"response.create",`), 1)
			out, blocked, err := svc.applyOpenAIFastPolicyToWSResponseCreate(WithOpenAIRequestedServiceTier(ctx, ""), &acc, "gpt-5.5", frame)
			require.NoError(t, err)
			require.Equal(t, tc.blocked, blocked != nil)
			if !tc.blocked {
				require.Equal(t, tc.want, gjson.GetBytes(out, "service_tier").String())
				require.Equal(t, "hello", gjson.GetBytes(out, "input").String())
			}
		})
	}
}

func TestFreeFastRoutingGlobalPolicy(t *testing.T) {
	defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
	for _, tc := range []struct {
		name, tier, ruleTier, action, want string
		noAccount, blocked                 bool
	}{
		{name: "filter wins", tier: "fast", ruleTier: "priority", action: BetaPolicyActionFilter},
		{name: "block wins", tier: "fast", ruleTier: "priority", action: BetaPolicyActionBlock, blocked: true},
		{name: "global force on missing", ruleTier: "missing", action: OpenAIFastPolicyActionForcePriority, noAccount: true},
		{name: "global force on flex", tier: "flex", ruleTier: "flex", action: OpenAIFastPolicyActionForcePriority, noAccount: true},
		{name: "other tiers untouched", tier: "flex", ruleTier: "priority", action: BetaPolicyActionBlock, want: "flex"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, g := fastRoutingContext("free_only", tc.tier)
			svc := newOpenAIGatewayServiceWithSettings(t, &OpenAIFastPolicySettings{Rules: []OpenAIFastPolicyRule{{ServiceTier: tc.ruleTier, Scope: BetaPolicyScopeAll, Action: tc.action, ErrorMessage: "global denial"}}})
			paid := fastRoutingAccount(1, false)
			svc.accountRepo = stubOpenAIAccountRepo{accounts: []Account{paid}}
			svc.cfg = &config.Config{}
			svc.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService("true")
			svc.concurrencyService = NewConcurrencyService(stubConcurrencyCache{})
			ctx, _ = svc.WithOpenAIRequestPricingContext(ctx, &g.ID)
			sel, _, err := svc.SelectAccountWithScheduler(ctx, &g.ID, "", "", "gpt-5.5", nil, OpenAIUpstreamTransportAny, false)
			if tc.noAccount {
				require.ErrorIs(t, err, ErrNoAvailableAccounts)
				require.Nil(t, sel)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, sel)
			if sel.ReleaseFunc != nil {
				defer sel.ReleaseFunc()
			}
			tier, blocked := svc.outboundOpenAIServiceTier(ctx, &paid, "gpt-5.5", tc.tier)
			require.Equal(t, tc.want, tier)
			if tc.blocked {
				require.Equal(t, "global denial", blocked.Message)
			} else {
				require.Nil(t, blocked)
			}
		})
	}
}

func TestFreeFastRoutingPreviousResponseOwner(t *testing.T) {
	ctx, g := fastRoutingContext("prefer_free", "fast")
	owner := profitControlWSAccount(1, 0.3, time.Now())
	owner.GroupIDs = []int64{g.ID}
	svc := &OpenAIGatewayService{cfg: newOpenAIWSV2TestConfig(), accountRepo: stubOpenAIAccountRepo{accounts: []Account{owner, fastRoutingAccount(2, true)}},
		concurrencyService: NewConcurrencyService(stubConcurrencyCache{}), openaiWSStateStore: NewOpenAIWSStateStore(&stubGatewayCache{})}
	store := svc.openaiWSStateStore
	require.NoError(t, store.BindResponseAccount(ctx, g.ID, "resp_owner", owner.ID, time.Hour))
	sel, decision, err := svc.SelectAccountWithScheduler(ctx, &g.ID, "resp_owner", "", "gpt-5.5", nil, OpenAIUpstreamTransportAny, false)
	require.NoError(t, err)
	require.True(t, decision.StickyPreviousHit)
	require.Equal(t, owner.ID, sel.Account.ID)
	if sel.ReleaseFunc != nil {
		sel.ReleaseFunc()
	}
	tier, blocked := svc.outboundOpenAIServiceTier(ctx, sel.Account, "gpt-5.5", "priority")
	require.Empty(t, tier)
	require.Nil(t, blocked)
	g.OpenAIFastRoutingPolicy = "free_only"
	sel, err = svc.SelectAccountByPreviousResponseID(ctx, &g.ID, "resp_owner", "gpt-5.5", nil, false)
	require.ErrorIs(t, err, ErrOpenAIFastOwnerBound)
	require.Nil(t, sel)
	sel, _, err = svc.SelectAccountWithScheduler(ctx, &g.ID, "resp_owner", "", "gpt-5.5", nil, OpenAIUpstreamTransportAny, false)
	require.ErrorIs(t, err, ErrOpenAIFastOwnerBound)
	require.Nil(t, sel)
	bound, err := store.GetResponseAccount(ctx, g.ID, "resp_owner")
	require.NoError(t, err)
	require.Equal(t, owner.ID, bound)
}

func TestFreeFastRoutingStrictTiers(t *testing.T) {
	defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
	for _, policy := range []string{"prefer_free", "free_only"} {
		t.Run(policy, func(t *testing.T) {
			g, repo := strictFixture()
			g.FreeOpenAIFast, g.OpenAIFastRoutingPolicy = true, policy
			repo.accounts[2].Extra = map[string]any{OpenAIFreeFastCostEnabledKey: true}
			ctx := WithOpenAIRequestedServiceTier(strictContext(g), "priority")
			svc := &OpenAIGatewayService{cfg: &config.Config{}, accountRepo: repo,
				rateLimitService:   newOpenAIAdvancedSchedulerRateLimitService("true"),
				concurrencyService: NewConcurrencyService(stubConcurrencyCache{})}
			sel, _, err := svc.SelectAccountWithScheduler(ctx, &g.ID, "", "", "gpt-5.1", nil, OpenAIUpstreamTransportAny, false)
			require.NoError(t, err)
			require.NotNil(t, sel)
			if sel.ReleaseFunc != nil {
				defer sel.ReleaseFunc()
			}
			if policy == "prefer_free" {
				// No free credential within the active tier. Keep the administrator's
				// strict priority order and downgrade before forwarding.
				require.Contains(t, []int64{1, 2}, sel.Account.ID)
			} else {
				require.Equal(t, int64(3), sel.Account.ID)
			}
			require.NoError(t, svc.ValidateStrictFailoverBoundAccount(ctx, &g.ID, sel.Account, "gpt-5.1", "", OpenAIUpstreamTransportAny))
		})
	}
}

func TestFreeFastRoutingRespectsBillingGroupOnFallback(t *testing.T) {
	key, groups := unavailableFallbackFixture()
	key.Group.FreeOpenAIFast = true
	key.Group.OpenAIFastRoutingPolicy = OpenAIFastRoutingFreeOnly
	key.FallbackGroup.FreeOpenAIFast = true
	key.FallbackGroup.OpenAIFastRoutingPolicy = OpenAIFastRoutingPreferFree
	paid := fastRoutingAccount(1, false)
	svc := &OpenAIGatewayService{}
	ctx := WithAPIKeyGroupFallbackRouting(context.WithValue(context.Background(), ctxkey.Group, cloneUsageGroup(key.Group)), key)
	ctx = WithOpenAIRequestedServiceTier(ctx, "priority")
	attempts := []int64{}
	sel, err := selectWithGroupFallback(ctx, key.GroupID, "gpt-5.1", groups.GetByIDLite, func(attempt context.Context, id *int64) (*AccountSelectionResult, error) {
		attempts = append(attempts, *id)
		sel, _, err := svc.selectWithFreeFastRouting(attempt, "gpt-5.1", false, func(pass context.Context) (*AccountSelectionResult, OpenAIAccountScheduleDecision, error) {
			if openAIFastSelectionVeto(pass, &paid) {
				return nil, OpenAIAccountScheduleDecision{}, ErrNoAvailableAccounts
			}
			return &AccountSelectionResult{Account: &paid, Acquired: true}, OpenAIAccountScheduleDecision{}, nil
		})
		return sel, err
	}, markGroupFallbackSelection)
	require.NoError(t, err)
	require.Equal(t, []int64{801, 802, 803}, attempts)
	require.True(t, sel.UsedAPIKeyFallback)
	tier, blocked := svc.outboundOpenAIServiceTier(ctx, sel.Account, "gpt-5.1", "fast")
	require.Nil(t, blocked)
	require.Empty(t, tier)
}

func TestFreeFastRoutingShadowUsesParentCost(t *testing.T) {
	ctx, _ := fastRoutingContext("free_only", "priority")
	for _, free := range []bool{false, true} {
		parent, shadow := fastRoutingAccount(1, free), fastRoutingAccount(2, !free)
		parent.Type, shadow.Type = AccountTypeOAuth, AccountTypeOAuth
		shadow.ParentAccountID = &parent.ID
		svc := &OpenAIGatewayService{accountRepo: stubOpenAIAccountRepo{accounts: []Account{parent, shadow}}}
		require.Equal(t, !free, openAIFastSelectionVeto(svc.withHardFastRouting(ctx, "gpt-5.5", false), &shadow))
		tier, blocked := svc.outboundOpenAIServiceTier(ctx, &shadow, "gpt-5.5", "priority")
		require.Equal(t, !free, blocked != nil)
		require.Equal(t, free, tier == "priority")
	}
}

func TestFreeFastRoutingPrefersReadyAccountOverBusyFreeSticky(t *testing.T) {
	defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
	for _, advanced := range []string{"false", "true"} {
		for _, paidReady := range []bool{true, false} {
			ctx, g := fastRoutingContext("prefer_free", "fast")
			paid, free := fastRoutingAccount(1, false), fastRoutingAccount(2, true)
			cache := &stubGatewayCache{sessionBindings: map[string]int64{"openai:sticky": free.ID}}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, cache: cache,
				rateLimitService:   newOpenAIAdvancedSchedulerRateLimitService(advanced, "false", "false"),
				accountRepo:        stubOpenAIAccountRepo{accounts: []Account{paid, free}},
				concurrencyService: NewConcurrencyService(stubConcurrencyCache{acquireResults: map[int64]bool{1: paidReady, 2: false}})}
			sel, _, err := svc.SelectAccountWithScheduler(ctx, &g.ID, "", "sticky", "gpt-5.5", nil, OpenAIUpstreamTransportAny, false)
			require.NoError(t, err)
			require.NotNil(t, sel)
			if sel.ReleaseFunc != nil {
				sel.ReleaseFunc()
			}
			if paidReady {
				require.True(t, sel.Acquired)
				require.Equal(t, paid.ID, sel.Account.ID)
			} else {
				require.NotNil(t, sel.WaitPlan)
				require.Equal(t, free.ID, sel.Account.ID)
			}
		}
	}
}

func TestFreeFastRoutingWSRetryRestoresClientTier(t *testing.T) {
	ctx, _ := fastRoutingContext("prefer_free", "")
	svc := &OpenAIGatewayService{}
	paid, free := fastRoutingAccount(1, false), fastRoutingAccount(2, true)
	client := []byte(`{"type":"response.create","service_tier":"fast","previous_response_id":"resp_123"}`)
	paidFrame, blocked, err := svc.applyOpenAIFastPolicyToWSResponseCreate(ctx, &paid, "gpt-5.5", client)
	require.NoError(t, err)
	require.Nil(t, blocked)
	require.False(t, gjson.GetBytes(paidFrame, "service_tier").Exists())
	retry, err := restoreOpenAIWSRetryServiceTier([]byte(`{"type":"response.create","input":["history"]}`), client)
	require.NoError(t, err)
	freeFrame, blocked, err := svc.applyOpenAIFastPolicyToWSResponseCreate(ctx, &free, "gpt-5.5", retry)
	require.NoError(t, err)
	require.Nil(t, blocked)
	require.JSONEq(t, `{"type":"response.create","input":["history"],"service_tier":"priority"}`, string(freeFrame))
	plain, err := restoreOpenAIWSRetryServiceTier(freeFrame, []byte(`{"type":"response.create"}`))
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"response.create","input":["history"]}`, string(plain))
}
