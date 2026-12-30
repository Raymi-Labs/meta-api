import React, {
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Banner,
  Button,
  Card,
  Input,
  Modal,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { IconRefresh } from '@douyinfe/semi-icons';
import { UserContext } from '../../context/User';
import {
  ADMIN_PERMISSIONS,
  hasAdminPerm,
  hasAnyAdminPerm,
} from '../../helpers/adminPermissions';
import { API } from '../../helpers/apiCore';
import { getStoredUser } from '../../helpers/storage';
import { showError, showSuccess } from '../../helpers/toast';
import { TICKET_QUEUE_CHANGED } from '../../hooks/common/useNotifications';

const timeText = (value) =>
  value ? new Date(value * 1000).toLocaleString() : '-';

export const feedbackQuery = (page, filters) => {
  const params = new URLSearchParams({ p: String(page), page_size: '20' });
  for (const [key, value] of Object.entries(filters)) {
    if (String(value).trim()) params.set(key, String(value).trim());
  }
  return `/api/desktop-feedback/?${params}`;
};

// embedded：嵌入「工单管理 → 客户端反馈」页签时去掉外层卡片与标题；
// initialId/onIdChange 与工作台 ?id= 深链双向同步。
export default function DesktopFeedback({
  embedded = false,
  initialId,
  onIdChange,
  onOpenTicket,
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [userState] = useContext(UserContext);
  const currentUser = userState?.user || getStoredUser();
  const canWriteTicket = hasAdminPerm(
    ADMIN_PERMISSIONS.TICKET_WRITE,
    currentUser,
  );
  const canReadTicket = hasAnyAdminPerm(
    [ADMIN_PERMISSIONS.TICKET_READ, ADMIN_PERMISSIONS.TICKET_WRITE],
    currentUser,
  );
  const [filters, setFilters] = useState({
    status: '',
    platform: '',
    appVersion: '',
    userId: '',
  });
  const [appliedFilters, setAppliedFilters] = useState(filters);
  const [page, setPage] = useState(1);
  const [rows, setRows] = useState([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [selectedId, setSelectedId] = useState(null);
  const [detail, setDetail] = useState(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState('');
  const [nextStatus, setNextStatus] = useState('pending');
  const [saving, setSaving] = useState(false);
  const [creatingTicketId, setCreatingTicketId] = useState(null);
  const busy = saving || creatingTicketId !== null;
  const listGeneration = useRef(0);
  const detailGeneration = useRef(0);
  const openedId = useRef(null);
  const statuses = [
    { value: 'pending', label: t('待处理'), color: 'amber' },
    { value: 'in_progress', label: t('处理中'), color: 'blue' },
    { value: 'resolved', label: t('已解决'), color: 'green' },
  ];
  const platforms = ['macos', 'windows', 'linux', 'unknown'];
  const statusTag = (value) => {
    const item = statuses.find((item) => item.value === value);
    return <Tag color={item?.color}>{item?.label || value}</Tag>;
  };

  const load = useCallback(async () => {
    const generation = ++listGeneration.current;
    setLoading(true);
    setError('');
    try {
      const response = await API.get(feedbackQuery(page, appliedFilters));
      if (generation !== listGeneration.current) return;
      if (!response.data?.success)
        throw new Error(response.data?.message || t('加载失败'));
      setRows(response.data.data.items);
      setTotal(response.data.data.total);
    } catch (failure) {
      if (generation !== listGeneration.current) return;
      setRows([]);
      setTotal(0);
      setError(
        failure?.response?.data?.message || failure.message || t('加载失败'),
      );
    } finally {
      if (generation === listGeneration.current) setLoading(false);
    }
  }, [page, appliedFilters, t]);

  useEffect(() => {
    void load();
    return () => {
      listGeneration.current += 1;
    };
  }, [load]);

  const openDetail = async (id) => {
    openedId.current = id;
    onIdChange?.(id);
    const generation = ++detailGeneration.current;
    setSelectedId(id);
    setDetail(null);
    setDetailError('');
    setDetailLoading(true);
    try {
      const response = await API.get(`/api/desktop-feedback/${id}`);
      if (generation !== detailGeneration.current) return;
      if (!response.data?.success)
        throw new Error(response.data?.message || t('加载失败'));
      setDetail(response.data.data);
      setNextStatus(response.data.data.status);
    } catch (failure) {
      if (generation === detailGeneration.current)
        setDetailError(
          failure?.response?.data?.message || failure.message || t('加载失败'),
        );
    } finally {
      if (generation === detailGeneration.current) setDetailLoading(false);
    }
  };

  const closeDetail = () => {
    if (busy) return;
    detailGeneration.current += 1;
    openedId.current = null;
    setSelectedId(null);
    setDetail(null);
    onIdChange?.(null);
  };

  // 深链 id 变化（挂载或站内跳转到另一条）时打开对应详情；自身回写的 id 不重复请求。
  useEffect(() => {
    const id = Number(initialId);
    if (id > 0 && id !== openedId.current) void openDetail(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialId]);

  useEffect(
    () => () => {
      detailGeneration.current += 1;
    },
    [],
  );

  const openTicket = (ticketId) => {
    const id = Number(ticketId);
    if (!Number.isInteger(id) || id <= 0 || !canReadTicket) return;
    if (onOpenTicket) {
      onOpenTicket(id);
    } else {
      navigate(`/console/ticket-admin?tab=tickets&id=${id}`);
    }
  };

  const createTicket = async (feedbackId, fromDetail = false) => {
    if (!feedbackId || !canWriteTicket || busy) return;
    setCreatingTicketId(feedbackId);
    if (fromDetail) setDetailError('');
    else setError('');
    try {
      const response = await API.post(
        `/api/desktop-feedback/${feedbackId}/ticket`,
        {},
        { skipErrorHandler: true },
      );
      if (!response.data?.success) {
        throw new Error(response.data?.message || t('生成工单失败'));
      }
      const data = response.data.data || {};
      const ticketId = Number(data.ticketId);
      const updated = data.feedback;
      if (updated) {
        setRows((current) =>
          current.map((item) => (item.id === updated.id ? updated : item)),
        );
        setDetail((current) =>
          current?.id === updated.id ? updated : current,
        );
        if (detail?.id === updated.id) {
          setNextStatus(updated.status);
        }
      }
      window.dispatchEvent(new Event(TICKET_QUEUE_CHANGED));
      if (ticketId > 0) {
        showSuccess(
          data.created
            ? t('已生成工单 #{{id}}', { id: ticketId })
            : t('已关联工单 #{{id}}', { id: ticketId }),
        );
        if (canReadTicket) {
          openTicket(ticketId);
        } else {
          void load();
        }
      } else {
        void load();
      }
    } catch (failure) {
      const message =
        failure?.response?.data?.message ||
        failure.message ||
        t('生成工单失败');
      if (fromDetail) setDetailError(message);
      else setError(message);
      showError(message);
    } finally {
      setCreatingTicketId(null);
    }
  };

  const saveStatus = async () => {
    if (!detail || busy) return;
    setSaving(true);
    setDetailError('');
    try {
      const response = await API.patch(`/api/desktop-feedback/${detail.id}`, {
        status: nextStatus,
      });
      if (!response.data?.success)
        throw new Error(response.data?.message || t('保存失败'));
      setDetail(response.data.data);
      setNextStatus(response.data.data.status);
      window.dispatchEvent(new Event(TICKET_QUEUE_CHANGED));
      void load();
    } catch (failure) {
      setDetailError(
        failure?.response?.data?.message || failure.message || t('保存失败'),
      );
    } finally {
      setSaving(false);
    }
  };

  const columns = [
    { title: 'ID', dataIndex: 'id', width: 64 },
    {
      title: t('创建时间'),
      dataIndex: 'createdAt',
      render: timeText,
      width: 156,
    },
    { title: t('用户 ID'), dataIndex: 'userId', width: 76 },
    { title: t('版本'), dataIndex: 'appVersion', width: 88 },
    { title: t('操作系统'), dataIndex: 'platform', width: 88 },
    {
      title: t('问题描述'),
      dataIndex: 'description',
      render: (value) => (
        <div
          style={{
            maxWidth: 320,
            overflowWrap: 'anywhere',
            whiteSpace: 'pre-wrap',
          }}
        >
          {value.length > 160 ? `${value.slice(0, 160)}…` : value}
        </div>
      ),
    },
    { title: t('状态'), dataIndex: 'status', width: 88, render: statusTag },
    {
      title: t('操作'),
      width: 184,
      render: (_, row) => {
        const ticketId = Number(row.ticketId) || 0;
        return (
          <Space spacing='tight'>
            <Button size='small' onClick={() => void openDetail(row.id)}>
              {t('查看详情')}
            </Button>
            {ticketId > 0 ? (
              canReadTicket ? (
                <Button
                  size='small'
                  type='primary'
                  theme='light'
                  onClick={() => openTicket(ticketId)}
                >
                  {t('工单 #{{id}}', { id: ticketId })}
                </Button>
              ) : (
                <Tag size='small' color='blue'>
                  {t('工单 #{{id}}', { id: ticketId })}
                </Tag>
              )
            ) : canWriteTicket ? (
              <Button
                size='small'
                type='primary'
                theme='solid'
                loading={creatingTicketId === row.id}
                disabled={busy}
                onClick={() => void createTicket(row.id, false)}
              >
                {t('生成工单')}
              </Button>
            ) : null}
          </Space>
        );
      },
    },
  ];

  const refreshButton = (
    <Button
      icon={<IconRefresh />}
      loading={loading}
      onClick={() => void load()}
    >
      {t('刷新')}
    </Button>
  );
  const content = (
    <>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          setPage(1);
          setAppliedFilters({ ...filters });
        }}
      >
        <Space wrap className='mb-4'>
          <Select
            aria-label={t('状态')}
            value={filters.status}
            onChange={(status) => setFilters({ ...filters, status })}
            optionList={[
              { value: '', label: `${t('状态')} · ${t('全部')}` },
              ...statuses,
            ]}
            style={{ width: 170 }}
          />
          <Select
            aria-label={t('操作系统')}
            value={filters.platform}
            onChange={(platform) => setFilters({ ...filters, platform })}
            optionList={[
              { value: '', label: `${t('操作系统')} · ${t('全部')}` },
              ...platforms.map((value) => ({ value, label: value })),
            ]}
            style={{ width: 170 }}
          />
          <Input
            aria-label={t('版本')}
            placeholder={t('版本')}
            value={filters.appVersion}
            maxLength={32}
            onChange={(appVersion) => setFilters({ ...filters, appVersion })}
            style={{ width: 140 }}
          />
          <Input
            aria-label={t('用户 ID')}
            placeholder={t('用户 ID')}
            value={filters.userId}
            onChange={(userId) => setFilters({ ...filters, userId })}
            style={{ width: 140 }}
          />
          <Button htmlType='submit'>{t('查询')}</Button>
          {embedded && refreshButton}
        </Space>
      </form>
      {error && (
        <Banner
          type='danger'
          description={error}
          className='mb-4'
          closeIcon={null}
        />
      )}
      <Table
        rowKey='id'
        columns={columns}
        dataSource={rows}
        loading={loading}
        empty={t('暂无数据')}
        scroll={{ x: 960 }}
        pagination={{
          currentPage: page,
          pageSize: 20,
          total,
          showSizeChanger: false,
          onPageChange: setPage,
        }}
      />
    </>
  );

  return (
    <div className={embedded ? 'desktop-feedback-embedded' : 'p-4 md:p-6'}>
      {embedded ? (
        content
      ) : (
        <Card title={t('客户端反馈')} headerExtraContent={refreshButton}>
          {content}
        </Card>
      )}
      <Modal
        title={`${t('反馈详情')}${selectedId ? ` #${selectedId}` : ''}`}
        visible={selectedId !== null}
        onCancel={closeDetail}
        width='min(760px, calc(100vw - 32px))'
        bodyStyle={{ maxHeight: '65vh', overflowY: 'auto' }}
        footer={null}
        maskClosable={!busy}
        closable={!busy}
      >
        {detailLoading && <Spin />}
        {detailError && (
          <Banner
            type='danger'
            description={detailError}
            closeIcon={null}
            className='mb-4'
          />
        )}
        {!detail && !detailLoading && selectedId !== null && (
          <Button onClick={() => void openDetail(selectedId)}>
            {t('重试')}
          </Button>
        )}
        {detail && (
          <div className='space-y-4'>
            <Typography.Text type='tertiary'>
              {t('用户 ID')}: {detail.userId} · {t('版本')}: {detail.appVersion}{' '}
              · {detail.platform}
            </Typography.Text>
            <div>
              {t('创建时间')}: {timeText(detail.createdAt)}
              <br />
              {t('更新时间')}: {timeText(detail.updatedAt)}
              <br />
              {t('页面')}: {detail.context.view || '-'} · {t('工具')}:{' '}
              {detail.context.tool || '-'}
              {Number(detail.ticketId) > 0 && (
                <>
                  <br />
                  {t('关联工单')}:{' '}
                  {canReadTicket ? (
                    <Typography.Text
                      link
                      onClick={() => openTicket(detail.ticketId)}
                    >
                      #{detail.ticketId}
                    </Typography.Text>
                  ) : (
                    `#${detail.ticketId}`
                  )}
                </>
              )}
            </div>
            <div>
              <Typography.Title heading={6}>{t('问题描述')}</Typography.Title>
              <pre className='whitespace-pre-wrap break-words rounded-lg bg-black/5 p-3 dark:bg-white/5'>
                {detail.description}
              </pre>
            </div>
            <div>
              <Typography.Title heading={6}>{t('错误信息')}</Typography.Title>
              {detail.errors.length ? (
                detail.errors.map((item, index) => (
                  <div key={index} className='mb-3 rounded-lg border p-3'>
                    <div className='text-xs opacity-70'>
                      {item.occurredAt} · {t('来源')}: {item.source}
                    </div>
                    <pre className='mt-2 whitespace-pre-wrap break-words'>
                      {item.message}
                    </pre>
                  </div>
                ))
              ) : (
                <div>{t('暂无数据')}</div>
              )}
            </div>
            <Space wrap>
              <Select
                aria-label={t('状态')}
                value={nextStatus}
                onChange={setNextStatus}
                disabled={busy}
                optionList={statuses}
                style={{ width: 150 }}
              />
              <Button
                theme='solid'
                loading={saving}
                disabled={busy || nextStatus === detail.status}
                onClick={() => void saveStatus()}
              >
                {t('保存')}
              </Button>
              {Number(detail.ticketId) > 0 ? (
                canReadTicket ? (
                  <Button
                    type='primary'
                    theme='light'
                    disabled={busy}
                    onClick={() => openTicket(detail.ticketId)}
                  >
                    {t('前往工单 #{{id}}', { id: detail.ticketId })}
                  </Button>
                ) : (
                  <Tag color='blue'>
                    {t('工单 #{{id}}', { id: detail.ticketId })}
                  </Tag>
                )
              ) : canWriteTicket ? (
                <Button
                  type='primary'
                  theme='solid'
                  loading={creatingTicketId === detail.id}
                  disabled={busy}
                  onClick={() => void createTicket(detail.id, true)}
                >
                  {t('生成工单')}
                </Button>
              ) : null}
            </Space>
          </div>
        )}
      </Modal>
    </div>
  );
}
