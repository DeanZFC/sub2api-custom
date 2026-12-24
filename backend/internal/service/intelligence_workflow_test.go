//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIntelligencePolicyWorkflowSwitches(t *testing.T) {
	fp := IntelligenceQuestion{ID: "fingerprint", Kind: "fingerprint", Name: "Fingerprint"}
	first := IntelligenceQuestion{ID: "first", Kind: "html", Name: "Draw", Prompt: "first", Enabled: true}
	second := IntelligenceQuestion{ID: "second", Kind: "html", Name: "Draw", Prompt: "second", Enabled: true}
	w := IntelligenceWorkflow{Questions: []IntelligenceQuestion{first, fp, second}}
	p := IntelligencePolicy{
		DisabledQuestionIDs: []string{"second", "fingerprint"}, FingerprintProbeEnabled: true,
		Questions: []IntelligenceQuestion{{ID: "untrusted"}}, CandyPrompt: "stale", ArtworkPrompt: "stale",
	}
	require.NoError(t, p.ApplyWorkflow(&w))
	require.Equal(t, []IntelligenceQuestion{first}, p.Questions)
	require.Empty(t, p.CandyPrompt)
	require.Empty(t, p.ArtworkPrompt)
	require.True(t, policyHasIndependentProbes(&p), "probe outside the workflow can run on its own timer")

	// The step ID, not the duplicate label or its position, controls exclusion.
	fp.Enabled, second.Name = true, "New name"
	w.Questions = []IntelligenceQuestion{second, fp, first}
	require.NoError(t, p.ApplyWorkflow(&w))
	require.Equal(t, []IntelligenceQuestion{first}, p.Questions)
	require.False(t, policyHasIndependentProbes(&p))
	require.Equal(t, []string{"fingerprint", "second"}, p.DisabledQuestionIDs)
	require.Equal(t, []IntelligenceQuestion{second, fp, first}, w.Selected())

	w.Questions = []IntelligenceQuestion{second, fp}
	require.ErrorContains(t, p.ApplyWorkflow(&w), "至少")
	p.DisabledQuestionIDs = []string{}
	require.NoError(t, p.ApplyWorkflow(&w))
	require.Nil(t, p.DisabledQuestionIDs)
	require.Equal(t, w.Selected(), p.Questions)
}

func TestIntelligenceArtworkFirstRetry(t *testing.T) {
	answer := float64(7)
	policy := &IntelligencePolicy{Version: "v1", Questions: []IntelligenceQuestion{
		{ID: "picture", Name: "Picture", Kind: "html", Prompt: "artwork"},
		{ID: "number", Name: "Number", Kind: "number", Prompt: "candy", Answer: &answer},
	}}
	plan := &ScheduledTestPlan{Protection: ScheduledTestProtectionConfig{Intelligence: policy}}
	runner := &ScheduledTestRunnerService{}
	failed := runner.runIntelligence(context.Background(), plan, nil, "", func(_ context.Context, prompt, kind string, _ int) *ScheduledTestResult {
		require.Equal(t, "html", kind)
		require.Equal(t, "artwork", prompt)
		return &ScheduledTestResult{Status: "failed"}
	})
	ev := failed.ExecutionInfo.Intelligence
	require.Equal(t, "unknown", ev.FinalVerdict(""))
	require.Nil(t, ev.CandyResponseText)
	require.NotNil(t, ev.ArtworkRetryAt)
	require.True(t, retryableIntelligenceArtwork(failed, policy.Version))
	require.False(t, retryableIntelligenceArtwork(failed, "v2"))

	var calls []string
	retried := runner.runIntelligence(context.Background(), plan, failed, "", func(_ context.Context, prompt, kind string, _ int) *ScheduledTestResult {
		calls = append(calls, prompt)
		if kind == "html" {
			return &ScheduledTestResult{Status: "success", OutputHTML: "<svg/>"}
		}
		result := &ScheduledTestResult{Status: "success", ResponseText: "19", ExecutionInfo: &ScheduledTestExecutionInfo{Attempts: []ScheduledTestRequestAttempt{{HTTPStatus: 200}}}}
		runner.applyOutputContract(result, kind)
		return result
	})
	require.Equal(t, []string{"artwork", "candy"}, calls)
	require.Equal(t, "unknown", ev.Checks[0].Status)
	ev = retried.ExecutionInfo.Intelligence
	require.Equal(t, "confirmed", ev.FinalVerdict(""))
	require.Equal(t, "fail", ev.Checks[1].Status)
	require.Contains(t, ev.Checks[1].Detail, "参考答案 7")
	require.Equal(t, "default", ev.Artwork)
	require.Nil(t, ev.ArtworkRetryAt)
	require.False(t, retryableIntelligenceArtwork(retried, policy.Version))
}

func TestIntelligenceResumesAtTheMissingArtwork(t *testing.T) {
	answer := 0.0
	policy := &IntelligencePolicy{Version: "v", Questions: []IntelligenceQuestion{
		{ID: "one", Name: "第一题", Kind: "number", Prompt: "零", Answer: &answer},
		{ID: "two", Name: "第二题", Kind: "html", Prompt: "鹈鹕骑摩托车"},
		{ID: "three", Name: "第三题", Kind: "html", Prompt: "第三道作品"},
	}}
	plan := &ScheduledTestPlan{Protection: ScheduledTestProtectionConfig{Intelligence: policy}}
	runner := &ScheduledTestRunnerService{}
	var calls []string
	retry := false
	execute := func(_ context.Context, prompt, kind string, _ int) *ScheduledTestResult {
		calls = append(calls, prompt)
		if kind == "number" {
			return &ScheduledTestResult{Status: "success", OutputNumeric: &answer, ResponseText: "0", ExecutionInfo: &ScheduledTestExecutionInfo{Attempts: []ScheduledTestRequestAttempt{{HTTPStatus: 200}}}}
		}
		if prompt == "第三道作品" && !retry {
			return &ScheduledTestResult{Status: "failed"}
		}
		return &ScheduledTestResult{Status: "success", OutputHTML: "<svg>" + prompt + "</svg>"}
	}
	failed := runner.runIntelligence(context.Background(), plan, nil, "", execute)
	require.Equal(t, []string{"零", "鹈鹕骑摩托车", "第三道作品"}, calls)
	require.Equal(t, 2, failed.ExecutionInfo.Intelligence.NextQuestion)
	retry = true
	result := runner.runIntelligence(context.Background(), plan, failed, "", execute)
	require.Equal(t, "success", result.Status)
	require.Equal(t, []string{"零", "鹈鹕骑摩托车", "第三道作品", "第三道作品"}, calls)
	require.Equal(t, []string{"<svg>鹈鹕骑摩托车</svg>", "<svg>第三道作品</svg>"}, result.ExecutionInfo.Intelligence.ArtworkHTML)
	require.Equal(t, []string{"第二题", "第三题"}, result.ExecutionInfo.Intelligence.ArtworkNames)
	require.Equal(t, "pass", result.ExecutionInfo.Intelligence.FinalVerdict(""))
}
