package service

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

type IntelligenceCheck struct {
	Name   string `json:"name,omitempty"`
	Key    string `json:"key"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type IntelligenceEvidence struct {
	// Written to the diagnostic history in the same transaction as this round.
	// Never serialize private answers into the round or replay them on artwork retry.
	Probes []IntelligenceProbeRecord `json:"-"`

	Ordered         bool                `json:"ordered,omitempty"`
	NextQuestion    int                 `json:"next_question,omitempty"`
	ArtworkNames    []string            `json:"artwork_names,omitempty"`
	ArtworkHTML     []string            `json:"artwork_html,omitempty"`
	Responses       map[string]string   `json:"responses,omitempty"`
	Checks          []IntelligenceCheck `json:"checks"`
	PolicyVersion   string              `json:"policy_version"`
	AutoVerdict     string              `json:"auto_verdict"`
	ArtworkAttempts int                 `json:"artwork_attempts,omitempty"`
	ArtworkRetryAt  *time.Time          `json:"artwork_retry_at,omitempty"`
	Artwork         string              `json:"artwork"`
	Consecutive429  int                 `json:"consecutive_429"`
	CandyHTTPStatus int                 `json:"candy_http_status"`
	// A nil response marks historical rounds without a saved candy response.
	CandyResponseText *string `json:"candy_response_text,omitempty"`
	CandyErrorMessage string  `json:"candy_error_message,omitempty"`
}

func (e *IntelligenceEvidence) FinalVerdict(review string) string {
	if e == nil {
		return "unknown"
	}
	if e.Artwork == "default" && (review == "fail" || review == "veto" || review == "rejected") {
		return "confirmed"
	}
	if e.AutoVerdict == "pass" && e.Artwork != "default" && e.Artwork != "not_selected" {
		return "unknown"
	}
	return e.AutoVerdict
}

type intelligenceHistoryRepository interface {
	PreviousIntelligence429(context.Context, *ScheduledTestResult, string) (int, error)
}

func isIntelligenceAccountTest(ctx context.Context) bool {
	plan, _ := ctx.Value(scheduledTestPlanContextKey{}).(*ScheduledTestPlan)
	return plan != nil && plan.Protection.Intelligence != nil
}

func emptyIntelligenceEvidence(version string) *IntelligenceEvidence {
	return &IntelligenceEvidence{
		PolicyVersion: version,
		Artwork:       "skipped",
		AutoVerdict:   "unknown",
		Checks: []IntelligenceCheck{
			{"", "candy", "unknown", "未取得可判定的答案"},
			{"", "http_429", "unknown", "请求未完成"},
		},
	}
}

func (p *IntelligencePolicy) emptyEvidence() *IntelligenceEvidence {
	e := emptyIntelligenceEvidence(p.Version)
	if len(p.Questions) == 0 {
		return e
	}
	e.Ordered = true
	e.Checks = nil
	e.Artwork = "not_selected"
	for _, q := range p.Questions {
		e.Checks = append(e.Checks, IntelligenceCheck{Key: q.ID, Name: q.Name, Status: "skipped"})
		if q.Kind == "html" {
			e.Artwork = "skipped"
		}
	}
	return e
}

func retryableIntelligenceArtwork(result *ScheduledTestResult, version string) bool {
	if result == nil || result.ExecutionInfo == nil || result.ExecutionInfo.Intelligence == nil {
		return false
	}
	ev := result.ExecutionInfo.Intelligence
	return ev.PolicyVersion == version && ev.Artwork == "missing" && (ev.AutoVerdict == "pass" || ev.Ordered)
}

type intelligenceRequest func(context.Context, string, string, int) *ScheduledTestResult

func intelligenceEffortRejected(r *ScheduledTestResult) bool {
	if r == nil || r.Status != "failed" || r.ExecutionInfo == nil || len(r.ExecutionInfo.Attempts) == 0 {
		return false
	}
	attempts := r.ExecutionInfo.Attempts
	switch attempts[len(attempts)-1].HTTPStatus {
	case 400, 422:
		msg := strings.ToLower(r.ErrorMessage)
		return strings.Contains(msg, "reasoning.effort") || strings.Contains(msg, "reasoning_effort") || strings.Contains(msg, "reasoning effort")
	}
	return false
}

func (s *ScheduledTestRunnerService) runIntelligence(ctx context.Context, plan *ScheduledTestPlan, pending *ScheduledTestResult, pelican string, execute intelligenceRequest) *ScheduledTestResult {
	started := time.Now()
	policy := plan.Protection.Intelligence
	e := policy.emptyEvidence()
	info := newScheduledTestExecutionInfo()
	var effortError string
	// Each transport attempt uses the same account-test budget and accounting
	// as a scheduled test. Only the designated candy outcome contributes to 429.
	request := func(c context.Context, prompt, kind string, tokens int) *ScheduledTestResult {
		if c.Err() != nil || info.FailureKind == "quality_deferred" {
			return nil
		}
		var r *ScheduledTestResult
		if isIntelligenceProbeRequest(kind) {
			r = s.runProbeRequest(c, plan, execute, prompt, kind, tokens)
		} else {
			r = execute(c, prompt, kind, tokens)
		}
		if plan.ReasoningEffort != "" && intelligenceEffortRejected(r) {
			effortError = fmt.Sprintf("上游拒绝推理强度 %q，请更换档位或使用模型默认档位", plan.ReasoningEffort)
			r.ErrorMessage = effortError
		}
		if r != nil && r.ExecutionInfo != nil {
			info = mergeScheduledTestExecution(info, r.ExecutionInfo)
		}
		return r
	}
	retry := retryableIntelligenceArtwork(pending, e.PolicyVersion)
	if retry {
		prev := *pending.ExecutionInfo.Intelligence
		prev.Probes = nil
		prev.Checks = slices.Clone(prev.Checks)
		prev.ArtworkNames, prev.ArtworkHTML = slices.Clone(prev.ArtworkNames), slices.Clone(prev.ArtworkHTML)
		prev.Responses = maps.Clone(prev.Responses)
		e = &prev
	}
	out := &ScheduledTestResult{Status: "success", StartedAt: started}
	artwork := func(prompt string, budget int) {
		e.Artwork = "missing"
		art := request(ctx, prompt, "html", budget)
		e.ArtworkRetryAt = nil
		if effortError != "" {
			e.Artwork = "skipped"
			out.ErrorMessage = effortError
			return
		}
		if ctx.Err() == nil && art != nil && !QualityResultDeferred(art) {
			e.ArtworkAttempts++
		}
		if art != nil && art.Status == "success" && art.OutputHTML != "" {
			e.Artwork = "default"
			out.OutputHTML = art.OutputHTML
		} else {
			out.Status = "failed"
			out.ErrorMessage = "作品生成失败，待补测"
			if e.ArtworkAttempts < 3 {
				next := time.Now().Add(5 * time.Minute)
				if e.ArtworkAttempts >= 2 {
					next = time.Now().Add(15 * time.Minute)
				}
				for _, until := range []*time.Time{info.NextCheckAt, info.RetryAfter} {
					if until != nil && until.After(next) {
						next = *until
					}
				}
				e.ArtworkRetryAt = &next
			}
		}
	}
	if e.Ordered {
		s.runOrderedQuestions(ctx, plan, pending, e, out, request, artwork)
	} else {
		if !retry {
			s.intelligenceChecks(ctx, plan, pending, e, request)
		}
		if e.AutoVerdict == "pass" {
			budget := accountTestOutputTokenLimit(ctx)
			if policy.ArtworkPrompt != "" {
				pelican, budget = policy.ArtworkPrompt, policy.ArtworkMaxOutputTokens
			}
			artwork(strings.ReplaceAll(pelican, "摩托车", "自行车"), budget)
		}
	}
	if effortError != "" {
		e.AutoVerdict = "unknown"
		out.Status, out.ErrorMessage = "failed", effortError
	} else if e.AutoVerdict == "unknown" && out.ErrorMessage == "" {
		out.Status, out.ErrorMessage = "failed", "本轮证据不足"
	}
	if ctx.Err() != nil {
		out.Status, out.ErrorMessage = "failed", ctx.Err().Error()
		out.OutputHTML, out.OutputNumeric = "", nil
		if (!e.Ordered && e.AutoVerdict == "pass") || e.Artwork == "missing" {
			e.Artwork = "missing"
		} else {
			cancelled := policy.emptyEvidence()
			cancelled.CandyResponseText, cancelled.CandyErrorMessage, cancelled.CandyHTTPStatus = e.CandyResponseText, e.CandyErrorMessage, e.CandyHTTPStatus
			e = cancelled
		}
	}
	out.FinishedAt = time.Now()
	out.LatencyMs = out.FinishedAt.Sub(started).Milliseconds()
	info.Intelligence = e
	out.ExecutionInfo = info
	return out
}

func (s *ScheduledTestRunnerService) intelligenceChecks(ctx context.Context, plan *ScheduledTestPlan, pending *ScheduledTestResult, e *IntelligenceEvidence, request intelligenceRequest) {
	var candy *ScheduledTestResult
	if policy := plan.Protection.Intelligence; policy.CandyPrompt != "" {
		candy = request(ctx, policy.CandyPrompt, "number", policy.CandyMaxOutputTokens)
	} else if s.scheduledSvc != nil && s.scheduledSvc.definitionRepo != nil {
		def, err := s.scheduledSvc.definitionRepo.GetByKey(ctx, "candy")
		if err == nil && def != nil && def.Enabled && def.OutputKind == "number" {
			// Only one logical request per round; configured compatibility retries
			// inside the transport are reduced to the final upstream HTTP status.
			candy = request(ctx, def.Prompt, "number", def.MaxOutputTokens)
		}
	}
	s.gradeIntelligenceNumber(ctx, pending, e, candy, 21)
}

func (s *ScheduledTestRunnerService) gradeIntelligenceNumber(ctx context.Context, pending *ScheduledTestResult, e *IntelligenceEvidence, candy *ScheduledTestResult, expected float64) {
	if candy == nil {
		return
	}
	e.CandyResponseText = &candy.ResponseText
	e.CandyErrorMessage = candy.ErrorMessage
	if QualityResultDeferred(candy) {
		return
	}
	if candy.ExecutionInfo != nil && len(candy.ExecutionInfo.Attempts) > 0 {
		e.CandyHTTPStatus = candy.ExecutionInfo.Attempts[len(candy.ExecutionInfo.Attempts)-1].HTTPStatus
	}
	if e.CandyHTTPStatus == 429 {
		if pending == nil || s.scheduledSvc == nil {
			return
		}
		repo, ok := s.scheduledSvc.resultRepo.(intelligenceHistoryRepository)
		if !ok {
			return
		}
		prev, err := repo.PreviousIntelligence429(ctx, pending, e.PolicyVersion)
		if err != nil {
			return
		}
		e.Consecutive429 = min(3, prev+1)
		e.Checks[1].Detail = fmt.Sprintf("连续限流 %d/3", e.Consecutive429)
		if e.Consecutive429 == 3 {
			e.Checks[1].Status = "fail"
			e.AutoVerdict = "confirmed"
		} else {
			e.AutoVerdict = "suspect"
		}
		return
	}
	if e.CandyHTTPStatus < 200 || e.CandyHTTPStatus >= 300 {
		return
	}
	if candy.Status != "success" && (candy.ExecutionInfo == nil || !candy.ExecutionInfo.OutputContractFailed) {
		return
	}
	e.Checks[1].Status, e.Checks[1].Detail = "pass", "本轮请求成功，连续限流 0/3"
	if candy.Status != "success" || candy.OutputNumeric == nil {
		if strings.TrimSpace(candy.ResponseText) == "" {
			e.Checks[0].Detail = "响应正文为空，未取得可评分的数字"
		} else {
			e.Checks[0].Detail = "未能从响应正文中提取明确的数字答案"
		}
		return
	}
	if *candy.OutputNumeric == expected {
		e.Checks[0].Status, e.Checks[0].Detail = "pass", fmt.Sprintf("答案为 %g", expected)
		e.AutoVerdict = "pass"
	} else {
		e.Checks[0].Status, e.Checks[0].Detail = "fail", fmt.Sprintf("回答 %g，参考答案 %g", *candy.OutputNumeric, expected)
		e.AutoVerdict = "confirmed"
	}
}

func (s *ScheduledTestRunnerService) runOrderedQuestions(ctx context.Context, plan *ScheduledTestPlan, pending *ScheduledTestResult, e *IntelligenceEvidence, out *ScheduledTestResult, request intelligenceRequest, artwork func(string, int)) {
	questions := plan.Protection.Intelligence.Questions
	for i := e.NextQuestion; i < len(questions); i++ {
		q := questions[i]
		check := &e.Checks[i]
		e.NextQuestion = i
		if isIntelligenceProbe(q.Kind) {
			probe := s.runOrderedProbe(ctx, plan, pending, q.Kind, request)
			if ctx.Err() != nil {
				return
			}
			e.AutoVerdict = probe.applyToStep(check)
			if !probe.StartedAt.IsZero() {
				e.Probes = append(e.Probes, probe.IntelligenceProbeRecord)
			}
			if e.AutoVerdict == "unknown" {
				out.Status, out.ErrorMessage = "failed", q.Name+" · "+check.Detail
			}
			if e.AutoVerdict != "pass" {
				return
			}
			continue
		}
		if q.Kind == "html" {
			artwork(q.Prompt, q.MaxOutputTokens)
			if e.Artwork != "default" {
				check.Status, check.Detail = "unknown", out.ErrorMessage
				e.AutoVerdict = "unknown"
				return
			}
			e.ArtworkNames = append(e.ArtworkNames, q.Name)
			e.ArtworkHTML = append(e.ArtworkHTML, out.OutputHTML)
			e.ArtworkAttempts = 0 // A later artwork has its own retry budget.
			check.Status, check.Detail = "pass", ""
			continue
		}
		number := request(ctx, q.Prompt, "number", q.MaxOutputTokens)
		scored := emptyIntelligenceEvidence(e.PolicyVersion)
		s.gradeIntelligenceNumber(ctx, pending, scored, number, *q.Answer)
		check.Status, check.Detail = scored.Checks[0].Status, scored.Checks[0].Detail
		e.CandyHTTPStatus, e.Consecutive429 = scored.CandyHTTPStatus, scored.Consecutive429
		e.AutoVerdict = scored.AutoVerdict
		if number != nil {
			if e.Responses == nil {
				e.Responses = make(map[string]string)
			}
			e.Responses[q.ID] = number.ResponseText
			if number.ErrorMessage != "" {
				check.Detail += " · " + number.ErrorMessage
			}
			if e.Artwork == "not_selected" {
				out.OutputNumeric = number.OutputNumeric
			}
		}
		if scored.CandyHTTPStatus == 429 {
			e.Checks = append(e.Checks, scored.Checks[1])
		}
		if scored.AutoVerdict != "pass" {
			return
		}
	}
	e.NextQuestion = len(questions)
	e.AutoVerdict = "pass"
}
