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
  Modal,
  Select,
  Space,
  Table,
  Typography,
} from '@douyinfe/semi-ui';
import {
  renderQuota,
  stringToColor,
  timestamp2string,
} from '../../../../helpers';
import { WITHDRAWAL_STATUS_OPTIONS, maskAlipayAccount } from './historyConfig';

export default function WithdrawalsTab({
  userIsAdmin,
  activeTab,
  t,
  renderWithdrawalStatusTag,
  filterByUsername,
  formatAmountCents,
  confirmApproveWithdrawal,
  confirmRejectWithdrawal,
  withdrawalFilters,
  withdrawalPage,
  withdrawalPageSize,
  withdrawalAppliedFilters,
  handleWithdrawalFilterChange,
  applyWithdrawalFilters,
  resetWithdrawalFilters,
  withdrawals,
  withdrawalLoading,
  withdrawalTotal,
  setWithdrawalPage,
  setWithdrawalPageSize,
  buildTableEmpty,
}) {
  const { Text } = Typography;
  const withdrawalColumns = useMemo(() => {
    const isReviewMode = userIsAdmin && activeTab === 'withdrawals';
    const columns = [
      {
        title: t('状态'),
        dataIndex: 'status',
        key: 'status',
        width: 100,
        render: renderWithdrawalStatusTag,
      },
    ];

    if (isReviewMode) {
      columns.push({
        title: t('用户'),
        key: 'username',
        width: 180,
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
                <Text type='tertiary' size='small'>
                  ID: {record.user_id}
                </Text>
                <Text
                  link
                  size='small'
                  style={{ cursor: 'pointer' }}
                  onClick={() => filterByUsername(record.username)}
                >
                  {record.username}
                </Text>
                {record.display_name ? (
                  <Text type='tertiary'>{record.display_name}</Text>
                ) : null}
              </div>
            </Space>
          );
        },
      });
    }

    columns.push(
      {
        title: t('提现额度'),
        dataIndex: 'quota',
        key: 'quota',
        width: 130,
        render: (quota) => <Text strong>{renderQuota(quota || 0)}</Text>,
      },
      {
        title: t('预计到账'),
        dataIndex: 'amount_cents',
        key: 'amount_cents',
        width: 120,
        render: (amountCents) => (
          <Text type='danger'>{formatAmountCents(amountCents)}</Text>
        ),
      },
      {
        title: t('支付宝信息'),
        key: 'alipay',
        width: 220,
        render: (_, record) => (
          <div className='flex flex-col gap-1'>
            <Text copyable={userIsAdmin}>
              {userIsAdmin
                ? record?.alipay_account || '-'
                : maskAlipayAccount(record?.alipay_account)}
            </Text>
            <Text type='tertiary' size='small'>
              {record?.alipay_name || '-'}
            </Text>
          </div>
        ),
      },
      {
        title: t('提交时间'),
        dataIndex: 'created_at',
        key: 'created_at',
        width: 150,
        render: (value) => (value ? timestamp2string(value) : '-'),
      },
      {
        title: t('审核时间'),
        dataIndex: 'reviewed_at',
        key: 'reviewed_at',
        width: 150,
        render: (value) => (value ? timestamp2string(value) : '-'),
      },
      {
        title: t('备注'),
        dataIndex: 'admin_remark',
        key: 'admin_remark',
        render: (value) => value || <Text type='tertiary'>-</Text>,
      },
    );

    if (isReviewMode) {
      columns.push({
        title: t('操作'),
        key: 'action',
        width: 150,
        render: (_, record) => {
          if (record?.status !== 'pending') {
            return <Text type='tertiary'>-</Text>;
          }
          return (
            <Space wrap>
              <Button
                size='small'
                type='primary'
                theme='outline'
                onClick={() => confirmApproveWithdrawal(record)}
              >
                {t('通过')}
              </Button>
              <Button
                size='small'
                type='danger'
                theme='outline'
                onClick={() => confirmRejectWithdrawal(record)}
              >
                {t('驳回')}
              </Button>
            </Space>
          );
        },
      });
    }

    return columns;
  }, [
    userIsAdmin,
    activeTab,
    withdrawalFilters,
    withdrawalPage,
    withdrawalPageSize,
    withdrawalAppliedFilters,
    t,
  ]);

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
          {userIsAdmin && activeTab === 'withdrawals' ? (
            <div style={{ minWidth: 180, flex: 1 }}>
              <div
                className='text-xs mb-1'
                style={{ color: 'var(--semi-color-text-2)' }}
              >
                {t('ID/用户名')}
              </div>
              <Input
                placeholder={t('ID/用户名')}
                value={withdrawalFilters.username}
                onChange={(value) =>
                  handleWithdrawalFilterChange('username', value)
                }
                onEnterPress={() => applyWithdrawalFilters()}
                showClear
                size='small'
              />
            </div>
          ) : null}
          <div style={{ minWidth: 140, flex: 1 }}>
            <div
              className='text-xs mb-1'
              style={{ color: 'var(--semi-color-text-2)' }}
            >
              {t('状态')}
            </div>
            <Select
              value={withdrawalFilters.status}
              optionList={WITHDRAWAL_STATUS_OPTIONS.map((item) => ({
                ...item,
                label: t(item.label),
              }))}
              onChange={(value) =>
                handleWithdrawalFilterChange('status', value)
              }
              size='small'
              style={{ width: '100%' }}
            />
          </div>
          <Space>
            <Button type='primary' onClick={() => applyWithdrawalFilters()}>
              {t('搜索')}
            </Button>
            <Button
              theme='borderless'
              type='tertiary'
              onClick={resetWithdrawalFilters}
            >
              {t('重置')}
            </Button>
          </Space>
        </div>
      </div>
      <Table
        columns={withdrawalColumns}
        dataSource={withdrawals}
        loading={withdrawalLoading}
        rowKey={(record) => String(record?.id || 0)}
        size='small'
        pagination={{
          currentPage: withdrawalPage,
          pageSize: withdrawalPageSize,
          total: withdrawalTotal,
          showSizeChanger: true,
          pageSizeOpts: [10, 20, 50, 100],
          onPageChange: (currentPage) => setWithdrawalPage(currentPage),
          onPageSizeChange: (currentPageSize) => {
            setWithdrawalPageSize(currentPageSize);
            setWithdrawalPage(1);
          },
        }}
        scroll={{ x: '100%' }}
        empty={buildTableEmpty(
          t,
          activeTab === 'withdrawals' ? '暂无提现审核记录' : '暂无提现订单',
        )}
      />
    </>
  );
}

export function WithdrawalReviewModal({
  t,
  reviewState,
  submitReviewModal,
  closeReviewModal,
  reviewSubmitting,
  reviewRemark,
  setReviewRemark,
}) {
  return (
    <Modal
      className='topup-history-modal'
      title={t(
        reviewState.action === 'approve' ? '通过提现申请' : '驳回提现申请',
      )}
      visible={reviewState.visible}
      onOk={submitReviewModal}
      onCancel={closeReviewModal}
      confirmLoading={reviewSubmitting}
      maskClosable={false}
      okButtonProps={
        reviewState.action === 'reject' ? { type: 'danger' } : undefined
      }
    >
      <div className='space-y-3'>
        <div>
          {t(
            reviewState.action === 'approve'
              ? '请确认已通过支付宝完成转账后再点击通过。'
              : '驳回后会把冻结的待使用收益退回给用户。',
          )}
        </div>
        <Input
          placeholder={t('审核备注，可选')}
          value={reviewRemark}
          onChange={setReviewRemark}
          maxLength={255}
          showClear
        />
      </div>
    </Modal>
  );
}
