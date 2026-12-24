package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
)

// The policy is embedded in the existing plan JSON. An absent policy retains the legacy execution contract.
type IntelligencePolicy struct {
	// Clients select steps by exclusion. Questions is the server-built execution snapshot.
	DisabledQuestionIDs    []string               `json:"disabled_question_ids,omitempty"`
	Questions              []IntelligenceQuestion `json:"questions,omitempty"`
	ModelDefaultEffort     bool                   `json:"model_default_effort,omitempty"`
	Version                string                 `json:"version,omitempty"`
	CandyPrompt            string                 `json:"candy_prompt,omitempty"`
	CandyMaxOutputTokens   int                    `json:"candy_max_output_tokens,omitempty"`
	ArtworkPrompt          string                 `json:"artwork_prompt,omitempty"`
	ArtworkMaxOutputTokens int                    `json:"artwork_max_output_tokens,omitempty"`
	PauseOnAny             bool                   `json:"pause_on_any,omitempty"`
	AutoIsolate            bool                   `json:"auto_isolate"`
	IntervalMinutes        int                    `json:"interval_minutes"`
	CooldownMinutes        int                    `json:"cooldown_minutes"`
	RecoveryPasses         int                    `json:"recovery_passes"`
	// Independent timers are suspended while the matching workflow step is active.
	FingerprintProbeEnabled  bool `json:"fingerprint_probe_enabled,omitempty"`
	FingerprintIntervalHours int  `json:"fingerprint_interval_hours,omitempty"`
	CapabilityProbeEnabled   bool `json:"capability_probe_enabled,omitempty"`
	CapabilityIntervalHours  int  `json:"capability_interval_hours,omitempty"`
}
type IntelligenceTarget struct {
	AccountID int64
	Model     string
}
type IntelligenceRetestRepository interface {
	DueIntelligenceTargets(context.Context, int64, time.Time) ([]IntelligenceTarget, error)
}

type intelligenceGroupPlatformReader interface {
	IntelligenceGroupPlatform(context.Context, int64) (string, error)
}

// The standard preset owns the definition and scheduling defaults so API clients need only select groups and models.
func (s *ScheduledTestService) prepareIntelligencePolicy(ctx context.Context, p *ScheduledTestPlan) error {
	if p == nil || p.Protection.Intelligence == nil {
		return nil
	}
	cfg := p.Protection.Intelligence
	if cfg.FingerprintProbeEnabled || cfg.CapabilityProbeEnabled {
		if cfg.FingerprintIntervalHours == 0 {
			cfg.FingerprintIntervalHours = 24
		}
		if cfg.CapabilityIntervalHours == 0 {
			cfg.CapabilityIntervalHours = 168
		}
		if (cfg.FingerprintProbeEnabled && (cfg.FingerprintIntervalHours < 1 || cfg.FingerprintIntervalHours > 720)) ||
			(cfg.CapabilityProbeEnabled && (cfg.CapabilityIntervalHours < 1 || cfg.CapabilityIntervalHours > 720)) {
			return fmt.Errorf("诊断检测频率须为 1–720 小时")
		}
	}
	if cfg.IntervalMinutes == 0 {
		cfg.IntervalMinutes = 60
	}
	if cfg.CooldownMinutes == 0 {
		cfg.CooldownMinutes = 30
	}
	if cfg.RecoveryPasses == 0 {
		cfg.RecoveryPasses = 2
	}
	if cfg.IntervalMinutes < 1 || cfg.IntervalMinutes > 1440 || cfg.CooldownMinutes < 1 || cfg.CooldownMinutes > 1440 || cfg.RecoveryPasses < 1 || cfg.RecoveryPasses > 10 {
		return fmt.Errorf("巡检和隔离复测间隔须为 1–1440 分钟，恢复轮数须为 1–10")
	}
	if s.definitionRepo == nil {
		return fmt.Errorf("检测题库不可用")
	}
	workflow, err := s.IntelligenceWorkflow(ctx)
	if err != nil {
		return err
	}
	// Preserve the original candy + artwork behavior until a workflow or an opt-out is saved.
	if workflow.Revision == "" && len(cfg.DisabledQuestionIDs) == 0 {
		cfg.Questions, cfg.DisabledQuestionIDs = nil, nil
		art, err := s.definitionRepo.GetByKey(ctx, "pelican")
		if err != nil || art == nil || (p.Enabled && !art.Enabled) || art.OutputKind != "html" {
			return fmt.Errorf("请启用内置鹈鹕 HTML 检测类型")
		}
		candy, err := s.definitionRepo.GetByKey(ctx, "candy")
		if err != nil || candy == nil || (p.Enabled && !candy.Enabled) || candy.OutputKind != "number" {
			return fmt.Errorf("请启用内置糖果数字检测类型")
		}
		cfg.CandyPrompt = candy.Prompt
		cfg.CandyMaxOutputTokens = candy.MaxOutputTokens
		cfg.ArtworkPrompt = art.Prompt
		cfg.ArtworkMaxOutputTokens = art.MaxOutputTokens
		p.TestDefinitionIDs = []int64{art.ID}
	} else {
		// Site edits may prune obsolete IDs. Policy edits must match the current bank.
		disabled := len(cfg.DisabledQuestionIDs)
		if disabled > len(workflow.Questions) {
			return fmt.Errorf("关闭的检测项数量超过当前题库大小，请刷新后重试")
		}
		if err := cfg.ApplyWorkflow(workflow); err != nil {
			return err
		}
		if len(cfg.DisabledQuestionIDs) != disabled {
			return fmt.Errorf("关闭的检测项无效或重复，请刷新后重试")
		}
		anchor, err := s.definitionRepo.GetByKey(ctx, cfg.WorkflowAnchorKey())
		if err != nil || anchor == nil {
			return fmt.Errorf("监测结果类型不可用")
		}
		p.TestDefinitionIDs = []int64{anchor.ID}
	}
	p.Protection = ScheduledTestProtectionConfig{Intelligence: cfg}
	p.AutoRecover = false
	cfg.ModelDefaultEffort = p.ReasoningEffort == "default" || (p.ReasoningEffort == "" && cfg.ModelDefaultEffort)
	// Keep the historical OpenAI preset for API clients omitting effort. Other
	// providers use their native defaults, even when the group has no accounts.
	if p.ReasoningEffort == "" && !cfg.ModelDefaultEffort && len(p.GroupIDs) > 0 {
		if reader, ok := s.planRepo.(intelligenceGroupPlatformReader); ok {
			platform, err := reader.IntelligenceGroupPlatform(ctx, p.GroupIDs[0])
			if err != nil {
				return fmt.Errorf("无法读取检测分组平台")
			}
			cfg.ModelDefaultEffort = platform != PlatformOpenAI
		}
	}
	if cfg.ModelDefaultEffort {
		p.ReasoningEffort = ""
	} else if p.ReasoningEffort == "" {
		p.ReasoningEffort = "high"
	}
	if p.Name == "" {
		p.Name = "智商监测"
	}
	p.Schedule = &ScheduledTestSchedule{Timezone: "UTC", Periods: []ScheduledTestSchedulePeriod{{Start: "00:00", End: "24:00", IntervalMinutes: cfg.IntervalMinutes}}}
	p.CronExpression = "0 * * * *"
	p.MaxResults = max(p.MaxResults, 50)
	return nil
}

type IntelligenceAdminResult struct {
	ErrorMessage     string                `json:"error_message,omitempty"`
	Evidence         *IntelligenceEvidence `json:"evidence,omitempty"`
	ReviewReason     string                `json:"review_reason,omitempty"`
	ResultID         int64                 `json:"result_id"`
	AccountID        int64                 `json:"account_id"`
	AccountName      string                `json:"account_name"`
	Model            string                `json:"model"`
	Verdict          string                `json:"verdict"`
	Artwork          string                `json:"artwork"`
	RetryableArtwork bool                  `json:"retryable_artwork"`
	Reviewed         string                `json:"reviewed"`
	FinishedAt       time.Time             `json:"finished_at"`
}

// IntelligenceHoldRound identifies the most recent round that established or
// renewed an active isolation. Subsequent recovery checks do not replace it.
type IntelligenceHoldRound struct {
	ResultID     int64               `json:"result_id"`
	FinishedAt   time.Time           `json:"finished_at"`
	Checks       []IntelligenceCheck `json:"checks"`
	ArtworkVeto  bool                `json:"artwork_veto"`
	ReviewReason string              `json:"review_reason,omitempty"`
}
type IntelligenceAdminState struct {
	HoldRound   *IntelligenceHoldRound `json:"hold_round,omitempty"`
	AccountID   int64                  `json:"account_id"`
	AccountName string                 `json:"account_name"`
	Model       string                 `json:"model"`
	Blocked     bool                   `json:"blocked"`
	Passes      int                    `json:"passes"`
	Verdict     string                 `json:"verdict"`
	NextCheck   *time.Time             `json:"next_check,omitempty"`
}
type IntelligenceAdminOverview struct {
	Results               []IntelligenceAdminResult                    `json:"results"`
	States                []IntelligenceAdminState                     `json:"states"`
	Probes                []IntelligenceProbeAdminResult               `json:"probes,omitempty"`
	CapabilityComparisons map[string]*IntelligenceCapabilityComparison `json:"capability_comparisons,omitempty"`
}
type intelligenceAdminRepository interface {
	ReleaseIntelligenceHold(context.Context, int64, int64, string, int64) error
	IntelligenceOverview(context.Context, int64) (*IntelligenceAdminOverview, error)
	IntelligenceArtwork(context.Context, int64, int) (string, error)
	ReviewIntelligenceArt(context.Context, int64, int64, string, string) error
}

func (s *ScheduledTestService) IntelligenceOverview(ctx context.Context, plan int64) (*IntelligenceAdminOverview, error) {
	r, ok := s.resultRepo.(intelligenceAdminRepository)
	if !ok {
		return nil, fmt.Errorf("intelligence repository unavailable")
	}
	return r.IntelligenceOverview(ctx, plan)
}
func (s *ScheduledTestService) IntelligenceArtwork(ctx context.Context, result int64, index int) (string, error) {
	r, ok := s.resultRepo.(intelligenceAdminRepository)
	if !ok {
		return "", fmt.Errorf("intelligence repository unavailable")
	}
	return r.IntelligenceArtwork(ctx, result, index)
}
func (s *ScheduledTestService) ReviewIntelligenceArt(ctx context.Context, result, admin int64, verdict, reason string) error {
	r, ok := s.resultRepo.(intelligenceAdminRepository)
	if !ok {
		return fmt.Errorf("intelligence repository unavailable")
	}
	return r.ReviewIntelligenceArt(ctx, result, admin, verdict, reason)
}

func (s *ScheduledTestService) ReleaseIntelligenceHold(ctx context.Context, plan, account int64, model string, admin int64) error {
	r, ok := s.resultRepo.(intelligenceAdminRepository)
	if !ok {
		return fmt.Errorf("intelligence repository unavailable")
	}
	return r.ReleaseIntelligenceHold(ctx, plan, account, model, admin)
}

// SupportsIntelligenceMonitoring excludes route-only composite groups and
// TypeSafe's classification endpoint, which cannot answer free-form questions.
func SupportsIntelligenceMonitoring(platform string) bool {
	return domain.IsConcretePlatform(platform) && platform != PlatformTypeSafe
}

func (a *Account) supportsIntelligencePlatform(platform string) bool {
	mixed := platform == PlatformAnthropic || platform == PlatformGemini
	return SupportsIntelligenceMonitoring(platform) && !isPlatformFilteredForSelection(a, platform, mixed)
}

// Quality isolation still permits a targeted check. Separately disabled or
// expired accounts should never acquire an upstream monitoring request.
func (a *Account) IntelligenceMonitoringEligible(now time.Time, groups ...int64) bool {
	if a == nil || !SupportsIntelligenceMonitoring(a.Platform) || a.IsSyntheticUITest() || !a.Schedulable ||
		(a.Status != StatusActive && a.Status != StatusQualityPaused) ||
		(a.AutoPauseOnExpired && a.ExpiresAt != nil && !now.Before(*a.ExpiresAt)) ||
		(a.IsOpenAI() && !a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions)) {
		return false
	}
	// Account loaders already constrain membership. When group details are
	// present also enforce platform compatibility, including mixed Antigravity.
	if len(groups) == 0 || len(a.Groups) == 0 {
		return true
	}
	for _, g := range a.Groups {
		if g != nil && slices.Contains(groups, g.ID) && g.Status == StatusActive && a.supportsIntelligencePlatform(g.Platform) {
			return true
		}
	}
	return false
}

// SupportsIntelligenceModel checks the upstream target that would receive the
// text probe, including account aliases and native passthrough behavior.
func (a *Account) SupportsIntelligenceModel(model string) bool {
	return a.intelligenceTargetModel(model) != ""
}

func (a *Account) intelligenceTargetModel(model string) string {
	if a == nil || !SupportsIntelligenceMonitoring(a.Platform) || !IsIntelligenceTextModel(model) {
		return ""
	}
	// The Antigravity gateway resolves bare Gemini names to a concrete
	// thinking variant before applying the account's mapping.
	var target string
	switch {
	case a.Platform == PlatformAntigravity && a.Type != AccountTypeAPIKey:
		target = mapAntigravityModelForThinkingLevel(a, model, "")
	case !a.IsModelSupported(model):
		return ""
	case a.IsOpenAI():
		target = resolveOpenAIAccountUpstreamModelForRequest(a, model, false)
	case a.IsBedrock():
		target, _ = ResolveBedrockModelID(a, model)
	case a.Platform == PlatformAnthropic && a.Type == AccountTypeServiceAccount:
		var matched bool
		target, matched = a.ResolveMappedModel(model)
		if !matched {
			target = normalizeVertexAnthropicModelID(claude.NormalizeModelID(model))
		}
	default:
		target = a.GetMappedModel(model)
	}
	if !IsIntelligenceTextModel(target) || (a.IsOpenCodeGo() && IsOpenCodeUnsupportedModel(target)) {
		return ""
	}
	return target
}

// IsIntelligenceTextModel applies to both public names and resolved targets.
func IsIntelligenceTextModel(model string) bool {
	id := strings.ToLower(codexProviderQualifiedModelID(model))
	if id == "" || strings.Contains(model, "*") || isCodexDedicatedMediaModel(id) ||
		isGeminiCompatibleImageModel(id) || (strings.HasPrefix(id, "grok-") && isGrokMediaFamilyModel(id)) {
		return false
	}
	for _, prefix := range []string{
		"imagen-", "veo-", "cogview", "cogvideo", "dall-e-", "sora-", "tts-", "whisper-",
		"gpt-audio", "grok-voice", "grok-stt", "omni-moderation-",
	} {
		if strings.HasPrefix(id, prefix) {
			return false
		}
	}
	return !strings.Contains(id, "embedding") && !strings.Contains(id, "-tts") &&
		!strings.Contains(id, "-transcribe") && !strings.Contains(id, "-realtime")
}
