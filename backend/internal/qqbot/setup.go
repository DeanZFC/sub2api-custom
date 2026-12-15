package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type setupContextKey struct{}

func managedSetupAllowed(ctx context.Context) bool {
	ok, _ := ctx.Value(setupContextKey{}).(bool)
	return ok
}

type SiteAIGroup struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Platform      string   `json:"platform"`
	Models        []string `json:"models"`
	ChatProtocols []string `json:"chat_protocols"`
}
type SiteAIOptions struct {
	CanEditQuota    bool          `json:"can_edit_quota"`
	ChatKeyStatus   string        `json:"chat_key_status,omitempty"`
	Groups          []SiteAIGroup `json:"groups"`
	ImageGroups     []SiteAIGroup `json:"image_groups"`
	FrontendURL     string        `json:"frontend_url"`
	EmailConfigured bool          `json:"email_configured"`
	CurrentQuota    float64       `json:"current_quota"`
	CurrentUsed     float64       `json:"current_used"`
}
type SiteAIConnection struct {
	BaseURL, Key            string
	KeyID, OwnerID, GroupID int64
	Created                 bool
}
type SiteAIProvider interface {
	Options(context.Context, int64, Config) (SiteAIOptions, error)
	Prepare(context.Context, *sql.Tx, int64, int64, float64, Config, *float64) (SiteAIConnection, error)
}

// External providers may provision outside the SQL transaction and need
// compensating cleanup. The built-in provider always uses the transaction.
type externalSiteKeys interface {
	Revoke(context.Context, int64, int64) error
}

// Local providers retire the old key in the same transaction as the new
// configuration. A failed save must keep the old connection usable.
type transactionalSiteKeys interface {
	Retire(context.Context, *sql.Tx, int64, int64) error
	Invalidate(context.Context, string)
}

// SiteImageAIProvider is optional so existing chat-only providers remain valid.
type SiteImageAIProvider interface {
	ValidateImageGroup(ctx context.Context, owner, groupID int64) error
}

func imageConnectionMetadataOmitted(c Config) bool {
	return c.ImageAIConnection == "" && c.ImageSiteAPIKeyID == 0 && c.ImageSiteGroupID == 0 && c.ImageSiteOwnerID == 0
}

func preserveImageConnectionMetadata(c *Config, old Config) {
	c.ImageAIConnection, c.ImageSiteAPIKeyID, c.ImageSiteGroupID, c.ImageSiteOwnerID = old.ImageAIConnection, old.ImageSiteAPIKeyID, old.ImageSiteGroupID, old.ImageSiteOwnerID
}

func managedImageCredentialsChanged(old, next Config) bool {
	return old.ImageAIConnection == "site" && (old.ImageBaseURL != next.ImageBaseURL || (next.ImageAPIKey != "" && old.ImageAPIKey != next.ImageAPIKey) || next.ClearImageAPIKey)
}

func (s *Service) SetSiteAIProvider(p SiteAIProvider) { s.siteAI = p }
func (s *Service) SetupOptions(ctx context.Context, owner int64) (SiteAIOptions, error) {
	if s.siteAI == nil {
		return SiteAIOptions{}, errors.New("本站 AI 服务尚未就绪")
	}
	c, err := s.Config(ctx)
	if err != nil {
		return SiteAIOptions{}, err
	}
	return s.siteAI.Options(ctx, owner, c)
}

type SetupRequest struct {
	Config            Config            `json:"config"`
	Versions          map[string]string `json:"versions"`
	Sections          []string          `json:"sections"`
	RegenerateSiteKey bool              `json:"regenerate_site_key"`
	ExpectedSiteQuota *float64          `json:"expected_site_quota,omitempty"`
	SiteQuota         float64           `json:"site_quota"`
}

// Turning off chat in the wizard must work even when its existing managed
// key is unavailable. Keep the stored connection intact and do not provision
// a replacement. Any other change still goes through normal setup validation.
func onlyDisablesSiteChat(old, next Config, regenerate bool) bool {
	if regenerate || old.AIConnection != "site" || old.ChatDisabled || !next.ChatDisabled {
		return false
	}
	old.ChatDisabled = true
	old.APIKey, old.FallbackAPIKey = "", ""
	return sectionVersion(old, "chat") == sectionVersion(next, "chat")
}

// SaveSetup merges selected modules under the existing global configuration lock.
// The enable switch commits with its prerequisites; secrets never return to clients.
func (s *Service) SaveSetup(ctx context.Context, owner int64, req SetupRequest) (Config, error) {
	if len(req.Sections) == 0 || len(req.Sections) > len(configSections) {
		return Config{}, errors.New("请选择需要保存的配置模块")
	}
	// The database stores eight decimal places. A smaller positive cap could
	// otherwise round down to zero, which means unlimited spending.
	if math.IsNaN(req.SiteQuota) || math.IsInf(req.SiteQuota, 0) || req.SiteQuota < 0 || req.SiteQuota > 1000000 || math.Round(req.SiteQuota*1e8)/1e8 != req.SiteQuota {
		return Config{}, errors.New("聊天预算须在 0～1000000 USD 之间，最多 8 位小数")
	}
	ctx = context.WithValue(ctx, setupContextKey{}, true)
	var created []SiteAIConnection
	var previous Config
	managed, transactional := s.siteAI.(transactionalSiteKeys)
	external, _ := s.siteAI.(externalSiteKeys)
	var retired []SiteAIConnection
	var needsActivation bool
	result, err := s.saveConfigTransaction(ctx, func(tx *sql.Tx, old Config) (Config, error) {
		previous = old
		needsActivation = !old.Enabled
		next := old
		seen := map[string]bool{}
		for _, section := range req.Sections {
			if _, ok := configSections[section]; !ok || seen[section] {
				return old, errors.New("配置模块无效或重复")
			}
			seen[section] = true
			if req.Versions[section] == "" || req.Versions[section] != sectionVersion(old, section) {
				return old, ErrConfigConflict
			}
			var err error
			draft := req.Config
			if section == "images" && imageConnectionMetadataOmitted(draft) {
				preserveImageConnectionMetadata(&draft, old)
			}
			next, err = mergeConfigSection(next, draft, section)
			if err != nil {
				return old, err
			}
		}
		if req.ExpectedSiteQuota != nil {
			if !seen["chat"] || old.AIConnection != "site" || next.AIConnection != "site" || old.SiteAPIKeyID <= 0 ||
				req.RegenerateSiteKey || next.SiteGroupID != old.SiteGroupID || old.SiteOwnerID != owner {
				return old, errors.New("只有当前连接的计费管理员可以直接修改聊天预算")
			}
		}
		if seen["chat"] && (req.ExpectedSiteQuota != nil || !onlyDisablesSiteChat(old, next, req.RegenerateSiteKey)) {
			if req.Config.AIConnection == "site" {
				if s.siteAI == nil || owner <= 0 {
					return old, errors.New("本站 AI 服务尚未就绪")
				}
				if !s.encryptionReady {
					return old, errors.New("请先配置固定 TOTP_ENCRYPTION_KEY")
				}
				if old.AIConnection == "site" && old.SiteGroupID == next.SiteGroupID && old.SiteGroupID > 0 && old.SiteAPIKeyID <= 0 && !req.RegenerateSiteKey {
					return old, errors.New("聊天连接不存在，请在连接维护中选择重建并确认预算")
				}
				provision := old
				provision.AppID = next.AppID
				provision.ChatProtocol = next.ChatProtocol
				if req.RegenerateSiteKey {
					provision.SiteAPIKeyID = 0
				}
				conn, e := s.siteAI.Prepare(ctx, tx, owner, req.Config.SiteGroupID, req.SiteQuota, provision, req.ExpectedSiteQuota)
				if e != nil {
					return old, e
				}
				if conn.Created && !transactional && external != nil {
					created = append(created, conn)
				}
				next.BaseURL, next.APIKey = conn.BaseURL, conn.Key
				next.ClearAPIKey = false
				next.SiteAPIKeyID, next.SiteGroupID, next.SiteOwnerID = conn.KeyID, conn.GroupID, conn.OwnerID
			} else {
				next.AIConnection = "external"
				next.SiteAPIKeyID = 0
				next.SiteGroupID = 0
				next.SiteOwnerID = 0
				// Changing providers must never carry the previous site's credential.
				if old.AIConnection == "site" && strings.TrimSpace(next.APIKey) == "" {
					return old, errors.New("切换外部服务须填写该服务的 API Key")
				}
			}
		}
		if seen["images"] {
			switch next.ImageAIConnection {
			case "site":
				// Legacy clients that omit the source cannot change the billing
				// identity or migrate an existing dedicated key.
				if imageConnectionMetadataOmitted(req.Config) {
					if managedImageCredentialsChanged(old, next) {
						return old, errors.New("本站图片 AI 凭据由快速配置管理，请通过本站图片 AI 连接入口修改")
					}
					break
				}
				provider, ok := s.siteAI.(SiteImageAIProvider)
				if !ok || owner <= 0 {
					return old, errors.New("本站图片 AI 服务尚未就绪")
				}
				if e := provider.ValidateImageGroup(ctx, owner, next.ImageSiteGroupID); e != nil {
					return old, e
				}
				// Bind only the authenticated operator and selected group. Clear
				// any previous secret before the generic config merge restores it.
				next.ImageSiteOwnerID, next.ImageSiteAPIKeyID = owner, 0
				next.ImageBaseURL, next.ImageAPIKey = "", ""
				next.ClearImageAPIKey = true
			case "reuse_chat":
				next.ImageBaseURL, next.ImageAPIKey = "", ""
				next.ClearImageAPIKey = true
				next.ImageSiteAPIKeyID, next.ImageSiteGroupID, next.ImageSiteOwnerID = 0, 0, 0
			case "external":
				if old.ImageAIConnection == "site" && (strings.TrimSpace(next.ImageAPIKey) == "" || next.ImageAPIKey == old.ImageAPIKey) {
					return old, errors.New("切换外部图片服务须填写该服务的 API Key")
				}
				next.ImageSiteAPIKeyID, next.ImageSiteGroupID, next.ImageSiteOwnerID = 0, 0, 0
			}
		}
		seenKeys := map[int64]bool{}
		for _, conn := range []SiteAIConnection{{KeyID: old.SiteAPIKeyID, OwnerID: old.SiteOwnerID, Key: old.APIKey}, {KeyID: old.ImageSiteAPIKeyID, OwnerID: old.ImageSiteOwnerID, Key: old.ImageAPIKey}} {
			if conn.KeyID <= 0 || seenKeys[conn.KeyID] || conn.KeyID == next.SiteAPIKeyID || conn.KeyID == next.ImageSiteAPIKeyID {
				continue
			}
			seenKeys[conn.KeyID] = true
			if !transactional && external == nil {
				return old, errors.New("旧连接无法撤销，请核对机器人服务配置")
			}
			if transactional {
				if err := managed.Retire(ctx, tx, conn.KeyID, conn.OwnerID); err != nil {
					return old, errors.New("旧聊天或图片连接撤销失败，配置未更改")
				}
			}
			retired = append(retired, conn)
		}
		if seen["groups"] {
			reconcileRemovedGroups(&next)
		}
		return next, nil
	}, "", func(tx *sql.Tx, c Config) error {
		if c.Enabled && needsActivation {
			if err := validateSetupActivation(ctx, tx, c); err != nil {
				return err
			}
		}
		// Include dependent scope changes in history, not just requested modules.
		history := []ConfigChange{}
		if _, err := readActivityConfig(ctx, tx, configHistoryKey, &history); err != nil {
			return err
		}
		for section := range configSections {
			if sectionVersion(previous, section) != sectionVersion(c, section) {
				history = append([]ConfigChange{{At: time.Now(), Section: section, Before: publicSection(previous, section), After: publicSection(c, section)}}, history...)
			}
		}
		if len(history) > 30 {
			history = history[:30]
		}
		raw, err := json.Marshal(history)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,NOW()) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=NOW()`, configHistoryKey, string(raw))
		return err
	})
	if err != nil && len(created) > 0 {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		for _, conn := range created {
			if e := external.Revoke(cleanup, conn.KeyID, conn.OwnerID); e != nil {
				err = fmt.Errorf("%w。新建连接清理失败，请联系管理员核对机器人连接", err)
			}
		}
	}
	if err == nil && s.siteAI != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if transactional && req.ExpectedSiteQuota != nil {
			managed.Invalidate(cleanup, previous.APIKey)
		}
		for _, conn := range retired {
			if transactional {
				managed.Invalidate(cleanup, conn.Key)
				continue
			}
			if e := external.Revoke(cleanup, conn.KeyID, conn.OwnerID); e != nil {
				warning := "配置已保存，旧连接撤销失败，请联系管理员核对机器人连接"
				if result.SetupWarning != "" {
					result.SetupWarning += "；"
				}
				result.SetupWarning += warning
			}
		}
	}
	return result, err
}
func reconcileRemovedGroups(c *Config) {
	filter := func(ids []string) []string {
		out := []string{}
		for _, id := range ids {
			if c.allows(id) {
				out = append(out, id)
			}
		}
		return out
	}
	c.Autonomous.Groups = filter(c.Autonomous.Groups)
	c.Moderation.Groups = filter(c.Moderation.Groups)
	// Preserve explicit notification scope; never turn a removed last group into all groups.
	if len(c.PriceNotifications.Groups) > 0 {
		c.PriceNotifications.Groups = filter(c.PriceNotifications.Groups)
		if len(c.PriceNotifications.Groups) == 0 {
			c.PriceNotifications.Enabled = false
		}
	}
	if len(c.HealthNotifications.Groups) > 0 {
		c.HealthNotifications.Groups = filter(c.HealthNotifications.Groups)
		if len(c.HealthNotifications.Groups) == 0 {
			c.HealthNotifications.Enabled = false
		}
	}
	policies := []GroupPolicy{}
	for _, p := range c.GroupPolicies {
		if c.allows(p.GroupID) {
			policies = append(policies, p)
		}
	}
	c.GroupPolicies = policies
	exemptions := []ModerationExemption{}
	for _, e := range c.Moderation.Exemptions {
		if c.allows(e.GroupID) {
			exemptions = append(exemptions, e)
		}
	}
	c.Moderation.Exemptions = exemptions
	if !c.Autonomous.InheritGroups && len(c.Autonomous.Groups) == 0 {
		c.Autonomous.Enabled = false
	}
	if !c.Moderation.InheritGroups && len(c.Moderation.Groups) == 0 {
		c.Moderation.Enabled = false
	}
}
