package service

import (
	"slices"
	"time"
	"unicode/utf8"
)

// IntelligenceModelCandidates only reads saved account configuration. Avoid
// probing upstreams or exposing the private targets behind public aliases.
func IntelligenceModelCandidates(group *Group, accounts []Account) []string {
	if group == nil || group.Status != StatusActive || !SupportsIntelligenceMonitoring(group.Platform) {
		return []string{}
	}
	source := intelligenceDefaultModels(group.Platform)
	// Exact allowlist entries also describe custom public names on empty
	// groups or accounts that accept an unrestricted or wildcard model.
	if group.ModelAllowlist.Enabled {
		source = append(source, group.ModelAllowlist.Models...)
	}
	now := time.Now()
	eligible := make([]*Account, 0, len(accounts))
	for i := range accounts {
		a := &accounts[i]
		if !a.supportsIntelligencePlatform(group.Platform) || !a.IntelligenceMonitoringEligible(now, group.ID) {
			continue
		}
		eligible = append(eligible, a)
		mapping := a.GetModelMapping()
		for id := range mapping {
			source = append(source, id)
		}
		if len(mapping) == 0 {
			// A synced catalog may contain models newer than the built-in
			// list. Only unmapped accounts expose their upstream IDs directly.
			if catalog := a.GetUpstreamModelMetadataSnapshot(); catalog != nil {
				for id := range catalog.Models {
					source = append(source, id)
				}
			}
			source = append(source, a.GetOllamaCloudOutboundModels()...)
		}
	}
	candidates := group.ModelAllowlist.FilterForListing(dedupeAndSortModelIDs(source))
	models := make([]string, 0, len(candidates))
	for _, model := range candidates {
		if !IsIntelligenceTextModel(model) || utf8.RuneCountInString(model) > 100 {
			continue
		}
		// Keep empty groups configurable. Otherwise suppress aliases that
		// resolve exclusively to media or unsupported upstream models.
		if len(eligible) == 0 || slices.ContainsFunc(eligible, func(a *Account) bool {
			return a.SupportsIntelligenceModel(model)
		}) {
			models = append(models, model)
		}
	}
	return models
}

// The general allowlist editor uses Claude defaults for platforms without a
// static catalog. Monitoring must use names valid for the native protocol.
func intelligenceDefaultModels(platform string) []string {
	switch platform {
	case PlatformDeepseek:
		return slices.Clone(deepseekServableModels)
	case PlatformKimi:
		return []string{"k3.1-pro", "k3.1-pro-highspeed", "k3", "k3-256k", "kimi-k3", "kimi-k2.6", "kimi-for-coding", "kimi-latest"}
	case PlatformZhipu:
		return []string{"glm-5.4", "glm-5.3", "glm-5.3-flash", "glm-5.2", "glm-5.1", "glm-5", "glm-4.7", "glm-4.6"}
	case PlatformMiniMax:
		return []string{"MiniMax-M3", "MiniMax-M2.7", "MiniMax-M2.5"}
	case PlatformCommandCode:
		return []string{DefaultCommandCodeTestModel}
	case PlatformCline:
		return []string{DefaultClineTestModel, DefaultClinePassTestModel}
	default:
		return defaultModelsListCandidateIDs(platform)
	}
}
