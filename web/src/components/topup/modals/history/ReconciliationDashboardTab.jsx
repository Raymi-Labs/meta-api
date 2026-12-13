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

import React, { useMemo } from 'react';
import {
  Avatar,
  Button,
  Card,
  DatePicker,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { stringToColor } from '../../../../helpers';
import {
  DASHBOARD_PRESET_OPTIONS,
  DASHBOARD_RANK_LIMIT_OPTIONS,
  formatCount,
  normalizeDashboardStats,
} from './historyConfig';

export default function ReconciliationDashboardTab({
  dashboardStats,
  formatMoneyAmounts,
  t,
  openRecordTabForUsername,
  dashboardPreset,
  handleDashboardPresetChange,
  dashboardDateRange,
  handleDashboardDateRangeChange,
  dashboardRankLimit,
  setDashboardRankLimit,
  dashboardLoading,
  refreshDashboard,
  isMobile,
  dashboardRankings,
  buildTableEmpty,
  renderPaymentMethod,
}) {
  const { Text } = Typography;
  const dashboardData = useMemo(
    () => normalizeDashboardStats(dashboardStats),
    [dashboardStats],
  );

  const dashboardSummaryCards = useMemo(() => {
    const totals = dashboardData.totals;
    const statuses = dashboardData.statuses || {};
    return [
      {
        key: 'total-money',
        label: '总支付金额',
        value: formatMoneyAmounts(totals.amounts, totals.money),
        helper: `${t('总订单数')} ${formatCount(totals.order_count)}`,
      },
      {
        key: 'success-money',
        label: '成功支付金额',
        value: formatMoneyAmounts(
          statuses.success?.amounts,
          statuses.success?.money,
        ),
        helper: `${t('成功订单')} ${formatCount(statuses.success?.order_count)}`,
      },
      {
        key: 'pending-money',
        label: '待支付金额',
        value: formatMoneyAmounts(
          statuses.pending?.amounts,
          statuses.pending?.money,
        ),
        helper: `${t('待支付订单')} ${formatCount(statuses.pending?.order_count)}`,
      },
      {
        key: 'expired-money',
        label: '失效金额',
        value: formatMoneyAmounts(
          statuses.expired?.amounts,
          statuses.expired?.money,
        ),
        helper: `${t('失效订单')} ${formatCount(statuses.expired?.order_count)}`,
      },
      {
        key: 'cancelled-money',
        label: '已取消金额',
        value: formatMoneyAmounts(
          statuses.cancelled?.amounts,
          statuses.cancelled?.money,
        ),
        helper: `${t('已取消订单')} ${formatCount(statuses.cancelled?.order_count)}`,
      },
    ];
  }, [dashboardData, t]);

  const dashboardPaymentMethods = useMemo(() => {
    const items = Object.entries(dashboardData.payment_methods || {}).map(
      ([method, stats]) => ({
        method,
        money: Number(stats?.money || 0),
        amounts: stats?.amounts,
        orderCount: Number(stats?.order_count || 0),
      }),
    );
    items.sort((left, right) => {
      if (left.orderCount !== right.orderCount) {
        return right.orderCount - left.orderCount;
      }
      return right.money - left.money;
    });
    return items;
  }, [dashboardData]);

  const dashboardRankingColumns = useMemo(
    () => [
      {
        title: t('排名'),
        key: 'rank',
        width: 72,
        render: (_, __, index) => (
          <Tag color={index < 3 ? 'orange' : 'grey'} shape='circle'>
            #{index + 1}
          </Tag>
        ),
      },
      {
        title: t('用户'),
        key: 'username',
        render: (_, record) => {
          if (!record?.username) {
            return <Text type='tertiary'>-</Text>;
          }
          return (
            <Space spacing={8} align='center'>
              <Avatar size='extra-small' color={stringToColor(record.username)}>
                {record.username.slice(0, 1).toUpperCase()}
              </Avatar>
              <div className='flex flex-col leading-5'>
                <Text
                  link
                  size='small'
                  style={{ cursor: 'pointer' }}
                  onClick={() => openRecordTabForUsername(record.username)}
                >
                  {record.username}
                </Text>
                {record.user_id ? (
                  <Text type='tertiary' size='small'>
                    ID: {record.user_id}
                  </Text>
                ) : null}
                {record.display_name ? (
                  <Text type='tertiary'>{record.display_name}</Text>
                ) : null}
              </div>
            </Space>
          );
        },
      },
      {
        title: t('充值金额'),
        key: 'money',
        width: 120,
        render: (_, record) => (
          <Text strong>
            {formatMoneyAmounts(record?.amounts, record?.money)}
          </Text>
        ),
      },
      {
        title: t('成功金额'),
        key: 'success_money',
        width: 120,
        render: (_, record) => (
          <Text type='success'>
            {formatMoneyAmounts(record?.success_amounts, record?.success_money)}
          </Text>
        ),
      },
      {
        title: t('订单数'),
        key: 'order_count',
        width: 100,
        render: (_, record) => formatCount(record?.order_count),
      },
      {
        title: t('待支付金额'),
        key: 'pending_money',
        width: 120,
        render: (_, record) => (
          <Text type='warning'>
            {formatMoneyAmounts(record?.pending_amounts, record?.pending_money)}
          </Text>
        ),
      },
    ],
    [t, openRecordTabForUsername],
  );

  return (
    <div className='space-y-4'>
      <div
        className='rounded-lg p-3 flex flex-wrap items-end gap-3'
        style={{
          background: 'var(--semi-color-fill-0)',
          border: '1px solid var(--semi-color-border)',
        }}
      >
        <div style={{ minWidth: 'min(260px, 100%)', flex: 2 }}>
          <div
            className='text-xs mb-1'
            style={{ color: 'var(--semi-color-text-2)' }}
          >
            {t('时间范围')}
          </div>
          <Space wrap>
            {DASHBOARD_PRESET_OPTIONS.map((item) => (
              <Button
                key={item.key}
                size='small'
                type={dashboardPreset === item.key ? 'primary' : 'tertiary'}
                theme={dashboardPreset === item.key ? 'solid' : 'outline'}
                onClick={() => handleDashboardPresetChange(item.key)}
              >
                {t(item.label)}
              </Button>
            ))}
          </Space>
        </div>
        <div style={{ minWidth: 'min(280px, 100%)', flex: 2 }}>
          <div
            className='text-xs mb-1'
            style={{ color: 'var(--semi-color-text-2)' }}
          >
            {t('自定义时间')}
          </div>
          <DatePicker
            className='log-date-range'
            type='dateTimeRange'
            value={dashboardDateRange}
            onChange={handleDashboardDateRangeChange}
            style={{ width: '100%' }}
          />
        </div>
        <div style={{ minWidth: 120 }}>
          <div
            className='text-xs mb-1'
            style={{ color: 'var(--semi-color-text-2)' }}
          >
            {t('榜单条数')}
          </div>
          <Select
            value={dashboardRankLimit}
            optionList={DASHBOARD_RANK_LIMIT_OPTIONS.map((item) => ({
              ...item,
              label: item.label,
            }))}
            onChange={(value) => setDashboardRankLimit(Number(value || 10))}
            size='small'
            style={{ width: '100%' }}
          />
        </div>
        <Button
          type='primary'
          loading={dashboardLoading}
          onClick={refreshDashboard}
        >
          {t('刷新')}
        </Button>
      </div>

      <div
        className='grid gap-3'
        style={{
          gridTemplateColumns: isMobile
            ? '1fr'
            : 'repeat(auto-fit, minmax(180px, 1fr))',
        }}
      >
        {dashboardSummaryCards.map((item) => (
          <Card
            key={item.key}
            bordered={false}
            bodyStyle={{ padding: 16 }}
            style={{
              background: 'var(--semi-color-bg-1)',
              border: '1px solid var(--semi-color-border)',
            }}
          >
            <Text type='tertiary' size='small'>
              {t(item.label)}
            </Text>
            <div className='mt-2 text-xl font-semibold'>{item.value}</div>
            <Text type='tertiary' size='small'>
              {item.helper}
            </Text>
          </Card>
        ))}
      </div>

      <div
        className='grid gap-4'
        style={{
          gridTemplateColumns: isMobile
            ? '1fr'
            : 'minmax(0, 1.6fr) minmax(280px, 1fr)',
        }}
      >
        <Card
          bordered={false}
          bodyStyle={{ padding: 0 }}
          style={{
            background: 'var(--semi-color-bg-1)',
            border: '1px solid var(--semi-color-border)',
          }}
          title={t('充值金额榜单')}
        >
          <Table
            columns={dashboardRankingColumns}
            dataSource={dashboardRankings}
            loading={dashboardLoading}
            rowKey={(record) =>
              String(record?.user_id || record?.username || '')
            }
            size='small'
            pagination={false}
            scroll={{ x: '100%' }}
            empty={buildTableEmpty(t, '暂无充值榜单数据')}
          />
        </Card>

        <Card
          bordered={false}
          bodyStyle={{ padding: 16 }}
          style={{
            background: 'var(--semi-color-bg-1)',
            border: '1px solid var(--semi-color-border)',
          }}
          title={t('支付方式分布')}
        >
          {dashboardPaymentMethods.length === 0 ? (
            buildTableEmpty(t, '暂无统计数据')
          ) : (
            <div className='space-y-3'>
              {dashboardPaymentMethods.map((item) => (
                <div
                  key={item.method}
                  className='flex items-center justify-between gap-3'
                >
                  <div className='flex items-center gap-2'>
                    {renderPaymentMethod(item.method)}
                    <Text type='tertiary' size='small'>
                      {formatCount(item.orderCount)} {t('单')}
                    </Text>
                  </div>
                  <Text strong>
                    {formatMoneyAmounts(item.amounts, item.money)}
                  </Text>
                </div>
              ))}
            </div>
          )}
        </Card>
      </div>
    </div>
  );
}
