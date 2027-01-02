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
import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Banner,
  Button,
  Checkbox,
  Input,
  Modal,
  Pagination,
  Spin,
  Tabs,
  TextArea,
} from '@douyinfe/semi-ui';
import { IconSearch } from '@douyinfe/semi-icons';
import { API, showSuccess, showInfo } from '../../../../helpers';
import {
  cleanupRows,
  cleanupTargets,
  selectExactModels,
} from '../channelModelCleanup';
import './channel-model-cleanup.css';

const base = '/api/channel/batch/models/';
const pageSize = 40;
const checkedState = (rows, selected) => {
  const n = rows.filter((row) => selected.has(row.key)).length;
  return {
    checked: n > 0 && n === rows.length,
    indeterminate: n > 0 && n < rows.length,
    disabled: !rows.length,
  };
};

function TargetList({ targets }) {
  return (
    <div className='cmc-targets'>
      {targets.map((target) => (
        <div key={target.id}>
          <strong>
            #{target.id} · {target.name}
          </strong>
          <div>{target.models.join('、')}</div>
        </div>
      ))}
    </div>
  );
}

// The dialog owns its frozen channel list. Never resolve selection from a
// changed page or from the title or the tag after review.
export default function ChannelModelCleanup({
  channels,
  canDetect,
  onClose,
  onChanged,
  t,
}) {
  const [mode, setMode] = useState(!channels.length ? 'history' : 'manual');
  const [data, setData] = useState([]);
  const [selected, setSelected] = useState(new Set());
  const [query, setQuery] = useState('');
  const [paste, setPaste] = useState('');
  const [unmatched, setUnmatched] = useState([]);
  const [page, setPage] = useState(1);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [review, setReview] = useState(null);
  const [accepted, setAccepted] = useState(false);
  const request = useRef(null);
  const history = mode === 'history';
  const all = useMemo(
    () => (history ? [] : cleanupRows(data)),
    [data, history],
  );
  const filtered = useMemo(
    () => (query.trim() ? cleanupRows(history ? [] : data, query) : all),
    [data, query, history, all],
  );
  const rows = filtered.slice((page - 1) * pageSize, page * pageSize);
  const groups = useMemo(() => {
    const byId = new Map();
    for (const row of filtered) {
      if (!byId.has(row.id)) byId.set(row.id, []);
      byId.get(row.id).push(row);
    }
    return byId;
  }, [filtered]);
  const targets = useMemo(
    () => (history ? [] : cleanupTargets(data, selected)),
    [data, selected, history],
  );
  const failed = history ? [] : data.filter((ch) => ch.status);
  const protectedCount = history
    ? 0
    : data.reduce((n, ch) => n + ch.protected, 0);
  const warnings =
    review &&
    !review.undo &&
    (review.unknown || review.used > 0 || review.lost.length > 0);
  const writing = busy === 'apply' || busy === 'undo';
  const overLimit = selected.size > 500;
  const issue = (code) =>
    code === 'unsupported'
      ? t('不支持检测')
      : code === 'disjoint'
        ? t('目录无交集')
        : code === 'invalid'
          ? t('配置异常')
          : t('检测失败');

  async function run(action, body, done) {
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setError('');
    setBusy(action);
    try {
      const options = {
        signal: controller.signal,
        timeout: 70000,
        skipErrorHandler: true,
        disableDuplicate: true,
      };
      const response =
        action === 'history'
          ? await API.get(base + action, options)
          : await API.post(base + action, body, options);
      if (controller.signal.aborted) return;
      if (response.data?.success !== true) throw Error();
      done(response.data.data);
    } catch (err) {
      if (controller.signal.aborted) return;
      const status = err.response?.status;
      if (status === 409 || status === 403) {
        setReview(null);
        setSelected(new Set());
        setData([]);
      }
      setError(
        status === 413
          ? t('请求体超过大小限制')
          : status === 409
            ? t('数据已变化，请重新预览')
            : status === 422
              ? t('每个渠道至少保留一个模型')
              : status === 403
                ? t('无权操作')
                : t('操作失败'),
      );
    } finally {
      if (request.current === controller) {
        request.current = null;
        setBusy('');
      }
    }
  }
  function load(next) {
    if (request.current) return;
    setMode(next);
    setReview(null);
    setAccepted(false);
    setData([]);
    setQuery('');
    setPaste('');
    setUnmatched([]);
    setSelected(new Set());
    setPage(1);
    run(
      next === 'history' ? 'history' : 'preview',
      { ids: channels.map((c) => c.id), mode: next },
      (result) => {
        if (!Array.isArray(result)) throw Error();
        setData(result);
      },
    );
  }
  useEffect(() => {
    load(mode);
    return () => {
      request.current?.abort();
      request.current = null;
    };
  }, []);
  function select(list, include) {
    if (request.current) return;
    setError('');
    setSelected((old) => {
      const next = new Set(old);
      for (const r of list) {
        if (include) next.add(r.key);
        else next.delete(r.key);
      }
      return next;
    });
  }
  function matchPaste() {
    const match = selectExactModels(all, paste);
    setSelected(match.keys);
    setUnmatched(match.unmatched);
    setPage(1);
    setQuery('');
  }
  function previewImpact() {
    run('review', { mode, targets }, (result) => {
      if (
        !Array.isArray(result?.lost) ||
        !result.confirmation ||
        !result.review_id
      )
        throw Error();
      setAccepted(false);
      setReview({
        ...result,
        targets: targets.map((r) => ({
          ...r,
          name: data.find((ch) => ch.id === r.id).name,
        })),
      });
    });
  }
  function commit() {
    if (!review || (warnings && !accepted)) return;
    const { undo, expires, confirmation, review_id } = review;
    run(
      undo ? 'undo' : 'apply',
      undo
        ? { id: undo }
        : {
            mode,
            targets: review.targets.map(({ id, models, version }) => ({
              id,
              models,
              version,
            })),
            expires,
            confirmation,
            review_id,
          },
      () => {
        showSuccess(t('操作成功'));
        onClose();
        Promise.resolve(onChanged()).catch(() =>
          showInfo(t('操作已成功，但列表刷新失败，请手动刷新')),
        );
      },
    );
  }
  const tabs = [
    { itemKey: 'manual', tab: t('手动选择'), disabled: !channels.length },
    {
      itemKey: 'smart',
      tab: t('智能清理'),
      disabled: !canDetect || !channels.length,
    },
    { itemKey: 'history', tab: t('操作记录') },
  ];
  return (
    <Modal
      visible
      centered
      width='min(820px, 96vw)'
      title={
        !channels.length
          ? t('模型移除记录')
          : `${t('批量移除模型')} · ${t('已选择 ${count} 个渠道').replace('${count}', review?.targets.length ?? channels.length)}`
      }
      className='cmc-modal'
      footer={null}
      maskClosable={!writing}
      closeOnEsc={!writing}
      closable={!writing}
      onCancel={() => !writing && onClose()}
    >
      <div className='cmc'>
        {!review && channels.length > 0 && (
          <Tabs
            type='line'
            activeKey={mode}
            tabList={tabs.map((tab) => ({
              ...tab,
              disabled: !!busy || tab.disabled,
            }))}
            onChange={load}
          />
        )}
        {error && <Banner type='danger' closeIcon={null} description={error} />}
        {review ? (
          <>
            <Banner
              type='warning'
              closeIcon={null}
              description={
                review.undo
                  ? t('恢复本批模型绑定及原有同步排除设置？')
                  : t(
                      '仅从所选渠道移除，并阻止自动加回。其他渠道和全站模型不变。',
                    )
              }
            />
            <div className='cmc-scroll'>
              {review.unknown && (
                <div className='cmc-alert'>{t('近7天成功记录不可用')}</div>
              )}
              {review.used > 0 && (
                <div className='cmc-alert'>
                  {t('近7天有成功记录：{{count}} 项', { count: review.used })}
                </div>
              )}
              {!!review.lost?.length && (
                <div className='cmc-alert'>
                  <strong>{t('以下分组将失去该模型的最后一条启用线路')}</strong>
                  {review.lost.map((r) => (
                    <div key={JSON.stringify(r)}>
                      {r.group} · {r.model}
                    </div>
                  ))}
                </div>
              )}
              <TargetList targets={review.targets} />
            </div>
            {warnings && (
              <Checkbox
                checked={accepted}
                onChange={(e) => setAccepted(e.target.checked)}
                disabled={writing}
              >
                {t('我已确认上述影响')}
              </Checkbox>
            )}
            <div className='cmc-actions'>
              <Button
                disabled={writing}
                onClick={() => {
                  setReview(null);
                  setError('');
                }}
              >
                {t('上一步')}
              </Button>
              <Button
                theme='solid'
                type={review.undo ? 'primary' : 'danger'}
                disabled={!!warnings && !accepted}
                loading={writing}
                onClick={commit}
              >
                {review.undo ? t('确认撤销') : t('确认移除')}{' '}
                {review.targets.reduce((n, r) => n + r.models.length, 0)}
              </Button>
            </div>
          </>
        ) : busy === 'preview' || busy === 'history' ? (
          <div className='cmc-empty'>
            <Spin />
          </div>
        ) : history ? (
          <>
            <div className='cmc-scroll'>
              {!data.length && <div className='cmc-empty'>{t('暂无记录')}</div>}
              {data.map((batch) => (
                <div key={batch.id} className='cmc-history'>
                  <div className='cmc-line'>
                    <strong>
                      #{batch.id} ·{' '}
                      {new Date(batch.created_at * 1000).toLocaleString()}
                    </strong>
                    {batch.undone_at ? (
                      t('已撤销')
                    ) : (
                      <Button
                        size='small'
                        onClick={() => {
                          setError('');
                          setReview({ undo: batch.id, targets: batch.targets });
                        }}
                      >
                        {t('撤销')}
                      </Button>
                    )}
                  </div>
                  <TargetList targets={batch.targets} />
                </div>
              ))}
            </div>
            <div className='cmc-actions'>
              <Button onClick={() => load(mode)}>{t('刷新')}</Button>
              <Button onClick={onClose}>{t('关闭')}</Button>
            </div>
          </>
        ) : (
          <>
            {mode === 'manual' && (
              <div className='cmc-line'>
                <TextArea
                  rows={2}
                  value={paste}
                  aria-label={t('粘贴模型 ID，逗号或换行分隔')}
                  placeholder={t('粘贴模型 ID，逗号或换行分隔')}
                  onChange={(v) => {
                    setPaste(v);
                    setUnmatched([]);
                  }}
                />
                <Button disabled={!paste.trim() || !!busy} onClick={matchPaste}>
                  {t('精确勾选')}
                </Button>
              </div>
            )}
            {!!unmatched.length && (
              <div className='cmc-alert'>
                {t('未匹配')} · {unmatched.join('、')}
              </div>
            )}
            <div className='cmc-line'>
              <Input
                prefix={<IconSearch />}
                value={query}
                showClear
                aria-label={t('搜索渠道或模型')}
                placeholder={t('搜索渠道或模型')}
                onChange={(v) => {
                  setQuery(v);
                  setPage(1);
                }}
              />
              <Button onClick={() => load(mode)} disabled={!!busy}>
                {t('刷新')}
              </Button>
            </div>
            {!!failed.length && (
              <details className='cmc-alert'>
                <summary>
                  {t('已跳过 {{count}} 个渠道', { count: failed.length })}
                </summary>
                {failed.map((r) => (
                  <div key={r.id}>
                    #{r.id} · {r.name} — {issue(r.status)}
                  </div>
                ))}
              </details>
            )}
            <div className='cmc-bar'>
              <Checkbox
                {...checkedState(filtered, selected)}
                onChange={(e) => select(filtered, e.target.checked)}
              >
                {t('全选筛选结果')} ({filtered.length})
              </Checkbox>
              <Button
                size='small'
                theme='borderless'
                disabled={!!busy || !filtered.some((r) => r.success === 0)}
                onClick={() =>
                  setSelected(
                    new Set(
                      filtered.filter((r) => r.success === 0).map((r) => r.key),
                    ),
                  )
                }
              >
                {t('仅选近7天零成功')}
              </Button>
              <span className='cmc-muted'>{t('近7天成功')}</span>
            </div>
            <div className='cmc-scroll' key={query + ':' + page}>
              {!filtered.length && !error && (
                <div className='cmc-empty'>{t('暂无匹配模型')}</div>
              )}
              {rows.map((r, i) => {
                const groupStart = rows[i - 1]?.id !== r.id;
                const related = groups.get(r.id);
                return (
                  <React.Fragment key={r.key}>
                    {groupStart && (
                      <div className='cmc-channel'>
                        <Checkbox
                          {...checkedState(related, selected)}
                          onChange={(e) => select(related, e.target.checked)}
                        >
                          #{r.id} · {r.name} ({related.length})
                        </Checkbox>
                      </div>
                    )}
                    <div className='cmc-line cmc-model'>
                      <Checkbox
                        aria-label={`#${r.id} ${r.model}`}
                        checked={selected.has(r.key)}
                        onChange={(e) => select([r], e.target.checked)}
                      >
                        {r.model}
                      </Checkbox>
                      <span
                        className={r.success === 0 ? 'cmc-muted' : 'cmc-warn'}
                      >
                        {r.success ?? t('未知')}
                      </span>
                    </div>
                  </React.Fragment>
                );
              })}
            </div>
            {filtered.length > pageSize && (
              <Pagination
                size='small'
                total={filtered.length}
                currentPage={page}
                pageSize={pageSize}
                onPageChange={setPage}
              />
            )}
            <div className='cmc-actions'>
              <span className={overLimit ? 'cmc-alert' : 'cmc-muted'}>
                {t('已选')} {selected.size} / 500
                {protectedCount > 0 && ` · ${t('已保护')} ${protectedCount}`}
              </span>
              <Button
                theme='borderless'
                disabled={!selected.size || !!busy}
                onClick={() => setSelected(new Set())}
              >
                {t('清空')}
              </Button>
              <Button
                theme='solid'
                disabled={!selected.size || overLimit}
                loading={busy === 'review'}
                onClick={previewImpact}
              >
                {t('预览影响')}
              </Button>
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}
