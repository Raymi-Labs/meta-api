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

import React, { useMemo, useRef, useState } from 'react';
import {
  Form,
  Button,
  SideSheet,
  Space,
  Select,
  Input,
  InputNumber,
  Divider,
  Typography,
} from '@douyinfe/semi-ui';
import { IconSearch, IconFilter } from '@douyinfe/semi-icons';

const UsersFilters = ({
  formInitValues,
  setFormApi,
  searchUsers,
  pageSize,
  groupOptions,
  adminRoles = [],
  advancedFilters,
  defaultAdvancedFilters,
  applyAdvancedFilters,
  resetAdvancedFilters,
  loading,
  searching,
  t,
}) => {
  const formApiRef = useRef(null);
  const [advancedVisible, setAdvancedVisible] = useState(false);
  const [draftAdvancedFilters, setDraftAdvancedFilters] = useState(
    defaultAdvancedFilters,
  );
  const { Text } = Typography;

  // 将高级筛选选项集中管理，避免 JSX 字面量分散，便于后续维护。
  const roleOptions = useMemo(
    () => [
      { label: t('全部角色'), value: '' },
      { label: t('普通用户'), value: '1' },
      { label: t('管理员'), value: '10' },
      { label: t('超级管理员'), value: '100' },
    ],
    [t],
  );
  const adminRoleOptions = useMemo(
    () => [
      { label: t('全部后台角色'), value: '' },
      ...(Array.isArray(adminRoles)
        ? adminRoles.map((role) => ({
            label: role.name,
            value: String(role.id),
          }))
        : []),
    ],
    [adminRoles, t],
  );
  const statusOptions = useMemo(
    () => [
      { label: t('全部状态'), value: '' },
      { label: t('已启用'), value: '1' },
      { label: t('已禁用'), value: '2' },
    ],
    [t],
  );
  const registerSourceOptions = useMemo(
    () => [
      { label: t('密码注册'), value: 'password' },
      { label: t('管理员创建'), value: 'admin' },
      { label: 'GitHub', value: 'github' },
      { label: 'Discord', value: 'discord' },
      { label: 'OIDC', value: 'oidc' },
      { label: 'LinuxDO', value: 'linuxdo' },
      { label: 'WeChat', value: 'wechat' },
      { label: t('未知来源'), value: 'unknown' },
    ],
    [t],
  );
  // 布尔筛选使用明确标签，便于一眼区分。
  const hasInviterOptions = useMemo(
    () => [
      { label: t('邀请人：全部'), value: '' },
      { label: t('邀请人：有'), value: 'true' },
      { label: t('邀请人：无'), value: 'false' },
    ],
    [t],
  );
  const hasInviteesOptions = useMemo(
    () => [
      { label: t('下游邀请：全部'), value: '' },
      { label: t('下游邀请：有'), value: 'true' },
      { label: t('下游邀请：无'), value: 'false' },
    ],
    [t],
  );
  const hasActiveSubscriptionOptions = useMemo(
    () => [
      { label: t('套餐：全部'), value: '' },
      { label: t('套餐：有生效套餐'), value: 'true' },
      { label: t('套餐：无生效套餐'), value: 'false' },
    ],
    [t],
  );
  const contentSafetyStatusOptions = useMemo(
    () => [
      { label: t('全部风控状态'), value: '' },
      { label: t('内容安全白名单'), value: 'whitelisted' },
      { label: t('正常（近30天无记录）'), value: 'normal' },
      { label: t('已触发（至少1次）'), value: 'triggered' },
      { label: t('警告 1/3'), value: 'warning_1' },
      { label: t('严重警告 2/3'), value: 'warning_2' },
      { label: t('冷静中（自动恢复）'), value: 'cooling_off' },
      { label: t('已记录历史'), value: 'observed' },
      { label: t('重点关注（2次冷静期）'), value: 'focus' },
      { label: t('待管理员复核'), value: 'review_pending' },
      { label: t('管理员审核后停用'), value: 'admin_disabled' },
      { label: t('历史自动停用待复核'), value: 'legacy_disabled' },
    ],
    [t],
  );
  const contentSafetyCodeOptions = useMemo(
    () =>
      [
        'cyber_policy',
        'content_filter',
        'safety',
        'policy_violation',
        'content_policy_violation',
        'safety_policy_violation',
        'safety_violation',
      ].map((code) => ({ label: code, value: code })),
    [],
  );
  // 多种排序可同时生效；风控时间优先，其他字段用于稳定同一时间下的次级顺序。
  // 各字段使用独立文案，避免 "asc/desc" 歧义。
  const idSortDirectionOptions = useMemo(
    () => [
      { label: t('ID排序：默认'), value: '' },
      { label: t('ID排序：升序'), value: 'asc' },
      { label: t('ID排序：降序'), value: 'desc' },
    ],
    [t],
  );
  const walletSortDirectionOptions = useMemo(
    () => [
      { label: t('钱包额度排序：默认'), value: '' },
      { label: t('钱包额度排序：升序'), value: 'asc' },
      { label: t('钱包额度排序：降序'), value: 'desc' },
    ],
    [t],
  );
  const usedQuotaSortDirectionOptions = useMemo(
    () => [
      { label: t('已使用额度排序：默认'), value: '' },
      { label: t('已使用额度排序：升序'), value: 'asc' },
      { label: t('已使用额度排序：降序'), value: 'desc' },
    ],
    [t],
  );
  const contentSafetySortDirectionOptions = useMemo(
    () => [
      { label: t('风控时间排序：默认（筛选时最新优先）'), value: '' },
      { label: t('风控时间排序：最新优先'), value: 'desc' },
      { label: t('风控时间排序：最早优先'), value: 'asc' },
    ],
    [t],
  );

  // 统计已启用的高级筛选数量，用于徽标提示隐藏条件。
  const activeAdvancedCount = useMemo(() => {
    if (!advancedFilters) return 0;
    return Object.values(advancedFilters).filter((value) =>
      Array.isArray(value)
        ? value.length > 0
        : value !== '' && value !== null && value !== undefined,
    ).length;
  }, [advancedFilters]);

  const openAdvancedFilters = () => {
    // 打开时用当前生效值重建草稿筛选，保证取消不会影响在线筛选状态。
    setDraftAdvancedFilters({
      ...(defaultAdvancedFilters || {}),
      ...(advancedFilters || {}),
    });
    setAdvancedVisible(true);
  };

  const applyAdvanced = async () => {
    await applyAdvancedFilters?.(draftAdvancedFilters);
    setAdvancedVisible(false);
  };

  const resetDraftAdvanced = () => {
    setDraftAdvancedFilters(defaultAdvancedFilters || {});
  };

  const handleReset = async () => {
    if (formApiRef.current) {
      formApiRef.current.reset();
    }
    // 重置基础与高级筛选，避免重置后仍有后端隐形条件。
    await resetAdvancedFilters?.();
  };

  return (
    <>
      <Form
        initValues={formInitValues}
        getFormApi={(api) => {
          setFormApi(api);
          formApiRef.current = api;
        }}
        onSubmit={() => {
          searchUsers(1, pageSize);
        }}
        allowEmpty={true}
        autoComplete='off'
        layout='horizontal'
        trigger='change'
        stopValidateWithError={false}
        className='w-full md:w-auto order-1 md:order-2'
      >
        <div className='flex flex-col md:flex-row md:flex-wrap items-center gap-2 w-full md:w-auto'>
          <div className='relative w-full md:w-64'>
            <Form.Input
              field='searchKeyword'
              prefix={<IconSearch />}
              // placeholder 聚焦常用字段，减少视觉噪音。
              placeholder={t('ID/用户名')}
              showClear
              pure
              size='small'
            />
          </div>
          <div className='w-full md:w-48'>
            <Form.Select
              field='searchGroup'
              placeholder={t('选择分组')}
              optionList={groupOptions}
              onChange={() => {
                // Group 是高频项，保持即时搜索以减少一次点击。
                setTimeout(() => {
                  searchUsers(1, pageSize);
                }, 100);
              }}
              className='w-full'
              showClear
              pure
              size='small'
            />
          </div>
          <div className='flex gap-2 w-full md:w-auto'>
            <Button
              type='tertiary'
              htmlType='submit'
              loading={loading || searching}
              className='flex-1 md:flex-initial md:w-auto'
              size='small'
            >
              {t('查询')}
            </Button>
            <Button
              type='tertiary'
              onClick={openAdvancedFilters}
              className='flex-1 md:flex-initial md:w-auto'
              icon={<IconFilter />}
              size='small'
            >
              {activeAdvancedCount > 0
                ? `${t('高级筛选')}(${activeAdvancedCount})`
                : t('高级筛选')}
            </Button>
            <Button
              type='tertiary'
              onClick={handleReset}
              className='flex-1 md:flex-initial md:w-auto'
              size='small'
            >
              {t('重置')}
            </Button>
          </div>
        </div>
      </Form>

      <SideSheet
        visible={advancedVisible}
        onCancel={() => setAdvancedVisible(false)}
        title={t('高级筛选')}
        placement='right'
        width={460}
        bodyStyle={{ padding: 16 }}
        footer={
          <div className='flex justify-end'>
            <Space>
              <Button type='tertiary' onClick={resetDraftAdvanced}>
                {t('清空当前设置')}
              </Button>
              <Button type='primary' theme='solid' onClick={applyAdvanced}>
                {t('应用筛选')}
              </Button>
            </Space>
          </div>
        }
      >
        {/* 将高级筛选拆分为基础/额度/排序分区，减少表单拥挤。 */}
        <div className='grid grid-cols-1 gap-3'>
          <div className='rounded-lg border border-[var(--semi-color-border)] p-3'>
            <Text type='tertiary' size='small'>
              {t('基础筛选')}
            </Text>
            <div className='grid grid-cols-1 sm:grid-cols-2 gap-2 mt-2'>
              <Select
                value={draftAdvancedFilters.searchRole}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchRole: value,
                  }))
                }
                optionList={roleOptions}
                placeholder={t('角色')}
                showClear
              />
              {adminRoles.length > 0 && (
                <Select
                  value={draftAdvancedFilters.searchAdminRoleId}
                  onChange={(value) =>
                    setDraftAdvancedFilters((prev) => ({
                      ...prev,
                      searchAdminRoleId: value,
                    }))
                  }
                  optionList={adminRoleOptions}
                  placeholder={t('后台角色')}
                  showClear
                />
              )}
              <Select
                value={draftAdvancedFilters.searchStatus}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchStatus: value,
                  }))
                }
                optionList={statusOptions}
                placeholder={t('状态')}
                showClear
              />
              <Select
                value={draftAdvancedFilters.searchRegisterSource}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchRegisterSource:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                optionList={registerSourceOptions}
                placeholder={t('注册来源')}
                showClear
                style={{ width: '100%' }}
              />
              <Input
                value={draftAdvancedFilters.searchRegisterIp}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchRegisterIp:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                placeholder={t('注册 IP')}
                showClear
                style={{ width: '100%' }}
              />
              <Select
                value={draftAdvancedFilters.searchHasInviter}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchHasInviter:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                optionList={hasInviterOptions}
                placeholder={t('是否有邀请人')}
                showClear
              />
              <Select
                value={draftAdvancedFilters.searchHasInvitees}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchHasInvitees:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                optionList={hasInviteesOptions}
                placeholder={t('是否有被邀请人')}
                showClear
              />
              <Select
                value={draftAdvancedFilters.searchHasActiveSubscription}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchHasActiveSubscription:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                optionList={hasActiveSubscriptionOptions}
                placeholder={t('套餐筛选')}
                showClear
              />
              <InputNumber
                value={
                  draftAdvancedFilters.searchInviterId === ''
                    ? undefined
                    : Number(draftAdvancedFilters.searchInviterId)
                }
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchInviterId:
                      value === null || value === undefined
                        ? ''
                        : String(value),
                  }))
                }
                min={1}
                precision={0}
                placeholder={t('邀请人 ID')}
                style={{ width: '100%' }}
              />
              <InputNumber
                value={
                  draftAdvancedFilters.searchInviteeUserId === ''
                    ? undefined
                    : Number(draftAdvancedFilters.searchInviteeUserId)
                }
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchInviteeUserId:
                      value === null || value === undefined
                        ? ''
                        : String(value),
                  }))
                }
                min={1}
                precision={0}
                placeholder={t('被邀请人 ID')}
                style={{ width: '100%' }}
              />
            </div>
          </div>

          <div className='rounded-lg border border-[var(--semi-color-border)] p-3'>
            <Text type='tertiary' size='small'>
              {t('内容风控')}
            </Text>
            <div className='grid grid-cols-1 gap-2 mt-2'>
              <Select
                value={draftAdvancedFilters.searchContentSafetyStatus}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchContentSafetyStatus:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                optionList={contentSafetyStatusOptions}
                placeholder={t('风控状态')}
                showClear
                style={{ width: '100%' }}
              />
              <Select
                multiple
                value={draftAdvancedFilters.searchContentSafetyCodes || []}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchContentSafetyCodes: Array.isArray(value) ? value : [],
                  }))
                }
                optionList={contentSafetyCodeOptions}
                placeholder={t('官方拒绝类型')}
                showClear
                maxTagCount={2}
                style={{ width: '100%' }}
              />
            </div>
            <Text type='tertiary' size='small' className='block mt-2'>
              {t(
                '仅统计最近30天上游明确内容安全拒绝；不包含上下文超限、限流、网络或服务器错误。',
              )}
            </Text>
          </div>

          <div className='rounded-lg border border-[var(--semi-color-border)] p-3'>
            <Text type='tertiary' size='small'>
              {t('额度筛选')}
            </Text>
            <div className='grid grid-cols-1 sm:grid-cols-2 gap-2 mt-2'>
              <InputNumber
                value={
                  draftAdvancedFilters.searchWalletMin === ''
                    ? undefined
                    : Number(draftAdvancedFilters.searchWalletMin)
                }
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchWalletMin:
                      value === null || value === undefined
                        ? ''
                        : String(value),
                  }))
                }
                min={0}
                precision={0}
                placeholder={t('钱包额度最小值')}
                style={{ width: '100%' }}
              />
              <InputNumber
                value={
                  draftAdvancedFilters.searchWalletMax === ''
                    ? undefined
                    : Number(draftAdvancedFilters.searchWalletMax)
                }
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchWalletMax:
                      value === null || value === undefined
                        ? ''
                        : String(value),
                  }))
                }
                min={0}
                precision={0}
                placeholder={t('钱包额度最大值')}
                style={{ width: '100%' }}
              />
              <Divider margin='4px' className='sm:col-span-2' />
              <InputNumber
                value={
                  draftAdvancedFilters.searchUsedBalanceMin === ''
                    ? undefined
                    : Number(draftAdvancedFilters.searchUsedBalanceMin)
                }
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchUsedBalanceMin:
                      value === null || value === undefined
                        ? ''
                        : String(value),
                  }))
                }
                min={0}
                precision={0}
                placeholder={t('已使用余额最小值')}
                style={{ width: '100%' }}
              />
              <InputNumber
                value={
                  draftAdvancedFilters.searchUsedBalanceMax === ''
                    ? undefined
                    : Number(draftAdvancedFilters.searchUsedBalanceMax)
                }
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchUsedBalanceMax:
                      value === null || value === undefined
                        ? ''
                        : String(value),
                  }))
                }
                min={0}
                precision={0}
                placeholder={t('已使用余额最大值')}
                style={{ width: '100%' }}
              />
            </div>
          </div>

          <div className='rounded-lg border border-[var(--semi-color-border)] p-3'>
            <Text type='tertiary' size='small'>
              {t('高级排序')}
            </Text>
            <div className='grid grid-cols-1 sm:grid-cols-2 gap-2 mt-2'>
              <Select
                value={draftAdvancedFilters.searchIdSortOrder}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchIdSortOrder:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                optionList={idSortDirectionOptions}
                placeholder={t('ID排序')}
                showClear
              />
              <Select
                value={draftAdvancedFilters.searchWalletSortOrder}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchWalletSortOrder:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                optionList={walletSortDirectionOptions}
                placeholder={t('钱包额度排序')}
                showClear
              />
              <Select
                value={draftAdvancedFilters.searchUsedQuotaSortOrder}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchUsedQuotaSortOrder:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                optionList={usedQuotaSortDirectionOptions}
                placeholder={t('已使用额度排序')}
                showClear
              />
              <Select
                value={draftAdvancedFilters.searchContentSafetySortOrder}
                onChange={(value) =>
                  setDraftAdvancedFilters((prev) => ({
                    ...prev,
                    searchContentSafetySortOrder:
                      value === null || value === undefined ? '' : value,
                  }))
                }
                optionList={contentSafetySortDirectionOptions}
                placeholder={t('风控时间排序')}
                showClear
              />
            </div>
          </div>
        </div>
      </SideSheet>
    </>
  );
};

export default UsersFilters;
