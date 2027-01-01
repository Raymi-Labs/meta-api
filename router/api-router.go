package router

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"

	// Import oauth package to register providers via init()
	_ "github.com/QuantumNous/new-api/oauth"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

func SetApiRouter(router *gin.Engine) {
	// Register separately from gzip: each synthetic SSE frame must flush immediately.
	router.GET("/api/route-probe", middleware.RouteTag("api"), middleware.RouteProbeRateLimit(false), controller.RouteProbe)
	router.GET("/api/route-probe/stream", middleware.RouteTag("api"), middleware.RouteProbeRateLimit(true), controller.RouteProbeStream)
	apiRouter := router.Group("/api")
	apiRouter.Use(middleware.RouteTag("api"))
	apiRouter.Use(gzip.Gzip(gzip.DefaultCompression))
	apiRouter.Use(middleware.BodyStorageCleanup()) // 清理请求体存储
	apiRouter.Use(middleware.GlobalAPIRateLimit())
	setInviteTierRouter(apiRouter)
	SetupTicketRouter(apiRouter)
	anonymousRequestBodyLimit := middleware.AnonymousRequestBodyLimit()
	{
		apiRouter.GET("/setup", controller.GetSetup)
		apiRouter.POST("/setup", anonymousRequestBodyLimit, controller.PostSetup)
		apiRouter.GET("/status", controller.GetStatus)
		apiRouter.GET("/uptime/status", controller.GetUptimeKumaStatus)
		apiRouter.GET("/monitor/channels", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetChannelMonitor)
		apiRouter.GET("/health/groups", middleware.UserAuth(), controller.GetGroupHealth)
		apiRouter.GET("/health/models", middleware.UserAuth(), controller.GetModelHealthSummaries)
		apiRouter.GET("/models", middleware.UserAuth(), controller.DashboardListModels)
		apiRouter.GET("/status/test", middleware.RequireAnyAdminAccess(), controller.TestStatus)
		apiRouter.GET("/status/update", middleware.RequireAnyAdminAccess(), controller.CheckUpdate)
		apiRouter.GET("/notice", controller.GetNotice)
		apiRouter.GET("/user-agreement", controller.GetUserAgreement)
		apiRouter.GET("/privacy-policy", controller.GetPrivacyPolicy)
		apiRouter.GET("/about", controller.GetAbout)
		//apiRouter.GET("/midjourney", controller.GetMidjourney)
		apiRouter.GET("/home_page_content", controller.GetHomePageContent)
		// Meta Pulse integrations are isolated from the relay and dashboard auth.
		// The benefit receiver is service-signed; the forum SSO start endpoint
		// derives identity from the existing new-api session.
		pulseBenefitRoute := apiRouter.Group("/internal/pulse/benefits")
		{
			pulseBenefitRoute.POST("/grant", middleware.PulseServiceAuth(), middleware.PulseBenefitRateLimit(), controller.GrantPulseBenefit)
			pulseBenefitRoute.POST("/query", middleware.PulseBenefitQueryAuth(), middleware.PulseBenefitRateLimit(), controller.QueryPulseBenefit)
			pulseBenefitRoute.GET("/query/:source_ref", middleware.PulseBenefitQueryAuth(), middleware.PulseBenefitRateLimit(), controller.QueryPulseBenefit)
			pulseBenefitRoute.POST("/rollback", middleware.PulseRollbackAuth(), middleware.PulseBenefitRateLimit(), controller.RollbackPulseBenefit)
		}
		apiRouter.GET("/internal/pulse/usage/yesterday", middleware.PulseUsageAuth(), middleware.PulseBenefitRateLimit(), controller.PulseYesterdayUsage)
		apiRouter.POST("/internal/pulse/usage/daily", middleware.PulseUsageAuth(), middleware.PulseBenefitRateLimit(), controller.PulseDailyUsage)
		apiRouter.GET("/forum/sso/start", middleware.CriticalRateLimit(), controller.ForumSSOStart)

		apiRouter.POST("/usage/public_token", middleware.PublicTokenUsageRateLimit(), controller.GetPublicTokenUsage)
		apiRouter.POST("/usage/public_token/batch", middleware.PublicTokenUsageRateLimit(), controller.GetPublicTokenBatchUsage)
		apiRouter.POST("/usage/public_token/stats", middleware.PublicTokenUsageRateLimit(), controller.GetPublicTokenStats)
		apiRouter.POST("/usage/public_token/stats/batch", middleware.PublicTokenUsageRateLimit(), controller.GetPublicTokenBatchStats)
		apiRouter.POST("/usage/public_token/logs", middleware.PublicTokenUsageRateLimit(), controller.GetPublicTokenLogs)
		apiRouter.GET("/pricing/exchange-rate", controller.GetOfficialPriceExchangeRate)
		apiRouter.GET("/pricing", middleware.TryUserAuth(), controller.GetPricing)
		apiRouter.POST("/image-playground/session", middleware.UserAuth(), controller.CreateImagePlaygroundSession)
		perfMetricsRoute := apiRouter.Group("/perf-metrics")
		perfMetricsRoute.Use(middleware.TryUserAuth())
		{
			perfMetricsRoute.GET("/summary", controller.GetPerfMetricsSummary)
			perfMetricsRoute.GET("", controller.GetPerfMetrics)
		}
		apiRouter.GET("/verification", middleware.EmailVerificationRateLimit(), middleware.TurnstileCheck(), middleware.TryUserAuth(), controller.SendEmailVerification)
		apiRouter.GET("/reset_password", middleware.CriticalRateLimit(), middleware.TurnstileCheck(), controller.SendPasswordResetEmail)
		apiRouter.POST("/user/reset", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.ResetPassword)
		// OAuth routes - specific routes must come before :provider wildcard
		apiRouter.GET("/oauth/state", middleware.CriticalRateLimit(), middleware.OAuthStateTurnstileCheck(), controller.GenerateOAuthCode)
		apiRouter.GET("/desktop-auth/capabilities", controller.DesktopLoginCapabilities)
		apiRouter.POST("/desktop-auth/start", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.StartDesktopLogin)
		apiRouter.GET("/desktop-auth/info", middleware.CriticalRateLimit(), controller.DesktopLoginInfo)
		apiRouter.POST("/desktop-auth/approve", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.ApproveDesktopLogin)
		apiRouter.POST("/desktop-auth/exchange", middleware.DesktopLoginPollRateLimit(), anonymousRequestBodyLimit, controller.ExchangeDesktopLogin)
		apiRouter.GET("/oauth/email/bind", middleware.CriticalRateLimit(), middleware.UserAuth(), controller.EmailBind)
		apiRouter.POST("/oauth/email/bind", middleware.CriticalRateLimit(), middleware.UserAuth(), anonymousRequestBodyLimit, controller.EmailBind)
		// Non-standard OAuth (WeChat, Telegram) - keep original routes
		apiRouter.GET("/oauth/wechat", middleware.CriticalRateLimit(), middleware.TurnstileCheck(), controller.WeChatAuth)
		apiRouter.GET("/oauth/wechat/bind", middleware.CriticalRateLimit(), controller.WeChatBind)
		apiRouter.POST("/oauth/wechat/bind", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.WeChatBind)
		apiRouter.GET("/oauth/telegram/login", middleware.CriticalRateLimit(), controller.TelegramLogin)
		apiRouter.GET("/oauth/telegram/bind", middleware.CriticalRateLimit(), controller.TelegramBind)
		// Standard OAuth providers (GitHub, Discord, OIDC, LinuxDO) - unified route
		apiRouter.GET("/oauth/:provider", middleware.CriticalRateLimit(), controller.HandleOAuth)
		apiRouter.GET("/ratio_config", middleware.CriticalRateLimit(), controller.GetRatioConfig)

		apiRouter.POST("/stripe/webhook", anonymousRequestBodyLimit, controller.StripeWebhook)
		apiRouter.POST("/creem/webhook", anonymousRequestBodyLimit, controller.CreemWebhook)
		apiRouter.POST("/waffo/webhook", anonymousRequestBodyLimit, controller.WaffoWebhook)
		// apiRouter.POST("/waffo-pancake/webhook", controller.WaffoPancakeWebhook)

		// Universal secure verification routes
		apiRouter.POST("/verify", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.UniversalVerify)

		userRoute := apiRouter.Group("/user")
		{
			userRoute.POST("/register", middleware.RegisterRateLimit(), anonymousRequestBodyLimit, middleware.RegisterTurnstileCheck(), controller.Register)
			userRoute.POST("/login", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.Login)
			userRoute.POST("/login/2fa", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.Verify2FALogin)
			userRoute.POST("/passkey/login/begin", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.PasskeyLoginBegin)
			userRoute.POST("/passkey/login/finish", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.PasskeyLoginFinish)
			//userRoute.POST("/tokenlog", middleware.CriticalRateLimit(), controller.TokenLog)
			userRoute.GET("/logout", controller.Logout)
			userRoute.POST("/epay/notify", anonymousRequestBodyLimit, controller.EpayNotify)
			userRoute.GET("/epay/notify", controller.EpayNotify)
			userRoute.POST("/epay/return", controller.EpayReturn)
			userRoute.GET("/epay/return", controller.EpayReturn)
			userRoute.GET("/groups", controller.GetUserGroups)

			selfRoute := userRoute.Group("/")
			selfRoute.Use(middleware.UserAuth())
			{
				selfRoute.GET("/self/groups", controller.GetUserGroups)
				selfRoute.GET("/self", controller.GetSelf)
				selfRoute.GET("/payment-records/self", controller.GetUserPaymentRecords)
				selfRoute.GET("/invoices/eligible-orders", controller.GetEligibleInvoiceOrders)
				selfRoute.POST("/invoices", controller.CreateInvoiceRequest)
				selfRoute.GET("/invoices/self", controller.GetUserInvoiceRequests)
				selfRoute.GET("/invoices/self/:id/file", controller.DownloadUserInvoiceFile)
				selfRoute.GET("/invoices/self/:id", controller.GetUserInvoiceRequestDetail)
				selfRoute.GET("/models", controller.GetUserModels)
				selfRoute.GET("/retirement_notices", controller.MyRetirementNotices)
				selfRoute.GET("/service-tiers", middleware.CriticalRateLimit(), controller.GetUserServiceTiers)
				selfRoute.PUT("/self", controller.UpdateSelf)
				selfRoute.DELETE("/self", controller.DeleteSelf)
				selfRoute.GET("/token", controller.GenerateAccessToken)
				selfRoute.GET("/passkey", controller.PasskeyStatus)
				selfRoute.POST("/passkey/register/begin", controller.PasskeyRegisterBegin)
				selfRoute.POST("/passkey/register/finish", controller.PasskeyRegisterFinish)
				selfRoute.POST("/passkey/verify/begin", controller.PasskeyVerifyBegin)
				selfRoute.POST("/passkey/verify/finish", controller.PasskeyVerifyFinish)
				selfRoute.DELETE("/passkey", controller.PasskeyDelete)
				selfRoute.GET("/aff", controller.GetAffCode)
				selfRoute.GET("/invite-promotion/self", controller.GetSelfInvitePromotion)
				selfRoute.PUT("/aff", controller.SetAffCode)
				selfRoute.GET("/invite-recharge-commissions/self", controller.GetSelfInviteRechargeCommissions)
				selfRoute.GET("/topup/info", controller.GetTopUpInfo)
				selfRoute.GET("/topup/self", controller.GetUserTopUps)
				selfRoute.POST("/redeem", middleware.CriticalRateLimit(), controller.Redeem)
				selfRoute.POST("/redemptions", middleware.CriticalRateLimit(), middleware.WalletRedemptionRateLimit(), controller.CreateSelfRedemption)
				selfRoute.GET("/redemptions/self", controller.GetSelfRedemptions)
				selfRoute.GET("/redemptions/self/summary", controller.GetSelfRedemptionUsageSummary)
				selfRoute.POST("/topup", middleware.CriticalRateLimit(), controller.TopUp)
				selfRoute.POST("/pay", middleware.CriticalRateLimit(), controller.RequestEpay)
				selfRoute.POST("/amount", controller.RequestAmount)
				selfRoute.GET("/stripe/auto-topup", controller.GetWalletAutoTopup)
				selfRoute.POST("/stripe/auto-topup/setup", middleware.CriticalRateLimit(), controller.SetupWalletAutoTopup)
				selfRoute.DELETE("/stripe/auto-topup", middleware.CriticalRateLimit(), controller.DisableWalletAutoTopup)
				selfRoute.POST("/stripe/pay", middleware.CriticalRateLimit(), controller.RequestStripePay)
				selfRoute.POST("/stripe/amount", controller.RequestStripeAmount)
				selfRoute.POST("/creem/pay", middleware.CriticalRateLimit(), controller.RequestCreemPay)
				selfRoute.POST("/waffo/pay", middleware.CriticalRateLimit(), controller.RequestWaffoPay)
				selfRoute.POST("/waffo/amount", controller.RequestWaffoAmount)
				// selfRoute.POST("/waffo-pancake/pay", middleware.CriticalRateLimit(), controller.RequestWaffoPancakePay)
				// selfRoute.POST("/waffo-pancake/amount", controller.RequestWaffoPancakeAmount)
				selfRoute.POST("/aff_transfer", controller.TransferAffQuota)
				selfRoute.POST("/aff-withdrawals", middleware.CriticalRateLimit(), controller.CreateAffWithdrawal)
				selfRoute.GET("/aff-withdrawals/self", controller.GetUserAffWithdrawals)
				selfRoute.PUT("/setting", controller.UpdateUserSetting)
				selfRoute.GET("/quota-notices", controller.GetSelfQuotaNotices)
				selfRoute.POST("/desktop-feedback", middleware.DesktopFeedbackRateLimit(), controller.CreateDesktopFeedback)

				// 2FA routes
				selfRoute.GET("/2fa/status", controller.Get2FAStatus)
				selfRoute.POST("/2fa/setup", controller.Setup2FA)
				selfRoute.POST("/2fa/enable", controller.Enable2FA)
				selfRoute.POST("/2fa/disable", controller.Disable2FA)
				selfRoute.POST("/2fa/backup_codes", controller.RegenerateBackupCodes)

				// Check-in routes
				selfRoute.GET("/checkin", controller.GetCheckinStatus)
				selfRoute.POST("/checkin", middleware.TurnstileCheck(), controller.DoCheckin)

				// Custom OAuth bindings
				selfRoute.GET("/oauth/bindings", controller.GetUserOAuthBindings)
				selfRoute.DELETE("/oauth/bindings/:provider_id", controller.UnbindCustomOAuth)
			}

			// Admin RBAC role management routes (Root writes, user.read can list roles for filtering)
			adminRolesRoute := apiRouter.Group("/admin/roles")
			{
				adminRolesRoute.GET("/meta", middleware.RootAuth(), controller.GetAdminRoleMeta)
				adminRolesRoute.GET("", middleware.RequireAdminPermission(constant.PermUserRead), controller.ListAdminRoles)
				adminRolesRoute.GET("/", middleware.RequireAdminPermission(constant.PermUserRead), controller.ListAdminRoles)
				adminRolesRoute.GET("/:id", middleware.RootAuth(), controller.GetAdminRole)
				adminRolesRoute.POST("", middleware.RootAuth(), controller.CreateAdminRole)
				adminRolesRoute.POST("/", middleware.RootAuth(), controller.CreateAdminRole)
				adminRolesRoute.PUT("/:id", middleware.RootAuth(), controller.UpdateAdminRole)
				adminRolesRoute.DELETE("/:id", middleware.RootAuth(), controller.DeleteAdminRole)
				adminRolesRoute.GET("/:id/members", middleware.RootAuth(), controller.ListAdminRoleMembers)
				adminRolesRoute.DELETE("/:id/members/:user_id", middleware.RootAuth(), controller.RemoveAdminRoleMember)
			}

			adminRoute := userRoute.Group("/")
			// Authenticate the session before SyncInvoicePaymentRefs returns its explicit 403 for a non-admin.
			adminRoute.POST("/invoices/:id/sync-payment-refs", middleware.UserAuth(), controller.SyncInvoicePaymentRefs)
			{
				// User read
				adminRoute.GET("/", middleware.RequireAdminPermission(constant.PermUserRead), controller.GetAllUsers)
				adminRoute.GET("/search", middleware.RequireAdminPermission(constant.PermUserRead), controller.SearchUsers)
				adminRoute.GET("/:id/invite-relations", middleware.RequireAdminPermission(constant.PermUserRead), controller.GetUserInviteRelations)
				adminRoute.GET("/:id/quota-notices", middleware.RequireAdminPermission(constant.PermUserRead), controller.GetUserQuotaNotices)
				adminRoute.GET("/:id/invite-promotion", middleware.RequireAdminPermission(constant.PermUserRead), controller.GetAdminInvitePromotion)
				adminRoute.GET("/:id/oauth/bindings", middleware.RequireAdminPermission(constant.PermUserRead), controller.GetUserOAuthBindingsByAdmin)
				adminRoute.GET("/2fa/stats", middleware.RequireAdminPermission(constant.PermUserRead), controller.Admin2FAStats)
				adminRoute.GET("/:id", middleware.RequireAdminPermission(constant.PermUserRead), controller.GetUser)

				// User manage / delete / root role assignment
				adminRoute.POST("/", middleware.RequireAdminPermission(constant.PermUserManage), controller.CreateUser)
				adminRoute.PUT("/", middleware.RequireAdminPermission(constant.PermUserManage), controller.UpdateUser)
				adminRoute.POST("/manage", middleware.RequireAdminPermission(constant.PermUserManage, constant.PermUserDelete), controller.ManageUser)
				adminRoute.POST("/manage/batch", middleware.RequireAdminPermission(constant.PermUserManage, constant.PermUserDelete), controller.ManageUserBatch)
				adminRoute.DELETE("/:id", middleware.RequireAdminPermission(constant.PermUserDelete), controller.DeleteUser)
				adminRoute.POST("/rebuild-aff-count", middleware.RequireAdminPermission(constant.PermUserManage), controller.RebuildAffCount)
				adminRoute.DELETE("/:id/oauth/bindings/:provider_id", middleware.RequireAdminPermission(constant.PermUserManage), controller.UnbindCustomOAuthByAdmin)
				adminRoute.DELETE("/:id/bindings/:binding_type", middleware.RequireAdminPermission(constant.PermUserManage), controller.AdminClearUserBinding)
				adminRoute.DELETE("/:id/reset_passkey", middleware.RequireAdminPermission(constant.PermUserManage), controller.AdminResetPasskey)
				adminRoute.DELETE("/:id/2fa", middleware.RequireAdminPermission(constant.PermUserManage), controller.AdminDisable2FA)
				adminRoute.PUT("/:id/admin-roles", middleware.RootAuth(), controller.SetUserAdminRoles)

				// User risk (IP blacklist)
				adminRoute.GET("/ip-blacklist", middleware.RequireAdminPermission(constant.PermUserRisk), controller.GetIPBlacklists)
				adminRoute.POST("/ip-blacklist", middleware.RequireAdminPermission(constant.PermUserRisk), controller.CreateIPBlacklist)
				adminRoute.POST("/ip-blacklist/batch", middleware.RequireAdminPermission(constant.PermUserRisk), controller.BatchCreateIPBlacklist)
				adminRoute.GET("/ip-blacklist/:id/users", middleware.RequireAdminPermission(constant.PermUserRisk), controller.GetIPBlacklistUsers)
				adminRoute.POST("/ip-blacklist/:id/users/manage", middleware.RequireAdminPermission(constant.PermUserRisk), controller.ManageIPBlacklistUsers)
				adminRoute.DELETE("/ip-blacklist/:id", middleware.RequireAdminPermission(constant.PermUserRisk), controller.DeleteIPBlacklist)

				// Billing & finance read
				adminRoute.GET("/payment-records", middleware.RequireAdminPermission(constant.PermBillingRead), controller.GetAllPaymentRecords)
				adminRoute.GET("/payment-records/stats", middleware.RequireAdminPermission(constant.PermBillingRead), controller.GetPaymentRecordStats)
				adminRoute.GET("/payment-records/rankings", middleware.RequireAdminPermission(constant.PermBillingRead), controller.GetPaymentRecordRankings)
				adminRoute.GET("/topup", middleware.RequireAdminPermission(constant.PermBillingRead), controller.GetAllTopUps)
				adminRoute.GET("/invoices", middleware.RequireAdminPermission(constant.PermBillingRead), controller.GetAllInvoiceRequests)
				adminRoute.GET("/invoices/:id/file", middleware.RequireAdminPermission(constant.PermBillingRead), controller.DownloadInvoiceFile)
				adminRoute.GET("/invoices/:id", middleware.RequireAdminPermission(constant.PermBillingRead), controller.GetInvoiceRequestDetail)
				adminRoute.GET("/aff-withdrawals", middleware.RequireAdminPermission(constant.PermBillingRead), controller.GetAllAffWithdrawals)
				adminRoute.GET("/payment-risk-cases", middleware.RequireAdminPermission(constant.PermBillingRead), controller.GetAllPaymentRiskCases)
				adminRoute.GET("/payment-risk-cases/:id", middleware.RequireAdminPermission(constant.PermBillingRead), controller.GetPaymentRiskCaseDetail)

				// Billing & finance write
				adminRoute.POST("/topup/complete", middleware.RequireAdminPermission(constant.PermBillingTopupComplete), controller.AdminCompleteTopUp)
				adminRoute.POST("/invoices/:id/render-pdf", middleware.RequireAdminPermission(constant.PermBillingInvoice), controller.RenderInvoicePDF)
				adminRoute.POST("/invoices/:id/approve", middleware.RequireAdminPermission(constant.PermBillingInvoice), controller.ApproveInvoiceRequest)
				adminRoute.POST("/invoices/:id/reject", middleware.RequireAdminPermission(constant.PermBillingInvoice), controller.RejectInvoiceRequest)
				adminRoute.POST("/invoices/:id/resend-email", middleware.RequireAdminPermission(constant.PermBillingInvoice), controller.ResendInvoiceEmail)
				adminRoute.POST("/aff-withdrawals/:id/approve", middleware.RequireAdminPermission(constant.PermBillingWithdrawal), controller.ApproveAffWithdrawal)
				adminRoute.POST("/aff-withdrawals/:id/reject", middleware.RequireAdminPermission(constant.PermBillingWithdrawal), controller.RejectAffWithdrawal)
				adminRoute.POST("/payment-risk-cases", middleware.RequireAdminPermission(constant.PermBillingRisk), controller.CreatePaymentRiskCase)
				adminRoute.POST("/payment-risk-cases/:id/resolve", middleware.RequireAdminPermission(constant.PermBillingRisk), controller.ResolvePaymentRiskCase)
			}
		}

		// Subscription billing (plans, purchase, admin management)
		subscriptionRoute := apiRouter.Group("/subscription")
		subscriptionRoute.Use(middleware.UserAuth())
		{
			subscriptionRoute.GET("/plans", controller.GetSubscriptionPlans)
			subscriptionRoute.GET("/self", controller.GetSubscriptionSelf)
			subscriptionRoute.GET("/self/issuances", controller.ListSubscriptionIssuances)
			subscriptionRoute.GET("/self/issuances/:id", controller.GetSubscriptionIssuance)
			subscriptionRoute.POST("/self/issuances/:id/confirm", middleware.CriticalRateLimit(), controller.ConfirmSubscriptionIssuance)
			subscriptionRoute.PUT("/self/preference", controller.UpdateSubscriptionPreference)
			subscriptionRoute.POST("/epay/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestEpay)
			subscriptionRoute.POST("/stripe/renewals/:id/cancel", middleware.CriticalRateLimit(), controller.CancelStripeRenewal)
			subscriptionRoute.POST("/stripe/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestStripePay)
			subscriptionRoute.POST("/creem/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestCreemPay)
		}
		subscriptionAdminRoute := apiRouter.Group("/subscription/admin")
		{
			// Plan list is low-sensitivity metadata also needed by redemption-code
			// editing (subscription benefits) and the user subscriptions modal.
			subscriptionAdminRoute.GET("/plans", middleware.RequireAdminPermission(constant.PermSubscriptionRead, constant.PermRedemptionRead, constant.PermUserRead), controller.AdminListSubscriptionPlans)
			subscriptionAdminRoute.POST("/plans", middleware.RequireAdminPermission(constant.PermSubscriptionManage), controller.AdminCreateSubscriptionPlan)
			subscriptionAdminRoute.PUT("/plans/:id", middleware.RequireAdminPermission(constant.PermSubscriptionManage), controller.AdminUpdateSubscriptionPlan)
			subscriptionAdminRoute.PATCH("/plans/:id", middleware.RequireAdminPermission(constant.PermSubscriptionManage), controller.AdminUpdateSubscriptionPlanStatus)
			subscriptionAdminRoute.POST("/bind", middleware.RequireAdminPermission(constant.PermSubscriptionManage), controller.AdminBindSubscription)

			// User subscription management (admin)
			subscriptionAdminRoute.GET("/users/:id/subscriptions", middleware.RequireAdminPermission(constant.PermSubscriptionRead, constant.PermUserRead), controller.AdminListUserSubscriptions)
			subscriptionAdminRoute.POST("/users/:id/subscriptions", middleware.RequireAdminPermission(constant.PermSubscriptionManage), controller.AdminCreateUserSubscription)
			subscriptionAdminRoute.POST("/users/:id/subscriptions/manage", middleware.RequireAdminPermission(constant.PermSubscriptionManage), controller.AdminManageUserSubscription)
			subscriptionAdminRoute.POST("/users/:id/subscriptions/manage/batch", middleware.RequireAdminPermission(constant.PermSubscriptionManage), controller.AdminManageUserSubscriptionBatch)
			subscriptionAdminRoute.POST("/user_subscriptions/:id/invalidate", middleware.RequireAdminPermission(constant.PermSubscriptionManage), controller.AdminInvalidateUserSubscription)
			subscriptionAdminRoute.DELETE("/user_subscriptions/:id", middleware.RequireAdminPermission(constant.PermSubscriptionManage), controller.AdminDeleteUserSubscription)
		}

		// Subscription payment callbacks (no auth)
		apiRouter.POST("/subscription/epay/notify", anonymousRequestBodyLimit, controller.SubscriptionEpayNotify)
		apiRouter.GET("/subscription/epay/notify", controller.SubscriptionEpayNotify)
		apiRouter.GET("/subscription/epay/return", controller.SubscriptionEpayReturn)
		apiRouter.POST("/subscription/epay/return", anonymousRequestBodyLimit, controller.SubscriptionEpayReturn)
		optionRoute := apiRouter.Group("/option")
		optionRoute.Use(middleware.RootAuth())
		{
			optionRoute.GET("/", controller.GetOptions)
			optionRoute.GET("/epay-wallet", middleware.DisableCache(), controller.EpayWallet)
			optionRoute.POST("/epay-wallet", middleware.CriticalRateLimit(), middleware.DisableCache(), middleware.SecureVerificationRequired(), controller.EpayWallet)
			optionRoute.GET("/model-description-translation", controller.GetSystemTranslationSettings)
			optionRoute.GET("/announcement-email/jobs", controller.ListAnnouncementEmailJobs)
			optionRoute.GET("/pulse", controller.GetPulseOptions)
			optionRoute.PUT("/pulse", controller.UpdatePulseOptions)
			optionRoute.GET("/pulse/secret/generate", controller.GeneratePulseSecret)
			optionRoute.PUT("/", controller.UpdateOption)
			optionRoute.GET("/channel_affinity_cache", controller.GetChannelAffinityCacheStats)
			optionRoute.DELETE("/channel_affinity_cache", controller.ClearChannelAffinityCache)
			optionRoute.GET("/slow_ttft_guard", controller.GetSlowTTFTGuardStats)
			optionRoute.POST("/slow_ttft_guard/refresh", controller.RefreshSlowTTFTBaselines)
			optionRoute.DELETE("/slow_ttft_guard", controller.ClearSlowTTFTGuardState)
			optionRoute.GET("/time_ratio_preview", controller.GetTimeRatioPreview)
			optionRoute.POST("/rest_model_ratio", controller.ResetModelRatio)
			optionRoute.GET("/model_permissions", controller.ListModelPermissions)
			optionRoute.POST("/model_permissions", controller.CreateModelPermission)
			optionRoute.GET("/model_permissions/candidates", controller.GetModelPermissionCandidates)
			optionRoute.PUT("/model_permissions/:id", controller.UpdateModelPermission)
			optionRoute.DELETE("/model_permissions/:id", controller.DeleteModelPermission)
			optionRoute.POST("/migrate_console_setting", controller.MigrateConsoleSetting) // 用于迁移检测的旧键，下个版本会删除
		}

		// Custom OAuth provider management (root only)
		customOAuthRoute := apiRouter.Group("/custom-oauth-provider")
		customOAuthRoute.Use(middleware.RootAuth())
		{
			customOAuthRoute.POST("/discovery", controller.FetchCustomOAuthDiscovery)
			customOAuthRoute.GET("/", controller.GetCustomOAuthProviders)
			customOAuthRoute.GET("/:id", controller.GetCustomOAuthProvider)
			customOAuthRoute.POST("/", controller.CreateCustomOAuthProvider)
			customOAuthRoute.PUT("/:id", controller.UpdateCustomOAuthProvider)
			customOAuthRoute.DELETE("/:id", controller.DeleteCustomOAuthProvider)
		}
		performanceRoute := apiRouter.Group("/performance")
		performanceRoute.Use(middleware.RootAuth())
		{
			performanceRoute.GET("/stats", controller.GetPerformanceStats)
			performanceRoute.DELETE("/disk_cache", controller.ClearDiskCache)
			performanceRoute.POST("/reset_stats", controller.ResetPerformanceStats)
			performanceRoute.POST("/gc", controller.ForceGC)
		}
		desktopFeedbackRoute := apiRouter.Group("/desktop-feedback")
		desktopFeedbackRoute.Use(middleware.RequireAdminPermission(constant.PermDesktopFeedbackManage))
		{
			desktopFeedbackRoute.GET("/", controller.GetDesktopFeedbackList)
			desktopFeedbackRoute.GET("/:id", controller.GetDesktopFeedback)
			desktopFeedbackRoute.PATCH("/:id", controller.UpdateDesktopFeedback)
			desktopFeedbackRoute.POST("/:id/ticket", middleware.RequireAdminPermission(constant.PermTicketWrite), middleware.TicketAccountAuth(common.RoleAdminUser), middleware.TicketRequestBodyLimit(), controller.CreateDesktopFeedbackTicket)
		}

		routeInsightRoute := apiRouter.Group("/route_insight")
		routeInsightRoute.Use(middleware.RequireAdminPermission(constant.PermRoutingRead))
		{
			routeInsightRoute.GET("/channels", controller.GetRouteInsightChannels)
			routeInsightRoute.GET("/shadow", controller.GetRouteInsightShadow)
			routeInsightRoute.GET("/groups", controller.GetRouteInsightGroups)
		}

		channelConcurrencyRoute := apiRouter.Group("/channel_concurrency")
		channelConcurrencyRoute.Use(middleware.RequireAdminPermission(constant.PermRoutingRead, constant.PermChannelRead, constant.PermChannelReadOwn))
		{
			channelConcurrencyRoute.GET("/stats", controller.GetChannelConcurrencyStats)
		}
		ratioSyncRoute := apiRouter.Group("/ratio_sync")
		ratioSyncRoute.Use(middleware.RootAuth())
		{
			ratioSyncRoute.GET("/channels", controller.GetSyncableChannels)
			ratioSyncRoute.POST("/fetch", controller.FetchUpstreamRatios)
		}
		channelRoute := apiRouter.Group("/channel")
		{
			// Channel read (all or own)
			channelRoute.GET("/", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetAllChannels)
			channelRoute.GET("/search", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.SearchChannels)
			channelRoute.GET("/usage", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetChannelUsage)
			channelRoute.GET("/models", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn, constant.PermModelRead, constant.PermSubscriptionRead, constant.PermRedemptionRead), controller.ChannelListModels)
			channelRoute.GET("/models_enabled", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn, constant.PermModelRead, constant.PermSubscriptionRead, constant.PermRedemptionRead), controller.EnabledListModels)
			channelRoute.GET("/:id", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetChannel)
			channelRoute.GET("/:id/quota_usage", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetChannelQuotaUsage)
			channelRoute.GET("/tag/quota_policy", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetChannelTagQuotaPolicy)
			channelRoute.GET("/tag/quota_usage", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetChannelTagQuotaUsage)
			channelRoute.GET("/tag/models", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetTagModels)
			channelRoute.GET("/tag/channels", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetTagChannels)
			channelRoute.GET("/:id/codex/usage", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetCodexChannelUsage)
			channelRoute.GET("/ollama/version/:id", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.OllamaVersion)
			channelRoute.GET("/known_clients", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetKnownClients)
			channelRoute.GET("/owner_options", middleware.RequireAdminPermission(constant.PermChannelRead, constant.PermChannelManage), controller.GetChannelOwnerOptions)

			// Channel test & diagnostic (non-destructive; all or own)
			channelRoute.GET("/test", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn), controller.TestAllChannels)
			channelRoute.GET("/test/:id", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn), controller.TestChannel)
			channelRoute.POST("/test/:id", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn), controller.TestChannel)
			channelRoute.POST("/:id/video/preflight", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn), controller.VideoChannelPreflight)
			channelRoute.GET("/update_balance", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn), controller.UpdateAllChannelsBalance)
			channelRoute.GET("/update_balance/:id", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn), controller.UpdateChannelBalance)
			channelRoute.POST("/param_override/preview", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn, constant.PermChannelManage, constant.PermChannelManageOwn), controller.PreviewChannelParamOverride)
			channelRoute.POST("/upstream_updates/detect", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn), controller.DetectChannelUpstreamModelUpdates)
			channelRoute.POST("/upstream_updates/detect_all", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn), controller.DetectAllChannelUpstreamModelUpdates)
			channelRoute.GET("/fetch_models/:id", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn, constant.PermChannelManage, constant.PermChannelManageOwn), controller.FetchUpstreamModels)
			channelRoute.POST("/fetch_models", middleware.RequireAdminPermission(constant.PermChannelTest, constant.PermChannelTestOwn, constant.PermChannelManage, constant.PermChannelManageOwn), controller.FetchModels)

			// Channel write / manage (all or own)
			channelRoute.POST("/:id/manual_enable", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.ManualEnableChannel)
			channelRoute.POST("/", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.AddChannel)
			channelRoute.PUT("/", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.UpdateChannel)
			channelRoute.DELETE("/disabled", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.DeleteDisabledChannel)
			channelRoute.PUT("/tag/quota_policy", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.PutChannelTagQuotaPolicy)
			channelRoute.DELETE("/tag/quota_policy", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.DeleteChannelTagQuotaPolicy)
			channelRoute.POST("/tag/disabled", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.DisableTagChannels)
			channelRoute.POST("/tag/enabled", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.EnableTagChannels)
			channelRoute.PUT("/tag", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.EditTagChannels)
			channelRoute.DELETE("/:id", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.DeleteChannel)
			channelRoute.POST("/batch", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.DeleteChannelBatch)
			channelRoute.POST("/fix", middleware.RequireAdminPermission(constant.PermChannelManage), controller.FixChannelsAbilities)
			channelRoute.POST("/batch/owner", middleware.RequireAdminPermission(constant.PermChannelManage), controller.BatchSetChannelOwner)
			channelRoute.POST("/upstream_updates/apply", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.ApplyChannelUpstreamModelUpdates)
			channelRoute.POST("/upstream_updates/apply_all", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.ApplyAllChannelUpstreamModelUpdates)
			channelRoute.POST("/codex/oauth/start", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.StartCodexOAuth)
			channelRoute.POST("/codex/oauth/complete", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.CompleteCodexOAuth)
			channelRoute.POST("/:id/codex/oauth/start", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.StartCodexOAuthForChannel)
			channelRoute.POST("/:id/codex/oauth/complete", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.CompleteCodexOAuthForChannel)
			channelRoute.POST("/:id/codex/refresh", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.RefreshCodexChannelCredential)
			channelRoute.POST("/ollama/pull", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.OllamaPullModel)
			channelRoute.POST("/ollama/pull/stream", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.OllamaPullModelStream)
			channelRoute.DELETE("/ollama/delete", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.OllamaDeleteModel)
			channelRoute.POST("/batch/tag", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.BatchSetChannelTag)
			channelRoute.POST("/copy/:id", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.CopyChannel)
			channelRoute.POST("/multi_key/manage", middleware.RequireAdminPermission(constant.PermChannelManage, constant.PermChannelManageOwn), controller.ManageMultiKeys)

			// Channel plaintext key remains Root-only + secure verification
			channelRoute.POST("/:id/key", middleware.RootAuth(), middleware.CriticalRateLimit(), middleware.DisableCache(), middleware.SecureVerificationRequired(), controller.GetChannelKey)
		}
		upstreamAccountRoute := apiRouter.Group("/upstream_accounts")
		{
			upstreamAccountRoute.GET("", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetUpstreamAccounts)
			upstreamAccountRoute.GET("/settings", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetUpstreamAccountSettings)
			upstreamAccountRoute.GET("/unconfigured", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetUnconfiguredUpstreamAccounts)
			upstreamAccountRoute.GET("/:id/trend", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetUpstreamAccountTrend)
			upstreamAccountRoute.GET("/:id/openrouter/finance", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetOpenRouterAccountFinance)
			upstreamAccountRoute.GET("/:id/cash/report", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetUpstreamCashReport)
			upstreamAccountRoute.GET("/:id/cash/bindings", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetCashBindings)
			upstreamAccountRoute.GET("/:id/cash/entries", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetCashUpstreamEntries)

			upstreamAccountRoute.POST("", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.SaveUpstreamAccount)
			upstreamAccountRoute.PUT("/settings", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.UpdateUpstreamAccountSettings)
			upstreamAccountRoute.POST("/site_aliases", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.AddUpstreamSiteAlias)
			upstreamAccountRoute.POST("/site_aliases/remove", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.RemoveUpstreamSiteAlias)
			upstreamAccountRoute.POST("/unconfigured/ignore", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.IgnoreUnconfiguredUpstreamHost)
			upstreamAccountRoute.POST("/unconfigured/restore", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.RestoreUnconfiguredUpstreamHost)
			upstreamAccountRoute.PUT("/:id", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.SaveUpstreamAccount)
			upstreamAccountRoute.DELETE("/:id", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.DeleteUpstreamAccount)
			upstreamAccountRoute.POST("/sync_all", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.SyncAllUpstreamAccounts)
			upstreamAccountRoute.POST("/:id/sync", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.SyncUpstreamAccount)
			upstreamAccountRoute.POST("/:id/cash/sync", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.SyncUpstreamCash)

			upstreamAccountRoute.POST("/:id/cash/bindings", middleware.RootAuth(), controller.SaveCashBinding)
			upstreamAccountRoute.POST("/:id/cash/entries", middleware.RootAuth(), controller.SaveCashUpstreamEntry)
			upstreamAccountRoute.POST("/:id/cash/entries/:entry_id/void", middleware.RootAuth(), controller.VoidCashUpstreamEntry)
		}
		cashRoute := apiRouter.Group("/cash_accounting")
		{
			cashRoute.POST("/enable", middleware.RootAuth(), controller.EnableCashAccounting)
			cashRoute.GET("/funding", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetCashFundingLots)
			cashRoute.GET("/funding/:lot_id/receipts", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetCashFundingReceipts)
			cashRoute.POST("/funding/:lot_id/receipt", middleware.RootAuth(), controller.SaveCashFundingReceipt)
		}

		// Keep the account-only legacy path for one compatibility cycle.
		legacyUpstreamAccountRoute := apiRouter.Group("/profit_board")
		{
			legacyUpstreamAccountRoute.GET("/upstream_accounts", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetUpstreamAccounts)
			legacyUpstreamAccountRoute.POST("/upstream_accounts", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.SaveUpstreamAccount)
			legacyUpstreamAccountRoute.PUT("/upstream_accounts/:id", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.SaveUpstreamAccount)
			legacyUpstreamAccountRoute.DELETE("/upstream_accounts/:id", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.DeleteUpstreamAccount)
			legacyUpstreamAccountRoute.POST("/upstream_accounts/sync_all", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.SyncAllUpstreamAccounts)
			legacyUpstreamAccountRoute.POST("/upstream_accounts/:id/sync", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.SyncUpstreamAccount)
			legacyUpstreamAccountRoute.GET("/upstream_accounts/:id/trend", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetUpstreamAccountTrend)
		}
		crsRoute := apiRouter.Group("/crs")
		{
			crsRoute.GET("/overview", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetCRSOverview)
			crsRoute.GET("/accounts", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetCRSAccounts)
			crsRoute.GET("/sites", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetCRSSites)
			crsRoute.GET("/sites/:id/accounts", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetCRSSiteAccounts)
			crsRoute.POST("/sites", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.CreateCRSSite)
			crsRoute.PUT("/sites/:id", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.UpdateCRSSite)
			crsRoute.DELETE("/sites/:id", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.DeleteCRSSite)
			crsRoute.POST("/sites/:id/refresh", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.RefreshCRSSiteByID)
			crsRoute.POST("/refresh_all", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.RefreshAllCRSSites)
		}
		cpaRoute := apiRouter.Group("/cpa")
		{
			cpaRoute.GET("/overview", middleware.RequireAdminPermission(constant.PermUpstreamAccountRead), controller.GetCPAOverview)
			cpaRoute.POST("/test_connection", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.TestCPAConnection)
			cpaRoute.POST("/sites", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.CreateCPASite)
			cpaRoute.PUT("/sites/:id", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.UpdateCPASite)
			cpaRoute.DELETE("/sites/:id", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.DeleteCPASite)
			cpaRoute.POST("/sites/:id/refresh", middleware.RequireAdminPermission(constant.PermUpstreamAccountManage), controller.RefreshCPASite)
		}
		tokenRoute := apiRouter.Group("/token")
		tokenRoute.Use(middleware.UserAuth())
		{
			tokenRoute.GET("/", controller.GetAllTokens)
			tokenRoute.GET("/search", middleware.SearchRateLimit(), controller.SearchTokens)
			tokenRoute.GET("/models", controller.GetTokenModels)
			tokenRoute.GET("/channels", middleware.RequireAdminPermission(constant.PermRelaySpecifyChannel), controller.GetTokenChannels)
			tokenRoute.POST("/test/:id", controller.TestToken)
			tokenRoute.GET("/:id/key", controller.GetTokenKey)
			tokenRoute.GET("/:id", controller.GetToken)
			tokenRoute.POST("/", controller.AddToken)
			tokenRoute.PUT("/", controller.UpdateToken)
			tokenRoute.DELETE("/:id", controller.DeleteToken)
			tokenRoute.POST("/batch", controller.DeleteTokenBatch)
			tokenRoute.POST("/manage/batch", controller.ManageTokenBatch)
			tokenRoute.POST("/runtime_status", controller.GetTokensRuntimeStatus)
		}

		usageRoute := apiRouter.Group("/usage")
		usageRoute.Use(middleware.CORS(), middleware.CriticalRateLimit())
		{
			tokenUsageRoute := usageRoute.Group("/token")
			tokenUsageRoute.Use(middleware.TokenAuthQuery())
			{
				tokenUsageRoute.GET("/", controller.GetTokenUsage)
			}
		}

		redemptionRoute := apiRouter.Group("/redemption")
		{
			redemptionRoute.GET("/", middleware.RequireAdminPermission(constant.PermRedemptionRead), controller.GetAllRedemptions)
			redemptionRoute.GET("/search", middleware.RequireAdminPermission(constant.PermRedemptionRead), controller.SearchRedemptions)
			redemptionRoute.GET("/review-cases", middleware.RequireAdminPermission(constant.PermRedemptionRead), controller.GetRedemptionReviewCases)
			redemptionRoute.GET("/review-cases/summary", middleware.RequireAdminPermission(constant.PermRedemptionRead), controller.GetRedemptionReviewSummary)
			redemptionRoute.GET("/:id", middleware.RequireAdminPermission(constant.PermRedemptionRead), controller.GetRedemption)

			redemptionRoute.POST("/review-cases/:id/resolve", middleware.RequireAdminPermission(constant.PermRedemptionManage), controller.ResolveRedemptionReviewCase)
			redemptionRoute.POST("/", middleware.RequireAdminPermission(constant.PermRedemptionManage), controller.AddRedemption)
			redemptionRoute.POST("/manage/batch", middleware.RequireAdminPermission(constant.PermRedemptionManage), controller.ManageRedemptionBatch)
			redemptionRoute.PUT("/", middleware.RequireAdminPermission(constant.PermRedemptionManage), controller.UpdateRedemption)
			redemptionRoute.DELETE("/invalid", middleware.RequireAdminPermission(constant.PermRedemptionManage), controller.DeleteInvalidRedemption)
			redemptionRoute.DELETE("/:id", middleware.RequireAdminPermission(constant.PermRedemptionManage), controller.DeleteRedemption)
		}
		logRoute := apiRouter.Group("/log")
		logRoute.GET("/", middleware.RequireAdminPermission(constant.PermLogRead), controller.GetAllLogs)
		logRoute.DELETE("/", middleware.RequireAdminPermission(constant.PermLogDelete), controller.DeleteHistoryLogs)
		logRoute.GET("/stat", middleware.RequireAdminPermission(constant.PermLogRead), controller.GetLogsStat)
		logRoute.GET("/top-users", middleware.RequireAdminPermission(constant.PermLogRead, constant.PermDashboardRead), controller.GetTopUsers)
		logRoute.GET("/channel-options", middleware.RequireAdminPermission(constant.PermLogRead, constant.PermChannelRead, constant.PermChannelReadOwn), controller.GetLogChannelOptions)
		logRoute.GET("/group-summary", middleware.RequireAdminPermission(constant.PermLogRead), controller.GetLogGroupSummary)
		logRoute.GET("/self/stat", middleware.UserAuth(), controller.GetLogsSelfStat)
		logRoute.GET("/channel_affinity_usage_cache", middleware.RequireAdminPermission(constant.PermLogRead, constant.PermRoutingRead), controller.GetChannelAffinityUsageCacheStats)
		logRoute.GET("/search", middleware.RequireAdminPermission(constant.PermLogRead), controller.SearchAllLogs)
		logRoute.GET("/self", middleware.UserAuth(), controller.GetUserLogs)
		logRoute.GET("/export", middleware.RequireAdminPermission(constant.PermLogExport), controller.ExportAllLogs)
		logRoute.GET("/self/export", middleware.UserAuth(), controller.ExportUserLogs)
		logRoute.GET("/self/search", middleware.UserAuth(), middleware.SearchRateLimit(), controller.SearchUserLogs)
		logContentRoute := logRoute.Group("/content")
		{
			logContentRoute.GET("/status", middleware.RootAuth(), controller.GetContentLogStatus)
			logContentRoute.GET("/export", middleware.RequireAdminPermission(constant.PermLogContentRead), controller.ExportRequestContentLogs)
			logContentRoute.GET("/:request_id", middleware.RequireAdminPermission(constant.PermLogContentRead), controller.GetRequestContentLog)
			logContentRoute.DELETE("/", middleware.RootAuth(), controller.DeleteHistoryContentLogs)
		}
		contentSafetyRoute := apiRouter.Group("/content-safety")
		{
			contentSafetyRoute.GET("/self", middleware.UserAuth(), controller.GetSelfContentSafetyState)
			contentSafetyRoute.POST("/self/acknowledge", middleware.UserAuth(), controller.AcknowledgeSelfContentSafetyWarnings)
			contentSafetyRoute.GET("/users/:id/whitelist", middleware.RequireAdminPermission(constant.PermUserRead, constant.PermUserRisk), controller.GetContentSafetyWhitelist)
			contentSafetyRoute.PUT("/users/:id/whitelist", middleware.RequireAdminPermission(constant.PermUserRisk), controller.UpdateContentSafetyWhitelist)
			contentSafetyRoute.GET("/violations", middleware.RequireAdminPermission(constant.PermUserRead, constant.PermUserRisk), controller.GetContentSafetyViolations)
			contentSafetyRoute.GET("/violations/:id/evidence", middleware.RequireAdminPermission(constant.PermUserRead, constant.PermUserRisk), controller.GetContentSafetyViolationEvidence)
			contentSafetyRoute.GET("/review-cases", middleware.RequireAdminPermission(constant.PermUserRead, constant.PermUserRisk), controller.GetContentSafetyReviewCases)
			contentSafetyRoute.POST("/review-cases/:id/resolve", middleware.RequireAdminPermission(constant.PermUserRisk), controller.ResolveContentSafetyReviewCase)
		}

		dataRoute := apiRouter.Group("/data")
		dataRoute.GET("/", middleware.RequireAdminPermission(constant.PermDashboardRead), controller.GetAllQuotaDates)
		dataRoute.GET("/perf-metrics/summary", middleware.RequireAdminPermission(constant.PermDashboardRead), controller.GetDashboardPerfMetricsSummary)
		dataRoute.GET("/users", middleware.RequireAdminPermission(constant.PermDashboardRead), controller.GetQuotaDatesByUser)
		dataRoute.GET("/model-channel-tags", middleware.RequireAdminPermission(constant.PermDashboardRead), controller.GetModelChannelTagStats)
		dataRoute.GET("/user-balance-trend", middleware.RequireAdminPermission(constant.PermDashboardRead), controller.GetUserBalanceTrend)
		dataRoute.GET("/user-balance-trend/users", middleware.RequireAdminPermission(constant.PermDashboardRead), controller.GetUserBalanceTrendUsers)
		dataRoute.PUT("/user-balance-trend/users/:id", middleware.RequireAdminPermission(constant.PermDashboardRead), controller.UpdateUserBalanceTrendUser)
		dataRoute.GET("/self", middleware.UserAuth(), controller.GetUserQuotaDates)
		dataRoute.GET("/self/activity", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.GetMyActivity)
		dataRoute.GET("/self/wallet", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.GetMyWalletSummary)
		dataRoute.GET("/self/month", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.GetMyMonthUsage)
		dataRoute.GET("/self/tokens", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.GetMyTokenSummary)

		logRoute.Use(middleware.CORS(), middleware.CriticalRateLimit())
		{
			logRoute.GET("/token", middleware.TokenAuthQuery(), controller.GetLogByKey)
		}
		groupRoute := apiRouter.Group("/group")
		{
			groupRoute.GET("/", middleware.RequireAnyAdminAccess(), controller.GetGroups)
			groupRoute.GET("/user_groups", middleware.RequireAnyAdminAccess(), controller.GetUserGroupOverview)
			groupRoute.GET("/stale_token_groups", middleware.RootAuth(), controller.GetStaleTokenGroups)
			groupRoute.POST("/user_groups/reassign", middleware.RootAuth(), controller.ReassignUnregisteredUserGroup)
		}

		prefillGroupRoute := apiRouter.Group("/prefill_group")
		{
			prefillGroupRoute.GET("/", middleware.RequireAdminPermission(constant.PermModelRead, constant.PermChannelRead, constant.PermChannelReadOwn, constant.PermUserRead), controller.GetPrefillGroups)
			prefillGroupRoute.POST("/", middleware.RequireAdminPermission(constant.PermModelManage), controller.CreatePrefillGroup)
			prefillGroupRoute.PUT("/", middleware.RequireAdminPermission(constant.PermModelManage), controller.UpdatePrefillGroup)
			prefillGroupRoute.DELETE("/:id", middleware.RequireAdminPermission(constant.PermModelManage), controller.DeletePrefillGroup)
		}

		mjRoute := apiRouter.Group("/mj")
		mjRoute.GET("/self", middleware.UserAuth(), controller.GetUserMidjourney)
		mjRoute.GET("/", middleware.RequireAdminPermission(constant.PermLogRead), controller.GetAllMidjourney)

		taskRoute := apiRouter.Group("/task")
		{
			taskRoute.GET("/self", middleware.UserAuth(), controller.GetUserTask)
			taskRoute.GET("/", middleware.RequireAdminPermission(constant.PermLogRead), controller.GetAllTask)
		}

		vendorRoute := apiRouter.Group("/vendors")
		{
			vendorRoute.GET("/", middleware.RequireAdminPermission(constant.PermModelRead, constant.PermChannelRead, constant.PermChannelReadOwn, constant.PermLogRead), controller.GetAllVendors)
			vendorRoute.GET("/search", middleware.RequireAdminPermission(constant.PermModelRead, constant.PermChannelRead, constant.PermChannelReadOwn, constant.PermLogRead), controller.SearchVendors)
			vendorRoute.GET("/:id", middleware.RequireAdminPermission(constant.PermModelRead, constant.PermChannelRead, constant.PermChannelReadOwn, constant.PermLogRead), controller.GetVendorMeta)
			vendorRoute.POST("/", middleware.RequireAdminPermission(constant.PermModelManage), controller.CreateVendorMeta)
			vendorRoute.PUT("/", middleware.RequireAdminPermission(constant.PermModelManage), controller.UpdateVendorMeta)
			vendorRoute.DELETE("/:id", middleware.RequireAdminPermission(constant.PermModelManage), controller.DeleteVendorMeta)
		}

		modelsRoute := apiRouter.Group("/models")
		{
			retirements := modelsRoute.Group("/retirements")
			readRetirements := middleware.RequireAdminPermission(constant.PermModelRead, constant.PermModelManage)
			retirements.GET("", readRetirements, controller.ListRetirements)
			retirements.GET("/pending", readRetirements, controller.PendingRetirements)
			retirements.GET("/:id/impact", middleware.RootAuth(), controller.RetirementImpact)
			retirements.POST("/batch/impact", middleware.RootAuth(), controller.RetirementImpact)
			retirements.POST("/batch/decision", middleware.RootAuth(), controller.DecideModelRetirement)
			retirements.POST("", middleware.RootAuth(), controller.ProposeModelRetirement)
			retirements.POST("/:id/decision", middleware.RootAuth(), controller.DecideModelRetirement)
			modelsRoute.GET("/sync_upstream/preview", middleware.RequireAdminPermission(constant.PermModelRead), controller.SyncUpstreamPreview)
			modelsRoute.POST("/sync_upstream", middleware.RequireAdminPermission(constant.PermModelManage), controller.SyncUpstreamModels)
			modelsRoute.POST("/fill_official_prices", middleware.RequireAdminPermission(constant.PermModelManage), controller.FillOfficialPrices)
			modelsRoute.POST("/sync_capabilities", middleware.RequireAdminPermission(constant.PermModelManage), controller.SyncModelCapabilities)
			modelsRoute.GET("/missing", middleware.RequireAdminPermission(constant.PermModelRead), controller.GetMissingModels)
			modelsRoute.GET("/", middleware.RequireAdminPermission(constant.PermModelRead), controller.GetAllModelsMeta)
			modelsRoute.GET("/search", middleware.RequireAdminPermission(constant.PermModelRead), controller.SearchModelsMeta)
			modelsRoute.GET("/:id", middleware.RequireAdminPermission(constant.PermModelRead), controller.GetModelMeta)
			modelsRoute.POST("/", middleware.RequireAdminPermission(constant.PermModelManage), controller.CreateModelMeta)
			modelsRoute.PUT("/", middleware.RequireAdminPermission(constant.PermModelManage), controller.UpdateModelMeta)
			modelsRoute.DELETE("/:id", middleware.RequireAdminPermission(constant.PermModelManage), controller.DeleteModelMeta)
		}

		// Deployments (model deployment management)
		deploymentsRoute := apiRouter.Group("/deployments")
		deploymentsRoute.Use(middleware.RequireAdminPermission(constant.PermDeploymentManage))
		{
			deploymentsRoute.GET("/settings", controller.GetModelDeploymentSettings)
			deploymentsRoute.POST("/settings/test-connection", controller.TestIoNetConnection)
			deploymentsRoute.GET("/", controller.GetAllDeployments)
			deploymentsRoute.GET("/search", controller.SearchDeployments)
			deploymentsRoute.POST("/test-connection", controller.TestIoNetConnection)
			deploymentsRoute.GET("/hardware-types", controller.GetHardwareTypes)
			deploymentsRoute.GET("/locations", controller.GetLocations)
			deploymentsRoute.GET("/available-replicas", controller.GetAvailableReplicas)
			deploymentsRoute.POST("/price-estimation", controller.GetPriceEstimation)
			deploymentsRoute.GET("/check-name", controller.CheckClusterNameAvailability)
			deploymentsRoute.POST("/", controller.CreateDeployment)

			deploymentsRoute.GET("/:id", controller.GetDeployment)
			deploymentsRoute.GET("/:id/logs", controller.GetDeploymentLogs)
			deploymentsRoute.GET("/:id/containers", controller.ListDeploymentContainers)
			deploymentsRoute.GET("/:id/containers/:container_id", controller.GetContainerDetails)
			deploymentsRoute.PUT("/:id", controller.UpdateDeployment)
			deploymentsRoute.PUT("/:id/name", controller.UpdateDeploymentName)
			deploymentsRoute.POST("/:id/extend", controller.ExtendDeployment)
			deploymentsRoute.DELETE("/:id", controller.DeleteDeployment)
		}

		setEnterpriseRoutes(apiRouter)
	}
}
