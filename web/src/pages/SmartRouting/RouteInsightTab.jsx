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
  Card,
  Input,
  InputNumber,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { API } from '../../helpers/apiCore';
import { isRoot } from '../../helpers/storage';
import { showError, showSuccess } from '../../helpers/toast';
import {
  STREAM_STALL_TIMEOUT_DEFAULT,
  formatLatency,
  formatPercent,
  formatRateBasis,
  normalizeStreamStallTimeout,
  reportPeriod,
  routeReasonLabel,
  routingNotice,
  statusColor,
  streamAvoidanceHint,
} from './format';
import GroupOverviewCard from './GroupOverviewCard';

const { Text } = Typography;

const ROUTING_KEYS = {
  health: 'route_routing_setting.health_routing_enabled',
  probe: 'route_routing_setting.probe_percent',
  threshold: 'route_routing_setting.unhealthy_below_percent',
  slowRatio: 'route_routing_setting.slow_ttft_ratio',
  slowMin: 'route_routing_setting.slow_ttft_min_seconds',
  streamStallTimeout: 'route_routing_setting.stream_stall_timeout_seconds',
};

export default function RouteInsightTab() {
  const { t, i18n } = useTranslation();
  const [minutes, setMinutes] = useState(60);
  const [hours, setHours] = useState(1);
  const [modelInput, setModelInput] = useState('');
  const [modelFilter, setModelFilter] = useState('');
  const [groupFilter, setGroupFilter] = useState('');
  const channelCard = useRef(null);
  const [channelData, setChannelData] = useState(null);
  const [shadowData, setShadowData] = useState(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [shadowError, setShadowError] = useState('');
  const [routingRevision, setRoutingRevision] = useState(0);
  const [routing, setRouting] = useState(null);
  const [saving, setSaving] = useState(false);
  const [stallDraft, setStallDraft] = useState(STREAM_STALL_TIMEOUT_DEFAULT);
  const stallInputRef = useRef(null);
  const generation = useRef(0);
  // Bumped when a save starts and ends: a load() that overlaps any save must not
  // replace `routing` with the snapshot it fetched before that save landed.
  const routingGen = useRef(0);
  const savingRef = useRef(false);
  const root = isRoot();
  const savedStall =
    routing?.stream_stall_timeout_seconds ?? STREAM_STALL_TIMEOUT_DEFAULT;
  const reasonLabel = (reason) =>
    ({
      ordered: t('按原顺序'),
      skip_unhealthy: t('跳过不健康渠道'),
      skip_group: t('整组不健康，换下一个分组'),
      all_unhealthy: t('全部不健康，按原顺序'),
      no_data: t('无数据'),
    })[reason] || reason;
  const statusLabel = (status) =>
    ({ healthy: t('健康'), unhealthy: t('不健康'), unknown: t('未知') })[
      status
    ] || status;

  const load = useCallback(async () => {
    const current = ++generation.current;
    const routingAt = routingGen.current;
    setLoading(true);
    setError('');
    setShadowError('');
    const model = modelFilter
      ? `&model=${encodeURIComponent(modelFilter)}`
      : '';
    const loadReport = async (url, apply, reject) => {
      try {
        // A refresh after a switch change must not reuse a pre-save response.
        const { data } = await API.get(url, { disableDuplicate: true });
        if (current !== generation.current) return;
        if (!data?.success || !data.data) throw new Error(data?.message);
        apply(data.data);
      } catch (failure) {
        if (current !== generation.current) return;
        reject(
          failure?.response?.data?.message || failure?.message || t('加载失败'),
        );
      }
    };
    const applyChannels = (data) => {
      setChannelData(data);
      if (routingAt === routingGen.current && !savingRef.current) {
        const next = data.routing;
        setRouting(next);
        // Reset any uncommitted draft to the server value, even when the value is unchanged,
        // but only if the input is not currently focused (user may be actively editing).
        // Uses a ref (Semi InputNumber forwards it to the native <input>) so the check
        // does not depend on the translated aria-label.
        const stallInput = stallInputRef.current;
        if (!stallInput || stallInput !== document.activeElement)
          setStallDraft(
            next?.stream_stall_timeout_seconds ?? STREAM_STALL_TIMEOUT_DEFAULT,
          );
      }
    };
    await Promise.all([
      loadReport(
        `/api/route_insight/channels?minutes=${minutes}${model}`,
        applyChannels,
        (message) => {
          setChannelData(null);
          setError(message);
        },
      ),
      loadReport(
        `/api/route_insight/shadow?hours=${hours}${model}`,
        setShadowData,
        (message) => {
          setShadowData(null);
          setShadowError(message);
        },
      ),
    ]);
    if (current === generation.current) setLoading(false);
  }, [minutes, hours, modelFilter, t]);

  useEffect(() => {
    load();
  }, [load, routingRevision]);

  const patchRouting = (patch) =>
    setRouting((current) => (current ? { ...current, ...patch } : current));

  const beginSave = () => {
    if (!root || savingRef.current) return false;
    savingRef.current = true;
    routingGen.current += 1;
    setSaving(true);
    return true;
  };

  const endSave = () => {
    routingGen.current += 1;
    savingRef.current = false;
    setSaving(false);
  };

  const putOption = async (key, value) => {
    const response = await API.put('/api/option/', {
      key,
      value: String(value),
    });
    if (!response.data?.success) throw new Error(response.data?.message);
  };

  const saveRouting = async (key, value, patch) => {
    if (!beginSave()) return false;
    try {
      await putOption(key, value);
      if (key === ROUTING_KEYS.health) {
        // Confirm the applied switch and snapshot together before reporting live routing.
        generation.current += 1;
        setChannelData(null);
        setRouting(null);
        setRoutingRevision((current) => current + 1);
      } else {
        patchRouting(patch);
      }
      showSuccess(t('保存成功'));
      return true;
    } catch (failure) {
      showError(failure?.response?.data?.message || failure?.message);
      return false;
    } finally {
      endSave();
    }
  };

  const commitStreamStall = async (raw) => {
    if (!root || savingRef.current) {
      setStallDraft(savedStall);
      return;
    }
    const value = normalizeStreamStallTimeout(raw, savedStall);
    setStallDraft(value);
    if (value === savedStall || !beginSave()) return;
    // The lock stays held through the read-back so no newer save or load can interleave.
    try {
      try {
        await putOption(ROUTING_KEYS.streamStallTimeout, value);
      } catch (failure) {
        showError(failure?.response?.data?.message || failure?.message);
        setStallDraft(savedStall);
        return;
      }
      patchRouting({ stream_stall_timeout_seconds: value });
      showSuccess(t('保存成功'));
      // The option API does not echo the stored value; read back what the server applies.
      const readAt = routingGen.current;
      try {
        const response = await API.get(
          `/api/route_insight/channels?minutes=${minutes}`,
        );
        const applied = response.data?.success
          ? response.data.data?.routing?.stream_stall_timeout_seconds
          : undefined;
        if (readAt === routingGen.current && Number.isInteger(applied)) {
          patchRouting({ stream_stall_timeout_seconds: applied });
          setStallDraft(applied);
        }
      } catch {
        // Keep the saved value; the next refresh will reconcile it.
      }
    } finally {
      endSave();
    }
  };

  const selectGroup = (group) => {
    setGroupFilter(group);
    channelCard.current?.scrollIntoView?.({
      behavior: 'smooth',
      block: 'start',
    });
  };
  const channelRows = (channelData?.channels || []).filter(
    (row) => !groupFilter || row.group === groupFilter,
  );

  const notice = routingNotice(t, channelData);

  const shadowColumns = [
    { title: t('模型'), dataIndex: 'model' },
    {
      title: t('请求 / 交付率'),
      render: (_, row) =>
        `${row.total.requests} / ${formatPercent(row.delivery_rate)}`,
    },
    {
      title: t('平均尝试次数'),
      render: (_, row) =>
        row.avg_attempts == null ? '-' : row.avg_attempts.toFixed(2),
    },
    {
      title: t('一致 / 分歧'),
      render: (_, row) => `${row.total.agree} / ${row.total.disagree}`,
    },
    {
      title: t('一致时失败率'),
      render: (_, row) => formatPercent(row.agree_failure_rate),
    },
    {
      title: t('分歧时失败率'),
      render: (_, row) => formatPercent(row.disagree_failure_rate),
    },
    {
      title: t('避开不健康'),
      render: (_, row) => row.total.avoid_unhealthy,
    },
    { title: t('跨分组'), render: (_, row) => row.total.cross_group },
    {
      title: t('无数据'),
      render: (_, row) => row.total.no_data,
    },
  ];

  const channelColumns = [
    { title: t('模型'), dataIndex: 'model' },
    {
      title: t('渠道'),
      render: (_, row) => `#${row.channel_id} ${row.channel_name || ''}`,
    },
    { title: t('分组'), dataIndex: 'group' },
    {
      title: t('当前状态'),
      render: (_, row) => {
        const reason = routeReasonLabel(t, row.current_reason);
        const basis = formatRateBasis(t, row.current_rate_basis);
        return (
          <Space vertical align='start' spacing={2}>
            <Tag color={statusColor(row.current_status)}>
              {statusLabel(row.current_status)}
              {reason && ` · ${reason}`}
            </Tag>
            {basis && (
              <Text type='tertiary' size='small'>
                {basis}
              </Text>
            )}
            {row.current_reason === 'slow_ttft' && (
              <Text type='tertiary' size='small'>
                {`P75 ${formatLatency(row.current_ttft_p75_ms)} / ${formatLatency(row.peer_ttft_p75_ms)}`}
              </Text>
            )}
          </Space>
        );
      },
    },
    { title: t('尝试'), render: (_, row) => row.window.attempts },
    {
      title: t('模型测试'),
      render: (_, row) =>
        row.probe_window?.attempts
          ? `${t('成功')} ${row.probe_window.success} / ${row.probe_window.attempts}`
          : '-',
    },
    {
      title: t('成功率（下界）'),
      render: (_, row) =>
        `${formatPercent(row.success_rate)} (${formatPercent(row.success_lower_bound)})`,
    },
    {
      title: t('上游失败 / 429 / 结果不明'),
      render: (_, row) =>
        `${row.window.service_failure} / ${row.window.rate_limited} / ${row.window.unknown_failure}`,
    },
    {
      title: t('用户错误 / 客户端取消'),
      render: (_, row) =>
        `${row.window.user_error} / ${row.window.client_canceled}`,
    },
    {
      title: t('首字 P50 / P95'),
      render: (_, row) =>
        `${formatLatency(row.ttft_p50_ms)} / ${formatLatency(row.ttft_p95_ms)}`,
    },
    {
      title: t('完成 P95'),
      render: (_, row) => formatLatency(row.duration_p95_ms),
    },
  ];

  const sampleColumns = [
    {
      title: t('时间'),
      render: (_, row) => new Date(row.at * 1000).toLocaleString(),
    },
    { title: t('模型'), dataIndex: 'model' },
    {
      title: t('实际'),
      render: (_, row) =>
        `#${row.actual_channel_id} (${row.actual_group}) ${statusLabel(row.actual_status)} → ${row.actual_outcome}`,
    },
    {
      title: t('影子推荐'),
      render: (_, row) =>
        `#${row.shadow.channel_id} (${row.shadow.group}) ${reasonLabel(row.shadow.reason)}`,
    },
  ];

  return (
    <Space vertical align='start' style={{ width: '100%' }} spacing='medium'>
      {notice && (
        <Banner
          type={notice.type}
          description={notice.description}
          closeIcon={null}
        />
      )}
      {error && <Banner type='danger' description={error} />}
      <GroupOverviewCard
        selectedGroup={groupFilter}
        onSelectGroup={selectGroup}
      />
      <Card
        title={t('路由开关')}
        style={{ width: '100%' }}
        headerExtraContent={
          !root && <Text type='tertiary'>{t('仅超级管理员可修改')}</Text>
        }
      >
        {error ? (
          <Button onClick={load} loading={loading}>
            {t('刷新')}
          </Button>
        ) : routing ? (
          <Space vertical align='start' style={{ width: '100%' }}>
            <Space wrap>
              <Switch
                checked={routing.health_routing_enabled}
                disabled={!root || saving}
                onChange={(checked) =>
                  saveRouting(ROUTING_KEYS.health, checked)
                }
              />
              <Text strong>{t('智能路由总开关')}</Text>
              <Text type='tertiary'>
                {t(
                  '按原分组顺序和优先级选渠道，组内先用健康渠道；整组都不健康时直接用令牌的下一个分组，按实际分组计费。',
                )}
              </Text>
            </Space>
            <Space wrap>
              <Text strong>{t('探测比例')}</Text>
              <InputNumber
                min={0}
                max={20}
                value={routing.probe_percent}
                disabled={!root || saving}
                suffix='%'
                style={{ width: 120 }}
                onBlur={(event) => {
                  const value = Math.min(
                    20,
                    Math.max(0, Number(event.target.value) || 0),
                  );
                  if (value !== routing.probe_percent) {
                    saveRouting(ROUTING_KEYS.probe, value, {
                      probe_percent: value,
                    });
                  }
                }}
              />
              <Text type='tertiary'>
                {t('允许少量请求尝试不健康或未知线路以便恢复，0 表示关闭。')}
              </Text>
            </Space>
            <Space wrap>
              <Text strong>{t('不健康阈值')}</Text>
              <InputNumber
                min={50}
                max={99}
                value={routing.unhealthy_below_percent}
                disabled={!root || saving}
                suffix='%'
                style={{ width: 120 }}
                onBlur={(event) => {
                  const value = Math.min(
                    99,
                    Math.max(50, Number(event.target.value) || 90),
                  );
                  if (value !== routing.unhealthy_below_percent) {
                    saveRouting(ROUTING_KEYS.threshold, value, {
                      unhealthy_below_percent: value,
                    });
                  }
                }}
              />
              <Text type='tertiary'>
                {t(
                  '近 15 分钟满 10 次时，成功率低于阈值则避让。样本不足时看近 1 小时（满 10 次或失败至少 3 次）。近 24 小时零成功且失败至少 3 次也会避让。',
                )}
              </Text>
            </Space>
            <Space wrap>
              <Space wrap>
                <Text strong>{t('首字过慢倍数')}</Text>
                <InputNumber
                  min={0}
                  max={10}
                  step={0.5}
                  value={routing.slow_ttft_ratio}
                  disabled={!root || saving}
                  style={{ width: 120 }}
                  onBlur={(event) => {
                    const raw = Number(event.target.value);
                    const value =
                      raw <= 0 ? 0 : Math.min(10, Math.max(1.2, raw || 2));
                    if (value !== routing.slow_ttft_ratio) {
                      saveRouting(ROUTING_KEYS.slowRatio, value, {
                        slow_ttft_ratio: value,
                      });
                    }
                  }}
                />
              </Space>
              <Space wrap>
                <Text strong>{t('首字过慢下限')}</Text>
                <InputNumber
                  min={1}
                  max={120}
                  value={routing.slow_ttft_min_seconds}
                  disabled={!root || saving}
                  suffix='s'
                  style={{ width: 120 }}
                  onBlur={(event) => {
                    const value = Math.min(
                      120,
                      Math.max(1, Number(event.target.value) || 10),
                    );
                    if (value !== routing.slow_ttft_min_seconds) {
                      saveRouting(ROUTING_KEYS.slowMin, value, {
                        slow_ttft_min_seconds: value,
                      });
                    }
                  }}
                />
              </Space>
              <Text type='tertiary'>
                {t(
                  '最近 15 分钟首字 P75 达到同模型其他渠道的这个倍数、且不低于下限时，视为不健康；倍数填 0 关闭。双方各需至少 10 次首字样本。',
                )}
              </Text>
            </Space>
            <Space wrap>
              <Space wrap>
                <Text strong>{t('流式无进展超时')}</Text>
                <InputNumber
                  ref={stallInputRef}
                  min={0}
                  max={600}
                  step={10}
                  precision={0}
                  keepFocus={true}
                  value={stallDraft}
                  disabled={!root || saving}
                  suffix='s'
                  style={{ width: 120 }}
                  aria-label={t('流式无进展超时')}
                  onChange={setStallDraft}
                  onBlur={(event) => {
                    commitStreamStall(event.target.value);
                  }}
                  onKeyDown={(event) => {
                    if (
                      event.key === 'Enter' &&
                      !event.nativeEvent?.isComposing
                    )
                      event.target.blur();
                  }}
                />
              </Space>
              <Text type='tertiary'>
                {t(
                  '开流后超过该秒数未收到上游有效输出增量（忽略心跳与空行）时主动判定超时：退款、释放当前会话亲和并计入智能路由失败证据。0 表示关闭，其他值为 30–600 秒。',
                )}
              </Text>
            </Space>
            {notice?.active && (
              <Text type='tertiary'>{streamAvoidanceHint(t, savedStall)}</Text>
            )}
          </Space>
        ) : (
          <Spin />
        )}
      </Card>
      <Space wrap>
        <Input
          placeholder={t('按模型筛选')}
          value={modelInput}
          onChange={setModelInput}
          onEnterPress={() => setModelFilter(modelInput.trim())}
          showClear
          onClear={() => setModelFilter('')}
          style={{ width: 260 }}
        />
        <Select
          value={minutes}
          onChange={setMinutes}
          prefix={t('渠道')}
          optionList={[
            { value: 15, label: t('最近 15 分钟') },
            { value: 60, label: t('最近 1 小时') },
            { value: 360, label: t('最近 6 小时') },
            { value: 1440, label: t('最近 24 小时') },
          ]}
        />
        <Select
          value={hours}
          onChange={setHours}
          prefix={t('影子决策')}
          optionList={[
            { value: 1, label: t('最近 1 小时') },
            { value: 24, label: t('最近 24 小时') },
            { value: 168, label: t('最近 7 天') },
            { value: 720, label: t('最近 30 天') },
          ]}
        />
        <Button onClick={() => setModelFilter(modelInput.trim())}>
          {t('查询')}
        </Button>
        <Button onClick={load} loading={loading}>
          {t('刷新')}
        </Button>
        {!!channelData?.snapshot_at && (
          <Text type={channelData?.snapshot_failing ? 'danger' : 'tertiary'}>
            {t('快照时间')} ·{' '}
            {new Date(channelData.snapshot_at * 1000).toLocaleString(
              i18n.language,
            )}
            {channelData.snapshot_failing && ` · ${t('刷新失败')}`}
          </Text>
        )}
      </Space>
      <Card title={t('影子决策对照')} style={{ width: '100%' }}>
        {shadowError && <Banner type='danger' description={shadowError} />}
        {shadowData?.start_time && (
          <Text type='tertiary' size='small'>
            {t('统计时段')} · {reportPeriod(shadowData, i18n.language)} ·{' '}
            {t('按小时')}
          </Text>
        )}
        <Table
          size='small'
          rowKey='model'
          loading={loading}
          columns={shadowColumns}
          dataSource={shadowData?.models || []}
          pagination={{ pageSize: 10 }}
          scroll={{ x: 'max-content' }}
          empty={t('暂无数据')}
        />
      </Card>
      <div ref={channelCard} style={{ width: '100%', scrollMarginTop: 72 }}>
        <Card
          title={t('渠道逐次尝试')}
          style={{ width: '100%' }}
          headerExtraContent={
            groupFilter && (
              <Tag
                color='blue'
                closable
                onClose={() => setGroupFilter('')}
                size='large'
              >
                {t('分组：{{group}}', { group: groupFilter })}
              </Tag>
            )
          }
        >
          <Table
            size='small'
            rowKey={(row) => `${row.model}-${row.channel_id}-${row.group}`}
            loading={loading}
            columns={channelColumns}
            dataSource={channelRows}
            pagination={{ pageSize: 20 }}
            scroll={{ x: 'max-content' }}
            empty={t('暂无数据')}
          />
          <Text type='tertiary' size='small'>
            {t(
              '表中成功率按分组和所选时段统计，下界仅供参考。当前状态按渠道和模型跨分组判断。',
            )}{' '}
            {t(
              '成功率计入成功、上游失败、429 和结果不明（未完整返回且无明确错误），不含用户错误和客户端取消；P50/P95 为保守估计。',
            )}{' '}
            {t('400 错误不计入健康统计。')}
          </Text>
        </Card>
      </div>
      <Card title={t('最近分歧样本（本实例）')} style={{ width: '100%' }}>
        <Table
          size='small'
          rowKey={(row, index) => `${row.at}-${index}`}
          loading={loading}
          columns={sampleColumns}
          dataSource={shadowData?.recent_disagreements || []}
          pagination={{ pageSize: 10 }}
          scroll={{ x: 'max-content' }}
          empty={t('暂无数据')}
        />
      </Card>
    </Space>
  );
}
