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

import React from 'react';
import {
  LocaleConsumer,
  Pagination,
  Select,
  Button,
  Spin,
  Table,
} from '@douyinfe/semi-ui';
import { ChevronDown } from 'lucide-react';

const idKey = (record) => String(record.id);

// 手机和桌面共用列的金额、状态和操作。摘要仅放非交互内容，复制和审核留在展开区。
export default function BillingRecords({
  t,
  list,
  isMobile,
  columns,
  summaryKeys,
  recordKey = idKey,
  empty,
  errorMessage,
}) {
  const { items: records, loading, failed, refresh, pagination } = list;
  if ((loading && (isMobile || !records.length)) || failed) {
    return (
      <BillingListState
        t={t}
        failed={failed}
        errorMessage={errorMessage}
        onRetry={refresh}
      />
    );
  }
  if (!isMobile) {
    return (
      <Table
        columns={columns}
        dataSource={records}
        loading={loading}
        rowKey={recordKey}
        size='small'
        pagination={pagination}
        scroll={{ x: '100%' }}
        empty={empty}
      />
    );
  }
  if (!records.length) return empty;
  const summary = summaryKeys.map((key) =>
    columns.find((column) => column.key === key),
  );
  const details = columns.filter(
    (column) => column.renderSummary || !summaryKeys.includes(column.key),
  );
  const { pageSize, pageSizeOpts, onPageSizeChange, currentPage, total } =
    pagination;
  return (
    <div className='payment-records-mobile'>
      {records.map((record) => {
        const cell = (column) =>
          column.render(record[column.dataIndex], record);
        return (
          <details key={recordKey(record)} data-row-key={recordKey(record)}>
            <summary>
              {summary.map((column) => (
                <span
                  key={column.key}
                  className={`payment-record-${column.key}`}
                >
                  <span
                    className={
                      column.showSummaryLabel
                        ? 'payment-summary-label'
                        : 'sr-only'
                    }
                  >
                    {column.title}：
                  </span>
                  {column.renderSummary
                    ? column.renderSummary(record)
                    : cell(column)}
                </span>
              ))}
              <ChevronDown size={16} aria-hidden='true' />
            </summary>
            <dl>
              {details.map((column) => {
                const value = cell(column);
                return value == null ? null : (
                  <div key={column.key}>
                    <dt>{column.title}</dt>
                    <dd>{value}</dd>
                  </div>
                );
              })}
            </dl>
          </details>
        );
      })}
      <div className='payment-records-pager'>
        <LocaleConsumer componentName='Pagination'>
          {(locale) => (
            <Select
              aria-label={locale.pageSize.replace(
                '${pageSize}',
                String(pageSize),
              )}
              value={pageSize}
              onChange={onPageSizeChange}
              optionList={pageSizeOpts.map((size) => ({
                value: size,
                label: locale.pageSize.replace('${pageSize}', String(size)),
              }))}
            />
          )}
        </LocaleConsumer>
        <Pagination
          size='small'
          currentPage={currentPage}
          pageSize={pageSize}
          total={total}
          onPageChange={pagination.onPageChange}
        />
      </div>
    </div>
  );
}

export function BillingListState({ t, failed, errorMessage, onRetry }) {
  if (failed)
    return (
      <div className='payment-records-state' role='alert'>
        {errorMessage}
        <Button onClick={onRetry}>{t('重试')}</Button>
      </div>
    );
  return (
    <div
      className='payment-records-state'
      role='status'
      aria-label={t('加载中')}
    >
      <Spin />
    </div>
  );
}
