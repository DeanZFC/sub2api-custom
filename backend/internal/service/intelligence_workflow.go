package service

import (
	"context"
	"fmt"
	"math"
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

func (w *IntelligenceWorkflow) Validate() error {
	if len(w.Questions) > 100 {
		return fmt.Errorf("题库最多保存 100 道题")
	}
	ids := make(map[string]bool)
	for i := range w.Questions {
		q := &w.Questions[i]
		q.Name = strings.TrimSpace(q.Name)
		if !scheduledTestDefinitionKeyPattern.MatchString(q.ID) || ids[q.ID] {
			return fmt.Errorf("题目标识无效或重复")
		}
		ids[q.ID] = true
		if q.Name == "" || utf8.RuneCountInString(q.Name) > 100 || strings.TrimSpace(q.Prompt) == "" || utf8.RuneCountInString(q.Prompt) > 32000 {
			return fmt.Errorf("请填写题名（最多 100 字）和提示词（最多 32000 字）")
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
	for _, q := range p.Questions {
		if q.Kind == "html" {
			return q
		}
	}
	return p.Questions[0]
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
