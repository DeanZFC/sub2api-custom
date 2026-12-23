package service

import "context"

// WSTurnUsageAccount freezes only attribution for a follow-up turn. The
// connection's route, credentials and billing settings must remain pinned.
func (s *OpenAIGatewayService) WSTurnUsageAccount(ctx context.Context, selected, admitted *Account) *Account {
	usage, _ := s.WSTurnUsageAccountAndFastPolicyChanged(ctx, selected, admitted)
	return usage
}

// WSTurnUsageAccountAndFastPolicyChanged also checks the bound account's
// surcharge setting using the same snapshot. The relay cannot change an
// already-bound account or its cost policy mid-connection.
func (s *OpenAIGatewayService) WSTurnUsageAccountAndFastPolicyChanged(ctx context.Context, selected, admitted *Account) (*Account, bool) {
	usage := *selected
	latest := admitted
	// The profit check already refreshed the account when its gate was active.
	// Otherwise look up the snapshot without rerunning routing or admission.
	if s.schedulerSnapshot != nil {
		if !gatewayProfitControlGateActive(ctx) {
			latest, _ = s.schedulerSnapshot.getAccountSnapshot(ctx, selected.ID)
		}
	} else if s.accountRepo != nil {
		latest, _ = s.accountRepo.GetByID(ctx, selected.ID)
	}
	if latest != nil && latest.ID == selected.ID && !latest.UpdatedAt.Before(selected.UpdatedAt) {
		usage.ChannelTagID = cloneAccountValuePointer(latest.ChannelTagID)
		// Shadow account cost policy is checked against its parent at forwarding.
		if !selected.IsShadow() && selected.HasFreeOpenAIFastCost() != latest.HasFreeOpenAIFastCost() &&
			openAIFastRoutingPolicy(ctx) != OpenAIFastRoutingPreserve {
			return &usage, true
		}
	}
	return &usage, false
}
