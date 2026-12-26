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

import React, { useEffect, useMemo, useState } from 'react';
import {
  Banner,
  Modal,
  Select,
  Space,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';

const { Text } = Typography;

const AssignUserRolesModal = ({
  visible,
  onCancel,
  onConfirm,
  user,
  adminRoles = [],
  t,
}) => {
  const [selectedRoleIds, setSelectedRoleIds] = useState([]);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (!visible || !user) return;
    const currentIds = Array.isArray(user.admin_roles)
      ? user.admin_roles.map((role) => role.id)
      : [];
    setSelectedRoleIds(currentIds);
  }, [visible, user]);

  const roleMap = useMemo(() => {
    const map = new Map();
    for (const role of adminRoles) {
      map.set(role.id, role);
    }
    return map;
  }, [adminRoles]);

  const effectivePermissions = useMemo(() => {
    const set = new Set();
    for (const id of selectedRoleIds) {
      const role = roleMap.get(id);
      if (role && role.enabled !== false && Array.isArray(role.permissions)) {
        for (const perm of role.permissions) {
          set.add(perm);
        }
      }
    }
    return Array.from(set).sort();
  }, [selectedRoleIds, roleMap]);

  const optionList = useMemo(
    () =>
      adminRoles.map((role) => ({
        value: role.id,
        label:
          role.enabled === false
            ? `${role.name} (${t('已停用')})`
            : `${role.name} (${Array.isArray(role.permissions) ? role.permissions.length : 0})`,
      })),
    [adminRoles, t],
  );

  const handleOk = async () => {
    if (!user?.id) return;
    setSubmitting(true);
    try {
      const ok = await onConfirm?.(user.id, selectedRoleIds);
      if (ok) {
        onCancel?.();
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal
      title={t('分配后台角色')}
      visible={visible}
      onOk={handleOk}
      onCancel={onCancel}
      confirmLoading={submitting}
      okText={t('保存')}
      cancelText={t('取消')}
      width={540}
      centered
    >
      {user && (
        <div className='space-y-4'>
          <div>
            <Text type='secondary'>
              {t('目标用户')}：{user.username} (ID: {user.id})
            </Text>
          </div>

          <div>
            <Text strong className='block mb-1.5'>
              {t('后台角色（支持多选，权限取并集）')}
            </Text>
            <Select
              multiple
              filter
              showClear
              style={{ width: '100%' }}
              value={selectedRoleIds}
              onChange={(vals) =>
                setSelectedRoleIds(Array.isArray(vals) ? vals : [])
              }
              optionList={optionList}
              placeholder={t('留空则设为普通用户')}
            />
          </div>

          {selectedRoleIds.length === 0 ? (
            <Banner
              type='warning'
              fullMode={false}
              description={t(
                '未选择任何后台角色时，该用户将恢复为普通用户，并立即失去全部后台管理权限。',
              )}
            />
          ) : (
            <div className='rounded-lg border border-[var(--semi-color-border)] p-3'>
              <div className='flex items-center justify-between mb-2'>
                <Text strong size='small'>
                  {t('合并后实际生效权限')}
                </Text>
                <Tag color='cyan' size='small'>
                  {effectivePermissions.length}
                </Tag>
              </div>
              {effectivePermissions.length === 0 ? (
                <Text type='tertiary' size='small'>
                  {t('所选角色当前未启用或未勾选任何权限')}
                </Text>
              ) : (
                <Space wrap spacing={4}>
                  {effectivePermissions.map((perm) => (
                    <Tag key={perm} size='small' color='light-blue'>
                      {perm}
                    </Tag>
                  ))}
                </Space>
              )}
            </div>
          )}
        </div>
      )}
    </Modal>
  );
};

export default AssignUserRolesModal;
