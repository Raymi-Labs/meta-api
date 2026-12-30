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

import {
  isVideoConsumption,
  videoLogSegments,
} from '../../helpers/videoPriceDisplay';
import { useState, useEffect, useMemo, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Modal } from '@douyinfe/semi-ui';
import {
  API,
  getTodayStartTimestamp,
  ADMIN_PERMISSIONS,
  hasAdminPerm,
  showError,
  showSuccess,
  timestamp2string,
  renderQuota,
  renderNumber,
  getLogOther,
  formatTimeRatioLogDetail,
  renderClaudeLogContent,
  renderLogContent,
  renderAudioModelPrice,
  renderClaudeModelPrice,
  renderModelPrice,
  renderTieredModelPrice,
} from '../../helpers';
import {
  getRequestFailureDetails,
  getCancellationDetails,
  getChatBudgetDetails,
} from '../../helpers/requestFailure';
import { copy } from '../../helpers/clipboard';
import { getResponseModelInfo } from '../../helpers/responseModel';
import {
  getCacheCreationBreakdown,
  getNonCachePromptTokens,
  promptTokensExcludeCache,
} from '../../helpers/cacheCreation';
import {
  createUsageLogQuerySession,
  readLogExportError,
} from '../../helpers/usageLogExport';
import {
  normalizeUsageLogFilters,
  normalizeUsageLogGroupOptions,
} from '../../helpers/usageLogQuery';
import {
  getEffectiveVisibleColumns,
  readUsageLogColumnMode,
  USAGE_LOG_COLUMN_MODE_STORAGE_KEY,
} from '../../helpers/usageLogView';
import { ITEMS_PER_PAGE } from '../../constants';
import { useTableCompactMode } from '../common/useTableCompactMode';

export const useLogsData = (
  admin = hasAdminPerm(ADMIN_PERMISSIONS.LOG_READ),
) => {
  const canExportAllLogs = hasAdminPerm(ADMIN_PERMISSIONS.LOG_EXPORT);
  const canReadLogContent = hasAdminPerm(ADMIN_PERMISSIONS.LOG_CONTENT_READ);
  const { t } = useTranslation();

  // Define column keys for selection
  const COLUMN_KEYS = {
    TIME: 'time',
    CHANNEL: 'channel',
    USERNAME: 'username',
    TOKEN: 'token',
    GROUP: 'group',
    TYPE: 'type',
    MODEL: 'model',
    USE_TIME: 'use_time',
    PROMPT: 'prompt',
    COMPLETION: 'completion',
    COST: 'cost',
    RETRY: 'retry',
    IP: 'ip',
    DETAILS: 'details',
  };

  // Basic state
  const [logs, setLogs] = useState([]);
  const [expandData, setExpandData] = useState({});
  const [showStat, setShowStat] = useState(false);
  const [loading, setLoading] = useState(false);
  const [exporting, setExporting] = useState(false);
  const exportInFlight = useRef(false);
  const [exportingContent, setExportingContent] = useState(false);
  const exportContentInFlight = useRef(false);
  const [contentLogModalVisible, setContentLogModalVisible] = useState(false);
  const [contentLogLoading, setContentLogLoading] = useState(false);
  const [contentLogError, setContentLogError] = useState('');
  const [contentLogData, setContentLogData] = useState(null);
  const [contentLogRequestId, setContentLogRequestId] = useState('');
  const contentLogRequestCounter = useRef(0);
  const [loadingStat, setLoadingStat] = useState(false);
  const [activePage, setActivePage] = useState(1);
  const [logCount, setLogCount] = useState(0);
  const [pageSize, setPageSize] = useState(ITEMS_PER_PAGE);
  const [logType, setLogType] = useState(0);
  const [groupOptions, setGroupOptions] = useState([]);
  const logsRequestCounter = useRef(0);
  const statRequestCounter = useRef(0);
  const topUsersRequestCounter = useRef(0);

  // User and admin
  const isAdminUser = admin;
  // Role-specific storage key to prevent different roles from overwriting each other
  const STORAGE_KEY = isAdminUser
    ? 'logs-table-columns-admin'
    : 'logs-table-columns-user';
  const BILLING_DISPLAY_MODE_STORAGE_KEY = isAdminUser
    ? 'logs-billing-display-mode-admin'
    : 'logs-billing-display-mode-user';

  // Statistics state
  const [stat, setStat] = useState({
    quota: 0,
    token: 0,
  });
  const [statError, setStatError] = useState('');
  const [listError, setListError] = useState('');
  const [groupPrivacy, setGroupPrivacy] = useState(() => {
    try {
      return localStorage.getItem('usage-logs-group-privacy') === 'true';
    } catch {
      return false;
    }
  });
  const aliveRef = useRef(true);
  const lastPageRequest = useRef({ page: 1, size: ITEMS_PER_PAGE });

  // Form state
  const [formApi, setFormApi] = useState(null);
  let now = new Date();
  const [usageLink] = useState(() => {
    const q = new URLSearchParams(window.location.search);
    if (!isAdminUser || q.get('source') !== 'channel-usage') return null;
    const start = Number(q.get('start_time')),
      end = Number(q.get('end_time'));
    const ids = (q.get('channel_ids') || '')
      .split(',')
      .filter((id) => /^\d+$/.test(id));
    if (
      !Number.isInteger(start) ||
      !Number.isInteger(end) ||
      start <= 0 ||
      end <= start ||
      end - start > 30 * 86400 ||
      !ids.length
    )
      return null;
    return {
      start,
      end,
      ids,
      model: q.get('model') || '',
      group: q.get('group') || '',
    };
  });
  const [formInitValues] = useState(() => ({
    username: '',
    token_name: '',
    model_name: usageLink?.model || '',
    channel: '',
    channel_ids: [],
    channel_keyword: usageLink?.ids.join(',') || '',
    group_vendor: '',
    group: usageLink?.group || '',
    request_id: '',
    payer: '',
    dateRange: usageLink
      ? [timestamp2string(usageLink.start), timestamp2string(usageLink.end - 1)]
      : [
          timestamp2string(getTodayStartTimestamp()),
          timestamp2string(now.getTime() / 1000 + 3600),
        ],
    logType: '0',
  }));
  const appliedRef = useRef(null);
  if (!appliedRef.current)
    appliedRef.current = normalizeUsageLogFilters(formInitValues);
  const [appliedFilters, setAppliedFilters] = useState(appliedRef.current);

  // Get default column visibility based on user role
  const getDefaultColumnVisibility = () => {
    return {
      [COLUMN_KEYS.TIME]: true,
      [COLUMN_KEYS.CHANNEL]: isAdminUser,
      [COLUMN_KEYS.USERNAME]: isAdminUser,
      [COLUMN_KEYS.TOKEN]: true,
      [COLUMN_KEYS.GROUP]: true,
      [COLUMN_KEYS.TYPE]: true,
      [COLUMN_KEYS.MODEL]: true,
      [COLUMN_KEYS.USE_TIME]: true,
      [COLUMN_KEYS.PROMPT]: true,
      [COLUMN_KEYS.COMPLETION]: true,
      [COLUMN_KEYS.COST]: true,
      [COLUMN_KEYS.RETRY]: isAdminUser,
      [COLUMN_KEYS.IP]: true,
      [COLUMN_KEYS.DETAILS]: true,
    };
  };

  const getInitialVisibleColumns = () => {
    const defaults = getDefaultColumnVisibility();
    const savedColumns = localStorage.getItem(STORAGE_KEY);

    if (!savedColumns) {
      return defaults;
    }

    try {
      const parsed = JSON.parse(savedColumns);
      const merged = { ...defaults, ...parsed };

      if (!isAdminUser) {
        merged[COLUMN_KEYS.CHANNEL] = false;
        merged[COLUMN_KEYS.USERNAME] = false;
        merged[COLUMN_KEYS.RETRY] = false;
      }

      return merged;
    } catch (e) {
      console.error('Failed to parse saved column preferences', e);
      return defaults;
    }
  };

  const getInitialBillingDisplayMode = () => {
    const savedMode = localStorage.getItem(BILLING_DISPLAY_MODE_STORAGE_KEY);
    if (savedMode === 'price' || savedMode === 'ratio') {
      return savedMode;
    }
    return localStorage.getItem('quota_display_type') === 'TOKENS'
      ? 'ratio'
      : 'price';
  };

  // Column visibility state
  const [visibleColumns, setVisibleColumns] = useState(
    getInitialVisibleColumns,
  );
  const [columnViewMode, setColumnViewMode] = useState(() =>
    readUsageLogColumnMode(isAdminUser, localStorage),
  );
  const effectiveVisibleColumns = useMemo(
    () =>
      getEffectiveVisibleColumns(
        visibleColumns,
        columnViewMode,
        COLUMN_KEYS,
        isAdminUser,
      ),
    [visibleColumns, columnViewMode, COLUMN_KEYS, isAdminUser],
  );
  const [showColumnSelector, setShowColumnSelector] = useState(false);
  const openColumnSelector = () => {
    if (!isAdminUser) setColumnViewMode('full');
    setShowColumnSelector(true);
  };
  const [billingDisplayMode, setBillingDisplayMode] = useState(
    getInitialBillingDisplayMode,
  );

  // Compact mode
  const [compactMode, setCompactMode] = useTableCompactMode('logs');

  // User info modal state
  const [showUserInfo, setShowUserInfoModal] = useState(false);
  const [userInfoData, setUserInfoData] = useState(null);

  // Channel affinity usage cache stats modal state (admin only)
  const [
    showChannelAffinityUsageCacheModal,
    setShowChannelAffinityUsageCacheModal,
  ] = useState(false);
  const [channelAffinityUsageCacheTarget, setChannelAffinityUsageCacheTarget] =
    useState(null);

  // Top users drawer state (admin only)
  const [showTopUsersDrawer, setShowTopUsersDrawer] = useState(false);
  const [topUsersLoading, setTopUsersLoading] = useState(false);
  const [topUsersError, setTopUsersError] = useState(false);
  const [topUsersData, setTopUsersData] = useState({
    by_quota: [],
    by_requests: [],
  });
  const [topUsersViewMode, setTopUsersViewMode] = useState('both');
  const [topUsersQuotaOrder, setTopUsersQuotaOrder] = useState('desc');
  const [topUsersRequestOrder, setTopUsersRequestOrder] = useState('desc');
  const [topUsersLimit, setTopUsersLimit] = useState(10);

  // Persist column settings to the role-specific STORAGE_KEY
  useEffect(() => {
    if (Object.keys(visibleColumns).length > 0) {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(visibleColumns));
    }
  }, [visibleColumns]);

  useEffect(() => {
    if (isAdminUser) return;
    try {
      localStorage.setItem(USAGE_LOG_COLUMN_MODE_STORAGE_KEY, columnViewMode);
    } catch {
      // The selected view still works when browser storage is unavailable.
    }
  }, [isAdminUser, columnViewMode]);

  useEffect(() => {
    localStorage.setItem(BILLING_DISPLAY_MODE_STORAGE_KEY, billingDisplayMode);
  }, [BILLING_DISPLAY_MODE_STORAGE_KEY, billingDisplayMode]);

  // 获取表单值的辅助函数，确保所有值都是字符串
  const getFormValues = () =>
    normalizeUsageLogFilters(formApi ? formApi.getValues() : formInitValues);

  const buildQueryString = (params) => {
    const query = new URLSearchParams();
    Object.entries(params).forEach(([key, value]) => {
      query.set(
        key,
        value === undefined || value === null ? '' : String(value),
      );
    });
    return query.toString();
  };

  const normalizeLogQueryValues = () => appliedRef.current;

  const querySessionRef = useRef(null);
  const getQuerySession = () => {
    const values = normalizeLogQueryValues();
    if (querySessionRef.current?.values !== values) {
      const readPage = async (params, page, size) => {
        if (!aliveRef.current || appliedRef.current !== values)
          throw new Error('加载日志失败');
        const url = `${isAdminUser ? '/api/log/' : '/api/log/self/'}?${buildQueryString({ ...params, p: page, page_size: size })}`;
        const { data } = await API.get(url, {
          disableDuplicate: true,
          skipErrorHandler: true,
        });
        return data;
      };
      querySessionRef.current = {
        values,
        session: createUsageLogQuerySession(
          values,
          isAdminUser,
          readPage,
          usageLink?.model,
        ),
      };
    }
    return querySessionRef.current.session;
  };

  const loadGroups = async () => {
    const url = isAdminUser ? '/api/group/' : '/api/user/self/groups';
    try {
      const res = await API.get(url);
      const { success, message, data } = res.data || {};
      if (success) {
        setGroupOptions(normalizeUsageLogGroupOptions(data));
      } else {
        showError(t(message || '加载分组失败'));
      }
    } catch (error) {
      showError(error?.message || t('加载分组失败'));
    }
  };

  const loadTopUsers = async () => {
    if (!isAdminUser) {
      return;
    }
    const reqId = ++topUsersRequestCounter.current;
    setTopUsersLoading(true);
    setTopUsersError(false);
    setTopUsersData({ by_quota: [], by_requests: [] });
    try {
      const params = new URLSearchParams({
        ...(await getQuerySession().parameters()),
        view_mode: topUsersViewMode,
        quota_order: topUsersQuotaOrder,
        request_order: topUsersRequestOrder,
        limit: String(topUsersLimit),
      });
      if (reqId !== topUsersRequestCounter.current || !aliveRef.current) return;
      const res = await API.get(`/api/log/top-users?${params.toString()}`);
      if (reqId !== topUsersRequestCounter.current) {
        return;
      }
      const { success, data } = res.data || {};
      if (success) {
        setTopUsersData({
          by_quota: data?.by_quota || [],
          by_requests: data?.by_requests || [],
        });
      } else {
        setTopUsersError(true);
      }
    } catch (error) {
      if (reqId !== topUsersRequestCounter.current) {
        return;
      }
      setTopUsersError(true);
    } finally {
      if (reqId === topUsersRequestCounter.current) {
        setTopUsersLoading(false);
      }
    }
  };

  const openTopUsersDrawer = () => {
    setShowTopUsersDrawer(true);
  };

  const selectTopUser = async (username) => {
    if (!formApi || !username) {
      return;
    }
    const values = { ...appliedRef.current, username: `name:${username}` };
    formApi.setValues({
      ...values,
      logType: String(values.logType),
      dateRange: [values.start_timestamp, values.end_timestamp],
      channel_ids: values.channel_ids ? values.channel_ids.split(',') : [],
    });
    setShowTopUsersDrawer(false);
    await applyFilters(values);
  };

  const [groupSummaryVisible, setGroupSummaryVisible] = useState(false);
  const [groupSummaryLoading, setGroupSummaryLoading] = useState(false);
  const [groupSummaryRows, setGroupSummaryRows] = useState([]);
  const [groupSummaryError, setGroupSummaryError] = useState('');
  const groupSummaryRequest = useRef(0);
  const openGroupSummary = async () => {
    if (!isAdminUser) return;
    const id = ++groupSummaryRequest.current;
    setGroupSummaryVisible(true);
    setGroupSummaryLoading(true);
    setGroupSummaryRows([]);
    setGroupSummaryError('');
    try {
      const params = await getQuerySession().parameters();
      if (id !== groupSummaryRequest.current || !aliveRef.current) return;
      const { data } = await API.get(
        `/api/log/group-summary?${buildQueryString(params)}`,
      );
      if (id !== groupSummaryRequest.current) return;
      if (!data.success) throw new Error(data.message);
      setGroupSummaryRows(data.data || []);
    } catch (error) {
      if (id === groupSummaryRequest.current)
        setGroupSummaryError(error.message);
    } finally {
      if (id === groupSummaryRequest.current) setGroupSummaryLoading(false);
    }
  };

  // Statistics functions
  const getLogStat = async (reqId) => {
    const query = buildQueryString(await getQuerySession().parameters());
    if (reqId !== statRequestCounter.current || !aliveRef.current) return;
    const { data: response } = await API.get(
      `${isAdminUser ? '/api/log/stat' : '/api/log/self/stat'}?${query}`,
    );
    if (reqId !== statRequestCounter.current) {
      return;
    }
    const { success, message, data } = response;
    if (success && data && typeof data === 'object') {
      setStat(data);
    } else {
      throw new Error(message || t('加载统计失败'));
    }
  };

  const handleEyeClick = async () => {
    const reqId = ++statRequestCounter.current;
    setLoadingStat(true);
    setStatError('');
    setShowStat(false);
    setStat({
      quota: 0,
      rpm: 0,
      tpm: 0,
      cache_hit_rate: 0,
      cache_global_rate: 0,
    });
    try {
      await getLogStat(reqId);
      if (reqId === statRequestCounter.current) {
        setShowStat(true);
      }
    } catch (error) {
      if (reqId === statRequestCounter.current) {
        setStatError(error?.message || t('加载统计失败'));
        showError(error?.message || t('加载统计失败'));
      }
    } finally {
      if (reqId === statRequestCounter.current) {
        setLoadingStat(false);
      }
    }
  };

  // User info function
  const showUserInfoFunc = async (userId) => {
    // Global log access does not imply user directory access.
    if (!isAdminUser || !hasAdminPerm(ADMIN_PERMISSIONS.USER_READ)) {
      return;
    }
    const res = await API.get(`/api/user/${userId}`);
    const { success, message, data } = res.data;
    if (!aliveRef.current) return;
    if (success) {
      setUserInfoData(data);
      setShowUserInfoModal(true);
    } else {
      showError(message);
    }
  };

  const openChannelAffinityUsageCacheModal = (affinity) => {
    const a = affinity || {};
    setChannelAffinityUsageCacheTarget({
      rule_name: a.rule_name || a.reason || '',
      using_group: a.using_group || '',
      key_hint: a.key_hint || '',
      key_fp: a.key_fp || '',
    });
    setShowChannelAffinityUsageCacheModal(true);
  };

  // Format logs data
  const setLogsFormat = (logs) => {
    const requestConversionDisplayValue = (conversionChain) => {
      const chain = Array.isArray(conversionChain)
        ? conversionChain.filter(Boolean)
        : [];
      if (chain.length <= 1) {
        return t('原生格式');
      }
      return `${chain.join(' -> ')}`;
    };

    let expandDatesLocal = {};
    for (let i = 0; i < logs.length; i++) {
      logs[i].timestamp2string = timestamp2string(logs[i].created_at);
      logs[i].key = logs[i].id;
      let other = getLogOther(logs[i].other);
      const promptExcludesCache = promptTokensExcludeCache({
        ...other,
        prompt_tokens: logs[i].prompt_tokens,
      });
      const useCachePartitionBilling =
        promptExcludesCache || getCacheCreationBreakdown(other || {}).total > 0;
      let expandDataLocal = [];

      if ([1, 3, 4].includes(logs[i].type) && logs[i].content) {
        expandDataLocal.push({
          key: t('详情'),
          value: logs[i].content,
        });
      }

      if (
        isAdminUser &&
        (logs[i].type === 0 || logs[i].type === 2 || logs[i].type === 6)
      ) {
        expandDataLocal.push({
          key: t('渠道信息'),
          value: `${logs[i].channel} - ${logs[i].channel_name || '[未知]'}`,
        });
      }
      if (logs[i].request_id) {
        expandDataLocal.push({
          key: t('Request ID'),
          value: logs[i].request_id,
        });
      }
      if (isAdminUser && other?.admin_info) {
        for (const key of [
          'claude_message_id',
          'claude_primary_refusal_category',
          'claude_refusal_category',
        ]) {
          if (other.admin_info[key])
            expandDataLocal.push({ key, value: other.admin_info[key] });
        }
      }
      if (isAdminUser && other?.admin_info?.preconsume) {
        expandDataLocal.push({
          key: t('请求预扣费额度'),
          value: JSON.stringify(other.admin_info.preconsume, null, 2),
        });
      }
      if (logs[i].type === 5) {
        expandDataLocal.push(...getRequestFailureDetails(logs[i], t));
        if (isAdminUser) {
          expandDataLocal.push(...getCancellationDetails(other, t));
          expandDataLocal.push(...getChatBudgetDetails(other, t));
        }
        if (isAdminUser && other?.admin_info?.error_message) {
          expandDataLocal.push({
            key: t('管理员错误详情'),
            value: other.admin_info.error_message,
          });
        }
      }
      const attempts = other?.admin_info?.attempts;
      if (
        isAdminUser &&
        attempts?.length &&
        (logs[i].type === 5 ||
          attempts.some((entry) => entry.upstream?.output_budget))
      ) {
        expandDataLocal.push({
          key: t('渠道尝试记录'),
          value: JSON.stringify(attempts, null, 2),
        });
      }
      const fallback = other?.claude_fallback;
      if (fallback) {
        expandDataLocal.push({
          key: t('实际模型'),
          value: fallback.serving_model || '—',
        });
        for (const attempt of fallback.attempts || []) {
          const costLabel = fallback.settled ? t('费用') : t('预计费用');
          expandDataLocal.push({
            key: attempt.model,
            value: [
              `${t('输入 Tokens')} ${attempt.input_tokens}`,
              `${t('输出 Tokens')} ${attempt.output_tokens}`,
              `${t('缓存 Tokens')} ${attempt.cache_read_input_tokens}`,
              `${t('缓存创建 Tokens')} ${attempt.cache_creation_input_tokens}`,
              `${costLabel} ${renderQuota(attempt.quota, 6)}`,
            ].join(' · '),
          });
        }
        if (fallback.incomplete_usage) {
          expandDataLocal.push({
            key: t('用量'),
            value: t('上游未提供完整的逐次用量'),
          });
        }
      }
      if (other?.ws || other?.audio) {
        expandDataLocal.push({
          key: t('语音输入'),
          value: other.audio_input,
        });
        expandDataLocal.push({
          key: t('语音输出'),
          value: other.audio_output,
        });
        expandDataLocal.push({
          key: t('文字输入'),
          value: other.text_input,
        });
        expandDataLocal.push({
          key: t('文字输出'),
          value: other.text_output,
        });
      }
      if (other?.cache_tokens > 0) {
        expandDataLocal.push({
          key: t('缓存 Tokens'),
          value: other.cache_tokens,
        });
      }
      if (other?.cache_creation_tokens > 0) {
        expandDataLocal.push({
          key: t('缓存创建 Tokens'),
          value: other.cache_creation_tokens,
        });
      }
      const timeRatioDetail = formatTimeRatioLogDetail(other, t);
      if (timeRatioDetail) {
        expandDataLocal.push({
          key: t('时间倍率'),
          value: timeRatioDetail,
        });
      }
      if (logs[i].type === 2) {
        if (
          !other?.claude_fallback &&
          other?.billing_mode !== 'tiered_expr' &&
          !isVideoConsumption(logs[i], other)
        ) {
          expandDataLocal.push({
            key: t('日志详情'),
            value: useCachePartitionBilling
              ? renderClaudeLogContent({
                  ...other,
                  displayMode: billingDisplayMode,
                })
              : renderLogContent({ ...other, displayMode: billingDisplayMode }),
          });
        }
        if (other?.image_generation_call === true) {
          const imageGenerationParts = [t('已调用 image_generation')];
          if (other?.image_generation_call_count > 0) {
            imageGenerationParts.push(
              `${t('调用次数')}：${other.image_generation_call_count}`,
            );
          }
          if (other?.image_generation_call_size) {
            imageGenerationParts.push(
              `${t('尺寸')}：${other.image_generation_call_size}`,
            );
          }
          if (other?.image_generation_call_quality) {
            imageGenerationParts.push(
              `${t('质量')}：${other.image_generation_call_quality}`,
            );
          }
          if (other?.image_generation_call_price > 0) {
            imageGenerationParts.push(
              `${t('工具费用')}：$${Number(other.image_generation_call_price).toFixed(6)}`,
            );
          }
          expandDataLocal.push({
            key: t('图片生成工具调用'),
            value: imageGenerationParts.join('，'),
          });
        }
        if (logs[i]?.content) {
          expandDataLocal.push({
            key: t('其他详情'),
            value: logs[i].content,
          });
        }
        if (isAdminUser && other?.reject_reason) {
          expandDataLocal.push({
            key: t('拦截原因'),
            value: other.reject_reason,
          });
        }
      }
      if (logs[i].type === 2) {
        let modelMapped =
          other?.is_model_mapped &&
          other?.upstream_model_name &&
          other?.upstream_model_name !== '';
        if (modelMapped) {
          expandDataLocal.push({
            key: t('请求并计费模型'),
            value: logs[i].model_name,
          });
          expandDataLocal.push({
            key: t('映射后模型'),
            value: other.upstream_model_name,
          });
        }

        const observed = getResponseModelInfo(other, logs[i].model_name);
        if (observed && !other?.claude_fallback) {
          expandDataLocal.push({
            key: t('上游声明模型'),
            value: observed.returned,
          });
          expandDataLocal.push({
            key: t('统计说明'),
            value: t(
              observed.mismatch
                ? '上游声明与请求或映射模型不匹配，仅供排查，不影响计费。'
                : '模型名称来自上游声明，不能据此验证实际模型身份。',
            ),
          });
        }

        const isViolationFeeLog =
          other?.violation_fee === true ||
          Boolean(other?.violation_fee_code) ||
          Boolean(other?.violation_fee_marker);

        let content = '';
        if (
          !isViolationFeeLog &&
          !other?.claude_fallback &&
          other?.billing_mode !== 'tiered_expr' &&
          !isVideoConsumption(logs[i], other)
        ) {
          const logOpts = {
            ...other,
            prompt_tokens: logs[i].prompt_tokens,
            completion_tokens: logs[i].completion_tokens,
            displayMode: billingDisplayMode,
          };
          if (other?.ws || other?.audio) {
            content = renderAudioModelPrice(logOpts);
          } else if (useCachePartitionBilling) {
            content = renderClaudeModelPrice({
              ...logOpts,
              prompt_tokens: getNonCachePromptTokens(logOpts),
            });
          } else {
            content = renderModelPrice(logOpts);
          }
          expandDataLocal.push({
            key: t('计费过程'),
            value: content,
          });
        }
        if (isVideoConsumption(logs[i], other)) {
          expandDataLocal.push({
            key: t('计费过程'),
            value: videoLogSegments(logs[i], other, renderQuota, t)
              .map((s) => s.text)
              .join(' · '),
          });
        }
        if (
          ['priority', 'ultrafast'].includes(other?.requested_service_tier) &&
          Number.isFinite(other?.service_tier_multiplier)
        ) {
          expandDataLocal.push({
            key: t('速度档位'),
            value: `${other.requested_service_tier === 'priority' ? 'Fast' : 'UltraFast'} ×${other.service_tier_multiplier}`,
          });
        }
        if (other?.reasoning_effort) {
          expandDataLocal.push({
            key: t('Reasoning Effort'),
            value: other.reasoning_effort,
          });
        }
        if (other?.billing_mode === 'tiered_expr' && other?.expr_b64) {
          expandDataLocal.push({
            key: t('计费过程'),
            value: renderTieredModelPrice({
              ...other,
              prompt_tokens: logs[i].prompt_tokens,
              completion_tokens: logs[i].completion_tokens,
              quota: logs[i].quota,
              displayMode: billingDisplayMode,
            }),
          });
        }
      }
      if (logs[i].type === 6) {
        if (other?.task_id) {
          expandDataLocal.push({
            key: t('任务ID'),
            value: other.task_id,
          });
        }
        if (other?.reason) {
          expandDataLocal.push({
            key: t('失败原因'),
            value: (
              <div
                style={{
                  maxWidth: 600,
                  whiteSpace: 'normal',
                  wordBreak: 'break-word',
                  lineHeight: 1.6,
                }}
              >
                {other.reason}
              </div>
            ),
          });
        }
      }
      if (logs[i].type !== 5 && other?.request_path) {
        expandDataLocal.push({
          key: t('请求路径'),
          value: other.request_path,
        });
      }
      if (other?.billing_source === 'subscription') {
        const planId = other?.subscription_plan_id;
        const planTitle = other?.subscription_plan_title || '';
        const subscriptionId = other?.subscription_id;
        const unit = t('额度');
        const pre = other?.subscription_pre_consumed ?? 0;
        const postDelta = other?.subscription_post_delta ?? 0;
        const finalConsumed = other?.subscription_consumed ?? pre + postDelta;
        const remain = other?.subscription_remain;
        const total = other?.subscription_total;
        // Use multiple Description items to avoid an overlong single line.
        if (planId) {
          expandDataLocal.push({
            key: t('订阅套餐'),
            value: `#${planId} ${planTitle}`.trim(),
          });
        }
        if (subscriptionId) {
          expandDataLocal.push({
            key: t('订阅实例'),
            value: `#${subscriptionId}`,
          });
        }
        const settlementLines = [
          `${t('预扣')}：${pre} ${unit}`,
          `${t('结算差额')}：${postDelta > 0 ? '+' : ''}${postDelta} ${unit}`,
          `${t('最终抵扣')}：${finalConsumed} ${unit}`,
        ]
          .filter(Boolean)
          .join('\n');
        expandDataLocal.push({
          key: t('订阅结算'),
          value: (
            <div style={{ whiteSpace: 'pre-line' }}>{settlementLines}</div>
          ),
        });
        if (remain !== undefined && total !== undefined) {
          expandDataLocal.push({
            key: t('订阅剩余'),
            value: `${remain}/${total} ${unit}`,
          });
        }
        expandDataLocal.push({
          key: t('订阅说明'),
          value: t(
            'token 会按倍率换算成“额度/次数”，请求结束后再做差额结算（补扣/返还）。',
          ),
        });
      }
      if (isAdminUser && logs[i].type !== 6 && logs[i].type !== 5) {
        expandDataLocal.push({
          key: t('请求转换'),
          value: requestConversionDisplayValue(other?.request_conversion),
        });
      }
      if (isAdminUser && logs[i].type !== 6 && logs[i].type !== 5) {
        let localCountMode = '';
        if (isVideoConsumption(logs[i], other)) {
          localCountMode = other?.task_billing ? t('本地计费') : '—';
        } else if (other?.admin_info?.local_count_tokens) {
          localCountMode = t('本地计费');
        } else {
          localCountMode = t('上游返回');
        }
        expandDataLocal.push({
          key: t('计费模式'),
          value: localCountMode,
        });
      }
      expandDatesLocal[logs[i].key] = expandDataLocal;
    }

    setExpandData(expandDatesLocal);
    setLogs(logs);
  };

  // Load logs function
  const loadLogs = async (startIdx, pageSize) => {
    const reqId = ++logsRequestCounter.current;
    setLoading(true);
    setListError('');
    lastPageRequest.current = { page: startIdx, size: pageSize };
    setLogs([]);
    setExpandData({});
    setLogCount(0);

    try {
      const { success, message, data } = await getQuerySession().page(
        startIdx,
        pageSize,
      );
      if (reqId !== logsRequestCounter.current) {
        return;
      }
      if (success && Array.isArray(data?.items)) {
        const newPageData = data.items;
        setActivePage(data.page);
        setPageSize(data.page_size);
        setLogCount(data.total);

        setLogsFormat(newPageData);
      } else {
        setListError(message || t('加载日志失败'));
      }
    } catch (error) {
      if (reqId === logsRequestCounter.current) {
        setListError(t(error?.message || '加载日志失败'));
      }
    } finally {
      if (reqId === logsRequestCounter.current) {
        setLoading(false);
      }
    }
  };

  const exportLogs = () => {
    const session = getQuerySession();
    const { startTimestamp, endTimestamp } = normalizeLogQueryValues();
    if (
      !startTimestamp ||
      endTimestamp < startTimestamp ||
      endTimestamp - startTimestamp > 31 * 86400
    ) {
      showError(t('请选择有效时间范围，单次导出最多 31 天'));
      return;
    }
    Modal.confirm({
      title: t('导出日志'),
      content: t(
        '按当前筛选导出全部匹配日志，最多 31 天、10000 条；额度保留 quota 单位，时间为 UTC。',
      ),
      onOk: async () => {
        if (!aliveRef.current || exportInFlight.current) return;
        exportInFlight.current = true;
        setExporting(true);
        try {
          const query = await session.parameters();
          if (!aliveRef.current) return;
          const response = await API.get(
            `${isAdminUser ? '/api/log/export' : '/api/log/self/export'}?${buildQueryString(query)}`,
            { responseType: 'blob', timeout: 60000, skipErrorHandler: true },
          );
          if (!aliveRef.current) return;
          if (!String(response.headers['content-type']).includes('text/csv')) {
            throw { response };
          }
          const url = URL.createObjectURL(response.data);
          const link = document.createElement('a');
          link.href = url;
          link.download = `usage-logs-${new Date().toISOString().slice(0, 10)}.csv`;
          link.click();
          setTimeout(() => URL.revokeObjectURL(url), 1000);
        } catch (error) {
          if (!aliveRef.current) return;
          showError(
            t(
              await readLogExportError(error, '导出失败，请缩小筛选范围后重试'),
            ),
          );
        } finally {
          exportInFlight.current = false;
          if (aliveRef.current) setExporting(false);
        }
      },
    });
  };

  const openContentLogModal = async (requestId) => {
    if (!requestId || !isAdminUser || !canReadLogContent) return;
    const reqSeq = ++contentLogRequestCounter.current;
    setContentLogRequestId(requestId);
    setContentLogData(null);
    setContentLogError('');
    setContentLogModalVisible(true);
    setContentLogLoading(true);
    try {
      const res = await API.get(
        `/api/log/content/${encodeURIComponent(requestId)}`,
        { disableDuplicate: true },
      );
      if (!aliveRef.current || reqSeq !== contentLogRequestCounter.current) {
        return;
      }
      const { success, message, data } = res.data;
      if (success && data) {
        setContentLogData(data);
      } else {
        setContentLogError(t(message || '未找到该请求的内容记录'));
      }
    } catch (error) {
      if (aliveRef.current && reqSeq === contentLogRequestCounter.current) {
        setContentLogError(t(error?.message || '加载请求内容失败'));
      }
    } finally {
      if (aliveRef.current && reqSeq === contentLogRequestCounter.current) {
        setContentLogLoading(false);
      }
    }
  };

  const closeContentLogModal = () => {
    contentLogRequestCounter.current++;
    setContentLogModalVisible(false);
    setContentLogLoading(false);
  };

  const exportContentLogs = () => {
    if (!isAdminUser || !canReadLogContent) return;
    const session = getQuerySession();
    const { startTimestamp, endTimestamp } = normalizeLogQueryValues();
    if (
      !startTimestamp ||
      endTimestamp < startTimestamp ||
      endTimestamp - startTimestamp > 31 * 86400
    ) {
      showError(t('请选择有效时间范围，单次导出最多 31 天'));
      return;
    }
    Modal.confirm({
      title: t('导出请求/返回内容 (JSONL)'),
      content: t(
        '按当前筛选条件导出已记录的对话正文为 JSONL（每行一条 JSON，含用户、模型、请求消息与模型回复），单次最多 31 天、5000 条，可直接用于离线用户打标签。',
      ),
      onOk: async () => {
        if (!aliveRef.current || exportContentInFlight.current) return;
        exportContentInFlight.current = true;
        setExportingContent(true);
        try {
          const query = await session.parameters();
          if (!aliveRef.current) return;
          const response = await API.get(
            `/api/log/content/export?${buildQueryString(query)}`,
            { responseType: 'blob', timeout: 65000, skipErrorHandler: true },
          );
          if (!aliveRef.current) return;
          if (
            !String(response.headers['content-type']).includes(
              'application/x-ndjson',
            )
          ) {
            throw { response };
          }
          const url = URL.createObjectURL(response.data);
          const link = document.createElement('a');
          link.href = url;
          link.download = `request-content-logs-${new Date().toISOString().slice(0, 10)}.jsonl`;
          link.click();
          setTimeout(() => URL.revokeObjectURL(url), 1000);
        } catch (error) {
          if (!aliveRef.current) return;
          showError(
            t(
              await readLogExportError(error, '导出失败，请缩小筛选范围后重试'),
            ),
          );
        } finally {
          exportContentInFlight.current = false;
          if (aliveRef.current) setExportingContent(false);
        }
      },
    });
  };

  // Page handlers
  const handlePageChange = (page) => {
    setActivePage(page);
    loadLogs(page, pageSize).then((r) => {});
  };

  const handlePageSizeChange = async (size) => {
    localStorage.setItem('page-size', size + '');
    setPageSize(size);
    setActivePage(1);
    loadLogs(1, size)
      .then()
      .catch((reason) => {
        showError(reason);
      });
  };

  // A single immutable snapshot drives every consumer of the visible query.
  const applyFilters = async (values) => {
    let next;
    try {
      next = values || getFormValues();
      if (
        !Number.isFinite(next.startTimestamp) ||
        next.startTimestamp <= 0 ||
        !Number.isFinite(next.endTimestamp) ||
        next.endTimestamp < next.startTimestamp
      )
        throw new Error('Invalid date range');
    } catch {
      showError(t('请选择有效的时间范围'));
      return false;
    }
    appliedRef.current = { ...next };
    setAppliedFilters(appliedRef.current);
    setLogType(next.logType);
    setActivePage(1);
    // An open summary belongs to the previous query; never leave it stale.
    groupSummaryRequest.current++;
    setGroupSummaryVisible(false);
    await Promise.all([
      loadLogs(1, pageSize),
      handleEyeClick(),
      ...(showTopUsersDrawer ? [loadTopUsers()] : []),
    ]);
    return true;
  };
  const submitFilters = () => applyFilters();
  const resetFilters = () => {
    formApi?.setValues(formInitValues);
    return applyFilters(normalizeUsageLogFilters(formInitValues));
  };
  const retryList = () =>
    loadLogs(lastPageRequest.current.page, lastPageRequest.current.size);
  const refresh = () =>
    Promise.all([
      retryList(),
      handleEyeClick(),
      ...(showTopUsersDrawer ? [loadTopUsers()] : []),
    ]);

  // Copy text function
  const copyText = async (e, text) => {
    e.stopPropagation();
    const ok = await copy(text);
    if (ok) {
      if (aliveRef.current) showSuccess(t('已复制到剪贴板！'));
    } else if (aliveRef.current) {
      Modal.error({ title: t('无法复制到剪贴板，请手动复制'), content: text });
    }
    return ok;
  };

  useEffect(() => {
    aliveRef.current = true;
    return () => {
      aliveRef.current = false;
      logsRequestCounter.current++;
      statRequestCounter.current++;
      topUsersRequestCounter.current++;
      groupSummaryRequest.current++;
      contentLogRequestCounter.current++;
    };
  }, []);

  // Initialize data
  useEffect(() => {
    const localPageSize =
      parseInt(localStorage.getItem('page-size')) || ITEMS_PER_PAGE;
    setPageSize(localPageSize);
    loadLogs(activePage, localPageSize)
      .then()
      .catch((reason) => {
        showError(reason);
      });
    loadGroups().then();
  }, []);

  // Initialize statistics when formApi is available
  useEffect(() => {
    if (formApi) {
      handleEyeClick();
    }
  }, [formApi]);

  useEffect(() => {
    if (showTopUsersDrawer) {
      loadTopUsers().catch((reason) => {
        showError(reason?.message || reason || 'Failed to load top users');
      });
    }
  }, [
    showTopUsersDrawer,
    topUsersViewMode,
    topUsersQuotaOrder,
    topUsersRequestOrder,
    topUsersLimit,
  ]);

  // Check if any record has expandable content
  const hasExpandableRows = () => {
    return logs.some(
      (log) => expandData[log.key] && expandData[log.key].length > 0,
    );
  };

  return {
    appliedFilters,
    listError,
    retryList,
    submitFilters,
    resetFilters,
    groupPrivacy,
    setGroupPrivacy,
    exporting,
    exportLogs,
    exportingContent,
    exportContentLogs,
    canReadLogContent,
    contentLogModalVisible,
    contentLogLoading,
    contentLogError,
    contentLogData,
    contentLogRequestId,
    openContentLogModal,
    closeContentLogModal,
    fromChannelUsage: Boolean(usageLink),
    groupSummaryVisible,
    setGroupSummaryVisible,
    groupSummaryLoading,
    groupSummaryRows,
    groupSummaryError,
    openGroupSummary,
    // Basic state
    logs,
    expandData,
    showStat,
    loading,
    loadingStat,
    activePage,
    logCount,
    pageSize,
    logType,
    stat,
    statError,
    isAdminUser,
    canExportAllLogs,
    groupOptions,

    // Form state
    formApi,
    setFormApi,
    formInitValues,
    getFormValues,

    // Column visibility
    visibleColumns,
    effectiveVisibleColumns,
    columnViewMode,
    setColumnViewMode,
    showColumnSelector,
    setShowColumnSelector,
    openColumnSelector,
    billingDisplayMode,
    setBillingDisplayMode,
    setVisibleColumns,
    getDefaultColumnVisibility,
    COLUMN_KEYS,

    // Compact mode
    compactMode,
    setCompactMode,

    // User info modal
    showUserInfo,
    setShowUserInfoModal,
    userInfoData,
    showUserInfoFunc,

    // Channel affinity usage cache stats modal
    showChannelAffinityUsageCacheModal,
    setShowChannelAffinityUsageCacheModal,
    channelAffinityUsageCacheTarget,
    openChannelAffinityUsageCacheModal,

    // Top users drawer
    showTopUsersDrawer,
    setShowTopUsersDrawer,
    topUsersLoading,
    topUsersError,
    topUsersData,
    topUsersViewMode,
    setTopUsersViewMode,
    topUsersQuotaOrder,
    setTopUsersQuotaOrder,
    topUsersRequestOrder,
    setTopUsersRequestOrder,
    topUsersLimit,
    setTopUsersLimit,
    openTopUsersDrawer,
    selectTopUser,
    refreshTopUsers: loadTopUsers,
    currentTopUsersLogType: appliedFilters.logType,

    // Functions
    loadLogs,
    handlePageChange,
    handlePageSizeChange,
    refresh,
    copyText,
    handleEyeClick,
    setLogsFormat,
    hasExpandableRows,
    setLogType,

    // Translation
    t,
  };
};
