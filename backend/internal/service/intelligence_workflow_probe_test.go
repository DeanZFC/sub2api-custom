//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	fingerprint "github.com/Wei-Shaw/sub2api/internal/pkg/modelfingerprint"
	"github.com/stretchr/testify/require"
)

func TestIntelligenceWorkflowBuiltInSteps(t *testing.T) {
	fp := IntelligenceQuestion{ID: "fingerprint", Kind: "fingerprint", Name: "Fingerprint", Enabled: true}
	capability := IntelligenceQuestion{ID: "capability", Kind: "capability", Name: "Capability", Enabled: true}
	answer := 21.0
	number := IntelligenceQuestion{ID: "candy", Kind: "number", Name: "Count", Prompt: "Count", Answer: &answer, Enabled: true}
	w := IntelligenceWorkflow{Questions: []IntelligenceQuestion{fp, capability}}
	require.NoError(t, w.Validate())
	p := IntelligencePolicy{Questions: w.Selected()}
	require.Equal(t, "candy", p.WorkflowAnchorKey())
	require.Equal(t, "text", p.resultQuestion().Kind)
	p.Questions = append(p.Questions, number)
	require.Equal(t, number, p.resultQuestion())
	for _, invalid := range [][]IntelligenceQuestion{
		{fp, fp}, {capability, capability},
		{{ID: "other", Kind: "fingerprint", Name: "Other", Enabled: true}},
		{{ID: "capability", Kind: "html", Name: "Other", Prompt: "Draw", Enabled: true}},
		{{ID: "fingerprint", Kind: "fingerprint", Name: " ", Enabled: true}},
	} {
		require.Error(t, (&IntelligenceWorkflow{Questions: invalid}).Validate())
	}
	// A full existing question bank must still accept both built-ins.
	for i := 0; i < 100; i++ {
		number.ID, number.Enabled = fmt.Sprintf("q-%d", i), false
		w.Questions = append(w.Questions, number)
	}
	require.NoError(t, w.Validate())
	number.ID = "too-many"
	w.Questions = append(w.Questions, number)
	require.Error(t, w.Validate())
}

func TestIntelligenceWorkflowFingerprintUsesCandyVerdict(t *testing.T) {
	for _, tc := range []struct{ status, check, verdict string }{
		{"match", "pass", "pass"}, {"unknown", "pass", "pass"}, {"deviation", "fail", "confirmed"},
	} {
		probe := intelligenceProbeOutcome{}
		probe.applyFingerprint(fingerprint.Result{Status: tc.status, Used: 3})
		check := IntelligenceCheck{Key: "fingerprint"}
		require.Equal(t, tc.verdict, probe.applyToStep(&check))
		require.Equal(t, tc.check, check.Status)
	}
}

func TestIntelligenceWorkflowProbeRetryLimits(t *testing.T) {
	for _, kind := range []string{"fingerprint", "capability"} {
		for _, tc := range []struct {
			name, want string
			calls      int
		}{
			{"failed", "fail", 4}, {"empty", "fail", 4}, {"nil", "fail", 4}, {"deferred", "unknown", 1}, {"cancel", "skipped", 1},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				policy := &IntelligencePolicy{AutoIsolate: true, Questions: []IntelligenceQuestion{
					{ID: kind, Kind: kind, Name: kind},
					{ID: "pelican", Kind: "html", Prompt: "art"},
				}}
				plan := &ScheduledTestPlan{ModelID: "gpt-5.4", Protection: ScheduledTestProtectionConfig{Intelligence: policy}}
				runner := &ScheduledTestRunnerService{automaticRetryBaseDelay: time.Nanosecond}
				var calls int
				var firstPrompt string
				result := runner.runIntelligence(ctx, plan, nil, "", func(_ context.Context, prompt, outputKind string, _ int) *ScheduledTestResult {
					require.NotEqual(t, "html", outputKind)
					if calls == 0 {
						firstPrompt = prompt
					}
					require.Equal(t, firstPrompt, prompt)
					calls++
					r := &ScheduledTestResult{Status: "failed", ExecutionInfo: &ScheduledTestExecutionInfo{Attempts: []ScheduledTestRequestAttempt{{HTTPStatus: 503}}}}
					switch tc.name {
					case "empty":
						r.Status, r.ResponseText = "success", " \n"
					case "nil":
						return nil
					case "deferred":
						r.ExecutionInfo.FailureKind = "quality_deferred"
					case "cancel":
						cancel()
					}
					return r
				})
				require.Equal(t, tc.calls, calls)
				require.Equal(t, "failed", result.Status)
				e := result.ExecutionInfo.Intelligence
				require.Equal(t, "unknown", e.FinalVerdict(""))
				require.Equal(t, tc.want, e.Checks[0].Status)
				require.Equal(t, "skipped", e.Checks[1].Status)
				require.Nil(t, e.ArtworkRetryAt)
				if tc.name == "cancel" {
					require.Empty(t, e.Probes)
				} else {
					require.Len(t, e.Probes, 1)
					require.Equal(t, tc.want, e.Probes[0].Status)
				}
				if tc.name == "failed" {
					require.Len(t, result.ExecutionInfo.Attempts, 4)
					require.Contains(t, e.Checks[0].Detail, "重试 3 次")
				}
			})
		}
	}
}

// Answer two generated families correctly, leaving the state question wrong.
func answerWorkflowCapability(t *testing.T, prompt string) string {
	t.Helper()
	switch {
	case strings.HasPrefix(prompt, "一袋糖"):
		var divisor, extra, total int
		_, err := fmt.Sscanf(prompt, "一袋糖先拿走总数的 1/%d，再把剩余糖平均分给三人。小林拿到其中一份后又得到 %d 颗，现在有 %d 颗。", &divisor, &extra, &total)
		require.NoError(t, err)
		return strconv.Itoa((total - extra) * 3 * divisor / (divisor - 1))
	case strings.HasPrefix(prompt, "处理序列"):
		var answers []string
		for _, raw := range strings.Fields(strings.Split(strings.Split(prompt, "[")[1], "]")[0]) {
			v, err := strconv.Atoi(raw)
			require.NoError(t, err)
			if v%2 == 0 {
				answers = append([]string{strconv.Itoa(3 * v)}, answers...)
			}
		}
		if len(answers) == 0 {
			return "EMPTY"
		}
		return strings.Join(answers, ",")
	default:
		return "incorrect"
	}
}

func TestIntelligenceWorkflowProbesCompleteAndResumeArtwork(t *testing.T) {
	answer := 21.0
	policy := &IntelligencePolicy{Version: "v1", Questions: []IntelligenceQuestion{
		{ID: "candy", Kind: "number", Prompt: "count", Answer: &answer},
		{ID: "fingerprint", Kind: "fingerprint"},
		{ID: "capability", Kind: "capability"},
		{ID: "pelican", Kind: "html", Prompt: "draw"},
	}}
	plan := &ScheduledTestPlan{ModelID: "public-alias", Protection: ScheduledTestProtectionConfig{Intelligence: policy}}
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
		"model_mapping": map[string]any{"public-alias": "gpt-5.4"},
	}}
	runner := &ScheduledTestRunnerService{accountRepo: &independentProbeAccounts{account: account}, automaticRetryBaseDelay: time.Nanosecond}
	var kinds, prompts []string
	execute := func(_ context.Context, prompt, kind string, _ int) *ScheduledTestResult {
		kinds = append(kinds, kind)
		prompts = append(prompts, prompt)
		r := &ScheduledTestResult{Status: "success", ResponseText: "21", ExecutionInfo: &ScheduledTestExecutionInfo{Attempts: []ScheduledTestRequestAttempt{{HTTPStatus: 200}}}}
		switch kind {
		case "number":
			r.OutputNumeric = &answer
		case "capability":
			if len(kinds) == 5 {
				r.ResponseText = ""
			} else {
				r.ResponseText = answerWorkflowCapability(t, prompt)
			}
		case "html":
			if len(kinds) == 9 {
				r.Status = "failed"
			} else {
				r.OutputHTML = "<svg/>"
			}
		}
		return r
	}
	initial := runner.runIntelligence(context.Background(), plan, &ScheduledTestResult{AccountID: &account.ID}, "", execute)
	require.Equal(t, []string{"number", "text", "text", "text", "capability", "capability", "capability", "capability", "html"}, kinds)
	require.Equal(t, prompts[4], prompts[5])
	require.Len(t, initial.ExecutionInfo.Attempts, 9)
	ev := initial.ExecutionInfo.Intelligence
	require.Len(t, ev.Probes, 2)
	require.Contains(t, ev.Checks[2].Detail, "答对 2 道")
	require.Equal(t, "missing", ev.Artwork)
	encoded, err := json.Marshal(ev)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "incorrect")
	retried := runner.runIntelligence(context.Background(), plan, initial, "", execute)
	require.Len(t, kinds, 10)
	require.Equal(t, "html", kinds[9])
	require.Equal(t, "pass", retried.ExecutionInfo.Intelligence.FinalVerdict(""))
	require.Empty(t, retried.ExecutionInfo.Intelligence.Probes)
	require.Len(t, ev.Probes, 2)
}
