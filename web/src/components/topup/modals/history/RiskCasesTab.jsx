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
  Input,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { IconSearch } from '@douyinfe/semi-icons';
import { stringToColor, timestamp2string } from '../../../../helpers';
import { formatPaymentRecordMoney as formatMoney } from '../../../../helpers/paymentRecordView';
import {
  STATUS_CONFIG,
  RISK_STATUS_OPTIONS,
  RISK_RECORD_TYPE_OPTIONS,
  RISK_REASON_OPTIONS,
} from './historyConfig';

export default function RiskCasesTab({
  t,
  RECORD_TYPE_MAP,
  renderRiskStatusTag,
  filterByUsername,
  renderRiskReason,
  openRiskCaseDetail,
  riskFilters,
  handleRiskFilterChange,
  applyRiskFilters,
  resetRiskFilters,
  riskCases,
  riskLoading,
  riskPage,
  riskPageSize,
  riskTotal,
  setRiskPage,
  setRiskPageSize,
  buildTableEmpty,
}) {
  const { Text } = Typography;
  const riskCaseColumns = useMemo(() => {
    return [
      {
        title: t('异常单'),
        key: 'trade',
        width: 260,
        render: (_, record) => (
          <div className='flex flex-col gap-1'>
            <Space wrap>
              <Tag shape='circle' color='grey' size='small'>
                {t(
                  RECORD_TYPE_MAP[record.record_type] ||
                    record.record_type ||
                    '-',
                )}
              </Tag>
              {renderRiskStatusTag(record.status)}
            </Space>
            <Text copyable>{record.trade_no || '-'}</Text>
          </div>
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
                  onClick={() => filterByUsername(record.username)}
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
        title: t('异常原因'),
        key: 'reason',
        render: (_, record) => (
          <div className='flex flex-col gap-1'>
            <Text>{renderRiskReason(record.reason)}</Text>
            <Text type='tertiary' size='small'>
              {t('订单状态')}:{' '}
              {t(
                STATUS_CONFIG[record.order_status]?.label ||
                  record.order_status ||
                  '-',
              )}
            </Text>
          </div>
        ),
      },
      {
        title: t('金额对比'),
        key: 'money',
        render: (_, record) => (
          <div className='flex flex-col gap-1'>
            <Text type='tertiary' size='small'>
              {t('预期')}: {formatMoney(record.expected_money, record.currency)}
            </Text>
            <Text size='small'>
              {t('回调')}: {formatMoney(record.received_money, record.currency)}
            </Text>
          </div>
        ),
      },
      {
        title: t('创建时间'),
        dataIndex: 'created_at',
        key: 'created_at',
        render: (value) => (value ? timestamp2string(value) : '-'),
      },
      {
        title: t('操作'),
        key: 'action',
        render: (_, record) => (
          <Button
            size='small'
            theme='outline'
            onClick={() => openRiskCaseDetail(record.id, record)}
          >
            {t('查看详情')}
          </Button>
        ),
      },
    ];
  }, [riskFilters, t]);

  return (
    <>
      <div className='mb-3'>
        <div
          className='rounded-lg p-3 flex flex-wrap items-end gap-3'
          style={{
            background: 'var(--semi-color-fill-0)',
            border: '1px solid var(--semi-color-border)',
          }}
        >
          <div style={{ minWidth: 220, flex: 2 }}>
            <div
              className='text-xs mb-1'
              style={{ color: 'var(--semi-color-text-2)' }}
            >
              {t('订单号')}
            </div>
            <Input
              prefix={<IconSearch />}
              placeholder={t('订单号')}
              value={riskFilters.keyword}
              onChange={(value) => handleRiskFilterChange('keyword', value)}
              onEnterPress={() => applyRiskFilters()}
              showClear
              size='small'
            />
          </div>
          <div style={{ minWidth: 160, flex: 1 }}>
            <div
              className='text-xs mb-1'
              style={{ color: 'var(--semi-color-text-2)' }}
            >
              {t('ID/用户名')}
            </div>
            <Input
              placeholder={t('ID/用户名')}
              value={riskFilters.username}
              onChange={(value) => handleRiskFilterChange('username', value)}
              onEnterPress={() => applyRiskFilters()}
              showClear
              size='small'
            />
          </div>
          <div style={{ minWidth: 120, flex: 1 }}>
            <div
              className='text-xs mb-1'
              style={{ color: 'var(--semi-color-text-2)' }}
            >
              {t('状态')}
            </div>
            <Select
              value={riskFilters.status}
              optionList={RISK_STATUS_OPTIONS.map((item) => ({
                ...item,
                label: t(item.label),
              }))}
              onChange={(value) => handleRiskFilterChange('status', value)}
              size='small'
              style={{ width: '100%' }}
            />
          </div>
          <div style={{ minWidth: 130, flex: 1 }}>
            <div
              className='text-xs mb-1'
              style={{ color: 'var(--semi-color-text-2)' }}
            >
              {t('订单类型')}
            </div>
            <Select
              value={riskFilters.recordType}
              optionList={RISK_RECORD_TYPE_OPTIONS.map((item) => ({
                ...item,
                label: t(item.label),
              }))}
              onChange={(value) => handleRiskFilterChange('recordType', value)}
              size='small'
              style={{ width: '100%' }}
            />
          </div>
          <div style={{ minWidth: 160, flex: 1 }}>
            <div
              className='text-xs mb-1'
              style={{ color: 'var(--semi-color-text-2)' }}
            >
              {t('异常原因')}
            </div>
            <Select
              value={riskFilters.reason}
              optionList={RISK_REASON_OPTIONS.map((item) => ({
                ...item,
                label: t(item.label),
              }))}
              onChange={(value) => handleRiskFilterChange('reason', value)}
              size='small'
              style={{ width: '100%' }}
            />
          </div>
          <Space>
            <Button type='primary' onClick={() => applyRiskFilters()}>
              {t('搜索')}
            </Button>
            <Button
              theme='borderless'
              type='tertiary'
              onClick={resetRiskFilters}
            >
              {t('重置')}
            </Button>
          </Space>
        </div>
      </div>
      <Table
        columns={riskCaseColumns}
        dataSource={riskCases}
        loading={riskLoading}
        rowKey={(record) => String(record?.id || 0)}
        size='small'
        pagination={{
          currentPage: riskPage,
          pageSize: riskPageSize,
          total: riskTotal,
          showSizeChanger: true,
          pageSizeOpts: [10, 20, 50, 100],
          onPageChange: (currentPage) => setRiskPage(currentPage),
          onPageSizeChange: (currentPageSize) => {
            setRiskPageSize(currentPageSize);
            setRiskPage(1);
          },
        }}
        scroll={{ x: '100%' }}
        empty={buildTableEmpty(t, '暂无异常单')}
      />
    </>
  );
}
