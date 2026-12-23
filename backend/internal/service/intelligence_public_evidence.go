package service

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type PublicIntelligenceFingerprint struct {
	Conclusion string                       `json:"conclusion"`
	Used       *int                         `json:"used,omitempty"`
	Confidence *float64                     `json:"confidence,omitempty"`
	Sequences  []PublicIntelligenceSequence `json:"sequences,omitempty"`
}

type PublicIntelligenceSequence struct {
	Expected int  `json:"expected"`
	Parsed   int  `json:"parsed"`
	Minimum  int  `json:"minimum"`
	Accepted bool `json:"accepted"`
}

// NewPublicIntelligenceFingerprint reads only numeric evidence from the
// detector. The reference candidates, mapped model and internal reason stay private.
func NewPublicIntelligenceFingerprint(status string, detail []byte) *PublicIntelligenceFingerprint {
	out := &PublicIntelligenceFingerprint{Conclusion: "inconclusive"}
	// Legacy probes stored the comparison result directly as their status.
	switch status {
	case "match":
		out.Conclusion = "match"
	case "fail", "deviation":
		out.Conclusion = "deviation"
	}
	var evidence struct {
		Status     string                       `json:"status"`
		Used       *int                         `json:"used"`
		Sequences  []PublicIntelligenceSequence `json:"sequences"`
		Candidates []struct {
			Probability *float64 `json:"probability"`
		} `json:"candidates"`
	}
	if json.Unmarshal(detail, &evidence) != nil {
		return out
	}
	if status == "pass" && evidence.Status == "match" {
		out.Conclusion = "match"
	}
	if used := evidence.Used; used != nil && *used >= 0 && *used <= 3 {
		out.Used = used
	}
	if len(evidence.Candidates) > 0 {
		if p := evidence.Candidates[0].Probability; p != nil && *p >= 0 && *p <= 1 {
			out.Confidence = p
		}
	}
	if len(evidence.Sequences) != 3 || out.Used == nil {
		return out
	}
	accepted := 0
	for _, seq := range evidence.Sequences {
		if seq.Expected <= 0 || seq.Minimum <= 0 || seq.Parsed < 0 || seq.Accepted != (seq.Parsed >= seq.Minimum) {
			return out
		}
		if seq.Accepted {
			accepted++
		}
	}
	if accepted == *out.Used {
		out.Sequences = evidence.Sequences
	}
	return out
}

type PublicIntelligenceCapability struct {
	Questions []PublicIntelligenceQuestion `json:"questions"`
}

type PublicIntelligenceQuestion struct {
	Family   string `json:"family"`
	Verdict  string `json:"verdict"`
	Prompt   string `json:"prompt,omitempty"`
	Expected string `json:"expected,omitempty"`
	Answer   string `json:"answer,omitempty"`
}

// Restrict even incorrect replies to the short numeric formats of the built-in
// tasks. Never forward free-form model output or the seed embedded in each key.
var (
	publicCapabilityInteger = regexp.MustCompile(`^-?[0-9]{1,5}$`)
	publicCapabilityList    = regexp.MustCompile(`^(EMPTY|[0-9]{1,3}(,[0-9]{1,3}){0,5})$`)
)

func NewPublicIntelligenceCapability(detail []byte) *PublicIntelligenceCapability {
	cfg := intelligenceCapabilityConfig()
	var result QualityCapabilityResult
	if json.Unmarshal(detail, &result) != nil || len(result.Answers) != cfg.Samples {
		return nil
	}
	out := &PublicIntelligenceCapability{}
	seen := make(map[string]bool)
	for _, a := range result.Answers {
		family, suffix, _ := strings.Cut(a.Key, "-")
		if suffix == "" || !slices.Contains(cfg.Families, family) || seen[family] || (a.Verdict != "pass" && a.Verdict != "fail") {
			return nil
		}
		seen[family] = true
		out.Questions = append(out.Questions, PublicIntelligenceQuestion{Family: family, Verdict: a.Verdict})
	}

	// Older or unverifiable suites can still show the three family verdicts.
	// Require an exact replay of all questions before disclosing any content.
	seed, err := strconv.ParseUint(result.Seed, 16, 64)
	if err != nil || result.Version != cfg.Version {
		return out
	}
	questions := qualityCapabilityQuestions(cfg, int64(seed))
	for i, q := range questions {
		if result.Answers[i].QualityCapabilityQuestion != q {
			return out
		}
	}
	for i, q := range questions {
		item := &out.Questions[i]
		item.Prompt, item.Expected = q.Prompt, q.Expected
		format := publicCapabilityInteger
		if item.Family == "instructions" {
			format = publicCapabilityList
		}
		if answer := strings.TrimSpace(result.Answers[i].Answer); format.MatchString(answer) {
			item.Answer = answer
		}
	}
	return out
}
