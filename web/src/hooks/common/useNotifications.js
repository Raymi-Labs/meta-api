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

import { useState, useEffect, useMemo, useCallback, useRef } from 'react';
import { API } from '../../helpers/apiCore';
import {
  ADMIN_MODULE_PERMISSIONS,
  ADMIN_PERMISSIONS,
  hasAdminPerm,
  hasAnyAdminPerm,
} from '../../helpers/adminPermissions';
import {
  getAnnouncementKey,
  getReadAnnouncementKeys,
  markAnnouncementKeysRead,
  markNoticeContentRead,
  normalizeAnnouncements,
  subscribeNoticeReadState,
} from '../../helpers/noticeReadState';

export const TICKET_QUEUE_CHANGED = 'ticket-queue-changed';

export const useNotifications = (statusState, userState) => {
  const [noticeVisible, setNoticeVisible] = useState(false);
  const [announcementUnread, setAnnouncementUnread] = useState(0);
  const [pendingWithdrawals, setPendingWithdrawals] = useState([]);
  const [pendingWithdrawalCount, setPendingWithdrawalCount] = useState(0);
  const [pendingInvoices, setPendingInvoices] = useState([]);
  const [pendingInvoiceCount, setPendingInvoiceCount] = useState(0);
  const [ticketUnread, setTicketUnread] = useState(0);
  // Standalone pages pass a null state to disable staff polling; never fall
  // back to the localStorage user in that case.
  const currentUser = userState?.user ?? null;
  const userID = currentUser?.id;
  const canViewStaffQueues = hasAnyAdminPerm(
    ADMIN_MODULE_PERMISSIONS.ticketAdmin,
    currentUser,
  );
  const canViewBilling = hasAdminPerm(
    ADMIN_PERMISSIONS.BILLING_READ,
    currentUser,
  );
  const admin = canViewStaffQueues || canViewBilling;
  const ticketRequest = useRef(0);
  const ticketAbort = useRef(null);
  const identity = `${userID || ''}:${canViewStaffQueues}:${canViewBilling}`;
  const currentIdentity = useRef(identity);
  currentIdentity.current = identity;
  const [staffCounts, setStaffCounts] = useState(null);
  const currentStaffCounts =
    canViewStaffQueues && staffCounts?.identity === identity
      ? staffCounts
      : null;
  // staffTicketUnread 保持“工单未读”原义；供货商申请与客户端反馈待办单独计数。
  const staffTicketUnread = currentStaffCounts?.unread || 0;
  const staffTicketPendingCount = currentStaffCounts?.pending || 0;
  const partnerPendingCount = currentStaffCounts?.partnerPending || 0;
  const desktopFeedbackPendingCount =
    currentStaffCounts?.desktopFeedbackPending || 0;

  const announcements = useMemo(
    () =>
      statusState?.status?.announcements_enabled === false
        ? []
        : normalizeAnnouncements(statusState?.status?.announcements),
    [
      statusState?.status?.announcements,
      statusState?.status?.announcements_enabled,
    ],
  );

  const fetchPendingWithdrawals = async () => {
    if (!canViewBilling) {
      setPendingWithdrawals([]);
      setPendingWithdrawalCount(0);
      return;
    }
    try {
      const res = await API.get(
        '/api/user/aff-withdrawals?status=pending&p=1&page_size=5',
      );
      if (res?.data?.success) {
        const data = res.data.data || {};
        setPendingWithdrawals(Array.isArray(data.items) ? data.items : []);
        setPendingWithdrawalCount(Number(data.total) || 0);
      }
    } catch (_) {
      // silent: keep previous value to avoid badge flicker
    }
  };

  const fetchPendingInvoices = async () => {
    if (!canViewBilling) {
      setPendingInvoices([]);
      setPendingInvoiceCount(0);
      return;
    }
    try {
      const res = await API.get(
        '/api/user/invoices?status=pending&p=1&page_size=5',
      );
      if (res?.data?.success) {
        const data = res.data.data || {};
        setPendingInvoices(Array.isArray(data.items) ? data.items : []);
        setPendingInvoiceCount(Number(data.total) || 0);
      }
    } catch (_) {
      // silent: keep previous value to avoid badge flicker
    }
  };

  const getUnreadKeys = useCallback(() => {
    const readSet = new Set(getReadAnnouncementKeys());
    return announcements
      .filter((a) => !readSet.has(getAnnouncementKey(a)))
      .map(getAnnouncementKey);
  }, [announcements]);

  const fetchTicketUnread = async () => {
    if (!userID) return;
    ticketAbort.current?.abort();
    const controller = new AbortController();
    ticketAbort.current = controller;
    const request = ++ticketRequest.current;
    const isCurrent = () =>
      request === ticketRequest.current && currentIdentity.current === identity;
    const config = {
      skipErrorHandler: true,
      skipGlobalLoading: true,
      disableDuplicate: true,
      signal: controller.signal,
      headers: { 'New-API-User': userID },
    };
    const readCount = async (path, apply) => {
      try {
        const res = await API.get(path, config);
        if (isCurrent() && res.data?.success) apply(res.data.data);
      } catch (_) {
        // Keep the current account's last value on a transient failure.
      }
    };
    const userRequest = readCount('/api/ticket/unread', (data) =>
      setTicketUnread(Number(data?.count) || 0),
    );
    if (canViewStaffQueues) {
      await readCount('/api/admin/ticket/unread', (data) =>
        setStaffCounts({
          identity,
          unread: Number(data?.count) || 0,
          pending: Number(data?.pending_count) || 0,
          partnerPending: Number(data?.partner_pending_count) || 0,
          desktopFeedbackPending:
            Number(data?.desktop_feedback_pending_count) || 0,
        }),
      );
    }
    await userRequest;
  };

  // Effects
  useEffect(() => {
    const update = () => setAnnouncementUnread(getUnreadKeys().length);
    const unsubscribe = subscribeNoticeReadState(update);
    update();
    return unsubscribe;
  }, [getUnreadKeys]);

  useEffect(() => {
    fetchPendingWithdrawals();
    fetchPendingInvoices();
  }, [canViewBilling]);

  useEffect(() => {
    setTicketUnread(0);
    setStaffCounts(null);
    fetchTicketUnread();
    if (!userID) return;
    window.addEventListener(TICKET_QUEUE_CHANGED, fetchTicketUnread);
    const timer = setInterval(fetchTicketUnread, 60000);
    return () => {
      ticketRequest.current += 1;
      ticketAbort.current?.abort();
      window.removeEventListener(TICKET_QUEUE_CHANGED, fetchTicketUnread);
      clearInterval(timer);
    };
  }, [userID, canViewStaffQueues]);

  // 操作函数
  const handleNoticeOpen = () => {
    fetchTicketUnread();
    fetchPendingWithdrawals();
    fetchPendingInvoices();
    setNoticeVisible(true);
  };

  const handleNoticeClose = (viewed) => {
    setNoticeVisible(false);
    markAnnouncementKeysRead(viewed?.announcementKeys);
    markNoticeContentRead(viewed?.content);
  };

  return {
    noticeVisible,
    unreadCount:
      announcementUnread +
      ticketUnread +
      staffTicketUnread +
      (canViewStaffQueues
        ? partnerPendingCount + desktopFeedbackPendingCount
        : 0) +
      (canViewBilling ? pendingWithdrawalCount + pendingInvoiceCount : 0),
    announcementUnread,
    ticketUnread,
    staffTicketUnread,
    staffTicketPendingCount,
    partnerPendingCount,
    desktopFeedbackPendingCount,
    hasPendingStaffTickets: Boolean(
      currentStaffCounts &&
        (currentStaffCounts.pending > 0 ||
          currentStaffCounts.partnerPending > 0 ||
          currentStaffCounts.desktopFeedbackPending > 0),
    ),
    pendingWithdrawalCount,
    pendingWithdrawals,
    pendingInvoiceCount,
    pendingInvoices,
    isAdminUser: admin,
    canViewStaffQueues,
    canViewBilling,
    announcements,
    handleNoticeOpen,
    handleNoticeClose,
    getUnreadKeys,
  };
};
