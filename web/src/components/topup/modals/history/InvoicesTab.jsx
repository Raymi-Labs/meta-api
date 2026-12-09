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
import {
  renderQuota,
  stringToColor,
  timestamp2string,
} from '../../../../helpers';
import { formatPaymentRecordMoney as formatMoney } from '../../../../helpers/paymentRecordView';
import { INVOICE_STATUS_OPTIONS } from './historyConfig';

export default function InvoicesTab({
  userIsAdmin,
  activeTab,
  t,
  renderInvoiceStatusTag,
  filterByUsername,
  getInvoiceTypeLabel,
  buildInvoiceTitleCopyText,
  getInvoiceFileUrl,
  viewInvoicePdf,
  renderInvoiceSendStatusTag,
  viewInvoiceDetailBill,
  viewInvoiceServiceConfirmation,
  openInvoiceDetail,
  openInvoiceReviewModal,
  openResendInvoiceEmailModal,
  invoiceFilters,
  handleInvoiceFilterChange,
  applyInvoiceFilters,
  resetInvoiceFilters,
  openInvoiceApplyModal,
  invoices,
  invoiceLoading,
  invoicePage,
  invoicePageSize,
  invoiceTotal,
  setInvoicePage,
  setInvoicePageSize,
  buildTableEmpty,
}) {
  const { Text } = Typography;
  const invoiceColumns = useMemo(() => {
    const isReviewMode = userIsAdmin && activeTab === 'invoices';
    const columns = [
      {
        title: t('状态'),
        dataIndex: 'status',
        key: 'status',
        width: 100,
        render: renderInvoiceStatusTag,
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
        title: t('发票抬头'),
        key: 'title',
        width: 240,
        render: (_, record) => (
          <div className='flex flex-col gap-1'>
            <Space wrap>
              <Tag
                shape='circle'
                size='small'
                color={record?.invoice_type === 'special' ? 'red' : 'green'}
              >
                {t(getInvoiceTypeLabel(record?.invoice_type))}
              </Tag>
              <Tag shape='circle' size='small' color='blue'>
                {t(record?.title_type === 'company' ? '企业' : '个人')}
              </Tag>
              <Tag
                shape='circle'
                size='small'
                color={
                  record?.source_type === 'manual_transfer' ? 'orange' : 'grey'
                }
              >
                {t(
                  record?.source_type === 'manual_transfer'
                    ? '转账'
                    : '平台订单',
                )}
              </Tag>
              <Text
                strong
                copyable={{ content: buildInvoiceTitleCopyText(record) }}
              >
                {record?.title || '-'}
              </Text>
            </Space>
            {record?.need_detail_bill !== false ? (
              <Tag shape='circle' size='small' color='cyan'>
                {t('已申请明细账单')}
              </Tag>
            ) : null}
            {record?.need_service_confirmation ? (
              <Tag shape='circle' size='small' color='purple'>
                {t('已申请产品明细清单')}
              </Tag>
            ) : null}
            {record?.tax_number ? (
              <Text
                type='tertiary'
                size='small'
                copyable={{ content: buildInvoiceTitleCopyText(record) }}
              >
                {record.tax_number}
              </Text>
            ) : null}
          </div>
        ),
      },
      {
        title: t('申请金额'),
        key: 'total',
        width: 140,
        render: (_, record) => (
          <div className='flex flex-col gap-1'>
            <Text type='danger'>{formatMoney(record?.total_money)}</Text>
            {Number(record?.total_quota || 0) > 0 ? (
              <Text type='tertiary' size='small'>
                {renderQuota(record.total_quota)}
              </Text>
            ) : null}
          </div>
        ),
      },
      {
        title: t('订单'),
        key: 'items',
        width: 260,
        render: (_, record) => (
          <div className='flex flex-col gap-1'>
            <Text type='tertiary' size='small'>
              {(record?.items || []).length} {t('笔订单')}
            </Text>
            {(record?.items || []).slice(0, 2).map((item) => (
              <Text key={item.id} copyable ellipsis style={{ maxWidth: 220 }}>
                {item.trade_no || `${item.order_type}-${item.order_id}`}
              </Text>
            ))}
          </div>
        ),
      },
      {
        title: t('接收方式'),
        key: 'contact',
        width: 180,
        render: (_, record) => (
          <div className='flex flex-col gap-1'>
            <Text copyable>{record?.email || '-'}</Text>
            {record?.phone ? (
              <Text type='tertiary' size='small'>
                {record.phone}
              </Text>
            ) : null}
          </div>
        ),
      },
      {
        title: t('发票信息'),
        key: 'invoice_info',
        width: 240,
        render: (_, record) => {
          const fileUrl = getInvoiceFileUrl(record);
          const hasInvoiceInfo =
            fileUrl ||
            record?.invoice_url ||
            record?.invoice_send_status ||
            record?.invoice_send_error;
          return (
            <div className='flex flex-col gap-1'>
              {!hasInvoiceInfo ? <Text type='tertiary'>-</Text> : null}
              <Space wrap spacing={4}>
                {fileUrl ? (
                  <Button
                    size='small'
                    theme='borderless'
                    style={{ padding: 0 }}
                    onClick={() => viewInvoicePdf(record)}
                  >
                    {t('查看 PDF')}
                  </Button>
                ) : null}
                {record?.invoice_url ? (
                  <a href={record.invoice_url} target='_blank' rel='noreferrer'>
                    {t('查看链接')}
                  </a>
                ) : null}
              </Space>
              {record?.invoice_send_status ? (
                <Space wrap spacing={4}>
                  {renderInvoiceSendStatusTag(record.invoice_send_status)}
                  {record?.invoice_sent_to ? (
                    <Text type='tertiary' size='small' copyable>
                      {record.invoice_sent_to}
                    </Text>
                  ) : null}
                </Space>
              ) : null}
              {record?.invoice_send_status === 'failed' &&
              record?.invoice_send_error ? (
                <Text
                  type='danger'
                  size='small'
                  ellipsis={{ showTooltip: true }}
                  style={{ maxWidth: 200 }}
                >
                  {record.invoice_send_error}
                </Text>
              ) : null}
            </div>
          );
        },
      },
      {
        title: t('提交时间'),
        dataIndex: 'created_at',
        key: 'created_at',
        width: 150,
        render: (value) => (value ? timestamp2string(value) : '-'),
      },
      {
        title: t('备注'),
        key: 'remark',
        render: (_, record) => record?.admin_remark || record?.remark || '-',
      },
    );

    const detailButton = (record) => (
      <Button
        size='small'
        theme='outline'
        onClick={() => openInvoiceDetail(record)}
      >
        {t('详情')}
      </Button>
    );

    columns.push({
      title: t('操作'),
      key: 'action',
      width: isReviewMode ? 320 : 100,
      render: (_, record) =>
        isReviewMode ? (
          <Space wrap>
            {detailButton(record)}
            <Button
              size='small'
              theme='outline'
              onClick={() => viewInvoiceDetailBill(record)}
            >
              {t('明细账单')}
            </Button>
            <Button
              size='small'
              theme='outline'
              onClick={() => viewInvoiceServiceConfirmation(record)}
            >
              {t('产品明细清单')}
            </Button>
            {record?.status === 'pending' ? (
              <>
                <Button
                  size='small'
                  type='primary'
                  theme='outline'
                  onClick={() => openInvoiceReviewModal(record, 'approve')}
                >
                  {t('通过')}
                </Button>
                <Button
                  size='small'
                  type='danger'
                  theme='outline'
                  onClick={() => openInvoiceReviewModal(record, 'reject')}
                >
                  {t('驳回')}
                </Button>
              </>
            ) : null}
            {record?.status === 'invoiced' && record?.invoice_file_name ? (
              <Button
                size='small'
                type='warning'
                theme='outline'
                onClick={() => openResendInvoiceEmailModal(record)}
              >
                {t('重新发送')}
              </Button>
            ) : null}
          </Space>
        ) : (
          detailButton(record)
        ),
    });

    return columns;
  }, [
    userIsAdmin,
    activeTab,
    t,
    openInvoiceDetail,
    viewInvoiceDetailBill,
    viewInvoiceServiceConfirmation,
    openInvoiceReviewModal,
    openResendInvoiceEmailModal,
  ]);

  return (
    <>
      <div className='mb-3 flex flex-wrap items-end gap-3'>
        {userIsAdmin ? (
          <div style={{ minWidth: 180, flex: 1 }}>
            <div
              className='text-xs mb-1'
              style={{ color: 'var(--semi-color-text-2)' }}
            >
              {t('ID/用户名')}
            </div>
            <Input
              placeholder={t('ID/用户名')}
              value={invoiceFilters.username}
              onChange={(value) => handleInvoiceFilterChange('username', value)}
              onEnterPress={() => applyInvoiceFilters()}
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
            value={invoiceFilters.status}
            optionList={INVOICE_STATUS_OPTIONS.map((item) => ({
              ...item,
              label: t(item.label),
            }))}
            onChange={(value) => handleInvoiceFilterChange('status', value)}
            size='small'
            style={{ width: '100%' }}
          />
        </div>
        <Space>
          <Button type='primary' onClick={() => applyInvoiceFilters()}>
            {t('搜索')}
          </Button>
          <Button
            theme='borderless'
            type='tertiary'
            onClick={resetInvoiceFilters}
          >
            {t('重置')}
          </Button>
          {!userIsAdmin ? (
            <Button
              type='primary'
              theme='outline'
              onClick={() => openInvoiceApplyModal()}
            >
              {t('申请发票')}
            </Button>
          ) : null}
        </Space>
      </div>
      <Table
        columns={invoiceColumns}
        dataSource={invoices}
        loading={invoiceLoading}
        rowKey={(record) => String(record?.id || 0)}
        size='small'
        pagination={{
          currentPage: invoicePage,
          pageSize: invoicePageSize,
          total: invoiceTotal,
          showSizeChanger: true,
          pageSizeOpts: [10, 20, 50, 100],
          onPageChange: (currentPage) => setInvoicePage(currentPage),
          onPageSizeChange: (currentPageSize) => {
            setInvoicePageSize(currentPageSize);
            setInvoicePage(1);
          },
        }}
        scroll={{ x: '100%' }}
        empty={buildTableEmpty(t, '暂无发票申请')}
      />
    </>
  );
}
