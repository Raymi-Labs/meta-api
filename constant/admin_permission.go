package constant

import (
	"fmt"
	"sort"
	"strings"
)

// Granular admin RBAC permission codes grouped across 9 domains.
// Root users (RoleRootUser) implicitly possess all permissions and exclusive
// system-level capabilities that are never assignable via admin roles.
const (
	// 1. 工单与反馈 (Ticket & Feedback)
	PermTicketRead            = "ticket.read"
	PermTicketWrite           = "ticket.write"
	PermPartnerApplyManage    = "partner_apply.manage"
	PermDesktopFeedbackManage = "desktop_feedback.manage"

	// 2. 用户与风控 (User & Risk)
	PermUserRead   = "user.read"
	PermUserManage = "user.manage"
	PermUserQuota  = "user.quota"
	PermUserDelete = "user.delete"
	PermUserRisk   = "user.risk"

	// 3. 财务与票据 (Billing & Finance)
	PermBillingRead          = "billing.read"
	PermBillingTopupComplete = "billing.topup_complete"
	PermBillingWithdrawal    = "billing.withdrawal"
	PermBillingInvoice       = "billing.invoice"
	PermBillingRisk          = "billing.risk"

	// 4. 兑换码与订阅 (Redemption & Subscription)
	PermRedemptionRead     = "redemption.read"
	PermRedemptionManage   = "redemption.manage"
	PermSubscriptionRead   = "subscription.read"
	PermSubscriptionManage = "subscription.manage"

	// 5. 渠道与路由 (Channel, Upstream Account & Routing)
	PermChannelReadOwn        = "channel.read_own"
	PermChannelTestOwn        = "channel.test_own"
	PermChannelManageOwn      = "channel.manage_own"
	PermChannelRead           = "channel.read"
	PermChannelTest           = "channel.test"
	PermChannelManage         = "channel.manage"
	PermUpstreamAccountRead   = "upstream_account.read"
	PermUpstreamAccountManage = "upstream_account.manage"
	PermRoutingRead           = "routing.read"

	// 6. 模型与部署 (Model & Deployment)
	PermModelRead        = "model.read"
	PermModelManage      = "model.manage"
	PermDeploymentManage = "deployment.manage"

	// 7. 数据与日志 (Analytics & Logs)
	PermDashboardRead  = "dashboard.read"
	PermLogRead        = "log.read"
	PermLogExport      = "log.export"
	PermLogDelete      = "log.delete"
	PermLogContentRead = "log.content_read"

	// 8. 企业与推广 (Enterprise & Invite)
	PermEnterpriseRead   = "enterprise.read"
	PermEnterpriseManage = "enterprise.manage"
	PermInviteRead       = "invite.read"
	PermInviteManage     = "invite.manage"

	// 9. API 调试特权 (Relay Debug)
	PermRelaySpecifyChannel = "relay.specify_channel"
	PermRelayAdminModels    = "relay.admin_models"
)

const (
	AdminRoleCodeLegacyAdmin = "legacy_admin"
	AdminRoleCodeSupport     = "support"
	AdminRoleCodeChannelOps  = "channel_ops"
	AdminRoleCodeFinance     = "finance"
	AdminRoleCodeOperations  = "operations"
	AdminRoleCodeReadonly    = "readonly"
)

const (
	AdminPermissionRiskNormal    = "normal"
	AdminPermissionRiskSensitive = "sensitive"
	AdminPermissionRiskHigh      = "high"
)

type AdminPermissionMeta struct {
	Code        string   `json:"code"`
	Group       string   `json:"group"`
	GroupLabel  string   `json:"group_label"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Risk        string   `json:"risk"`
	DependsOn   []string `json:"depends_on,omitempty"`
}

type AdminRoleTemplate struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	IsSystem    bool     `json:"is_system"`
}

var adminPermissionCatalog = []AdminPermissionMeta{
	// 工单与反馈
	{Code: PermTicketRead, Group: "ticket", GroupLabel: "工单与反馈", Label: "查看工单", Description: "查看全站工单列表、详情、附件与待办计数", Risk: AdminPermissionRiskNormal},
	{Code: PermTicketWrite, Group: "ticket", GroupLabel: "工单与反馈", Label: "处理工单", Description: "回复工单、写内部备注、指派处理人、改状态与删附件", Risk: AdminPermissionRiskNormal, DependsOn: []string{PermTicketRead}},
	{Code: PermPartnerApplyManage, Group: "ticket", GroupLabel: "工单与反馈", Label: "供货商申请审核", Description: "查看并审核供货商合作申请（含报价与联系方式）", Risk: AdminPermissionRiskSensitive},
	{Code: PermDesktopFeedbackManage, Group: "ticket", GroupLabel: "工单与反馈", Label: "客户端反馈处理", Description: "查看与更新桌面客户端反馈状态", Risk: AdminPermissionRiskNormal},

	// 用户与风控
	{Code: PermUserRead, Group: "user", GroupLabel: "用户与风控", Label: "查看用户", Description: "查看/搜索全站用户、邀请关系、额度通知、绑定与 2FA 统计", Risk: AdminPermissionRiskNormal},
	{Code: PermUserManage, Group: "user", GroupLabel: "用户与风控", Label: "管理普通用户", Description: "创建/编辑普通用户资料、分组、密码、启停、解绑与重置 2FA/Passkey（不可改余额或操作员工/Root）", Risk: AdminPermissionRiskSensitive, DependsOn: []string{PermUserRead}},
	{Code: PermUserQuota, Group: "user", GroupLabel: "用户与风控", Label: "修改用户余额", Description: "直接调整普通用户账户额度（Quota）", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermUserRead, PermUserManage}},
	{Code: PermUserDelete, Group: "user", GroupLabel: "用户与风控", Label: "删除普通用户", Description: "软删除或硬删除普通用户账号", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermUserRead}},
	{Code: PermUserRisk, Group: "user", GroupLabel: "用户与风控", Label: "风控与内容安全", Description: "管理 IP 黑名单、审核内容安全违规与白名单", Risk: AdminPermissionRiskSensitive, DependsOn: []string{PermUserRead}},

	// 财务与票据
	{Code: PermBillingRead, Group: "billing", GroupLabel: "财务与票据", Label: "查看全站财务单据", Description: "查看全站支付记录、营收统计排行、提现列表、发票与支付风控单", Risk: AdminPermissionRiskSensitive},
	{Code: PermBillingTopupComplete, Group: "billing", GroupLabel: "财务与票据", Label: "人工补单", Description: "手动完成未入账充值订单", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermBillingRead}},
	{Code: PermBillingWithdrawal, Group: "billing", GroupLabel: "财务与票据", Label: "审核返佣提现", Description: "批准或驳回用户的邀请返佣提现申请", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermBillingRead}},
	{Code: PermBillingInvoice, Group: "billing", GroupLabel: "财务与票据", Label: "审核与开具发票", Description: "审核/驳回发票申请、渲染 PDF、重发邮件与同步支付单号", Risk: AdminPermissionRiskSensitive, DependsOn: []string{PermBillingRead}},
	{Code: PermBillingRisk, Group: "billing", GroupLabel: "财务与票据", Label: "处理支付风控", Description: "创建与处置支付风控工单", Risk: AdminPermissionRiskSensitive, DependsOn: []string{PermBillingRead}},

	// 兑换码与订阅
	{Code: PermRedemptionRead, Group: "redemption", GroupLabel: "兑换码与订阅", Label: "查看兑换码", Description: "查看/搜索兑换码及兑换码风控工单", Risk: AdminPermissionRiskNormal},
	{Code: PermRedemptionManage, Group: "redemption", GroupLabel: "兑换码与订阅", Label: "管理与签发兑换码", Description: "创建/修改/批量管理/删除兑换码，审核兑换码风控单", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermRedemptionRead}},
	{Code: PermSubscriptionRead, Group: "redemption", GroupLabel: "兑换码与订阅", Label: "查看订阅套餐", Description: "查看订阅套餐与用户订阅状态", Risk: AdminPermissionRiskNormal},
	{Code: PermSubscriptionManage, Group: "redemption", GroupLabel: "兑换码与订阅", Label: "管理与绑定订阅", Description: "创建/修改套餐，给用户绑定、赠送、作废或删除订阅", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermSubscriptionRead}},

	// 渠道与路由
	{Code: PermChannelReadOwn, Group: "channel", GroupLabel: "渠道与路由", Label: "查看本人渠道", Description: "仅查看归属本人的渠道列表、用量、标签与监控（不可见他人渠道，不含明文 Key）", Risk: AdminPermissionRiskNormal},
	{Code: PermChannelTestOwn, Group: "channel", GroupLabel: "渠道与路由", Label: "测试本人渠道", Description: "仅对归属本人的渠道执行测速、刷新余额、视频预检、探测模型更新与参数覆盖试运行", Risk: AdminPermissionRiskNormal, DependsOn: []string{PermChannelReadOwn}},
	{Code: PermChannelManageOwn, Group: "channel", GroupLabel: "渠道与路由", Label: "管理本人渠道", Description: "新增渠道，并对归属本人的渠道执行编辑、启停、复制、删除、多 Key、标签与 Codex/Ollama 管理", Risk: AdminPermissionRiskSensitive, DependsOn: []string{PermChannelReadOwn}},
	{Code: PermChannelRead, Group: "channel", GroupLabel: "渠道与路由", Label: "查看全部渠道", Description: "查看全站所有渠道列表、归属人、用量、额度策略、标签与监控（不含明文 Key）", Risk: AdminPermissionRiskNormal},
	{Code: PermChannelTest, Group: "channel", GroupLabel: "渠道与路由", Label: "测试与诊断全部渠道", Description: "对全站渠道执行测速、刷新余额、视频预检、探测模型更新与参数覆盖试运行", Risk: AdminPermissionRiskNormal, DependsOn: []string{PermChannelRead}},
	{Code: PermChannelManage, Group: "channel", GroupLabel: "渠道与路由", Label: "管理全部渠道", Description: "增删改/复制全站渠道、启停、多 Key、全局标签策略、转交归属与修复一致性（不含查看明文 Key）", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermChannelRead}},
	{Code: PermUpstreamAccountRead, Group: "channel", GroupLabel: "渠道与路由", Label: "查看上游账户", Description: "查看上游钱包账户、OpenRouter 财务、CRS/CPA 与只读现金报表", Risk: AdminPermissionRiskSensitive},
	{Code: PermUpstreamAccountManage, Group: "channel", GroupLabel: "渠道与路由", Label: "管理上游账户", Description: "增删改/同步上游账户、CRS/CPA 站点及余额预警设置（不含现金记账写入）", Risk: AdminPermissionRiskSensitive, DependsOn: []string{PermUpstreamAccountRead}},
	{Code: PermRoutingRead, Group: "channel", GroupLabel: "渠道与路由", Label: "查看智能路由与并发", Description: "只读查看渠道健康观测、分组概览、影子决策与并发状态", Risk: AdminPermissionRiskNormal},

	// 模型与部署
	{Code: PermModelRead, Group: "model", GroupLabel: "模型与部署", Label: "查看模型与厂商", Description: "查看模型元数据、厂商列表、预设组与缺失模型", Risk: AdminPermissionRiskNormal},
	{Code: PermModelManage, Group: "model", GroupLabel: "模型与部署", Label: "管理模型与厂商", Description: "增删改模型元数据、厂商、预设组及同步上游模型能力", Risk: AdminPermissionRiskSensitive, DependsOn: []string{PermModelRead}},
	{Code: PermDeploymentManage, Group: "model", GroupLabel: "模型与部署", Label: "管理模型部署", Description: "查看与管理 io.net 模型部署实例", Risk: AdminPermissionRiskSensitive},

	// 数据与日志
	{Code: PermDashboardRead, Group: "analytics", GroupLabel: "数据与日志", Label: "查看全站数据看板", Description: "查看全站统计、按用户查询、性能汇总、余额趋势（不受 30 天上限）", Risk: AdminPermissionRiskSensitive},
	{Code: PermLogRead, Group: "analytics", GroupLabel: "数据与日志", Label: "查看全站日志", Description: "查看全站使用日志（含渠道与失败诊断详情）、绘图日志、任务日志与分组汇总", Risk: AdminPermissionRiskSensitive},
	{Code: PermLogExport, Group: "analytics", GroupLabel: "数据与日志", Label: "导出全站日志", Description: "批量导出全站使用日志 CSV", Risk: AdminPermissionRiskSensitive, DependsOn: []string{PermLogRead}},
	{Code: PermLogDelete, Group: "analytics", GroupLabel: "数据与日志", Label: "删除历史日志", Description: "按时间批量清理全站历史使用日志", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermLogRead}},
	{Code: PermLogContentRead, Group: "analytics", GroupLabel: "数据与日志", Label: "查看与导出请求内容", Description: "查看和导出已记录的模型请求与返回对话内容（含提示词与回复，高敏感，默认仅 Root 持有）", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermLogRead}},

	// 企业与推广
	{Code: PermEnterpriseRead, Group: "enterprise", GroupLabel: "企业与推广", Label: "查看平台企业", Description: "查看企业申请、企业列表、成员/用量/流水/令牌/审计与只读待对账预留", Risk: AdminPermissionRiskSensitive},
	{Code: PermEnterpriseManage, Group: "enterprise", GroupLabel: "企业与推广", Label: "管理平台企业", Description: "审核企业申请、开通/编辑/冻结企业（入账/调账/结算/归档仍仅 Root）", Risk: AdminPermissionRiskSensitive, DependsOn: []string{PermEnterpriseRead}},
	{Code: PermInviteRead, Group: "enterprise", GroupLabel: "企业与推广", Label: "查看邀请层级", Description: "查看推广员层级、佣金账单、申请与风控信号", Risk: AdminPermissionRiskNormal},
	{Code: PermInviteManage, Group: "enterprise", GroupLabel: "企业与推广", Label: "管理邀请层级", Description: "修改邀请层级规则、审核/冻结/扣回推广员佣金（证件明文解密仍仅 Root）", Risk: AdminPermissionRiskHigh, DependsOn: []string{PermInviteRead}},

	// API 调试特权
	{Code: PermRelaySpecifyChannel, Group: "relay", GroupLabel: "API 调试特权", Label: "令牌指定渠道", Description: "允许本人 API 令牌使用 sk-xxx-渠道ID 指定渠道及配置令牌渠道白名单", Risk: AdminPermissionRiskSensitive},
	{Code: PermRelayAdminModels, Group: "relay", GroupLabel: "API 调试特权", Label: "访问管理员可见模型", Description: "可见并调用权限规则设为仅管理员（AdminOnly）的模型", Risk: AdminPermissionRiskNormal},
}

var adminPermissionMap = func() map[string]AdminPermissionMeta {
	m := make(map[string]AdminPermissionMeta, len(adminPermissionCatalog))
	for _, meta := range adminPermissionCatalog {
		m[meta.Code] = meta
	}
	return m
}()

var allAdminPermissionCodes = func() []string {
	codes := make([]string, 0, len(adminPermissionCatalog))
	for _, meta := range adminPermissionCatalog {
		codes = append(codes, meta.Code)
	}
	sort.Strings(codes)
	return codes
}()

// optInOnlyAdminPermissions lists ultra-sensitive permissions that Root always
// possesses, can explicitly assign to a role, and must never be auto-granted to
// legacy_admin or pre-RBAC fallback staff accounts.
var optInOnlyAdminPermissions = map[string]struct{}{
	PermLogContentRead: {},
}

var legacyAdminDefaultPermissionCodes = func() []string {
	codes := make([]string, 0, len(allAdminPermissionCodes))
	for _, code := range allAdminPermissionCodes {
		if _, optIn := optInOnlyAdminPermissions[code]; optIn {
			continue
		}
		codes = append(codes, code)
	}
	return codes
}()

var adminRoleTemplates = []AdminRoleTemplate{
	{
		Code:        AdminRoleCodeLegacyAdmin,
		Name:        "全权管理员",
		Description: "兼容历史普通管理员权限，包含除超级管理员独占项与显式高敏授权项外的全部后台权限",
		Permissions: legacyAdminDefaultPermissionCodes,
		IsSystem:    true,
	},
	{
		Code:        AdminRoleCodeSupport,
		Name:        "客服专员",
		Description: "处理用户工单与客户端反馈，只读查看用户、日志和财务单据以定位问题",
		Permissions: []string{
			PermTicketRead,
			PermTicketWrite,
			PermDesktopFeedbackManage,
			PermUserRead,
			PermLogRead,
			PermBillingRead,
		},
		IsSystem: true,
	},
	{
		Code:        AdminRoleCodeChannelOps,
		Name:        "渠道运维",
		Description: "负责添加渠道，测试和维护归属本人的渠道及模型配置",
		Permissions: []string{
			PermChannelReadOwn,
			PermChannelTestOwn,
			PermChannelManageOwn,
			PermModelRead,
			PermModelManage,
			PermRelaySpecifyChannel,
			PermRelayAdminModels,
		},
		IsSystem: true,
	},
	{
		Code:        AdminRoleCodeFinance,
		Name:        "财务审核",
		Description: "查看全站财务单据与看板，审核发票、返佣提现与支付风控",
		Permissions: []string{
			PermBillingRead,
			PermBillingInvoice,
			PermBillingWithdrawal,
			PermBillingRisk,
			PermRedemptionRead,
			PermDashboardRead,
		},
		IsSystem: true,
	},
	{
		Code:        AdminRoleCodeOperations,
		Name:        "运营管理",
		Description: "管理普通用户与风控、审核供货商申请、管理平台企业及查看全站看板",
		Permissions: []string{
			PermUserRead,
			PermUserManage,
			PermUserRisk,
			PermPartnerApplyManage,
			PermEnterpriseRead,
			PermEnterpriseManage,
			PermSubscriptionRead,
			PermDashboardRead,
		},
		IsSystem: true,
	},
	{
		Code:        AdminRoleCodeReadonly,
		Name:        "只读观察员",
		Description: "只读查看各类后台面板、日志与运行观测，不可执行任何修改操作",
		Permissions: []string{
			PermTicketRead,
			PermUserRead,
			PermBillingRead,
			PermRedemptionRead,
			PermSubscriptionRead,
			PermChannelRead,
			PermUpstreamAccountRead,
			PermRoutingRead,
			PermModelRead,
			PermDashboardRead,
			PermLogRead,
			PermEnterpriseRead,
			PermInviteRead,
		},
		IsSystem: true,
	},
}

func GetAdminPermissionCatalog() []AdminPermissionMeta {
	out := make([]AdminPermissionMeta, len(adminPermissionCatalog))
	for i, item := range adminPermissionCatalog {
		cp := item
		if len(item.DependsOn) > 0 {
			cp.DependsOn = append([]string(nil), item.DependsOn...)
		}
		out[i] = cp
	}
	return out
}

func AllAdminPermissionCodes() []string {
	out := make([]string, len(allAdminPermissionCodes))
	copy(out, allAdminPermissionCodes)
	return out
}

func LegacyAdminDefaultPermissionCodes() []string {
	out := make([]string, len(legacyAdminDefaultPermissionCodes))
	copy(out, legacyAdminDefaultPermissionCodes)
	return out
}

func GetAdminRoleTemplates() []AdminRoleTemplate {
	out := make([]AdminRoleTemplate, len(adminRoleTemplates))
	for i, tpl := range adminRoleTemplates {
		cp := tpl
		cp.Permissions = append([]string(nil), tpl.Permissions...)
		out[i] = cp
	}
	return out
}

// LegacyChannelOpsTemplatePermissions returns the pre-own-scope default permission
// set of the built-in channel_ops template so upgrades can migrate unmodified
// channel_ops roles to own-channel scope without overwriting Root customizations.
func LegacyChannelOpsTemplatePermissions() []string {
	return []string{
		PermChannelRead,
		PermChannelTest,
		PermChannelManage,
		PermRoutingRead,
		PermUpstreamAccountRead,
		PermModelRead,
		PermModelManage,
		PermLogRead,
		PermRelaySpecifyChannel,
		PermRelayAdminModels,
	}
}

func IsValidAdminPermission(code string) bool {
	_, ok := adminPermissionMap[strings.TrimSpace(code)]
	return ok
}

// NormalizeAdminPermissions validates, deduplicates, expands prerequisite dependencies,
// and sorts a list of permission codes.
func NormalizeAdminPermissions(perms []string) ([]string, error) {
	seen := make(map[string]struct{}, len(perms))
	var addWithDeps func(code string) error
	addWithDeps = func(code string) error {
		normalized := strings.TrimSpace(code)
		if normalized == "" {
			return nil
		}
		meta, ok := adminPermissionMap[normalized]
		if !ok {
			return fmt.Errorf("未知的权限项: %s", normalized)
		}
		if _, exists := seen[normalized]; exists {
			return nil
		}
		seen[normalized] = struct{}{}
		for _, dep := range meta.DependsOn {
			if err := addWithDeps(dep); err != nil {
				return err
			}
		}
		return nil
	}
	for _, raw := range perms {
		if err := addWithDeps(raw); err != nil {
			return nil, err
		}
	}
	result := make([]string, 0, len(seen))
	for code := range seen {
		result = append(result, code)
	}
	sort.Strings(result)
	return result, nil
}
