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

import React, { useContext, useEffect, useMemo, useRef, useState } from 'react';
import {
  Badge,
  Banner,
  Button,
  Checkbox,
  Empty,
  Input,
  Modal,
  Pagination,
  SideSheet,
  Spin,
  Tabs,
} from '@douyinfe/semi-ui';
import { useTranslation } from 'react-i18next';
import { UserContext } from '../../../../context/User';
import { isRootUser } from '../../../../helpers/adminPermissions';
import { API } from '../../../../helpers/apiCore';
import { getStoredUser } from '../../../../helpers/storage';
import { renderQuota } from '../../../../helpers/dashboardFormat';
import { showSuccess } from '../../../../helpers/toast';
import {
  retirementChanged,
  retirementPath,
  useRetirementCount,
} from '../../../../hooks/common/useRetirementCount';
import './retirements.css';

const fmt = (sec) => new Date(sec * 1000).toLocaleString();
const pageSize = 12;
const readConfig = {
  disableDuplicate: true,
  skipErrorHandler: true,
  skipGlobalLoading: true,
};

export default function RetirementManagement() {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [state] = useContext(UserContext);
  const user = state?.user || getStoredUser();
  const count = useRetirementCount();
  return (
    <>
      <Button
        type='secondary'
        className='flex-1 md:flex-initial'
        size='small'
        onClick={() => setOpen(true)}
      >
        {t('下架管理')}
        {count > 0 && <Badge className='ml-2' count={count} type='danger' />}
      </Button>
      {open && (
        <RetirementSheet
          key={user?.id}
          user={user}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  );
}

function RetirementSheet({ user, onClose }) {
  const { t } = useTranslation();
  const root = isRootUser(user);
  const [data, setData] = useState(null);
  const [tab, setTab] = useState('pending');
  // The modal owns a frozen review set, never a mutable search predicate.
  const [selection, setSelection] = useState(null);
  const [checked, setChecked] = useState(new Set());
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const [query, setQuery] = useState('');
  const [page, setPage] = useState(1);
  const request = useRef(0);
  const reload = async () => {
    const seq = ++request.current;
    setChecked(new Set());
    setLoading(true);
    setFailed(false);
    try {
      const { data: res } = await API.get(retirementPath, readConfig);
      if (seq !== request.current) return;
      if (!res.success) throw new Error();
      const { items } = res.data;
      setData(res.data);
      window.dispatchEvent(
        new CustomEvent(retirementChanged, {
          detail: {
            userId: user.id,
            count: items.filter((r) => r.status === 'pending').length,
          },
        }),
      );
    } catch {
      if (seq === request.current) setFailed(true);
    } finally {
      if (seq === request.current) setLoading(false);
    }
  };
  useEffect(() => {
    reload();
    return () => {
      request.current++;
    };
  }, []);
  useEffect(() => {
    if (!data) return;
    const next = Math.min(
      ...data.items
        .filter((r) => r.status === 'scheduled')
        .map((r) => r.effective_at),
    );
    if (!Number.isFinite(next)) return;
    const timer = setTimeout(
      reload,
      Math.min(86400000, (next - data.now + 1) * 1000),
    );
    return () => clearTimeout(timer);
  }, [data]);
  const labels = {
    pending: t('待确认'),
    scheduled: t('已计划'),
    retired: t('已下架'),
    ignored: t('已忽略'),
  };
  const items = data?.items || [];
  const matches = items.filter(
    (r) =>
      r.status === tab &&
      r.model_name.toLowerCase().includes(query.trim().toLowerCase()),
  );
  const current = Math.min(
    page,
    Math.max(1, Math.ceil(matches.length / pageSize)),
  );
  const pageRows = matches.slice((current - 1) * pageSize, current * pageSize);
  const selected = matches.filter((row) => checked.has(row.id));
  const pageCount = pageRows.filter((row) => checked.has(row.id)).length;
  const changeChecked = (rows, include) => {
    setChecked((before) => {
      const next = new Set(before);
      for (const row of rows) {
        if (include) next.add(row.id);
        else next.delete(row.id);
      }
      return next;
    });
  };
  const checks = data?.checks || [];
  const switchTab = (next) => {
    setChecked(new Set());
    setTab(next);
    setPage(1);
    setQuery('');
  };
  return (
    <SideSheet
      visible
      title={t('下架管理')}
      width='min(100vw, 800px)'
      onCancel={() => !selection && onClose()}
      maskClosable={!selection}
    >
      <div className='retire-sheet'>
        <Tabs
          type='line'
          activeKey={tab}
          onChange={switchTab}
          tabList={Object.entries(labels).map(([itemKey, label]) => ({
            itemKey,
            tab:
              itemKey === 'pending'
                ? `${label} (${items.filter((r) => r.status === 'pending').length})`
                : label,
          }))}
        />
        <div className='retire-actions'>
          <Input
            placeholder={t('搜索模型名称')}
            aria-label={t('搜索模型名称')}
            showClear
            value={query}
            onChange={(v) => {
              setChecked(new Set());
              setQuery(v);
              setPage(1);
            }}
          />
          <Button onClick={reload} disabled={loading}>
            {t('刷新')}
          </Button>
          {root && (
            <Button theme='solid' onClick={() => setSelection([])}>
              {t('手动添加')}
            </Button>
          )}
        </div>
        {failed ? (
          <Banner
            closeIcon={null}
            type='danger'
            description={t('加载失败，请重试')}
          />
        ) : loading ? (
          <Spin />
        ) : (
          <>
            {matches.length === 0 && <Empty description={t('暂无记录')} />}
            {root && matches.length > 0 && (
              <div className='retire-select'>
                <Checkbox
                  checked={pageCount === pageRows.length}
                  indeterminate={pageCount > 0 && pageCount < pageRows.length}
                  onChange={(e) => changeChecked(pageRows, e.target.checked)}
                >
                  {t('全选本页')}
                </Checkbox>
                {matches.length > pageSize &&
                  selected.length < matches.length && (
                    <Button
                      size='small'
                      theme='borderless'
                      onClick={() => changeChecked(matches, true)}
                    >
                      {t('全选筛选结果')} ({matches.length})
                    </Button>
                  )}
                {selected.length > 0 && (
                  <>
                    <span role='status'>
                      {t('已选')} {selected.length}
                    </span>
                    <Button
                      size='small'
                      type='tertiary'
                      theme='borderless'
                      onClick={() => setChecked(new Set())}
                    >
                      {t('清空选择')}
                    </Button>
                    <Button
                      size='small'
                      theme='solid'
                      disabled={selected.length > data.selection_limit}
                      onClick={() => setSelection(selected)}
                    >
                      {t('批量操作')}
                    </Button>
                    {selected.length > data.selection_limit && (
                      <span className='retire-error'>
                        {t('每次最多选择 {{limit}} 项', {
                          limit: data.selection_limit,
                        })}
                      </span>
                    )}
                  </>
                )}
              </div>
            )}
            <div>
              {pageRows.map((row) => (
                <div key={row.id} className='retire-row'>
                  <div className='retire-name'>
                    {root && (
                      <Checkbox
                        aria-label={row.model_name}
                        checked={checked.has(row.id)}
                        onChange={(e) => changeChecked([row], e.target.checked)}
                      />
                    )}
                    <div>
                      <strong>{row.model_name}</strong>
                      <div className='retire-meta'>
                        {row.effective_at
                          ? `${t('生效时间')} · ${fmt(row.effective_at)}`
                          : `${t('下架日期')} · ${row.official_date || '—'}`}
                      </div>
                    </div>
                  </div>
                  <a href={row.source} rel='noreferrer' target='_blank'>
                    {t('原厂公告')} ↗
                  </a>
                  {root && (
                    <Button size='small' onClick={() => setSelection([row])}>
                      {tab === 'pending' ? t('审核') : t('详情')}
                    </Button>
                  )}
                </div>
              ))}
            </div>
            {matches.length > pageSize && (
              <Pagination
                size='small'
                total={matches.length}
                pageSize={pageSize}
                currentPage={current}
                onPageChange={setPage}
              />
            )}
            <div className='retire-checks'>
              <strong>{t('上次检测时间')}</strong>
              {!checks.length && <span>{t('未同步')}</span>}
              {checks.map((check) => (
                <div key={check.source}>
                  <a href={check.source} rel='noreferrer' target='_blank'>
                    {new URL(check.source).hostname}
                  </a>
                  <span className={check.success ? '' : 'retire-error'}>
                    {check.success ? t('同步成功') : t('同步失败')} ·{' '}
                    {fmt(check.checked_at)}
                  </span>
                </div>
              ))}
            </div>
          </>
        )}
      </div>
      {selection && root && (
        <RetirementReview
          rows={selection}
          onClose={() => setSelection(null)}
          onRefresh={(next) => {
            setSelection(null);
            if (next) switchTab(next);
            reload();
          }}
        />
      )}
    </SideSheet>
  );
}

function RetirementReview({ rows, onClose, onRefresh }) {
  const { t } = useTranslation();
  const [impact, setImpact] = useState(null);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const [decision, setDecision] = useState('');
  const [when, setWhen] = useState('');
  const [form, setForm] = useState({
    model_name: '',
    source: '',
    official_date: '',
    replacement: '',
  });
  const adding = rows.length === 0;
  const batch = rows.length > 1;
  const [row] = rows;
  const status = row?.status;
  const targetLabel = batch
    ? t('已选择 {{count}} 个模型', { count: rows.length })
    : row?.model_name;
  const targets = useMemo(
    () => rows.map(({ id, revision }) => ({ id, revision })),
    [rows],
  );
  const actionLabels = {
    approve: t('定时下架'),
    retire_now: t('立即下架'),
    restore: t('恢复上架'),
    cancel: t('取消计划'),
    ignore: t('忽略'),
    reopen: t('重新审核'),
    propose: t('提交'),
  };
  const at = when ? Math.floor(new Date(when).getTime() / 1000) : 0;
  useEffect(() => {
    if (adding) return;
    let stale = false;
    const preview = batch
      ? API.post(
          `${retirementPath}/batch/impact`,
          { targets, status },
          readConfig,
        )
      : API.get(`${retirementPath}/${row.id}/impact`, readConfig);
    preview
      .then(({ data }) => {
        if (stale) return;
        if (!data.success || (!batch && data.data.revision !== row.revision)) {
          setError(data.message || t('加载失败，请重试'));
          return;
        }
        setImpact(data.data);
      })
      .catch((e) => {
        if (!stale)
          setError(e.response?.data?.message || t('加载失败，请重试'));
      });
    return () => {
      stale = true;
    };
  }, [row, status, targets, batch, adding, t]);
  const submit = async () => {
    if (saving || (!adding && (!decision || !impact))) return;
    setSaving(true);
    setError('');
    try {
      const { data } = await API.post(
        adding
          ? retirementPath
          : `${retirementPath}/${batch ? 'batch' : row.id}/decision`,
        adding
          ? form
          : {
              ...(batch ? { targets } : { revision: row.revision }),
              action: decision,
              effective_at: decision === 'approve' ? at : 0,
            },
        readConfig,
      );
      if (!data.success) {
        setError(data.message || t('操作失败'));
        return;
      }
      showSuccess(t('操作成功'));
      onRefresh(
        {
          approve: 'scheduled',
          retire_now: 'retired',
          reopen: 'pending',
          ignore: 'ignored',
          cancel: 'ignored',
          restore: 'ignored',
        }[decision] || 'pending',
      );
    } catch (e) {
      setError(e.response?.data?.message || t('操作失败'));
    } finally {
      setSaving(false);
    }
  };
  const field = (key, label, type = 'text') => (
    <label>
      {label}
      <input
        type={type}
        required={key !== 'replacement'}
        value={form[key]}
        onChange={(e) => setForm({ ...form, [key]: e.target.value.trim() })}
      />
    </label>
  );
  const options =
    {
      pending: ['ignore', 'retire_now', 'approve'],
      retired: ['restore'],
      scheduled: ['cancel'],
      ignored: ['reopen'],
    }[status] || [];
  return (
    <Modal
      visible
      title={adding ? t('手动添加') : targetLabel}
      width='min(94vw, 560px)'
      onCancel={() => !saving && onClose()}
      maskClosable={false}
      footer={null}
    >
      <div className='retire-review'>
        {error && <Banner closeIcon={null} type='danger' description={error} />}
        {adding ? (
          <form
            className='retire-review'
            onSubmit={(e) => {
              e.preventDefault();
              submit();
            }}
          >
            {field('model_name', t('模型名称'))}
            {field('source', t('原厂公告'), 'url')}
            {field('official_date', t('下架日期'), 'date')}
            {field('replacement', `${t('替代模型')} (${t('可选')})`)}
            <Button htmlType='submit' theme='solid' loading={saving}>
              {t('提交')}
            </Button>
          </form>
        ) : (
          <>
            {batch ? (
              <div
                className='retire-targets'
                tabIndex={0}
                aria-label={targetLabel}
              >
                {rows.map((item) => (
                  <div key={item.id}>
                    <strong>{item.model_name}</strong>
                    <span className='retire-meta'>
                      {item.effective_at
                        ? fmt(item.effective_at)
                        : item.official_date || '—'}
                    </span>
                    <a target='_blank' rel='noreferrer' href={item.source}>
                      {t('原厂公告')} ↗
                    </a>
                    {item.replacement && (
                      <span className='retire-meta'>
                        {t('替代模型')} · {item.replacement}
                      </span>
                    )}
                  </div>
                ))}
              </div>
            ) : (
              <>
                <div>
                  <a target='_blank' rel='noreferrer' href={row.source}>
                    {t('原厂公告')} ↗
                  </a>{' '}
                  · {row.official_date || '—'}
                </div>
                {row.replacement && (
                  <div>
                    {t('替代模型')} · {row.replacement}
                  </div>
                )}
                {row.effective_at > 0 && (
                  <div>
                    {t('生效时间')} · {fmt(row.effective_at)}
                  </div>
                )}
              </>
            )}
            {!impact && !error && <Spin />}
            {impact && !error && (
              <>
                <div>
                  {t('渠道')} {impact.channels} · {t('分组')} {impact.groups}
                </div>
                <div>
                  <strong>
                    {t('最近 7 天')}
                    {!batch && ` · ${row.model_name}`}
                  </strong>
                  <div className='retire-meta'>
                    {t('调用次数')} {impact.usage.calls} · {t('用户数')}{' '}
                    {impact.usage.users} · {t('消耗额度')}{' '}
                    {renderQuota(impact.usage.quota)}
                  </div>
                </div>
                {!batch && (
                  <details>
                    <summary>{t('操作记录')}</summary>
                    {impact.events.map((e) => (
                      <div key={e.id}>
                        {fmt(e.created_at)} · {actionLabels[e.action]} ·{' '}
                        {e.actor_id ? `#${e.actor_id}` : t('自动')}
                        {e.effective_at > 0 && ` → ${fmt(e.effective_at)}`}
                      </div>
                    ))}
                  </details>
                )}
                {!decision && status === 'pending' && (
                  <label>
                    {batch ? t('统一生效时间') : t('生效时间')} (
                    {Intl.DateTimeFormat().resolvedOptions().timeZone})
                    <input
                      type='datetime-local'
                      value={when}
                      onChange={(e) => setWhen(e.target.value)}
                    />
                  </label>
                )}
                {decision && (
                  <Banner
                    type='warning'
                    closeIcon={null}
                    description={
                      <>
                        <strong>
                          {actionLabels[decision]} ·{' '}
                          {batch
                            ? `${t('模型')} × ${rows.length}`
                            : targetLabel}
                        </strong>
                        {decision === 'approve' && ` · ${fmt(at)}`}
                        <div>
                          {['retire_now', 'approve'].includes(decision)
                            ? batch
                              ? t('生效后，全站将停止所有所选模型的新调用。')
                              : t(
                                  '生效后，所有分组和渠道将停止该模型的新调用。',
                                )
                            : decision === 'restore'
                              ? t('恢复后按原权限和渠道配置提供服务。')
                              : decision === 'cancel'
                                ? t('取消后将不再按计划下架。')
                                : t('此操作不会改变当前模型的可用性。')}
                        </div>
                      </>
                    }
                  />
                )}
                <div className='retire-decisions'>
                  {decision ? (
                    <>
                      <Button disabled={saving} onClick={() => setDecision('')}>
                        {t('取消')}
                      </Button>
                      <Button
                        loading={saving}
                        theme='solid'
                        type={
                          ['approve', 'retire_now'].includes(decision)
                            ? 'danger'
                            : 'primary'
                        }
                        onClick={submit}
                      >
                        {t('确认操作')}
                      </Button>
                    </>
                  ) : (
                    options.map((key) => (
                      <Button
                        key={key}
                        disabled={
                          key === 'approve' && !(at > Date.now() / 1000)
                        }
                        type={key === 'retire_now' ? 'danger' : 'primary'}
                        theme={key === 'approve' ? 'solid' : 'light'}
                        onClick={() => setDecision(key)}
                      >
                        {actionLabels[key]}
                      </Button>
                    ))
                  )}
                </div>
              </>
            )}
            {error && <Button onClick={() => onRefresh()}>{t('刷新')}</Button>}
          </>
        )}
      </div>
    </Modal>
  );
}
