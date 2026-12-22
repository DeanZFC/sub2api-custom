package service

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"time"
)

// One meter belongs to a single in-process chat request. Each forwarded account
// and each additional HTTP retry must reserve before contacting its upstream.
type GroupProbeMeter struct {
	Result           GroupProbeResult
	CompletedForward bool
	budget           QualityOperationsRepository
	pricing          *BillingService
	channels         *ChannelService
	groupID          int64
	model            string
	reservation      *QualityProbeReservation
	usage            *groupProbeUsage
	usages           []*groupProbeUsage
	sent             bool
	account          *Account
	billingAccount   *Account
	started          time.Time
	runCtx           context.Context
}

type groupProbeUsage struct {
	ScheduledTestUsage
	sent, recorded bool
}

func NewGroupProbeMeter(budget QualityOperationsRepository, pricing *BillingService, channels *ChannelService, groupID int64, model string) *GroupProbeMeter {
	return &GroupProbeMeter{budget: budget, pricing: pricing, channels: channels, groupID: groupID, model: model, started: time.Now()}
}

const GroupProbeOutputTokens = 128

type groupProbeMeterKey struct{}

func (p *GroupProbeMeter) Begin(ctx context.Context, a *Account, bodyBytes int) (context.Context, bool) {
	p.account = a
	p.billingAccount = a
	p.runCtx = ctx
	p.CompletedForward = false
	if !p.reserve(ctx, int64(bodyBytes)+GroupProbeOutputTokens) {
		return ctx, false
	}
	if p.Result.AccountID != 0 && p.Result.AccountID != a.ID {
		p.Result.Switched = true
	}
	p.Result.AccountID = a.ID
	p.sent = false
	return context.WithValue(ctx, groupProbeMeterKey{}, p), true
}

func (p *GroupProbeMeter) reserve(ctx context.Context, tokens int64) bool {
	if p.Result.Deferred != nil {
		return false
	}
	r, err := p.budget.ReserveQualityProbe(ctx, p.account.ID, tokens, true, "group_probe")
	if err != nil {
		var d *QualityDeferredError
		if errors.As(err, &d) {
			d = &QualityDeferredError{Reason: "budget_exhausted", Until: d.Until}
		} else {
			slog.Warn("group probe budget admission", "error", err)
			d = &QualityDeferredError{Reason: "budget_unavailable", Until: time.Now().Add(time.Minute)}
		}
		p.Result.Deferred = d
		return false
	}
	p.reservation = r
	p.usage = &groupProbeUsage{ScheduledTestUsage: ScheduledTestUsage{
		Source: "group_probe", ReservationID: r.ID, AccountID: p.account.ID,
		Platform: p.account.Platform, GroupIDs: []int64{p.groupID}, Model: p.model, Stream: true,
		ChannelTagID:          p.account.ChannelTagID,
		AccountRateMultiplier: p.account.BillingRateMultiplier(),
		Attempt:               ScheduledTestRequestAttempt{StartedAt: time.Now()},
	}}
	p.usages = append(p.usages, p.usage)
	return true
}

// PrepareGroupProbeTransport runs once per physical HTTP attempt. The first send
// uses Begin's reservation, which also covers adapters with a custom transport.
// A probe retains its owner deadline even when a customer adapter detaches for billing.
func PrepareGroupProbeTransport(req *http.Request, cancel context.CancelFunc) (context.CancelFunc, error) {
	p, _ := req.Context().Value(groupProbeMeterKey{}).(*GroupProbeMeter)
	if p == nil {
		return cancel, nil
	}
	if p.sent {
		p.settle(nil, "unknown")
		estimate := req.ContentLength
		if estimate < 0 {
			estimate = 0
		}
		if !p.reserve(p.runCtx, estimate+GroupProbeOutputTokens) {
			return cancel, p.Result.Deferred
		}
	}
	p.sent = true
	p.usage.sent = true
	stop := context.AfterFunc(p.runCtx, cancel)
	return func() { stop(); cancel() }, nil
}

// ObserveGroupProbeTransport retains only status metadata, including attempts
// retried inside a provider adapter before it returns a ForwardResult.
func ObserveGroupProbeTransport(ctx context.Context, resp *http.Response, err error) {
	p, _ := ctx.Value(groupProbeMeterKey{}).(*GroupProbeMeter)
	if p == nil || p.usage == nil {
		return
	}
	if resp != nil {
		p.usage.Attempt.HTTPStatus = resp.StatusCode
	}
	p.observeError(err)
}

func (p *GroupProbeMeter) observeError(err error) {
	if p.usage == nil || err == nil {
		return
	}
	a := &p.usage.Attempt
	var failover *UpstreamFailoverError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		a.FailureKind = "timeout"
	case errors.Is(err, context.Canceled):
		a.FailureKind = "canceled"
	case errors.As(err, &failover):
		if failover.ObservedUpstreamStatus > 0 {
			p.usage.sent = true
		}
		if a.HTTPStatus == 0 {
			a.HTTPStatus = failover.ObservedUpstreamStatus
			if a.HTTPStatus == 0 {
				a.HTTPStatus = failover.StatusCode
			}
		}
		a.FailureKind = "upstream"
	default:
		a.FailureKind = "network"
	}
}

func (p *GroupProbeMeter) settle(tokens *int64, kind string) {
	if p.reservation == nil {
		return
	}
	if tokens == nil {
		p.Result.PartialUsage = true
	}
	if p.usage != nil {
		elapsed := float64(time.Since(p.usage.Attempt.StartedAt)) / float64(time.Millisecond)
		p.usage.Attempt.DurationMS = &elapsed
		if kind != "healthy" && p.usage.Attempt.FailureKind == "" {
			p.usage.Attempt.FailureKind = kind
		}
	}
	ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
	defer done()
	if err := p.budget.SettleQualityProbe(ctx, p.reservation, QualityProbeOutcome{At: time.Now(), Kind: kind, Tokens: tokens}); err != nil {
		slog.Warn("group probe budget settlement", "error", err)
	}
	p.reservation = nil
}

func (p *GroupProbeMeter) ObserveOpenAI(ctx context.Context, r *OpenAIForwardResult, err error) {
	if p.reservation == nil {
		return
	}
	p.observeError(err)
	if r == nil {
		p.settle(nil, "unknown")
		return
	}
	if key, ok := APIKeyForUsageContext(ctx); ok && groupCacheControlEnabled(key.Group) && p.account.IsOpenAI() && cacheControlModelAllowed(p.model) {
		r.controlCacheReads(key, resolveUsageBillingRequestID(ctx, r.RequestID))
	}
	tier := optionalStringValue(r.ServiceTier)
	if p.billingAccount.waivesOpenAIServiceTierCost(tier) {
		tier = ""
	}
	p.observeUsage(r.Usage.billingUsageTokens(), r.Usage.InputTokens, r.Usage.CacheReadKnown, r.FirstTokenMs, r.Duration, err)
	p.observe(ctx, r.Usage.billingUsageTokens(), r.UpstreamModel, r.Model, tier, r.ReasoningEffort, 1, err)
}

func (p *GroupProbeMeter) Observe(ctx context.Context, r *ForwardResult, err error) {
	if p.reservation == nil {
		return
	}
	p.observeError(err)
	if r == nil {
		p.settle(nil, "unknown")
		return
	}
	p.observeUsage(r.Usage.billingUsageTokens(), r.Usage.InputTokens, r.Usage.CacheUsageReported, r.FirstTokenMs, r.Duration, err)
	p.observe(ctx, r.Usage.billingUsageTokens(), r.UpstreamModel, r.Model, r.UpstreamResponseServiceTier, r.ReasoningEffort, r.upstreamPriceFactor(), err)
}

func (p *GroupProbeMeter) observeUsage(tokens UsageTokens, input int, cacheKnown bool, first *int, duration time.Duration, err error) {
	if p.usage == nil || p.reservation == nil {
		return
	}
	u := p.usage
	u.sent = true // Custom transports can bypass PrepareGroupProbeTransport.
	u.Tokens = tokens
	if u.Attempt.HTTPStatus == 0 {
		u.Attempt.HTTPStatus = http.StatusOK
	}
	if err == nil {
		u.Attempt.FailureKind = ""
	}
	if first != nil {
		// Some adapters retain the original forward start across HTTP retries.
		// Bring TTFT back to this physical attempt's duration and start time.
		offset := math.Max(float64(duration-time.Since(u.Attempt.StartedAt))/float64(time.Millisecond), 0)
		value := math.Max(float64(*first)-offset, 0)
		u.Attempt.FirstTokenMS = &value
	}
	// A typed adapter's all-zero usage can also mean it received no telemetry.
	// Keep missing counters nullable, especially cache samples.
	if tokens.InputTokens+tokens.OutputTokens+tokens.CacheReadTokens+tokens.CacheCreationTokens > 0 || cacheKnown {
		u.Attempt.InputTokens = new(int64(input))
		u.Attempt.OutputTokens = new(int64(tokens.OutputTokens))
	}
	if cacheKnown {
		u.Attempt.CacheReadTokens = new(int64(tokens.CacheReadTokens))
	}
	if cacheKnown || tokens.CacheCreationTokens > 0 {
		u.Attempt.CacheCreationTokens = new(int64(tokens.CacheCreationTokens))
	}
}

func (p *GroupProbeMeter) observe(ctx context.Context, t UsageTokens, upstream, model, tier string, reasoning *string, factor float64, err error) {
	p.CompletedForward = err == nil
	if upstream == "" {
		upstream = model
	}
	if upstream == "" {
		upstream = p.model
	}
	effort := optionalStringValue(reasoning)
	u := p.usage
	u.Attempt.UpstreamModel = upstream
	u.ReasoningEffort = effort
	tokens := int64(t.InputTokens) + int64(t.OutputTokens) + int64(t.CacheReadTokens) + int64(t.CacheCreationTokens)
	if tokens <= 0 {
		kind := "healthy"
		if err != nil {
			kind = "failed"
		}
		p.settle(nil, kind)
		return
	}
	kind := "healthy"
	if err != nil {
		kind = "failed"
	}
	p.settle(&tokens, kind)
	if p.Result.Tokens == nil {
		p.Result.Tokens = new(int64)
	}
	*p.Result.Tokens += tokens
	long := accountStatsLongContextPricingEnabled(openAILongContextBillingGate(p.billingAccount))
	var base *float64
	if p.pricing != nil {
		resolver := NewModelPricingResolver(nil, p.pricing)
		resolved := resolver.Resolve(ctx, PricingInput{Model: upstream})
		resolved.longContextPricingEnabled = long
		cost, priceErr := p.pricing.CalculateCostUnified(CostInput{
			Ctx: ctx, Model: upstream, Tokens: t, RateMultiplier: 1,
			ServiceTier: normalizeBillingServiceTier(tier), ReasoningEffort: effort,
			PricingAt: u.Attempt.StartedAt, Resolver: resolver, Resolved: resolved,
		})
		if priceErr == nil && cost != nil {
			applyCostBreakdownMultiplier(cost, factor)
			u.Cost = *cost
			u.Cost.ActualCost = 0
			base = &u.Cost.TotalCost
		}
	}
	var total float64
	if base != nil {
		total = *base
	}
	cost := resolveAccountStatsCost(ctx, p.channels, p.pricing, p.account.ID, p.groupID, upstream, t, 1, total, tier, u.Attempt.StartedAt, long, factor, effort)
	if cost == nil && base != nil {
		cost = &total
	}
	if cost != nil {
		u.AccountStatsCost = cost
		if p.Result.EstimatedCost == nil {
			p.Result.EstimatedCost = new(float64)
		}
		*p.Result.EstimatedCost += *cost * p.account.BillingRateMultiplier()
	} else {
		p.Result.PartialUsage = true
	}
}

// RecordUsage runs after the executor validates the complete response stream.
// Persist each admitted, sent attempt under its own reservation so failovers
// retain the correct account and retrying a database write cannot double count.
func (p *GroupProbeMeter) RecordUsage(result GroupProbeResult, status int) {
	p.settle(nil, "unknown") // Also finish an attempt interrupted before Observe.
	if u := p.usage; u != nil && u.sent && result.Deferred == nil {
		if u.Attempt.HTTPStatus == 0 {
			u.Attempt.HTTPStatus = status
		}
		if u.Attempt.FirstTokenMS == nil && result.FirstTokenMS != nil {
			offset := math.Max(float64(u.Attempt.StartedAt.Sub(p.started))/float64(time.Millisecond), 0)
			u.Attempt.FirstTokenMS = new(math.Max(float64(*result.FirstTokenMS)-offset, 0))
		}
		if !result.Success && u.Attempt.FailureKind == "" {
			u.Attempt.FailureKind = result.Detail
			if u.Attempt.FailureKind == "" {
				u.Attempt.FailureKind = "unknown"
			}
		}
	}
	// One shared budget keeps persistence inside the worker's lease even when
	// the upstream used most of its deadline and several retries need recording.
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for _, u := range p.usages {
		if !u.sent || u.recorded {
			continue
		}
		var err error
		for range 2 {
			err = p.budget.RecordScheduledTestUsage(ctx, u.ScheduledTestUsage)
			if err == nil {
				u.recorded = true
				break
			}
			if ctx.Err() != nil {
				break
			}
		}
		if err != nil {
			slog.Warn("group probe usage persistence", "account_id", u.AccountID, "reservation_id", u.ReservationID, "error", err)
		}
		if ctx.Err() != nil {
			break
		}
	}
}
