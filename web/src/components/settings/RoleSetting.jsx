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

import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Checkbox,
  Empty,
  Input,
  Modal,
  Select,
  SideSheet,
  Space,
  Spin,
  Switch,
  Table,
  Tag,
  TextArea,
  Tooltip,
  Typography,
} from '@douyinfe/semi-ui';
import {
  Copy,
  Edit3,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Users,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { API, showError, showSuccess } from '../../helpers';
import { useIsMobile } from '../../hooks/common/useIsMobile';

const { Text, Title } = Typography;

const RISK_TAG_COLOR = {
  high: 'red',
  sensitive: 'orange',
  normal: 'grey',
};

const RoleSetting = () => {
  const { t } = useTranslation();
  const isMobile = useIsMobile();

  const [loading, setLoading] = useState(false);
  const [roles, setRoles] = useState([]);
  const [permissionsMeta, setPermissionsMeta] = useState([]);
  const [templates, setTemplates] = useState([]);

  // Editor state
  const [editorVisible, setEditorVisible] = useState(false);
  const [saving, setSaving] = useState(false);
  const [editingRole, setEditingRole] = useState(null);
  const [draftName, setDraftName] = useState('');
  const [draftCode, setDraftCode] = useState('');
  const [draftDescription, setDraftDescription] = useState('');
  const [draftEnabled, setDraftEnabled] = useState(true);
  const [draftPermissions, setDraftPermissions] = useState([]);

  // Members modal state
  const [membersVisible, setMembersVisible] = useState(false);
  const [membersRole, setMembersRole] = useState(null);
  const [membersLoading, setMembersLoading] = useState(false);
  const [members, setMembers] = useState([]);
  const [removingUserId, setRemovingUserId] = useState(0);

  const permissionByCode = useMemo(() => {
    const map = new Map();
    for (const item of permissionsMeta) {
      map.set(item.code, item);
    }
    return map;
  }, [permissionsMeta]);

  const permissionGroups = useMemo(() => {
    const groups = [];
    const byKey = new Map();
    for (const item of permissionsMeta) {
      if (!byKey.has(item.group)) {
        const groupObj = {
          key: item.group,
          label: item.group_label,
          items: [],
        };
        byKey.set(item.group, groupObj);
        groups.push(groupObj);
      }
      byKey.get(item.group).items.push(item);
    }
    return groups;
  }, [permissionsMeta]);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [metaRes, rolesRes] = await Promise.all([
        API.get('/api/admin/roles/meta'),
        API.get('/api/admin/roles'),
      ]);
      if (metaRes?.data?.success) {
        setPermissionsMeta(metaRes.data.data?.permissions || []);
        setTemplates(metaRes.data.data?.templates || []);
      }
      if (rolesRes?.data?.success) {
        setRoles(rolesRes.data.data || []);
      } else {
        showError(rolesRes?.data?.message || t('加载角色列表失败'));
      }
    } catch (error) {
      showError(error?.message || t('加载角色列表失败'));
    } finally {
      setLoading(false);
    }
  }, [t]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const openCreateEditor = () => {
    setEditingRole(null);
    setDraftName('');
    setDraftCode('');
    setDraftDescription('');
    setDraftEnabled(true);
    setDraftPermissions([]);
    setEditorVisible(true);
  };

  const openEditEditor = (role) => {
    setEditingRole(role);
    setDraftName(role.name || '');
    setDraftCode(role.code || '');
    setDraftDescription(role.description || '');
    setDraftEnabled(role.enabled !== false);
    setDraftPermissions(
      Array.isArray(role.permissions) ? [...role.permissions] : [],
    );
    setEditorVisible(true);
  };

  const openCloneEditor = (role) => {
    setEditingRole(null);
    setDraftName(`${role.name || ''}_${t('副本')}`);
    setDraftCode('');
    setDraftDescription(role.description || '');
    setDraftEnabled(true);
    setDraftPermissions(
      Array.isArray(role.permissions) ? [...role.permissions] : [],
    );
    setEditorVisible(true);
  };

  // Toggle a single permission while preserving dependency invariants:
  // checking a write permission auto-adds its depends_on prerequisites;
  // unchecking a prerequisite auto-removes permissions depending on it.
  const togglePermission = (code, checked) => {
    setDraftPermissions((prev) => {
      const next = new Set(prev);
      if (checked) {
        const addWithDeps = (permCode) => {
          next.add(permCode);
          const meta = permissionByCode.get(permCode);
          if (meta?.depends_on) {
            for (const dep of meta.depends_on) {
              if (!next.has(dep)) addWithDeps(dep);
            }
          }
        };
        addWithDeps(code);
      } else {
        const removeWithDependents = (permCode) => {
          next.delete(permCode);
          for (const item of permissionsMeta) {
            if (
              next.has(item.code) &&
              Array.isArray(item.depends_on) &&
              item.depends_on.includes(permCode)
            ) {
              removeWithDependents(item.code);
            }
          }
        };
        removeWithDependents(code);
      }
      return Array.from(next);
    });
  };

  const toggleGroupPermissions = (group, selectAll) => {
    setDraftPermissions((prev) => {
      const next = new Set(prev);
      if (selectAll) {
        for (const item of group.items) {
          next.add(item.code);
          if (item.depends_on) {
            for (const dep of item.depends_on) next.add(dep);
          }
        }
      } else {
        for (const item of group.items) {
          next.delete(item.code);
          for (const candidate of permissionsMeta) {
            if (
              Array.isArray(candidate.depends_on) &&
              candidate.depends_on.includes(item.code)
            ) {
              next.delete(candidate.code);
            }
          }
        }
      }
      return Array.from(next);
    });
  };

  const applyTemplate = (templateCode) => {
    const tpl = templates.find((item) => item.code === templateCode);
    if (!tpl) return;
    setDraftPermissions(
      Array.isArray(tpl.permissions) ? [...tpl.permissions] : [],
    );
    if (!editingRole && !draftName.trim()) {
      setDraftName(tpl.name);
      setDraftDescription(tpl.description || '');
    }
  };

  const saveRole = async () => {
    if (!draftName.trim()) {
      showError(t('请输入角色名称'));
      return;
    }
    setSaving(true);
    try {
      const payload = {
        name: draftName.trim(),
        description: draftDescription.trim(),
        permissions: draftPermissions,
        enabled: draftEnabled,
      };
      if (!editingRole && draftCode.trim()) {
        payload.code = draftCode.trim();
      }
      const res = editingRole
        ? await API.put(`/api/admin/roles/${editingRole.id}`, payload)
        : await API.post('/api/admin/roles', payload);
      if (res?.data?.success) {
        showSuccess(editingRole ? t('角色已更新') : t('角色已创建'));
        setEditorVisible(false);
        await loadAll();
      } else {
        showError(res?.data?.message || t('保存角色失败'));
      }
    } catch (error) {
      showError(error?.message || t('保存角色失败'));
    } finally {
      setSaving(false);
    }
  };

  const handleToggleEnabled = async (role, checked) => {
    try {
      const res = await API.put(`/api/admin/roles/${role.id}`, {
        name: role.name,
        description: role.description,
        permissions: role.permissions || [],
        enabled: checked,
      });
      if (res?.data?.success) {
        showSuccess(checked ? t('角色已启用') : t('角色已停用'));
        await loadAll();
      } else {
        showError(res?.data?.message || t('更新角色状态失败'));
      }
    } catch (error) {
      showError(error?.message || t('更新角色状态失败'));
    }
  };

  const handleDeleteRole = (role) => {
    Modal.confirm({
      title: t('确认删除角色'),
      content: t('确定要删除角色「{{name}}」吗？此操作不可恢复。', {
        name: role.name,
      }),
      okType: 'danger',
      onOk: async () => {
        try {
          const res = await API.delete(`/api/admin/roles/${role.id}`);
          if (res?.data?.success) {
            showSuccess(t('角色已删除'));
            await loadAll();
          } else {
            showError(res?.data?.message || t('删除角色失败'));
          }
        } catch (error) {
          showError(error?.message || t('删除角色失败'));
        }
      },
    });
  };

  const openMembersModal = async (role) => {
    setMembersRole(role);
    setMembersVisible(true);
    setMembersLoading(true);
    try {
      const res = await API.get(`/api/admin/roles/${role.id}/members`);
      if (res?.data?.success) {
        setMembers(res.data.data || []);
      } else {
        showError(res?.data?.message || t('加载成员列表失败'));
      }
    } catch (error) {
      showError(error?.message || t('加载成员列表失败'));
    } finally {
      setMembersLoading(false);
    }
  };

  const handleRemoveMember = async (member) => {
    if (!membersRole) return;
    setRemovingUserId(member.user_id);
    try {
      const res = await API.delete(
        `/api/admin/roles/${membersRole.id}/members/${member.user_id}`,
      );
      if (res?.data?.success) {
        showSuccess(t('已移出该角色'));
        setMembers((prev) =>
          prev.filter((item) => item.user_id !== member.user_id),
        );
        await loadAll();
      } else {
        showError(res?.data?.message || t('移出成员失败'));
      }
    } catch (error) {
      showError(error?.message || t('移出成员失败'));
    } finally {
      setRemovingUserId(0);
    }
  };

  const renderRiskTag = (risk) => {
    if (risk === 'high') {
      return (
        <Tag size='small' color={RISK_TAG_COLOR.high}>
          {t('高危')}
        </Tag>
      );
    }
    if (risk === 'sensitive') {
      return (
        <Tag size='small' color={RISK_TAG_COLOR.sensitive}>
          {t('敏感')}
        </Tag>
      );
    }
    return null;
  };

  const columns = [
    {
      title: t('角色名称'),
      dataIndex: 'name',
      render: (text, record) => (
        <div>
          <Space spacing={6}>
            <Text strong>{text}</Text>
            {record.is_system && (
              <Tag size='small' color='blue'>
                {t('内置')}
              </Tag>
            )}
          </Space>
          <div className='text-xs text-[var(--semi-color-text-2)]'>
            {record.code}
          </div>
        </div>
      ),
    },
    {
      title: t('说明'),
      dataIndex: 'description',
      render: (text) => (
        <Text type='secondary' className='text-sm'>
          {text || '-'}
        </Text>
      ),
    },
    {
      title: t('权限数'),
      dataIndex: 'permissions',
      width: 110,
      render: (perms) => (
        <Tag color='cyan' shape='circle'>
          {Array.isArray(perms) ? perms.length : 0} / {permissionsMeta.length}
        </Tag>
      ),
    },
    {
      title: t('成员数'),
      dataIndex: 'member_count',
      width: 110,
      render: (count, record) => (
        <Button
          size='small'
          theme='borderless'
          icon={<Users size={14} />}
          onClick={() => openMembersModal(record)}
        >
          {count || 0}
        </Button>
      ),
    },
    {
      title: t('状态'),
      dataIndex: 'enabled',
      width: 90,
      render: (enabled, record) => (
        <Switch
          size='small'
          checked={enabled !== false}
          onChange={(checked) => handleToggleEnabled(record, checked)}
        />
      ),
    },
    {
      title: t('操作'),
      dataIndex: 'actions',
      width: 220,
      render: (_, record) => {
        const deleteReason = record.is_system
          ? t('内置系统角色不可删除，可选择停用')
          : record.member_count > 0
            ? t('请先移除该角色下的成员后再删除')
            : '';
        return (
          <Space>
            <Button
              size='small'
              type='tertiary'
              icon={<Edit3 size={14} />}
              onClick={() => openEditEditor(record)}
            >
              {t('编辑')}
            </Button>
            <Button
              size='small'
              type='tertiary'
              icon={<Copy size={14} />}
              onClick={() => openCloneEditor(record)}
            >
              {t('复制')}
            </Button>
            <Tooltip content={deleteReason || t('删除角色')}>
              <span>
                <Button
                  size='small'
                  type='danger'
                  icon={<Trash2 size={14} />}
                  disabled={Boolean(deleteReason)}
                  onClick={() => handleDeleteRole(record)}
                />
              </span>
            </Tooltip>
          </Space>
        );
      },
    },
  ];

  const draftPermSet = useMemo(
    () => new Set(draftPermissions),
    [draftPermissions],
  );

  return (
    <div className='space-y-4'>
      <Banner
        type='info'
        fullMode={false}
        description={t(
          '超级管理员始终拥有全部权限与系统设置能力。在此创建或调整后台角色后，可前往「用户管理」为员工分配一个或多个角色（权限取并集），权限变更立即生效。',
        )}
      />

      <Card>
        <div className='flex flex-wrap items-center justify-between gap-3 mb-4'>
          <div className='flex items-center gap-2'>
            <ShieldCheck size={20} />
            <div>
              <Title heading={5} style={{ margin: 0 }}>
                {t('后台角色管理')}
              </Title>
              <Text type='tertiary' size='small'>
                {t(
                  '系统设置、角色管理、渠道明文密钥、企业入账/调账/归档及现金记账写入始终仅限超级管理员。',
                )}
              </Text>
            </div>
          </div>
          <Space>
            <Button
              type='tertiary'
              icon={<RefreshCw size={14} />}
              loading={loading}
              onClick={loadAll}
            >
              {t('刷新')}
            </Button>
            <Button
              theme='solid'
              type='primary'
              icon={<Plus size={14} />}
              onClick={openCreateEditor}
            >
              {t('新建角色')}
            </Button>
          </Space>
        </div>

        <Table
          rowKey='id'
          columns={columns}
          dataSource={roles}
          loading={loading}
          pagination={false}
          scroll={{ x: 'max-content' }}
          empty={<Empty description={t('暂无角色')} />}
        />
      </Card>

      <SideSheet
        visible={editorVisible}
        onCancel={() => setEditorVisible(false)}
        width={isMobile ? '100%' : 760}
        title={
          <Space>
            <Tag color='blue' shape='circle'>
              {editingRole ? t('编辑') : t('新建')}
            </Tag>
            <span>
              {editingRole
                ? t('编辑后台角色：{{name}}', { name: editingRole.name })
                : t('新建后台角色')}
            </span>
          </Space>
        }
        footer={
          <div className='flex items-center justify-between'>
            <Text type='secondary' size='small'>
              {t('已选择 {{count}} / {{total}} 项权限', {
                count: draftPermissions.length,
                total: permissionsMeta.length,
              })}
            </Text>
            <Space>
              <Button type='tertiary' onClick={() => setEditorVisible(false)}>
                {t('取消')}
              </Button>
              <Button
                theme='solid'
                type='primary'
                loading={saving}
                onClick={saveRole}
              >
                {t('保存')}
              </Button>
            </Space>
          </div>
        }
      >
        <div className='space-y-4 pb-4'>
          <Card shadows='never'>
            <div className='grid grid-cols-1 sm:grid-cols-2 gap-3'>
              <div>
                <Text strong className='block mb-1'>
                  {t('角色名称')}
                </Text>
                <Input
                  value={draftName}
                  onChange={setDraftName}
                  placeholder={t('例如：一线客服、渠道运维')}
                  maxLength={64}
                />
              </div>
              <div>
                <Text strong className='block mb-1'>
                  {t('角色标识')}
                </Text>
                <Input
                  value={draftCode}
                  onChange={setDraftCode}
                  disabled={Boolean(editingRole)}
                  placeholder={t('留空自动生成（字母/数字/下划线）')}
                  maxLength={64}
                />
              </div>
              <div className='sm:col-span-2'>
                <Text strong className='block mb-1'>
                  {t('说明')}
                </Text>
                <TextArea
                  value={draftDescription}
                  onChange={setDraftDescription}
                  placeholder={t('描述该角色适用的岗位职责')}
                  rows={2}
                  maxCount={255}
                />
              </div>
              <div className='flex items-center justify-between sm:col-span-2 pt-1'>
                <div>
                  <Text strong>{t('启用该角色')}</Text>
                  <div className='text-xs text-[var(--semi-color-text-2)]'>
                    {t('停用后，已分配该角色的成员将立即失去该角色授予的权限')}
                  </div>
                </div>
                <Switch checked={draftEnabled} onChange={setDraftEnabled} />
              </div>
            </div>
          </Card>

          <div className='flex flex-wrap items-center justify-between gap-2'>
            <Text strong>{t('权限配置')}</Text>
            <Space>
              <Select
                placeholder={t('套用内置角色模板')}
                style={{ width: 200 }}
                onChange={applyTemplate}
                optionList={templates.map((tpl) => ({
                  label: tpl.name,
                  value: tpl.code,
                }))}
              />
              <Button
                size='small'
                type='tertiary'
                onClick={() =>
                  setDraftPermissions(permissionsMeta.map((p) => p.code))
                }
              >
                {t('全选')}
              </Button>
              <Button
                size='small'
                type='tertiary'
                onClick={() => setDraftPermissions([])}
              >
                {t('清空')}
              </Button>
            </Space>
          </div>

          <div className='space-y-3'>
            {permissionGroups.map((group) => {
              const selectedCount = group.items.filter((item) =>
                draftPermSet.has(item.code),
              ).length;
              const allSelected =
                group.items.length > 0 && selectedCount === group.items.length;
              return (
                <Card
                  key={group.key}
                  shadows='never'
                  bodyStyle={{ padding: '12px 16px' }}
                >
                  <div className='flex items-center justify-between mb-3 pb-2 border-b border-[var(--semi-color-border)]'>
                    <Space>
                      <Text strong>{t(group.label)}</Text>
                      <Tag size='small' color='grey'>
                        {selectedCount} / {group.items.length}
                      </Tag>
                    </Space>
                    <Button
                      size='small'
                      theme='borderless'
                      onClick={() =>
                        toggleGroupPermissions(group, !allSelected)
                      }
                    >
                      {allSelected ? t('取消本组') : t('全选本组')}
                    </Button>
                  </div>
                  <div className='grid grid-cols-1 md:grid-cols-2 gap-3'>
                    {group.items.map((item) => {
                      const checked = draftPermSet.has(item.code);
                      return (
                        <div
                          key={item.code}
                          className='rounded-lg border border-[var(--semi-color-border)] p-2.5 flex items-start gap-2'
                        >
                          <Checkbox
                            checked={checked}
                            onChange={(e) =>
                              togglePermission(item.code, e.target.checked)
                            }
                            style={{ marginTop: 2 }}
                          />
                          <div
                            className='min-w-0 flex-1 cursor-pointer'
                            onClick={() =>
                              togglePermission(item.code, !checked)
                            }
                          >
                            <div className='flex flex-wrap items-center gap-1.5'>
                              <Text strong size='small'>
                                {t(item.label)}
                              </Text>
                              {renderRiskTag(item.risk)}
                            </div>
                            <Text
                              type='tertiary'
                              size='small'
                              className='block mt-0.5 leading-snug'
                            >
                              {t(item.description)}
                            </Text>
                            <div className='text-[11px] text-[var(--semi-color-text-3)] mt-0.5'>
                              {item.code}
                            </div>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </Card>
              );
            })}
          </div>
        </div>
      </SideSheet>

      <Modal
        title={
          membersRole
            ? t('角色成员：{{name}}', { name: membersRole.name })
            : t('角色成员')
        }
        visible={membersVisible}
        onCancel={() => setMembersVisible(false)}
        footer={null}
        width={isMobile ? '95%' : 640}
      >
        <Spin spinning={membersLoading}>
          <Table
            rowKey='user_id'
            dataSource={members}
            pagination={false}
            empty={<Empty description={t('该角色暂无成员')} />}
            columns={[
              { title: 'ID', dataIndex: 'user_id', width: 70 },
              {
                title: t('用户名'),
                dataIndex: 'username',
                render: (text, record) => (
                  <div>
                    <Text strong>{text}</Text>
                    {record.display_name && record.display_name !== text && (
                      <div className='text-xs text-[var(--semi-color-text-2)]'>
                        {record.display_name}
                      </div>
                    )}
                  </div>
                ),
              },
              {
                title: t('邮箱'),
                dataIndex: 'email',
                render: (text) => text || '-',
              },
              {
                title: t('状态'),
                dataIndex: 'status',
                width: 80,
                render: (status) =>
                  status === 1 ? (
                    <Tag color='green' size='small'>
                      {t('已启用')}
                    </Tag>
                  ) : (
                    <Tag color='red' size='small'>
                      {t('已禁用')}
                    </Tag>
                  ),
              },
              {
                title: t('操作'),
                width: 90,
                render: (_, record) => (
                  <Button
                    size='small'
                    type='danger'
                    theme='light'
                    loading={removingUserId === record.user_id}
                    onClick={() => handleRemoveMember(record)}
                  >
                    {t('移出')}
                  </Button>
                ),
              },
            ]}
          />
        </Spin>
      </Modal>
    </div>
  );
};

export default RoleSetting;
