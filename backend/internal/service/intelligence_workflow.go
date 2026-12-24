package service

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

type IntelligenceQuestion struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Kind            string   `json:"kind"`
	Prompt          string   `json:"prompt"`
	Answer          *float64 `json:"answer,omitempty"`
	Enabled         bool     `json:"enabled"`
	MaxOutputTokens int      `json:"max_output_tokens,omitempty"`
}

type IntelligenceWorkflow struct {
	Revision  string                 `json:"revision"`
	Questions []IntelligenceQuestion `json:"questions"`
}

func (w *IntelligenceWorkflow) Selected() []IntelligenceQuestion {
	var selected []IntelligenceQuestion
	for _, q := range w.Questions {
		if q.Enabled {
			selected = append(selected, q)
		}
	}
	return selected
}

// ApplyWorkflow rebuilds the policy in site order. Keep opt-outs for temporarily
// unchecked questions, but drop IDs that have left the question bank entirely.
func (p *IntelligencePolicy) ApplyWorkflow(w *IntelligenceWorkflow) error {
	var disabled []string
	var selected []IntelligenceQuestion
	for _, q := range w.Questions {
		if !slices.Contains(p.DisabledQuestionIDs, q.ID) {
			if q.Enabled {
				selected = append(selected, q)
			}
			continue
		}
		disabled = append(disabled, q.ID)
		// A skipped inline probe must not wake its suspended independent timer.
		if q.Enabled {
			switch q.Kind {
			case "fingerprint":
				p.FingerprintProbeEnabled = false
			case "capability":
				p.CapabilityProbeEnabled = false
			}
		}
	}
	if len(selected) == 0 {
		return fmt.Errorf("策略至少需要启用一项流程检测")
	}
	slices.Sort(disabled)
	p.DisabledQuestionIDs, p.Questions = disabled, selected
	p.CandyPrompt, p.ArtworkPrompt = "", ""
	p.CandyMaxOutputTokens, p.ArtworkMaxOutputTokens = 0, 0
	return nil
}

func isIntelligenceProbe(kind string) bool {
	return kind == "fingerprint" || kind == "capability"
}

func (w *IntelligenceWorkflow) Validate() error {
	ids := make(map[string]bool)
	ordinary := 0
	for i := range w.Questions {
		q := &w.Questions[i]
		q.Name = strings.TrimSpace(q.Name)
		if !scheduledTestDefinitionKeyPattern.MatchString(q.ID) || ids[q.ID] {
			return fmt.Errorf("题目标识无效或重复")
		}
		ids[q.ID] = true
		if q.Name == "" || utf8.RuneCountInString(q.Name) > 100 {
			return fmt.Errorf("请填写题名（最多 100 字）")
		}
		if isIntelligenceProbe(q.Kind) || isIntelligenceProbe(q.ID) {
			if q.ID != q.Kind {
				return fmt.Errorf("内置检测步骤标识无效")
			}
			// The built-in generator owns the prompts, answers and token budget.
			q.Prompt, q.Answer, q.MaxOutputTokens = "", nil, 0
			continue
		}
		ordinary++
		if ordinary > 100 {
			return fmt.Errorf("题库最多保存 100 道题")
		}
		if strings.TrimSpace(q.Prompt) == "" || utf8.RuneCountInString(q.Prompt) > 32000 {
			return fmt.Errorf("请填写提示词（最多 32000 字）")
		}
		if q.MaxOutputTokens < 0 || q.MaxOutputTokens > 131072 {
			return fmt.Errorf("输出预算无效")
		}
		switch q.Kind {
		case "number":
			if q.Answer == nil || math.IsNaN(*q.Answer) || math.IsInf(*q.Answer, 0) {
				return fmt.Errorf("请为数字题「%s」填写参考答案", q.Name)
			}
		case "html":
			q.Answer = nil
		default:
			return fmt.Errorf("不支持的题型")
		}
	}
	if n := len(w.Selected()); n < 1 || n > 32 {
		return fmt.Errorf("每轮请选择 1 至 32 道题")
	}
	return nil
}

// Results have one historical definition anchor even when the round has several steps.
func (p *IntelligencePolicy) resultQuestion() IntelligenceQuestion {
	// A diagnostics-only round produces structured evidence, no numeric or HTML output.
	result := IntelligenceQuestion{Kind: "text"}
	for _, q := range p.Questions {
		if q.Kind == "html" {
			return q
		}
		if q.Kind == "number" && result.Kind == "text" {
			result = q
		}
	}
	return result
}
func (p *IntelligencePolicy) WorkflowAnchorKey() string {
	if p.resultQuestion().Kind == "html" {
		return "pelican"
	}
	return "candy"
}

type intelligenceWorkflowRepository interface {
	IntelligenceWorkflow(context.Context) (*IntelligenceWorkflow, error)
	SetIntelligenceWorkflow(context.Context, *IntelligenceWorkflow) error
}

func (s *ScheduledTestService) IntelligenceWorkflow(ctx context.Context) (*IntelligenceWorkflow, error) {
	r, ok := s.planRepo.(intelligenceWorkflowRepository)
	if !ok {
		return nil, fmt.Errorf("监测流程配置不可用")
	}
	return r.IntelligenceWorkflow(ctx)
}

func (s *ScheduledTestService) SetIntelligenceWorkflow(ctx context.Context, workflow *IntelligenceWorkflow) error {
	if err := workflow.Validate(); err != nil {
		return err
	}
	r, ok := s.planRepo.(intelligenceWorkflowRepository)
	if !ok {
		return fmt.Errorf("监测流程配置不可用")
	}
	return r.SetIntelligenceWorkflow(ctx, workflow)
}
