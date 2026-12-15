package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/stretchr/testify/require"
)

func TestQQBotSiteImageOptionsKeepImagesRoutesAndChatQuota(t *testing.T) {
	groups := qqSetupGroups{}
	allowed := []int64{}
	for _, spec := range domain.Platforms() {
		id := int64(len(groups.groups) + 1)
		groups.groups = append(groups.groups, Group{ID: id, Name: spec.ID, Platform: spec.ID, Status: StatusActive, AllowImageGeneration: true})
		allowed = append(allowed, id)
	}
	groups.groups = append(groups.groups, Group{ID: 100, Platform: PlatformComposite, Status: StatusActive, AllowImageGeneration: true})
	allowed = append(allowed, 100)
	// These would otherwise use the supported Images route; access and the image
	// gate must still remove them from the image selector.
	groups.groups = append(groups.groups,
		Group{ID: 101, Platform: PlatformOpenAI, Status: StatusActive},
		Group{ID: 102, Platform: PlatformGrok, Status: StatusDisabled, AllowImageGeneration: true},
		Group{ID: 103, Platform: PlatformOpenAI, Status: StatusActive, AllowImageGeneration: true, IsExclusive: true},
		Group{ID: 104, Platform: PlatformGrok, Status: StatusActive, AllowImageGeneration: true, SubscriptionType: SubscriptionTypeSubscription},
		Group{ID: 105, Platform: PlatformOpenAI, Status: StatusActive, AllowImageGeneration: true},
	)
	allowed = append(allowed, 101, 102, 104)
	users := qqSetupUsers{user: &User{ID: 7, Status: StatusActive, RestrictPublicGroups: true, AllowedGroups: allowed}}
	settings := qqSetupSettings{}
	p := &qqBotSiteAI{
		users: users, groups: groups, accounts: qqSetupAccounts{},
		keys: &APIKeyService{userRepo: users, groupRepo: groups, apiKeyRepo: qqSetupKeys{keys: map[int64]*APIKey{
			11: {ID: 11, UserID: 7, Quota: 20, QuotaUsed: 5},
		}}},
		settings: &SettingService{settingRepo: settings, cfg: &config.Config{}},
		email:    &EmailService{settingRepo: settings},
	}
	options, err := p.Options(context.Background(), 7, qqbot.Config{SiteAPIKeyID: 11, SiteOwnerID: 7, ImageSiteAPIKeyID: 12, ImageSiteOwnerID: 7})
	require.NoError(t, err)
	require.Equal(t, float64(20), options.CurrentQuota)
	require.Equal(t, float64(5), options.CurrentUsed)
	platforms := []string{}
	for _, group := range options.ImageGroups {
		platforms = append(platforms, group.Platform)
		require.NotEmpty(t, group.Models)
		for _, model := range group.Models {
			require.True(t, IsGPTImageGenerationModel(model) || isGrokImageGenerationModel(model), model)
		}
	}
	require.ElementsMatch(t, []string{PlatformOpenAI, PlatformGrok, PlatformComposite}, platforms)
}

func TestQQBotSiteImageModelCandidatesKeepActualImagesAndAllowlist(t *testing.T) {
	g := Group{Platform: PlatformComposite, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{
		"gpt-image-2", "grok-imagine-image", "gemini-3-pro-image", "picture-alias", "gpt-image-route", "gpt-image-empty", "chat-model", "gpt-image-*",
	}}, ModelRoutingEnabled: true, ModelRouting: map[string][]int64{"gpt-image-route": {1}, "gpt-image-empty": {}, "chat-model": {1}}}
	accounts := []Account{{Platform: PlatformGrok, Credentials: map[string]any{"model_mapping": map[string]any{
		"picture-alias": "gpt-image-2", "blocked-picture": "gpt-image-2", "chat-model": "grok-4.7", "gpt-image-*": "gpt-image-2",
	}}}}
	models := qqBotSiteImageModelCandidates(g, accounts)
	require.Contains(t, models, "gpt-image-2")
	require.Contains(t, models, "grok-imagine-image")
	require.Contains(t, models, "gemini-3-pro-image")
	require.Contains(t, models, "picture-alias")
	require.Contains(t, models, "gpt-image-route")
	require.NotContains(t, models, "chat-model")
	require.NotContains(t, models, "blocked-picture")
	require.NotContains(t, models, "gpt-image-*")
	for _, model := range models {
		require.True(t, g.ModelAllowlist.Allows(model))
	}
	// No image defaults should be injected when the group only allows chat.
	g.ModelAllowlist.Models = []string{"grok-4.7", "claude-opus-5"}
	require.Empty(t, qqBotSiteImageModelCandidates(g, accounts))
	// The OpenAI parser rejects arbitrary public aliases before account mapping.
	g.Platform = PlatformOpenAI
	g.ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"picture-alias", "gpt-image-mapped"}}
	accounts[0].Platform = PlatformOpenAI
	accounts[0].Credentials = map[string]any{"model_mapping": map[string]any{"picture-alias": "gpt-image-2", "gpt-image-mapped": "gpt-image-2"}}
	require.Equal(t, []string{"gpt-image-mapped"}, qqBotSiteImageModelCandidates(g, accounts))
}

func TestQQBotImageGroupNeedsNoKey(t *testing.T) {
	for _, platform := range append(domain.ConcretePlatformIDs(), PlatformComposite, "unsupported-provider") {
		t.Run(platform, func(t *testing.T) {
			p := setupProvider(nil)
			group := p.groups.(qqSetupGroups).group
			group.Platform, group.AllowImageGeneration = platform, true
			p.keys.apiKeyRepo = nil // No key reads, creation limits or writes.
			p.keys.cfg.APIKeyCreate.MaxActivePerUser = 1
			user := p.users.(qqSetupUsers).user
			user.PasswordHash = "private"
			err := p.ValidateImageGroup(context.Background(), user.ID, group.ID)
			if platform != PlatformOpenAI && platform != PlatformGrok && platform != PlatformComposite {
				require.ErrorContains(t, err, "允许生图")
				return
			}
			require.NoError(t, err)
			access, err := p.keys.QQBotImageAccess(context.Background(), user.ID, group.ID)
			require.NoError(t, err)
			require.Zero(t, access.ID)
			require.Empty(t, access.Key)
			require.Equal(t, user.ID, access.User.ID)
			require.Empty(t, access.User.PasswordHash)
			require.Equal(t, group.ID, *access.GroupID)
			require.True(t, access.Group.AllowImageGeneration)
			require.Equal(t, platform, access.Group.Platform)
		})
	}
}

func TestQQBotImageRechecksGroupAndOwner(t *testing.T) {
	for _, mode := range []string{"gate-disabled", "inactive", "exclusive", "subscription", "owner-inactive", "owner-deleted", "wrong-owner", "no-group"} {
		t.Run(mode, func(t *testing.T) {
			p := setupProvider(nil)
			group := p.groups.(qqSetupGroups).group
			user := p.users.(qqSetupUsers).user
			group.AllowImageGeneration = true
			ctx := context.Background()
			owner, groupID := user.ID, group.ID
			require.NoError(t, p.ValidateImageGroup(ctx, owner, groupID))
			switch mode {
			case "gate-disabled":
				group.AllowImageGeneration = false
			case "inactive":
				group.Status = StatusDisabled
			case "exclusive":
				group.IsExclusive = true
			case "subscription":
				group.SubscriptionType = SubscriptionTypeSubscription
			case "owner-inactive":
				user.Status = StatusDisabled
			case "owner-deleted":
				now := time.Now()
				user.DeletedAt = &now
			case "wrong-owner":
				owner++
			case "no-group":
				groupID = 0
			}
			access, err := p.keys.QQBotImageAccess(ctx, owner, groupID)
			require.Error(t, err)
			require.Nil(t, access)
			require.Error(t, p.ValidateImageGroup(ctx, owner, groupID))
		})
	}
}

func TestQQBotImageUsageChargesOwnerWithoutKey(t *testing.T) {
	for _, mode := range []string{"balance", "subscription"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			p := setupProvider(nil)
			group := p.groups.(qqSetupGroups).group
			price := 0.20
			group.AllowImageGeneration, group.ImagePrice1K, group.RateMultiplier = true, &price, 0.5
			subs := &openAIRecordUsageSubRepoStub{}
			if mode == "subscription" {
				group.SubscriptionType = SubscriptionTypeSubscription
				subs.active = &UserSubscription{ID: 8, UserID: 7, GroupID: group.ID, Status: StatusActive, ExpiresAt: time.Now().Add(time.Hour)}
				p.keys.userSubRepo = subs
			}
			access, err := p.keys.QQBotImageAccess(ctx, 7, group.ID)
			require.NoError(t, err)
			ctx = WithAPIKeyUsageSnapshot(ctx, access)
			logs := &openAIRecordUsageLogRepoStub{inserted: true}
			billing := &openAIRecordUsageBillingRepoStub{}
			svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, billing, &openAIRecordUsageUserRepoStub{}, subs, nil)
			err = svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
				Result: &OpenAIForwardResult{RequestID: "qq-image", Model: "gpt-image-2", ImageCount: 1, ImageSize: "1K"},
				APIKey: access, User: access.User, Account: &Account{ID: 3, Platform: PlatformOpenAI},
				Subscription: subs.active, InboundEndpoint: "/v1/images/generations", APIKeyService: p.keys,
			})
			require.NoError(t, err)
			require.Equal(t, 1, billing.calls)
			require.Zero(t, billing.lastCmd.APIKeyID)
			require.Zero(t, billing.lastCmd.APIKeyQuotaCost)
			require.Zero(t, billing.lastCmd.APIKeyRateLimitCost)
			require.Equal(t, access.UserID, billing.lastCmd.UserID)
			if mode == "subscription" {
				require.Equal(t, 0.1, billing.lastCmd.SubscriptionCost)
				require.Equal(t, &subs.active.ID, billing.lastCmd.SubscriptionID)
				require.Zero(t, billing.lastCmd.BalanceCost)
			} else {
				require.Equal(t, 0.1, billing.lastCmd.BalanceCost)
				require.Zero(t, billing.lastCmd.SubscriptionCost)
			}
			require.Equal(t, 1, logs.calls)
			require.Equal(t, QQBotImageEndpoint, *logs.lastLog.InboundEndpoint)
			require.Equal(t, access.UserID, logs.lastLog.UserID)
			require.Equal(t, &group.ID, logs.lastLog.GroupID)
			require.Zero(t, logs.lastLog.APIKeyID)
		})
	}
}
