package service

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
)

func ProvideQQBotService(db *sql.DB, encryptor SecretEncryptor, cfg *config.Config, invalidator APIKeyAuthCacheInvalidator, billing *BillingCacheService, email *EmailService, settings *SettingService, users UserRepository, monitor *ChannelMonitorV2Service, groups GroupRepository, channels ChannelRepository, channelService *ChannelService, priceResolver *ModelPricingResolver, billingService *BillingService, keys *APIKeyService, accounts AccountRepository, payments *PaymentService, usage *UsageService) *qqbot.Service {
	s := qqbot.New(db, encryptor, cfg.Totp.EncryptionKeyConfigured, func(ctx context.Context, user int64) {
		if invalidator != nil {
			invalidator.InvalidateAuthCacheByUserID(ctx, user)
		}
		if billing != nil {
			_ = billing.InvalidateUserBalance(ctx, user)
		}
	})
	s.SetAssistantSearch(func(ctx context.Context, query string) ([]qqbot.AssistantSource, error) {
		manager := getWebSearchManager()
		if manager == nil || settings == nil || !settings.IsWebSearchEmulationEnabled(ctx) {
			return nil, nil
		}
		resp, _, err := manager.SearchWithBestProvider(ctx, websearch.SearchRequest{Query: query, MaxResults: 5})
		if err != nil || resp == nil {
			return nil, err
		}
		var sources []qqbot.AssistantSource
		for _, r := range resp.Results {
			sources = append(sources, qqbot.AssistantSource{Title: r.Title, URL: r.URL, Text: r.Snippet, Age: r.PageAge})
		}
		return sources, nil
	})
	s.SetBindingEmailDelivery(&qqBotBindingEmail{email: email, settings: settings, users: users})
	status := &qqBotChannelStatus{monitor: monitor, settings: settings, groups: groups}
	s.SetChannelStatusProvider(status)
	renderer := newScheduledTestReviewRenderer()
	s.SetChannelStatusRenderer(renderer)
	s.SetUsageRecordsRenderer(renderer)
	s.SetUsageRecordsProvider(&qqBotUsageRecords{usage: usage})
	s.SetHealthSnapshotProvider(status)
	s.SetModelPriceProvider(&qqBotModelPrices{groups: groups, users: users, channels: channelService, billing: billingService, resolver: priceResolver})
	s.SetPriceSnapshotProvider(&qqBotPriceSource{channels: channels, groups: groups})
	s.SetSiteAIProvider(&qqBotSiteAI{keys: keys, groups: groups, users: users, accounts: accounts, settings: settings, email: email, baseURL: qqBotInternalBaseURL(cfg.Server.Port)})
	s.SetRechargeProvider(&qqBotRecharge{payments: payments, settings: settings})
	s.Start()
	return s
}

type qqBotBindingEmail struct {
	email    *EmailService
	settings *SettingService
	users    UserRepository
}

func (d *qqBotBindingEmail) FrontendURL(ctx context.Context) string {
	return d.settings.GetFrontendURL(ctx)
}

func (d *qqBotBindingEmail) LookupAccount(ctx context.Context, address string) (int64, string, error) {
	u, err := d.users.GetByEmail(ctx, address)
	if err != nil {
		return 0, "", err
	}
	if u == nil || !u.IsActive() || u.DeletedAt != nil {
		return 0, "", ErrUserNotFound
	}
	return u.ID, u.Email, nil
}

func (d *qqBotBindingEmail) SendEmail(ctx context.Context, to, subject, body string) error {
	return d.email.SendEmail(ctx, to, subject, body)
}
