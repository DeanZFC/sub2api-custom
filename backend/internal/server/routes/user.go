package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterUserRoutes 注册用户相关路由（需要认证）
func RegisterUserRoutes(
	v1 *gin.RouterGroup,
	h *handler.Handlers,
	jwtAuth middleware.JWTAuthMiddleware,
	auditLog middleware.AuditLogMiddleware,
	settingService *service.SettingService,
	panelRateLimiter *middleware.PanelRateLimiter,
	panelKeyAuth ...gin.HandlerFunc,
) {
	authenticated := v1.Group("")
	authenticated.Use(gin.HandlerFunc(jwtAuth))
	authenticated.Use(middleware.BackendModeUserGuard(settingService))
	// 面板全局按用户限流：防止单个账号高频刷接口打爆数据库
	authenticated.Use(panelRateLimiter.Global())
	// 用户管理面变更类操作入审计（含 TOTP 启用/禁用、step-up 验证、密码修改等安全事件）
	authenticated.Use(gin.HandlerFunc(auditLog))
	{
		if h.QQBot != nil {
			activities := authenticated.Group("/activities", panelRateLimiter.Heavy())
			activities.GET("", h.QQBot.SiteActivities)
			activities.GET("/rankings", h.QQBot.SiteRankings)
			activities.POST("/checkin", h.QQBot.SiteCheckin)
			activities.POST("/lottery", h.QQBot.SiteLottery)
			activities.POST("/claim", h.QQBot.SiteClaim)

			bot := authenticated.Group("/user/qqbot")
			bot.GET("/binding", h.QQBot.Binding)
			bot.POST("/binding-code", panelRateLimiter.Heavy(), h.QQBot.CreateBindingCode)
			bot.POST("/binding-confirm", h.QQBot.ConfirmBinding)
		}
		// 用户接口
		user := authenticated.Group("/user")
		{
			user.GET("/profile", h.User.GetProfile)
			if direct := h.DirectAccess; direct != nil {
				user.GET("/direct-access", direct.State)
				user.POST("/direct-access", panelRateLimiter.Heavy(), direct.Submit)
				user.POST("/direct-access/:id/withdraw", panelRateLimiter.Heavy(), direct.Withdraw)
			}
			if h.MCPOAuth != nil {
				user.GET("/mcp/config", h.MCPOAuth.ConnectionConfig)
				user.GET("/mcp/grants", h.MCPOAuth.ListGrants)
				user.DELETE("/mcp/grants/:id", h.MCPOAuth.RevokeGrant)
				user.GET("/mcp/authorize", h.MCPOAuth.Preview)
				user.POST("/mcp/authorize", h.MCPOAuth.Decide)
			}
			user.PUT("/password", h.User.ChangePassword)
			user.PUT("", h.User.UpdateProfile)
			user.GET("/aff", h.User.GetAffiliate)
			user.POST("/aff/transfer", h.User.TransferAffiliateQuota)
			user.POST("/account-bindings/email/send-code", h.User.SendEmailBindingCode)
			user.POST("/account-bindings/email", h.User.BindEmailIdentity)
			user.DELETE("/account-bindings/:provider", h.User.UnbindIdentity)
			user.POST("/auth-identities/bind/start", h.User.StartIdentityBinding)
			user.GET("/api-keys/:id/usage/daily", panelRateLimiter.Heavy(), h.Usage.GetMyAPIKeyDailyUsage)
			user.GET("/platform-quotas", h.User.GetMyPlatformQuotas)
			user.GET("/intelligence/directory", h.User.IntelligenceDirectory)
			user.GET("/intelligence/groups", h.User.IntelligenceGroups)
			intelGroup := user.Group("/intelligence/groups/:group")
			intelGroup.GET("/rounds", h.User.IntelligenceRounds)
			intelGroup.GET("/probes", h.User.IntelligenceProbes)
			intelGroup.GET("/rounds/:run", h.User.IntelligenceRoundDetail)
			user.GET("/test-results", h.User.ListTestResults)
			user.GET("/test-results/:id/history", h.User.ListTestResultHistory)
			user.GET("/test-votes", h.User.ListTestVotes)
			user.POST("/test-results/:id/vote", h.User.VoteTestResult)

			// 通知邮箱管理
			notifyEmail := user.Group("/notify-email")
			{
				notifyEmail.POST("/send-code", h.User.SendNotifyEmailCode)
				notifyEmail.POST("/verify", h.User.VerifyNotifyEmail)
				notifyEmail.PUT("/toggle", h.User.ToggleNotifyEmail)
				notifyEmail.DELETE("", h.User.RemoveNotifyEmail)
			}

			// TOTP 双因素认证
			totp := user.Group("/totp")
			{
				totp.GET("/status", h.Totp.GetStatus)
				totp.GET("/verification-method", h.Totp.GetVerificationMethod)
				totp.POST("/send-code", h.Totp.SendVerifyCode)
				totp.POST("/setup", h.Totp.InitiateSetup)
				totp.POST("/enable", h.Totp.Enable)
				totp.POST("/disable", h.Totp.Disable)
				// 敏感操作二次验证：授予当前会话一段时间的 step-up 权限
				totp.POST("/step-up", h.Totp.StepUp)
			}

			passkeys := user.Group("/passkeys")
			{
				passkeys.GET("", h.Passkey.List)
				passkeys.POST("/register/begin", h.Passkey.BeginRegistration)
				passkeys.POST("/register/finish", h.Passkey.FinishRegistration)
				passkeys.PATCH("/:id", h.Passkey.Rename)
				passkeys.DELETE("/:id", h.Passkey.Delete)
			}
		}

		// API Key管理
		keys := authenticated.Group("/keys")
		{
			keys.GET("", h.APIKey.List)
			keys.GET("/:id", h.APIKey.GetByID)
			keys.POST("", panelRateLimiter.Heavy(), h.Totp.RequireKeyStepUp, h.APIKey.Create)
			keys.POST("/:id/regenerate", panelRateLimiter.Heavy(), h.Totp.RequireKeyStepUp, h.APIKey.Regenerate)
			keys.PUT("/:id", h.APIKey.Update)
			keys.DELETE("/:id", h.APIKey.Delete)
		}

		if h.BatchImage != nil && len(panelKeyAuth) > 0 {
			batches := authenticated.Group("/key-image-batches/:key_id")
			batches.Use(panelKeyAuth[0])
			batches.Use(func(c *gin.Context) {
				ctx := service.WithUpstreamErrorMessage(c.Request.Context(), settingService.GetUpstreamErrorMessage(c.Request.Context()))
				c.Request = c.Request.WithContext(ctx)
				c.Next()
			})
			batches.POST("", panelRateLimiter.Heavy(), h.BatchImage.Submit)
			batches.GET("", h.BatchImage.List)
			batches.GET("/models", h.BatchImage.Models)
			batches.GET("/:id", h.BatchImage.Get)
			batches.GET("/:id/items", h.BatchImage.Items)
			batches.GET("/:id/items/:custom_id/content", h.BatchImage.ItemContent)
			batches.GET("/:id/download", h.BatchImage.Download)
			batches.POST("/:id/cancel", h.BatchImage.Cancel)
			batches.DELETE("/:id", h.BatchImage.DeleteRecord)
			batches.DELETE("/:id/outputs", h.BatchImage.DeleteOutputs)
		}

		// 用户可用分组（非管理员接口）
		groups := authenticated.Group("/groups")
		{
			groups.GET("/available", h.APIKey.GetAvailableGroups)
			groups.GET("/rates", h.APIKey.GetUserGroupRates)
		}

		// 用户可用渠道（非管理员接口）
		channels := authenticated.Group("/channels")
		{
			channels.GET("/available", h.AvailableChannel.List)
		}

		// 使用记录（聚合统计属重查询，叠加更严格的按用户限流）
		usage := authenticated.Group("/usage")
		usage.Use(panelRateLimiter.Heavy())
		{
			usage.GET("", h.Usage.List)
			usage.GET("/keys", h.Usage.BillingKeys)
			usage.GET("/sync", h.Usage.Sync)
			usage.GET("/export", h.Usage.ExportCSV)
			usage.GET("/retention", h.Usage.Retention)
			usage.GET("/errors", h.Usage.ListErrors)
			usage.GET("/errors/:id", h.Usage.GetErrorDetail)
			usage.GET("/:id", h.Usage.GetByID)
			usage.GET("/stats", h.Usage.Stats)
			// User dashboard endpoints
			usage.GET("/dashboard/stats", h.Usage.DashboardStats)
			usage.GET("/dashboard/trend", h.Usage.DashboardTrend)
			usage.GET("/dashboard/models", h.Usage.DashboardModels)
			usage.GET("/dashboard/snapshot-v2", h.Usage.DashboardSnapshotV2)
			usage.POST("/dashboard/api-keys-usage", h.Usage.DashboardAPIKeysUsage)
		}

		// 公告（用户可见）
		announcements := authenticated.Group("/announcements")
		{
			announcements.GET("", h.Announcement.List)
			announcements.POST("/:id/read", h.Announcement.MarkRead)
		}

		// 卡密兑换
		redeem := authenticated.Group("/redeem")
		{
			redeem.POST("", h.Redeem.Redeem)
			redeem.GET("/history", h.Redeem.GetHistory)
		}

		// 用户订阅
		subscriptions := authenticated.Group("/subscriptions")
		{
			subscriptions.GET("", h.Subscription.List)
			subscriptions.GET("/active", h.Subscription.GetActive)
			subscriptions.GET("/progress", h.Subscription.GetProgress)
			subscriptions.GET("/summary", h.Subscription.GetSummary)
		}

		// 渠道监控（用户只读）
		monitors := authenticated.Group("/channel-monitors")
		{
			monitors.GET("", h.ChannelMonitor.List)
			monitors.GET("/:id/status", h.ChannelMonitor.GetStatus)
		}

		// V2 passive views require feature on + mode=v2.
		monitorV2 := authenticated.Group("/channel-monitor-v2")
		monitorV2.Use(panelRateLimiter.Heavy())
		monitorV2.Use(channelMonitorModeV2Guard(settingService))
		{
			monitorV2.GET("/dimensions", h.ChannelMonitorV2.Dimensions)
			monitorV2.GET("/snapshot", h.ChannelMonitorV2.Snapshot)
			monitorV2.GET("/models", h.ChannelMonitorV2.Models)
			monitorV2.GET("/matrix", h.ChannelMonitorV2.Matrix)
			monitorV2.GET("/errors", h.ChannelMonitorV2.Errors)
			monitorV2.GET("/users", h.ChannelMonitorV2.Users)
		}
	}
}
