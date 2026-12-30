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

import React, {
  lazy,
  Suspense,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  useRef,
} from 'react';
import { useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Table,
  Button,
  Tag,
  Typography,
  Space,
  Select,
  Empty,
  Spin,
  Tabs,
  TabPane,
} from '@douyinfe/semi-ui';
import { API } from '../../helpers/apiCore';
import { showError } from '../../helpers/toast';
import { IconRefresh } from '@douyinfe/semi-icons';
import { TICKET_QUEUE_CHANGED } from '../../hooks/common/useNotifications';
import { UserContext } from '../../context/User';
import {
  ADMIN_PERMISSIONS,
  hasAdminPerm,
  hasAnyAdminPerm,
} from '../../helpers/adminPermissions';
import { getStoredUser } from '../../helpers/storage';
import TicketAdminDetail from './TicketAdminDetail';
import '../PartnerApply/partner-apply.css';

const PartnerApplicationAdmin = lazy(() => import('./PartnerApplicationAdmin'));
const DesktopFeedback = lazy(() => import('../DesktopFeedback'));

export const TICKET_ADMIN_TABS = ['tickets', 'partner', 'desktop-feedback'];

export const resolveTicketAdminTab = (value) =>
  TICKET_ADMIN_TABS.includes(value) ? value : 'tickets';

const positiveId = (value) => {
  const id = Number(value);
  return Number.isInteger(id) && id > 0 ? id : null;
};

const formatCount = (count) => (count > 99 ? '99+' : String(count));

const { Text } = Typography;

const STATUS_COLORS = {
  open: 'blue',
  in_progress: 'cyan',
  waiting_user: 'orange',
  resolved: 'green',
  closed: 'grey',
};

const STATUS_LABELS = {
  open: '待处理',
  in_progress: '处理中',
  waiting_user: '等待回复',
  resolved: '已解决',
  closed: '已关闭',
};

const CATEGORY_LABELS = {
  billing: '计费问题',
  api: '接口问题',
  account: '账号问题',
  invoice: '发票问题',
  enterprise: '企业功能',
  appeal: '申诉',
  other: '其他问题',
};

function TicketQueue({ initialId, onIdChange, onOpenFeedback }) {
  const { t, i18n } = useTranslation();
  const [statuses, setStatuses] = useState([
    'open',
    'in_progress',
    'waiting_user',
  ]);
  const [tickets, setTickets] = useState([]);
  const listRequest = useRef(0);
  const [loading, setLoading] = useState(true);
  const [selectedTicketId, setSelectedTicketIdState] = useState(
    positiveId(initialId),
  );
  const setSelectedTicketId = (id) => {
    setSelectedTicketIdState(id);
    onIdChange?.(id);
  };
  // 站内跳转到另一条工单深链时切换详情；自身回写的 id 与当前选择一致，不重复打开。
  useEffect(() => {
    const id = positiveId(initialId);
    if (id)
      setSelectedTicketIdState((current) => (current === id ? current : id));
  }, [initialId]);
  const [pagination, setPagination] = useState({
    currentPage: 1,
    pageSize: 20,
    total: 0,
  });

  const loadTickets = async (page = 1) => {
    const request = ++listRequest.current;
    try {
      setLoading(true);
      const res = await API.get('/api/admin/ticket', {
        disableDuplicate: true,
        skipErrorHandler: true,
        params: {
          page,
          page_size: pagination.pageSize,
          status: statuses.join(','),
        },
      });
      if (request !== listRequest.current) return;
      if (res.data.success) {
        setTickets(res.data.data.tickets || []);
        setPagination({
          ...pagination,
          currentPage: page,
          total: res.data.data.total || 0,
        });
      } else {
        showError(res.data.message);
      }
    } catch (error) {
      if (request === listRequest.current) showError(error.message);
    } finally {
      if (request === listRequest.current) setLoading(false);
    }
  };

  useEffect(() => {
    loadTickets(1);
    return () => {
      listRequest.current += 1;
    };
  }, [statuses]);

  const handlePageChange = (page) => {
    loadTickets(page);
  };

  const columns = [
    {
      title: 'ID',
      dataIndex: 'id',
      width: 80,
    },
    {
      title: t('标题'),
      dataIndex: 'subject',
      render: (text, record) => (
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <Text
            link
            onClick={() => setSelectedTicketId(record.id)}
            style={{ flex: 1 }}
          >
            {text}
          </Text>
          {record.staff_unread && (
            <Tag color='red' size='small'>
              {t('新消息')}
            </Tag>
          )}
        </div>
      ),
    },
    {
      title: t('用户ID'),
      dataIndex: 'user_id',
      width: 100,
    },
    {
      title: t('分类'),
      dataIndex: 'category',
      width: 120,
      render: (category) => {
        const isAppeal = category === 'appeal';
        return (
          <Tag color={isAppeal ? 'red' : 'blue'}>
            {t(CATEGORY_LABELS[category] || category)}
          </Tag>
        );
      },
    },
    {
      title: t('状态'),
      dataIndex: 'status',
      width: 120,
      render: (status) => (
        <Tag color={STATUS_COLORS[status] || 'grey'}>
          {t(STATUS_LABELS[status] || status)}
        </Tag>
      ),
    },
    {
      title: t('指派人'),
      dataIndex: 'assignee',
      width: 100,
      render: (assignee) => (assignee ? `#${assignee}` : '-'),
    },
    {
      title: t('创建时间'),
      dataIndex: 'created_at',
      width: 180,
      render: (timestamp) =>
        new Date(timestamp * 1000).toLocaleString(
          i18n.resolvedLanguage || i18n.language,
        ),
    },
  ];

  return (
    <>
      <div className='ticket-toolbar'>
        <Space wrap>
          <Select
            multiple
            showClear
            aria-label={t('状态')}
            placeholder={t('全部')}
            value={statuses}
            onChange={setStatuses}
            style={{ width: 280, maxWidth: '60vw' }}
            optionList={Object.entries(STATUS_LABELS).map(([value, label]) => ({
              value,
              label: t(label),
            }))}
          />
          <Button
            icon={<IconRefresh />}
            onClick={() => loadTickets(pagination.currentPage)}
          >
            {t('刷新')}
          </Button>
        </Space>
      </div>

      <Table
        scroll={{ x: 'max-content' }}
        columns={columns}
        dataSource={tickets}
        pagination={{
          currentPage: pagination.currentPage,
          pageSize: pagination.pageSize,
          total: pagination.total,
          onPageChange: handlePageChange,
        }}
        loading={loading}
        empty={<Empty description={t('暂无工单')} />}
      />

      {selectedTicketId && (
        <TicketAdminDetail
          key={selectedTicketId}
          ticketId={selectedTicketId}
          onClose={() => setSelectedTicketId(null)}
          onUpdate={() => loadTickets(pagination.currentPage)}
          onOpenFeedback={onOpenFeedback}
        />
      )}
    </>
  );
}

// 管理端统一工作台：工单、供货商申请与客户端反馈共用一个侧栏入口与一次计数查询。
function TicketAdmin() {
  const { t } = useTranslation();
  const [userState] = useContext(UserContext);
  const currentUser = userState?.user || getStoredUser();
  const allowedTabs = useMemo(() => {
    const tabs = [];
    if (
      hasAnyAdminPerm(
        [ADMIN_PERMISSIONS.TICKET_READ, ADMIN_PERMISSIONS.TICKET_WRITE],
        currentUser,
      )
    ) {
      tabs.push('tickets');
    }
    if (hasAdminPerm(ADMIN_PERMISSIONS.PARTNER_APPLY_MANAGE, currentUser)) {
      tabs.push('partner');
    }
    if (hasAdminPerm(ADMIN_PERMISSIONS.DESKTOP_FEEDBACK_MANAGE, currentUser)) {
      tabs.push('desktop-feedback');
    }
    return tabs;
  }, [currentUser]);
  const [params, setParams] = useSearchParams();
  const requestedTab = resolveTicketAdminTab(params.get('tab'));
  const tab = allowedTabs.includes(requestedTab)
    ? requestedTab
    : allowedTabs[0] || 'tickets';
  const initialId = positiveId(params.get('id'));
  const [counts, setCounts] = useState(null);
  const countRequest = useRef(0);

  const loadCounts = useCallback(async () => {
    const request = ++countRequest.current;
    try {
      const res = await API.get('/api/admin/ticket/unread', {
        disableDuplicate: true,
        skipErrorHandler: true,
        skipGlobalLoading: true,
      });
      if (request !== countRequest.current || !res?.data?.success) return;
      const data = res.data.data || {};
      setCounts({
        tickets: Number(data.pending_count) || 0,
        partner: Number(data.partner_pending_count) || 0,
        'desktop-feedback': Number(data.desktop_feedback_pending_count) || 0,
      });
    } catch (_) {
      // 计数失败不影响列表处理，保留上次结果。
    }
  }, []);

  useEffect(() => {
    void loadCounts();
    window.addEventListener(TICKET_QUEUE_CHANGED, loadCounts);
    return () => {
      countRequest.current += 1;
      window.removeEventListener(TICKET_QUEUE_CHANGED, loadCounts);
    };
  }, [loadCounts]);

  const changeTab = (next) => {
    if (next === tab) return;
    setParams(
      (current) => {
        const updated = new URLSearchParams(current);
        updated.set('tab', next);
        updated.delete('id');
        return updated;
      },
      { replace: false },
    );
  };

  const syncId = useCallback(
    (id) => {
      setParams(
        (current) => {
          const updated = new URLSearchParams(current);
          if (id) updated.set('id', String(id));
          else updated.delete('id');
          if (updated.toString() === current.toString()) return current;
          return updated;
        },
        { replace: true },
      );
    },
    [setParams],
  );

  const openTicket = useCallback(
    (ticketId) => {
      const id = positiveId(ticketId);
      if (!id || !allowedTabs.includes('tickets')) return;
      setParams(
        (current) => {
          const updated = new URLSearchParams(current);
          updated.set('tab', 'tickets');
          updated.set('id', String(id));
          return updated;
        },
        { replace: false },
      );
    },
    [allowedTabs, setParams],
  );

  const openFeedback = useCallback(
    (feedbackId) => {
      const id = positiveId(feedbackId);
      if (!id || !allowedTabs.includes('desktop-feedback')) return;
      setParams(
        (current) => {
          const updated = new URLSearchParams(current);
          updated.set('tab', 'desktop-feedback');
          updated.set('id', String(id));
          return updated;
        },
        { replace: false },
      );
    },
    [allowedTabs, setParams],
  );

  const tabLabel = (key, label) => {
    const count = counts?.[key] || 0;
    return (
      <span className='ticket-workbench-tab'>
        {label}
        {count > 0 && (
          <span
            className='ticket-workbench-count'
            aria-label={t('待处理 {{count}} 条', { count })}
          >
            {formatCount(count)}
          </span>
        )}
      </span>
    );
  };

  return (
    <div className='ticket-page'>
      <section className='ticket-panel'>
        <div className='ticket-workbench-head'>
          <h1>{t('工单管理')}</h1>
        </div>
        <Tabs
          className='ticket-workbench-tabs'
          type='line'
          activeKey={tab}
          onChange={changeTab}
          lazyRender
          keepDOM={false}
        >
          {allowedTabs.includes('tickets') && (
            <TabPane itemKey='tickets' tab={tabLabel('tickets', t('工单'))} />
          )}
          {allowedTabs.includes('partner') && (
            <TabPane
              itemKey='partner'
              tab={tabLabel('partner', t('供货商申请'))}
            />
          )}
          {allowedTabs.includes('desktop-feedback') && (
            <TabPane
              itemKey='desktop-feedback'
              tab={tabLabel('desktop-feedback', t('客户端反馈'))}
            />
          )}
        </Tabs>
        {/* 仅挂载当前页签，避免非激活列表请求或干扰页面选择器；key 让深链切换时重新挂载。 */}
        {tab === 'tickets' && (
          <TicketQueue
            key='tickets'
            initialId={initialId}
            onIdChange={syncId}
            onOpenFeedback={
              allowedTabs.includes('desktop-feedback')
                ? openFeedback
                : undefined
            }
          />
        )}
        {tab !== 'tickets' && (
          <Suspense
            fallback={
              <div className='partner-apply-history-state'>
                <Spin />
              </div>
            }
          >
            {tab === 'partner' && (
              <PartnerApplicationAdmin
                key='partner'
                initialId={initialId}
                onIdChange={syncId}
              />
            )}
            {tab === 'desktop-feedback' && (
              <DesktopFeedback
                key='desktop-feedback'
                embedded
                initialId={initialId}
                onIdChange={syncId}
                onOpenTicket={
                  allowedTabs.includes('tickets') ? openTicket : undefined
                }
              />
            )}
          </Suspense>
        )}
      </section>
    </div>
  );
}

export default TicketAdmin;
