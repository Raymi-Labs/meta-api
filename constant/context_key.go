package constant

const RequestLogStreamKey = "request_log_stream"

type ContextKey string

const (
	ContextKeyTokenCountMeta  ContextKey = "token_count_meta"
	ContextKeyPromptTokens    ContextKey = "prompt_tokens"
	ContextKeyEstimatedTokens ContextKey = "estimated_tokens"

	ContextKeyOriginalModel    ContextKey = "original_model"
	ContextKeyRequestStartTime ContextKey = "request_start_time"

	/* token related keys */
	ContextKeyTokenUnlimited           ContextKey = "token_unlimited_quota"
	ContextKeyTokenKey                 ContextKey = "token_key"
	ContextKeyTokenId                  ContextKey = "token_id"
	ContextKeyTokenRoutingConfig       ContextKey = "token_routing_config"
	ContextKeyTokenGroup               ContextKey = "token_group"
	ContextKeyTokenSpecificChannelId   ContextKey = "specific_channel_id"
	ContextKeyTokenModelLimitEnabled   ContextKey = "token_model_limit_enabled"
	ContextKeyTokenModelLimit          ContextKey = "token_model_limit"
	ContextKeyTokenChannelLimitEnabled ContextKey = "token_channel_limit_enabled"
	ContextKeyTokenChannelLimit        ContextKey = "token_channel_limit"
	ContextKeyTokenCrossGroupRetry     ContextKey = "token_cross_group_retry"
	ContextKeyTokenAutoGroupFallback   ContextKey = "token_auto_group_fallback"
	ContextKeyTokenPackageEnabled      ContextKey = "token_package_enabled"
	ContextKeyTokenBillingMode         ContextKey = "token_billing_mode"
	ContextKeyTokenSourceType          ContextKey = "token_source_type"
	ContextKeyTokenMaxConcurrency      ContextKey = "token_max_concurrency"
	ContextKeyTokenWindowRequestLimit  ContextKey = "token_window_request_limit"
	ContextKeyTokenWindowSeconds       ContextKey = "token_window_seconds"

	/* channel related keys */
	ContextKeyChannelId                ContextKey = "channel_id"
	ContextKeyChannelName              ContextKey = "channel_name"
	ContextKeyChannelTag               ContextKey = "channel_tag"
	ContextKeyChannelCreateTime        ContextKey = "channel_create_time"
	ContextKeyChannelBaseUrl           ContextKey = "base_url"
	ContextKeyChannelVendor            ContextKey = "channel_vendor"
	ContextKeyReasoningAdaptation      ContextKey = "reasoning_adaptation_trace"
	ContextKeyChannelType              ContextKey = "channel_type"
	ContextKeyChannelSetting           ContextKey = "channel_setting"
	ContextKeyChannelOtherSetting      ContextKey = "channel_other_setting"
	ContextKeyChannelParamOverride     ContextKey = "param_override"
	ContextKeyChannelHeaderOverride    ContextKey = "header_override"
	ContextKeyChannelOrganization      ContextKey = "channel_organization"
	ContextKeyChannelAutoBan           ContextKey = "auto_ban"
	ContextKeyChannelModelMapping      ContextKey = "model_mapping"
	ContextKeyChannelStatusCodeMapping ContextKey = "status_code_mapping"
	ContextKeyChannelIsMultiKey        ContextKey = "channel_is_multi_key"
	ContextKeyChannelMultiKeyIndex     ContextKey = "channel_multi_key_index"
	ContextKeyChannelKey               ContextKey = "channel_key"

	ContextKeyAutoGroup           ContextKey = "auto_group"
	ContextKeyAutoGroupIndex      ContextKey = "auto_group_index"
	ContextKeyAutoGroupRetryIndex ContextKey = "auto_group_retry_index"

	/* user related keys */
	ContextKeyUserId           ContextKey = "id"
	ContextKeyUserSetting      ContextKey = "user_setting"
	ContextKeyUserQuota        ContextKey = "user_quota"
	ContextKeyUserStatus       ContextKey = "user_status"
	ContextKeyUserEmail        ContextKey = "user_email"
	ContextKeyUserGroup        ContextKey = "user_group"
	ContextKeyUserRole         ContextKey = "user_role"
	ContextKeyUsingGroup       ContextKey = "group"
	ContextKeyUserName         ContextKey = "username"
	ContextKeyAdminPermissions ContextKey = "admin_permissions"
	ContextKeyAdminRoles       ContextKey = "admin_roles"

	/* enterprise related keys */
	// 企业令牌请求与企业后台接口共用：付款企业、成员关系与企业内角色。
	ContextKeyEnterpriseId       ContextKey = "enterprise_id"
	ContextKeyEnterpriseMemberId ContextKey = "enterprise_member_id"
	ContextKeyEnterpriseRole     ContextKey = "enterprise_role"
	// 仅用于价格计算，不参与模型权限或渠道选路。
	ContextKeyEnterpriseBillingGroup  ContextKey = "enterprise_billing_group"
	ContextKeyPlaygroundPayerPrepared ContextKey = "playground_payer_prepared"
	// 平台管理员在平台后台操作企业时为真，不受企业内角色约束。
	ContextKeyEnterprisePlatform ContextKey = "enterprise_platform"

	ContextKeyLocalCountTokens ContextKey = "local_count_tokens"

	ContextKeySystemPromptOverride   ContextKey = "system_prompt_override"
	ContextKeyClaudeIncrementalCache ContextKey = "claude_incremental_cache"

	ContextKeyResponsesAutoContinue            ContextKey = "responses_auto_continue"
	ContextKeyResponsesAutoContinueFromChannel ContextKey = "responses_auto_continue_from_channel"
	ContextKeyResponsesAutoContinueToChannel   ContextKey = "responses_auto_continue_to_channel"
	ContextKeyResponsesAutoContinueEndReason   ContextKey = "responses_auto_continue_end_reason"
	ContextKeyResponsesStreamErrorWritten      ContextKey = "responses_stream_error_written"

	// ContextKeyFileSourcesToCleanup stores file sources that need cleanup when request ends
	ContextKeyFileSourcesToCleanup ContextKey = "file_sources_to_cleanup"

	// ContextKeyAdminRejectReason stores an admin-only reject/block reason extracted from upstream responses.
	// It is not returned to end users, but can be persisted into consume/error logs for debugging.
	ContextKeyAdminRejectReason ContextKey = "admin_reject_reason"

	// ContextKeyClaudeRefusalRetryAllowed stores whether Claude refusal retry is allowed for this request
	ContextKeyClaudeRefusalRetryAllowed ContextKey = "claude_refusal_retry_allowed"

	// ContextKeyLanguage stores the user's language preference for i18n
	ContextKeyLanguage ContextKey = "language"

	// ContextKeyClientID stores the detected client tool identifier (e.g., "claude-code", "cursor")
	ContextKeyClientID ContextKey = "client_id"
)
