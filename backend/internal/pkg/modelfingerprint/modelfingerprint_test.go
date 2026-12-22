package modelfingerprint

import (
	"math"
	"strings"
	"testing"

	lmfpd "github.com/Wei-Shaw/sub2api/internal/pkg/modelfingerprint/sdk"
)

func TestClassifyRequiresAnExplicitDeviation(t *testing.T) {
	for _, tc := range []struct {
		name, decision, prediction string
		used                       int
		confidence                 float64
		want                       string
	}{
		{"match", "scored", "gpt-5.4", 3, 0.9, "match"},
		{"threshold", "scored", "gpt-5.5", 3, 0.75, "deviation"},
		{"low confidence", "scored", "gpt-5.5", 3, 0.749, "unknown"},
		{"partial", "partial", "gpt-5.5", 3, 0.99, "unknown"},
		{"missing sample", "scored", "gpt-5.5", 2, 0.99, "unknown"},
		{"missing prediction", "scored", "", 3, 0.99, "unknown"},
		{"invalid probability", "scored", "gpt-5.5", 3, math.NaN(), "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := classify("gpt-5.4", &lmfpd.Analysis{
				Decision: tc.decision, Prediction: tc.prediction, UsedOutputs: tc.used, Probability: &tc.confidence,
			})
			if got != tc.want || (got == "unknown" && reason == "") {
				t.Fatalf("unexpected result %q (%s), want %s", got, reason, tc.want)
			}
		})
	}
}

func TestGenerateReturnsDubiasChallenges(t *testing.T) {
	challenges, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	if len(challenges) != 3 {
		t.Fatalf("expected three challenges, got %d", len(challenges))
	}
	for _, challenge := range challenges {
		if strings.TrimSpace(challenge.Prompt) == "" || challenge.ExpectedCount < 1 {
			t.Fatalf("invalid generated challenge: %+v", challenge)
		}
	}
}

func TestAnalyzeLoadsPinnedReferenceAndKeepsIncompleteSamplesUnknown(t *testing.T) {
	result, err := Analyze("gpt-6.2-astra", []Sample{{Text: "1 2", ExpectedCount: 6}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "unknown" {
		t.Fatalf("incomplete sample should remain unknown, got %q", result.Status)
	}
	if result.Version == "" {
		t.Fatal("embedded detector version was not loaded")
	}
}

func TestAnalyzeUnknownWhenModelIsAbsentFromReference(t *testing.T) {
	challenges, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	samples := make([]Sample, 0, len(challenges))
	for _, challenge := range challenges {
		text := strings.Repeat("1234567890 ", 20)
		samples = append(samples, Sample{Text: text, ExpectedCount: challenge.ExpectedCount})
	}
	result, err := Analyze("user-custom-model-that-is-not-indexed", samples)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "unknown" {
		t.Fatalf("missing reference model should be unknown, got %q", result.Status)
	}
}
