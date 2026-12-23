package service

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	fingerprint "github.com/Wei-Shaw/sub2api/internal/pkg/modelfingerprint"
	"github.com/google/uuid"
)

func policyHasIndependentProbes(cfg *IntelligencePolicy) bool {
	fingerprintEnabled, _ := intelligenceProbeSettings(cfg, "fingerprint")
	capabilityEnabled, _ := intelligenceProbeSettings(cfg, "capability")
	return fingerprintEnabled || capabilityEnabled
}

type intelligenceProbeSnapshotKey struct{}

// A nil snapshot means attribution is unknown. A snapshot without a tag means
// the account was untagged at discovery, even if it is edited during the run.
type intelligenceProbeSnapshot struct {
	channelTagID *int64
}

func snapshotIntelligenceProbe(account *Account) *intelligenceProbeSnapshot {
	if account == nil {
		return nil
	}
	snapshot := &intelligenceProbeSnapshot{}
	if account.ChannelTagID != nil && *account.ChannelTagID > 0 {
		tag := *account.ChannelTagID
		snapshot.channelTagID = &tag
	}
	return snapshot
}

func (p *IntelligenceProbeRecord) countProbeRequests(r *ScheduledTestResult) {
	if r == nil || r.ExecutionInfo == nil {
		return
	}
	// Each question has its own retry history. Budget rejection before sending
	// contributes no attempt. An incorrect answer is still a successful request.
	for _, attempt := range r.ExecutionInfo.Attempts {
		p.RequestCount++
		if attempt.HTTPStatus < 200 || attempt.HTTPStatus >= 300 ||
			(attempt.FailureKind != "" && attempt.FailureKind != "quality_deferred") {
			p.FailedRequestCount++
		}
	}
}

// runIndependentIntelligenceProbes handles diagnostics whose schedules and
// results are separate from the regular isolation workflow.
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
	// This invocation only includes due accounts. Never mix its evidence with
	// a workflow run, even when both use the same plan and wall clock.
	batchID := uuid.NewString()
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
				probeCtx := context.WithValue(ctx, intelligenceProbeSnapshotKey{}, snapshotIntelligenceProbe(account))
				if kind == "capability" {
					if sample := newCapabilitySample(batchID, "independent", plan, account, model); sample != nil {
						probeCtx = context.WithValue(probeCtx, capabilitySampleKey{}, sample)
					}
				}
				record := s.runIndependentProbe(probeCtx, &probePlan, accountID, dueGroups[0], model, targetModel, kind)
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
	// Questions contains only enabled workflow steps. Never bypass an earlier
	// workflow failure by running an inline step on its independent timer.
	inline := slices.ContainsFunc(cfg.Questions, func(q IntelligenceQuestion) bool { return q.Kind == kind })
	return enabled && !inline, time.Duration(hours) * time.Hour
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

func (s *ScheduledTestRunnerService) runIndependentProbe(ctx context.Context, plan *ScheduledTestPlan, accountID, groupID int64, model, targetModel, kind string) IntelligenceProbeRecord {
	// The independent schedule owns its own budget session and account lock.
	probePlan := *plan
	probePlan.IntelligenceProbeOnly = true
	ctx = context.WithValue(ctx, scheduledTestPlanContextKey{}, &probePlan)
	ctx = context.WithValue(ctx, qualityRunKey{}, "intelligence:probe:"+uuid.NewString())
	execute := func(c context.Context, prompt, outputKind string, maxTokens int) *ScheduledTestResult {
		started := time.Now()
		accountRelease, acquired := s.acquireAccountExecution(c, accountID)
		if !acquired {
			return scheduledTestFailedAttempt(started, c.Err())
		}
		defer accountRelease()
		if !s.acquireWorker(c) {
			return scheduledTestFailedAttempt(started, c.Err())
		}
		defer s.releaseWorker()
		timeout := s.executionTimeout
		if timeout <= 0 {
			timeout = scheduledTestExecutionTimeout
		}
		testCtx, cancel := context.WithTimeout(c, timeout)
		defer cancel()
		testCtx = withAccountTestMaxOutputTokens(withScheduledTestOutputKind(testCtx, outputKind), maxTokens)
		if s.accountTestSvc == nil {
			return scheduledTestFailedAttempt(started, fmt.Errorf("account test service unavailable"))
		}
		r, err := s.accountTestSvc.RunTestBackgroundWithPromptAndReasoning(testCtx, accountID, model, prompt, plan.ReasoningEffort)
		if err != nil {
			return scheduledTestFailedAttempt(started, err)
		}
		return r
	}
	request := func(c context.Context, prompt, outputKind string, tokens int) *ScheduledTestResult {
		return s.runProbeRequest(c, plan, execute, prompt, outputKind, tokens)
	}
	record := runIntelligenceProbe(ctx, targetModel, kind, request).IntelligenceProbeRecord
	record.PlanID, record.AccountID, record.GroupID, record.Model = plan.ID, accountID, groupID, model
	return record
}

// Within an intelligence round the other request kinds are number and html.
func isIntelligenceProbeRequest(kind string) bool {
	return kind == "text" || kind == "capability"
}

// Retry the same prompt only. A complete answer is graded exactly once, even
// if it is wrong. Budget admission and cancellation stop the retry loop.
func (s *ScheduledTestRunnerService) runProbeRequest(ctx context.Context, plan *ScheduledTestPlan, execute intelligenceRequest, prompt, kind string, tokens int) *ScheduledTestResult {
	return s.runWithAutomaticRetries(ctx, plan, nil, func(c context.Context) *ScheduledTestResult {
		r := execute(c, prompt, kind, tokens)
		if r != nil && (r.Status == "success" || r.Status == "passed") && strings.TrimSpace(r.ResponseText) == "" {
			r.Status, r.ErrorMessage = "failed", "empty diagnostic response"
		}
		return r
	})
}

type intelligenceProbeOutcome struct {
	IntelligenceProbeRecord
	// Only a scored deviation or an insufficient number of correct answers
	// can trigger the same policy actions as an incorrect numeric answer.
	confirmed bool
	summary   string
}

func (s *ScheduledTestRunnerService) runOrderedProbe(ctx context.Context, plan *ScheduledTestPlan, pending *ScheduledTestResult, kind string, request intelligenceRequest) intelligenceProbeOutcome {
	target := plan.ModelID
	if kind == "fingerprint" && s.accountRepo != nil {
		// Request the public alias but score against the account's mapped model.
		if pending == nil || pending.AccountID == nil {
			return intelligenceProbeOutcome{IntelligenceProbeRecord: IntelligenceProbeRecord{Status: "unknown", Reason: "未找到检测账号"}}
		}
		lookup, cancel := context.WithTimeout(ctx, scheduledTestPersistenceTimeout)
		account, err := s.accountRepo.GetByID(lookup, *pending.AccountID)
		cancel()
		if err != nil || account == nil {
			return intelligenceProbeOutcome{IntelligenceProbeRecord: IntelligenceProbeRecord{Status: "unknown", Reason: "读取检测账号失败"}}
		}
		target = account.intelligenceTargetModel(plan.ModelID)
	}
	return runIntelligenceProbe(ctx, target, kind, request)
}

func (p intelligenceProbeOutcome) applyToStep(check *IntelligenceCheck) string {
	check.Status, check.Detail = p.Status, p.summary
	if check.Detail == "" {
		check.Detail = p.Reason
	}
	if p.confirmed {
		return "confirmed"
	}
	if p.Status == "pass" {
		return "pass"
	}
	return "unknown"
}

func (p *intelligenceProbeOutcome) applyFingerprint(analysis fingerprint.Result) {
	p.Status = "pass"
	p.confirmed = analysis.Status == "deviation"
	if p.confirmed {
		p.Status = "fail"
		p.summary = "3 份回答的行为指纹指向其他模型，参考库相对置信度达到 75%"
	}
	p.Reason = analysis.Reason
	p.Detail, _ = json.Marshal(analysis)
}

// Public evidence can reconstruct only this built-in, versioned question bank.
func intelligenceCapabilityConfig() QualityCapabilityConfig {
	return QualityCapabilityConfig{Version: 1, Samples: 3, RequiredPasses: 2, Families: []string{"candy", "state", "instructions"}}
}

func runIntelligenceProbe(ctx context.Context, targetModel, kind string, request intelligenceRequest) (record intelligenceProbeOutcome) {
	record.Kind, record.Status, record.StartedAt = kind, "unknown", time.Now().UTC()
	if snapshot, _ := ctx.Value(intelligenceProbeSnapshotKey{}).(*intelligenceProbeSnapshot); snapshot != nil {
		id := uuid.New()
		record.ProbeID = &id
		record.ChannelTagID = snapshot.channelTagID
	}
	defer func() { record.FinishedAt = time.Now().UTC() }()
	if kind == "fingerprint" {
		// An inconclusive comparison does not establish a deviation.
		record.Status = "pass"
	}
	if targetModel == "" {
		record.Reason = "account or mapped model does not support text diagnostics"
		return record
	}
	var detail capabilityProbeDetail
	if kind == "capability" {
		detail.Comparison, _ = ctx.Value(capabilitySampleKey{}).(*capabilitySample)
	}
	var protocolBound bool
	run := func(prompt, outputKind string) *ScheduledTestResult {
		r := request(ctx, prompt, outputKind, 4096)
		record.countProbeRequests(r)
		if sample := detail.Comparison; sample != nil && r != nil {
			// A change of target mid-suite invalidates comparison only.
			if r.UpstreamModel != "" && r.UpstreamModel != sample.MappedModel {
				detail.Comparison = nil
			} else if r.upstreamProtocol != "" {
				if !protocolBound {
					detail.Comparison = sample.withProtocol(r.upstreamProtocol)
					protocolBound = true
				} else if r.upstreamProtocol != sample.Protocol {
					detail.Comparison = nil
				}
			}
		}
		if ctx.Err() != nil || QualityResultDeferred(r) {
			record.Status = "unknown"
			record.Reason = "检测已取消或因预算限制推迟"
			detail.Deferred = true
			record.Detail, _ = json.Marshal(detail)
			return nil
		}
		if r == nil || (r.Status != "success" && r.Status != "passed") {
			record.Status = "fail"
			record.Reason = fmt.Sprintf("请求失败或回答为空，重试 %d 次后仍未取得回答", scheduledTestAutomaticRetries)
			detail.ExecutionFailed = true
			record.Detail, _ = json.Marshal(detail)
			return nil
		}
		return r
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
			result := run(challenge.Prompt, "text")
			if result == nil {
				return record
			}
			samples = append(samples, fingerprint.Sample{Text: result.ResponseText, ExpectedCount: challenge.ExpectedCount})
		}
		analysis, err := fingerprint.Analyze(targetModel, samples)
		if err != nil {
			record.Reason = "reference analysis failed"
			return record
		}
		record.applyFingerprint(analysis)
		return record
	}

	// Reuse the existing capability generator and family bank. Keep this fixed
	// configuration independent of user-managed scheduled test definitions.
	parsed := intelligenceCapabilityConfig()
	var seed int64
	if detail.Comparison != nil {
		seed = detail.Comparison.seed
	} else {
		var seedBytes [8]byte
		if _, err := rand.Read(seedBytes[:]); err != nil {
			record.Reason = "capability challenge randomization failed"
			return record
		}
		seed = int64(binary.LittleEndian.Uint64(seedBytes[:]))
	}
	questions := qualityCapabilityQuestions(parsed, seed)
	result := &QualityCapabilityResult{Version: parsed.Version, Seed: fmt.Sprintf("%016x", uint64(seed)), Samples: parsed.Samples, RequiredPasses: parsed.RequiredPasses, Verdict: "pending", Answers: []QualityCapabilityAnswer{}}
	for _, q := range questions {
		answerResult := run(q.Prompt, "capability")
		if answerResult == nil {
			return record
		}
		answer := QualityCapabilityAnswer{QualityCapabilityQuestion: q, Answer: answerResult.ResponseText, Verdict: "fail"}
		if qualityCapabilityAnswerMatches(q, answer.Answer) {
			answer.Verdict = "pass"
			result.Passed++
		}
		result.Answers = append(result.Answers, answer)
	}
	record.summary = fmt.Sprintf("%d 道题答对 %d 道，至少答对 %d 道通过", result.Samples, result.Passed, result.RequiredPasses)
	record.Status = "pass"
	if result.Passed < result.RequiredPasses {
		record.Status, record.confirmed = "fail", true
	}
	result.Verdict = record.Status
	detail.QualityCapabilityResult = result
	record.Detail, _ = json.Marshal(detail)
	return record
}
