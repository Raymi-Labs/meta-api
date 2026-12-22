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

export const DEFAULT_INVOICE_CONTENT_OPTIONS = Object.freeze([
  '*生产生活服务*技术服务费',
  '*生产生活服务*信息技术服务费',
  '*生产生活服务*软件服务费',
]);

export const MAX_INVOICE_CONTENT_RUNES = 128;
export const MAX_INVOICE_CONTENT_OPTIONS = 50;
export const MAX_TICKET_DESIRED_CATEGORY_RUNES = 128;
export const MAX_TICKET_SCENARIO_RUNES = 4000;
export const MAX_TICKET_SUBJECT_RUNES = 100;
export const MAX_TICKET_BODY_RUNES = 5000;

const CONTROL_CHAR_REGEX = /[\u0000-\u001F\u007F-\u009F]/;
const CONTROL_CHAR_GLOBAL_REGEX = /[\u0000-\u001F\u007F-\u009F]/g;
const BODY_DISALLOWED_CONTROL_CHAR_GLOBAL_REGEX =
  /[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F-\u009F]/g;
const GO_SPACE_CHAR_CLASS =
  '\\t\\n\\v\\f\\r \\u0085\\u00A0\\u1680\\u2000-\\u200A\\u2028\\u2029\\u202F\\u205F\\u3000';
const GO_LEADING_TRAILING_SPACE_REGEX = new RegExp(
  `^[${GO_SPACE_CHAR_CLASS}]+|[${GO_SPACE_CHAR_CLASS}]+$`,
  'g',
);

export function trimGoSpace(value) {
  return String(value ?? '').replace(GO_LEADING_TRAILING_SPACE_REGEX, '');
}

export function sliceRunes(value, max) {
  const limit = Number(max);
  if (!Number.isFinite(limit) || limit <= 0) {
    return '';
  }
  const runes = Array.from(String(value ?? ''));
  if (runes.length <= limit) {
    return runes.join('');
  }
  return runes.slice(0, limit).join('');
}

export function sanitizeSingleLine(value) {
  return trimGoSpace(
    String(value ?? '')
      .replace(/[\r\n\t]+/g, ' ')
      .replace(CONTROL_CHAR_GLOBAL_REGEX, ''),
  );
}

export function sanitizeMultiLineBody(value) {
  return trimGoSpace(
    String(value ?? '')
      .replace(/\r\n?/g, '\n')
      .replace(BODY_DISALLOWED_CONTROL_CHAR_GLOBAL_REGEX, ''),
  );
}

export function normalizeInvoiceContentOptions(raw) {
  const seen = new Set();
  const options = [];

  if (Array.isArray(raw)) {
    for (const entry of raw) {
      if (typeof entry !== 'string' || entry.length === 0 || seen.has(entry)) {
        continue;
      }
      seen.add(entry);
      options.push(entry);
    }
    return options.length > 0 ? options : [...DEFAULT_INVOICE_CONTENT_OPTIONS];
  }

  if (typeof raw === 'string') {
    const lines = raw.replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n');
    for (const line of lines) {
      const item = trimGoSpace(line);
      if (!item || seen.has(item)) {
        continue;
      }
      seen.add(item);
      options.push(item);
    }
  }

  return options.length > 0 ? options : [...DEFAULT_INVOICE_CONTENT_OPTIONS];
}

export function parseInvoiceContentOptionsForSave(raw) {
  if (typeof raw !== 'string') {
    return {
      options: [],
      canonicalText: '',
      error: '开票类目至少需要保留 1 项',
    };
  }
  const normalized = raw.replace(/\r\n/g, '\n').replace(/\r/g, '\n');
  const seen = new Set();
  const options = [];

  for (const line of normalized.split('\n')) {
    const item = trimGoSpace(line);
    if (!item || seen.has(item)) {
      continue;
    }
    if (CONTROL_CHAR_REGEX.test(item)) {
      return {
        options: [],
        canonicalText: '',
        error: '开票类目不能包含控制字符',
      };
    }
    if (Array.from(item).length > MAX_INVOICE_CONTENT_RUNES) {
      return {
        options: [],
        canonicalText: '',
        error: '单个开票类目不能超过 128 个字符',
      };
    }
    seen.add(item);
    options.push(item);
  }

  if (options.length > MAX_INVOICE_CONTENT_OPTIONS) {
    return {
      options: [],
      canonicalText: '',
      error: '开票类目最多配置 50 项',
    };
  }

  if (options.length === 0) {
    return {
      options: [],
      canonicalText: '',
      error: '开票类目至少需要保留 1 项',
    };
  }

  return {
    options,
    canonicalText: options.join('\n'),
    error: '',
  };
}

export function buildInvoiceCategoryTicketPayload({
  desiredCategory,
  scenarioDescription,
  invoiceForm = {},
  selectedOrderCount = 0,
  totalMoneyText = '',
  invoiceTypeLabel = '',
  titleTypeLabel = '',
  sourceTypeLabel = '',
} = {}) {
  const cleanDesired = sliceRunes(
    sanitizeSingleLine(desiredCategory),
    MAX_TICKET_DESIRED_CATEGORY_RUNES,
  );
  const cleanScenario = sliceRunes(
    sanitizeMultiLineBody(scenarioDescription),
    MAX_TICKET_SCENARIO_RUNES,
  );
  const subject = sliceRunes(
    sanitizeSingleLine(`【新增开票类目申请】${cleanDesired}`),
    MAX_TICKET_SUBJECT_RUNES,
  );

  const resolvedInvoiceType =
    sanitizeSingleLine(invoiceTypeLabel) ||
    (invoiceForm?.invoiceType === 'special' ? '专票' : '普票');
  const resolvedTitleType =
    sanitizeSingleLine(titleTypeLabel) ||
    (invoiceForm?.titleType === 'personal' ? '个人' : '企业');
  const resolvedTitle = sanitizeSingleLine(invoiceForm?.title) || '（未填写）';
  const resolvedCurrentContent =
    sanitizeSingleLine(invoiceForm?.invoiceContent) || '（未选择）';
  const resolvedSourceType =
    sanitizeSingleLine(sourceTypeLabel) ||
    (invoiceForm?.sourceType === 'manual_transfer' ? '转账' : '平台订单');
  const resolvedCount = Math.max(0, Number(selectedOrderCount) || 0);
  const resolvedMoney = sanitizeSingleLine(totalMoneyText) || '¥0.00';

  const rawBody = [
    '【期望开票类目】',
    cleanDesired || '-',
    '',
    '【报销/使用场景说明】',
    cleanScenario || '-',
    '',
    '【当前发票草稿上下文】',
    `- 发票类型：${resolvedInvoiceType}`,
    `- 抬头类型：${resolvedTitleType}`,
    `- 发票抬头：${resolvedTitle}`,
    `- 当前已选类目：${resolvedCurrentContent}`,
    `- 凭证来源：${resolvedSourceType}`,
    `- 已选笔数与金额：${resolvedCount} 笔 / ${resolvedMoney}`,
  ].join('\n');

  const body = sliceRunes(
    sanitizeMultiLineBody(rawBody),
    MAX_TICKET_BODY_RUNES,
  );

  return {
    category: 'invoice',
    subject,
    body,
  };
}
