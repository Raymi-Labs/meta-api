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

import React, { useState } from 'react';
import ChannelModelCleanup from './modals/ChannelModelCleanup';
import {
  Button,
  Dropdown,
  Modal,
  Switch,
  Typography,
  Select,
} from '@douyinfe/semi-ui';
import CompactModeToggle from '../../common/ui/CompactModeToggle';

const ChannelsActions = ({
  usageOptions,
  canTestAny,
  canTestChannel,
  refresh,
  loading,
  canManageAny,
  canManageAll,
  enableBatchDelete,
  batchDeleteChannels,
  setShowBatchSetTag,
  openOwnerAssignment,
  selectedChannels,
  testAllChannels,
  fixChannelsAbilities,
  updateAllChannelsBalance,
  deleteAllDisabledChannels,
  applyAllUpstreamUpdates,
  detectAllUpstreamUpdates,
  detectAllUpstreamUpdatesLoading,
  applyAllUpstreamUpdatesLoading,
  compactMode,
  setCompactMode,
  idSort,
  setIdSort,
  setEnableBatchDelete,
  setSelectedChannels,
  enableTagMode,
  handleTagModeChange,
  statusFilter,
  setStatusFilter,
  loadChannels,
  activeCategoryKey,
  activePage,
  pageSize,
  setActivePage,
  t,
}) => {
  const [cleanup, setCleanup] = useState(null);
  const showBatchDropdown = canTestAny || canManageAny || canManageAll;
  return (
    <div className='flex flex-col gap-2'>
      {cleanup && (
        <ChannelModelCleanup
          channels={cleanup}
          canDetect={canTestAny && cleanup.every((ch) => canTestChannel?.(ch))}
          t={t}
          onClose={() => setCleanup(null)}
          onChanged={() => {
            setSelectedChannels([]);
            return refresh();
          }}
        />
      )}
      {/* 第一行：批量操作按钮 + 设置开关 */}
      <div className='flex flex-col md:flex-row justify-between gap-2'>
        {/* 左侧：批量操作按钮 */}
        <div className='flex flex-wrap items-center gap-2 w-full md:w-auto order-2 md:order-1'>
          {canManageAny && (
            <>
              <Button
                size='small'
                disabled={!enableBatchDelete || !selectedChannels.length}
                type='danger'
                className='w-full md:w-auto'
                onClick={() => {
                  Modal.confirm({
                    title: t('确定是否要删除所选通道？'),
                    content: t('此修改将不可逆'),
                    onOk: () => batchDeleteChannels(),
                  });
                }}
              >
                {t('删除所选通道')}
              </Button>

              <Button
                size='small'
                disabled={!enableBatchDelete || !selectedChannels.length}
                type='tertiary'
                onClick={() => setShowBatchSetTag(true)}
                className='w-full md:w-auto'
              >
                {t('批量设置标签')}
              </Button>
            </>
          )}

          {canManageAny && enableBatchDelete && (
            <Button
              size='small'
              type='secondary'
              className='w-full md:w-auto'
              disabled={
                loading ||
                !selectedChannels.length ||
                selectedChannels.length > 100
              }
              onClick={() =>
                setCleanup(
                  selectedChannels.map(({ id, created_by }) => ({
                    id,
                    created_by,
                  })),
                )
              }
            >
              {t('批量移除模型')}
              {selectedChannels.length > 100 &&
                ` (${selectedChannels.length}/100)`}
            </Button>
          )}
          {canManageAll && (
            <Button
              size='small'
              disabled={!enableBatchDelete || selectedChannels.length === 0}
              type='tertiary'
              onClick={() => openOwnerAssignment(selectedChannels)}
              className='w-full md:w-auto'
            >
              {t('批量指派归属人')}
            </Button>
          )}

          {showBatchDropdown && (
            <Dropdown
              size='small'
              trigger='click'
              render={
                <Dropdown.Menu>
                  {canManageAny && (
                    <Dropdown.Item>
                      <Button
                        size='small'
                        type='tertiary'
                        className='w-full'
                        onClick={() => setCleanup([])}
                      >
                        {t('模型移除记录')}
                      </Button>
                    </Dropdown.Item>
                  )}
                  {canTestAny && (
                    <Dropdown.Item>
                      <Button
                        size='small'
                        type='tertiary'
                        className='w-full'
                        loading={detectAllUpstreamUpdatesLoading}
                        disabled={detectAllUpstreamUpdatesLoading}
                        onClick={() => {
                          Modal.confirm({
                            title: t('确定？'),
                            content: t('确定要测试所有未手动禁用渠道吗？'),
                            onOk: () => testAllChannels(),
                            size: 'small',
                            centered: true,
                          });
                        }}
                      >
                        {t('测试所有未手动禁用渠道')}
                      </Button>
                    </Dropdown.Item>
                  )}
                  {canManageAll && (
                    <Dropdown.Item>
                      <Button
                        size='small'
                        className='w-full'
                        onClick={() => {
                          Modal.confirm({
                            title: t('确定是否要修复数据库一致性？'),
                            content: t(
                              '进行该操作时，可能导致渠道访问错误，请仅在数据库出现问题时使用',
                            ),
                            onOk: () => fixChannelsAbilities(),
                            size: 'sm',
                            centered: true,
                          });
                        }}
                      >
                        {t('修复数据库一致性')}
                      </Button>
                    </Dropdown.Item>
                  )}
                  {canTestAny && (
                    <Dropdown.Item>
                      <Button
                        size='small'
                        type='secondary'
                        className='w-full'
                        onClick={() => {
                          Modal.confirm({
                            title: t('确定？'),
                            content: t('确定要更新所有已启用通道余额吗？'),
                            onOk: () => updateAllChannelsBalance(),
                            size: 'sm',
                            centered: true,
                          });
                        }}
                      >
                        {t('更新所有已启用通道余额')}
                      </Button>
                    </Dropdown.Item>
                  )}
                  {canTestAny && (
                    <Dropdown.Item>
                      <Button
                        size='small'
                        type='tertiary'
                        className='w-full'
                        onClick={() => {
                          Modal.confirm({
                            title: t('确定？'),
                            content: t(
                              '确定要仅检测全部渠道上游模型更新吗？（不执行新增/删除）',
                            ),
                            onOk: () => detectAllUpstreamUpdates(),
                            size: 'sm',
                            centered: true,
                          });
                        }}
                      >
                        {t('检测全部渠道上游更新')}
                      </Button>
                    </Dropdown.Item>
                  )}
                  {canManageAny && (
                    <Dropdown.Item>
                      <Button
                        size='small'
                        type='primary'
                        className='w-full'
                        loading={applyAllUpstreamUpdatesLoading}
                        disabled={applyAllUpstreamUpdatesLoading}
                        onClick={() => {
                          Modal.confirm({
                            title: t('确定？'),
                            content: t('确定要对全部渠道执行上游模型更新吗？'),
                            onOk: () => applyAllUpstreamUpdates(),
                            size: 'sm',
                            centered: true,
                          });
                        }}
                      >
                        {t('处理全部渠道上游更新')}
                      </Button>
                    </Dropdown.Item>
                  )}
                  {canManageAny && (
                    <Dropdown.Item>
                      <Button
                        size='small'
                        type='danger'
                        className='w-full'
                        onClick={() => {
                          Modal.confirm({
                            title: t('确定是否要删除禁用通道？'),
                            content: t('此修改将不可逆'),
                            onOk: () => deleteAllDisabledChannels(),
                            size: 'sm',
                            centered: true,
                          });
                        }}
                      >
                        {t('删除禁用通道')}
                      </Button>
                    </Dropdown.Item>
                  )}
                </Dropdown.Menu>
              }
            >
              <Button
                size='small'
                theme='light'
                type='tertiary'
                className='w-full md:w-auto'
              >
                {t('批量操作')}
              </Button>
            </Dropdown>
          )}

          <CompactModeToggle
            compactMode={compactMode}
            setCompactMode={setCompactMode}
            t={t}
          />
        </div>

        {/* 右侧：设置开关区域 */}
        <div className='flex flex-col md:flex-row items-start md:items-center gap-2 w-full md:w-auto order-1 md:order-2'>
          <div className='flex items-center justify-between w-full md:w-auto'>
            <Typography.Text strong className='mr-2'>
              {t('使用ID排序')}
            </Typography.Text>
            <Switch
              size='small'
              disabled={usageOptions?.enabled}
              checked={idSort}
              onChange={(v) => {
                localStorage.setItem('id-sort', v + '');
                setIdSort(v);
                loadChannels(activePage, pageSize, v, enableTagMode);
              }}
            />
          </div>

          {canManageAny && (
            <div className='flex items-center justify-between w-full md:w-auto'>
              <Typography.Text strong className='mr-2'>
                {t('开启批量操作')}
              </Typography.Text>
              <Switch
                size='small'
                checked={enableBatchDelete}
                onChange={(v) => {
                  localStorage.setItem('enable-batch-delete', v + '');
                  setEnableBatchDelete(v);
                  if (!v) setSelectedChannels([]);
                }}
              />
            </div>
          )}

          <div className='flex items-center justify-between w-full md:w-auto'>
            <Typography.Text strong className='mr-2'>
              {t('标签聚合模式')}
            </Typography.Text>
            <Switch
              size='small'
              checked={enableTagMode}
              onChange={handleTagModeChange}
            />
          </div>

          <div className='flex items-center justify-between w-full md:w-auto'>
            <Typography.Text strong className='mr-2'>
              {t('状态筛选')}
            </Typography.Text>
            <Select
              size='small'
              value={statusFilter}
              onChange={(v) => {
                localStorage.setItem('channel-status-filter', v);
                setStatusFilter(v);
                setActivePage(1);
                loadChannels(
                  1,
                  pageSize,
                  idSort,
                  enableTagMode,
                  activeCategoryKey,
                  v,
                );
              }}
            >
              <Select.Option value='all'>{t('全部')}</Select.Option>
              <Select.Option value='enabled'>{t('已启用')}</Select.Option>
              <Select.Option value='disabled'>{t('已禁用')}</Select.Option>
            </Select>
          </div>
        </div>
      </div>
    </div>
  );
};

export default ChannelsActions;
