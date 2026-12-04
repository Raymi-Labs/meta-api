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
  useCallback,
  useEffect,
  useRef,
  useContext,
  useMemo,
  useState,
} from 'react';
import { Empty, TabPane, Tabs, Typography } from '@douyinfe/semi-ui';
import {
  IllustrationNoAccess,
  IllustrationNoAccessDark,
} from '@douyinfe/semi-illustrations';
import { useTranslation } from 'react-i18next';
import { API, showError, showWarning } from '../../helpers';
import { StatusContext } from '../../context/Status';
import { useSiteLanguage } from '../../hooks/common/useSiteLanguage';
import { useSetTheme, useTheme } from '../../context/Theme';
import ThemeToggle from '../../components/layout/headerbar/ThemeToggle';
import LanguageSelector from '../../components/layout/headerbar/LanguageSelector';
import { useLatestRequestGuard } from '../../hooks/common/useLatestRequestGuard';
import { getLogo, getSystemName } from '../../helpers/storage';
import {
  formatUsageQuota,
  formatNumber,
  formatTimestamp,
  formatExactNumber,
  getCacheSummaryText,
} from './UsageSharedBlocks';
import UsageQueryPanel from './UsageQueryPanel';
import UsageSingleResult from './UsageSingleResult';
import UsageAggregateResult from './UsageAggregateResult';

import {
  QUERY_MODES,
  PERIOD_OPTIONS,
  TOKEN_STATUS_MAP,
  PERIOD_LABELS,
  parseKeys,
  getDistribution,
  getPercent,
  mergeAggregateDetails,
  SHARE_TONES,
} from './usageResultHelpers';
import './usage.css';

const { Text } = Typography;

export default function Usage() {
  const { t } = useTranslation();
  const [statusState] = useContext(StatusContext);
  const { language: currentLang, changeLanguage: handleLanguageChange } =
    useSiteLanguage();
  const theme = useTheme();
  const setTheme = useSetTheme();
  const [queryMode, setQueryMode] = useState('single');
  const [queryValue, setQueryValue] = useState(
    () => new URLSearchParams(window.location.search).get('key')?.trim() || '',
  );
  const initialKeyRef = useRef(queryValue);

  useEffect(() => {
    if (!initialKeyRef.current) return;
    const url = new URL(window.location.href);
    url.searchParams.delete('key');
    window.history.replaceState(window.history.state, '', url);
  }, []);
  const [loading, setLoading] = useState(false);
  const [statsLoading, setStatsLoading] = useState(false);
  const [usageData, setUsageData] = useState(null);
  const [statsData, setStatsData] = useState(null);
  const [period, setPeriod] = useState('month');
  const [detailOpen, setDetailOpen] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailRows, setDetailRows] = useState([]);
  const [detailTotal, setDetailTotal] = useState(0);
  const [detailPage, setDetailPage] = useState(1);
  const [detailPageSize, setDetailPageSize] = useState(10);
  const usageRequestGuard = useLatestRequestGuard();
  const statsRequestGuard = useLatestRequestGuard();
  const detailRequestGuard = useLatestRequestGuard();

  const enabled = useMemo(() => {
    try {
      const modules = JSON.parse(statusState?.status?.HeaderNavModules || '{}');
      return modules.usage === true;
    } catch {
      return false;
    }
  }, [statusState?.status?.HeaderNavModules]);

  const systemName = getSystemName();
  const logo = getLogo();
  const queryModeConfig = useMemo(
    () => QUERY_MODES.find((item) => item.key === queryMode) || QUERY_MODES[0],
    [queryMode],
  );
  const periodLabel = useMemo(
    () =>
      t(PERIOD_OPTIONS.find((item) => item.key === period)?.label || '本月'),
    [period, t],
  );
  const activeSingleKey = useMemo(
    () => (usageData?.mode === 'single' ? usageData?.queryKeys?.[0] || '' : ''),
    [usageData],
  );

  const invalidKeys = useMemo(() => {
    const keys = new Set();
    [
      usageData?.invalid_keys,
      statsData?.invalid_keys,
      usageData?.missing_keys,
      statsData?.missing_keys,
    ].forEach((list) => {
      (list || []).forEach((item) =>
        keys.add(typeof item === 'string' ? item : item?.key),
      );
    });
    return [...keys].filter(Boolean);
  }, [statsData, usageData]);

  const handleThemeToggle = useCallback(
    (nextTheme) => {
      if (['light', 'dark', 'auto'].includes(nextTheme)) setTheme(nextTheme);
    },
    [setTheme],
  );

  const fetchStats = useCallback(async (mode, keys, nextPeriod) => {
    const endpoint =
      mode === 'single'
        ? '/api/usage/public_token/stats'
        : '/api/usage/public_token/stats/batch';
    const payload =
      mode === 'single'
        ? { key: keys[0], period: nextPeriod }
        : { keys, period: nextPeriod };
    const res = await API.post(endpoint, payload);
    return res.data?.success ? res.data.data : null;
  }, []);

  const resetDetailLogs = useCallback(() => {
    detailRequestGuard.createRequestId();
    setDetailOpen(false);
    setDetailLoading(false);
    setDetailRows([]);
    setDetailTotal(0);
    setDetailPage(1);
    setDetailPageSize(10);
  }, [detailRequestGuard]);

  const fetchDetailLogs = useCallback(
    async (
      page = 1,
      pageSize = detailPageSize,
      nextPeriod = period,
      keyOverride = activeSingleKey,
    ) => {
      const nextKey = keyOverride || activeSingleKey;
      if (!nextKey) return;
      const requestId = detailRequestGuard.createRequestId();
      setDetailLoading(true);
      try {
        const res = await API.post('/api/usage/public_token/logs', {
          key: nextKey,
          period: nextPeriod,
          page,
          page_size: pageSize,
        });
        if (!res.data?.success) {
          throw new Error(res.data?.message || t('加载调用明细失败'));
        }
        if (!detailRequestGuard.isLatestRequest(requestId)) {
          return;
        }
        const payload = res.data?.data || {};
        setDetailRows(payload.items || []);
        setDetailTotal(Number(payload.total || 0));
        setDetailPage(Number(payload.page || page));
        setDetailPageSize(Number(payload.page_size || pageSize));
      } catch {
        if (detailRequestGuard.isLatestRequest(requestId)) {
          showError(t('加载调用明细失败'));
        }
      } finally {
        if (detailRequestGuard.isLatestRequest(requestId)) {
          setDetailLoading(false);
        }
      }
    },
    [activeSingleKey, detailPageSize, detailRequestGuard, period, t],
  );

  const runQuery = useCallback(
    async (mode, nextPeriod = period, input = queryValue) => {
      const keys = parseKeys(input);
      if (!keys.length) return showError(t('请输入 API Key'));
      if (mode === 'single' && keys.length !== 1)
        return showWarning(t('单一模式仅支持一个 Key'));

      const requestId = usageRequestGuard.createRequestId();
      setLoading(true);
      setUsageData(null);
      setStatsData(null);
      resetDetailLogs();
      try {
        const usageEndpoint =
          mode === 'single'
            ? '/api/usage/public_token'
            : '/api/usage/public_token/batch';
        const usagePayload = mode === 'single' ? { key: keys[0] } : { keys };
        const [usageRes, nextStats] = await Promise.all([
          API.post(usageEndpoint, usagePayload),
          fetchStats(mode, keys, nextPeriod).catch(() => null),
        ]);
        if (!usageRequestGuard.isLatestRequest(requestId)) {
          return;
        }
        if (!usageRes.data?.success)
          return showError(usageRes.data?.message || t('查询失败'));
        setUsageData({ mode, queryKeys: keys, ...usageRes.data.data });
        setStatsData(nextStats);
      } catch {
        if (usageRequestGuard.isLatestRequest(requestId)) {
          showError(t('查询失败，请稍后重试'));
        }
      } finally {
        if (usageRequestGuard.isLatestRequest(requestId)) {
          setLoading(false);
        }
      }
    },
    [fetchStats, period, queryValue, resetDetailLogs, t, usageRequestGuard],
  );

  useEffect(() => {
    if (!enabled || !initialKeyRef.current) return;
    const key = initialKeyRef.current;
    initialKeyRef.current = '';
    runQuery('single', period, key);
  }, [enabled, period, runQuery]);

  const handlePeriodChange = useCallback(
    async (nextPeriod) => {
      setPeriod(nextPeriod);
      detailRequestGuard.createRequestId();
      if (!usageData?.queryKeys?.length) return;
      const requestId = statsRequestGuard.createRequestId();
      setStatsLoading(true);
      try {
        const nextStats = await fetchStats(
          usageData.mode,
          usageData.queryKeys,
          nextPeriod,
        );
        if (!statsRequestGuard.isLatestRequest(requestId)) {
          return;
        }
        setStatsData(nextStats);
        if (usageData.mode === 'single' && detailOpen) {
          await fetchDetailLogs(
            1,
            detailPageSize,
            nextPeriod,
            usageData.queryKeys[0],
          );
        }
      } catch {
        if (statsRequestGuard.isLatestRequest(requestId)) {
          showWarning(t('统计数据暂时不可用，已保留基础额度信息'));
        }
      } finally {
        if (statsRequestGuard.isLatestRequest(requestId)) {
          setStatsLoading(false);
        }
      }
    },
    [
      detailOpen,
      detailPageSize,
      fetchDetailLogs,
      fetchStats,
      detailRequestGuard,
      statsRequestGuard,
      t,
      usageData,
    ],
  );

  const singleStatus =
    usageData?.mode === 'single'
      ? TOKEN_STATUS_MAP[usageData.status] || { text: '未知', color: 'grey' }
      : null;
  const singleDistribution = getDistribution(statsData);
  const aggregateDistribution = getDistribution(
    statsData?.summary || statsData,
  );
  const aggregateDetails = useMemo(
    () =>
      usageData?.mode === 'aggregate'
        ? mergeAggregateDetails(usageData, statsData)
        : [],
    [statsData, usageData],
  );

  const aggregateSummary = useMemo(() => {
    const summary = {
      ...(usageData?.summary || {}),
      ...(statsData?.summary || {}),
    };
    if (usageData?.mode !== 'aggregate') return summary;
    return {
      total_granted:
        Number(summary.total_granted || 0) ||
        aggregateDetails.reduce(
          (sum, item) => sum + Number(item.total_granted || 0),
          0,
        ),
      total_used:
        Number(summary.total_used || 0) ||
        aggregateDetails.reduce(
          (sum, item) => sum + Number(item.total_used || 0),
          0,
        ),
      total_available:
        Number(summary.total_available || 0) ||
        aggregateDetails.reduce(
          (sum, item) => sum + Number(item.total_available || 0),
          0,
        ),
      period_quota: Number(summary.period_quota || 0),
      period_request_count: Number(summary.period_request_count || 0),
      rpm: Number(summary.rpm || 0),
      tpm: Number(summary.tpm || 0),
      valid_key_count: Number(
        summary.valid_key_count || summary.key_count || aggregateDetails.length,
      ),
    };
  }, [aggregateDetails, statsData, usageData]);

  const modelStats = useMemo(() => {
    const rows = [...(statsData?.model_stats || [])]
      .map((item) => ({
        ...item,
        quota: Number(item.quota || 0),
        count: Number(item.count || 0),
        prompt_tokens: Number(item.prompt_tokens || 0),
        completion_tokens: Number(item.completion_tokens || 0),
      }))
      .sort((a, b) => b.quota - a.quota);
    const totalQuota = rows.reduce((sum, row) => sum + row.quota, 0);
    return rows.map((item, index) => ({
      ...item,
      share: getPercent(item.quota, totalQuota),
      tone: SHARE_TONES[index % SHARE_TONES.length],
    }));
  }, [statsData]);

  const singleTokenItems = useMemo(() => {
    if (!statsData) return [];
    return [
      {
        key: 'input',
        label: t('输入 Token'),
        value: formatNumber(singleDistribution.input),
        rawValue: singleDistribution.input,
        percent: getPercent(singleDistribution.input, singleDistribution.total),
        tone: 'blue',
        alwaysVisible: true,
      },
      {
        key: 'completion',
        label: t('输出 Token'),
        value: formatNumber(singleDistribution.completion),
        rawValue: singleDistribution.completion,
        percent: getPercent(
          singleDistribution.completion,
          singleDistribution.total,
        ),
        tone: 'teal',
        alwaysVisible: true,
      },
      {
        key: 'cacheCreation',
        label: t('缓存创建 Token'),
        value: singleDistribution.cacheCreationSupported
          ? formatNumber(singleDistribution.cacheCreation)
          : t('未上报'),
        rawValue: singleDistribution.cacheCreation,
        percent: getPercent(
          singleDistribution.cacheCreation,
          singleDistribution.total,
        ),
        tone: 'gold',
        alwaysVisible: true,
        unavailable: !singleDistribution.cacheCreationSupported,
        meta: !singleDistribution.cacheCreationSupported
          ? t('当前模型或供应商未返回缓存创建统计')
          : null,
      },
      {
        key: 'cacheRead',
        label: t('缓存读取 Token'),
        value: formatNumber(singleDistribution.cacheRead),
        rawValue: singleDistribution.cacheRead,
        percent: getPercent(
          singleDistribution.cacheRead,
          singleDistribution.total,
        ),
        tone: 'violet',
        alwaysVisible: true,
      },
    ];
  }, [singleDistribution, statsData, t]);

  const aggregateTokenItems = useMemo(() => {
    if (!statsData) return [];
    return [
      {
        key: 'input',
        label: t('输入 Token'),
        value: formatNumber(aggregateDistribution.input),
        rawValue: aggregateDistribution.input,
        percent: getPercent(
          aggregateDistribution.input,
          aggregateDistribution.total,
        ),
        tone: 'blue',
        alwaysVisible: true,
      },
      {
        key: 'completion',
        label: t('输出 Token'),
        value: formatNumber(aggregateDistribution.completion),
        rawValue: aggregateDistribution.completion,
        percent: getPercent(
          aggregateDistribution.completion,
          aggregateDistribution.total,
        ),
        tone: 'teal',
        alwaysVisible: true,
      },
      {
        key: 'cacheCreation',
        label: t('缓存创建 Token'),
        value: aggregateDistribution.cacheCreationSupported
          ? formatNumber(aggregateDistribution.cacheCreation)
          : t('未上报'),
        rawValue: aggregateDistribution.cacheCreation,
        percent: getPercent(
          aggregateDistribution.cacheCreation,
          aggregateDistribution.total,
        ),
        tone: 'gold',
        alwaysVisible: true,
        unavailable: !aggregateDistribution.cacheCreationSupported,
        meta: !aggregateDistribution.cacheCreationSupported
          ? t('当前模型或供应商未返回缓存创建统计')
          : null,
      },
      {
        key: 'cacheRead',
        label: t('缓存读取 Token'),
        value: formatNumber(aggregateDistribution.cacheRead),
        rawValue: aggregateDistribution.cacheRead,
        percent: getPercent(
          aggregateDistribution.cacheRead,
          aggregateDistribution.total,
        ),
        tone: 'violet',
        alwaysVisible: true,
      },
    ];
  }, [aggregateDistribution, statsData, t]);

  const modelShareItems = useMemo(
    () =>
      modelStats.map((item) => ({
        key: item.model,
        label: item.model,
        value: formatUsageQuota(item.quota || 0),
        rawValue: item.quota,
        percent: item.share,
        tone: item.tone,
        meta: `${formatNumber(item.count)} ${t('次请求')} · ${formatNumber(item.prompt_tokens)} / ${formatNumber(item.completion_tokens)} Token`,
      })),
    [modelStats, t],
  );

  const singlePackageText = useMemo(() => {
    if (!usageData?.package_enabled) return t('当前 Key 未启用套餐限制');
    return `${t(PERIOD_LABELS[usageData.package_period] || usageData.package_period || '无')} · ${usageData.package_next_reset_time ? `${t('下次重置')} ${formatTimestamp(usageData.package_next_reset_time)}` : t('暂无重置时间')}`;
  }, [t, usageData]);

  const detailColumns = useMemo(
    () => [
      {
        title: t('时间'),
        dataIndex: 'created_at',
        key: 'created_at',
        width: 176,
        render: (value) => formatTimestamp(value) || '-',
      },
      {
        title: t('模型'),
        dataIndex: 'model_name',
        key: 'model_name',
        width: 170,
        render: (value, record) => (
          <div className='usage-log-primary-cell'>
            <strong>{value || '-'}</strong>
            <span>{record?.is_stream ? t('流式') : t('非流式')}</span>
          </div>
        ),
      },
      {
        title: t('耗时'),
        dataIndex: 'use_time',
        key: 'use_time',
        width: 90,
        render: (value) =>
          Number(value || 0) > 0 ? `${value}${t('秒')}` : '-',
      },
      {
        title: t('输入 Token'),
        dataIndex: 'prompt_tokens',
        key: 'prompt_tokens',
        width: 180,
        render: (value, record) => {
          const cacheSummary = getCacheSummaryText(record, t);
          return (
            <div className='usage-log-token-cell'>
              <strong>{formatExactNumber(value)}</strong>
              {cacheSummary ? (
                <span className='usage-log-cache'>{cacheSummary}</span>
              ) : null}
            </div>
          );
        },
      },
      {
        title: t('输出 Token'),
        dataIndex: 'completion_tokens',
        key: 'completion_tokens',
        width: 120,
        render: (value) => formatExactNumber(value),
      },
      {
        title: t('费用'),
        dataIndex: 'quota',
        key: 'quota',
        width: 110,
        render: (value) => formatUsageQuota(value || 0),
      },
      {
        title: t('详情'),
        dataIndex: 'content',
        key: 'content',
        render: (value) => (
          <div className='usage-log-detail'>{value || '-'}</div>
        ),
      },
    ],
    [t],
  );

  const handleToggleDetails = useCallback(async () => {
    const nextOpen = !detailOpen;
    setDetailOpen(nextOpen);
    if (nextOpen && !detailRows.length && activeSingleKey) {
      await fetchDetailLogs(1, detailPageSize, period, activeSingleKey);
    }
  }, [
    activeSingleKey,
    detailOpen,
    detailPageSize,
    detailRows.length,
    fetchDetailLogs,
    period,
  ]);

  const handleDetailPageChange = useCallback(
    (page) => {
      fetchDetailLogs(page, detailPageSize);
    },
    [detailPageSize, fetchDetailLogs],
  );

  const handleDetailPageSizeChange = useCallback(
    (pageSize) => {
      fetchDetailLogs(1, pageSize);
    },
    [fetchDetailLogs],
  );

  const renderPeriodTabs = () => (
    <Tabs
      className='usage-period-tabs'
      type='button'
      size='small'
      activeKey={period}
      onChange={handlePeriodChange}
    >
      {PERIOD_OPTIONS.map((option) => (
        <TabPane key={option.key} tab={t(option.label)} itemKey={option.key} />
      ))}
    </Tabs>
  );

  return (
    <div className='usage-page'>
      <div className='usage-shell'>
        <header className='usage-console-head'>
          <div className='usage-console-brand'>
            <a className='usage-brand' href='/'>
              {logo && <img className='usage-brand__logo' src={logo} alt='' />}
              <span>{systemName}</span>
            </a>
            <h1>{t('公开额度查询')}</h1>
          </div>
          <div className='usage-toolbar__inner'>
            <LanguageSelector
              currentLang={currentLang}
              onLanguageChange={handleLanguageChange}
              t={t}
            />
            <ThemeToggle
              theme={theme}
              onThemeToggle={handleThemeToggle}
              t={t}
            />
          </div>
        </header>
        <section className='usage-panel'>
          {enabled ? (
            <UsageQueryPanel
              t={t}
              queryModeConfig={queryModeConfig}
              queryMode={queryMode}
              setQueryMode={setQueryMode}
              resetDetailLogs={resetDetailLogs}
              queryValue={queryValue}
              setQueryValue={setQueryValue}
              runQuery={runQuery}
              loading={loading}
              invalidKeys={invalidKeys}
            />
          ) : (
            <div className='usage-empty-panel'>
              <Empty
                image={
                  <IllustrationNoAccess style={{ width: 140, height: 140 }} />
                }
                darkModeImage={
                  <IllustrationNoAccessDark
                    style={{ width: 140, height: 140 }}
                  />
                }
                title={t('功能未启用')}
                description={t('管理员未开启公开令牌额度查询功能')}
              />
            </div>
          )}
        </section>

        {enabled && usageData?.mode === 'single' ? (
          <UsageSingleResult
            t={t}
            renderPeriodTabs={renderPeriodTabs}
            singleStatus={singleStatus}
            usageData={usageData}
            singlePackageText={singlePackageText}
            periodLabel={periodLabel}
            statsData={statsData}
            singleDistribution={singleDistribution}
            singleTokenItems={singleTokenItems}
            statsLoading={statsLoading}
            modelShareItems={modelShareItems}
            detailTotal={detailTotal}
            handleToggleDetails={handleToggleDetails}
            detailOpen={detailOpen}
            detailColumns={detailColumns}
            detailRows={detailRows}
            detailLoading={detailLoading}
            detailPage={detailPage}
            detailPageSize={detailPageSize}
            handleDetailPageSizeChange={handleDetailPageSizeChange}
            handleDetailPageChange={handleDetailPageChange}
          />
        ) : null}

        {enabled && usageData?.mode === 'aggregate' ? (
          <UsageAggregateResult
            t={t}
            renderPeriodTabs={renderPeriodTabs}
            aggregateSummary={aggregateSummary}
            invalidKeys={invalidKeys}
            periodLabel={periodLabel}
            aggregateDistribution={aggregateDistribution}
            aggregateTokenItems={aggregateTokenItems}
            statsLoading={statsLoading}
            modelShareItems={modelShareItems}
            aggregateDetails={aggregateDetails}
          />
        ) : null}

        <footer className='usage-footer'>
          <Text type='tertiary' size='small'>
            {t('由 {{systemName}} 提供支持', { systemName })}
          </Text>
        </footer>
      </div>
    </div>
  );
}
