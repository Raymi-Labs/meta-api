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

import React, { useMemo, useState } from 'react';
import { Empty, Typography, Button, Checkbox } from '@douyinfe/semi-ui';
import { Link } from 'react-router-dom';
import { renderQuota } from '../../../helpers/dashboardFormat';
import { channelUsageLogURL } from '../../../helpers/channelUsage';
import CardTable from '../../common/ui/CardTable';
import {
  IllustrationNoResult,
  IllustrationNoResultDark,
} from '@douyinfe/semi-illustrations';
import { selectedChannelRows } from '../../../helpers/adminPermissions';
import { getChannelsColumns } from './ChannelsColumnDefs';

const ChannelsTable = (channelsData) => {
  const {
    channels,
    isMobile,
    enableTagMode,
    usageOptions,
    usageMeta,
    usageError,
    selectedChannels,
    loading,
    activePage,
    pageSize,
    channelCount,
    enableBatchDelete,
    compactMode,
    visibleColumns,
    setSelectedChannels,
    handlePageChange,
    handlePageSizeChange,
    handleRow,
    t,
    COLUMN_KEYS,
    canReadAll,
    canManageAll,
    openOwnerAssignment,
    canTestChannel,
    canManageChannel,
    canManageAny,
    canReadLogs,
    // Column functions and data
    updateChannelBalance,
    manageChannel,
    manageTag,
    submitTagEdit,
    testChannel,
    openTagTestModal,
    setCurrentTestChannel,
    setShowModelTestModal,
    setEditingChannel,
    setShowEdit,
    setShowEditTag,
    setEditingTag,
    copySelectedChannel,
    checkOllamaVersion,
    // Multi-key management
    setShowMultiKeyManageModal,
    setCurrentMultiKeyChannel,
    openUpstreamUpdateModal,
    detectChannelUpstreamUpdates,
    channelConcurrencySnapshot,
  } = channelsData;

  // Get all columns
  const allColumns = useMemo(() => {
    return getChannelsColumns({
      t,
      COLUMN_KEYS,
      canReadAll,
      canManageAll,
      openOwnerAssignment,
      canTestChannel,
      canManageChannel,
      updateChannelBalance,
      manageChannel,
      manageTag,
      submitTagEdit,
      testChannel,
      openTagTestModal,
      setCurrentTestChannel,
      setShowModelTestModal,
      setEditingChannel,
      setShowEdit,
      setShowEditTag,
      setEditingTag,
      copySelectedChannel,
      checkOllamaVersion,
      setShowMultiKeyManageModal,
      setCurrentMultiKeyChannel,
      openUpstreamUpdateModal,
      detectChannelUpstreamUpdates,
      channelConcurrencySnapshot,
    });
  }, [
    t,
    COLUMN_KEYS,
    canReadAll,
    canManageAll,
    openOwnerAssignment,
    canTestChannel,
    canManageChannel,
    updateChannelBalance,
    manageChannel,
    manageTag,
    submitTagEdit,
    testChannel,
    openTagTestModal,
    setCurrentTestChannel,
    setShowModelTestModal,
    setEditingChannel,
    setShowEdit,
    setShowEditTag,
    setEditingTag,
    copySelectedChannel,
    checkOllamaVersion,
    setShowMultiKeyManageModal,
    setCurrentMultiKeyChannel,
    openUpstreamUpdateModal,
    detectChannelUpstreamUpdates,
    channelConcurrencySnapshot,
  ]);

  // Filter columns based on visibility settings
  const getVisibleColumns = () => {
    return allColumns.filter((column) => visibleColumns[column.key]);
  };

  const visibleColumnsList = useMemo(() => {
    if (!usageOptions.enabled) return getVisibleColumns();
    const keep = [
      COLUMN_KEYS.NAME,
      ...(canReadAll ? [COLUMN_KEYS.CREATED_BY] : []),
      COLUMN_KEYS.STATUS,
      COLUMN_KEYS.PRIORITY,
      COLUMN_KEYS.WEIGHT,
      ...(canManageAny ? [COLUMN_KEYS.OPERATE] : []),
    ];
    const cols = allColumns
      .filter((col) => keep.includes(col.key))
      .map((col) =>
        col.key === COLUMN_KEYS.OPERATE
          ? {
              key: col.key,
              title: '',
              width: 76,
              render: (_, row) =>
                canManageChannel(row) && (
                  <Button
                    size='small'
                    onClick={() => {
                      if (row.children) {
                        setEditingTag(row.tag);
                        setShowEditTag(true);
                      } else {
                        setEditingChannel(row);
                        setShowEdit(true);
                      }
                    }}
                  >
                    {t('编辑')}
                  </Button>
                ),
            }
          : col,
      );
    cols.splice(
      2,
      0,
      {
        title: t('时段消耗'),
        key: 'period_usage',
        render: (_, row) =>
          usageMeta && row.usage ? (
            !canReadLogs ? (
              <Typography.Text>
                {renderQuota(row.usage.total_quota, 4)}
              </Typography.Text>
            ) : row.children?.length > 200 ? (
              <Typography.Text
                title={t('标签超过200个渠道，请展开后查看单渠道日志')}
              >
                {renderQuota(row.usage.total_quota, 4)}
              </Typography.Text>
            ) : (
              <Link
                to={channelUsageLogURL(row, usageMeta)}
                title={t('查看时段日志')}
              >
                {renderQuota(row.usage.total_quota, 4)}
              </Link>
            )
          ) : (
            '—'
          ),
      },
      {
        title: t('消耗占比'),
        key: 'usage_share',
        render: (_, row) =>
          usageMeta && row.usage
            ? usageMeta.usage_summary.total_quota
              ? (
                  (row.usage.total_quota /
                    usageMeta.usage_summary.total_quota) *
                  100
                ).toFixed(2) + '%'
              : '0.00%'
            : '—',
      },
      {
        title: t('日志请求数'),
        key: 'usage_requests',
        render: (_, row) => row.usage?.total_requests?.toLocaleString() ?? '—',
      },
      {
        title: t('日志成功率'),
        key: 'usage_success',
        render: (_, row) =>
          row.usage?.total_requests ? (
            <Typography.Text
              title={
                t('成功/失败') +
                ': ' +
                row.usage.success_requests +
                '/' +
                row.usage.failed_requests
              }
            >
              {(
                (row.usage.success_requests / row.usage.total_requests) *
                100
              ).toFixed(2)}
              %
            </Typography.Text>
          ) : (
            '—'
          ),
      },
    );
    return cols;
  }, [
    visibleColumns,
    allColumns,
    usageOptions.enabled,
    usageMeta,
    canReadAll,
    canManageAny,
    canReadLogs,
    canManageChannel,
    t,
  ]);

  const tableColumns = useMemo(() => {
    return compactMode
      ? visibleColumnsList.map(({ fixed, ...rest }) => rest)
      : visibleColumnsList;
  }, [compactMode, visibleColumnsList]);

  // CardTable renders plain cards on phones, without the desktop table's
  // tree expansion or rowSelection. Keep the same authorized targets.
  const [expandedTags, setExpandedTags] = useState(new Set());
  const batch = canManageAny && enableBatchDelete;
  let rows = channels;
  let columns = tableColumns;
  if (isMobile && (batch || enableTagMode)) {
    const selected = new Set(selectedChannels.map((item) => item.id));
    if (enableTagMode) {
      rows = channels.flatMap((row) =>
        row.children && expandedTags.has(row.key)
          ? [row, ...row.children]
          : [row],
      );
    }
    const renderActions = (_, row) => {
      if (!batch && !row.children) return null;
      const targets = row.children || [row];
      const count = targets.filter((item) => selected.has(item.id)).length;
      const expanded = expandedTags.has(row.key);
      return (
        <div className='flex w-full flex-wrap items-center justify-between gap-2'>
          {row.children && (
            <Button
              size='small'
              aria-expanded={expanded}
              onClick={() => {
                const next = new Set(expandedTags);
                if (expanded) next.delete(row.key);
                else next.add(row.key);
                setExpandedTags(next);
              }}
            >
              {expanded ? t('收起') : t('展开')}
            </Button>
          )}
          {batch && (
            <Checkbox
              disabled={loading || !canManageChannel(row)}
              checked={count === targets.length}
              indeterminate={count > 0 && count < targets.length}
              onChange={(e) => {
                if (loading || !canManageChannel(row)) return;
                const checked = e.target.checked;
                const ids = new Set(targets.map((item) => item.id));
                setSelectedChannels((current) =>
                  checked
                    ? selectedChannelRows([...current, row], canManageChannel)
                    : current.filter((item) => !ids.has(item.id)),
                );
              }}
            >
              {t('选择渠道')}{' '}
              {row.children ? `(${count}/${targets.length})` : `#${row.id}`}
            </Checkbox>
          )}
        </div>
      );
    };
    columns = [{ key: 'mobile_actions', render: renderActions }, ...columns];
  }

  return (
    <CardTable
      columns={columns}
      dataSource={rows}
      scroll={compactMode ? undefined : { x: 'max-content' }}
      pagination={{
        currentPage: activePage,
        pageSize: pageSize,
        total: channelCount,
        pageSizeOpts: [10, 20, 50, 100],
        showSizeChanger: true,
        onPageSizeChange: handlePageSizeChange,
        onPageChange: handlePageChange,
      }}
      hidePagination={true}
      expandAllRows={false}
      onRow={handleRow}
      rowSelection={
        batch
          ? {
              selectedRowKeys: selectedChannels.map((row) => row.key),
              getCheckboxProps: (row) => ({
                disabled: loading || !canManageChannel(row),
              }),
              onChange: (_, selectedRows) => {
                if (loading) return;
                setSelectedChannels(
                  selectedChannelRows(selectedRows, canManageChannel),
                );
              },
            }
          : null
      }
      empty={
        <Empty
          image={<IllustrationNoResult style={{ width: 150, height: 150 }} />}
          darkModeImage={
            <IllustrationNoResultDark style={{ width: 150, height: 150 }} />
          }
          description={usageError || t('搜索无结果')}
          style={{ padding: 30 }}
        />
      }
      className='rounded-xl overflow-hidden'
      size='middle'
      loading={loading}
    />
  );
};

export default ChannelsTable;
