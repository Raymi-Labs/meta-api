/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

function readStoredUser() {
  if (typeof localStorage === 'undefined') return null;
  const raw = localStorage.getItem('user');
  if (!raw) return null;
  try {
    return JSON.parse(raw);
  } catch {
    return null;
  }
}

export const ADMIN_PERMISSIONS = {
  // 工单与反馈
  TICKET_READ: 'ticket.read',
  TICKET_WRITE: 'ticket.write',
  PARTNER_APPLY_MANAGE: 'partner_apply.manage',
  DESKTOP_FEEDBACK_MANAGE: 'desktop_feedback.manage',

  // 用户与风控
  USER_READ: 'user.read',
  USER_MANAGE: 'user.manage',
  USER_QUOTA: 'user.quota',
  USER_DELETE: 'user.delete',
  USER_RISK: 'user.risk',

  // 财务与票据
  BILLING_READ: 'billing.read',
  BILLING_TOPUP_COMPLETE: 'billing.topup_complete',
  BILLING_WITHDRAWAL: 'billing.withdrawal',
  BILLING_INVOICE: 'billing.invoice',
  BILLING_RISK: 'billing.risk',

  // 兑换码与订阅
  REDEMPTION_READ: 'redemption.read',
  REDEMPTION_MANAGE: 'redemption.manage',
  SUBSCRIPTION_READ: 'subscription.read',
  SUBSCRIPTION_MANAGE: 'subscription.manage',

  // 渠道与路由
  CHANNEL_READ_OWN: 'channel.read_own',
  CHANNEL_TEST_OWN: 'channel.test_own',
  CHANNEL_MANAGE_OWN: 'channel.manage_own',
  CHANNEL_READ: 'channel.read',
  CHANNEL_TEST: 'channel.test',
  CHANNEL_MANAGE: 'channel.manage',
  UPSTREAM_ACCOUNT_READ: 'upstream_account.read',
  UPSTREAM_ACCOUNT_MANAGE: 'upstream_account.manage',
  ROUTING_READ: 'routing.read',

  // 模型与部署
  MODEL_READ: 'model.read',
  MODEL_MANAGE: 'model.manage',
  DEPLOYMENT_MANAGE: 'deployment.manage',

  // 数据与日志
  DASHBOARD_READ: 'dashboard.read',
  LOG_READ: 'log.read',
  LOG_EXPORT: 'log.export',
  LOG_DELETE: 'log.delete',
  LOG_CONTENT_READ: 'log.content_read',

  // 企业与推广
  ENTERPRISE_READ: 'enterprise.read',
  ENTERPRISE_MANAGE: 'enterprise.manage',
  INVITE_READ: 'invite.read',
  INVITE_MANAGE: 'invite.manage',

  // API 调试特权
  RELAY_SPECIFY_CHANNEL: 'relay.specify_channel',
  RELAY_ADMIN_MODELS: 'relay.admin_models',
};

export const ALL_ADMIN_PERMISSIONS = Object.values(ADMIN_PERMISSIONS);

export const ADMIN_MODULE_PERMISSIONS = {
  upstreamAccounts: [
    ADMIN_PERMISSIONS.UPSTREAM_ACCOUNT_READ,
    ADMIN_PERMISSIONS.UPSTREAM_ACCOUNT_MANAGE,
  ],
  channel: [
    ADMIN_PERMISSIONS.CHANNEL_READ_OWN,
    ADMIN_PERMISSIONS.CHANNEL_TEST_OWN,
    ADMIN_PERMISSIONS.CHANNEL_MANAGE_OWN,
    ADMIN_PERMISSIONS.CHANNEL_READ,
    ADMIN_PERMISSIONS.CHANNEL_TEST,
    ADMIN_PERMISSIONS.CHANNEL_MANAGE,
  ],
  subscription: [
    ADMIN_PERMISSIONS.SUBSCRIPTION_READ,
    ADMIN_PERMISSIONS.SUBSCRIPTION_MANAGE,
  ],
  models: [ADMIN_PERMISSIONS.MODEL_READ, ADMIN_PERMISSIONS.MODEL_MANAGE],
  deployment: [ADMIN_PERMISSIONS.DEPLOYMENT_MANAGE],
  redemption: [
    ADMIN_PERMISSIONS.REDEMPTION_READ,
    ADMIN_PERMISSIONS.REDEMPTION_MANAGE,
  ],
  user: [
    ADMIN_PERMISSIONS.USER_READ,
    ADMIN_PERMISSIONS.USER_MANAGE,
    ADMIN_PERMISSIONS.USER_QUOTA,
    ADMIN_PERMISSIONS.USER_DELETE,
    ADMIN_PERMISSIONS.USER_RISK,
  ],
  ticketAdmin: [
    ADMIN_PERMISSIONS.TICKET_READ,
    ADMIN_PERMISSIONS.TICKET_WRITE,
    ADMIN_PERMISSIONS.PARTNER_APPLY_MANAGE,
    ADMIN_PERMISSIONS.DESKTOP_FEEDBACK_MANAGE,
  ],
  smartRouting: [ADMIN_PERMISSIONS.ROUTING_READ],
  enterpriseAdmin: [
    ADMIN_PERMISSIONS.ENTERPRISE_READ,
    ADMIN_PERMISSIONS.ENTERPRISE_MANAGE,
  ],
  inviteAdmin: [ADMIN_PERMISSIONS.INVITE_READ, ADMIN_PERMISSIONS.INVITE_MANAGE],
};

function resolveUser(user) {
  return user !== undefined ? user : readStoredUser();
}

export function isRootUser(user) {
  const target = resolveUser(user);
  return Boolean(
    target && (target.is_root === true || Number(target.role) >= 100),
  );
}

export function getUserAdminRoles(user) {
  const target = resolveUser(user);
  return Array.isArray(target?.admin_roles) ? target.admin_roles : [];
}

export function getUserAdminPermissionSet(user) {
  const target = resolveUser(user);
  if (!target) return new Set();
  if (isRootUser(target)) {
    return new Set(ALL_ADMIN_PERMISSIONS);
  }
  if (Array.isArray(target.admin_permissions)) {
    return new Set(target.admin_permissions);
  }
  // Backward compatibility before /api/user/self refreshes a pre-RBAC cached user object.
  // Never auto-grant opt-in ultra-sensitive permissions (like LOG_CONTENT_READ) to non-root.
  if (Number(target.role) >= 10) {
    return new Set(
      ALL_ADMIN_PERMISSIONS.filter(
        (perm) => perm !== ADMIN_PERMISSIONS.LOG_CONTENT_READ,
      ),
    );
  }
  return new Set();
}

export function hasAdminPerm(perm, user) {
  const target = resolveUser(user);
  if (!target) return false;
  if (isRootUser(target)) return true;
  if (!perm) return false;
  return getUserAdminPermissionSet(target).has(perm);
}

export function hasAnyAdminPerm(perms, user) {
  const target = resolveUser(user);
  if (!target) return false;
  if (isRootUser(target)) return true;
  if (!Array.isArray(perms) || perms.length === 0) {
    return hasAnyAdminAccess(target);
  }
  const set = getUserAdminPermissionSet(target);
  return perms.some((perm) => set.has(perm));
}

export function hasAnyAdminAccess(user) {
  const target = resolveUser(user);
  if (!target) return false;
  if (isRootUser(target)) return true;
  return getUserAdminPermissionSet(target).size > 0;
}

export function canReadAllChannels(user) {
  return hasAdminPerm(ADMIN_PERMISSIONS.CHANNEL_READ, user);
}

export function canReadAnyChannels(user) {
  return hasAnyAdminPerm(
    [ADMIN_PERMISSIONS.CHANNEL_READ, ADMIN_PERMISSIONS.CHANNEL_READ_OWN],
    user,
  );
}

export function canTestAnyChannels(user) {
  return hasAnyAdminPerm(
    [ADMIN_PERMISSIONS.CHANNEL_TEST, ADMIN_PERMISSIONS.CHANNEL_TEST_OWN],
    user,
  );
}

export function canManageAllChannels(user) {
  return hasAdminPerm(ADMIN_PERMISSIONS.CHANNEL_MANAGE, user);
}

export function canManageAnyChannels(user) {
  return hasAnyAdminPerm(
    [ADMIN_PERMISSIONS.CHANNEL_MANAGE, ADMIN_PERMISSIONS.CHANNEL_MANAGE_OWN],
    user,
  );
}

export function isOwnChannelsScopeOnly(user) {
  const target = resolveUser(user);
  if (!target || isRootUser(target)) return false;
  if (hasAdminPerm(ADMIN_PERMISSIONS.CHANNEL_READ, target)) return false;
  return hasAnyAdminPerm(
    [
      ADMIN_PERMISSIONS.CHANNEL_READ_OWN,
      ADMIN_PERMISSIONS.CHANNEL_TEST_OWN,
      ADMIN_PERMISSIONS.CHANNEL_MANAGE_OWN,
    ],
    target,
  );
}

// A staff member can have global read access alongside own-only write/test.
// A tag action affects the complete group; do not offer it on a partial view.
export function channelRowAccess(user, ownerFilter = '') {
  const permissions = getUserAdminPermissionSet(user);
  const userID = Number(resolveUser(user)?.id);
  const allows = (all, own) => {
    const global = permissions.has(all);
    const ownOnly = permissions.has(own) && userID > 0;
    const allowed = (channel) =>
      global || (ownOnly && Number(channel?.created_by) === userID);
    return (row) =>
      Array.isArray(row?.children)
        ? ownerFilter === '' &&
          !row.partialTag &&
          row.children.length > 0 &&
          row.children.every(allowed)
        : allowed(row);
  };
  return {
    canManageChannel: allows(
      ADMIN_PERMISSIONS.CHANNEL_MANAGE,
      ADMIN_PERMISSIONS.CHANNEL_MANAGE_OWN,
    ),
    canTestChannel: allows(
      ADMIN_PERMISSIONS.CHANNEL_TEST,
      ADMIN_PERMISSIONS.CHANNEL_TEST_OWN,
    ),
  };
}

export function selectedChannelRows(rows, canManageChannel) {
  const unique = new Map();
  for (const row of rows) {
    for (const channel of row.children ?? [row]) {
      if (
        Number.isInteger(channel.id) &&
        channel.id > 0 &&
        canManageChannel(channel)
      ) {
        unique.set(channel.id, channel);
      }
    }
  }
  return [...unique.values()];
}
