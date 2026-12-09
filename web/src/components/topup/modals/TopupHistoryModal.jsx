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

import React, { useEffect, useMemo, useState, useContext, useRef } from 'react';
import {
  Badge,
  Button,
  Empty,
  Modal,
  Space,
  Tabs,
  Tag,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IllustrationNoResult,
  IllustrationNoResultDark,
} from '@douyinfe/semi-illustrations';
import { API, renderQuota } from '../../../helpers';
import { isAdmin } from '../../../helpers/utils';
import { getQuotaPerUnit } from '../../../helpers/quota';
import {
  openInvoicePdf,
  renderInvoicePdf,
  prepareInvoiceAttachmentFiles,
} from '../../../helpers/invoicePdf';
import {
  resolveOrderType,
  formatPaymentRecordMoney as formatMoney,
} from '../../../helpers/paymentRecordView';
import { UserContext } from '../../../context/User';
import { useIsMobile } from '../../../hooks/common/useIsMobile';
import PaymentRiskCaseDetailModal from './PaymentRiskCaseDetailModal';
import { EPAY_CRYPTO_METHODS } from '../../../helpers/epayMethods';
import i18n from '../../../i18n/i18n';
import { createInvoiceTemplateTranslator } from '../../../helpers/invoiceTemplateLanguage';
import {
  STATUS_CONFIG,
  MIN_INVOICE_AMOUNT_CNY,
  RISK_STATUS_CONFIG,
  RISK_REASON_MAP,
  EMPTY_FILTERS,
  EMPTY_RISK_FILTERS,
  EMPTY_WITHDRAWAL_FILTERS,
  STATUS_OPTIONS,
  PAYMENT_OPTIONS,
  WITHDRAWAL_STATUS_CONFIG,
  INVOICE_STATUS_CONFIG,
  INVOICE_SEND_STATUS_CONFIG,
  INVOICE_MANUAL_PAYEE_NAME,
  EMPTY_INVOICE_FILTERS,
  pickInvoiceStatus,
  createDashboardDateRange,
  toTimestampSeconds,
  normalizeDashboardStats,
} from './history/historyConfig';
import PaymentRecordsTab from './history/PaymentRecordsTab';
import InvoicesTab from './history/InvoicesTab';
import ReconciliationDashboardTab from './history/ReconciliationDashboardTab';
import RiskCasesTab from './history/RiskCasesTab';
import WithdrawalsTab from './history/WithdrawalsTab';
import InvoiceDetailModal from './history/InvoiceDetailModal';
import InvoiceApplyModal from './history/InvoiceApplyModal';
import {
  InvoiceReviewModal,
  InvoiceResendModal,
} from './history/InvoiceAdminModals';
import { WithdrawalReviewModal } from './history/WithdrawalsTab';
import './history/topupHistory.css';
const invoiceText = createInvoiceTemplateTranslator((source) => i18n.t(source));

const { Text } = Typography;

const PAYMENT_METHOD_MAP = {
  stripe: 'Stripe',
  creem: 'Creem',
  alipay: '支付宝',
  wxpay: '微信',
  wallet: '钱包',
  bank_transfer: '银行转账',
  ...Object.fromEntries(
    EPAY_CRYPTO_METHODS.map(({ type, name }) => [type, name]),
  ),
};

const RECORD_TYPE_MAP = {
  topup: '在线充值',
  subscription: '订阅套餐',
  sellable_token_purchase: '钱包购买',
  manual_transfer: '转账',
};

let invoiceRowSequence = 0;

function createInvoiceRowKey(prefix) {
  invoiceRowSequence += 1;
  return `${prefix}-${Date.now()}-${invoiceRowSequence}`;
}

function createManualInvoiceTransaction() {
  return {
    key: createInvoiceRowKey('transfer'),
    tradeNo: '',
    payerName: '',
    payeeName: INVOICE_MANUAL_PAYEE_NAME,
    transferBankName: '',
    money: '',
    paidAt: new Date(),
    remark: '',
  };
}

function createEmptyInvoiceForm() {
  return {
    sourceType: 'system_order',
    invoiceType: 'normal',
    titleType: 'company',
    title: '',
    taxNumber: '',
    registeredAddress: '',
    registeredPhone: '',
    bankName: '',
    bankAccount: '',
    email: '',
    phone: '',
    remark: '',
    needDetailBill: true,
    needServiceConfirmation: false,
    manualTransactions: [createManualInvoiceTransaction()],
  };
}

function formatMoneyAmounts(amounts, fallbackMoney, fallbackCurrency = 'CNY') {
  if (amounts && typeof amounts === 'object') {
    const entries = Object.entries(amounts)
      .map(([currency, value]) => [currency, Number(value)])
      .filter(([, value]) => Number.isFinite(value) && Math.abs(value) > 1e-9)
      .sort(([left], [right]) => {
        const order = { CNY: 0, USD: 1, EUR: 2, GBP: 3 };
        return (order[left] ?? 99) - (order[right] ?? 99);
      });
    if (entries.length > 0) {
      return entries
        .map(([currency, value]) => formatMoney(value, currency))
        .join(' + ');
    }
    return '-';
  }
  return formatMoney(fallbackMoney, fallbackCurrency);
}

function formatAmountCents(cents) {
  return `¥${(Number(cents || 0) / 100).toFixed(2)}`;
}

function getInvoiceOrderKey(record) {
  if (!record?.id) {
    return '';
  }
  return `${resolveOrderType(record)}-${record.id}`;
}

function getInvoiceItemKey(item) {
  if (item?.id) {
    return String(item.id);
  }
  if (
    item?.source_type === 'manual_transfer' ||
    item?.order_type === 'manual_transfer'
  ) {
    return `manual_transfer-${item?.trade_no || item?.complete_time || '-'}`;
  }
  if (!item?.order_id) {
    return '';
  }
  return `${item.order_type}-${item.order_id}`;
}

function getInvoiceOrderTypeLabel(orderType) {
  return RECORD_TYPE_MAP[orderType]
    ? i18n.t(RECORD_TYPE_MAP[orderType])
    : orderType || '-';
}

function getInvoiceTypeLabel(invoiceType) {
  return invoiceType === 'special' ? invoiceText`专票` : invoiceText`普票`;
}

function buildInvoiceTitleCopyText(record) {
  return [
    invoiceText`发票类型：${getInvoiceTypeLabel(record?.invoice_type)}`,
    invoiceText`单位名称：${record?.title || '-'}`,
    invoiceText`税号：${record?.tax_number || '-'}`,
    invoiceText`申请金额：${formatMoney(record?.total_money)}`,
  ].join('\n');
}

function getInvoicePaymentLabel(paymentMethod) {
  return PAYMENT_METHOD_MAP[paymentMethod]
    ? i18n.t(PAYMENT_METHOD_MAP[paymentMethod])
    : paymentMethod || '-';
}

function normalizeInvoiceText(value) {
  return String(value || '').trim();
}

function normalizeInvoicePaymentMethod(value) {
  return normalizeInvoiceText(value).toLowerCase();
}

function getInvoicePaymentLabelForItem(item) {
  const paymentMethod = normalizeInvoicePaymentMethod(item?.payment_method);
  const label = getInvoicePaymentLabel(paymentMethod);
  const transferBankName = normalizeInvoiceText(item?.transfer_bank_name);
  if (paymentMethod === 'bank_transfer' && transferBankName) {
    return `${label}（${transferBankName}）`;
  }
  const actualMethod = normalizeInvoicePaymentMethod(
    item?.actual_payment_method,
  );
  if (paymentMethod === 'stripe' && actualMethod && actualMethod !== 'stripe') {
    // 每个组合都是完整的翻译键，由目标语言决定括号与语序。
    if (actualMethod === 'wechat_pay' || actualMethod === 'wxpay') {
      return i18n.t('微信支付（Stripe）');
    }
    if (actualMethod === 'alipay') {
      return i18n.t('支付宝（Stripe）');
    }
    if (actualMethod === 'card') {
      return i18n.t('银行卡（Stripe）');
    }
    return i18n.t('{{method}}（Stripe）', {
      method: PAYMENT_METHOD_MAP[actualMethod]
        ? i18n.t(PAYMENT_METHOD_MAP[actualMethod])
        : actualMethod,
    });
  }
  return label;
}

function escapeHtml(value) {
  return String(value ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function displayValue(value) {
  return value === undefined || value === null || value === '' ? '-' : value;
}

function formatInvoiceTime(value) {
  return value
    ? new Intl.DateTimeFormat(i18n.resolvedLanguage || i18n.language, {
        timeZone: 'Asia/Shanghai',
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        hourCycle: 'h23',
      }).format(new Date(value * 1000))
    : '-';
}

function formatInvoiceCode(item) {
  if (item?.trade_no) {
    return item.trade_no;
  }
  if (
    item?.source_type === 'manual_transfer' ||
    item?.order_type === 'manual_transfer' ||
    !item?.order_id
  ) {
    return '-';
  }
  return `${item?.order_type || '-'}-${item.order_id}`;
}

function formatInvoiceBusinessId(item) {
  if (
    item?.source_type === 'manual_transfer' ||
    item?.order_type === 'manual_transfer' ||
    !item?.order_id
  ) {
    return '-';
  }
  return item.order_id;
}

function isManualInvoice(invoice) {
  if (invoice?.source_type === 'manual_transfer') {
    return true;
  }
  return (invoice?.items || []).some(
    (item) =>
      item?.source_type === 'manual_transfer' ||
      item?.order_type === 'manual_transfer',
  );
}

function toUnixTimestamp(value) {
  if (!value) return 0;
  const timestamp = value instanceof Date ? value.getTime() : Date.parse(value);
  if (!Number.isFinite(timestamp)) return 0;
  return Math.floor(timestamp / 1000);
}

function hasAtMostTwoMoneyDecimals(value) {
  const amount = Number(value);
  if (!Number.isFinite(amount)) return false;
  return Math.abs(amount * 100 - Math.round(amount * 100)) < 1e-7;
}

function formatInvoiceUser(invoice) {
  if (invoice?.username) {
    const displayName =
      invoice.display_name && invoice.display_name !== invoice.username
        ? ` / ${invoice.display_name}`
        : '';
    return invoiceText`${invoice.username}${displayName}（用户 ID：${invoice.user_id || '-'}）`;
  }
  return invoice?.user_id ? invoiceText`用户 ID：${invoice.user_id}` : '-';
}

function formatInvoiceReviewer(invoice) {
  if (invoice?.reviewer_username) {
    const displayName =
      invoice.reviewer_display_name &&
      invoice.reviewer_display_name !== invoice.reviewer_username
        ? ` / ${invoice.reviewer_display_name}`
        : '';
    return `${invoice.reviewer_username}${displayName}（ID: ${invoice.reviewer_user_id || '-'}）`;
  }
  return invoice?.reviewer_user_id ? `ID: ${invoice.reviewer_user_id}` : '-';
}

function formatInvoicePrintDate(timestamp) {
  const date = timestamp ? new Date(timestamp * 1000) : new Date();
  if (Number.isNaN(date.getTime())) {
    return '-';
  }
  return new Intl.DateTimeFormat(i18n.resolvedLanguage || i18n.language, {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: 'long',
    day: 'numeric',
  }).format(date);
}

function formatInvoiceDateCompact(timestamp) {
  const date = timestamp ? new Date(timestamp * 1000) : new Date();
  if (Number.isNaN(date.getTime())) {
    return '00000000';
  }
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat('en-CA', {
      timeZone: 'Asia/Shanghai',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    })
      .formatToParts(date)
      .map(({ type, value }) => [type, value]),
  );
  return `${parts.year}${parts.month}${parts.day}`;
}

function formatInvoicePrintMoney(value) {
  const amount = Number(value || 0);
  if (!Number.isFinite(amount)) {
    return '-';
  }
  return `¥${amount.toLocaleString(i18n.resolvedLanguage || i18n.language, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
}

function formatInvoiceServiceAmount(invoice) {
  const totalMoney = Number(invoice?.total_money || 0);
  if (Number.isFinite(totalMoney) && totalMoney > 0) {
    return invoiceText`人民币 ${formatInvoicePrintMoney(totalMoney)}`;
  }
  return invoiceText`以账户实际订单金额及发票开具金额为准`;
}

function formatInvoiceServiceQuota(invoice) {
  const totalQuota = Number(invoice?.total_quota || 0);
  if (Number.isFinite(totalQuota) && totalQuota > 0) {
    return invoiceText`${totalQuota.toLocaleString('zh-CN')} 额度单位`;
  }
  return invoiceText`以账户实际可用额度及调用扣减记录为准`;
}

function formatInvoiceProductQuantity(item) {
  const quantity = Number(item?.quantity || 0);
  if (!Number.isFinite(quantity) || quantity <= 0) {
    return '-';
  }
  const text = Number.isInteger(quantity)
    ? String(quantity)
    : quantity.toFixed(6).replace(/0+$/, '').replace(/\.$/, '');
  return `${text}${item?.unit ? ` ${item.unit}` : ''}`;
}

function formatInvoiceProductServicePeriod(item) {
  const start = Number(item?.service_start_at || 0);
  const end = Number(item?.service_end_at || 0);
  if (!start || !end) {
    return '-';
  }
  return invoiceText`${formatInvoicePrintDate(start)} 至 ${formatInvoicePrintDate(end)}`;
}

function formatInvoicePaymentAmount(item) {
  if (Number(item?.money || 0) > 0) {
    return formatInvoicePrintMoney(item.money);
  }
  return formatInvoicePrintMoney(0);
}

function getInvoiceLabelSeparator() {
  const language = String(
    i18n.resolvedLanguage || i18n.language || '',
  ).toLowerCase();
  return /^(zh|ja)/.test(language) ? '：' : ': ';
}

// 返回第三方支付单号的展示行；未同步任何第三方单号时返回空数组，由调用方回退到订单编码。
function formatInvoiceTradeReferences(item) {
  const channelTradeNo = normalizeInvoiceText(item?.channel_trade_no);
  const providerTradeNo = normalizeInvoiceText(item?.provider_trade_no);
  const tradeNo = normalizeInvoiceText(item?.trade_no);
  if (!channelTradeNo && !providerTradeNo) {
    return [];
  }

  const paymentMethod = normalizeInvoicePaymentMethod(item?.payment_method);
  const actualPaymentMethod = normalizeInvoicePaymentMethod(
    item?.actual_payment_method,
  );
  const separator = getInvoiceLabelSeparator();
  const refs = [];
  const seen = new Set();
  const pushRef = (label, value) => {
    if (!value || seen.has(value)) return;
    seen.add(value);
    refs.push({ label, caption: `${label}${separator}`, value });
  };

  // 1. 支付机构官方交易号（微信 / 支付宝 / 其他收单机构）
  if (
    actualPaymentMethod === 'wechat_pay' ||
    actualPaymentMethod === 'wxpay' ||
    paymentMethod === 'wxpay'
  ) {
    pushRef(i18n.t('微信支付交易单号'), channelTradeNo);
  } else if (actualPaymentMethod === 'alipay' || paymentMethod === 'alipay') {
    pushRef(i18n.t('支付宝交易号'), channelTradeNo);
  } else {
    pushRef(i18n.t('第三方交易单号'), channelTradeNo);
  }

  // 2. 网关 / 商户侧单号
  pushRef(
    paymentMethod === 'stripe' ? i18n.t('Stripe 单号') : i18n.t('商户单号'),
    providerTradeNo,
  );

  // 3. 平台订单号
  pushRef(i18n.t('平台订单号'), tradeNo);

  return refs;
}

function buildInvoicePrintSummary(invoice) {
  const items = invoice?.items || [];
  const summary = {
    count: items.length,
    money: Number(invoice?.total_money || 0),
    quota: Number(invoice?.total_quota || 0),
    startTime: 0,
    endTime: 0,
    byType: {},
  };

  items.forEach((item) => {
    const type = item?.order_type || 'unknown';
    const bucket = summary.byType[type] || { count: 0, money: 0, quota: 0 };
    bucket.count += 1;
    bucket.money += Number(item?.money || 0);
    bucket.quota += Number(item?.amount || 0);
    summary.byType[type] = bucket;

    const time = Number(item?.complete_time || item?.create_time || 0);
    if (time > 0) {
      summary.startTime = summary.startTime
        ? Math.min(summary.startTime, time)
        : time;
      summary.endTime = Math.max(summary.endTime, time);
    }
  });

  return summary;
}

function formatInvoiceTypeSummary(summary) {
  return Object.entries(summary.byType)
    .filter(([, stats]) => stats.count > 0)
    .map(([type, stats]) => {
      const parts = [
        invoiceText`${getInvoiceOrderTypeLabel(type)} ${stats.count} 笔`,
      ];
      if (Number(stats.money || 0) > 0) {
        parts.push(
          invoiceText`金额合计 ${formatInvoicePrintMoney(stats.money)}`,
        );
      }
      return parts.join('，');
    })
    .join('；');
}

function buildInvoicePrintHtml(invoice, stampUrl = '', options = {}) {
  const items = invoice?.items || [];
  const summary = buildInvoicePrintSummary(invoice);
  const cell = (value) => escapeHtml(displayValue(value));
  const manual = isManualInvoice(invoice);
  const official = Boolean(options.official ?? invoice?.status === 'invoiced');
  const documentTitle = official
    ? invoiceText`曜算平台交易明细证明`
    : invoiceText`曜算平台交易明细账单（待审核）`;
  const intro = manual
    ? official
      ? invoiceText`兹证明：用户 ${cell(formatInvoiceUser(invoice))} 提交的转账资料已经平台审核，相关交易明细如下：`
      : invoiceText`用户 ${cell(formatInvoiceUser(invoice))} 提交了转账资料，以下内容仅为待审核申请信息预览：`
    : invoiceText`用户 ${cell(formatInvoiceUser(invoice))} 于曜算平台存在相关交易记录，申请范围内的交易明细如下：`;
  const sourceNotes = manual
    ? official
      ? invoiceText`<p>本文件所列人工转账信息依据申请人提交的银行转账资料及平台审核记录生成。</p>
      <p>人工转账记录不属于平台支付渠道自动回传订单，不会据此自动增加或扣减用户钱包余额。</p>`
      : invoiceText`<p>本文件中的银行转账信息由申请人自行填报，当前尚未完成平台核验，不构成到账、开票或服务交付证明。</p>
      <p>人工转账记录不会据此自动增加或扣减用户钱包余额。</p>`
    : invoiceText`<p>本文件所列订单明细依据用户申请时选择的订单及平台系统快照生成。</p>
      <p>若通过第三方收单渠道付款，上表已同步列示对应支付机构的交易单号及平台订单号，便于与支付账单核对。</p>`;
  const totalParts = [
    invoiceText`支付金额合计人民币 ${formatInvoicePrintMoney(summary.money)}`,
  ];
  const typeSummary = formatInvoiceTypeSummary(summary);
  const timeRange = summary.startTime
    ? invoiceText`${formatInvoiceTime(summary.startTime)} 至 ${formatInvoiceTime(summary.endTime)}`
    : '-';
  const orderRows =
    items.length > 0
      ? items
          .map((item, index) => {
            const payer = displayValue(item?.payer_name);
            const payee = displayValue(item?.payee_name);
            const parties =
              payer !== '-' && payee !== '-'
                ? `${payer} → ${payee}`
                : payer !== '-'
                  ? payer
                  : payee;
            const tradeRefs = formatInvoiceTradeReferences(item);
            const tradeRefDisplay =
              tradeRefs.length > 0
                ? tradeRefs
                    .map(
                      (ref) =>
                        `<div class="trade-ref">${cell(ref.caption)}<span class="trade-ref-value">${cell(ref.value)}</span></div>`,
                    )
                    .join('')
                : cell(formatInvoiceCode(item));
            return `
              <tr>
                <td class="center">${index + 1}</td>
                <td class="center">${cell(getInvoiceOrderTypeLabel(item?.order_type))}</td>
                <td class="center">${cell(formatInvoiceBusinessId(item))}</td>
                <td class="trade-ref-cell">${tradeRefDisplay}</td>
                <td class="center">${cell(parties)}</td>
                <td class="center">${cell(item?.product_name)}</td>
                <td class="center payment-col">${cell(getInvoicePaymentLabelForItem(item))}</td>
                <td class="money">${cell(formatInvoicePaymentAmount(item))}</td>
                <td class="center time-cell">${cell(formatInvoiceTime(item?.complete_time || item?.create_time))}</td>
              </tr>
            `;
          })
          .join('')
      : invoiceText`<tr><td colspan="9" class="empty">暂无交易明细</td></tr>`;
  const watermark = official
    ? ''
    : invoiceText`<div class="draft-watermark">待审核 · 非正式文件</div>`;
  const signSection = official
    ? invoiceText`<section class="sign">
      <div class="sign-box">
        <p>上海曜算智能科技有限公司</p>
        <p>盖章：<span class="stamp-hint">见右下角公章</span></p>
        <p>出具日期：${cell(formatInvoicePrintDate(invoice?.reviewed_at || Math.floor(Date.now() / 1000)))}</p>
        ${stampUrl ? invoiceText`<img class="sign-seal-image" src="${cell(stampUrl)}" alt="公司公章" />` : ''}
      </div>
    </section>`
    : invoiceText`<section class="pending-note">当前状态：待审核。审核通过前不得作为正式交易证明使用。</section>`;
  return invoiceText`<!doctype html>
<html>
<head>
  <meta charset="utf-8" />
  <title>${cell(documentTitle)} #${cell(invoice?.id)}</title>
  <style>
    @page { size: A4 landscape; margin: 10mm 11mm; }
    * { box-sizing: border-box; print-color-adjust: exact; -webkit-print-color-adjust: exact; }
    body { margin: 0; color: #243244; background: #fff; font: 12.5px/1.42 "Noto Serif CJK SC", "Songti SC", "SimSun", serif; }
    .certificate { position: relative; padding: 2mm 4mm 4mm 2mm; overflow: hidden; }
    h1 { margin: 0; text-align: center; font: 700 22px/1.2 "Noto Sans CJK SC", "PingFang SC", "Microsoft YaHei", sans-serif; letter-spacing: 1px; color: #23364a; }
    .title-line { height: 2px; margin: 8px 0 6px; background: #2d5f86; }
    .intro { margin: 0 0 8px; text-indent: 2em; font-size: 12.5px; line-height: 1.42; }
    h2 { margin: 6px 0 5px; font: 700 14.5px/1.2 "Noto Sans CJK SC", "PingFang SC", "Microsoft YaHei", sans-serif; color: #1f3447; }
    table { width: 100%; border-collapse: collapse; table-layout: fixed; margin-left: 0; }
    th { background: #22364b; color: #fff; font-weight: 700; word-break: normal; overflow-wrap: break-word; line-height: 1.3; }
    th, td { border: 1px solid #cfd8e3; padding: 5px 6px; vertical-align: middle; word-break: break-all; font-size: 12.5px; line-height: 1.42; }
    thead { display: table-header-group; }
    tr { break-inside: avoid; page-break-inside: avoid; }
    tbody tr:nth-child(even) { background: #f7f9fb; }
    .center { text-align: center; }
    .money { text-align: right; white-space: nowrap; }
    .time-cell { word-break: keep-all; overflow-wrap: normal; }
    .payment-col { word-break: normal; overflow-wrap: break-word; }
    .trade-ref-cell { font-size: 11.5px; line-height: 1.38; }
    .trade-ref { word-break: normal; overflow-wrap: anywhere; }
    .summary { margin: 6px 0; padding: 6px 10px; border: 1px solid #b9c7d7; background: #f7f9fc; font-size: 12.5px; line-height: 1.42; }
    .summary div { margin: 0; }
    .notes { margin: 6px 0 0; }
    .notes h2 { margin-bottom: 3px; }
    .notes p { margin: 2px 0; text-indent: 2em; font-size: 12.5px; line-height: 1.42; }
    .sign { display: flex; justify-content: flex-end; margin: 12px 0 0; font-size: 12.5px; break-inside: avoid; page-break-inside: avoid; }
    .sign-box { position: relative; min-width: 240px; min-height: 108px; padding-right: 4px; break-inside: avoid; }
    .sign-box p { margin: 4px 0; line-height: 1.42; }
    .stamp-hint { color: #526579; font-size: 12px; }
    .sign-seal-image { position: absolute; width: 104px; height: 104px; right: 0; bottom: 0; object-fit: contain; opacity: 0.94; }
    .pending-note { margin: 12px 0 0; padding: 8px 10px; border: 1px solid #f59e0b; color: #9a5b00; background: #fff8e6; text-align: center; font-weight: 700; font-size: 12.5px; }
    .draft-watermark { position: fixed; z-index: 10; left: 50%; top: 48%; transform: translate(-50%, -50%) rotate(-24deg); color: rgba(185, 28, 28, 0.16); font: 800 54px/1 "PingFang SC", sans-serif; letter-spacing: 5px; white-space: nowrap; pointer-events: none; }
    .empty { padding: 15px; text-align: center; color: #697586; }
    @media screen { body { padding: 18px; background: #eef2f7; } .certificate { max-width: 1120px; margin: 0 auto; padding: 28px 76px 72px 32px; background: #fff; box-shadow: 0 10px 34px rgba(15, 23, 42, 0.12); } }
  </style>
</head>
<body>
  <main class="certificate">
    ${watermark}
    <h1>${cell(documentTitle)}</h1>
    <div class="title-line"></div>
    <p class="intro">${intro}</p>

    <h2>交易明细表</h2>
    <table>
      <thead>
        <tr>
          <th style="width: 4.5%;">序号</th>
          <th style="width: 7%;">交易类型</th>
          <th style="width: 7%;">业务编号</th>
          <th style="width: 35%;">订单编码/交易号</th>
          <th style="width: 10%;">付款方/收款方</th>
          <th style="width: 7.5%;">商品/套餐</th>
          <th style="width: 9%;">支付渠道</th>
          <th style="width: 8%;">支付金额</th>
          <th style="width: 12%;">支付时间</th>
        </tr>
      </thead>
      <tbody>${orderRows}</tbody>
    </table>

    <section class="summary">
      <div>合计：共 ${summary.count} 笔交易，${cell(totalParts.join('，'))}。</div>
      <div>其中：${cell(typeSummary || '-')}。</div>
      <div>交易时间范围：${cell(timeRange)}。</div>
    </section>

    <section class="notes">
      <h2>说明</h2>
      ${sourceNotes}
      <p>${official ? invoiceText`本证明` : invoiceText`本预览`}不得擅自修改、涂改、拆分或用于与申请目的不一致的其他用途。</p>
      <p>本文件中所列时间均为北京时间（UTC+08:00）。</p>
      ${official ? invoiceText`<p>本证明经上海曜算智能科技有限公司加盖公章后生效。</p>` : ''}
    </section>

    ${signSection}
  </main>
</body>
</html>`;
}

function buildInvoiceServiceConfirmationHtml(
  invoice,
  stampUrl = '',
  options = {},
) {
  const cell = (value) => escapeHtml(displayValue(value));
  const official = Boolean(options.official ?? invoice?.status === 'invoiced');
  const documentNo = `YS-AIAPI-${formatInvoiceDateCompact(invoice?.created_at)}-${String(
    invoice?.id || 0,
  ).padStart(4, '0')}`;
  const issueDate = formatInvoicePrintDate(
    official
      ? invoice?.reviewed_at || Math.floor(Date.now() / 1000)
      : invoice?.created_at || Math.floor(Date.now() / 1000),
  );
  const clientName = invoice?.title || formatInvoiceUser(invoice);
  const productItems =
    Array.isArray(invoice?.product_items) && invoice.product_items.length > 0
      ? invoice.product_items
      : [
          {
            product_name: invoiceText`AI API 调用额度`,
            specification: invoiceText`以对应交易及账户实际记录为准`,
            unit: invoiceText`项`,
            quantity: 1,
            unit_price: Number(invoice?.total_money || 0),
            money: Number(invoice?.total_money || 0),
            quota: Number(invoice?.total_quota || 0),
            remark: '',
          },
        ];
  const productRows = productItems
    .map((item, index) => {
      const details = [
        Number(item?.quota || 0) > 0
          ? invoiceText`额度：${formatInvoiceServiceQuota({ total_quota: item.quota })}`
          : '',
        formatInvoiceProductServicePeriod(item) !== '-'
          ? invoiceText`服务周期：${formatInvoiceProductServicePeriod(item)}`
          : '',
        item?.remark ? invoiceText`备注：${item.remark}` : '',
      ].filter(Boolean);
      return `<tr>
        <td class="center">${index + 1}</td>
        <td>${cell(item?.product_name)}</td>
        <td>${cell(item?.specification)}</td>
        <td class="center">${cell(formatInvoiceProductQuantity(item))}</td>
        <td class="money">${cell(formatInvoicePrintMoney(item?.unit_price))}</td>
        <td class="money">${cell(formatInvoicePrintMoney(item?.money))}</td>
        <td>${cell(details.join('；'))}</td>
      </tr>`;
    })
    .join('');
  const documentTitle = official
    ? invoiceText`AI API 技术服务产品明细清单`
    : invoiceText`AI API 技术服务产品明细清单（待审核）`;
  const watermark = official
    ? ''
    : invoiceText`<div class="draft-watermark">待审核 · 非正式文件</div>`;
  const signSection = official
    ? invoiceText`<section class="sign">
      <div class="sign-box">
        <p class="provider-name">上海曜算智能科技有限公司</p>
        <p>盖章：<span class="stamp-hint">见右下角公章</span></p>
        <p>出具日期：${cell(issueDate)}</p>
        ${stampUrl ? invoiceText`<img class="provider-seal" src="${cell(stampUrl)}" alt="公司公章" />` : ''}
      </div>
    </section>`
    : invoiceText`<section class="pending-note">当前状态：待审核。产品内容及金额须经管理员核验后方可作为正式文件使用。</section>`;
  return invoiceText`<!doctype html>
<html>
<head>
  <meta charset="utf-8" />
  <title>${cell(documentTitle)} #${cell(invoice?.id)}</title>
  <style>
    @page { size: A4 portrait; margin: 11mm 12mm; }
    * { box-sizing: border-box; print-color-adjust: exact; -webkit-print-color-adjust: exact; }
    body { margin: 0; color: #243244; background: #fff; font: 12px/1.38 "Noto Serif CJK SC", "Songti SC", "SimSun", serif; }
    .certificate { position: relative; min-height: 273mm; max-width: 186mm; margin: 0 auto; padding: 0 0 4mm; overflow: hidden; }
    .topline { display: flex; justify-content: space-between; align-items: center; border-bottom: 2px solid #2d5f86; padding-bottom: 4px; color: #2d5f86; font: 600 11px/1.2 "PingFang SC", sans-serif; }
    h1 { margin: 8px 0 5px; text-align: center; color: #23364a; font: 700 22px/1.2 "Noto Sans CJK SC", "PingFang SC", "Microsoft YaHei", sans-serif; letter-spacing: 0.8px; }
    .lead { margin: 0 4px 7px; text-align: center; color: #526579; font-size: 11px; }
    h2 { margin: 7px 0 4px; color: #1f3447; font: 700 14px/1.2 "Noto Sans CJK SC", "PingFang SC", "Microsoft YaHei", sans-serif; page-break-after: avoid; }
    table { width: 100%; border-collapse: collapse; table-layout: fixed; }
    thead { display: table-header-group; }
    tr { break-inside: avoid; page-break-inside: avoid; }
    .meta-table th { width: 19mm; background: #eef3f8; color: #23364a; }
    .meta-table td { background: #fff; }
    th { background: #22364b; color: #fff; font-weight: 700; text-align: center; }
    th, td { border: 1px solid #c8d4e2; padding: 6px 7px; vertical-align: middle; word-break: break-word; line-height: 1.34; }
    th { line-height: 1.2; }
    .center { text-align: center; }
    .money { text-align: right; white-space: nowrap; }
    .notes { margin: 0; padding: 8px 10px; border: 1px solid #c8d4e2; background: #fafcff; page-break-inside: avoid; }
    .notes p { margin: 4px 0; text-indent: 2em; }
    .sign { display: flex; justify-content: flex-end; margin-top: 40px; page-break-inside: avoid; }
    .sign-box { position: relative; min-width: 62mm; }
    .sign-box p { margin: 7px 0; }
    .provider-name { font-weight: 700; }
    .stamp-hint { color: #526579; }
    .provider-seal { position: absolute; z-index: 2; right: 2mm; bottom: -4mm; width: 32mm; height: 32mm; object-fit: contain; opacity: 0.9; transform: rotate(-6deg); pointer-events: none; }
    .pending-note { margin-top: 20px; padding: 10px 12px; border: 1px solid #f59e0b; color: #9a5b00; background: #fff8e6; text-align: center; font-weight: 700; }
    .draft-watermark { position: fixed; z-index: 10; left: 50%; top: 48%; transform: translate(-50%, -50%) rotate(-24deg); color: rgba(185, 28, 28, 0.15); font: 800 42px/1 "PingFang SC", sans-serif; letter-spacing: 4px; white-space: nowrap; pointer-events: none; }
    @media screen { body { padding: 18px; background: #eef2f7; } .certificate { padding: 12mm; background: #fff; box-shadow: 0 10px 34px rgba(15, 23, 42, 0.12); } }
  </style>
</head>
<body>
  <main class="certificate" data-page-orientation="portrait">
    ${watermark}
    <div class="topline">
      <span>上海曜算智能科技有限公司</span>
      <span>文件编号：${cell(documentNo)}</span>
    </div>
    <h1>${cell(documentTitle)}</h1>
    <p class="lead">${official ? invoiceText`本文件依据对应交易及产品快照生成，盖章后作为服务交付与费用确认依据。` : invoiceText`本文件依据用户提交内容自动生成，当前仅供核对，尚未完成平台审核。`}</p>
    <table class="meta-table">
      <tbody>
        <tr><th>文件编号</th><td>${cell(documentNo)}</td><th>${official ? invoiceText`签发日期` : invoiceText`申请日期`}</th><td>${cell(issueDate)}</td></tr>
        <tr><th>服务提供方</th><td>上海曜算智能科技有限公司</td><th>客户名称</th><td>${cell(clientName)}</td></tr>
        <tr><th>凭证来源</th><td>${cell(isManualInvoice(invoice) ? invoiceText`申请人填报的转账资料` : invoiceText`平台订单快照`)}</td><th>申请金额</th><td>${cell(formatInvoicePrintMoney(invoice?.total_money))}</td></tr>
      </tbody>
    </table>

    <h2>一、产品及费用明细</h2>
    <table>
      <thead><tr><th style="width: 10mm;">序号</th><th style="width: 30mm;">产品名称</th><th style="width: 34mm;">规格说明</th><th style="width: 22mm;">数量</th><th style="width: 26mm;">单价</th><th style="width: 26mm;">金额</th><th>额度 / 服务周期 / 备注</th></tr></thead>
      <tbody>${productRows}</tbody>
    </table>

    <h2>二、交付与核验说明</h2>
    <section class="notes">
      <p>产品名称、规格、数量、单价、金额及额度均以本清单快照为准；如与发票或双方书面约定不一致，应在审核前修正。</p>
      <p>转账资料由申请人填报，不会自动生成充值订单或改变钱包余额，须由管理员核对到账信息后处理。</p>
      <p>API 服务的实际可用范围、计量方式及使用限制仍以平台规则和双方书面约定为准。</p>
    </section>

    ${signSection}
  </main>
</body>
</html>`;
}

function buildTableEmpty(t, description) {
  return (
    <Empty
      image={<IllustrationNoResult style={{ width: 150, height: 150 }} />}
      darkModeImage={
        <IllustrationNoResultDark style={{ width: 150, height: 150 }} />
      }
      description={t(description)}
      style={{ padding: 30 }}
    />
  );
}

const TopupHistoryModal = ({
  visible,
  onCancel,
  t,
  initialTab = 'records',
}) => {
  const [userState] = useContext(UserContext);
  const [loading, setLoading] = useState(false);
  const [topups, setTopups] = useState([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [filters, setFilters] = useState(EMPTY_FILTERS);
  const [appliedFilters, setAppliedFilters] = useState(EMPTY_FILTERS);
  const [showFilters, setShowFilters] = useState(false);
  const [activeTab, setActiveTab] = useState('records');

  const [dashboardLoading, setDashboardLoading] = useState(false);
  const [dashboardStats, setDashboardStats] = useState(null);
  const [dashboardRankings, setDashboardRankings] = useState([]);
  const [dashboardPreset, setDashboardPreset] = useState('today');
  const [dashboardDateRange, setDashboardDateRange] = useState(() =>
    createDashboardDateRange('today'),
  );
  const [dashboardRankLimit, setDashboardRankLimit] = useState(10);

  const [riskLoading, setRiskLoading] = useState(false);
  const [riskCases, setRiskCases] = useState([]);
  const [riskTotal, setRiskTotal] = useState(0);
  const [riskPage, setRiskPage] = useState(1);
  const [riskPageSize, setRiskPageSize] = useState(10);
  const [riskFilters, setRiskFilters] = useState(EMPTY_RISK_FILTERS);
  const [riskAppliedFilters, setRiskAppliedFilters] =
    useState(EMPTY_RISK_FILTERS);
  const [riskDetailVisible, setRiskDetailVisible] = useState(false);
  const [selectedRiskCaseId, setSelectedRiskCaseId] = useState(0);
  const [selectedRiskCaseSeed, setSelectedRiskCaseSeed] = useState(null);

  const [withdrawalLoading, setWithdrawalLoading] = useState(false);
  const [withdrawals, setWithdrawals] = useState([]);
  const [withdrawalTotal, setWithdrawalTotal] = useState(0);
  const [withdrawalPage, setWithdrawalPage] = useState(1);
  const [withdrawalPageSize, setWithdrawalPageSize] = useState(10);
  const [withdrawalFilters, setWithdrawalFilters] = useState(
    EMPTY_WITHDRAWAL_FILTERS,
  );
  const [withdrawalAppliedFilters, setWithdrawalAppliedFilters] = useState(
    EMPTY_WITHDRAWAL_FILTERS,
  );
  const [reviewState, setReviewState] = useState({
    visible: false,
    action: null,
    record: null,
  });
  const [reviewRemark, setReviewRemark] = useState('');
  const [reviewSubmitting, setReviewSubmitting] = useState(false);

  const [invoiceLoading, setInvoiceLoading] = useState(false);
  const [invoices, setInvoices] = useState([]);
  const [invoiceTotal, setInvoiceTotal] = useState(0);
  const [invoicePage, setInvoicePage] = useState(1);
  const [invoicePageSize, setInvoicePageSize] = useState(10);
  const [invoiceFilters, setInvoiceFilters] = useState(EMPTY_INVOICE_FILTERS);
  const [invoiceAppliedFilters, setInvoiceAppliedFilters] = useState(
    EMPTY_INVOICE_FILTERS,
  );
  const [invoiceStatusMap, setInvoiceStatusMap] = useState({});
  const [invoiceApplyVisible, setInvoiceApplyVisible] = useState(false);
  const [eligibleInvoiceOrders, setEligibleInvoiceOrders] = useState([]);
  const [eligibleInvoiceLoading, setEligibleInvoiceLoading] = useState(false);
  const [selectedInvoiceOrderKeys, setSelectedInvoiceOrderKeys] = useState([]);
  const [invoiceForm, setInvoiceForm] = useState(createEmptyInvoiceForm);
  const [invoiceSubmitting, setInvoiceSubmitting] = useState(false);
  const [invoiceReviewState, setInvoiceReviewState] = useState({
    visible: false,
    action: null,
    record: null,
  });
  const [invoiceReviewForm, setInvoiceReviewForm] = useState({
    invoiceUrl: '',
    invoiceSentTo: '',
    sendEmail: true,
    sendDetailBill: true,
    sendServiceConfirmation: false,
    adminRemark: '',
  });
  const [invoiceReviewFile, setInvoiceReviewFile] = useState(null);
  const [invoiceReviewDetailBillFile, setInvoiceReviewDetailBillFile] =
    useState(null);
  const [
    invoiceReviewServiceConfirmationFile,
    setInvoiceReviewServiceConfirmationFile,
  ] = useState(null);
  const [invoiceReviewSubmitting, setInvoiceReviewSubmitting] = useState(false);
  const invoiceReviewBusy = useRef(false);
  const invoiceEmailBusy = useRef(false);
  const [invoiceEmailState, setInvoiceEmailState] = useState({
    visible: false,
    record: null,
    invoiceSentTo: '',
    sendDetailBill: true,
    sendServiceConfirmation: false,
    detailBillFile: null,
    serviceConfirmationFile: null,
    submitting: false,
  });
  const [invoiceDetailVisible, setInvoiceDetailVisible] = useState(false);
  const [invoiceDetailLoading, setInvoiceDetailLoading] = useState(false);
  const [invoiceDetail, setInvoiceDetail] = useState(null);
  const [syncPaymentRefsLoading, setSyncPaymentRefsLoading] = useState(false);
  // 详情弹窗代次：每次打开/关闭都会递增，过期请求据此丢弃结果。
  const invoiceDetailGeneration = useRef(0);
  const invoiceDetailIdRef = useRef(0);
  const syncPaymentRefsBusy = useRef(false);

  const isMobile = useIsMobile();
  const userIsAdmin = useMemo(() => isAdmin(), []);

  const loadTopups = async (currentPage, currentPageSize, currentFilters) => {
    setLoading(true);
    try {
      const base = userIsAdmin
        ? '/api/user/payment-records'
        : '/api/user/payment-records/self';
      const searchParams = new URLSearchParams({
        p: String(currentPage),
        page_size: String(currentPageSize),
      });

      if (currentFilters.keyword) {
        searchParams.set('keyword', currentFilters.keyword.trim());
      }
      if (currentFilters.status) {
        searchParams.set('status', currentFilters.status);
      }
      if (currentFilters.paymentMethod) {
        searchParams.set('payment_method', currentFilters.paymentMethod);
      }
      if (userIsAdmin && currentFilters.username) {
        searchParams.set('username', currentFilters.username.trim());
      }

      const res = await API.get(`${base}?${searchParams.toString()}`);
      const { success, message, data } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '加载支付记录失败') });
        return;
      }

      setTopups(data?.items || []);
      setTotal(data?.total || 0);
    } catch (error) {
      Toast.error({ content: t('加载支付记录失败') });
    } finally {
      setLoading(false);
    }
  };

  const loadRiskCases = async (
    currentPage,
    currentPageSize,
    currentFilters,
  ) => {
    if (!userIsAdmin) {
      return;
    }
    setRiskLoading(true);
    try {
      const searchParams = new URLSearchParams({
        p: String(currentPage),
        page_size: String(currentPageSize),
      });

      if (currentFilters.keyword) {
        searchParams.set('keyword', currentFilters.keyword.trim());
      }
      if (currentFilters.username) {
        searchParams.set('username', currentFilters.username.trim());
      }
      if (currentFilters.status) {
        searchParams.set('status', currentFilters.status);
      }
      if (currentFilters.recordType) {
        searchParams.set('record_type', currentFilters.recordType);
      }
      if (currentFilters.reason) {
        searchParams.set('reason', currentFilters.reason);
      }

      const res = await API.get(
        `/api/user/payment-risk-cases?${searchParams.toString()}`,
      );
      const { success, message, data } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '加载异常单失败') });
        return;
      }

      setRiskCases(data?.items || []);
      setRiskTotal(data?.total || 0);
    } catch (error) {
      Toast.error({ content: t('加载异常单失败') });
    } finally {
      setRiskLoading(false);
    }
  };

  const loadWithdrawals = async (
    currentPage,
    currentPageSize,
    currentFilters,
    viewMode = 'self',
  ) => {
    setWithdrawalLoading(true);
    try {
      const isAdminView = viewMode === 'admin' && userIsAdmin;
      const base = isAdminView
        ? '/api/user/aff-withdrawals'
        : '/api/user/aff-withdrawals/self';
      const searchParams = new URLSearchParams({
        p: String(currentPage),
        page_size: String(currentPageSize),
      });
      if (currentFilters.status) {
        searchParams.set('status', currentFilters.status);
      }
      if (isAdminView && currentFilters.username) {
        searchParams.set('username', currentFilters.username.trim());
      }

      const res = await API.get(`${base}?${searchParams.toString()}`);
      const { success, message, data } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '加载提现记录失败') });
        return;
      }
      setWithdrawals(data?.items || []);
      setWithdrawalTotal(data?.total || 0);
    } catch (error) {
      Toast.error({ content: t('加载提现记录失败') });
    } finally {
      setWithdrawalLoading(false);
    }
  };

  const loadInvoices = async (
    currentPage,
    currentPageSize,
    currentFilters,
    viewMode = 'self',
  ) => {
    setInvoiceLoading(true);
    try {
      const isAdminView = viewMode === 'admin' && userIsAdmin;
      const base = isAdminView
        ? '/api/user/invoices'
        : '/api/user/invoices/self';
      const searchParams = new URLSearchParams({
        p: String(currentPage),
        page_size: String(currentPageSize),
      });
      if (currentFilters.status) {
        searchParams.set('status', currentFilters.status);
      }
      if (isAdminView && currentFilters.username) {
        searchParams.set('username', currentFilters.username.trim());
      }

      const res = await API.get(`${base}?${searchParams.toString()}`);
      const { success, message, data } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '加载发票申请失败') });
        return;
      }
      setInvoices(data?.items || []);
      setInvoiceTotal(data?.total || 0);
    } catch (error) {
      Toast.error({ content: t('加载发票申请失败') });
    } finally {
      setInvoiceLoading(false);
    }
  };

  const loadInvoiceStatusMap = async () => {
    try {
      const base = userIsAdmin
        ? '/api/user/invoices'
        : '/api/user/invoices/self';
      const res = await API.get(`${base}?p=1&page_size=100`);
      const { success, data } = res.data || {};
      if (!success) {
        return;
      }
      const nextMap = {};
      (data?.items || []).forEach((request) => {
        (request?.items || []).forEach((item) => {
          const key = getInvoiceItemKey(item);
          if (!key) return;
          nextMap[key] = pickInvoiceStatus(nextMap[key], request.status);
        });
      });
      setInvoiceStatusMap(nextMap);
    } catch (error) {
      // 状态展示失败不阻塞支付记录。
    }
  };

  const loadEligibleInvoiceOrders = async (prefillRecord = null) => {
    setEligibleInvoiceLoading(true);
    try {
      const res = await API.get(
        '/api/user/invoices/eligible-orders?p=1&page_size=100',
      );
      const { success, message, data } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '加载可开票订单失败') });
        return;
      }
      const items = data?.items || [];
      setEligibleInvoiceOrders(items);
      if (prefillRecord) {
        const key = getInvoiceOrderKey(prefillRecord);
        setSelectedInvoiceOrderKeys(
          items.some((item) => getInvoiceOrderKey(item) === key) ? [key] : [],
        );
      }
    } catch (error) {
      Toast.error({ content: t('加载可开票订单失败') });
    } finally {
      setEligibleInvoiceLoading(false);
    }
  };

  const loadDashboard = async (
    dateRange = dashboardDateRange,
    limit = dashboardRankLimit,
  ) => {
    if (!userIsAdmin) {
      return;
    }

    setDashboardLoading(true);
    try {
      const [start, end] = dateRange || [];
      const params = {
        start_timestamp: toTimestampSeconds(start),
        end_timestamp: toTimestampSeconds(end),
      };

      const [statsRes, rankingsRes] = await Promise.all([
        API.get('/api/user/payment-records/stats', { params }),
        API.get('/api/user/payment-records/rankings', {
          params: {
            ...params,
            limit,
          },
        }),
      ]);

      const statsPayload = statsRes?.data || {};
      const rankingsPayload = rankingsRes?.data || {};

      if (!statsPayload.success) {
        Toast.error({ content: t(statsPayload.message || '加载对账统计失败') });
        return;
      }
      if (!rankingsPayload.success) {
        Toast.error({
          content: t(rankingsPayload.message || '加载充值榜单失败'),
        });
        return;
      }

      setDashboardStats(normalizeDashboardStats(statsPayload.data));
      setDashboardRankings(rankingsPayload.data?.items || []);
    } catch (error) {
      Toast.error({ content: t('加载对账看板失败') });
    } finally {
      setDashboardLoading(false);
    }
  };

  const refreshRecords = async () => {
    await loadTopups(page, pageSize, appliedFilters);
  };

  const refreshDashboard = async () => {
    await loadDashboard(dashboardDateRange, dashboardRankLimit);
  };

  const refreshRiskCases = async () => {
    if (!userIsAdmin) {
      return;
    }
    await loadRiskCases(riskPage, riskPageSize, riskAppliedFilters);
  };

  const refreshWithdrawals = async () => {
    const mode = activeTab === 'withdrawals' ? 'admin' : 'self';
    await loadWithdrawals(
      withdrawalPage,
      withdrawalPageSize,
      withdrawalAppliedFilters,
      mode,
    );
  };

  const refreshInvoices = async () => {
    const mode = activeTab === 'invoices' && userIsAdmin ? 'admin' : 'self';
    await loadInvoices(
      invoicePage,
      invoicePageSize,
      invoiceAppliedFilters,
      mode,
    );
    await loadInvoiceStatusMap();
  };

  useEffect(() => {
    if (visible && initialTab) {
      const safeTab =
        !userIsAdmin && initialTab === 'withdrawals'
          ? 'my-withdrawals'
          : initialTab;
      setActiveTab(safeTab);
    }
  }, [visible, initialTab, userIsAdmin]);

  useEffect(() => {
    if (!visible) {
      return;
    }
    if (activeTab === 'records') {
      loadTopups(page, pageSize, appliedFilters);
      loadInvoiceStatusMap();
    }
  }, [visible, activeTab, page, pageSize, appliedFilters, userIsAdmin]);

  useEffect(() => {
    if (!visible || !userIsAdmin) {
      return;
    }
    if (activeTab === 'dashboard') {
      loadDashboard(dashboardDateRange, dashboardRankLimit);
    }
  }, [visible, activeTab, userIsAdmin, dashboardDateRange, dashboardRankLimit]);

  useEffect(() => {
    if (!visible || !userIsAdmin) {
      return;
    }
    if (activeTab === 'risk') {
      loadRiskCases(riskPage, riskPageSize, riskAppliedFilters);
    }
  }, [
    visible,
    activeTab,
    riskPage,
    riskPageSize,
    riskAppliedFilters,
    userIsAdmin,
  ]);

  useEffect(() => {
    if (!visible) {
      return;
    }
    if (activeTab !== 'withdrawals' && activeTab !== 'my-withdrawals') {
      return;
    }
    const mode = activeTab === 'withdrawals' ? 'admin' : 'self';
    loadWithdrawals(
      withdrawalPage,
      withdrawalPageSize,
      withdrawalAppliedFilters,
      mode,
    );
  }, [
    visible,
    activeTab,
    withdrawalPage,
    withdrawalPageSize,
    withdrawalAppliedFilters,
    userIsAdmin,
  ]);

  useEffect(() => {
    if (!visible || activeTab !== 'invoices') {
      return;
    }
    const mode = userIsAdmin ? 'admin' : 'self';
    loadInvoices(invoicePage, invoicePageSize, invoiceAppliedFilters, mode);
  }, [
    visible,
    activeTab,
    invoicePage,
    invoicePageSize,
    invoiceAppliedFilters,
    userIsAdmin,
  ]);

  const handleFilterChange = (key, value) => {
    setFilters((prev) => ({
      ...prev,
      [key]: value || '',
    }));
  };

  const applyFilters = (nextFilters = filters) => {
    setPage(1);
    setAppliedFilters({
      ...nextFilters,
      keyword: nextFilters.keyword.trim(),
      username: nextFilters.username.trim(),
    });
  };

  const resetFilters = () => {
    setPage(1);
    setFilters(EMPTY_FILTERS);
    setAppliedFilters(EMPTY_FILTERS);
    setShowFilters(false);
  };

  const handleRiskFilterChange = (key, value) => {
    setRiskFilters((prev) => ({
      ...prev,
      [key]: value || '',
    }));
  };

  const applyRiskFilters = (nextFilters = riskFilters) => {
    setRiskPage(1);
    setRiskAppliedFilters({
      ...nextFilters,
      keyword: nextFilters.keyword.trim(),
      username: nextFilters.username.trim(),
    });
  };

  const resetRiskFilters = () => {
    setRiskPage(1);
    setRiskFilters(EMPTY_RISK_FILTERS);
    setRiskAppliedFilters(EMPTY_RISK_FILTERS);
  };

  const handleWithdrawalFilterChange = (key, value) => {
    setWithdrawalFilters((prev) => ({
      ...prev,
      [key]: value || '',
    }));
  };

  const applyWithdrawalFilters = (nextFilters = withdrawalFilters) => {
    setWithdrawalPage(1);
    setWithdrawalAppliedFilters({
      ...nextFilters,
      username: nextFilters.username.trim(),
    });
  };

  const resetWithdrawalFilters = () => {
    setWithdrawalPage(1);
    setWithdrawalFilters(EMPTY_WITHDRAWAL_FILTERS);
    setWithdrawalAppliedFilters(EMPTY_WITHDRAWAL_FILTERS);
  };

  const handleInvoiceFilterChange = (key, value) => {
    setInvoiceFilters((prev) => ({
      ...prev,
      [key]: value || '',
    }));
  };

  const applyInvoiceFilters = (nextFilters = invoiceFilters) => {
    setInvoicePage(1);
    setInvoiceAppliedFilters({
      ...nextFilters,
      username: nextFilters.username.trim(),
    });
  };

  const resetInvoiceFilters = () => {
    setInvoicePage(1);
    setInvoiceFilters(EMPTY_INVOICE_FILTERS);
    setInvoiceAppliedFilters(EMPTY_INVOICE_FILTERS);
  };

  const activeFilterTags = useMemo(() => {
    const tags = [];
    if (appliedFilters.username) {
      tags.push({
        key: 'username',
        label: `ID/用户名: ${appliedFilters.username}`,
      });
    }
    if (appliedFilters.status) {
      const found = STATUS_OPTIONS.find(
        (option) => option.value === appliedFilters.status,
      );
      tags.push({
        key: 'status',
        label: `状态: ${found ? found.label : appliedFilters.status}`,
      });
    }
    if (appliedFilters.paymentMethod) {
      const found = PAYMENT_OPTIONS.find(
        (option) => option.value === appliedFilters.paymentMethod,
      );
      tags.push({
        key: 'paymentMethod',
        label: `支付方式: ${found ? found.label : appliedFilters.paymentMethod}`,
      });
    }
    return tags;
  }, [appliedFilters]);

  const removeFilterTag = (key) => {
    const nextFilters = { ...filters, [key]: '' };
    setFilters(nextFilters);
    applyFilters(nextFilters);
  };

  const filterByUsername = (username) => {
    if (!username) {
      return;
    }
    if (activeTab === 'risk') {
      const nextFilters = { ...riskFilters, username };
      setRiskFilters(nextFilters);
      applyRiskFilters(nextFilters);
      return;
    }
    if (activeTab === 'withdrawals') {
      const nextFilters = { ...withdrawalFilters, username };
      setWithdrawalFilters(nextFilters);
      applyWithdrawalFilters(nextFilters);
      return;
    }
    if (activeTab === 'invoices') {
      const nextFilters = { ...invoiceFilters, username };
      setInvoiceFilters(nextFilters);
      applyInvoiceFilters(nextFilters);
      return;
    }
    const nextFilters = { ...filters, username };
    setFilters(nextFilters);
    applyFilters(nextFilters);
  };

  const openRecordTabForUsername = (username) => {
    if (!username) {
      return;
    }
    const nextFilters = { ...filters, username };
    setFilters(nextFilters);
    applyFilters(nextFilters);
    setActiveTab('records');
  };

  const handleDashboardPresetChange = (preset) => {
    setDashboardPreset(preset);
    if (preset === 'custom') {
      return;
    }
    setDashboardDateRange(createDashboardDateRange(preset));
  };

  const handleDashboardDateRangeChange = (value) => {
    setDashboardPreset('custom');
    setDashboardDateRange(value || []);
  };

  const handleAdminComplete = async (tradeNo) => {
    try {
      const res = await API.post('/api/user/topup/complete', {
        trade_no: tradeNo,
      });
      const { success, message } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '补单失败') });
        return;
      }
      Toast.success({ content: t('补单成功') });
      await refreshRecords();
    } catch (error) {
      Toast.error({ content: t('补单失败') });
    }
  };

  const confirmAdminComplete = (tradeNo) => {
    Modal.confirm({
      title: t('确认补单'),
      content: t('是否将该订单标记为成功并为用户入账？'),
      onOk: () => handleAdminComplete(tradeNo),
    });
  };

  const openRiskCaseDetail = (riskCaseId, riskCase) => {
    setSelectedRiskCaseId(Number(riskCaseId || 0));
    setSelectedRiskCaseSeed(riskCase || null);
    setRiskDetailVisible(true);
  };

  const resolveRiskRecordType = (record) => {
    const orderType = resolveOrderType(record);
    if (orderType === 'subscription') {
      return 'subscription';
    }
    if (record?.record_type === 'topup') {
      return 'topup';
    }
    return '';
  };

  const canCreateRiskCase = (record) => {
    if (!userIsAdmin || record?.risk_case_id) {
      return false;
    }
    return resolveRiskRecordType(record) !== '';
  };

  const handleCreateRiskCase = async (record) => {
    const recordType = resolveRiskRecordType(record);
    if (!recordType || !record?.trade_no) {
      Toast.error({ content: t('当前记录不支持标记异常') });
      return;
    }
    try {
      const res = await API.post('/api/user/payment-risk-cases', {
        record_type: recordType,
        trade_no: record.trade_no,
      });
      const { success, message, data } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '标记异常失败') });
        return;
      }
      Toast.success({ content: t('已加入异常审核队列') });
      await Promise.all([refreshRecords(), refreshRiskCases()]);
      openRiskCaseDetail(data?.risk_case?.id, data?.risk_case || null);
    } catch (error) {
      Toast.error({ content: t('标记异常失败') });
    }
  };

  const confirmCreateRiskCase = (record) => {
    Modal.confirm({
      title: t('标记异常'),
      content: t('确认将这笔订单加入人工审核队列吗？'),
      onOk: () => handleCreateRiskCase(record),
    });
  };

  const handleRiskCaseResolved = async (updatedRiskCase) => {
    if (updatedRiskCase?.id) {
      setSelectedRiskCaseSeed(updatedRiskCase);
    }
    await Promise.all([refreshRecords(), refreshRiskCases()]);
  };

  const handleReviewWithdrawal = async (record, action, remark = '') => {
    const id = Number(record?.id || 0);
    if (!id) return false;
    try {
      const res = await API.post(`/api/user/aff-withdrawals/${id}/${action}`, {
        admin_remark: remark,
      });
      const { success, message } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '审核提现失败') });
        return false;
      }
      Toast.success({
        content: t(action === 'approve' ? '提现已通过' : '提现已驳回'),
      });
      await refreshWithdrawals();
      return true;
    } catch (error) {
      const msg =
        error?.response?.data?.message || error?.message || '审核提现失败';
      Toast.error({ content: t(msg) });
      return false;
    }
  };

  const confirmApproveWithdrawal = (record) => {
    setReviewRemark('');
    setReviewState({ visible: true, action: 'approve', record });
  };

  const confirmRejectWithdrawal = (record) => {
    setReviewRemark('');
    setReviewState({ visible: true, action: 'reject', record });
  };

  const closeReviewModal = () => {
    setReviewState({ visible: false, action: null, record: null });
    setReviewRemark('');
  };

  const submitReviewModal = async () => {
    const { record, action } = reviewState;
    if (!record || !action) return;
    setReviewSubmitting(true);
    try {
      const ok = await handleReviewWithdrawal(
        record,
        action,
        reviewRemark.trim(),
      );
      if (ok) closeReviewModal();
    } finally {
      setReviewSubmitting(false);
    }
  };

  const openInvoiceApplyModal = async (record = null) => {
    setInvoiceForm(createEmptyInvoiceForm());
    setSelectedInvoiceOrderKeys(record ? [getInvoiceOrderKey(record)] : []);
    setInvoiceApplyVisible(true);
    await loadEligibleInvoiceOrders(record);
  };

  const closeInvoiceApplyModal = () => {
    setInvoiceApplyVisible(false);
    setSelectedInvoiceOrderKeys([]);
    setEligibleInvoiceOrders([]);
    setInvoiceForm(createEmptyInvoiceForm());
  };

  const handleInvoiceFormChange = (key, value) => {
    setInvoiceForm((prev) => {
      const next = {
        ...prev,
        [key]: value,
      };
      if (key === 'invoiceType' && value === 'special') {
        next.titleType = 'company';
      }
      return next;
    });
  };

  const handleInvoiceSourceChange = (value) => {
    if (value === 'manual_transfer') {
      setSelectedInvoiceOrderKeys([]);
    }
    setInvoiceForm((prev) => ({
      ...prev,
      sourceType: value,
      needDetailBill: value === 'manual_transfer' ? true : prev.needDetailBill,
      needServiceConfirmation:
        value === 'manual_transfer' ? true : prev.needServiceConfirmation,
    }));
  };

  const updateManualInvoiceTransaction = (key, field, value) => {
    setInvoiceForm((prev) => ({
      ...prev,
      manualTransactions: prev.manualTransactions.map((item) =>
        item.key === key ? { ...item, [field]: value } : item,
      ),
    }));
  };

  const addManualInvoiceTransaction = () => {
    setInvoiceForm((prev) => ({
      ...prev,
      manualTransactions: [
        ...prev.manualTransactions,
        createManualInvoiceTransaction(),
      ],
    }));
  };

  const removeManualInvoiceTransaction = (key) => {
    setInvoiceForm((prev) => ({
      ...prev,
      manualTransactions:
        prev.manualTransactions.length > 1
          ? prev.manualTransactions.filter((item) => item.key !== key)
          : prev.manualTransactions,
    }));
  };

  const selectedInvoiceOrders = useMemo(() => {
    const selected = new Set(selectedInvoiceOrderKeys);
    return eligibleInvoiceOrders.filter((item) =>
      selected.has(getInvoiceOrderKey(item)),
    );
  }, [eligibleInvoiceOrders, selectedInvoiceOrderKeys]);

  const selectedInvoiceSummary = useMemo(() => {
    return selectedInvoiceOrders.reduce(
      (summary, item) => ({
        money: summary.money + Number(item?.money || 0),
        quota: summary.quota + Number(item?.amount || 0),
      }),
      { money: 0, quota: 0 },
    );
  }, [selectedInvoiceOrders]);

  const manualInvoiceSummary = useMemo(
    () =>
      invoiceForm.manualTransactions.reduce(
        (summary, item) => ({
          money: summary.money + Number(item?.money || 0),
          quota: summary.quota,
        }),
        { money: 0, quota: 0 },
      ),
    [invoiceForm.manualTransactions],
  );

  const invoiceApplySummary =
    invoiceForm.sourceType === 'manual_transfer'
      ? {
          money: manualInvoiceSummary.money,
          quota: 0,
        }
      : selectedInvoiceSummary;

  // 与数据库金额的六位小数精度一致，避免多笔合计恰好 20 元时的浮点误差。
  const invoiceAmountBelowMinimum =
    !Number.isFinite(invoiceApplySummary.money) ||
    Number(invoiceApplySummary.money.toFixed(6)) < MIN_INVOICE_AMOUNT_CNY;

  // 发票申请手续费：开票金额(money)为人民币，按充值汇率 price 换回美元再 × 每元额度，
  // 与后端口径一致：feeQuota = money × rate × QuotaPerUnit / price，截断取整。
  const invoiceServiceFeeRate = useMemo(() => {
    try {
      const status = JSON.parse(localStorage.getItem('status') || '{}');
      const rate = Number(status?.invoice_service_fee_rate || 0);
      return Number.isFinite(rate) && rate > 0 ? rate : 0;
    } catch {
      return 0;
    }
  }, [visible]);
  const invoicePrice = useMemo(() => {
    try {
      const status = JSON.parse(localStorage.getItem('status') || '{}');
      const p = Number(status?.price || 0);
      return Number.isFinite(p) && p > 0 ? p : 0;
    } catch {
      return 0;
    }
  }, [visible]);
  const estimatedInvoiceFeeQuota = useMemo(() => {
    if (
      invoiceServiceFeeRate <= 0 ||
      invoicePrice <= 0 ||
      invoiceApplySummary.money <= 0
    )
      return 0;
    return Math.trunc(
      (invoiceApplySummary.money * invoiceServiceFeeRate * getQuotaPerUnit()) /
        invoicePrice,
    );
  }, [invoiceServiceFeeRate, invoicePrice, invoiceApplySummary.money]);
  const userWalletQuota = Number(userState?.user?.quota || 0);
  const invoiceFeeInsufficient =
    estimatedInvoiceFeeQuota > 0 && userWalletQuota < estimatedInvoiceFeeQuota;

  const submitInvoiceRequest = async () => {
    const form = {
      invoiceType: invoiceForm.invoiceType || 'normal',
      titleType: invoiceForm.titleType,
      title: invoiceForm.title.trim(),
      taxNumber: invoiceForm.taxNumber.trim(),
      registeredAddress: invoiceForm.registeredAddress.trim(),
      registeredPhone: invoiceForm.registeredPhone.trim(),
      bankName: invoiceForm.bankName.trim(),
      bankAccount: invoiceForm.bankAccount.trim(),
      email: invoiceForm.email.trim(),
      phone: invoiceForm.phone.trim(),
      remark: invoiceForm.remark.trim(),
    };
    const isManual = invoiceForm.sourceType === 'manual_transfer';
    if (!isManual && selectedInvoiceOrders.length === 0) {
      Toast.error({ content: t('请选择需要开票的订单') });
      return;
    }
    if (invoiceAmountBelowMinimum) {
      Toast.error({ content: t('每次发票申请金额合计最低为人民币 20 元') });
      return;
    }
    const manualTransactions = invoiceForm.manualTransactions.map((item) => ({
      trade_no: item.tradeNo.trim(),
      payer_name: item.payerName.trim(),
      payee_name: item.payeeName.trim(),
      transfer_bank_name: item.transferBankName.trim(),
      money: Number(item.money),
      paid_at: toUnixTimestamp(item.paidAt),
      remark: item.remark.trim(),
    }));
    if (isManual) {
      const invalidTransfer = manualTransactions.find(
        (item) =>
          !item.trade_no ||
          !item.payer_name ||
          !item.payee_name ||
          !item.transfer_bank_name ||
          !Number.isFinite(item.money) ||
          item.money <= 0 ||
          !hasAtMostTwoMoneyDecimals(item.money) ||
          !item.paid_at ||
          item.paid_at > Math.floor(Date.now() / 1000),
      );
      if (invalidTransfer) {
        Toast.error({ content: t('请完整填写银行转账信息') });
        return;
      }
    }
    if (!form.title) {
      Toast.error({
        content: t(
          form.invoiceType === 'special'
            ? '单位名称不能为空'
            : '发票抬头不能为空',
        ),
      });
      return;
    }
    if (form.invoiceType === 'special' && !form.taxNumber) {
      Toast.error({ content: t('专票需要填写税号') });
      return;
    }
    if (form.titleType === 'company' && !form.taxNumber) {
      Toast.error({ content: t('企业抬头需要填写税号') });
      return;
    }
    if (!form.email) {
      Toast.error({ content: t('接收邮箱不能为空') });
      return;
    }
    if (invoiceFeeInsufficient) {
      Toast.error({ content: t('余额不足，无法支付发票手续费') });
      return;
    }

    const doSubmit = async () => {
      setInvoiceSubmitting(true);
      try {
        const res = await API.post('/api/user/invoices', {
          invoice_type: form.invoiceType,
          title_type: form.titleType,
          title: form.title,
          tax_number: form.taxNumber,
          registered_address: form.registeredAddress,
          registered_phone: form.registeredPhone,
          bank_name: form.bankName,
          bank_account: form.bankAccount,
          email: form.email,
          phone: form.phone,
          remark: form.remark,
          need_detail_bill: Boolean(invoiceForm.needDetailBill),
          need_service_confirmation: Boolean(
            invoiceForm.needServiceConfirmation,
          ),
          orders: isManual
            ? []
            : selectedInvoiceOrders.map((item) => ({
                order_type: resolveOrderType(item),
                id: item.id,
              })),
          manual_transactions: isManual ? manualTransactions : [],
          product_items: [],
        });
        const { success, message, data } = res.data || {};
        if (!success) {
          Toast.error({ content: t(message || '提交发票申请失败') });
          return;
        }
        Toast.success({ content: t('发票申请已提交') });
        closeInvoiceApplyModal();
        if (data?.id) {
          invoiceDetailGeneration.current += 1;
          invoiceDetailIdRef.current = Number(data.id);
          setInvoiceDetailLoading(false);
          setInvoiceDetail(data);
          setInvoiceDetailVisible(true);
        }
        await Promise.all([refreshInvoices(), refreshRecords()]);
      } catch (error) {
        Toast.error({
          content: t(
            error?.response?.data?.message ||
              error?.message ||
              '提交发票申请失败',
          ),
        });
      } finally {
        setInvoiceSubmitting(false);
      }
    };

    // 有手续费时先二次确认，明确告知将从钱包额度扣除多少，用户点确定后才真正提交扣费
    if (estimatedInvoiceFeeQuota > 0) {
      Modal.confirm({
        title: t('确认提交发票申请'),
        content: (
          <div>
            {t('本次申请将从你的钱包额度扣除手续费')}{' '}
            <Text strong type='warning'>
              {renderQuota(estimatedInvoiceFeeQuota)}
            </Text>
            （{t('开票金额')} {formatMoney(invoiceApplySummary.money)} ×{' '}
            {(invoiceServiceFeeRate * 100).toFixed(2)}%）。
            <br />
            {t('若申请被驳回，手续费将原额退还。')}
          </div>
        ),
        okText: t('确认并提交'),
        cancelText: t('取消'),
        onOk: doSubmit,
      });
      return;
    }
    doSubmit();
  };

  const openInvoiceReviewModal = (record, action) => {
    if (invoiceReviewBusy.current) return;
    setInvoiceReviewState({ visible: true, action, record });
    setInvoiceReviewForm({
      invoiceUrl: record?.invoice_url || '',
      invoiceSentTo: record?.invoice_sent_to || record?.email || '',
      sendEmail: true,
      sendDetailBill: record?.need_detail_bill !== false,
      sendServiceConfirmation: Boolean(record?.need_service_confirmation),
      adminRemark: '',
    });
    setInvoiceReviewFile(null);
    setInvoiceReviewDetailBillFile(null);
    setInvoiceReviewServiceConfirmationFile(null);
  };

  const closeInvoiceReviewModal = () => {
    if (invoiceReviewBusy.current) return;
    setInvoiceReviewState({ visible: false, action: null, record: null });
    setInvoiceReviewForm({
      invoiceUrl: '',
      invoiceSentTo: '',
      sendEmail: true,
      sendDetailBill: true,
      sendServiceConfirmation: false,
      adminRemark: '',
    });
    setInvoiceReviewFile(null);
    setInvoiceReviewDetailBillFile(null);
    setInvoiceReviewServiceConfirmationFile(null);
  };

  const loadInvoiceStampDataUrl = async ({ required = false } = {}) => {
    const stampUrl = `${window.location.origin}/invoice-stamp.png`;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 15000);
    try {
      const response = await fetch(stampUrl, {
        cache: 'force-cache',
        signal: controller.signal,
      });
      if (!response.ok) throw new Error('stamp download failed');
      const blob = await response.blob();
      const signature = new Uint8Array(await blob.slice(0, 8).arrayBuffer());
      if (
        signature.join(',') !== '137,80,78,71,13,10,26,10' ||
        blob.size > 1024 * 1024
      ) {
        throw new Error('invalid stamp');
      }
      const dataUrl = await new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(reader.result);
        reader.onerror = reject;
        reader.readAsDataURL(new Blob([blob], { type: 'image/png' }));
      });
      const image = new Image();
      image.src = dataUrl;
      await image.decode();
      return dataUrl;
    } catch (error) {
      if (required) {
        throw new Error(t('印章加载失败，请重试或手动上传 PDF'));
      }
      return stampUrl;
    } finally {
      window.clearTimeout(timeout);
    }
  };

  const prepareInvoiceFiles = (record, selected, files, saved = {}) =>
    prepareInvoiceAttachmentFiles({
      selected,
      files,
      saved,
      loadDetail: () => loadInvoiceDetailData(record),
      loadStamp: () => loadInvoiceStampDataUrl({ required: true }),
      buildHtml: (kind, detail, stamp) =>
        kind === 'detail_bill'
          ? buildInvoicePrintHtml(detail, stamp, { official: true })
          : buildInvoiceServiceConfirmationHtml(detail, stamp, {
              official: true,
            }),
      renderPdf: (kind, html) =>
        renderInvoicePdf(
          API,
          record.id,
          kind,
          html,
          t('自动生成 PDF 失败，请重试或手动上传 PDF'),
        ),
    });

  const submitInvoiceReview = async () => {
    const { record, action } = invoiceReviewState;
    const id = Number(record?.id || 0);
    if (!id || !action || invoiceReviewBusy.current) return;
    if (action === 'approve' && !invoiceReviewFile) {
      Toast.error({ content: t('请上传发票 PDF') });
      return;
    }
    if (
      action === 'approve' &&
      invoiceReviewForm.sendEmail &&
      !invoiceReviewForm.invoiceSentTo.trim()
    ) {
      Toast.error({ content: t('发票接收邮箱不能为空') });
      return;
    }
    invoiceReviewBusy.current = true;
    setInvoiceReviewSubmitting(true);
    try {
      let payload;
      if (action === 'approve') {
        const files = await prepareInvoiceFiles(
          record,
          {
            detail_bill:
              invoiceReviewForm.sendEmail && invoiceReviewForm.sendDetailBill,
            service_confirmation:
              invoiceReviewForm.sendEmail &&
              invoiceReviewForm.sendServiceConfirmation,
          },
          {
            detail_bill: invoiceReviewDetailBillFile,
            service_confirmation: invoiceReviewServiceConfirmationFile,
          },
        );
        payload = new FormData();
        payload.append('invoice_url', invoiceReviewForm.invoiceUrl.trim());
        payload.append(
          'invoice_sent_to',
          invoiceReviewForm.invoiceSentTo.trim(),
        );
        payload.append('send_email', String(invoiceReviewForm.sendEmail));
        payload.append(
          'send_detail_bill',
          String(
            invoiceReviewForm.sendEmail && invoiceReviewForm.sendDetailBill,
          ),
        );
        payload.append(
          'send_service_confirmation',
          String(
            invoiceReviewForm.sendEmail &&
              invoiceReviewForm.sendServiceConfirmation,
          ),
        );
        payload.append('admin_remark', invoiceReviewForm.adminRemark.trim());
        payload.append('invoice_file', invoiceReviewFile);
        if (invoiceReviewForm.sendEmail && invoiceReviewForm.sendDetailBill) {
          payload.append('detail_bill_file', files.detail_bill);
        }
        if (
          invoiceReviewForm.sendEmail &&
          invoiceReviewForm.sendServiceConfirmation
        ) {
          payload.append(
            'service_confirmation_file',
            files.service_confirmation,
          );
        }
      } else {
        payload = {
          admin_remark: invoiceReviewForm.adminRemark.trim(),
        };
      }
      const res = await API.post(`/api/user/invoices/${id}/${action}`, payload);
      const { success, message, data } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '审核发票失败') });
        return;
      }
      if (
        action === 'approve' &&
        data?.invoice_send_status === 'failed' &&
        data?.invoice_send_error
      ) {
        Toast.warning({
          content: t(`发票已通过，但邮件发送失败：${data.invoice_send_error}`),
        });
      } else {
        Toast.success({
          content: t(action === 'approve' ? '发票已通过' : '发票已驳回'),
        });
      }
      await refreshInvoices();
      invoiceReviewBusy.current = false;
      closeInvoiceReviewModal();
    } catch (error) {
      Toast.error({ content: t(error?.message || '审核发票失败') });
    } finally {
      invoiceReviewBusy.current = false;
      setInvoiceReviewSubmitting(false);
    }
  };

  const loadInvoiceDetailData = async (record, requestOptions) => {
    const id = Number(record?.id || 0);
    if (!id) {
      throw new Error('参数错误');
    }
    const endpoint = userIsAdmin
      ? `/api/user/invoices/${id}`
      : `/api/user/invoices/self/${id}`;
    const res = requestOptions
      ? await API.get(endpoint, requestOptions)
      : await API.get(endpoint);
    const { success, message, data } = res.data || {};
    if (!success) {
      throw new Error(message || '加载发票详情失败');
    }
    if (!data || Number(data.id) !== id) {
      throw new Error('加载发票详情失败');
    }
    return data;
  };

  const openResendInvoiceEmailModal = (record) => {
    if (invoiceEmailBusy.current) return;
    setInvoiceEmailState({
      visible: true,
      record,
      invoiceSentTo: record?.invoice_sent_to || record?.email || '',
      sendDetailBill:
        Boolean(record?.detail_bill_file_name) ||
        record?.need_detail_bill !== false,
      sendServiceConfirmation: Boolean(
        record?.service_confirmation_file_name ||
          record?.need_service_confirmation,
      ),
      detailBillFile: null,
      serviceConfirmationFile: null,
      submitting: false,
    });
  };

  const closeResendInvoiceEmailModal = () => {
    if (invoiceEmailBusy.current) return;
    setInvoiceEmailState({
      visible: false,
      record: null,
      invoiceSentTo: '',
      sendDetailBill: true,
      sendServiceConfirmation: false,
      detailBillFile: null,
      serviceConfirmationFile: null,
      submitting: false,
    });
  };

  const submitResendInvoiceEmail = async () => {
    const id = Number(invoiceEmailState.record?.id || 0);
    if (!id || invoiceEmailBusy.current) return;
    if (!invoiceEmailState.invoiceSentTo.trim()) {
      Toast.error({ content: t('发票接收邮箱不能为空') });
      return;
    }
    invoiceEmailBusy.current = true;
    setInvoiceEmailState((prev) => ({ ...prev, submitting: true }));
    try {
      const files = await prepareInvoiceFiles(
        invoiceEmailState.record,
        {
          detail_bill: invoiceEmailState.sendDetailBill,
          service_confirmation: invoiceEmailState.sendServiceConfirmation,
        },
        {
          detail_bill: invoiceEmailState.detailBillFile,
          service_confirmation: invoiceEmailState.serviceConfirmationFile,
        },
        {
          detail_bill: invoiceEmailState.record?.detail_bill_file_name,
          service_confirmation:
            invoiceEmailState.record?.service_confirmation_file_name,
        },
      );
      const payload = new FormData();
      payload.append('invoice_sent_to', invoiceEmailState.invoiceSentTo.trim());
      payload.append(
        'send_detail_bill',
        String(invoiceEmailState.sendDetailBill),
      );
      payload.append(
        'send_service_confirmation',
        String(invoiceEmailState.sendServiceConfirmation),
      );
      if (files.detail_bill) {
        payload.append('detail_bill_file', files.detail_bill);
      }
      if (files.service_confirmation) {
        payload.append('service_confirmation_file', files.service_confirmation);
      }
      const res = await API.post(
        `/api/user/invoices/${id}/resend-email`,
        payload,
      );
      const { success, message, data } = res.data || {};
      if (!success) {
        Toast.error({ content: t(message || '重发邮件失败') });
        return;
      }
      if (data?.invoice_send_status === 'failed') {
        Toast.warning({
          content: t(`邮件发送失败：${data?.invoice_send_error || '-'}`),
        });
      } else {
        Toast.success({ content: t('邮件已发送') });
      }
      await refreshInvoices();
      invoiceEmailBusy.current = false;
      closeResendInvoiceEmailModal();
    } catch (error) {
      Toast.error({ content: t(error?.message || '重发邮件失败') });
    } finally {
      invoiceEmailBusy.current = false;
      setInvoiceEmailState((prev) => ({ ...prev, submitting: false }));
    }
  };

  const openInvoiceDetail = async (record) => {
    const id = Number(record?.id || 0);
    if (!id) {
      return;
    }
    const generation = ++invoiceDetailGeneration.current;
    invoiceDetailIdRef.current = id;
    // 先用列表项占位，避免空白弹窗；完整详情返回后再替换。
    setInvoiceDetail(record);
    setInvoiceDetailVisible(true);
    setInvoiceDetailLoading(true);
    try {
      const detail = await loadInvoiceDetailData(record, {
        skipErrorHandler: true,
      });
      if (generation !== invoiceDetailGeneration.current) {
        return;
      }
      setInvoiceDetail(detail);
    } catch (error) {
      if (generation !== invoiceDetailGeneration.current) {
        return;
      }
      const message = error?.response?.data?.message || error?.message;
      Toast.error({
        content: message ? t(message) : t('加载发票详情失败'),
      });
    } finally {
      if (generation === invoiceDetailGeneration.current) {
        setInvoiceDetailLoading(false);
      }
    }
  };

  const closeInvoiceDetail = () => {
    invoiceDetailGeneration.current += 1;
    invoiceDetailIdRef.current = 0;
    setInvoiceDetailVisible(false);
    setInvoiceDetailLoading(false);
    setInvoiceDetail(null);
  };

  const openInvoiceDetailBillPdfWindow = async (
    detail,
    { targetWindow = null, autoPrint = false } = {},
  ) => {
    const pdfWindow =
      targetWindow || window.open('', '_blank', 'width=960,height=720');
    if (!pdfWindow) {
      return false;
    }
    pdfWindow.opener = null;

    const official = userIsAdmin || detail?.status === 'invoiced';
    const stampUrl = official ? await loadInvoiceStampDataUrl() : '';
    const html = buildInvoicePrintHtml(detail, stampUrl, { official });
    // 浏览器原生渲染（所见即所得，与页面预览完全一致）；需要 PDF 时走浏览器“打印→另存为 PDF”。
    const doc = autoPrint
      ? html.replace(
          '</body>',
          '<script>window.addEventListener("load",function(){setTimeout(function(){try{window.print();}catch(e){}},300);});<\/script></body>',
        )
      : html;
    pdfWindow.document.open();
    pdfWindow.document.write(doc);
    pdfWindow.document.close();
    pdfWindow.focus();
    return true;
  };

  const openInvoiceServiceConfirmationPdfWindow = async (
    detail,
    { targetWindow = null, autoPrint = false } = {},
  ) => {
    const pdfWindow =
      targetWindow || window.open('', '_blank', 'width=960,height=720');
    if (!pdfWindow) {
      return false;
    }
    pdfWindow.opener = null;

    const official = userIsAdmin || detail?.status === 'invoiced';
    const stampUrl = official ? await loadInvoiceStampDataUrl() : '';
    const html = buildInvoiceServiceConfirmationHtml(detail, stampUrl, {
      official,
    });
    // 浏览器原生渲染（所见即所得，与页面预览完全一致）；需要 PDF 时走浏览器“打印→另存为 PDF”。
    const doc = autoPrint
      ? html.replace(
          '</body>',
          '<script>window.addEventListener("load",function(){setTimeout(function(){try{window.print();}catch(e){}},300);});<\/script></body>',
        )
      : html;
    pdfWindow.document.open();
    pdfWindow.document.write(doc);
    pdfWindow.document.close();
    pdfWindow.focus();
    return true;
  };

  const printInvoiceDetail = async () => {
    if (!invoiceDetail) {
      return;
    }
    try {
      if (
        !(await openInvoiceDetailBillPdfWindow(invoiceDetail, {
          autoPrint: true,
        }))
      ) {
        Toast.error({ content: t('浏览器阻止了打印窗口') });
      }
    } catch (error) {
      Toast.error({ content: t('生成明细账单失败') });
    }
  };

  const printInvoiceServiceConfirmation = async () => {
    if (!invoiceDetail) {
      return;
    }
    try {
      if (
        !(await openInvoiceServiceConfirmationPdfWindow(invoiceDetail, {
          autoPrint: true,
        }))
      ) {
        Toast.error({ content: t('浏览器阻止了产品明细清单窗口') });
      }
    } catch (error) {
      Toast.error({ content: t('生成产品明细清单失败') });
    }
  };

  const syncInvoicePaymentRefs = async (invoiceId) => {
    const id = Number(invoiceId || 0);
    if (!id || syncPaymentRefsBusy.current) {
      return;
    }
    syncPaymentRefsBusy.current = true;
    const generation = invoiceDetailGeneration.current;
    const isSameDetailOpen = () =>
      generation === invoiceDetailGeneration.current &&
      invoiceDetailIdRef.current === id;
    setSyncPaymentRefsLoading(true);
    try {
      const res = await API.post(
        `/api/user/invoices/${id}/sync-payment-refs`,
        {},
        { skipErrorHandler: true },
      );
      const { success, message, data } = res?.data || {};
      if (!success) {
        Toast.error({
          content: message ? t(message) : t('同步支付单号失败'),
        });
        return;
      }
      // 弹窗已关闭或切换到其他发票时，不把过期结果写回当前详情。
      if (
        data?.invoice &&
        Number(data.invoice.id) === id &&
        isSameDetailOpen()
      ) {
        setInvoiceDetail(data.invoice);
      }
      const syncedCount = Math.max(0, Number(data?.synced) || 0);
      const warnings = Array.isArray(data?.warnings)
        ? data.warnings.filter(Boolean).map(String)
        : [];
      if (syncedCount > 0) {
        Toast.success({
          content: t('已成功同步 {{count}} 条支付单号', {
            count: syncedCount,
          }),
        });
      }
      if (warnings.length > 0) {
        Toast.warning({
          content: (
            <div>
              {warnings.map((warning, index) => (
                <div key={index}>{warning}</div>
              ))}
            </div>
          ),
        });
      }
      if (syncedCount === 0 && warnings.length === 0) {
        Toast.info({ content: t('发票支付单号已是最新') });
      }
      await refreshInvoices();
    } catch (error) {
      const serverMessage = error?.response?.data?.message;
      Toast.error({
        content: serverMessage ? t(serverMessage) : t('同步支付单号失败'),
      });
    } finally {
      syncPaymentRefsBusy.current = false;
      setSyncPaymentRefsLoading(false);
    }
  };

  const viewInvoiceDetailBill = async (record) => {
    const targetWindow = window.open('', '_blank', 'width=960,height=720');
    if (!targetWindow) {
      Toast.error({ content: t('浏览器阻止了明细账单窗口') });
      return;
    }
    targetWindow.opener = null;
    targetWindow.document.open();
    targetWindow.document.write(
      invoiceText`<!doctype html><meta charset="utf-8"><title>明细账单</title><body style="font:14px sans-serif;padding:24px;">正在加载明细账单...</body>`,
    );
    targetWindow.document.close();
    try {
      const detail = await loadInvoiceDetailData(record);
      await openInvoiceDetailBillPdfWindow(detail, { targetWindow });
    } catch (error) {
      targetWindow.document.open();
      targetWindow.document.write(
        invoiceText`<!doctype html><meta charset="utf-8"><title>明细账单</title><body style="font:14px sans-serif;padding:24px;color:#b91c1c;">${escapeHtml(
          error?.message || invoiceText`加载明细账单失败`,
        )}</body>`,
      );
      targetWindow.document.close();
    }
  };

  const viewInvoiceServiceConfirmation = async (record) => {
    const targetWindow = window.open('', '_blank', 'width=960,height=720');
    if (!targetWindow) {
      Toast.error({ content: t('浏览器阻止了产品明细清单窗口') });
      return;
    }
    targetWindow.opener = null;
    targetWindow.document.open();
    targetWindow.document.write(
      invoiceText`<!doctype html><meta charset="utf-8"><title>产品明细清单</title><body style="font:14px sans-serif;padding:24px;">正在加载产品明细清单...</body>`,
    );
    targetWindow.document.close();
    try {
      const detail = await loadInvoiceDetailData(record);
      await openInvoiceServiceConfirmationPdfWindow(detail, { targetWindow });
    } catch (error) {
      targetWindow.document.open();
      targetWindow.document.write(
        invoiceText`<!doctype html><meta charset="utf-8"><title>产品明细清单</title><body style="font:14px sans-serif;padding:24px;color:#b91c1c;">${escapeHtml(
          error?.message || invoiceText`加载产品明细清单失败`,
        )}</body>`,
      );
      targetWindow.document.close();
    }
  };

  const renderStatusBadge = (status) => {
    const config = STATUS_CONFIG[status] || {
      type: 'primary',
      label: status || '-',
    };
    return (
      <span className='flex items-center gap-2'>
        <Badge dot type={config.type} />
        <span>{t(config.label)}</span>
      </span>
    );
  };

  const renderPaymentMethod = (paymentMethod) => {
    const displayName = PAYMENT_METHOD_MAP[paymentMethod];
    return (
      <Tag shape='circle' color={paymentMethod === 'wallet' ? 'blue' : 'grey'}>
        {t(displayName || paymentMethod || '-')}
      </Tag>
    );
  };

  const renderRiskStatusTag = (status) => {
    const config = RISK_STATUS_CONFIG[status] || {
      color: 'grey',
      label: status || '-',
    };
    return (
      <Tag color={config.color} shape='circle' size='small'>
        {t(config.label)}
      </Tag>
    );
  };

  const renderRiskReason = (reason) =>
    t(RISK_REASON_MAP[reason] || reason || '-');

  const renderWithdrawalStatusTag = (status) => {
    const config = WITHDRAWAL_STATUS_CONFIG[status] || {
      color: 'grey',
      label: status || '-',
    };
    return (
      <Tag color={config.color} shape='circle' size='small'>
        {t(config.label)}
      </Tag>
    );
  };

  const renderInvoiceStatusTag = (status) => {
    const config = INVOICE_STATUS_CONFIG[status] || {
      color: 'grey',
      label: status || '-',
    };
    return (
      <Tag color={config.color} shape='circle' size='small'>
        {t(config.label)}
      </Tag>
    );
  };

  const renderInvoiceSendStatusTag = (status) => {
    const config = INVOICE_SEND_STATUS_CONFIG[status] || {
      color: 'grey',
      label: status || '-',
    };
    return (
      <Tag color={config.color} shape='circle' size='small'>
        {t(config.label)}
      </Tag>
    );
  };

  const getInvoiceFileUrl = (record) => {
    const id = Number(record?.id || 0);
    if (!id || !record?.invoice_file_name) {
      return '';
    }
    return userIsAdmin
      ? `/api/user/invoices/${id}/file`
      : `/api/user/invoices/self/${id}/file`;
  };

  const viewInvoicePdf = async (record) => {
    const url = getInvoiceFileUrl(record);
    if (!url) return;
    try {
      await openInvoicePdf(API, url, {
        title: record.invoice_file_name || t('发票 PDF'),
        loading: t('正在加载发票 PDF...'),
        popupBlocked: t('浏览器阻止了发票窗口，请允许弹出窗口后重试'),
        failed: t('加载发票 PDF 失败，请重试'),
      });
    } catch (error) {
      Toast.error({ content: t(error.message || '加载发票 PDF 失败，请重试') });
    }
  };

  const renderInvoiceRecordStatus = (record) => {
    if (record?.status !== 'success') {
      return <Text type='tertiary'>-</Text>;
    }
    const status = invoiceStatusMap[getInvoiceOrderKey(record)];
    if (!status) {
      if (userIsAdmin) {
        return <Text type='tertiary'>-</Text>;
      }
      return (
        <Button
          size='small'
          type='primary'
          theme='outline'
          onClick={() => openInvoiceApplyModal(record)}
        >
          {t('申请发票')}
        </Button>
      );
    }
    return (
      <Space wrap>
        {renderInvoiceStatusTag(status)}
        {!userIsAdmin && status === 'rejected' ? (
          <Button
            size='small'
            theme='outline'
            onClick={() => openInvoiceApplyModal(record)}
          >
            {t('重新申请')}
          </Button>
        ) : null}
      </Space>
    );
  };

  const isSellableTokenPurchase = (record) =>
    record?.record_type === 'sellable_token_purchase';

  const isSubscriptionTopup = (record) =>
    resolveOrderType(record) === 'subscription';

  const renderRecordType = (record) => {
    if (isSellableTokenPurchase(record)) {
      return (
        <div className='min-w-0'>
          <Tag color='blue' shape='circle' size='small'>
            {t('钱包购买')}
          </Tag>
          <div className='mt-1'>
            <Text
              ellipsis={{ showTooltip: true }}
              style={{ maxWidth: 180, display: 'inline-block' }}
            >
              {record?.product_name || t('可售令牌')}
            </Text>
          </div>
        </div>
      );
    }

    if (isSubscriptionTopup(record)) {
      return (
        <Tag color='purple' shape='circle' size='small'>
          {t('订阅套餐')}
        </Tag>
      );
    }

    return (
      <Tag color='green' shape='circle' size='small'>
        {t('在线充值')}
      </Tag>
    );
  };

  const renderRecordNo = (record) => {
    const text = record?.trade_no || '-';
    return (
      <Text
        copyable={text !== '-'}
        ellipsis={{
          showTooltip: { opts: { style: { wordBreak: 'break-all' } } },
        }}
        style={{ width: 170, display: 'inline-block' }}
      >
        {text}
      </Text>
    );
  };

  const renderRiskSummary = (record) => {
    if (!record?.risk_case_id) {
      return <Text type='tertiary'>-</Text>;
    }
    return (
      <div className='flex flex-col gap-1'>
        {renderRiskStatusTag(record.risk_status)}
        <Text type='tertiary' size='small'>
          {renderRiskReason(record.risk_reason)}
        </Text>
      </div>
    );
  };

  return (
    <>
      <Modal
        className='topup-history-modal'
        title={t('支付记录')}
        visible={visible}
        onCancel={onCancel}
        footer={null}
        size={isMobile ? 'full-width' : 'large'}
        style={isMobile ? undefined : { width: '1400px', maxWidth: '95vw' }}
      >
        <Tabs type='line' activeKey={activeTab} onChange={setActiveTab}>
          <Tabs.TabPane tab={t('支付记录')} itemKey='records'>
            <PaymentRecordsTab
              t={t}
              renderRecordNo={renderRecordNo}
              renderRecordType={renderRecordType}
              userIsAdmin={userIsAdmin}
              filterByUsername={filterByUsername}
              renderPaymentMethod={renderPaymentMethod}
              isSellableTokenPurchase={isSellableTokenPurchase}
              isSubscriptionTopup={isSubscriptionTopup}
              renderStatusBadge={renderStatusBadge}
              renderInvoiceRecordStatus={renderInvoiceRecordStatus}
              renderRiskSummary={renderRiskSummary}
              confirmAdminComplete={confirmAdminComplete}
              openRiskCaseDetail={openRiskCaseDetail}
              resolveRiskRecordType={resolveRiskRecordType}
              canCreateRiskCase={canCreateRiskCase}
              confirmCreateRiskCase={confirmCreateRiskCase}
              filters={filters}
              riskFilters={riskFilters}
              invoiceStatusMap={invoiceStatusMap}
              handleFilterChange={handleFilterChange}
              applyFilters={applyFilters}
              showFilters={showFilters}
              activeFilterTags={activeFilterTags}
              setShowFilters={setShowFilters}
              resetFilters={resetFilters}
              removeFilterTag={removeFilterTag}
              topups={topups}
              loading={loading}
              page={page}
              pageSize={pageSize}
              total={total}
              setPage={setPage}
              setPageSize={setPageSize}
              buildTableEmpty={buildTableEmpty}
            />
          </Tabs.TabPane>
          <Tabs.TabPane tab={t('发票')} itemKey='invoices'>
            <InvoicesTab
              userIsAdmin={userIsAdmin}
              activeTab={activeTab}
              t={t}
              renderInvoiceStatusTag={renderInvoiceStatusTag}
              filterByUsername={filterByUsername}
              getInvoiceTypeLabel={getInvoiceTypeLabel}
              buildInvoiceTitleCopyText={buildInvoiceTitleCopyText}
              getInvoiceFileUrl={getInvoiceFileUrl}
              viewInvoicePdf={viewInvoicePdf}
              renderInvoiceSendStatusTag={renderInvoiceSendStatusTag}
              viewInvoiceDetailBill={viewInvoiceDetailBill}
              viewInvoiceServiceConfirmation={viewInvoiceServiceConfirmation}
              openInvoiceDetail={openInvoiceDetail}
              openInvoiceReviewModal={openInvoiceReviewModal}
              openResendInvoiceEmailModal={openResendInvoiceEmailModal}
              invoiceFilters={invoiceFilters}
              handleInvoiceFilterChange={handleInvoiceFilterChange}
              applyInvoiceFilters={applyInvoiceFilters}
              resetInvoiceFilters={resetInvoiceFilters}
              openInvoiceApplyModal={openInvoiceApplyModal}
              invoices={invoices}
              invoiceLoading={invoiceLoading}
              invoicePage={invoicePage}
              invoicePageSize={invoicePageSize}
              invoiceTotal={invoiceTotal}
              setInvoicePage={setInvoicePage}
              setInvoicePageSize={setInvoicePageSize}
              buildTableEmpty={buildTableEmpty}
            />
          </Tabs.TabPane>
          <Tabs.TabPane
            tab={userIsAdmin ? t('我的提现记录') : t('提现订单')}
            itemKey='my-withdrawals'
          >
            <WithdrawalsTab
              userIsAdmin={userIsAdmin}
              activeTab={activeTab}
              t={t}
              renderWithdrawalStatusTag={renderWithdrawalStatusTag}
              filterByUsername={filterByUsername}
              formatAmountCents={formatAmountCents}
              confirmApproveWithdrawal={confirmApproveWithdrawal}
              confirmRejectWithdrawal={confirmRejectWithdrawal}
              withdrawalFilters={withdrawalFilters}
              withdrawalPage={withdrawalPage}
              withdrawalPageSize={withdrawalPageSize}
              withdrawalAppliedFilters={withdrawalAppliedFilters}
              handleWithdrawalFilterChange={handleWithdrawalFilterChange}
              applyWithdrawalFilters={applyWithdrawalFilters}
              resetWithdrawalFilters={resetWithdrawalFilters}
              withdrawals={withdrawals}
              withdrawalLoading={withdrawalLoading}
              withdrawalTotal={withdrawalTotal}
              setWithdrawalPage={setWithdrawalPage}
              setWithdrawalPageSize={setWithdrawalPageSize}
              buildTableEmpty={buildTableEmpty}
            />
          </Tabs.TabPane>
          {userIsAdmin && (
            <Tabs.TabPane tab={t('提现审核')} itemKey='withdrawals'>
              <WithdrawalsTab
                userIsAdmin={userIsAdmin}
                activeTab={activeTab}
                t={t}
                renderWithdrawalStatusTag={renderWithdrawalStatusTag}
                filterByUsername={filterByUsername}
                formatAmountCents={formatAmountCents}
                confirmApproveWithdrawal={confirmApproveWithdrawal}
                confirmRejectWithdrawal={confirmRejectWithdrawal}
                withdrawalFilters={withdrawalFilters}
                withdrawalPage={withdrawalPage}
                withdrawalPageSize={withdrawalPageSize}
                withdrawalAppliedFilters={withdrawalAppliedFilters}
                handleWithdrawalFilterChange={handleWithdrawalFilterChange}
                applyWithdrawalFilters={applyWithdrawalFilters}
                resetWithdrawalFilters={resetWithdrawalFilters}
                withdrawals={withdrawals}
                withdrawalLoading={withdrawalLoading}
                withdrawalTotal={withdrawalTotal}
                setWithdrawalPage={setWithdrawalPage}
                setWithdrawalPageSize={setWithdrawalPageSize}
                buildTableEmpty={buildTableEmpty}
              />
            </Tabs.TabPane>
          )}
          {userIsAdmin && (
            <Tabs.TabPane tab={t('对账看板')} itemKey='dashboard'>
              <ReconciliationDashboardTab
                dashboardStats={dashboardStats}
                formatMoneyAmounts={formatMoneyAmounts}
                t={t}
                openRecordTabForUsername={openRecordTabForUsername}
                dashboardPreset={dashboardPreset}
                handleDashboardPresetChange={handleDashboardPresetChange}
                dashboardDateRange={dashboardDateRange}
                handleDashboardDateRangeChange={handleDashboardDateRangeChange}
                dashboardRankLimit={dashboardRankLimit}
                setDashboardRankLimit={setDashboardRankLimit}
                dashboardLoading={dashboardLoading}
                refreshDashboard={refreshDashboard}
                isMobile={isMobile}
                dashboardRankings={dashboardRankings}
                buildTableEmpty={buildTableEmpty}
                renderPaymentMethod={renderPaymentMethod}
              />
            </Tabs.TabPane>
          )}
          {userIsAdmin && (
            <Tabs.TabPane tab={t('异常单')} itemKey='risk'>
              <RiskCasesTab
                t={t}
                RECORD_TYPE_MAP={RECORD_TYPE_MAP}
                renderRiskStatusTag={renderRiskStatusTag}
                filterByUsername={filterByUsername}
                renderRiskReason={renderRiskReason}
                openRiskCaseDetail={openRiskCaseDetail}
                riskFilters={riskFilters}
                handleRiskFilterChange={handleRiskFilterChange}
                applyRiskFilters={applyRiskFilters}
                resetRiskFilters={resetRiskFilters}
                riskCases={riskCases}
                riskLoading={riskLoading}
                riskPage={riskPage}
                riskPageSize={riskPageSize}
                riskTotal={riskTotal}
                setRiskPage={setRiskPage}
                setRiskPageSize={setRiskPageSize}
                buildTableEmpty={buildTableEmpty}
              />
            </Tabs.TabPane>
          )}
        </Tabs>
      </Modal>

      <PaymentRiskCaseDetailModal
        visible={riskDetailVisible}
        riskCaseId={selectedRiskCaseId}
        initialRiskCase={selectedRiskCaseSeed}
        onCancel={() => setRiskDetailVisible(false)}
        onResolved={handleRiskCaseResolved}
        t={t}
      />

      <InvoiceDetailModal
        t={t}
        getInvoiceOrderTypeLabel={getInvoiceOrderTypeLabel}
        formatInvoiceBusinessId={formatInvoiceBusinessId}
        formatInvoiceCode={formatInvoiceCode}
        getInvoicePaymentLabelForItem={getInvoicePaymentLabelForItem}
        formatInvoiceTime={formatInvoiceTime}
        formatInvoiceProductQuantity={formatInvoiceProductQuantity}
        displayValue={displayValue}
        invoiceDetail={invoiceDetail}
        invoiceDetailLoading={invoiceDetailLoading}
        buildTableEmpty={buildTableEmpty}
        isMobile={isMobile}
        renderInvoiceStatusTag={renderInvoiceStatusTag}
        formatInvoiceUser={formatInvoiceUser}
        isManualInvoice={isManualInvoice}
        getInvoiceTypeLabel={getInvoiceTypeLabel}
        buildInvoiceTitleCopyText={buildInvoiceTitleCopyText}
        getInvoiceItemKey={getInvoiceItemKey}
        formatInvoiceReviewer={formatInvoiceReviewer}
        getInvoiceFileUrl={getInvoiceFileUrl}
        viewInvoicePdf={viewInvoicePdf}
        renderInvoiceSendStatusTag={renderInvoiceSendStatusTag}
        invoiceDetailVisible={invoiceDetailVisible}
        closeInvoiceDetail={closeInvoiceDetail}
        printInvoiceServiceConfirmation={printInvoiceServiceConfirmation}
        printInvoiceDetail={printInvoiceDetail}
        formatInvoiceTradeReferences={formatInvoiceTradeReferences}
        isAdmin={userIsAdmin}
        onSyncPaymentRefs={syncInvoicePaymentRefs}
        syncPaymentRefsLoading={syncPaymentRefsLoading}
      />

      <InvoiceApplyModal
        t={t}
        renderRecordNo={renderRecordNo}
        renderRecordType={renderRecordType}
        isSellableTokenPurchase={isSellableTokenPurchase}
        invoiceApplyVisible={invoiceApplyVisible}
        submitInvoiceRequest={submitInvoiceRequest}
        closeInvoiceApplyModal={closeInvoiceApplyModal}
        invoiceSubmitting={invoiceSubmitting}
        invoiceAmountBelowMinimum={invoiceAmountBelowMinimum}
        isMobile={isMobile}
        invoiceForm={invoiceForm}
        handleInvoiceSourceChange={handleInvoiceSourceChange}
        handleInvoiceFormChange={handleInvoiceFormChange}
        removeManualInvoiceTransaction={removeManualInvoiceTransaction}
        updateManualInvoiceTransaction={updateManualInvoiceTransaction}
        addManualInvoiceTransaction={addManualInvoiceTransaction}
        selectedInvoiceOrders={selectedInvoiceOrders}
        invoiceApplySummary={invoiceApplySummary}
        estimatedInvoiceFeeQuota={estimatedInvoiceFeeQuota}
        invoiceFeeInsufficient={invoiceFeeInsufficient}
        userWalletQuota={userWalletQuota}
        eligibleInvoiceOrders={eligibleInvoiceOrders}
        eligibleInvoiceLoading={eligibleInvoiceLoading}
        getInvoiceOrderKey={getInvoiceOrderKey}
        selectedInvoiceOrderKeys={selectedInvoiceOrderKeys}
        setSelectedInvoiceOrderKeys={setSelectedInvoiceOrderKeys}
        buildTableEmpty={buildTableEmpty}
      />

      <InvoiceReviewModal
        t={t}
        invoiceReviewState={invoiceReviewState}
        submitInvoiceReview={submitInvoiceReview}
        closeInvoiceReviewModal={closeInvoiceReviewModal}
        invoiceReviewSubmitting={invoiceReviewSubmitting}
        invoiceReviewForm={invoiceReviewForm}
        setInvoiceReviewForm={setInvoiceReviewForm}
        setInvoiceReviewFile={setInvoiceReviewFile}
        invoiceReviewFile={invoiceReviewFile}
        viewInvoiceDetailBill={viewInvoiceDetailBill}
        setInvoiceReviewDetailBillFile={setInvoiceReviewDetailBillFile}
        invoiceReviewDetailBillFile={invoiceReviewDetailBillFile}
        viewInvoiceServiceConfirmation={viewInvoiceServiceConfirmation}
        setInvoiceReviewServiceConfirmationFile={
          setInvoiceReviewServiceConfirmationFile
        }
        invoiceReviewServiceConfirmationFile={
          invoiceReviewServiceConfirmationFile
        }
      />

      <WithdrawalReviewModal
        t={t}
        reviewState={reviewState}
        submitReviewModal={submitReviewModal}
        closeReviewModal={closeReviewModal}
        reviewSubmitting={reviewSubmitting}
        reviewRemark={reviewRemark}
        setReviewRemark={setReviewRemark}
      />

      <InvoiceResendModal
        t={t}
        isMobile={isMobile}
        invoiceEmailState={invoiceEmailState}
        submitResendInvoiceEmail={submitResendInvoiceEmail}
        closeResendInvoiceEmailModal={closeResendInvoiceEmailModal}
        setInvoiceEmailState={setInvoiceEmailState}
        viewInvoiceDetailBill={viewInvoiceDetailBill}
        viewInvoiceServiceConfirmation={viewInvoiceServiceConfirmation}
      />
    </>
  );
};

export default TopupHistoryModal;
