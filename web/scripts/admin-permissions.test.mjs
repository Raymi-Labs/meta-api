import assert from 'node:assert/strict';
import test from 'node:test';
import {
  ADMIN_MODULE_PERMISSIONS,
  ADMIN_PERMISSIONS,
  canManageAllChannels,
  canManageAnyChannels,
  canReadAllChannels,
  canReadAnyChannels,
  canTestAnyChannels,
  channelRowAccess,
  selectedChannelRows,
  getUserAdminRoles,
  hasAdminPerm,
  hasAnyAdminAccess,
  hasAnyAdminPerm,
  isOwnChannelsScopeOnly,
  isRootUser,
} from '../src/helpers/adminPermissions.js';
import { isDashboardAdmin } from '../src/helpers/dashboardQuery.js';
import { getEnterpriseEntry } from '../src/pages/Enterprise/enterpriseEntry.js';

test('root user always has all permissions and dashboard/enterprise access', () => {
  const root = { id: 1, role: 100, is_root: true, admin_permissions: [] };
  assert.equal(isRootUser(root), true);
  assert.equal(hasAdminPerm(ADMIN_PERMISSIONS.USER_QUOTA, root), true);
  assert.equal(hasAdminPerm(ADMIN_PERMISSIONS.LOG_DELETE, root), true);
  assert.equal(hasAnyAdminAccess(root), true);
  assert.equal(isDashboardAdmin(root), true);
  assert.equal(getEnterpriseEntry(root, { enabled: false }).state, 'platform');
});

test('support staff with only ticket permissions is isolated from dashboard, logs, billing, and enterprise', () => {
  const support = {
    id: 2,
    role: 10,
    is_root: false,
    admin_roles: [{ id: 2, code: 'support', name: '客服专员', enabled: true }],
    admin_permissions: [
      ADMIN_PERMISSIONS.TICKET_READ,
      ADMIN_PERMISSIONS.TICKET_WRITE,
    ],
  };
  assert.equal(isRootUser(support), false);
  assert.equal(hasAnyAdminAccess(support), true);
  assert.equal(hasAdminPerm(ADMIN_PERMISSIONS.TICKET_WRITE, support), true);
  assert.equal(
    hasAnyAdminPerm(ADMIN_MODULE_PERMISSIONS.ticketAdmin, support),
    true,
  );
  assert.equal(
    hasAnyAdminPerm(ADMIN_MODULE_PERMISSIONS.channel, support),
    false,
  );
  assert.equal(hasAdminPerm(ADMIN_PERMISSIONS.USER_QUOTA, support), false);
  assert.equal(hasAdminPerm(ADMIN_PERMISSIONS.BILLING_READ, support), false);
  assert.equal(isDashboardAdmin(support), false);
  assert.equal(getEnterpriseEntry(support, { enabled: true }).state, 'contact');
  assert.equal(getUserAdminRoles(support).length, 1);
});

test('staff with empty admin_permissions array has zero admin access', () => {
  const revoked = {
    id: 3,
    role: 10,
    is_root: false,
    admin_roles: [],
    admin_permissions: [],
  };
  assert.equal(hasAnyAdminAccess(revoked), false);
  assert.equal(hasAdminPerm(ADMIN_PERMISSIONS.TICKET_READ, revoked), false);
  assert.equal(isDashboardAdmin(revoked), false);
});

test('pre-RBAC cached admin user without admin_permissions field keeps temporary fallback until /self refreshes', () => {
  const legacyCached = { id: 4, role: 10 };
  assert.equal(hasAnyAdminAccess(legacyCached), true);
  assert.equal(isDashboardAdmin(legacyCached), true);
  assert.equal(
    getEnterpriseEntry(legacyCached, { enabled: true }).state,
    'platform',
  );
});

test('common user has zero admin permissions', () => {
  const user = { id: 5, role: 1, admin_permissions: [] };
  assert.equal(hasAnyAdminAccess(user), false);
  assert.equal(hasAdminPerm(ADMIN_PERMISSIONS.USER_READ, user), false);
  assert.equal(isDashboardAdmin(user), false);
});

test('channel_ops with own-channel permissions can access channel module only in own-channel scope', () => {
  const ops = {
    id: 6,
    role: 10,
    is_root: false,
    admin_roles: [
      { id: 3, code: 'channel_ops', name: '渠道运维', enabled: true },
    ],
    admin_permissions: [
      ADMIN_PERMISSIONS.CHANNEL_READ_OWN,
      ADMIN_PERMISSIONS.CHANNEL_TEST_OWN,
      ADMIN_PERMISSIONS.CHANNEL_MANAGE_OWN,
      ADMIN_PERMISSIONS.MODEL_READ,
      ADMIN_PERMISSIONS.MODEL_MANAGE,
      ADMIN_PERMISSIONS.RELAY_SPECIFY_CHANNEL,
    ],
  };
  assert.equal(hasAnyAdminPerm(ADMIN_MODULE_PERMISSIONS.channel, ops), true);
  assert.equal(canReadAnyChannels(ops), true);
  assert.equal(canReadAllChannels(ops), false);
  assert.equal(canTestAnyChannels(ops), true);
  assert.equal(canManageAnyChannels(ops), true);
  assert.equal(canManageAllChannels(ops), false);
  assert.equal(isOwnChannelsScopeOnly(ops), true);
  assert.equal(hasAdminPerm(ADMIN_PERMISSIONS.LOG_READ, ops), false);
  assert.equal(hasAdminPerm(ADMIN_PERMISSIONS.ROUTING_READ, ops), false);
});

test('channel_ops combined with readonly gets global channel read while keeping manage scoped to own', () => {
  const hybrid = {
    id: 7,
    role: 10,
    is_root: false,
    admin_permissions: [
      ADMIN_PERMISSIONS.CHANNEL_READ_OWN,
      ADMIN_PERMISSIONS.CHANNEL_MANAGE_OWN,
      ADMIN_PERMISSIONS.CHANNEL_READ,
    ],
  };
  assert.equal(canReadAllChannels(hybrid), true);
  assert.equal(canManageAnyChannels(hybrid), true);
  assert.equal(canManageAllChannels(hybrid), false);
  assert.equal(isOwnChannelsScopeOnly(hybrid), false);
});

test('mixed channel permissions apply independently to rows, groups and selected children', () => {
  const hybrid = {
    id: 7,
    role: 10,
    admin_permissions: ['channel.read', 'channel.manage_own', 'channel.test'],
  };
  const own = { id: 4, created_by: 7 };
  const other = { id: 9, created_by: 2 };
  const group = { id: '4', children: [own, other] };
  const { canManageChannel, canTestChannel } = channelRowAccess(hybrid);
  assert.equal(canManageChannel(own), true);
  assert.equal(canManageChannel(other), false);
  assert.equal(canManageChannel({ id: 8, created_by: 0 }), false);
  assert.equal(canManageChannel(group), false);
  assert.equal(canTestChannel(group), true);
  assert.deepEqual(selectedChannelRows([own, group], canManageChannel), [own]);
  const root = { id: 1, role: 100 };
  assert.deepEqual(
    selectedChannelRows(
      [own, group, other],
      channelRowAccess(root).canManageChannel,
    ),
    [own, other],
  );
  assert.equal(channelRowAccess(root, '7').canManageChannel(group), false);
  assert.equal(channelRowAccess(root, '7').canManageChannel(own), true);
  const partial = { children: [own], partialTag: true };
  assert.equal(channelRowAccess(root).canManageChannel(partial), false);
  assert.equal(channelRowAccess(root).canTestChannel(partial), false);
  assert.equal(channelRowAccess(root).canManageChannel(own), true);
  assert.equal(
    channelRowAccess({
      id: 7,
      role: 10,
      admin_permissions: ['channel.read_own'],
    }).canTestChannel(own),
    false,
  );
});
