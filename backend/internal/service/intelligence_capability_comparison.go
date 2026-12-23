package service

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
)

// Private metadata travels with the diagnostic result, never with the public
// round checks. The tag is frozen when we resolve the accounts for this run.
type capabilitySample struct {
	ID              string `json:"id"`
	Source          string `json:"source"`
	Platform        string `json:"platform"`
	Protocol        string `json:"protocol"`
	MappedModel     string `json:"mapped_model"`
	ReasoningEffort string `json:"reasoning_effort"`
	ChannelTagID    int64  `json:"channel_tag_id,omitempty"`
	seed            int64
	batch           string
}

type capabilitySampleKey struct{}

// The catalog can change which protocol a model-routed account actually uses.
// Bind the comparison to the observed protocol without querying it a second time.
func (s capabilitySample) withProtocol(protocol string) *capabilitySample {
	s.Protocol = protocol
	digest := sha256.Sum256([]byte(s.batch + ":" + protocol))
	s.ID = hex.EncodeToString(digest[:16])
	return &s
}

// The round UUID supplies fresh randomness. Excluding account, group and tag
// keeps the same questions across channels, without sharing per-account budgets.
func newCapabilitySample(runID, source string, plan *ScheduledTestPlan, account *Account, model string) *capabilitySample {
	if runID == "" || account == nil || plan == nil || plan.Protection.Intelligence == nil {
		return nil
	}
	mapped := account.intelligenceTargetModel(model)
	if mapped == "" {
		return nil
	}
	protocol := account.Platform
	switch {
	case account.routesByModel():
		protocol = account.resolveModelRoutedProtocol(mapped)
	case account.RoutesProtocolByInbound():
		protocol = account.GetAPIProtocol()
		// Adaptive intelligence probes grade only the Chat Completions reply.
		if protocol == APIProtocolAdaptive {
			protocol = APIProtocolChatCompletions
		}
	case account.IsOpenAI():
		protocol = APIProtocolResponses
		if account.Type == AccountTypeAPIKey && !openai_compat.ShouldUseResponsesAPI(account.Extra) {
			protocol = APIProtocolChatCompletions
		}
	}
	// Model-routed providers pick the endpoint after questions are generated.
	// Draw once for that model, then partition results by the endpoint used.
	drawProtocol := protocol
	if account.routesByModel() {
		drawProtocol = ""
	}
	key, _ := json.Marshal([]any{"capability-v1", runID, source, plan.ID, plan.Protection.Intelligence.Version,
		account.Platform, drawProtocol, model, mapped, plan.ReasoningEffort})
	digest := sha256.Sum256(key)
	sample := &capabilitySample{
		batch: hex.EncodeToString(digest[:16]), Source: source, Platform: account.Platform, MappedModel: mapped,
		ReasoningEffort: plan.ReasoningEffort, seed: int64(binary.LittleEndian.Uint64(digest[16:24])),
	}
	if account.ChannelTagID != nil {
		sample.ChannelTagID = *account.ChannelTagID
	}
	return sample.withProtocol(protocol)
}

// An error may still belong to a batch. Only fully graded suites carry a
// QualityCapabilityResult and count towards the pass rate.
type capabilityProbeDetail struct {
	*QualityCapabilityResult
	Comparison      *capabilitySample `json:"comparison,omitempty"`
	ExecutionFailed bool              `json:"execution_failed,omitempty"`
	Deferred        bool              `json:"deferred,omitempty"`
}

type IntelligenceCapabilityCounts struct {
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Unknown int `json:"unknown"`
}

type IntelligenceCapabilityChannel struct {
	IntelligenceCapabilityCounts
	ChannelTagID   int64  `json:"channel_tag_id,omitempty"`
	ChannelTagName string `json:"channel_tag_name,omitempty"`
}

type IntelligenceCapabilityComparison struct {
	IntelligenceCapabilityCounts
	Source          string                          `json:"source"`
	Platform        string                          `json:"platform"`
	Protocol        string                          `json:"protocol"`
	MappedModel     string                          `json:"mapped_model"`
	ReasoningEffort string                          `json:"reasoning_effort"`
	Channels        []IntelligenceCapabilityChannel `json:"channels"`
}
