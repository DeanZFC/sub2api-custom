package service

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	fingerprint "github.com/Wei-Shaw/sub2api/internal/pkg/modelfingerprint"
	"github.com/google/uuid"
)

func policyHasIndependentProbes(cfg *IntelligencePolicy) bool {
	return cfg != nil && (cfg.FingerprintProbeEnabled || cfg.CapabilityProbeEnabled)
}

// runIndependentIntelligenceProbes handles diagnostics whose schedules and
// results are separate from the regular isolation workflow. Only a confirmed
// reference deviation counts as a failed fingerprint.
func (s *ScheduledTestRunnerService) runIndependentIntelligenceProbes(ctx context.Context, plan *ScheduledTestPlan) {
	if plan == nil || !policyHasIndependentProbes(plan.Protection.Intelligence) || (plan.IntelligenceRetest && !plan.IntelligenceProbesDue) || s.scheduledSvc == nil {
		return
	}
	cfg := plan.Protection.Intelligence
	writer, writable := s.scheduledSvc.resultRepo.(IntelligenceProbeResultWriter)
	reader, readable := s.scheduledSvc.resultRepo.(IntelligenceProbeLatestReader)
	if !writable || !readable || s.accountRepo == nil {
		return
	}
	started := time.Now().UTC()
	lookupCtx, cancel := context.WithTimeout(ctx, scheduledTestPersistenceTimeout)
	ids, err := s.resolveTargetAccounts(lookupCtx, plan)
	cancel()
	if err != nil || len(ids) == 0 {
		return
	}
	ids = scheduledTestUniqueAccountIDs(ids)
	lookupCtx, cancel = context.WithTimeout(ctx, scheduledTestPersistenceTimeout)
	accounts, err := s.accountRepo.GetByIDs(lookupCtx, ids)
	cancel()
	if err != nil {
		return
	}
	byID := make(map[int64]*Account, len(accounts))
	for _, account := range accounts {
		if account != nil {
			byID[account.ID] = account
		}
	}
	for _, model := range plan.SelectedModelIDs() {
		if ctx.Err() != nil {
			return
		}
		if model == "" {
			continue
		}
		for _, accountID := range ids {
			if ctx.Err() != nil {
				return
			}
			if plan.ExcludesAccount(accountID) {
				continue
			}
			account := byID[accountID]
			if account == nil || !account.IntelligenceMonitoringEligible(started, plan.GroupIDs...) {
				continue
			}
			groupIDs := intelligenceProbeGroupIDs(account, plan)
			if len(groupIDs) == 0 {
				continue
			}
			for _, kind := range []string{"fingerprint", "capability"} {
				enabled, interval := intelligenceProbeSettings(cfg, kind)
				if !enabled {
					continue
				}
				dueGroups := make([]int64, 0, len(groupIDs))
				for _, groupID := range groupIDs {
					qctx, qcancel := context.WithTimeout(ctx, scheduledTestPersistenceTimeout)
					last, found, qerr := reader.LatestIntelligenceProbeAt(qctx, plan.ID, accountID, groupID, model, kind)
					qcancel()
					if qerr == nil && (!found || !started.Before(last.Add(interval))) {
						dueGroups = append(dueGroups, groupID)
					}
				}
				if len(dueGroups) == 0 {
					continue
				}
				if !s.beginAccountRun(plan.ID, accountID, nil, model) {
					continue
				}
				// The configured model can be a public alias. Requests use that
				// alias so the account's normal mapping applies, while reference
				// scoring must compare against the resolved upstream target.
				targetModel := account.intelligenceTargetModel(model)
				probePlan := *plan
				probePlan.GroupIDs = dueGroups
				record := s.runIndependentProbe(ctx, &probePlan, accountID, dueGroups[0], model, targetModel, kind)
				// Losing the plan lease or stopping the runner is not a sample.
				if ctx.Err() != nil {
					s.endAccountRun(plan.ID, accountID, nil, model)
					return
				}
				for _, groupID := range dueGroups {
					projected := record
					projected.GroupID = groupID
					s.persistIndependentProbe(ctx, writer, projected)
				}
				s.endAccountRun(plan.ID, accountID, nil, model)
			}
		}
	}
}

func (s *ScheduledTestRunnerService) persistIndependentProbe(ctx context.Context, writer IntelligenceProbeResultWriter, record IntelligenceProbeRecord) {
	if err := writer.RecordIntelligenceProbe(ctx, record); err != nil {
		persistCtx, persistCancel := scheduledTestPersistenceContext()
		if persistErr := writer.RecordIntelligenceProbe(persistCtx, record); persistErr != nil {
			logger.LegacyPrintf("service.scheduled_test_runner", "plan=%d account=%d model=%s probe=%s persistence error: %v", record.PlanID, record.AccountID, record.Model, record.Kind, persistErr)
		}
		persistCancel()
	}
}

func intelligenceProbeSettings(cfg *IntelligencePolicy, kind string) (bool, time.Duration) {
	if cfg == nil {
		return false, 0
	}
	enabled, hours, fallback := cfg.CapabilityProbeEnabled, cfg.CapabilityIntervalHours, 168
	if kind == "fingerprint" {
		enabled, hours, fallback = cfg.FingerprintProbeEnabled, cfg.FingerprintIntervalHours, 24
	}
	if hours <= 0 {
		hours = fallback
	}
	return enabled, time.Duration(hours) * time.Hour
}

func intelligenceProbeGroupID(account *Account, plan *ScheduledTestPlan) int64 {
	ids := intelligenceProbeGroupIDs(account, plan)
	if len(ids) > 0 {
		return ids[0]
	}
	return 0
}

func intelligenceProbeGroupIDs(account *Account, plan *ScheduledTestPlan) []int64 {
	if account == nil || plan == nil {
		return nil
	}
	result := make([]int64, 0, len(plan.GroupIDs))
	for _, id := range plan.GroupIDs {
		if !containsAccountGroup(account, id) {
			continue
		}
		if len(account.Groups) == 0 {
			result = append(result, id)
			continue
		}
		for _, group := range account.Groups {
			if group != nil && group.ID == id && group.Status == StatusActive && account.supportsIntelligencePlatform(group.Platform) {
				result = append(result, id)
				break
			}
		}
	}
	return result
}

func containsAccountGroup(account *Account, groupID int64) bool {
	if account == nil {
		return false
	}
	for _, id := range account.GroupIDs {
		if id == groupID {
			return true
		}
	}
	for _, binding := range account.AccountGroups {
		if binding.GroupID == groupID {
			return true
		}
	}
	return false
}

func (s *ScheduledTestRunnerService) runIndependentProbe(ctx context.Context, plan *ScheduledTestPlan, accountID, groupID int64, model, targetModel, kind string) (record IntelligenceProbeRecord) {
	started := time.Now().UTC()
	record = IntelligenceProbeRecord{PlanID: plan.ID, AccountID: accountID, GroupID: groupID, Model: model, Kind: kind, Status: "unknown", StartedAt: started, FinishedAt: started}
	defer func() { record.FinishedAt = time.Now().UTC() }()
	if kind == "fingerprint" {
		// Keep the reason and raw detector verdict for administrators even
		// when a request failed or the evidence was inconclusive.
		record.Status = "pass"
	}
	if targetModel == "" {
		record.Reason = "account or mapped model does not support text diagnostics"
		return record
	}
	if s.accountTestSvc == nil {
		record.Reason = "account test service unavailable"
		return record
	}
	// Even when attached to a regular round, probes need the intelligence
	// account guards, usage attribution and a separate non-retest budget ID.
	probePlan := *plan
	probePlan.IntelligenceProbeOnly = true
	ctx = context.WithValue(ctx, scheduledTestPlanContextKey{}, &probePlan)
	ctx = context.WithValue(ctx, qualityRunKey{}, "intelligence:probe:"+uuid.NewString())
	run := func(prompt, outputKind string, maxTokens int) (*ScheduledTestResult, error) {
		accountRelease, acquired := s.acquireAccountExecution(ctx, accountID)
		if !acquired {
			return nil, ctx.Err()
		}
		defer accountRelease()
		if !s.acquireWorker(ctx) {
			return nil, ctx.Err()
		}
		defer s.releaseWorker()
		timeout := s.executionTimeout
		if timeout <= 0 {
			timeout = scheduledTestExecutionTimeout
		}
		testCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		testCtx = withAccountTestMaxOutputTokens(withScheduledTestOutputKind(testCtx, outputKind), maxTokens)
		return s.accountTestSvc.RunTestBackgroundWithPromptAndReasoning(testCtx, accountID, model, prompt, plan.ReasoningEffort)
	}
	if kind == "fingerprint" {
		if !fingerprint.KnownReferenceModel(targetModel) {
			record.Reason = "target model is not present in the pinned reference bank"
			return record
		}
		challenges, err := fingerprint.Generate()
		if err != nil {
			record.Reason = "fingerprint challenge generation failed"
			return record
		}
		samples := make([]fingerprint.Sample, 0, len(challenges))
		for _, challenge := range challenges {
			result, err := run(challenge.Prompt, "text", 4096)
			if err != nil || result == nil || result.Status != "success" {
				record.Reason = "one or more fingerprint challenge requests failed"
				return record
			}
			if strings.TrimSpace(result.ResponseText) == "" {
				record.Reason = "one or more fingerprint challenge requests returned an empty answer"
				return record
			}
			samples = append(samples, fingerprint.Sample{Text: result.ResponseText, ExpectedCount: challenge.ExpectedCount})
		}
		analysis, err := fingerprint.Analyze(targetModel, samples)
		if err != nil {
			record.Reason = "reference analysis failed"
			return record
		}
		if analysis.Status == "deviation" {
			record.Status = "fail"
		}
		record.Reason = analysis.Reason
		record.Detail, _ = json.Marshal(analysis)
		return record
	}

	// Reuse the existing capability generator and family bank. Keep this fixed
	// configuration independent of user-managed scheduled test definitions.
	parsed := QualityCapabilityConfig{Version: 1, Samples: 3, RequiredPasses: 2, Families: []string{"candy", "state", "instructions"}}
	var seedBytes [8]byte
	if _, err := rand.Read(seedBytes[:]); err != nil {
		record.Reason = "capability challenge randomization failed"
		return record
	}
	seed := int64(binary.LittleEndian.Uint64(seedBytes[:]))
	questions := qualityCapabilityQuestions(parsed, seed)
	result := &QualityCapabilityResult{Version: parsed.Version, Seed: fmt.Sprintf("%016x", uint64(seed)), Samples: parsed.Samples, RequiredPasses: parsed.RequiredPasses, Verdict: "pending", Answers: []QualityCapabilityAnswer{}}
	for _, q := range questions {
		answerResult, err := run(q.Prompt, "capability", 4096)
		answer := QualityCapabilityAnswer{QualityCapabilityQuestion: q, Verdict: "unknown"}
		if err != nil || answerResult == nil || answerResult.Status != "success" {
			result.Answers = append(result.Answers, answer)
			record.Reason = "one or more capability challenge requests failed"
			break
		}
		answer.Answer = answerResult.ResponseText
		if strings.TrimSpace(answer.Answer) == "" {
			result.Answers = append(result.Answers, answer)
			record.Reason = "one or more capability challenge requests returned an empty answer"
			break
		}
		answer.Verdict = "fail"
		if qualityCapabilityAnswerMatches(q, answer.Answer) {
			answer.Verdict = "pass"
			result.Passed++
		}
		result.Answers = append(result.Answers, answer)
	}
	if record.Reason == "" {
		if result.Passed >= result.RequiredPasses {
			result.Verdict, record.Status = "pass", "pass"
		} else {
			result.Verdict, record.Status = "fail", "fail"
		}
	}
	if detail, err := json.Marshal(result); err == nil {
		record.Detail = detail
	}
	return record
}
