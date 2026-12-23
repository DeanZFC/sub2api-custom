package modelfingerprint

import (
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"

	lmfpd "github.com/Wei-Shaw/sub2api/internal/pkg/modelfingerprint/sdk"
)

type Challenge struct {
	Prompt        string `json:"prompt"`
	ExpectedCount int    `json:"expected_count"`
}

type Sample struct {
	Text          string
	ExpectedCount int
}

type Candidate struct {
	Model       string   `json:"model"`
	DisplayName string   `json:"display_name"`
	Probability *float64 `json:"probability,omitempty"`
}

// Sequence records the detector's acceptance check without retaining reply text.
type Sequence struct {
	Expected int  `json:"expected"`
	Parsed   int  `json:"parsed"`
	Minimum  int  `json:"minimum"`
	Accepted bool `json:"accepted"`
}

type Result struct {
	Status     string      `json:"status"` // match, deviation, or unknown
	Reason     string      `json:"reason,omitempty"`
	Used       int         `json:"used"`
	Sequences  []Sequence  `json:"sequences,omitempty"`
	Candidates []Candidate `json:"candidates,omitempty"`
	Version    string      `json:"version,omitempty"`
}

var (
	detectorOnce  sync.Once
	detector      *lmfpd.Detector
	detectorErr   error
	referenceOnce sync.Once
	referenceIDs  map[string]struct{}
)

//go:embed sdk/reference.json
var referenceData embed.FS

// KnownReferenceModel allows callers to skip sampling an unsupported target.
func KnownReferenceModel(model string) bool {
	referenceOnce.Do(func() {
		raw, err := referenceData.ReadFile("sdk/reference.json")
		if err != nil {
			return
		}
		var bank struct {
			Models []struct {
				ID string `json:"id"`
			} `json:"models"`
		}
		if json.Unmarshal(raw, &bank) != nil {
			return
		}
		referenceIDs = make(map[string]struct{}, len(bank.Models))
		for _, entry := range bank.Models {
			referenceIDs[compactModel(entry.ID)] = struct{}{}
		}
	})
	_, ok := referenceIDs[compactModel(model)]
	return ok
}

func compactModel(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	var b strings.Builder
	for _, r := range model {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Generate uses the same published challenge generator as the Dubias web, CLI, and SDK.
func Generate() ([]Challenge, error) {
	challenges, err := lmfpd.GenerateChallenges(3)
	if err != nil {
		return nil, err
	}
	out := make([]Challenge, len(challenges))
	for i, challenge := range challenges {
		out[i] = Challenge{Prompt: challenge.Prompt, ExpectedCount: challenge.ExpectedCount}
	}
	return out, nil
}

// Analyze applies the pinned Dubias detector. A calibrated, closed-set top-model
// probability below 75 percent remains inconclusive to avoid overclaiming identity.
func Analyze(expectedModel string, samples []Sample) (Result, error) {
	detectorOnce.Do(func() { detector, detectorErr = lmfpd.LoadEmbedded() })
	result := Result{Status: "unknown", Used: 0}
	if detectorErr != nil {
		return result, fmt.Errorf("load pinned Dubias reference detector: %w", detectorErr)
	}
	result.Version = detector.BuiltAt()
	if strings.TrimSpace(expectedModel) == "" || len(samples) != 3 {
		result.Reason = "three valid samples and a target model are required"
		return result, nil
	}
	if !KnownReferenceModel(expectedModel) {
		result.Reason = "target model is not present in the pinned reference bank"
		return result, nil
	}
	outputs := make([]lmfpd.Output, len(samples))
	for i, sample := range samples {
		outputs[i] = lmfpd.Output{Text: sample.Text, ExpectedCount: sample.ExpectedCount}
	}
	analysis, err := detector.Analyze(outputs, true)
	if err != nil {
		return result, err
	}
	result.Status, result.Reason = classify(expectedModel, analysis)
	if analysis == nil {
		return result, nil
	}
	result.Used = analysis.UsedOutputs
	for i, d := range analysis.Diagnostics {
		parsed := d.ParsedNumbers
		if !d.Accepted {
			// The SDK clears short replies before scoring, so their diagnostics
			// otherwise report zero even when some numbers were parsed.
			parsed = len(lmfpd.ParseNumbers(samples[i].Text))
		}
		result.Sequences = append(result.Sequences, Sequence{
			Expected: samples[i].ExpectedCount, Parsed: parsed, Minimum: d.MinimumNumbers, Accepted: d.Accepted,
		})
	}
	for i, candidate := range analysis.Results {
		if i == 3 {
			break
		}
		result.Candidates = append(result.Candidates, Candidate{
			Model: candidate.Model, DisplayName: candidate.DisplayName, Probability: candidate.Probability,
		})
	}
	return result, nil
}

func classify(expectedModel string, analysis *lmfpd.Analysis) (status, reason string) {
	if analysis == nil || analysis.Decision != "scored" || analysis.UsedOutputs != 3 ||
		analysis.Probability == nil || !KnownReferenceModel(analysis.Prediction) {
		return "unknown", "three complete replies or a calibrated reference were unavailable"
	}
	p := *analysis.Probability
	if math.IsNaN(p) || p < 0 || p > 1 {
		return "unknown", "invalid reference-bank probability"
	}
	if p < 0.75 {
		return "unknown", "the top reference-bank candidate has less than 75% relative confidence"
	}
	if compactModel(analysis.Prediction) == compactModel(expectedModel) {
		return "match", ""
	}
	return "deviation", ""
}

// SourceRevision documents the exact official upstream snapshot embedded in the binary.
const SourceRevision = "99582c2f9503f04d50bfad652bb4c047406bbcb4"
