package service

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

type IntelligenceScope struct {
	AccountIDs       []int64       `json:"account_ids"`
	GroupCounts      map[int64]int `json:"group_counts"`
	Targets          int           `json:"targets"`
	ReasoningEfforts []string      `json:"reasoning_efforts"`
}

var legacyGPTModel = regexp.MustCompile(`^gpt-[1-4]($|[.o-])`)

func intelligenceFallbackEfforts(model string) []string {
	if !IsIntelligenceTextModel(model) {
		return nil
	}
	levels := ScheduledTestReasoningEfforts(model)
	// A generic GPT descriptor only advertises 'none'. For a new model that
	// means unknown, not a declaration from the upstream that reasoning is off.
	id := strings.ToLower(codexProviderQualifiedModelID(model))
	if len(levels) == 0 && strings.HasPrefix(id, "gpt-") && !legacyGPTModel.MatchString(id) {
		return standardIntelligenceEfforts()
	}
	return levels
}

func standardIntelligenceEfforts() []string {
	return []string{"minimal", "low", "medium", "high", "xhigh", "max", "ultra"}
}

// BuildIntelligenceScope reads each eligible account's saved catalog once.
// No upstream probes are made while editing or saving a policy.
func BuildIntelligenceScope(groups []int64, models []string, excludedIDs []int64, load func(int64) ([]Account, error)) (*IntelligenceScope, error) {
	scope := &IntelligenceScope{AccountIDs: []int64{}, GroupCounts: map[int64]int{}, ReasoningEfforts: standardIntelligenceEfforts()}
	excluded := make(map[int64]bool, len(excludedIDs))
	for _, id := range excludedIDs {
		excluded[id] = true
	}
	seen := map[int64]int{}
	matched := map[string]bool{}
	fallback := map[string][]string{}
	include := func(target string, snapshot *UpstreamModelMetadataSnapshot) {
		if len(scope.ReasoningEfforts) == 0 {
			return
		}
		var metadata UpstreamModelMetadata
		if snapshot != nil {
			metadata = snapshot.Models[target]
		}
		if metadata.Reasoning != nil && !*metadata.Reasoning {
			scope.ReasoningEfforts = []string{}
			return
		}
		levels := normalizeReasoningLevels(metadata.SupportedReasoningLevels)
		if len(levels) == 0 {
			var ok bool
			if levels, ok = fallback[target]; !ok {
				levels = intelligenceFallbackEfforts(target)
				fallback[target] = levels
			}
		}
		scope.ReasoningEfforts = intersectOrderedStrings(scope.ReasoningEfforts, levels)
	}
	now := time.Now()
	for _, group := range groups {
		if _, ok := scope.GroupCounts[group]; ok {
			continue
		}
		accounts, err := load(group)
		if err != nil {
			return nil, err
		}
		scope.GroupCounts[group] = 0
		for i := range accounts {
			a := &accounts[i]
			if !a.IntelligenceMonitoringEligible(now, group) {
				continue
			}
			if !a.IsOpenAI() {
				// Native protocols use their model default, irrespective of
				// Codex metadata that may be present on a similarly named model.
				scope.ReasoningEfforts = []string{}
			}
			if excluded[a.ID] {
				continue
			}
			n, ok := seen[a.ID]
			if !ok {
				var snapshot *UpstreamModelMetadataSnapshot
				for _, model := range models {
					target := a.intelligenceTargetModel(model)
					if target == "" {
						continue
					}
					if n == 0 && len(scope.ReasoningEfforts) > 0 {
						snapshot = a.GetUpstreamModelMetadataSnapshot()
					}
					include(target, snapshot)
					matched[model] = true
					n++
				}
				seen[a.ID] = n
				if n > 0 || len(models) == 0 {
					scope.AccountIDs = append(scope.AccountIDs, a.ID)
					scope.Targets += n
				}
			}
			if n > 0 || len(models) == 0 {
				scope.GroupCounts[group]++
			}
		}
	}
	// Keep policies editable while a model has no eligible accounts.
	for _, model := range models {
		if !matched[model] {
			include(model, nil)
		}
	}
	slices.Sort(scope.AccountIDs)
	return scope, nil
}

func (s *ScheduledTestService) validateIntelligenceEffort(ctx context.Context, plan *ScheduledTestPlan) error {
	scope, err := BuildIntelligenceScope(plan.GroupIDs, plan.ModelIDs, plan.ExcludedAccountIDs, func(group int64) ([]Account, error) {
		if s.accountRepo == nil {
			return nil, nil
		}
		return s.accountRepo.ListAllWithFilters(ctx, "", "", "", "", group, "")
	})
	if err != nil {
		return fmt.Errorf("无法读取检测范围，请稍后重试")
	}
	if !slices.Contains(scope.ReasoningEfforts, plan.ReasoningEffort) {
		return fmt.Errorf("所选账号和模型未共同支持推理强度 %q，请重新选择或使用模型默认档位", plan.ReasoningEffort)
	}
	return nil
}
