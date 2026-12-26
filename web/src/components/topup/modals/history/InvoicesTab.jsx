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
import BillingRecords from './BillingRecords';
import { trimGoSpace } from './invoiceContentHelper';
import {
  Avatar,
  Button,
  Input,
  Select,
  Space,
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

const COMPACT_REVIEW_WIDTHS = [88, 148, 204, 112, 240];
const WIDE_REVIEW_WIDTHS = [100, 170, 238, 135, 252];
const COMPACT_REVIEW_QUERY = '(max-width: 1100px)';
const ACTIVE_SEND_STATUSES = ['queued', 'sending'];
const wrapStyle = {
  minWidth: 0,
  overflowWrap: 'anywhere',
  wordBreak: 'break-word',
};

function matchesCompactReview() {
  if (typeof window === 'undefined' || !window.matchMedia) return false;
  return window.matchMedia(COMPACT_REVIEW_QUERY).matches;
}

function useCompactReviewLayout() {
  const [compact, setCompact] = useState(matchesCompactReview);
  useEffect(() => {
    if (typeof window === 'undefined' || !window.matchMedia) return undefined;
    const media = window.matchMedia(COMPACT_REVIEW_QUERY);
    const update = () => setCompact(media.matches);
    update();
    media.addEventListener('change', update);
    return () => media.removeEventListener('change', update);
  }, []);
  return compact;
}

export default function InvoicesTab({
  userIsAdmin,
  activeTab,
  t,
  renderInvoiceStatusTag,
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
  list,
  isMobile,
  openInvoiceApplyModal,
  buildTableEmpty,
}) {
  const {
    filters: invoiceFilters,
    filterByUsername,
    handleFilterChange: handleInvoiceFilterChange,
    applyFilters: applyInvoiceFilters,
    resetFilters: resetInvoiceFilters,
  } = list;
  const { Text } = Typography;
  const compactReview = useCompactReviewLayout();
  const invoiceColumns = useMemo(() => {
    const isReviewMode = userIsAdmin && activeTab === 'invoices';
    const reviewWidths = compactReview
      ? COMPACT_REVIEW_WIDTHS
      : WIDE_REVIEW_WIDTHS;

    const statusColumn = (width) => ({
      title: t('状态'),
      dataIndex: 'status',
      key: 'status',
      width,
      render: renderInvoiceStatusTag,
    });

    const userColumn = (width) => ({
      title: t('用户'),
      key: 'username',
      width,
      render: (_, record) => {
        if (!record?.username) {
          return <Text type='tertiary'>-</Text>;
        }
        return (
          <div className='flex items-start gap-2' style={wrapStyle}>
            <Avatar
              size='extra-small'
              color={stringToColor(record.username)}
              style={{ flex: 'none' }}
            >
              {record.username.slice(0, 1).toUpperCase()}
            </Avatar>
            <div className='flex flex-col leading-5' style={wrapStyle}>
              <Text type='tertiary' size='small'>
                ID: {record.user_id}
              </Text>
              <Text
                link
                size='small'
                style={{ ...wrapStyle, cursor: 'pointer' }}
                onClick={() => filterByUsername(record.username)}
              >
                {record.username}
              </Text>
              {record.display_name ? (
                <Text type='tertiary' style={wrapStyle}>
                  {record.display_name}
                </Text>
              ) : null}
            </div>
          </div>
        );
      },
    });

    const titleColumn = (width) => ({
      title: t('发票抬头'),
      key: 'title',
      renderSummary: (record) => <Text strong>{record.title || '-'}</Text>,
      width,
      render: (_, record) => {
        const invoiceContent = trimGoSpace(record?.invoice_content);
        return (
          <div className='flex flex-col gap-1' style={wrapStyle}>
            <Space wrap spacing={4}>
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
            </Space>
            {invoiceContent ? (
              <div>
                <Tag
                  className='invoice-content-tag'
                  size='small'
                  color='amber'
                  style={{
                    whiteSpace: 'normal',
                    height: 'auto',
                    maxWidth: '100%',
                    overflowWrap: 'anywhere',
                    lineHeight: 1.4,
                    paddingBlock: 2,
                  }}
                >
                  {invoiceContent}
                </Tag>
              </div>
            ) : null}
            <Text
              strong
              style={wrapStyle}
              copyable={{ content: buildInvoiceTitleCopyText(record) }}
            >
              {record?.title || '-'}
            </Text>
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
                style={wrapStyle}
                copyable={{ content: buildInvoiceTitleCopyText(record) }}
              >
                {record.tax_number}
              </Text>
            ) : null}
          </div>
        );
      },
    });

    const totalColumn = (width) => ({
      title: t('申请金额'),
      key: 'total',
      width,
      render: (_, record) => (
        <div className='flex flex-col gap-1' style={wrapStyle}>
          <Text type='danger'>{formatMoney(record?.total_money)}</Text>
          {Number(record?.total_quota || 0) > 0 ? (
            <Text type='tertiary' size='small'>
              {renderQuota(record.total_quota)}
            </Text>
          ) : null}
        </div>
      ),
    });

    const itemsColumn = (width) => ({
      title: t('订单'),
      key: 'items',
      width,
      render: (_, record) => (
        <div className='flex flex-col gap-1' style={wrapStyle}>
          <Text type='tertiary' size='small'>
            {(record?.items || []).length} {t('笔订单')}
          </Text>
          {(record?.items || []).slice(0, 2).map((item) => (
            <Text key={item.id} copyable style={wrapStyle}>
              {item.trade_no || `${item.order_type}-${item.order_id}`}
            </Text>
          ))}
        </div>
      ),
    });

    const contactColumn = (width) => ({
      title: t('接收方式'),
      key: 'contact',
      width,
      render: (_, record) => (
        <div className='flex flex-col gap-1' style={wrapStyle}>
          <Text copyable style={wrapStyle}>
            {record?.email || '-'}
          </Text>
          {record?.phone ? (
            <Text type='tertiary' size='small' style={wrapStyle}>
              {record.phone}
            </Text>
          ) : null}
        </div>
      ),
    });

    const renderInvoiceLinks = (record) => {
      const fileUrl = getInvoiceFileUrl(record);
      if (!fileUrl && !record?.invoice_url) return null;
      return (
        <Space wrap spacing={8}>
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
      );
    };

    const renderSendReceipt = (record) => {
      const status = record?.invoice_send_status;
      if (!status) return null;
      const message =
        record?.invoice_send_error ||
        (status === 'unknown' ? t('结果不明，请核实后再重发') : '');
      return (
        <>
          <Space wrap spacing={4}>
            {renderInvoiceSendStatusTag(status)}
            {record?.invoice_sent_to ? (
              <Text type='tertiary' size='small' copyable style={wrapStyle}>
                {record.invoice_sent_to}
              </Text>
            ) : null}
          </Space>
          {(status === 'failed' || status === 'unknown') && message ? (
            <Text
              type={status === 'failed' ? 'danger' : 'warning'}
              size='small'
              style={wrapStyle}
            >
              {message}
            </Text>
          ) : null}
        </>
      );
    };

    const otherInfoColumn = (width, showTime) => ({
      title: t('其他信息'),
      key: 'other_info',
      width,
      render: (_, record) => {
        const links = renderInvoiceLinks(record);
        const receipt = renderSendReceipt(record);
        const userRemark = String(record?.remark || '').trim();
        const adminRemark = String(record?.admin_remark || '').trim();
        const time = showTime && record?.created_at;
        if (!links && !receipt && !userRemark && !adminRemark && !time) {
          return <Text type='tertiary'>-</Text>;
        }
        return (
          <div className='flex flex-col gap-1' style={wrapStyle}>
            {links}
            {receipt}
            {time ? (
              <Text type='tertiary' size='small'>
                {t('提交时间')}：{timestamp2string(record.created_at)}
              </Text>
            ) : null}
            {userRemark ? (
              <Text type='tertiary' size='small' style={wrapStyle}>
                {t('用户备注')}：{userRemark}
              </Text>
            ) : null}
            {adminRemark ? (
              <Text type='tertiary' size='small' style={wrapStyle}>
                {t('管理员备注')}：{adminRemark}
              </Text>
            ) : null}
          </div>
        );
      },
    });

    const createdAtColumn = (width) => ({
      title: t('提交时间'),
      dataIndex: 'created_at',
      key: 'created_at',
      width,
      render: (value) => (value ? timestamp2string(value) : '-'),
    });

    const detailButton = (record) => (
      <Button
        size='small'
        theme='outline'
        onClick={() => openInvoiceDetail(record)}
      >
        {t('详情')}
      </Button>
    );

    const reviewActionColumn = (width) => ({
      title: t('操作'),
      key: 'action',
      width,
      render: (_, record) => {
        const sendActive = ACTIVE_SEND_STATUSES.includes(
          record?.invoice_send_status,
        );
        return (
          <div className='flex flex-col gap-2' style={wrapStyle}>
            <Space wrap spacing={6}>
              {record?.status === 'pending' &&
              typeof openInvoiceReviewModal === 'function' ? (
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
              {detailButton(record)}
              {record?.status === 'invoiced' &&
              record?.invoice_file_name &&
              typeof openResendInvoiceEmailModal === 'function' ? (
                <Button
                  size='small'
                  type='warning'
                  theme='outline'
                  disabled={sendActive}
                  onClick={() => openResendInvoiceEmailModal(record)}
                >
                  {t('重新发送')}
                </Button>
              ) : null}
            </Space>
            <Space wrap spacing={6}>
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
            </Space>
          </div>
        );
      },
    });

    if (isReviewMode) {
      const [statusWidth, userWidth, titleWidth, totalWidth, actionWidth] =
        reviewWidths;
      const actionColumn = reviewActionColumn(actionWidth);
      const leading = [
        statusColumn(statusWidth),
        userColumn(userWidth),
        titleColumn(titleWidth),
        totalColumn(totalWidth),
      ];
      const trailing = [
        otherInfoColumn(compactReview ? 220 : 240, !isMobile),
        contactColumn(compactReview ? 180 : 200),
        itemsColumn(compactReview ? 220 : 240),
      ];
      return isMobile
        ? [actionColumn, ...leading, ...trailing, createdAtColumn(150)]
        : [...leading, actionColumn, ...trailing];
    }

    return [
      statusColumn(100),
      titleColumn(240),
      totalColumn(140),
      itemsColumn(260),
      contactColumn(180),
      {
        title: t('发票信息'),
        key: 'invoice_info',
        width: 240,
        render: (_, record) => {
          const links = renderInvoiceLinks(record);
          const receipt = renderSendReceipt(record);
          if (!links && !receipt) return <Text type='tertiary'>-</Text>;
          return (
            <div className='flex flex-col gap-1' style={wrapStyle}>
              {links}
              {receipt}
            </div>
          );
        },
      },
      createdAtColumn(150),
      {
        title: t('备注'),
        key: 'remark',
        render: (_, record) => {
          const userRemark = String(record?.remark || '').trim();
          const adminRemark = String(record?.admin_remark || '').trim();
          if (!userRemark && !adminRemark) {
            return <Text type='tertiary'>-</Text>;
          }
          return (
            <div className='flex flex-col gap-1' style={wrapStyle}>
              {userRemark ? (
                <Text type='tertiary' size='small' style={wrapStyle}>
                  {t('用户备注')}：{userRemark}
                </Text>
              ) : null}
              {adminRemark ? (
                <Text type='tertiary' size='small' style={wrapStyle}>
                  {t('管理员备注')}：{adminRemark}
                </Text>
              ) : null}
            </div>
          );
        },
      },
      {
        title: t('操作'),
        key: 'action',
        width: 100,
        render: (_, record) => detailButton(record),
      },
    ];
  }, [
    userIsAdmin,
    isMobile,
    activeTab,
    compactReview,
    t,
    renderInvoiceStatusTag,
    renderInvoiceSendStatusTag,
    getInvoiceTypeLabel,
    buildInvoiceTitleCopyText,
    getInvoiceFileUrl,
    viewInvoicePdf,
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
        <Space wrap>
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
      <BillingRecords
        list={list}
        t={t}
        isMobile={isMobile}
        columns={invoiceColumns}
        summaryKeys={['title', 'total', 'created_at', 'status']}
        empty={buildTableEmpty(t, '暂无发票申请')}
        errorMessage={t('加载发票申请失败')}
      />
    </>
  );
}
