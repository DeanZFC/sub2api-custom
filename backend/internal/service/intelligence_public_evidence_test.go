//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPublicIntelligenceFingerprintEvidence(t *testing.T) {
	result := NewPublicIntelligenceFingerprint("pass", []byte(`{
		"status":"match","used":3,"reason":"private-reason","version":"private-version",
		"candidates":[{"model":"private-model","probability":0.815},{"probability":0.12}],
		"sequences":[
			{"expected":300,"minimum":165,"parsed":300,"accepted":true,"text":"private-text"},
			{"expected":320,"minimum":176,"parsed":176,"accepted":true},
			{"expected":319,"minimum":176,"parsed":321,"accepted":true}
		]
	}`))
	require.Equal(t, "match", result.Conclusion)
	require.Equal(t, 3, *result.Used)
	require.Equal(t, 0.815, *result.Confidence)
	require.Len(t, result.Sequences, 3)
	require.Equal(t, PublicIntelligenceSequence{Expected: 320, Minimum: 176, Parsed: 176, Accepted: true}, result.Sequences[1])
	data, err := json.Marshal(result)
	require.NoError(t, err)
	require.NotContains(t, string(data), "private")
	require.NotContains(t, string(data), "candidates")

	for _, tc := range []struct{ status, detail, want string }{
		{"match", "", `{"conclusion":"match"}`},
		{"deviation", "{}", `{"conclusion":"deviation"}`},
		{"fail", `{"status":"deviation","used":3,"candidates":[{"probability":0.75}]}`, `{"conclusion":"deviation","used":3,"confidence":0.75}`},
		{"unknown", "{}", `{"conclusion":"inconclusive"}`},
		{"pass", `{"status":"unknown","used":0}`, `{"conclusion":"inconclusive","used":0}`},
		{"pass", `{"status":"unknown","used":3,"candidates":[{"probability":0.742}]}`, `{"conclusion":"inconclusive","used":3,"confidence":0.742}`},
		{"pass", `{"used":5,"candidates":[{"probability":1.1}]}`, `{"conclusion":"inconclusive"}`},
		{"pass", `{"used":1,"sequences":[{},{},{}]}`, `{"conclusion":"inconclusive","used":1}`},
	} {
		data, err := json.Marshal(NewPublicIntelligenceFingerprint(tc.status, []byte(tc.detail)))
		require.NoError(t, err)
		require.JSONEq(t, tc.want, string(data))
	}
}

func TestPublicIntelligenceCapabilityReplaysBuiltInQuestions(t *testing.T) {
	sample := &capabilitySample{MappedModel: "private-model", seed: -42}
	ctx := context.WithValue(t.Context(), capabilitySampleKey{}, sample)
	answers := make(map[string]string)
	for _, q := range qualityCapabilityQuestions(intelligenceCapabilityConfig(), sample.seed) {
		answers[q.Prompt] = q.Expected
	}
	probe := runIntelligenceProbe(ctx, sample.MappedModel, "capability", func(_ context.Context, prompt, _ string, _ int) *ScheduledTestResult {
		return &ScheduledTestResult{Status: "success", ResponseText: answers[prompt] + "\n"}
	})
	require.Equal(t, "pass", probe.Status)
	var result QualityCapabilityResult
	require.NoError(t, json.Unmarshal(probe.Detail, &result))
	project := func() *PublicIntelligenceCapability {
		raw, err := json.Marshal(result)
		require.NoError(t, err)
		return NewPublicIntelligenceCapability(raw)
	}

	public := NewPublicIntelligenceCapability(probe.Detail)
	require.NotNil(t, public)
	require.Len(t, public.Questions, 3)
	for i, q := range public.Questions {
		require.Equal(t, result.Answers[i].Prompt, q.Prompt)
		require.Equal(t, result.Answers[i].Expected, q.Expected)
		require.Equal(t, q.Expected, q.Answer)
	}
	raw, err := json.Marshal(public)
	require.NoError(t, err)
	require.NotContains(t, string(raw), result.Seed)
	require.NotContains(t, string(raw), "key")
	require.NotContains(t, string(raw), "private-model")

	for i, q := range public.Questions {
		answer := "-11"
		if q.Family == "instructions" {
			answer = "12,12,9"
		}
		result.Answers[i].Verdict = "fail"
		result.Answers[i].Answer = answer
		require.Equal(t, answer, project().Questions[i].Answer)
		result.Answers[i].Answer = "private-output"
		require.Empty(t, project().Questions[i].Answer)
		result.Answers[i].Answer = "123456789012345"
		require.Empty(t, project().Questions[i].Answer)
	}
	result.Answers[2].Prompt = "private-prompt"
	for _, q := range project().Questions {
		require.NotEmpty(t, q.Family)
		require.Equal(t, "fail", q.Verdict)
		require.Empty(t, q.Prompt)
		require.Empty(t, q.Expected)
		require.Empty(t, q.Answer)
	}
}

func TestPublicIntelligenceCapabilityLegacyAndMalformedDetails(t *testing.T) {
	got := NewPublicIntelligenceCapability([]byte(`{
		"comparison":{"mapped_model":"private-model"},
		"answers":[
			{"key":"candy-a","verdict":"pass","prompt":"private-prompt","expected":"42","answer":"42"},
			{"key":"instructions-b","verdict":"fail","answer":"private-answer"},
			{"key":"state-c","verdict":"pass"}
		]
	}`))
	require.Equal(t, &PublicIntelligenceCapability{Questions: []PublicIntelligenceQuestion{
		{Family: "candy", Verdict: "pass"},
		{Family: "instructions", Verdict: "fail"},
		{Family: "state", Verdict: "pass"},
	}}, got)
	for _, data := range []string{
		`{}`, `{"answers":"invalid"}`, `{"answers":[null,{},false]}`,
		`{"answers":[{"key":"state-a","verdict":"pass"}]}`,
		`{"answers":[{"key":"state-a","verdict":"pass"},{"key":"state-b","verdict":"fail"},{"key":"candy-a","verdict":"pass"}]}`,
		`{"answers":[{"key":"state-a","verdict":"pass"},{"key":"private-b","verdict":"fail"},{"key":"candy-a","verdict":"pass"}]}`,
		`{"answers":[{"key":"state-a","verdict":"pass"},{"key":"instructions-b","verdict":"unknown"},{"key":"candy-a","verdict":"pass"}]}`,
	} {
		require.Nil(t, NewPublicIntelligenceCapability([]byte(data)))
	}
}
