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

import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Banner,
  Button,
  Empty,
  Input,
  Modal,
  Select,
  Spin,
  Table,
  Tag,
  TextArea,
  Typography,
} from '@douyinfe/semi-ui';
import { IconRefresh } from '@douyinfe/semi-icons';
import { Copy } from 'lucide-react';
import { API } from '../../helpers/apiCore';
import { copy } from '../../helpers/clipboard';
import { showError, showSuccess } from '../../helpers/toast';
import { TICKET_QUEUE_CHANGED } from '../../hooks/common/useNotifications';
import {
  PartnerSiteLink,
  PartnerStatusTag,
} from '../PartnerApply/PartnerSubmissions';
import {
  PARTNER_CONTACT_TYPES,
  PARTNER_LIMITS,
  PARTNER_PLATFORMS,
  PARTNER_STATUSES,
  formatPartnerRatio,
  formatPartnerTime,
  partnerErrorMessage,
  partnerOptionLabel,
  partnerOptions,
  partnerRatioRange,
} from '../PartnerApply/partnerApplyShared';
import '../PartnerApply/partner-apply.css';

const PAGE_SIZE = 20;
const EMPTY_FILTERS = { status: '', platform: '', keyword: '', user_id: '' };

export const partnerAdminParams = (page, filters) => {
  const params = { page, page_size: PAGE_SIZE };
  for (const [key, value] of Object.entries(filters)) {
    const text = String(value ?? '').trim();
    if (text) params[key] = text;
  }
  return params;
};

export default function PartnerApplicationAdmin({ initialId, onIdChange }) {
  const { t, i18n } = useTranslation();
  const language = i18n.resolvedLanguage || i18n.language;
  const [filters, setFilters] = useState(EMPTY_FILTERS);
  const [applied, setApplied] = useState(EMPTY_FILTERS);
  const [page, setPage] = useState(1);
  const [rows, setRows] = useState([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [selectedId, setSelectedId] = useState(
    Number(initialId) > 0 ? Number(initialId) : null,
  );
  const [detail, setDetail] = useState(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState('');
  const [review, setReview] = useState({ status: 'pending', admin_note: '' });
  const [saving, setSaving] = useState(false);
  const listGeneration = useRef(0);
  const detailGeneration = useRef(0);
  const openedId = useRef(null);

  const load = useCallback(async () => {
    const generation = ++listGeneration.current;
    setLoading(true);
    setError('');
    try {
      const response = await API.get('/api/admin/partner-apply', {
        params: partnerAdminParams(page, applied),
        disableDuplicate: true,
        skipErrorHandler: true,
      });
      if (generation !== listGeneration.current) return;
      if (!response.data?.success)
        throw new Error(response.data?.message || t('加载失败'));
      const data = response.data.data || {};
      setRows(Array.isArray(data.items) ? data.items : []);
      setTotal(Number(data.total) || 0);
    } catch (failure) {
      if (generation !== listGeneration.current) return;
      setRows([]);
      setTotal(0);
      setError(partnerErrorMessage(failure, t('加载失败')));
    } finally {
      if (generation === listGeneration.current) setLoading(false);
    }
  }, [page, applied, t]);

  useEffect(() => {
    void load();
    return () => {
      listGeneration.current += 1;
    };
  }, [load]);

  const openDetail = useCallback(
    async (id) => {
      const generation = ++detailGeneration.current;
      openedId.current = id;
      setSelectedId(id);
      setDetail(null);
      setDetailError('');
      setDetailLoading(true);
      try {
        const response = await API.get(`/api/admin/partner-apply/${id}`, {
          disableDuplicate: true,
          skipErrorHandler: true,
        });
        if (generation !== detailGeneration.current) return;
        if (!response.data?.success)
          throw new Error(response.data?.message || t('加载失败'));
        const data = response.data.data;
        setDetail(data);
        setReview({ status: data.status, admin_note: data.admin_note || '' });
      } catch (failure) {
        if (generation === detailGeneration.current)
          setDetailError(partnerErrorMessage(failure, t('加载失败')));
      } finally {
        if (generation === detailGeneration.current) setDetailLoading(false);
      }
    },
    [t],
  );

  // 深链 id 变化（挂载或站内跳转到另一条）时打开对应详情；自身打开/关闭回写的 id 不重复请求。
  useEffect(() => {
    const id = Number(initialId);
    if (id > 0 && id !== openedId.current) void openDetail(id);
  }, [initialId, openDetail]);

  useEffect(
    () => () => {
      detailGeneration.current += 1;
    },
    [],
  );

  const showDetail = (id) => {
    onIdChange?.(id);
    void openDetail(id);
  };

  const closeDetail = () => {
    if (saving) return;
    detailGeneration.current += 1;
    openedId.current = null;
    setSelectedId(null);
    setDetail(null);
    setDetailError('');
    onIdChange?.(null);
  };

  const save = async () => {
    if (!detail || saving) return;
    const note = review.admin_note.trim();
    if ([...note].length > PARTNER_LIMITS.adminNote) {
      setDetailError(
        t('管理员备注最多 {{max}} 个字符', { max: PARTNER_LIMITS.adminNote }),
      );
      return;
    }
    setSaving(true);
    setDetailError('');
    try {
      const response = await API.patch(
        `/api/admin/partner-apply/${detail.id}`,
        { status: review.status, admin_note: note },
        { skipErrorHandler: true },
      );
      if (!response.data?.success)
        throw new Error(response.data?.message || t('保存失败'));
      const data = response.data.data;
      setDetail(data);
      setReview({ status: data.status, admin_note: data.admin_note || '' });
      setRows((current) =>
        current.map((row) => (row.id === data.id ? { ...row, ...data } : row)),
      );
      showSuccess(t('保存成功'));
      window.dispatchEvent(new Event(TICKET_QUEUE_CHANGED));
      void load();
    } catch (failure) {
      setDetailError(partnerErrorMessage(failure, t('保存失败')));
    } finally {
      setSaving(false);
    }
  };

  const copyContact = async () => {
    if (!detail?.contact) return;
    if (await copy(detail.contact)) showSuccess(t('已复制到剪贴板'));
    else showError(t('复制失败，请手动复制'));
  };

  const contactLabel = (type) =>
    partnerOptionLabel(PARTNER_CONTACT_TYPES, type, t);
  const platformLabel = (value) =>
    partnerOptionLabel(PARTNER_PLATFORMS, value, t);

  const columns = [
    { title: 'ID', dataIndex: 'id', width: 72 },
    {
      title: t('站点'),
      dataIndex: 'site_name',
      width: 220,
      render: (_, row) => (
        <div className='partner-admin-site'>
          <Typography.Text link onClick={() => showDetail(row.id)}>
            <strong>{row.site_name}</strong>
          </Typography.Text>
          {row.site_url && <PartnerSiteLink url={row.site_url} />}
        </div>
      ),
    },
    {
      title: t('提交用户'),
      dataIndex: 'user_id',
      width: 130,
      render: (_, row) => (
        <span>
          {row.username || '-'}{' '}
          <Typography.Text type='tertiary' size='small'>
            #{row.user_id}
          </Typography.Text>
        </span>
      ),
    },
    {
      title: t('联系方式'),
      dataIndex: 'contact',
      width: 170,
      render: (_, row) => (
        <div className='partner-admin-contact'>
          <Typography.Text type='tertiary' size='small'>
            {contactLabel(row.contact_type)}
          </Typography.Text>
          <div>{row.contact}</div>
        </div>
      ),
    },
    {
      title: t('报价'),
      dataIndex: 'groups',
      width: 200,
      render: (groups = []) => {
        const platforms = [...new Set(groups.map((group) => group.platform))];
        return (
          <div className='partner-admin-quote'>
            <div className='partner-apply-chips'>
              {platforms.slice(0, 3).map((platform) => (
                <Tag key={platform} size='small' color='blue'>
                  {platformLabel(platform)}
                </Tag>
              ))}
              {platforms.length > 3 && (
                <Tag size='small'>+{platforms.length - 3}</Tag>
              )}
            </div>
            <span className='partner-admin-quote-summary'>
              {t('{{count}} 个分组', { count: groups.length })} ·{' '}
              {partnerRatioRange(groups)}
            </span>
          </div>
        );
      },
    },
    {
      title: t('状态'),
      dataIndex: 'status',
      width: 90,
      render: (status) => <PartnerStatusTag status={status} />,
    },
    {
      title: t('提交时间'),
      dataIndex: 'created_at',
      width: 160,
      render: (value) => formatPartnerTime(value, language),
    },
    {
      title: t('操作'),
      width: 110,
      fixed: 'right',
      render: (_, row) => (
        <Button size='small' onClick={() => showDetail(row.id)}>
          {t('查看详情')}
        </Button>
      ),
    },
  ];

  const statusOptions = partnerOptions(PARTNER_STATUSES, t);
  const groups = Array.isArray(detail?.groups) ? detail.groups : [];

  return (
    <div className='partner-admin'>
      <form
        className='partner-admin-filters'
        onSubmit={(event) => {
          event.preventDefault();
          setPage(1);
          setApplied({ ...filters });
        }}
      >
        <Select
          aria-label={t('状态')}
          value={filters.status}
          onChange={(status) => setFilters({ ...filters, status })}
          optionList={[
            { value: '', label: `${t('状态')} · ${t('全部')}` },
            ...statusOptions,
          ]}
          style={{ width: 150 }}
        />
        <Select
          aria-label={t('平台')}
          filter
          value={filters.platform}
          onChange={(platform) => setFilters({ ...filters, platform })}
          optionList={[
            { value: '', label: `${t('平台')} · ${t('全部')}` },
            ...partnerOptions(PARTNER_PLATFORMS, t),
          ]}
          style={{ width: 180 }}
        />
        <Input
          aria-label={t('关键词')}
          placeholder={t('站点名称或联系方式')}
          value={filters.keyword}
          maxLength={PARTNER_LIMITS.keyword}
          showClear
          onChange={(keyword) => setFilters({ ...filters, keyword })}
          style={{ width: 200 }}
        />
        <Input
          aria-label={t('用户 ID')}
          placeholder={t('用户 ID')}
          value={filters.user_id}
          inputMode='numeric'
          onChange={(value) =>
            setFilters({ ...filters, user_id: value.replace(/\D/g, '') })
          }
          style={{ width: 120 }}
        />
        <Button htmlType='submit' theme='solid'>
          {t('查询')}
        </Button>
        <Button
          icon={<IconRefresh />}
          loading={loading}
          onClick={() => void load()}
        >
          {t('刷新')}
        </Button>
      </form>
      {error && (
        <Banner
          type='danger'
          description={error}
          closeIcon={null}
          className='mb-4'
        />
      )}
      <Table
        rowKey='id'
        scroll={{ x: 'max-content' }}
        columns={columns}
        dataSource={rows}
        loading={loading}
        empty={<Empty description={t('暂无供货商申请')} />}
        pagination={{
          currentPage: page,
          pageSize: PAGE_SIZE,
          total,
          showSizeChanger: false,
          onPageChange: setPage,
        }}
      />

      <Modal
        title={`${t('供货商申请详情')}${selectedId ? ` #${selectedId}` : ''}`}
        visible={selectedId !== null}
        onCancel={closeDetail}
        width='min(820px, calc(100vw - 24px))'
        bodyStyle={{ maxHeight: '72vh', overflowY: 'auto' }}
        footer={null}
        maskClosable={!saving}
        closable={!saving}
      >
        {detailLoading && (
          <div className='partner-apply-history-state'>
            <Spin />
          </div>
        )}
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
          <div className='partner-admin-detail'>
            <section>
              <h4>{t('站点信息')}</h4>
              <dl className='partner-admin-facts'>
                <div>
                  <dt>{t('站点名称')}</dt>
                  <dd>{detail.site_name}</dd>
                </div>
                <div>
                  <dt>{t('站点地址')}</dt>
                  <dd>
                    <PartnerSiteLink url={detail.site_url} />
                  </dd>
                </div>
                <div>
                  <dt>{contactLabel(detail.contact_type)}</dt>
                  <dd>
                    <span>{detail.contact}</span>
                    <Button
                      size='small'
                      theme='borderless'
                      icon={<Copy size={14} aria-hidden='true' />}
                      aria-label={t('复制联系方式')}
                      onClick={() => void copyContact()}
                    >
                      {t('复制')}
                    </Button>
                  </dd>
                </div>
                <div>
                  <dt>{t('提交用户')}</dt>
                  <dd>
                    {detail.username || '-'} #{detail.user_id}
                  </dd>
                </div>
                <div>
                  <dt>{t('提交时间')}</dt>
                  <dd>{formatPartnerTime(detail.created_at, language)}</dd>
                </div>
                <div>
                  <dt>{t('当前状态')}</dt>
                  <dd>
                    <PartnerStatusTag status={detail.status} />
                    {detail.reviewed_at > 0 && (
                      <Typography.Text type='tertiary' size='small'>
                        {t('处理人')} #{detail.reviewer_id} ·{' '}
                        {formatPartnerTime(detail.reviewed_at, language)}
                      </Typography.Text>
                    )}
                  </dd>
                </div>
              </dl>
            </section>
            {detail.note && (
              <section>
                <h4>{t('备注')}</h4>
                <p className='partner-apply-note'>{detail.note}</p>
              </section>
            )}
            <section>
              <h4>
                {t('分组报价')}（{groups.length}）
              </h4>
              <table className='partner-admin-groups'>
                <thead>
                  <tr>
                    <th>{t('分组名称')}</th>
                    <th>{t('平台')}</th>
                    <th>{t('倍率')}</th>
                    <th>{t('主要模型')}</th>
                    <th>{t('说明信息')}</th>
                  </tr>
                </thead>
                <tbody>
                  {groups.map((group, index) => (
                    <tr key={index}>
                      <td data-label={t('分组名称')}>{group.name}</td>
                      <td data-label={t('平台')}>
                        {platformLabel(group.platform)}
                      </td>
                      <td
                        data-label={t('倍率')}
                        className='partner-admin-ratio'
                      >
                        {formatPartnerRatio(group.ratio)}
                      </td>
                      <td data-label={t('主要模型')}>
                        {Array.isArray(group.models) && group.models.length ? (
                          <div className='partner-apply-chips'>
                            {group.models.map((model) => (
                              <Tag key={model} size='small'>
                                {model}
                              </Tag>
                            ))}
                          </div>
                        ) : (
                          '-'
                        )}
                      </td>
                      <td
                        data-label={t('说明信息')}
                        className='partner-admin-desc'
                      >
                        {group.description || '-'}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </section>
            <section className='partner-admin-review'>
              <h4>{t('处理')}</h4>
              <div className='partner-admin-review-row'>
                <Select
                  aria-label={t('处理状态')}
                  value={review.status}
                  disabled={saving}
                  optionList={statusOptions}
                  onChange={(status) => setReview({ ...review, status })}
                  style={{ width: 160 }}
                />
              </div>
              <TextArea
                aria-label={t('内部备注')}
                value={review.admin_note}
                disabled={saving}
                rows={3}
                maxCount={PARTNER_LIMITS.adminNote}
                maxLength={PARTNER_LIMITS.adminNote}
                placeholder={t('内部备注（仅管理员可见，不会展示给申请人）')}
                onChange={(admin_note) => setReview({ ...review, admin_note })}
              />
              <span className='partner-admin-hint'>
                {t('内部备注仅管理员可见，不会展示给申请人。')}
              </span>
              <div className='partner-admin-review-row'>
                <Button
                  theme='solid'
                  loading={saving}
                  disabled={
                    saving ||
                    (review.status === detail.status &&
                      review.admin_note.trim() ===
                        (detail.admin_note || '').trim())
                  }
                  onClick={() => void save()}
                >
                  {t('保存')}
                </Button>
              </div>
            </section>
          </div>
        )}
      </Modal>
    </div>
  );
}
