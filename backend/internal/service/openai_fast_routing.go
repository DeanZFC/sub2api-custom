package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

// ErrOpenAIFastOwnerBound prevents an incremental request being replayed
// against a different upstream project when the owner cannot serve free Fast.
var ErrOpenAIFastOwnerBound = errors.New("the continuation owner cannot serve free Fast")

type openAIRequestedTierKey struct{}

// WithOpenAIRequestedServiceTier records the client tier before account selection.
// The group override and model/account-specific policy are resolved per candidate.
func WithOpenAIRequestedServiceTier(ctx context.Context, rawTier string) context.Context {
	return context.WithValue(ctx, openAIRequestedTierKey{}, rawTier)
}

func openAIFastGroup(ctx context.Context) *Group {
	if ctx == nil {
		return nil
	}
	// Group fallback changes the pool, while the original group still controls
	// outbound tiers and billing. API key fallback switches both together.
	group := accountFallbackBillingGroup(ctx)
	if group == nil {
		group, _ = ctx.Value(ctxkey.Group).(*Group)
	}
	if !IsGroupContextValid(group) || !groupSupportsOpenAIFast(group.Platform) {
		return nil
	}
	return group
}

func openAIFastRoutingPolicy(ctx context.Context) string {
	return openAIFastGroup(ctx).EffectiveOpenAIFastRoutingPolicy()
}

// effectiveOpenAIServiceTier is shared by selection and forwarding. Only the
// resulting priority tier is subject to free Fast routing. Global filters and
// blocks must take precedence, including when a group forces a tier.
func (s *OpenAIGatewayService) effectiveOpenAIServiceTier(ctx context.Context, account *Account, model, raw string) (string, *OpenAIFastBlockedError) {
	if forced := openAIGroupForcedServiceTier(ctx, account, model); forced != "" {
		raw = forced
	}
	if raw == "" {
		if s.shouldForceOpenAIFastPriorityForMissingTier(ctx, account, model) {
			return OpenAIFastTierPriority, nil
		}
		return "", nil
	}
	tier := normalizedOpenAIServiceTierValue(raw)
	if tier == "" {
		return raw, nil
	}
	action, message := s.evaluateOpenAIFastPolicy(ctx, account, model, tier)
	switch action {
	case BetaPolicyActionBlock:
		if message == "" {
			message = fmt.Sprintf("openai service_tier=%s is not allowed for model %s", tier, model)
		}
		return "", &OpenAIFastBlockedError{Message: message}
	case BetaPolicyActionFilter:
		return "", nil
	case OpenAIFastPolicyActionForcePriority:
		return OpenAIFastTierPriority, nil
	default:
		return tier, nil
	}
}

// Match RecordUsage: a shadow borrows its parent's credentials and cost policy.
func (s *OpenAIGatewayService) hasFreeFastUpstream(ctx context.Context, account *Account) bool {
	if !account.IsShadow() {
		return account.HasFreeOpenAIFastCost()
	}
	if s == nil || s.accountRepo == nil {
		return false
	}
	parent, err := resolveCredentialAccount(ctx, s.accountRepo, account)
	return err == nil && parent.HasFreeOpenAIFastCost()
}

// Recheck the actual outbound tier, including subsequent turns on a bound WS
// connection. An account change between selection and forwarding must never
// turn a restricted request into a paid priority request.
func (s *OpenAIGatewayService) outboundOpenAIServiceTier(ctx context.Context, account *Account, model, raw string) (string, *OpenAIFastBlockedError) {
	tier, blocked := s.effectiveOpenAIServiceTier(ctx, account, model, raw)
	if blocked != nil || tier != OpenAIFastTierPriority || account == nil || !account.IsOpenAI() {
		return tier, blocked
	}
	policy := openAIFastRoutingPolicy(ctx)
	if policy == OpenAIFastRoutingPreserve || s.hasFreeFastUpstream(ctx, account) {
		return tier, nil
	}
	if policy == OpenAIFastRoutingFreeOnly {
		return "", &OpenAIFastBlockedError{Message: "Fast requires an account with no upstream Fast surcharge. Start a new request with full context."}
	}
	slog.DebugContext(ctx, "openai_fast_downgraded", "group_id", openAIFastGroup(ctx).ID, "account_id", account.ID, "model", model, "reason", "upstream_fast_surcharge")
	return "", nil
}

type openAIFastSelectionKey struct{}

type openAIFastSelection struct {
	service  *OpenAIGatewayService
	rawTier  string
	model    string
	compact  bool
	prefer   bool
	queuedID int64
	skipped  atomic.Bool
}

const openAIFastSurchargeReason = "upstream_fast_surcharge"

// The soft preference must not move a continuation off its owner. A hard
// restriction still applies to that owner and is checked again at forwarding.
func openAIFastOwnerContext(ctx context.Context) context.Context {
	if pass, _ := ctx.Value(openAIFastSelectionKey{}).(*openAIFastSelection); pass != nil && pass.prefer {
		return context.WithValue(ctx, openAIFastSelectionKey{}, (*openAIFastSelection)(nil))
	}
	return ctx
}

func openAIFastSelectionVeto(ctx context.Context, account *Account) bool {
	pass, _ := ctx.Value(openAIFastSelectionKey{}).(*openAIFastSelection)
	if pass == nil || account == nil || !account.IsOpenAI() {
		return false
	}
	if pass.queuedID != 0 {
		return pass.queuedID == account.ID
	}
	if !pass.isPriority(ctx, account) {
		return false
	}
	// Use the same cached parent as the scheduler's shadow health check.
	// Forwarding checks the credential owner again before sending the request.
	if account.IsShadow() {
		scheduler := defaultOpenAIAccountScheduler{service: pass.service}
		account = scheduler.lookupShadowParentAccount(ctx, *account.ParentAccountID)
	}
	if account.HasFreeOpenAIFastCost() {
		return false
	}
	pass.skipped.Store(true)
	return true
}

func (pass *openAIFastSelection) isPriority(ctx context.Context, account *Account) bool {
	if account == nil || !account.IsOpenAI() {
		return false
	}
	model := resolveOpenAIAccountUpstreamModelForRequest(account, pass.model, pass.compact)
	tier, blocked := pass.service.effectiveOpenAIServiceTier(ctx, account, model, pass.rawTier)
	return blocked == nil && tier == OpenAIFastTierPriority
}

// Both checks are transient, so a rejected sticky account keeps its binding.
func openAISelectionVetoReason(ctx context.Context, account *Account) (bool, string) {
	if openAIFastSelectionVeto(ctx, account) {
		return true, openAIFastSurchargeReason
	}
	return openAIProfitControlVetoReason(ctx, account)
}

// Fetch policy rules once per request, never once per candidate.
func (s *OpenAIGatewayService) withFastRoutingSettings(ctx context.Context) context.Context {
	if openAIFastRoutingPolicy(ctx) == OpenAIFastRoutingPreserve || openAIFastPolicySettingsFromContext(ctx) != nil ||
		s == nil || s.settingService == nil || s.settingService.settingRepo == nil {
		return ctx
	}
	settings, err := s.settingService.GetOpenAIFastPolicySettings(ctx)
	if err != nil || settings == nil {
		settings = DefaultOpenAIFastPolicySettings()
	}
	return withOpenAIFastPolicyContext(ctx, settings)
}

func (s *OpenAIGatewayService) withHardFastRouting(ctx context.Context, model string, compact bool) context.Context {
	if openAIFastRoutingPolicy(ctx) != OpenAIFastRoutingFreeOnly {
		return ctx
	}
	ctx = s.withFastRoutingSettings(ctx)
	rawTier, _ := ctx.Value(openAIRequestedTierKey{}).(string)
	return context.WithValue(ctx, openAIFastSelectionKey{}, &openAIFastSelection{service: s, model: model, compact: compact, rawTier: rawTier})
}

// Keep the existing scheduler (including affinity, admission, load and profit
// checks) inside each pass. Retry within the same pool before group fallback.
// A queued free candidate remains the preferred wait plan when neither pass
// can acquire a slot immediately.
func (s *OpenAIGatewayService) selectWithFreeFastRouting(ctx context.Context, model string, compact bool, selectAccount openAIAccountSelectFunc) (*AccountSelectionResult, OpenAIAccountScheduleDecision, error) {
	policy := openAIFastRoutingPolicy(ctx)
	if policy == OpenAIFastRoutingPreserve {
		return selectAccount(ctx)
	}
	ctx = s.withFastRoutingSettings(ctx)
	rawTier, _ := ctx.Value(openAIRequestedTierKey{}).(string)
	group := openAIFastGroup(ctx)
	if !group.ForceOpenAIFast && group.ForceOpenAIServiceTier != OpenAIFastTierPriority &&
		normalizedOpenAIServiceTierValue(rawTier) != OpenAIFastTierPriority {
		// An explicit global force_priority rule may also upgrade a normal request.
		settings := openAIFastPolicySettingsFromContext(ctx)
		if !canForceOpenAIPriority(settings) {
			return selectAccount(ctx)
		}
	}
	pass := &openAIFastSelection{service: s, model: model, compact: compact, rawTier: rawTier, prefer: policy == OpenAIFastRoutingPreferFree}
	sel, decision, err := selectAccount(context.WithValue(ctx, openAIFastSelectionKey{}, pass))
	if !pass.prefer || ctx.Err() != nil || decision.StickyPreviousHit || (sel != nil && (sel.Acquired || sel.ReleaseFunc != nil)) {
		return sel, decision, err
	}
	waiting := err == nil && sel != nil && sel.WaitPlan != nil && pass.isPriority(ctx, sel.Account)
	if waiting {
		// A busy sticky account may return a wait plan before the scheduler
		// sees any paid candidates. Avoid selecting the same queue twice.
		ctx = context.WithValue(ctx, openAIFastSelectionKey{}, &openAIFastSelection{queuedID: sel.Account.ID, prefer: true})
	} else if !pass.skipped.Load() || !canRetryFreeFastSelection(err) {
		return sel, decision, err
	}
	fallback, nextDecision, nextErr := selectAccount(ctx)
	if waiting && ctx.Err() == nil && (fallback == nil || (!fallback.Acquired && fallback.ReleaseFunc == nil)) &&
		(nextErr == nil || canRetryFreeFastSelection(nextErr)) {
		return sel, decision, nil
	}
	return fallback, nextDecision, nextErr
}

func canRetryFreeFastSelection(err error) bool {
	return errors.Is(err, ErrNoAvailableAccounts) || errors.Is(err, ErrNoAvailableCompactAccounts) ||
		errors.Is(err, ErrAccountQualityHeld) || errors.Is(err, ErrStrictFailoverUnconfirmed)
}

func canForceOpenAIPriority(settings *OpenAIFastPolicySettings) bool {
	if settings != nil {
		for _, rule := range settings.Rules {
			if rule.Action == OpenAIFastPolicyActionForcePriority || rule.FallbackAction == OpenAIFastPolicyActionForcePriority {
				return true
			}
		}
	}
	return false
}
