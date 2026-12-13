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

import { useCallback, useEffect, useRef, useState } from 'react';
import { API } from '../../../../helpers';
import { usePaginatedList } from '../../../../hooks/common/usePaginatedList';

const emptyItems = [];

// 每个页签持有自己的查询和结果。离开时保留筛选和页码，不保留可操作的旧行。
export default function useBillingList({
  active,
  path,
  initialFilters,
  admin = false,
  includeInvoiceStatus = false,
}) {
  const {
    activePage,
    setActivePage,
    pageSize,
    setPageSize,
    loading,
    setLoading,
    requestCounter,
  } = usePaginatedList(10);
  const [filters, setFilters] = useState(initialFilters);
  const [appliedFilters, setAppliedFilters] = useState(initialFilters);
  const [result, setResult] = useState(null);
  const [failed, setFailed] = useState(false);
  const activeLoad = useRef(null);
  const refresh = useCallback(() => activeLoad.current?.(), []);

  useEffect(() => {
    if (!active) return;
    const params = new URLSearchParams({
      p: String(activePage),
      page_size: String(pageSize),
    });
    const { keyword, status, username, paymentMethod, recordType, reason } =
      appliedFilters;
    if (includeInvoiceStatus) params.set('include_invoice_status', '1');
    if (keyword) params.set('keyword', keyword);
    if (status) params.set('status', status);
    if (paymentMethod) params.set('payment_method', paymentMethod);
    if (admin && username) params.set('username', username);
    if (recordType) params.set('record_type', recordType);
    if (reason) params.set('reason', reason);

    const load = async () => {
      const id = ++requestCounter.current;
      setLoading(true);
      setFailed(false);
      try {
        const res = await API.get(`${path}?${params}`, {
          disableDuplicate: true,
          skipErrorHandler: true,
        });
        if (id !== requestCounter.current) return;
        if (res.data?.success) setResult(res.data.data);
        else setFailed(true);
      } catch {
        if (id === requestCounter.current) setFailed(true);
      } finally {
        if (id === requestCounter.current) setLoading(false);
      }
    };
    activeLoad.current = load;
    load();
    return () => {
      activeLoad.current = null;
      requestCounter.current++;
      setLoading(true);
      setResult(null);
    };
  }, [
    active,
    path,
    activePage,
    pageSize,
    admin,
    includeInvoiceStatus,
    appliedFilters,
    requestCounter,
    setLoading,
  ]);

  const applyFilters = (next = filters) => {
    setActivePage(1);
    const applied = { ...next };
    if (applied.keyword) applied.keyword = applied.keyword.trim();
    if (applied.username) applied.username = applied.username.trim();
    setAppliedFilters(applied);
  };
  const replaceFilters = (next) => {
    setFilters(next);
    applyFilters(next);
  };
  return {
    filters,
    appliedFilters,
    applyFilters,
    handleFilterChange: (key, value) =>
      setFilters((prev) => ({ ...prev, [key]: value || '' })),
    resetFilters: () => replaceFilters(initialFilters),
    removeFilter: (key) => replaceFilters({ ...filters, [key]: '' }),
    filterByUsername: (username) => {
      if (admin && username) replaceFilters({ ...filters, username });
    },
    loading,
    failed,
    refresh,
    items: result?.items || emptyItems,
    pagination: {
      currentPage: activePage,
      pageSize,
      total: result?.total || 0,
      showSizeChanger: true,
      pageSizeOpts: [10, 20, 50, 100],
      onPageChange: setActivePage,
      onPageSizeChange: (size) => {
        setPageSize(size);
        setActivePage(1);
      },
    },
  };
}
