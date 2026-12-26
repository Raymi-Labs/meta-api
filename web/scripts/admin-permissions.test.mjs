import assert from 'node:assert/strict';
import test from 'node:test';
import {
  ADMIN_MODULE_PERMISSIONS,
  ADMIN_PERMISSIONS,
  getUserAdminRoles,
  hasAdminPerm,
  hasAnyAdminAccess,
  hasAnyAdminPerm,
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
  assert.equal(
    getEnterpriseEntry(root, { enabled: false }).state,
    'platform',
  );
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
  assert.equal(
    getEnterpriseEntry(support, { enabled: true }).state,
    'contact',
  );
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
