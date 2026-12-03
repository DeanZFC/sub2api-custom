package service

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// ScheduledTestUsage describes one admitted outbound request. The reservation
// ID is stable across persistence retries, including failed connections.
type ScheduledTestUsage struct {
	// Source is group_probe for the group's active health check; empty retains
	// the scheduled channel-quality identity.
	Source                   string
	ReservationID            int64
	AccountID                int64
	Platform                 string
	GroupIDs                 []int64
	Model                    string
	RequestedReasoningEffort string
	ReasoningEffort          string
	Stream                   bool
	Tokens                   UsageTokens
	Cost                     CostBreakdown
	AccountStatsCost         *float64
	AccountRateMultiplier    float64
	Attempt                  ScheduledTestRequestAttempt
}

type scheduledTestPlanContextKey struct{}
type accountTestBillingEffortKey struct{}

// Use the effort on the outbound payload: Responses probes send "max" for the
// plan's "ultra" setting, and some provider protocols omit reasoning entirely.
func withAccountTestBillingEffort(ctx context.Context, body []byte, model string) context.Context {
	if ctx.Value(accountTestUsageKey{}) == nil {
		return ctx
	}
	effort := optionalStringValue(extractOpenAIReasoningEffortFromBody(body, model))
	return context.WithValue(ctx, accountTestBillingEffortKey{}, effort)
}

func scheduledTestUsageGroups(plan *ScheduledTestPlan, account *Account) []int64 {
	selected := plan.GroupIDs
	if len(selected) == 0 && plan.GroupID != nil {
		selected = []int64{*plan.GroupID}
	}
	groups := make([]int64, 0, len(account.GroupIDs))
	for _, id := range account.GroupIDs {
		if id > 0 && (len(selected) == 0 || slices.Contains(selected, id)) {
			groups = append(groups, id)
		}
	}
	slices.Sort(groups)
	return slices.Compact(groups)
}

func (s *AccountTestService) recordScheduledTestUsage(ctx context.Context, account *Account, attempts []ScheduledTestRequestAttempt, model, effort string) {
	plan, _ := ctx.Value(scheduledTestPlanContextKey{}).(*ScheduledTestPlan)
	// Intelligence checks keep their usage in the test result and probe budget.
	if s.qualityOperations == nil || account == nil || plan == nil || plan.Protection.Intelligence != nil {
		return
	}
	groups := scheduledTestUsageGroups(plan, account)
	for _, a := range attempts {
		requested := strings.TrimSpace(model)
		if requested == "" {
			requested = a.UpstreamModel
		}
		if requested == "" {
			requested = account.providerDefaultTestModel()
		}
		if requested == "" {
			requested = "unknown"
		}
		tokens, finalUsage := a.usageLogTokens()
		u := ScheduledTestUsage{Tokens: tokens, ReservationID: a.reservationID, AccountID: account.ID, Platform: account.Platform, GroupIDs: groups,
			Model: requested, RequestedReasoningEffort: effort, ReasoningEffort: a.billingEffort, Stream: a.qualityStream, Attempt: a, AccountRateMultiplier: account.BillingRateMultiplier()}
		if s.qualityPricing != nil {
			pricingCtx, cancel := scheduledTestPersistenceContext()
			u.price(pricingCtx, s.qualityPricing, account, finalUsage)
			cancel()
		}
		// A cancelled request still needs its terminal record. Repeating a write
		// after a lost commit acknowledgement uses the same reservation.
		var err error
		for range 2 {
			persist, cancel := scheduledTestPersistenceContext()
			err = s.qualityOperations.RecordScheduledTestUsage(persist, u)
			cancel()
			if err == nil || errors.Is(err, context.Canceled) {
				break
			}
		}
		if err != nil {
			logger.LegacyPrintf("service.scheduled_test_runner", "record quality usage account=%d reservation=%d: %v", account.ID, a.reservationID, err)
		}
	}
}

// Keep the billing inputs identical to the usage-log counters. The raw,
// nullable provider counts remain available in quality_usage.
func (a ScheduledTestRequestAttempt) usageLogTokens() (UsageTokens, bool) {
	final := a.qualityUsageFinal
	counter := func(n *int64) int {
		if n == nil {
			return 0
		}
		if *n < 0 || *n > math.MaxInt32 {
			final = false
			return 0
		}
		return int(*n)
	}
	input := a.InputTokens
	if !a.qualityCacheExclusive && input != nil && a.CacheReadTokens != nil {
		uncached := *input - *a.CacheReadTokens
		if uncached < 0 {
			uncached = 0
			final = false
		}
		input = &uncached
	}
	tokens := UsageTokens{InputTokens: counter(input), OutputTokens: counter(a.OutputTokens),
		CacheCreationTokens: counter(a.CacheCreationTokens), CacheReadTokens: counter(a.CacheReadTokens)}
	return tokens, final
}

func (u *ScheduledTestUsage) price(ctx context.Context, resolver *ModelPricingResolver, account *Account, finalUsage bool) {
	a := u.Attempt
	complete := a.HTTPStatus >= 200 && a.HTTPStatus < 300 && a.FailureKind == "" && (!a.qualityStream || a.qualityTerminal)
	if !finalUsage && !complete {
		return
	}
	var groupID *int64
	var group *Group
	if len(u.GroupIDs) > 0 {
		// A shared probe has one usage row. Use the same group as its group_id.
		groupID = &u.GroupIDs[0]
		for _, g := range account.Groups {
			if g != nil && g.ID == *groupID {
				group = g
				break
			}
		}
	}
	upstream := strings.TrimSpace(a.UpstreamModel)
	if upstream == "" {
		upstream = u.Model
	}
	longContextGate := openAILongContextBillingGate(account)
	exempt := openAISubscriptionLongContextExempt(account, &OpenAIForwardResult{Model: upstream})
	tokens := u.Tokens
	if !finalUsage {
		// A completed request may have a per-request price even if its provider
		// omitted final usage. Never price token rules from provisional counters.
		tokens = UsageTokens{}
	}
	for _, model := range usageBillingModelCandidates(upstream, u.Model) {
		resolved := resolver.Resolve(ctx, PricingInput{Model: model, GroupID: groupID, Group: group})
		if resolved.Mode == BillingModeToken && !finalUsage {
			break
		}
		cost, err := resolver.billingService.CalculateCostUnified(CostInput{
			Ctx: ctx, Model: model, GroupID: groupID, Group: group, Tokens: tokens, RequestCount: 1,
			RateMultiplier: 1, PricingAt: a.StartedAt, ReasoningEffort: a.billingEffort,
			Resolver: resolver, Resolved: resolved, LongContextBillingEnabled: longContextGate,
			DisableModelLongContextPricing: exempt,
		})
		if err == nil {
			u.Cost = *cost
			u.Cost.ActualCost = 0 // System probes never debit a customer.
			break
		}
		if !errors.Is(err, ErrModelPricingUnavailable) {
			logger.LegacyPrintf("service.scheduled_test_runner", "price quality usage account=%d reservation=%d: %v", account.ID, u.ReservationID, err)
			break
		}
	}
	if groupID != nil {
		u.AccountStatsCost = resolveAccountStatsCost(ctx, resolver.channelService, resolver.billingService,
			account.ID, *groupID, upstream, tokens, 1, u.Cost.TotalCost, "", a.StartedAt,
			accountStatsLongContextPricingEnabled(longContextGate) && !exempt, 1, a.billingEffort)
	}
}
