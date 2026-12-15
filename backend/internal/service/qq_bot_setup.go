package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"slices"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/xai"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
)

type qqBotSiteAI struct {
	keys     *APIKeyService
	groups   GroupRepository
	users    UserRepository
	accounts AccountRepository
	settings *SettingService
	email    *EmailService
	baseURL  string
}

func qqBotSiteChatProtocols(platform string) []string {
	if domain.UsesOpenAIGateway(platform) {
		return []string{"chat_completions", "responses"}
	}
	switch platform {
	case PlatformAnthropic, PlatformAntigravity, PlatformComposite:
		return []string{"chat_completions", "responses"}
	case PlatformGemini:
		return []string{"chat_completions"}
	default:
		return nil
	}
}

func qqBotSiteDefaultModelCandidates(platform string) []string {
	// The shared catalog falls back to Claude models for unknown platforms. Only
	// use it for platforms with an explicit catalog or Anthropic itself; other
	// providers get candidates from their configured models and mappings.
	switch platform {
	case PlatformAnthropic, PlatformOpenAI, PlatformGemini, PlatformAntigravity, PlatformGrok, PlatformOpenCodeGo, PlatformComposite:
		return defaultModelsListCandidateIDs(platform)
	default:
		return nil
	}
}

func qqBotSiteImageGroupSupported(g *Group) bool {
	return g != nil && g.IsActive() && g.AllowImageGeneration && (g.Platform == PlatformOpenAI || g.Platform == PlatformGrok || g.Platform == PlatformComposite)
}

func qqBotSiteImageModelCandidates(g Group, accounts []Account) []string {
	models := []string{}
	seen := map[string]bool{}
	isImageModel := func(model string) bool {
		return isOpenAIImageGenerationModel(model) || isGeminiCompatibleImageModel(model)
	}
	add := func(model string) {
		model = strings.TrimSpace(model)
		if model != "" && !strings.ContainsAny(model, "*?") && !seen[model] && g.ModelAllowlist.Allows(model) {
			seen[model] = true
			models = append(models, model)
		}
	}
	for _, model := range g.ModelAllowlist.Models {
		if isImageModel(model) {
			add(model)
		}
	}
	if g.ModelRoutingEnabled {
		for model, accountIDs := range g.ModelRouting {
			if len(accountIDs) > 0 && isImageModel(model) {
				add(model)
			}
		}
	}
	for _, account := range accounts {
		for model, upstream := range account.GetModelMapping() {
			// OpenAI Images validates the public model before account mapping;
			// arbitrary aliases only work on the Grok media route. Composite
			// aliases targeting OpenAI need an explicit Images route instead.
			grokAlias := g.Platform == PlatformGrok || (g.Platform == PlatformComposite && account.Platform == PlatformGrok)
			if isImageModel(model) || (grokAlias && isImageModel(upstream)) {
				add(model)
			}
		}
	}
	if g.Platform == PlatformOpenAI || g.Platform == PlatformComposite {
		for _, model := range openai.DefaultModelIDs() {
			if IsGPTImageGenerationModel(model) {
				add(model)
			}
		}
	}
	if g.Platform == PlatformGrok || g.Platform == PlatformComposite {
		for _, model := range xai.DefaultModelIDs() {
			if isGrokImageGenerationModel(model) {
				add(model)
			}
		}
	}
	sort.Strings(models)
	return models
}

func (p *qqBotSiteAI) Options(ctx context.Context, owner int64, c qqbot.Config) (qqbot.SiteAIOptions, error) {
	out := qqbot.SiteAIOptions{Groups: []qqbot.SiteAIGroup{}, ImageGroups: []qqbot.SiteAIGroup{}, FrontendURL: p.settings.GetFrontendURL(ctx)}
	mail, mailErr := p.email.GetSMTPConfig(ctx)
	out.EmailConfigured = mailErr == nil && mail != nil && mail.Host != "" && mail.From != ""
	user, err := p.users.GetByID(ctx, owner)
	if err != nil {
		return out, err
	}
	groups, err := p.groups.ListActive(ctx)
	if err != nil {
		return out, err
	}
	for _, g := range groups {
		protocols := qqBotSiteChatProtocols(g.Platform)
		if !g.IsActive() || len(protocols) == 0 {
			continue
		}
		if _, e := p.keys.loadBindableAPIKeyGroup(ctx, user, g.ID); e != nil {
			continue
		}
		models := []string{}
		seen := map[string]bool{}
		add := func(m string) {
			m = strings.TrimSpace(m)
			if m != "" && !strings.ContainsAny(m, "*?") && !seen[m] && g.ModelAllowlist.Allows(m) {
				seen[m] = true
				models = append(models, m)
			}
		}
		for _, m := range g.ModelAllowlist.Models {
			add(m)
		}
		if g.ModelRoutingEnabled {
			for m, accountIDs := range g.ModelRouting {
				if len(accountIDs) > 0 {
					add(m)
				}
			}
		}
		accounts, e := p.accounts.ListSchedulableByGroupID(ctx, g.ID)
		if e != nil {
			return out, e
		}
		for _, a := range accounts {
			for m := range a.GetModelMapping() {
				add(m)
			}
		}
		for _, m := range qqBotSiteDefaultModelCandidates(g.Platform) {
			add(m)
		}
		sort.Strings(models)
		out.Groups = append(out.Groups, qqbot.SiteAIGroup{ID: g.ID, Name: g.Name, Platform: g.Platform, Models: models, ChatProtocols: protocols})
		if qqBotSiteImageGroupSupported(&g) {
			out.ImageGroups = append(out.ImageGroups, qqbot.SiteAIGroup{ID: g.ID, Name: g.Name, Platform: g.Platform, Models: qqBotSiteImageModelCandidates(g, accounts), ChatProtocols: []string{}})
		}
	}
	if c.SiteAPIKeyID > 0 {
		key, e := p.managedKey(ctx, c.SiteAPIKeyID)
		out.ChatKeyStatus = qqChatKeyStatus(c, key, e)
		if e == nil && key != nil && key.UserID == c.SiteOwnerID {
			out.CanEditQuota = key.UserID == owner && (out.ChatKeyStatus == "ready" || out.ChatKeyStatus == "exhausted")
			out.CurrentQuota = key.Quota
			out.CurrentUsed = key.QuotaUsed
		}
	}
	return out, nil
}

// Cheap local status for the dashboard. No platform/model probes or option enumeration.
func (p *qqBotSiteAI) ChatKeyStatus(ctx context.Context, c qqbot.Config) string {
	if c.SiteAPIKeyID <= 0 {
		return "missing"
	}
	if p.keys == nil {
		return "unknown"
	}
	key, err := p.managedKey(ctx, c.SiteAPIKeyID)
	return qqChatKeyStatus(c, key, err)
}

// Report only a bounded health code. Reading options never creates or rotates
// a managed credential, sends a model request, or resets a spending limit.
func qqChatKeyStatus(c qqbot.Config, key *APIKey, err error) string {
	switch {
	case errors.Is(err, ErrAPIKeyNotFound) || (err == nil && key == nil):
		return "missing"
	case err != nil:
		return "unknown"
	case key.UserID != c.SiteOwnerID || key.GroupID == nil || *key.GroupID != c.SiteGroupID || c.APIKey == "" || key.Key != APIKeyStoredValue(c.APIKey):
		return "mismatch"
	case key.IsExpired() || key.Status == StatusAPIKeyExpired:
		return "expired"
	case key.IsQuotaExhausted() || key.Status == StatusAPIKeyQuotaExhausted:
		return "exhausted"
	case !key.IsActive():
		return "disabled"
	default:
		return "ready"
	}
}

// QQBotImageEndpoint distinguishes user-billed QQ images from system probes
// and requests authenticated by a persisted API key.
const QQBotImageEndpoint = "/internal/qqbot/images"

func (p *qqBotSiteAI) ValidateImageGroup(ctx context.Context, owner, groupID int64) error {
	_, err := p.keys.QQBotImageAccess(ctx, owner, groupID)
	return err
}

// QQBotImageAccess loads current permissions on both save and execution. Only
// the gateway's request-scoped billing data is needed, never a credential.
func (s *APIKeyService) QQBotImageAccess(ctx context.Context, owner, groupID int64) (*APIKey, error) {
	if owner <= 0 || groupID <= 0 {
		return nil, errors.New("请选择本站生图分组")
	}
	user, err := s.userRepo.GetByID(ctx, owner)
	if err != nil {
		return nil, err
	}
	if user == nil || user.ID != owner || !user.IsActive() || user.DeletedAt != nil {
		return nil, errors.New("本站图片 AI 的计费账号不可用")
	}
	group, err := s.loadBindableAPIKeyGroup(ctx, user, groupID)
	if err != nil {
		return nil, err
	}
	if !qqBotSiteImageGroupSupported(group) || group.ID != groupID {
		return nil, errors.New("本站图片 AI 需要启用且允许生图的 OpenAI、Grok 或合成分组")
	}
	// Use the same field projection and per-user RPM override as normal
	// gateway requests. Do not carry password or TOTP fields into the gateway.
	snapshot := s.snapshotFromAPIKey(ctx, &APIKey{
		UserID: owner, User: user, GroupID: &groupID, Group: group, Status: StatusActive,
	})
	access := s.snapshotToAPIKey("", snapshot)
	access.qqBotImage = true
	return access, nil
}

func (p *qqBotSiteAI) managedKey(ctx context.Context, id int64) (*APIKey, error) {
	if reader, ok := p.keys.apiKeyRepo.(interface {
		GetQQBotKeyByID(context.Context, int64) (*APIKey, error)
	}); ok {
		return reader.GetQQBotKeyByID(ctx, id)
	}
	return nil, errors.New("聊天连接存储未就绪")
}

func (p *qqBotSiteAI) Prepare(ctx context.Context, tx *sql.Tx, owner, groupID int64, quota float64, old qqbot.Config, expected *float64) (qqbot.SiteAIConnection, error) {
	var out qqbot.SiteAIConnection
	if groupID <= 0 || owner <= 0 {
		return out, errors.New("请选择本站分组")
	}
	user, err := p.users.GetByID(ctx, owner)
	if err != nil {
		return out, err
	}
	if user == nil || user.ID != owner || !user.IsActive() || user.DeletedAt != nil {
		return out, errors.New("本站聊天的计费账号不可用")
	}
	group, err := p.keys.loadBindableAPIKeyGroup(ctx, user, groupID)
	if err != nil {
		return out, err
	}
	protocols := qqBotSiteChatProtocols(group.Platform)
	if group.ID != groupID || !group.IsActive() || len(protocols) == 0 {
		return out, errors.New("本站 AI 需要启用且支持聊天接口的分组")
	}
	protocol := old.ChatProtocol
	if protocol == "" {
		protocol = "chat_completions"
	}
	if !slices.Contains(protocols, protocol) {
		return out, fmt.Errorf("%s 分组不支持聊天接口 %s，请选择支持的接口模式", group.Platform, protocol)
	}
	out.BaseURL = p.baseURL
	out.GroupID = groupID
	out.OwnerID = owner
	if old.AIConnection == "site" && old.SiteGroupID == groupID && old.SiteAPIKeyID > 0 {
		key, e := p.managedKey(ctx, old.SiteAPIKeyID)
		if e != nil || key == nil {
			return out, errors.New("聊天连接不存在，请在机器人设置中重新建立连接")
		}
		if key.UserID != old.SiteOwnerID || key.Key != APIKeyStoredValue(old.APIKey) || key.GroupID == nil || *key.GroupID != groupID || old.APIKey == "" {
			return out, errors.New("聊天连接与计费账号或分组不匹配")
		}
		if expected != nil {
			if tx == nil || key.UserID != owner || *expected != key.Quota {
				return out, qqbot.ErrConfigConflict
			}
			// Compare against the reviewed cap and the latest usage at write time.
			// Never zero quota_used or revive a disabled/expired credential.
			var updated int64
			err = tx.QueryRowContext(ctx, `UPDATE api_keys SET quota=$1, status='active', updated_at=NOW()
				WHERE id=$2 AND user_id=$3 AND group_id=$4 AND key=$5 AND quota=$6
				AND qq_bot_managed AND deleted_at IS NULL AND status IN ('active','quota_exhausted')
				AND (expires_at IS NULL OR expires_at>NOW()) AND ($1::numeric=0 OR $1::numeric>quota_used)
				RETURNING id`, quota, key.ID, owner, groupID, key.Key, *expected).Scan(&updated)
			if err != nil {
				return out, errors.New("聊天预算保存失败，请刷新后核对连接。新额度须大于已用金额，或设为 0 取消限制")
			}
		} else {
			if key.Status != StatusActive || key.IsExpired() || key.IsQuotaExhausted() {
				return out, errors.New("聊天连接不可用，请在机器人设置调整预算或重新建立连接")
			}
			if quota != key.Quota {
				return out, errors.New("聊天预算已变化，请刷新后重新确认")
			}
		}
		out.OwnerID = key.UserID
		out.KeyID = key.ID
		out.Key = old.APIKey
		return out, nil
	}
	if expected != nil || tx == nil {
		return out, qqbot.ErrConfigConflict
	}
	// The dedicated key and encrypted bot configuration commit in the same SQL transaction.
	// A validation failure or process crash cannot leave an active orphan key.
	if err := p.keys.checkAPIKeyCreateLimits(ctx, owner); err != nil {
		return out, err
	}
	raw, err := p.keys.GenerateKey()
	if err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, `INSERT INTO api_keys(user_id,key,name,group_id,status,quota,qq_bot_managed) VALUES($1,$2,$3,$4,$5,$6,TRUE) RETURNING id`,
		owner, APIKeyStoredValue(raw), html.EscapeString("QQ bot "+old.AppID), groupID, StatusActive, quota).Scan(&out.KeyID); err != nil {
		return out, err
	}
	out.Key = raw
	return out, nil
}
func (p *qqBotSiteAI) Retire(ctx context.Context, tx *sql.Tx, id, owner int64) error {
	// No match also covers a previously deleted key. An unrelated personal
	// key must never be removed on a stale or mismatched bot configuration.
	_, err := tx.ExecContext(ctx, `UPDATE api_keys SET key='__deleted__qq_' || id::text,
		deleted_at=NOW(), updated_at=NOW() WHERE id=$1 AND user_id=$2 AND qq_bot_managed AND deleted_at IS NULL`, id, owner)
	return err
}

func (p *qqBotSiteAI) Invalidate(ctx context.Context, key string) {
	p.keys.InvalidateAuthCacheByKey(ctx, key)
}

func qqBotInternalBaseURL(port int) string { return fmt.Sprintf("http://127.0.0.1:%d/v1", port) }
