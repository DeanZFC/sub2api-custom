//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func intelligenceScopeAccount(id int64, model string, metadata UpstreamModelMetadata) Account {
	a := Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true}
	a.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{model: metadata}})
	return a
}

func TestIntelligenceScopeIntersectsActualTargets(t *testing.T) {
	no := false
	a := intelligenceScopeAccount(1, "gpt-6.3-astra", UpstreamModelMetadata{SupportedReasoningLevels: []string{"none", "HIGH", "extra-high"}})
	a.Credentials = map[string]any{"model_mapping": map[string]any{"alias": "gpt-6.3-astra"}}
	b := intelligenceScopeAccount(2, "b", UpstreamModelMetadata{SupportedReasoningLevels: []string{"xhigh", "low"}})
	b.Credentials = map[string]any{"model_mapping": map[string]any{"b": "b"}}
	c := intelligenceScopeAccount(3, "b", UpstreamModelMetadata{Reasoning: &no})
	d := intelligenceScopeAccount(4, "b", UpstreamModelMetadata{Reasoning: &no})
	d.Schedulable = false
	load := func(int64) ([]Account, error) { return []Account{b, a, c, d}, nil }
	scope, err := BuildIntelligenceScope([]int64{1, 2}, []string{"alias", "b"}, []int64{3}, load)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2}, scope.AccountIDs)
	require.Equal(t, 2, scope.Targets)
	require.Equal(t, []string{"xhigh"}, scope.ReasoningEfforts)
	scope, err = BuildIntelligenceScope([]int64{1}, []string{"alias", "b"}, nil, load)
	require.NoError(t, err)
	require.Equal(t, []string{}, scope.ReasoningEfforts)
}

type intelligenceScopePlans struct {
	multiDefinitionPlanRepoStub
	intelligenceWorkflowRepository
}

func (*intelligenceScopePlans) IntelligenceWorkflow(context.Context) (*IntelligenceWorkflow, error) {
	return &IntelligenceWorkflow{}, nil
}

type intelligenceScopeDefinitions struct{ multiDefinitionRepoStub }

func (r intelligenceScopeDefinitions) GetByKey(_ context.Context, key string) (*ScheduledTestDefinition, error) {
	if key == "candy" {
		return &ScheduledTestDefinition{ID: 2, Enabled: true, OutputKind: "number"}, nil
	}
	return r.definitions[1], nil
}

type intelligenceScopeAccounts struct {
	AccountRepository
	accounts []Account
	err      error
}

func (r *intelligenceScopeAccounts) ListAllWithFilters(context.Context, string, string, string, string, int64, string) ([]Account, error) {
	return r.accounts, r.err
}

func TestIntelligenceEffortCreateAndUpdate(t *testing.T) {
	defs := intelligenceScopeDefinitions{multiDefinitionRepoStub{definitions: map[int64]*ScheduledTestDefinition{1: {ID: 1, Enabled: true, OutputKind: "html"}}}}
	accounts := &intelligenceScopeAccounts{}
	svc := ProvideScheduledTestService(&intelligenceScopePlans{}, nil, defs, accounts)
	no := false
	for _, tc := range []struct {
		model, effort string
		meta          UpstreamModelMetadata
		allowed       bool
	}{
		{"gpt-6.3-astra", "high", UpstreamModelMetadata{}, true},
		{"gpt-10-next", "high", UpstreamModelMetadata{}, true},
		{"gpt-10-next", "invalid", UpstreamModelMetadata{}, false},
		{"gpt-4o", "high", UpstreamModelMetadata{}, false},
		{"gpt-image-2", "high", UpstreamModelMetadata{}, false},
		{"gpt-6.3-astra", "high", UpstreamModelMetadata{Reasoning: &no}, false},
		{"gpt-6.3-astra", "default", UpstreamModelMetadata{Reasoning: &no}, true},
		{"gpt-6.3-astra", "high", UpstreamModelMetadata{SupportedReasoningLevels: []string{"none"}}, false},
		{"gpt-6.2-astra", "high", UpstreamModelMetadata{SupportedReasoningLevels: []string{"low"}}, false},
		{"gpt-5.5", "max", UpstreamModelMetadata{SupportedReasoningLevels: []string{"max"}}, true},
	} {
		t.Run(tc.model+"/"+tc.effort, func(t *testing.T) {
			accounts.accounts = []Account{intelligenceScopeAccount(1, tc.model, tc.meta)}
			for _, write := range []func(context.Context, *ScheduledTestPlan) (*ScheduledTestPlan, error){svc.CreatePlan, svc.UpdatePlan} {
				plan := &ScheduledTestPlan{GroupIDs: []int64{1}, ModelIDs: []string{tc.model}, ReasoningEffort: tc.effort, Protection: ScheduledTestProtectionConfig{Intelligence: &IntelligencePolicy{}}}
				saved, err := write(context.Background(), plan)
				if !tc.allowed {
					require.ErrorContains(t, err, "推理强度")
					continue
				}
				require.NoError(t, err)
				if tc.effort == "default" {
					require.Empty(t, saved.ReasoningEffort)
					require.True(t, saved.Protection.Intelligence.ModelDefaultEffort)
				} else {
					require.Equal(t, tc.effort, saved.ReasoningEffort)
				}
			}
		})
	}
	accounts.err = errors.New("lookup failed")
	_, err := svc.CreatePlan(context.Background(), &ScheduledTestPlan{GroupIDs: []int64{1}, ModelIDs: []string{"gpt-6.3-astra"}, Protection: ScheduledTestProtectionConfig{Intelligence: &IntelligencePolicy{}}})
	require.ErrorContains(t, err, "无法读取检测范围")
}

func TestIntelligenceRejectedEffortIsNotDegradation(t *testing.T) {
	for _, tc := range []struct {
		policy  *IntelligencePolicy
		status  int
		message string
	}{
		{&IntelligencePolicy{CandyPrompt: "test"}, 400, "Unsupported value: reasoning.effort"},
		{&IntelligencePolicy{Questions: []IntelligenceQuestion{{ID: "art", Kind: "html"}, {ID: "next", Kind: "html"}}}, 422, "invalid reasoning_effort"},
	} {
		calls := 0
		plan := &ScheduledTestPlan{ReasoningEffort: "high", Protection: ScheduledTestProtectionConfig{Intelligence: tc.policy}}
		result := (&ScheduledTestRunnerService{}).runIntelligence(context.Background(), plan, nil, "", func(context.Context, string, string, int) *ScheduledTestResult {
			calls++
			return &ScheduledTestResult{Status: "failed", ErrorMessage: tc.message, ExecutionInfo: &ScheduledTestExecutionInfo{Attempts: []ScheduledTestRequestAttempt{{HTTPStatus: tc.status}}}}
		})
		require.Equal(t, 1, calls)
		require.Contains(t, result.ErrorMessage, "上游拒绝推理强度")
		require.Equal(t, "unknown", result.ExecutionInfo.Intelligence.FinalVerdict(""))
		require.Nil(t, result.ExecutionInfo.Intelligence.ArtworkRetryAt)
		require.False(t, retryableIntelligenceArtwork(result, tc.policy.Version))
	}
}
