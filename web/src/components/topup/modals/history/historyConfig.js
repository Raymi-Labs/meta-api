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

import { PAYMENT_STATUS_CONFIG } from '../../../../helpers/paymentRecordView';
import { EPAY_CRYPTO_METHODS } from '../../../../helpers/epayMethods';

const STATUS_CONFIG = PAYMENT_STATUS_CONFIG;
const MIN_INVOICE_AMOUNT_CNY = 20;

const RISK_STATUS_CONFIG = {
  open: { color: 'red', label: '待处理' },
  confirmed: { color: 'green', label: '已确认' },
  reversed: { color: 'orange', label: '已回退' },
  voided: { color: 'grey', label: '已作废' },
};

const RISK_REASON_MAP = {
  manual_review: '人工标记',
  order_not_found: '订单不存在',
  order_status_invalid: '订单状态异常',
  payment_method_mismatch: '支付方式不匹配',
  amount_mismatch: '支付金额不匹配',
  unsupported_order_type: '订单类型不支持',
};

const EMPTY_FILTERS = {
  keyword: '',
  username: '',
  status: '',
  paymentMethod: '',
};

const EMPTY_RISK_FILTERS = {
  keyword: '',
  username: '',
  status: 'open',
  recordType: '',
  reason: '',
};

const EMPTY_WITHDRAWAL_FILTERS = {
  username: '',
  status: '',
};

const STATUS_OPTIONS = [
  { label: '全部状态', value: '' },
  { label: '待支付', value: 'pending' },
  { label: '成功', value: 'success' },
  { label: '已过期', value: 'expired' },
  { label: '已取消', value: 'cancelled' },
];

const PAYMENT_OPTIONS = [
  { label: '全部支付方式', value: '' },
  { label: '钱包', value: 'wallet' },
  { label: '微信', value: 'wxpay' },
  { label: '支付宝', value: 'alipay' },
  ...EPAY_CRYPTO_METHODS.map(({ name, type }) => ({
    label: name,
    value: type,
  })),
  { label: 'Stripe', value: 'stripe' },
  { label: 'Creem', value: 'creem' },
];

const DASHBOARD_PRESET_OPTIONS = [
  { key: 'today', label: '今天' },
  { key: 'week', label: '近7天' },
  { key: 'month', label: '近30天' },
];

const DASHBOARD_RANK_LIMIT_OPTIONS = [
  { label: 'Top 10', value: 10 },
  { label: 'Top 20', value: 20 },
  { label: 'Top 50', value: 50 },
];

const RISK_STATUS_OPTIONS = [
  { label: '全部状态', value: '' },
  { label: '待处理', value: 'open' },
  { label: '已确认', value: 'confirmed' },
  { label: '已回退', value: 'reversed' },
  { label: '已作废', value: 'voided' },
];

const WITHDRAWAL_STATUS_CONFIG = {
  pending: { color: 'orange', label: '待审核' },
  approved: { color: 'green', label: '已通过' },
  rejected: { color: 'red', label: '已驳回' },
};

const WITHDRAWAL_STATUS_OPTIONS = [
  { label: '全部状态', value: '' },
  { label: '待审核', value: 'pending' },
  { label: '已通过', value: 'approved' },
  { label: '已驳回', value: 'rejected' },
];

const INVOICE_STATUS_CONFIG = {
  pending: { color: 'orange', label: '申请中' },
  invoiced: { color: 'green', label: '已开票' },
  rejected: { color: 'red', label: '已驳回' },
};

const INVOICE_SEND_STATUS_CONFIG = {
  pending: { color: 'orange', label: '待发送' },
  sent: { color: 'green', label: '已发送' },
  failed: { color: 'red', label: '发送失败' },
};

const INVOICE_STATUS_OPTIONS = [
  { label: '全部状态', value: '' },
  { label: '待审核', value: 'pending' },
  { label: '已开票', value: 'invoiced' },
  { label: '已驳回', value: 'rejected' },
];

const INVOICE_MANUAL_PAYEE_NAME = '上海曜算智能科技有限公司';
const MAX_MANUAL_INVOICE_ROWS = 50;

const EMPTY_INVOICE_FILTERS = {
  username: '',
  status: '',
};

const RISK_RECORD_TYPE_OPTIONS = [
  { label: '全部订单类型', value: '' },
  { label: '充值订单', value: 'topup' },
  { label: '订阅订单', value: 'subscription' },
];

const RISK_REASON_OPTIONS = [
  { label: '全部原因', value: '' },
  { label: '人工标记', value: 'manual_review' },
  { label: '订单不存在', value: 'order_not_found' },
  { label: '订单状态异常', value: 'order_status_invalid' },
  { label: '支付方式不匹配', value: 'payment_method_mismatch' },
  { label: '支付金额不匹配', value: 'amount_mismatch' },
];

function pickInvoiceStatus(current, next) {
  const priority = { invoiced: 3, pending: 2, rejected: 1 };
  if (!current) return next || '';
  if (!next) return current;
  return (priority[next] || 0) > (priority[current] || 0) ? next : current;
}

function maskAlipayAccount(account) {
  const text = String(account || '');
  if (text.length <= 4) return text ? '****' : '-';
  return `${text.slice(0, 2)}****${text.slice(-2)}`;
}

function createDashboardDateRange(preset) {
  const now = new Date();
  const start = new Date(now);
  start.setMilliseconds(0);

  switch (preset) {
    case 'month':
      start.setDate(start.getDate() - 29);
      start.setHours(0, 0, 0, 0);
      return [start, now];
    case 'week':
      start.setDate(start.getDate() - 6);
      start.setHours(0, 0, 0, 0);
      return [start, now];
    case 'today':
    default:
      start.setHours(0, 0, 0, 0);
      return [start, now];
  }
}

function toTimestampSeconds(value) {
  if (!value) {
    return 0;
  }
  const time = new Date(value).getTime();
  if (!Number.isFinite(time) || time <= 0) {
    return 0;
  }
  return Math.floor(time / 1000);
}

function formatCount(value) {
  const count = Number(value || 0);
  if (!Number.isFinite(count)) {
    return '0';
  }
  return count.toLocaleString();
}

function normalizeDashboardStats(stats) {
  return {
    totals: stats?.totals || { money: 0, order_count: 0 },
    statuses: stats?.statuses || {},
    payment_methods: stats?.payment_methods || {},
  };
}

export {
  STATUS_CONFIG,
  MIN_INVOICE_AMOUNT_CNY,
  RISK_STATUS_CONFIG,
  RISK_REASON_MAP,
  EMPTY_FILTERS,
  EMPTY_RISK_FILTERS,
  EMPTY_WITHDRAWAL_FILTERS,
  STATUS_OPTIONS,
  PAYMENT_OPTIONS,
  DASHBOARD_PRESET_OPTIONS,
  DASHBOARD_RANK_LIMIT_OPTIONS,
  RISK_STATUS_OPTIONS,
  WITHDRAWAL_STATUS_CONFIG,
  WITHDRAWAL_STATUS_OPTIONS,
  INVOICE_STATUS_CONFIG,
  INVOICE_SEND_STATUS_CONFIG,
  INVOICE_STATUS_OPTIONS,
  INVOICE_MANUAL_PAYEE_NAME,
  MAX_MANUAL_INVOICE_ROWS,
  EMPTY_INVOICE_FILTERS,
  RISK_RECORD_TYPE_OPTIONS,
  RISK_REASON_OPTIONS,
  pickInvoiceStatus,
  maskAlipayAccount,
  createDashboardDateRange,
  toTimestampSeconds,
  formatCount,
  normalizeDashboardStats,
};
