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
  Button,
  Card,
  Modal,
  Space,
  Table,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { renderQuota } from '../../../../helpers';
import { formatPaymentRecordMoney as formatMoney } from '../../../../helpers/paymentRecordView';

export default function InvoiceDetailModal({
  t,
  getInvoiceOrderTypeLabel,
  formatInvoiceBusinessId,
  formatInvoiceCode,
  getInvoicePaymentLabelForItem,
  formatInvoiceTime,
  formatInvoiceProductQuantity,
  displayValue,
  invoiceDetail,
  invoiceDetailLoading,
  buildTableEmpty,
  isMobile,
  renderInvoiceStatusTag,
  formatInvoiceUser,
  isManualInvoice,
  getInvoiceTypeLabel,
  buildInvoiceTitleCopyText,
  getInvoiceItemKey,
  formatInvoiceReviewer,
  getInvoiceFileUrl,
  viewInvoicePdf,
  renderInvoiceSendStatusTag,
  invoiceDetailVisible,
  closeInvoiceDetail,
  printInvoiceServiceConfirmation,
  printInvoiceDetail,
  formatInvoiceTradeReferences,
  isAdmin,
  onSyncPaymentRefs,
  syncPaymentRefsLoading,
}) {
  const { Text } = Typography;
  const invoiceDetailItemColumns = useMemo(
    () => [
      {
        title: t('交易类型'),
        dataIndex: 'order_type',
        key: 'order_type',
        width: 110,
        render: (value) => (
          <Tag shape='circle' size='small' color='blue'>
            {t(getInvoiceOrderTypeLabel(value))}
          </Tag>
        ),
      },
      {
        title: t('业务编号'),
        key: 'order_id',
        width: 100,
        render: (_, item) => formatInvoiceBusinessId(item),
      },
      {
        title: t('付款方 / 收款方'),
        key: 'transfer_parties',
        width: 200,
        render: (_, item) =>
          item?.payer_name || item?.payee_name ? (
            <div>
              <div>{item?.payer_name || '-'}</div>
              <Text type='tertiary' size='small'>
                → {item?.payee_name || '-'}
              </Text>
            </div>
          ) : (
            <Text type='tertiary'>-</Text>
          ),
      },
      {
        title: t('订单编码/交易号'),
        key: 'trade_no',
        width: 240,
        render: (_, item) => {
          const tradeRefs = formatInvoiceTradeReferences(item);
          if (tradeRefs.length > 0) {
            return (
              <div style={{ wordBreak: 'break-word', whiteSpace: 'normal' }}>
                {tradeRefs.map((ref, idx) => (
                  <div key={idx} style={{ marginBottom: idx < tradeRefs.length - 1 ? '6px' : 0 }}>
                    <Text type='tertiary' size='small'>{ref.label}：</Text>
                    <Text copyable style={{ display: 'block', marginTop: '2px' }}>
                      {ref.value}
                    </Text>
                  </div>
                ))}
              </div>
            );
          }
          return (
            <Text copyable ellipsis style={{ maxWidth: 190 }}>
              {formatInvoiceCode(item)}
            </Text>
          );
        },
      },
      {
        title: t('商品/套餐'),
        dataIndex: 'product_name',
        key: 'product_name',
        width: 160,
        render: (value) => value || <Text type='tertiary'>-</Text>,
      },
      {
        title: t('支付渠道'),
        dataIndex: 'payment_method',
        key: 'payment_method',
        width: 120,
        render: (_, item) => (
          <Tag shape='circle' color='grey'>
            {t(getInvoicePaymentLabelForItem(item))}
          </Tag>
        ),
      },
      {
        title: t('支付金额'),
        dataIndex: 'money',
        key: 'money',
        width: 120,
        render: (value) => <Text type='danger'>{formatMoney(value)}</Text>,
      },
      {
        title: t('额度'),
        dataIndex: 'amount',
        key: 'amount',
        width: 120,
        render: (value) =>
          Number(value || 0) > 0 ? (
            <Text>{renderQuota(value)}</Text>
          ) : (
            <Text type='tertiary'>-</Text>
          ),
      },
      {
        title: t('支付时间'),
        key: 'complete_time',
        width: 160,
        render: (_, item) =>
          formatInvoiceTime(item?.complete_time || item?.create_time),
      },
    ],
    [t],
  );

  const invoiceProductItemColumns = useMemo(
    () => [
      {
        title: t('产品名称'),
        dataIndex: 'product_name',
        key: 'product_name',
        width: 180,
      },
      {
        title: t('规格说明'),
        dataIndex: 'specification',
        key: 'specification',
        width: 180,
        render: (value) => value || <Text type='tertiary'>-</Text>,
      },
      {
        title: t('数量'),
        key: 'quantity',
        width: 110,
        render: (_, item) => formatInvoiceProductQuantity(item),
      },
      {
        title: t('单价'),
        dataIndex: 'unit_price',
        key: 'unit_price',
        width: 120,
        render: (value) => formatMoney(value),
      },
      {
        title: t('金额'),
        dataIndex: 'money',
        key: 'money',
        width: 120,
        render: (value) => <Text type='danger'>{formatMoney(value)}</Text>,
      },
      {
        title: t('额度'),
        dataIndex: 'quota',
        key: 'quota',
        width: 130,
        render: (value) => (Number(value || 0) > 0 ? renderQuota(value) : '-'),
      },
      {
        title: t('产品备注'),
        dataIndex: 'remark',
        key: 'remark',
        width: 180,
        render: (value) => value || <Text type='tertiary'>-</Text>,
      },
    ],
    [t],
  );

  const renderInvoiceDetailValue = (label, content, copyable = false) => {
    const empty = content === undefined || content === null || content === '';
    return (
      <div
        className='rounded-lg p-3'
        style={{
          background: 'var(--semi-color-fill-0)',
          border: '1px solid var(--semi-color-border)',
        }}
      >
        <Text type='tertiary' size='small'>
          {t(label)}
        </Text>
        <div className='mt-1 break-all'>
          {React.isValidElement(content) ? (
            content
          ) : (
            <Text copyable={copyable && !empty}>{displayValue(content)}</Text>
          )}
        </div>
      </div>
    );
  };

  const renderInvoiceDetailModalContent = () => {
    const detail = invoiceDetail;
    if (!detail && !invoiceDetailLoading) {
      return buildTableEmpty(t, '暂无发票详情');
    }

    const items = detail?.items || [];
    const productItems = detail?.product_items || [];
    const infoGridStyle = {
      gridTemplateColumns: isMobile ? '1fr' : 'repeat(3, minmax(0, 1fr))',
    };

    return (
      <div className='space-y-4'>
        <Card
          title={t('申请信息')}
          bordered={false}
          bodyStyle={{ padding: 12 }}
          style={{ border: '1px solid var(--semi-color-border)' }}
        >
          <div className='grid gap-3' style={infoGridStyle}>
            {renderInvoiceDetailValue(
              '申请编号',
              `#${detail?.id || '-'}`,
              true,
            )}
            {renderInvoiceDetailValue(
              '状态',
              renderInvoiceStatusTag(detail?.status),
            )}
            {renderInvoiceDetailValue(
              '申请时间',
              formatInvoiceTime(detail?.created_at),
            )}
            {renderInvoiceDetailValue(
              '申请用户',
              formatInvoiceUser(detail),
              true,
            )}
            {renderInvoiceDetailValue(
              '凭证来源',
              detail?.source_type === 'manual_transfer'
                ? t('转账')
                : t('平台订单'),
            )}
            {renderInvoiceDetailValue(
              '交易数量',
              `${items.length} ${t('笔交易')}`,
            )}
            {renderInvoiceDetailValue(
              '合计支付金额',
              <Text type='danger'>{formatMoney(detail?.total_money)}</Text>,
            )}
            {renderInvoiceDetailValue(
              '合计额度',
              Number(detail?.total_quota || 0) > 0
                ? renderQuota(detail.total_quota)
                : '-',
            )}
            {renderInvoiceDetailValue(
              '手续费',
              Number(detail?.service_fee_quota || 0) > 0 ? (
                <Text type='warning'>
                  {renderQuota(detail.service_fee_quota)}
                  {detail?.status === 'rejected' ? `（${t('已退还')}）` : ''}
                </Text>
              ) : (
                '-'
              ),
            )}
            {renderInvoiceDetailValue(
              '明细账单',
              detail?.need_detail_bill !== false
                ? t('需要随发票发送')
                : t('不需要'),
            )}
            {renderInvoiceDetailValue(
              '产品明细清单',
              detail?.need_service_confirmation
                ? t('需要随发票发送')
                : t('不需要'),
            )}
          </div>
          {isManualInvoice(detail) ? (
            <div
              className='mt-3 rounded-lg p-3'
              style={{
                background: 'var(--semi-color-warning-light-default)',
                border: '1px solid var(--semi-color-warning)',
              }}
            >
              <Text type='warning'>
                {t(
                  '该申请包含人工录入的银行转账资料，审核时必须核对流水号、付款方、金额和转账时间；该记录不会影响钱包余额。',
                )}
              </Text>
            </div>
          ) : null}
        </Card>

        <Card
          title={t('发票抬头与接收信息')}
          bordered={false}
          bodyStyle={{ padding: 12 }}
          style={{ border: '1px solid var(--semi-color-border)' }}
        >
          <div className='grid gap-3' style={infoGridStyle}>
            {renderInvoiceDetailValue(
              '发票类型',
              t(getInvoiceTypeLabel(detail?.invoice_type)),
            )}
            {renderInvoiceDetailValue(
              '抬头类型',
              t(detail?.title_type === 'company' ? '企业' : '个人'),
            )}
            {renderInvoiceDetailValue(
              detail?.invoice_type === 'special' ? '单位名称' : '抬头名称',
              <Text copyable={{ content: buildInvoiceTitleCopyText(detail) }}>
                {displayValue(detail?.title)}
              </Text>,
            )}
            {renderInvoiceDetailValue(
              '税号',
              <Text copyable={{ content: buildInvoiceTitleCopyText(detail) }}>
                {displayValue(detail?.tax_number)}
              </Text>,
            )}
            {renderInvoiceDetailValue(
              '注册地址',
              detail?.registered_address,
              true,
            )}
            {renderInvoiceDetailValue(
              '注册电话',
              detail?.registered_phone,
              true,
            )}
            {renderInvoiceDetailValue('开户银行', detail?.bank_name, true)}
            {renderInvoiceDetailValue('银行账号', detail?.bank_account, true)}
            {renderInvoiceDetailValue('接收邮箱', detail?.email, true)}
            {renderInvoiceDetailValue('手机号', detail?.phone, true)}
            {renderInvoiceDetailValue('用户备注', detail?.remark)}
          </div>
        </Card>

        <Card
          title={t('交易明细')}
          bordered={false}
          bodyStyle={{ padding: 0 }}
          style={{ border: '1px solid var(--semi-color-border)' }}
        >
          <Table
            columns={invoiceDetailItemColumns}
            dataSource={items}
            loading={invoiceDetailLoading}
            rowKey={(item) => String(item?.id || getInvoiceItemKey(item))}
            size='small'
            pagination={false}
            scroll={{ x: '100%' }}
            empty={buildTableEmpty(t, '暂无交易明细')}
          />
        </Card>

        <Card
          title={t('产品明细清单')}
          bordered={false}
          bodyStyle={{ padding: 0 }}
          style={{ border: '1px solid var(--semi-color-border)' }}
        >
          <Table
            columns={invoiceProductItemColumns}
            dataSource={productItems}
            loading={invoiceDetailLoading}
            rowKey={(item, index) => String(item?.id || `product-${index}`)}
            size='small'
            pagination={false}
            scroll={{ x: '100%' }}
            empty={buildTableEmpty(t, '暂无产品明细')}
          />
        </Card>

        <Card
          title={t('审核与开票信息')}
          bordered={false}
          bodyStyle={{ padding: 12 }}
          style={{ border: '1px solid var(--semi-color-border)' }}
        >
          <div className='grid gap-3' style={infoGridStyle}>
            {renderInvoiceDetailValue(
              '审核人',
              formatInvoiceReviewer(detail),
              true,
            )}
            {renderInvoiceDetailValue(
              '审核时间',
              formatInvoiceTime(detail?.reviewed_at),
            )}
            {renderInvoiceDetailValue('发票链接', detail?.invoice_url, true)}
            {renderInvoiceDetailValue(
              '发票 PDF',
              getInvoiceFileUrl(detail) ? (
                <Button
                  size='small'
                  theme='borderless'
                  style={{ padding: 0 }}
                  onClick={() => viewInvoicePdf(detail)}
                >
                  {detail?.invoice_file_name || t('查看 PDF')}
                </Button>
              ) : (
                '-'
              ),
            )}
            {renderInvoiceDetailValue(
              '邮件状态',
              detail?.invoice_send_status
                ? renderInvoiceSendStatusTag(detail.invoice_send_status)
                : '-',
            )}
            {renderInvoiceDetailValue(
              '发送邮箱',
              detail?.invoice_sent_to,
              true,
            )}
            {renderInvoiceDetailValue(
              '发送时间',
              formatInvoiceTime(detail?.invoice_sent_at),
            )}
            {renderInvoiceDetailValue('发送错误', detail?.invoice_send_error)}
            {renderInvoiceDetailValue(
              '管理员备注/驳回原因',
              detail?.admin_remark,
            )}
          </div>
        </Card>
      </div>
    );
  };

  return (
    <Modal
      className='topup-history-modal'
      title={t('发票申请详情')}
      visible={invoiceDetailVisible}
      onCancel={closeInvoiceDetail}
      footer={
        <Space>
          <Button onClick={closeInvoiceDetail}>{t('关闭')}</Button>
          {isAdmin && invoiceDetail && !isManualInvoice(invoiceDetail) &&
           (invoiceDetail?.status === 'pending' || invoiceDetail?.status === 'invoiced') ? (
            <Button
              loading={syncPaymentRefsLoading}
              onClick={() => onSyncPaymentRefs(invoiceDetail?.id)}
            >
              {t('同步支付单号')}
            </Button>
          ) : null}
          <Button
            loading={invoiceDetailLoading}
            disabled={!invoiceDetail}
            onClick={printInvoiceServiceConfirmation}
          >
            {t('产品明细清单')}
          </Button>
          <Button
            type='primary'
            loading={invoiceDetailLoading}
            disabled={!invoiceDetail}
            onClick={printInvoiceDetail}
          >
            {t('打印明细账单')}
          </Button>
        </Space>
      }
      size={isMobile ? 'full-width' : 'large'}
      style={isMobile ? undefined : { width: '1100px', maxWidth: '95vw' }}
    >
      {renderInvoiceDetailModalContent()}
    </Modal>
  );
}
