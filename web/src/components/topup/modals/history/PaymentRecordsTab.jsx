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
  Collapsible,
  Input,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { IconFilter, IconSearch } from '@douyinfe/semi-icons';
import { Coins } from 'lucide-react';
import {
  renderQuota,
  renderQuotaWithAmount,
  stringToColor,
  timestamp2string,
} from '../../../../helpers';
import {
  resolveOrderType,
  formatPaymentRecordMoney as formatMoney,
} from '../../../../helpers/paymentRecordView';
import { STATUS_OPTIONS, PAYMENT_OPTIONS } from './historyConfig';

export default function PaymentRecordsTab({
  t,
  renderRecordNo,
  renderRecordType,
  userIsAdmin,
  filterByUsername,
  renderPaymentMethod,
  isSellableTokenPurchase,
  isSubscriptionTopup,
  renderStatusBadge,
  renderInvoiceRecordStatus,
  renderRiskSummary,
  confirmAdminComplete,
  openRiskCaseDetail,
  resolveRiskRecordType,
  canCreateRiskCase,
  confirmCreateRiskCase,
  filters,
  riskFilters,
  invoiceStatusMap,
  handleFilterChange,
  applyFilters,
  showFilters,
  activeFilterTags,
  setShowFilters,
  resetFilters,
  removeFilterTag,
  topups,
  loading,
  page,
  pageSize,
  total,
  setPage,
  setPageSize,
  buildTableEmpty,
}) {
  const { Text } = Typography;
  const recordColumns = useMemo(() => {
    const columns = [
      {
        title: t('订单号'),
        dataIndex: 'trade_no',
        key: 'trade_no',
        width: 200,
        render: (_, record) => renderRecordNo(record),
      },
      {
        title: t('类型 / 商品'),
        key: 'record_type',
        width: 200,
        render: (_, record) => renderRecordType(record),
      },
    ];

    if (userIsAdmin) {
      columns.push({
        title: t('用户名'),
        dataIndex: 'username',
        key: 'username',
        render: (_, record) => {
          const username = record?.username || '';
          const displayName = record?.display_name || '';
          if (!username) {
            return <Text type='tertiary'>-</Text>;
          }

          return (
            <Space spacing={8} align='center'>
              <Avatar size='extra-small' color={stringToColor(username)}>
                {username.slice(0, 1).toUpperCase()}
              </Avatar>
              <div className='flex flex-col leading-5'>
                {record?.user_id > 0 ? (
                  <Text type='tertiary' size='small'>
                    ID: {record.user_id}
                  </Text>
                ) : null}
                <Text
                  link
                  size='small'
                  style={{ cursor: 'pointer' }}
                  onClick={() => filterByUsername(username)}
                >
                  {username}
                </Text>
                {displayName ? (
                  <Text type='tertiary'>{displayName}</Text>
                ) : null}
              </div>
            </Space>
          );
        },
      });
    }

    columns.push(
      {
        title: t('支付方式'),
        dataIndex: 'payment_method',
        key: 'payment_method',
        render: renderPaymentMethod,
      },
      {
        title: t('充值额度'),
        dataIndex: 'amount',
        key: 'amount',
        render: (amount, record) => {
          if (isSellableTokenPurchase(record)) {
            return <Text type='tertiary'>-</Text>;
          }
          if (isSubscriptionTopup(record)) {
            return (
              <Tag color='purple' shape='circle' size='small'>
                SUB
              </Tag>
            );
          }
          return (
            <span className='flex items-center gap-1'>
              <Coins size={16} />
              <Text>{renderQuotaWithAmount(amount ?? 0)}</Text>
            </span>
          );
        },
      },
      {
        title: t('支付金额'),
        dataIndex: 'money',
        key: 'money',
        render: (money, record) => {
          if (isSellableTokenPurchase(record)) {
            return (
              <Text type='danger'>{renderQuota(record?.amount ?? 0)}</Text>
            );
          }
          if (record?.payment_amount_known === false) {
            return <Text type='tertiary'>-</Text>;
          }
          const currency = record?.currency || 'CNY';
          const paidCurrency = record?.paid_currency || '';
          const showSettlement =
            Number(record?.paid_money || 0) > 0 &&
            paidCurrency &&
            (paidCurrency !== currency ||
              Math.abs(Number(record.paid_money) - Number(money || 0)) > 1e-6);
          return (
            <div className='flex flex-col'>
              <Text type='danger'>{formatMoney(money, currency)}</Text>
              {showSettlement ? (
                <Text type='tertiary' size='small'>
                  {t('渠道结算')}：
                  {formatMoney(record.paid_money, paidCurrency)}
                </Text>
              ) : null}
            </div>
          );
        },
      },
      {
        title: t('状态'),
        dataIndex: 'status',
        key: 'status',
        render: renderStatusBadge,
      },
      {
        title: t('发票'),
        key: 'invoice',
        width: 130,
        render: (_, record) => renderInvoiceRecordStatus(record),
      },
      {
        title: t('创建时间'),
        dataIndex: 'create_time',
        key: 'create_time',
        render: (time) => (time ? timestamp2string(time) : '-'),
      },
    );

    if (userIsAdmin) {
      columns.push({
        title: t('风控'),
        key: 'risk',
        width: 150,
        render: (_, record) => renderRiskSummary(record),
      });
      columns.push({
        title: t('操作'),
        key: 'action',
        width: 220,
        render: (_, record) => {
          const actionButtons = [];

          if (
            record?.record_type === 'topup' &&
            record?.status === 'pending' &&
            !record?.risk_case_id
          ) {
            actionButtons.push(
              <Button
                key='complete'
                size='small'
                type='primary'
                theme='outline'
                onClick={() => confirmAdminComplete(record.trade_no)}
              >
                {t('补单')}
              </Button>,
            );
          }

          if (record?.risk_case_id) {
            actionButtons.push(
              <Button
                key='detail'
                size='small'
                theme='outline'
                onClick={() =>
                  openRiskCaseDetail(record.risk_case_id, {
                    id: record.risk_case_id,
                    trade_no: record.trade_no,
                    record_type:
                      resolveRiskRecordType(record) || resolveOrderType(record),
                    status: record.risk_status,
                    reason: record.risk_reason,
                    user_id: record.user_id,
                    username: record.username,
                    display_name: record.display_name,
                    payment_method: record.payment_method,
                    expected_amount: record.amount,
                    expected_money: record.paid_money || record.money,
                    currency: record.paid_currency || record.currency,
                    order_status: record.status,
                  })
                }
              >
                {t('查看异常')}
              </Button>,
            );
          } else if (canCreateRiskCase(record)) {
            actionButtons.push(
              <Button
                key='mark-risk'
                size='small'
                theme='outline'
                type='danger'
                onClick={() => confirmCreateRiskCase(record)}
              >
                {t('标记异常')}
              </Button>,
            );
          }

          if (actionButtons.length === 0) {
            return null;
          }
          return <Space wrap>{actionButtons}</Space>;
        },
      });
    }

    return columns;
  }, [userIsAdmin, filters, riskFilters, invoiceStatusMap, t]);

  return (
    <>
      <div className='mb-3'>
        <div className='flex items-center gap-2'>
          <Input
            prefix={<IconSearch />}
            placeholder={t('订单号 / 商品名')}
            value={filters.keyword}
            onChange={(value) => handleFilterChange('keyword', value)}
            onEnterPress={() => applyFilters()}
            showClear
            style={{ flex: 1 }}
          />
          <Button
            icon={<IconFilter />}
            theme={showFilters ? 'solid' : 'light'}
            type={activeFilterTags.length > 0 ? 'primary' : 'tertiary'}
            onClick={() => setShowFilters((current) => !current)}
          >
            {t('筛选')}
            {activeFilterTags.length > 0 ? ` (${activeFilterTags.length})` : ''}
          </Button>
          <Button type='primary' onClick={() => applyFilters()}>
            {t('搜索')}
          </Button>
          {activeFilterTags.length > 0 ? (
            <Button theme='borderless' type='tertiary' onClick={resetFilters}>
              {t('重置')}
            </Button>
          ) : null}
        </div>

        {!showFilters && activeFilterTags.length > 0 ? (
          <div className='flex flex-wrap items-center gap-1 mt-2'>
            {activeFilterTags.map((tag) => (
              <Tag
                key={tag.key}
                closable
                size='small'
                color='blue'
                shape='circle'
                onClose={() => removeFilterTag(tag.key)}
              >
                {tag.label}
              </Tag>
            ))}
          </div>
        ) : null}

        <Collapsible isOpen={showFilters} keepDOM>
          <div
            className='mt-2 rounded-lg p-3 flex flex-wrap items-end gap-3'
            style={{
              background: 'var(--semi-color-fill-0)',
              border: '1px solid var(--semi-color-border)',
            }}
          >
            {userIsAdmin ? (
              <div style={{ minWidth: 160, flex: 1 }}>
                <div
                  className='text-xs mb-1'
                  style={{ color: 'var(--semi-color-text-2)' }}
                >
                  {t('ID/用户名')}
                </div>
                <Input
                  placeholder={t('ID/用户名')}
                  value={filters.username}
                  onChange={(value) => handleFilterChange('username', value)}
                  onEnterPress={() => applyFilters()}
                  showClear
                  size='small'
                />
              </div>
            ) : null}
            <div style={{ minWidth: 120, flex: 1 }}>
              <div
                className='text-xs mb-1'
                style={{ color: 'var(--semi-color-text-2)' }}
              >
                {t('状态')}
              </div>
              <Select
                value={filters.status}
                optionList={STATUS_OPTIONS.map((item) => ({
                  ...item,
                  label: t(item.label),
                }))}
                onChange={(value) => handleFilterChange('status', value)}
                size='small'
                style={{ width: '100%' }}
              />
            </div>
            <div style={{ minWidth: 130, flex: 1 }}>
              <div
                className='text-xs mb-1'
                style={{ color: 'var(--semi-color-text-2)' }}
              >
                {t('支付方式')}
              </div>
              <Select
                value={filters.paymentMethod}
                optionList={PAYMENT_OPTIONS.map((item) => ({
                  ...item,
                  label: t(item.label),
                }))}
                onChange={(value) => handleFilterChange('paymentMethod', value)}
                size='small'
                style={{ width: '100%' }}
              />
            </div>
          </div>
        </Collapsible>
      </div>
      <Table
        columns={recordColumns}
        dataSource={topups}
        loading={loading}
        rowKey={(record) =>
          `${record?.record_type || 'topup'}-${record?.id || '0'}`
        }
        size='small'
        pagination={{
          currentPage: page,
          pageSize,
          total,
          showSizeChanger: true,
          pageSizeOpts: [10, 20, 50, 100],
          onPageChange: (currentPage) => setPage(currentPage),
          onPageSizeChange: (currentPageSize) => {
            setPageSize(currentPageSize);
            setPage(1);
          },
        }}
        scroll={{ x: '100%' }}
        empty={buildTableEmpty(t, '暂无支付记录')}
      />
    </>
  );
}
