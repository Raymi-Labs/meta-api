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
  isLiveTestSuccess,
  summarizeModelTests,
} from '../../helpers/videoTest';
import {
  useState,
  useEffect,
  useLayoutEffect,
  useRef,
  useMemo,
  useContext,
  useCallback,
} from 'react';
import { UserContext } from '../../context/User';
import {
  ADMIN_PERMISSIONS,
  canManageAllChannels,
  canManageAnyChannels,
  canReadAllChannels,
  canTestAnyChannels,
  channelRowAccess,
  hasAdminPerm,
  isOwnChannelsScopeOnly,
  isRootUser,
} from '../../helpers/adminPermissions';
import {
  initialChannelUsage,
  sumChannelUsage,
} from '../../helpers/channelUsage';
import { useTranslation } from 'react-i18next';
import { readChannelCapacityUsage } from '../../helpers/channelCapacity';
import {
  API,
  showError,
  showInfo,
  showSuccess,
  loadChannelModels,
  copy,
  toBoolean,
} from '../../helpers';
import {
  CHANNEL_OPTIONS,
  ITEMS_PER_PAGE,
  MODEL_TABLE_PAGE_SIZE,
} from '../../constants';
import { useIsMobile } from '../common/useIsMobile';
import { useTableCompactMode } from '../common/useTableCompactMode';
import { useChannelGroupCatalog } from './useChannelGroupCatalog';
import { useChannelUpstreamUpdates } from './useChannelUpstreamUpdates';
import { parseUpstreamUpdateMeta } from './upstreamUpdateUtils';
import {
  getTagAggregationStatus,
  summarizeTagChannels,
} from '../../components/table/channels/tagAggregationStatus';
import {
  buildTagTestSummary,
  collectTagTestModels,
  resolveTagTestTargets,
  shouldPromptEnableChannelAfterManualTest,
} from '../../components/table/channels/tagTestUtils';
import { Modal, Button, Checkbox } from '@douyinfe/semi-ui';
import { openCodexUsageModal } from '../../components/table/channels/modals/CodexUsageModal';
import {
  buildChannelCategoryQuery,
  CHANNEL_CATEGORY_ALL,
} from '../../helpers/channelCategory';
import { isRequestCanceled } from '../../helpers/requestCancel';

const EMPTY_CHANNEL_CONCURRENCY_SNAPSHOT = {
  loaded: false,
  enabled: false,
  defaultMaxConcurrency: 100,
  byChannelId: {},
};

// A new dialog must never revive a cancelled batch. Keep the signal captured
// by the old callback invalid even if another test starts immediately.
function useTestSession() {
  const controller = useRef(null);
  const stop = useCallback(() => {
    controller.current?.abort();
    controller.current = null;
  }, []);
  useLayoutEffect(() => stop, [stop]);
  const signal = () => {
    if (!controller.current) controller.current = new AbortController();
    return controller.current.signal;
  };
  return { signal, stop };
}

export const useChannelsData = () => {
  const { t } = useTranslation();
  const isMobile = useIsMobile();
  const [userState] = useContext(UserContext);
  const currentUser = userState?.user;
  const isRoot = isRootUser(currentUser);
  const canReadAll = canReadAllChannels(currentUser);
  const canTestAny = canTestAnyChannels(currentUser);
  const canManageAny = canManageAnyChannels(currentUser);
  const canManageAll = canManageAllChannels(currentUser);
  const isOwnScopeOnly = isOwnChannelsScopeOnly(currentUser);
  const canReadLogs = hasAdminPerm(ADMIN_PERMISSIONS.LOG_READ, currentUser);

  const [usageOptions, setUsageOptions] = useState(() =>
    initialChannelUsage(window.location.search),
  );
  const [usageMeta, setUsageMeta] = useState(null);
  const [usageError, setUsageError] = useState('');

  // 基础状态s
  const [channels, setChannels] = useState([]);
  const [loading, setLoading] = useState(true);
  const [activePage, setActivePage] = useState(1);
  const [idSort, setIdSort] = useState(
    () => localStorage.getItem('id-sort') === 'true',
  );
  const [deleting, setDeleting] = useState(false);
  const [pageSize, setPageSize] = useState(() =>
    Math.min(
      100,
      Math.max(
        1,
        parseInt(localStorage.getItem('page-size')) || ITEMS_PER_PAGE,
      ),
    ),
  );
  const [channelCount, setChannelCount] = useState(0);
  const groupCatalog = useChannelGroupCatalog();

  // UI 状态s
  const [showEdit, setShowEdit] = useState(false);
  const [enableBatchDelete, setEnableBatchDelete] = useState(
    () => localStorage.getItem('enable-batch-delete') === 'true',
  );
  const [editingChannel, setEditingChannel] = useState({ id: undefined });
  const [showEditTag, setShowEditTag] = useState(false);
  const [editingTag, setEditingTag] = useState('');
  const [selectedChannels, setSelectedChannels] = useState([]);
  const [enableTagMode, setEnableTagMode] = useState(
    () => localStorage.getItem('enable-tag-mode') === 'true',
  );
  const [showBatchSetTag, setShowBatchSetTag] = useState(false);
  const [batchSetTagValue, setBatchSetTagValue] = useState('');
  const [ownerTargets, setOwnerTargets] = useState([]);
  const [assigningOwner, setAssigningOwner] = useState(false);
  const [batchSetOwnerValue, setBatchSetOwnerValue] = useState(null);
  const [ownerOptions, setOwnerOptions] = useState([]);
  const ownerRequest = useRef(0);
  const [ownerFilter, setOwnerFilter] = useState('');
  const ownerFilterRef = useRef('');
  const { canManageChannel, canTestChannel } = useMemo(
    () => channelRowAccess(currentUser, ownerFilter),
    [currentUser, ownerFilter],
  );
  const [compactMode, setCompactMode] = useTableCompactMode('channels');

  // Column visibility states
  const [visibleColumns, setVisibleColumns] = useState({});
  const [showColumnSelector, setShowColumnSelector] = useState(false);

  // Status filter
  const [statusFilter, setStatusFilter] = useState(
    localStorage.getItem('channel-status-filter') || 'all',
  );

  // Display categories are independent from Channel.Type, which remains the
  // relay protocol used by API clients and provider adapters.
  const [activeCategoryKey, setActiveCategoryKey] =
    useState(CHANNEL_CATEGORY_ALL);
  const [categoryCounts, setCategoryCounts] = useState({});

  // Model test states
  const [showModelTestModal, setShowModelTestModal] = useState(false);
  const [currentTestChannel, setCurrentTestChannel] = useState(null);
  const [modelSearchKeyword, setModelSearchKeyword] = useState('');
  const [modelTestResults, setModelTestResults] = useState({});
  const [testingModels, setTestingModels] = useState(new Set());
  const [selectedModelKeys, setSelectedModelKeys] = useState([]);
  const [isBatchTesting, setIsBatchTesting] = useState(false);
  const [modelTablePage, setModelTablePage] = useState(1);
  const [selectedEndpointType, setSelectedEndpointType] = useState('');
  const [isStreamTest, setIsStreamTest] = useState(false);
  const [showTagTestModal, setShowTagTestModal] = useState(false);
  const [currentTagTestGroup, setCurrentTagTestGroup] = useState(null);
  const [tagTestMode, setTagTestMode] = useState('default');
  const [tagTestScope, setTagTestScope] = useState('all');
  const [tagTestLoading, setTagTestLoading] = useState(false);
  const [tagTestSubmitting, setTagTestSubmitting] = useState(false);
  const [tagTestChannels, setTagTestChannels] = useState([]);
  const [selectedTagTestChannelIds, setSelectedTagTestChannelIds] = useState(
    [],
  );
  const [selectedTagTestModel, setSelectedTagTestModel] = useState('');
  const [globalPassThroughEnabled, setGlobalPassThroughEnabled] =
    useState(false);
  const [channelConcurrencySnapshot, setChannelConcurrencySnapshot] = useState(
    EMPTY_CHANNEL_CONCURRENCY_SNAPSHOT,
  );
  const channelConcurrencyRequestRef = useRef(0);

  const fetchGlobalPassThroughEnabled = async () => {
    if (!isRoot) {
      setGlobalPassThroughEnabled(false);
      return;
    }
    try {
      const res = await API.get('/api/option/');
      const { success, data } = res?.data || {};
      if (!success || !Array.isArray(data)) {
        return;
      }
      const option = data.find(
        (item) => item?.key === 'global.pass_through_request_enabled',
      );
      if (option) {
        setGlobalPassThroughEnabled(toBoolean(option.value));
      }
    } catch (error) {
      setGlobalPassThroughEnabled(false);
    }
  };

  const fetchOwnerOptions = async () => {
    if (!canReadAll) return;
    const request = ++ownerRequest.current;
    let options = [];
    try {
      const res = await API.get('/api/channel/owner_options', {
        disableDuplicate: true,
      });
      const { success, data } = res?.data || {};
      if (success && Array.isArray(data)) options = data;
    } catch {
      // The interceptor reports the error. Do not offer outdated staff.
    }
    if (request === ownerRequest.current) {
      setOwnerOptions(options);
      setBatchSetOwnerValue((value) =>
        value === 0 ||
        options.some((item) => item.id === value && item.assignable)
          ? value
          : null,
      );
    }
  };

  const fetchChannelConcurrencyStats = async () => {
    const reqId = ++channelConcurrencyRequestRef.current;
    try {
      const res = await API.get('/api/channel_concurrency/stats', {
        disableDuplicate: true,
      });
      if (res === undefined || reqId !== channelConcurrencyRequestRef.current) {
        return;
      }
      const { success, data } = res.data || {};
      if (!success || !data) {
        setChannelConcurrencySnapshot((current) => ({
          ...current,
          loaded: false,
        }));
        return;
      }

      const configuredDefault = Number(data.config?.default_max_concurrency);
      const defaultMaxConcurrency =
        Number.isInteger(configuredDefault) && configuredDefault > 0
          ? configuredDefault
          : 100;
      const byChannelId = {};
      for (const item of data.channels || []) {
        const channelId = Number(item?.channel_id);
        if (!Number.isInteger(channelId) || channelId <= 0) continue;
        byChannelId[channelId] = readChannelCapacityUsage(
          item,
          defaultMaxConcurrency,
        );
      }
      setChannelConcurrencySnapshot({
        loaded: true,
        enabled: data.enabled === true,
        defaultMaxConcurrency,
        byChannelId,
      });
    } catch (error) {
      if (reqId === channelConcurrencyRequestRef.current) {
        setChannelConcurrencySnapshot((current) => ({
          ...current,
          loaded: false,
        }));
      }
    }
  };

  const tagTests = useTestSession();
  const modelTests = useTestSession();
  const rowTests = useTestSession();

  // Multi-key management states
  const [showMultiKeyManageModal, setShowMultiKeyManageModal] = useState(false);
  const [currentMultiKeyChannel, setCurrentMultiKeyChannel] = useState(null);

  // Refs
  const requestCounter = useRef(0);
  const allSelectingRef = useRef(false);
  const [formApi, setFormApi] = useState(null);

  const formInitValues = {
    searchKeyword: '',
    searchGroup: '',
    searchModel: '',
  };

  // Column keys
  const COLUMN_KEYS = {
    ID: 'id',
    NAME: 'name',
    GROUP: 'group',
    CREATED_BY: 'created_by',
    TYPE: 'type',
    STATUS: 'status',
    CONCURRENCY: 'concurrency',
    RESPONSE_TIME: 'response_time',
    BALANCE: 'balance',
    PRIORITY: 'priority',
    WEIGHT: 'weight',
    QUOTA_USAGE: 'quota_usage',
    OPERATE: 'operate',
  };

  useEffect(() => {
    loadChannelModels().then();
    fetchGlobalPassThroughEnabled().then();
    fetchChannelConcurrencyStats().then();
    fetchOwnerOptions().then();
    return () => {
      requestCounter.current++;
      ownerRequest.current++;
      channelConcurrencyRequestRef.current++;
    };
  }, []);

  // Column visibility management
  const getDefaultColumnVisibility = () => {
    return {
      [COLUMN_KEYS.ID]: true,
      [COLUMN_KEYS.NAME]: true,
      [COLUMN_KEYS.GROUP]: true,
      [COLUMN_KEYS.CREATED_BY]: true,
      [COLUMN_KEYS.TYPE]: true,
      [COLUMN_KEYS.STATUS]: true,
      [COLUMN_KEYS.CONCURRENCY]: true,
      [COLUMN_KEYS.RESPONSE_TIME]: true,
      [COLUMN_KEYS.BALANCE]: true,
      [COLUMN_KEYS.PRIORITY]: true,
      [COLUMN_KEYS.WEIGHT]: true,
      [COLUMN_KEYS.QUOTA_USAGE]: false,
      [COLUMN_KEYS.OPERATE]: true,
    };
  };

  const initDefaultColumns = () => {
    const defaults = getDefaultColumnVisibility();
    setVisibleColumns(defaults);
  };

  // Load saved column preferences
  useEffect(() => {
    const savedColumns = localStorage.getItem('channels-table-columns');
    if (savedColumns) {
      try {
        const parsed = JSON.parse(savedColumns);
        const defaults = getDefaultColumnVisibility();
        const merged = { ...defaults, ...parsed };
        setVisibleColumns(merged);
      } catch (e) {
        console.error('Failed to parse saved column preferences', e);
        initDefaultColumns();
      }
    } else {
      initDefaultColumns();
    }
  }, []);

  // Save column preferences
  useEffect(() => {
    if (Object.keys(visibleColumns).length > 0) {
      localStorage.setItem(
        'channels-table-columns',
        JSON.stringify(visibleColumns),
      );
    }
  }, [visibleColumns]);

  const handleColumnVisibilityChange = (columnKey, checked) => {
    const updatedColumns = { ...visibleColumns, [columnKey]: checked };
    setVisibleColumns(updatedColumns);
  };

  const handleSelectAll = (checked) => {
    const allKeys = Object.keys(COLUMN_KEYS).map((key) => COLUMN_KEYS[key]);
    const updatedColumns = {};
    allKeys.forEach((key) => {
      updatedColumns[key] = checked;
    });
    setVisibleColumns(updatedColumns);
  };

  // Data formatting
  const decorateChannelRecord = (channel) => {
    if (!channel || typeof channel !== 'object') {
      return channel;
    }
    return {
      ...channel,
      upstreamUpdateMeta: parseUpstreamUpdateMeta(channel.settings),
    };
  };

  const setChannelFormat = (channels, enableTagMode, partialTag) => {
    let channelDates = [];
    const channelTags = new Map();

    for (let i = 0; i < channels.length; i++) {
      const currentChannel = decorateChannelRecord(channels[i]);
      currentChannel.key = '' + currentChannel.id;
      if (!enableTagMode) {
        channelDates.push(currentChannel);
      } else {
        let tag = currentChannel.tag ? currentChannel.tag : '';
        let tagIndex = channelTags.get(tag);
        let tagChannelDates = undefined;

        if (tagIndex === undefined) {
          channelTags.set(tag, channelDates.length);
          tagChannelDates = {
            key: `tag:${tag}`,
            id: tag,
            tag: tag,
            name: '标签：' + tag,
            partialTag,
            used_quota: 0,
            priority: -1,
            weight: -1,
          };
          tagChannelDates.children = [];
          channelDates.push(tagChannelDates);
        } else {
          tagChannelDates = channelDates[tagIndex];
        }

        if (tagChannelDates.priority === -1) {
          tagChannelDates.priority = currentChannel.priority;
        } else {
          if (tagChannelDates.priority !== currentChannel.priority) {
            tagChannelDates.priority = '';
          }
        }

        if (tagChannelDates.weight === -1) {
          tagChannelDates.weight = currentChannel.weight;
        } else {
          if (tagChannelDates.weight !== currentChannel.weight) {
            tagChannelDates.weight = '';
          }
        }

        tagChannelDates.children.push(currentChannel);
        if (currentChannel.upstreamUpdateMeta?.enabled) {
          tagChannelDates.upstreamUpdateMeta =
            tagChannelDates.upstreamUpdateMeta || {
              enabled: true,
              pendingAddModels: [],
              pendingRemoveModels: [],
            };
          tagChannelDates.upstreamUpdateMeta.pendingAddModels = Array.from(
            new Set([
              ...tagChannelDates.upstreamUpdateMeta.pendingAddModels,
              ...(currentChannel.upstreamUpdateMeta.pendingAddModels || []),
            ]),
          );
          tagChannelDates.upstreamUpdateMeta.pendingRemoveModels = Array.from(
            new Set([
              ...tagChannelDates.upstreamUpdateMeta.pendingRemoveModels,
              ...(currentChannel.upstreamUpdateMeta.pendingRemoveModels || []),
            ]),
          );
        }
        tagChannelDates.used_quota += currentChannel.used_quota;
      }
    }
    if (enableTagMode) {
      channelDates = channelDates.map((item) => {
        if (item?.children === undefined) {
          return item;
        }
        const tagAggregationStatus = getTagAggregationStatus(item.children);
        let status = item.status;
        if (tagAggregationStatus.isAllEnabled) {
          status = 1;
        } else if (tagAggregationStatus.isAllDisabled) {
          status = 2;
        } else if (tagAggregationStatus.isMixed) {
          // Mixed tag rows should stay visually available, but render as a compact progress state.
          status = 1;
        }
        return {
          ...item,
          ...summarizeTagChannels(item.children),
          status,
          usage: sumChannelUsage(item.children),
          effective_available: tagAggregationStatus.enabledCount > 0,
          tagAggregationStatus,
        };
      });
    }
    setChannels(channelDates);
  };

  // Get form values helper
  const getFormValues = () => {
    const formValues = formApi ? formApi.getValues() : {};
    return {
      searchKeyword: formValues.searchKeyword || '',
      searchGroup: formValues.searchGroup || '',
      searchModel: formValues.searchModel || '',
    };
  };

  const changeUsageOptions = (options) => {
    requestCounter.current += 1;
    setSelectedChannels([]);
    setUsageMeta(null);
    setUsageError('');
    setChannels([]);
    setActivePage(1);
    setUsageOptions(options);
    const url = new URL(window.location.href);
    if (options.enabled) {
      url.searchParams.set('view', 'usage');
      url.searchParams.set('start_time', options.range[0]);
      url.searchParams.set('end_time', options.range[1]);
    } else {
      ['view', 'start_time', 'end_time'].forEach((key) =>
        url.searchParams.delete(key),
      );
    }
    window.history.replaceState(null, '', url);
  };

  useEffect(() => {
    loadChannels(1);
  }, [usageOptions]);

  // One request owns all list state, including when the last filter is cleared.
  // Do not reuse a GET that started before an assignment or a permission change.
  const loadChannels = async (
    page = 1,
    size = pageSize,
    sort = idSort,
    tagMode = enableTagMode,
    category = activeCategoryKey,
    status = statusFilter,
    owner = ownerFilterRef.current,
  ) => {
    const reqId = ++requestCounter.current;
    const {
      searchKeyword: keyword,
      searchGroup: group,
      searchModel: model,
    } = getFormValues();
    const filtered = Boolean(keyword || group || model);
    const usage = usageOptions.enabled;
    const params = { page_size: size, tag_mode: tagMode };
    if (canReadAll && owner !== '') params.created_by = owner;
    if (filtered || usage) Object.assign(params, { keyword, group, model });
    if (usage) {
      Object.assign(params, {
        category: tagMode ? CHANNEL_CATEGORY_ALL : category,
        status,
        start_time: usageOptions.range[0],
        end_time: usageOptions.range[1],
        usage_order: usageOptions.order,
      });
    } else {
      params.id_sort = sort;
      if (status !== 'all') params.status = status;
    }

    const readPage = (p) => {
      const config = { disableDuplicate: true, skipErrorHandler: true };
      if (usage) {
        return API.get('/api/channel/usage', {
          ...config,
          params: { ...params, p },
        });
      }
      const query = new URLSearchParams({ p, ...params });
      const path = filtered ? '/api/channel/search' : '/api/channel/';
      return API.get(
        path + '?' + query + buildChannelCategoryQuery(category, tagMode),
        config,
      );
    };

    setSelectedChannels([]);
    setActivePage(page);
    setLoading(true);
    setUsageError('');
    if (usage) {
      setUsageMeta(null);
      setChannels([]);
    }
    try {
      // A transfer can remove the last row from a filtered page.
      let data;
      for (;;) {
        const res = await readPage(page);
        if (reqId !== requestCounter.current) return;
        const result = res?.data;
        data = result?.data;
        if (
          !result?.success ||
          !Array.isArray(data?.items) ||
          !Number.isSafeInteger(data.total) ||
          data.total < 0 ||
          (usage && !data.usage_summary)
        ) {
          throw new Error(result?.message || t('加载失败，请重试'));
        }
        const last = Math.max(1, Math.ceil(data.total / size));
        if (page <= last || data.items.length || !data.total) break;
        page = last;
      }
      // Ordinary search expands whole tags. Usage search and status filters
      // can hide siblings that a tag-wide edit would also change.
      const partialTag = status !== 'all' || (usage && filtered);
      setChannelFormat(data.items, tagMode, partialTag);
      setChannelCount(data.total);
      setCategoryCounts(data.category_counts || {});
      setActivePage(data.total ? page : 1);
      if (usage) setUsageMeta({ ...data, items: undefined, group, model });
    } catch (error) {
      if (reqId !== requestCounter.current) return;
      setChannels([]);
      setCategoryCounts({});
      setChannelCount(0);
      setActivePage(1);
      if (usage) {
        setUsageError(
          error.response?.status === 404
            ? t('渠道用量不可用，请确认后端已升级')
            : t('加载渠道用量失败，请重试'),
        );
      } else {
        setUsageError(t('加载失败，请重试'));
      }
      if (!usage || error.response) {
        showError(
          error.response ? error : error.message || t('加载失败，请重试'),
        );
      }
    } finally {
      if (reqId === requestCounter.current) setLoading(false);
    }
  };

  const searchChannels = () => loadChannels(1);

  const runAfterClearingGroupFilter = (callback) => {
    const selectedGroup = formApi?.getValue('searchGroup');
    if (!selectedGroup) {
      callback();
      return;
    }
    formApi.setValue('searchGroup', null);
    callback();
  };

  const handleCategoryChange = (categoryKey) => {
    setActiveCategoryKey(categoryKey);
    setActivePage(1);
    runAfterClearingGroupFilter(() =>
      loadChannels(1, pageSize, idSort, enableTagMode, categoryKey),
    );
  };

  const handleTagModeChange = (enabled) => {
    localStorage.setItem('enable-tag-mode', enabled + '');
    setEnableTagMode(enabled);
    setActivePage(1);
    runAfterClearingGroupFilter(() =>
      loadChannels(1, pageSize, idSort, enabled, activeCategoryKey),
    );
  };

  const handleOwnerFilterChange = (value, options = {}) => {
    const normalized =
      value === undefined || value === null ? '' : String(value);
    ownerFilterRef.current = normalized;
    setOwnerFilter(normalized);
    setSelectedChannels([]);
    if (options.skipReload) {
      return;
    }
    setActivePage(1);
    loadChannels(
      1,
      pageSize,
      idSort,
      enableTagMode,
      activeCategoryKey,
      statusFilter,
      normalized,
    );
  };

  // Mutations can finish after a page, status or owner change. Refresh the
  // view currently on screen, never the one captured before awaiting a write.
  const refreshRef = useRef(null);
  useLayoutEffect(() => {
    refreshRef.current = (page = activePage, ownerOverride) =>
      Promise.all([
        loadChannels(
          typeof page === 'number' ? page : activePage,
          pageSize,
          idSort,
          enableTagMode,
          activeCategoryKey,
          statusFilter,
          ownerOverride,
        ),
        fetchChannelConcurrencyStats(),
        groupCatalog.reload(),
      ]);
    return () => {
      refreshRef.current = null;
    };
  });
  const refresh = useCallback((...args) => refreshRef.current?.(...args), []);

  // Channel management
  const manageChannel = async (id, action, record, value) => {
    let data = { id };
    let res;
    switch (action) {
      case 'delete':
        res = await API.delete(`/api/channel/${id}/`);
        break;
      case 'enable':
        data.status = 1;
        res = await API.put('/api/channel/', data);
        break;
      case 'disable':
        data.status = 2;
        res = await API.put('/api/channel/', data);
        break;
      case 'priority':
        if (value === '') return;
        data.priority = parseInt(value);
        if (data.priority === record.priority) return;
        res = await API.put('/api/channel/', data);
        break;
      case 'weight':
        if (value === '') return;
        data.weight = parseInt(value);
        if (data.weight < 0) data.weight = 0;
        if (data.weight === record.weight) return;
        res = await API.put('/api/channel/', data);
        break;
      case 'enable_all':
        data.channel_info = record.channel_info;
        data.channel_info.multi_key_status_list = {};
        res = await API.put('/api/channel/', data);
        break;
    }
    const { success, message } = res.data;
    if (success) {
      showSuccess(t('操作成功完成！'));
      await refresh();
    } else {
      showError(message);
    }
  };

  // Tag management
  const manageTag = async (tag, action) => {
    let res;
    switch (action) {
      case 'enable':
        res = await API.post('/api/channel/tag/enabled', { tag: tag });
        break;
      case 'disable':
        res = await API.post('/api/channel/tag/disabled', { tag: tag });
        break;
    }
    const { success, message } = res.data;
    if (success) {
      showSuccess(t('操作成功完成！'));
      await refresh();
    } else {
      showError(message);
    }
  };

  // 分页处理函数
  const handlePageChange = (page) => loadChannels(page);

  const handlePageSizeChange = (size) => {
    localStorage.setItem('page-size', String(size));
    setPageSize(size);
    return loadChannels(1, size);
  };

  // Copy channel
  const copySelectedChannel = async (record) => {
    try {
      const res = await API.post(`/api/channel/copy/${record.id}`);
      if (res?.data?.success) {
        showSuccess(t('渠道复制成功'));
        await refresh();
      } else {
        showError(res?.data?.message || t('渠道复制失败'));
      }
    } catch (error) {
      showError(
        t('渠道复制失败: ') +
          (error?.response?.data?.message || error?.message || error),
      );
    }
  };

  // A delayed test or balance result may update a visible channel, but must
  // never restore a previous list or mutate an editor's record.
  const updateChannelProperty = (channelId, updateFn) => {
    const update = (item) => {
      if (item.id !== channelId) return item;
      const next = { ...item };
      updateFn(next);
      return next;
    };
    setChannels((current) =>
      current.map((row) => {
        if (!row.children) return update(row);
        if (!row.children.some((child) => child.id === channelId)) return row;
        const children = row.children.map(update);
        return { ...row, children, ...summarizeTagChannels(children) };
      }),
    );
  };

  // Tag edit
  const submitTagEdit = async (type, data) => {
    switch (type) {
      case 'priority':
        if (data.priority === undefined || data.priority === '') {
          showInfo('优先级必须是整数！');
          return;
        }
        data.priority = parseInt(data.priority);
        break;
      case 'weight':
        if (
          data.weight === undefined ||
          data.weight < 0 ||
          data.weight === ''
        ) {
          showInfo('权重必须是非负整数！');
          return;
        }
        data.weight = parseInt(data.weight);
        break;
    }

    try {
      const res = await API.put('/api/channel/tag', data);
      if (res?.data?.success) {
        showSuccess('更新成功！');
        await refresh();
      }
    } catch (error) {
      showError(error);
    }
  };

  // Close edit
  const closeEdit = () => {
    setShowEdit(false);
  };

  // Row style
  const handleRow = (record, index) => {
    if (record.status !== 1) {
      return {
        style: {
          background: 'var(--semi-color-disabled-border)',
        },
      };
    } else {
      return {};
    }
  };

  // Batch operations
  const batchSetChannelTag = async () => {
    if (selectedChannels.length === 0) {
      showError(t('请先选择要设置标签的渠道！'));
      return;
    }
    if (batchSetTagValue === '') {
      showError(t('标签不能为空！'));
      return;
    }
    let ids = selectedChannels.map((channel) => channel.id);
    const res = await API.post('/api/channel/batch/tag', {
      ids: ids,
      tag: batchSetTagValue === '' ? null : batchSetTagValue,
    });
    if (res.data.success) {
      showSuccess(
        t('已为 ${count} 个渠道设置标签！').replace('${count}', res.data.data),
      );
      await refresh();
      setShowBatchSetTag(false);
    } else {
      showError(res.data.message);
    }
  };

  // Snapshot the exact target rows. A single-row assignment must never pick
  // up the table's unrelated batch selection.
  const openOwnerAssignment = (targets) => {
    if (!canManageAll || loading || deleting || !targets.length) return;
    setOwnerOptions([]);
    setOwnerTargets(targets);
    setBatchSetOwnerValue(null);
    fetchOwnerOptions();
  };

  const batchSetChannelOwner = async () => {
    if (!canManageAll || assigningOwner) return;
    const ids = ownerTargets.map((channel) => channel.id);
    if (!ids.length || ids.some((id) => !Number.isInteger(id) || id <= 0)) {
      showError(t('请先选择要指派归属人的渠道！'));
      return;
    }
    if (
      !Number.isInteger(batchSetOwnerValue) ||
      batchSetOwnerValue < 0 ||
      (batchSetOwnerValue !== 0 &&
        !ownerOptions.some(
          (item) => item.assignable && item.id === batchSetOwnerValue,
        ))
    ) {
      showError(t('请选择归属人'));
      return;
    }
    setAssigningOwner(true);
    try {
      const res = await API.post('/api/channel/batch/owner', {
        ids,
        owner_id: batchSetOwnerValue,
      });
      if (!res?.data?.success) {
        showError(res?.data?.message || t('更新渠道归属人失败'));
        return;
      }
      showSuccess(
        t('已更新 ${count} 个渠道的归属人！').replace(
          '${count}',
          res.data.data?.affected ?? ids.length,
        ),
      );
      setOwnerTargets([]);
      setBatchSetOwnerValue(null);
      setSelectedChannels([]);
      await Promise.all([refresh(), fetchOwnerOptions()]);
    } catch {
      // The API interceptor reports request errors. Keep a failed assignment
      // open so the operator can review the target and retry.
    } finally {
      setAssigningOwner(false);
    }
  };

  const batchDeleteChannels = async () => {
    if (selectedChannels.length === 0) {
      showError(t('请先选择要删除的通道！'));
      return;
    }
    setDeleting(true);
    try {
      const ids = selectedChannels.map((channel) => channel.id);
      const res = await API.post('/api/channel/batch', { ids });
      const { success, message, data } = res.data;
      if (success) {
        showSuccess(t('已删除 ${data} 个通道！').replace('${data}', data));
        await refresh();
      } else {
        showError(message);
      }
    } finally {
      setDeleting(false);
    }
  };

  const tagTestModelOptions = useMemo(
    () =>
      collectTagTestModels(tagTestChannels).map((model) => ({
        label: model,
        value: model,
      })),
    [tagTestChannels],
  );

  const closeTagTestModal = () => {
    tagTests.stop();
    setShowTagTestModal(false);
    setCurrentTagTestGroup(null);
    setTagTestMode('default');
    setTagTestScope('all');
    setTagTestLoading(false);
    setTagTestSubmitting(false);
    setTagTestChannels([]);
    setSelectedTagTestChannelIds([]);
    setSelectedTagTestModel('');
  };

  const openTagTestModal = async (record, mode = 'default') => {
    const tag = record?.tag || record?.key;
    if (!tag) {
      showError(t('标签不能为空'));
      return;
    }

    tagTests.stop();
    const signal = tagTests.signal();
    setTagTestSubmitting(false);
    setCurrentTagTestGroup(record);
    setTagTestMode(mode);
    setTagTestScope('all');
    setSelectedTagTestChannelIds([]);
    setSelectedTagTestModel('');
    setTagTestChannels([]);
    setTagTestLoading(true);
    setShowTagTestModal(true);

    try {
      const res = await API.get(
        `/api/channel/tag/channels?tag=${encodeURIComponent(tag)}`,
        { signal, disableDuplicate: true, skipErrorHandler: true },
      );
      if (signal.aborted) return;
      const { success, message, data } = res?.data || {};
      if (!success) {
        showError(message || t('获取标签渠道失败'));
        closeTagTestModal();
        return;
      }
      const channelList = Array.isArray(data)
        ? data
            .filter(canTestChannel)
            .map((channel) => decorateChannelRecord(channel))
        : [];
      setTagTestChannels(channelList);
    } catch (error) {
      if (signal.aborted || isRequestCanceled(error)) return;
      showError(
        error?.response?.data?.message ||
          error?.message ||
          t('获取标签渠道失败'),
      );
      closeTagTestModal();
    } finally {
      if (!signal.aborted) setTagTestLoading(false);
    }
  };

  const manualEnableChannelsByIds = async (channelIds = []) => {
    let enabledCount = 0;

    for (const channelId of channelIds) {
      try {
        const res = await API.post(`/api/channel/${channelId}/manual_enable`);
        const { success, message } = res?.data || {};
        if (success) {
          enabledCount++;
        } else {
          showError(message || t('开启渠道失败'));
        }
      } catch (error) {
        showError(
          error?.response?.data?.message || error?.message || t('开启渠道失败'),
        );
      }
    }

    if (enabledCount > 0) {
      showSuccess(
        t('已开启 ${count} 个渠道').replace('${count}', enabledCount),
      );
      await refresh();
    }

    return enabledCount;
  };

  const promptEnableChannelsAfterSuccess = async (testedChannels = []) => {
    const channelsToEnable = testedChannels.filter(canManageChannel);
    if (channelsToEnable.length === 0) {
      return false;
    }

    if (channelsToEnable.length === 1) {
      const channel = channelsToEnable[0];
      return new Promise((resolve) => {
        Modal.confirm({
          title: t('测试成功，是否开启该渠道？'),
          content: channel.name || `#${channel.id}`,
          centered: true,
          onOk: async () => {
            const enabledCount = await manualEnableChannelsByIds([channel.id]);
            resolve(enabledCount > 0);
          },
          onCancel: () => resolve(false),
        });
      });
    }

    let selectedIds = channelsToEnable.map((channel) => String(channel.id));
    return new Promise((resolve) => {
      Modal.confirm({
        title: t('以下渠道测试成功，是否开启？'),
        centered: true,
        content: (
          <Checkbox.Group
            defaultValue={selectedIds}
            onChange={(values) => {
              selectedIds = values.map((value) => String(value));
            }}
          >
            <div
              className='flex flex-col gap-2 overflow-y-auto'
              style={{ maxHeight: 280 }}
            >
              {channelsToEnable.map((channel) => (
                <Checkbox key={channel.id} value={String(channel.id)}>
                  {channel.name || `#${channel.id}`}
                </Checkbox>
              ))}
            </div>
          </Checkbox.Group>
        ),
        onOk: async () => {
          const enabledCount = await manualEnableChannelsByIds(selectedIds);
          resolve(enabledCount > 0);
        },
        onCancel: () => resolve(false),
      });
    });
  };

  // Channel operations
  const testAllChannels = async () => {
    const res = await API.get(`/api/channel/test`);
    const { success, message } = res.data;
    if (success) {
      showInfo(t('已成功开始测试所有已启用通道，请刷新页面查看结果。'));
    } else {
      showError(message);
    }
  };

  const deleteAllDisabledChannels = async () => {
    const res = await API.delete(`/api/channel/disabled`);
    const { success, message, data } = res.data;
    if (success) {
      showSuccess(
        t('已删除所有禁用渠道，共计 ${data} 个').replace('${data}', data),
      );
      await refresh();
    } else {
      showError(message);
    }
  };

  const updateAllChannelsBalance = async () => {
    const res = await API.get(`/api/channel/update_balance`);
    const { success, message } = res.data;
    if (success) {
      showInfo(t('已更新完毕所有已启用通道余额！'));
    } else {
      showError(message);
    }
  };

  const updateChannelBalance = async (record) => {
    if (record?.type === 57) {
      openCodexUsageModal({
        t,
        record,
        onCopy: async (text) => {
          const ok = await copy(text);
          if (ok) showSuccess(t('已复制'));
          else showError(t('复制失败'));
        },
      });
      return;
    }

    const res = await API.get(`/api/channel/update_balance/${record.id}/`);
    const { success, message, balance } = res.data;
    if (success) {
      updateChannelProperty(record.id, (channel) => {
        channel.balance = balance;
        channel.balance_updated_time = Date.now() / 1000;
      });
      showInfo(
        t('通道 ${name} 余额更新成功！').replace('${name}', record.name),
      );
    } else {
      showError(message);
    }
  };

  const fixChannelsAbilities = async () => {
    const res = await API.post(`/api/channel/fix`);
    const { success, message, data } = res.data;
    if (success) {
      showSuccess(
        t('已修复 ${success} 个通道，失败 ${fails} 个通道。')
          .replace('${success}', data.success)
          .replace('${fails}', data.fails),
      );
      await refresh();
    } else {
      showError(message);
    }
  };

  const checkOllamaVersion = async (record) => {
    try {
      const res = await API.get(`/api/channel/ollama/version/${record.id}`);
      const { success, message, data } = res.data;

      if (success) {
        const version = data?.version || '-';
        const infoMessage = t('当前 Ollama 版本为 ${version}').replace(
          '${version}',
          version,
        );

        const handleCopyVersion = async () => {
          if (!version || version === '-') {
            showInfo(t('暂无可复制的版本信息'));
            return;
          }

          const copied = await copy(version);
          if (copied) {
            showSuccess(t('已复制版本号'));
          } else {
            showError(t('复制失败，请手动复制'));
          }
        };

        Modal.info({
          title: t('Ollama 版本信息'),
          content: infoMessage,
          centered: true,
          footer: (
            <div className='flex justify-end gap-2'>
              <Button type='tertiary' onClick={handleCopyVersion}>
                {t('复制版本号')}
              </Button>
              <Button
                type='primary'
                theme='solid'
                onClick={() => Modal.destroyAll()}
              >
                {t('关闭')}
              </Button>
            </div>
          ),
          hasCancel: false,
          hasOk: false,
          closable: true,
          maskClosable: true,
        });
      } else {
        showError(message || t('获取 Ollama 版本失败'));
      }
    } catch (error) {
      const errMsg =
        error?.response?.data?.message ||
        error?.message ||
        t('获取 Ollama 版本失败');
      showError(errMsg);
    }
  };

  const confirmToolTest = (record, model, signal) =>
    new Promise((resolve) => {
      const finish = (ok) => {
        signal.removeEventListener('abort', cancel);
        resolve(ok);
      };
      const cancel = () => {
        modal.destroy();
        finish(false);
      };
      const modal = Modal.confirm({
        title: `${record.name} · ${model}`,
        style: { maxWidth: 'calc(100vw - 32px)', overflowWrap: 'anywhere' },
        content: t('将调用一次网页工具，供应商可能按次收费。'),
        okText: t('测试'),
        cancelText: t('取消'),
        centered: true,
        onOk: () => finish(true),
        onCancel: () => finish(false),
      });
      signal.addEventListener('abort', cancel, { once: true });
    });

  const performChannelTest = async (
    record,
    model,
    endpointType = '',
    stream = false,
    options = {},
  ) => {
    const {
      signal,
      silent = false,
      trackModelState = Boolean(model),
      confirmTool = false,
      promptEnableOnSuccess = false,
    } = options;
    const normalizedModel = model || '';
    const testKey = `${record.id}-${normalizedModel}`;

    if (signal.aborted) return;

    if (trackModelState) {
      setTestingModels((prev) => new Set([...prev, normalizedModel]));
    }

    try {
      let url = `/api/channel/test/${record.id}?model=${encodeURIComponent(normalizedModel)}`;
      if (endpointType) {
        url += `&endpoint_type=${encodeURIComponent(endpointType)}`;
      }
      if (stream) {
        url += `&stream=true`;
      }
      let res = await API.get(url, {
        signal,
        disableDuplicate: Boolean(signal) || silent || trackModelState,
        skipErrorHandler: true,
      });
      if (signal.aborted) return;
      // Only the individual model button can opt into a potentially billed POST.
      // The server identifies configured aliases; batch and tag checks stay GET-only.
      if (res.data.test_kind === 'deepseek_tool_confirmation' && confirmTool) {
        if (
          !(await confirmToolTest(record, normalizedModel, signal)) ||
          signal.aborted
        ) {
          return { success: false, skipped: true, channel: record };
        }
        res = await API.post(url, undefined, {
          signal,
          skipErrorHandler: true,
        });
        if (signal.aborted) return;
      }

      const {
        success: liveSuccess,
        message,
        time,
        error_code,
        test_kind,
        data,
      } = res.data;
      const success =
        test_kind === 'video_preflight' ? data?.passed === true : liveSuccess;
      const result = {
        success,
        message,
        time: time || 0,
        errorCode: error_code || null,
        testKind: test_kind,
        preflight: data,
        channel: record,
        model: normalizedModel,
      };

      if (trackModelState) {
        setModelTestResults((prev) => ({
          ...prev,
          [testKey]: {
            success,
            message,
            time: time || 0,
            timestamp: Date.now(),
            errorCode: error_code || null,
            testKind: test_kind,
            preflight: data,
          },
        }));
      }

      if (test_kind === 'deepseek_tool_confirmation') {
        if (!silent && !normalizedModel) showInfo(message);
      } else if (test_kind === 'video_preflight') {
        if (!silent)
          showInfo(
            t('视频仅进行配置预检，未生成视频，也不会改变渠道健康状态。'),
          );
      } else if (success) {
        if (test_kind !== 'deepseek_tool') {
          updateChannelProperty(record.id, (channel) => {
            channel.response_time = time * 1000;
            channel.test_time = Date.now() / 1000;
          });
        }

        if (!silent) {
          if (!normalizedModel) {
            showInfo(
              t('通道 ${name} 测试成功，耗时 ${time.toFixed(2)} 秒。')
                .replace('${name}', record.name)
                .replace('${time.toFixed(2)}', time.toFixed(2)),
            );
          } else {
            showInfo(
              t(
                '通道 ${name} 测试成功，模型 ${model} 耗时 ${time.toFixed(2)} 秒。',
              )
                .replace('${name}', record.name)
                .replace('${model}', normalizedModel)
                .replace('${time.toFixed(2)}', time.toFixed(2)),
            );
          }
        }

        if (
          promptEnableOnSuccess &&
          shouldPromptEnableChannelAfterManualTest(record)
        ) {
          await promptEnableChannelsAfterSuccess([record]);
        }
      } else if (!silent) {
        showError(message);
      }

      return result;
    } catch (error) {
      if (signal.aborted || isRequestCanceled(error)) return;
      const failedResult = {
        success: false,
        message:
          error.response?.data?.message || error.message || t('网络错误'),
        time: 0,
        errorCode: null,
        channel: record,
        model: normalizedModel,
      };

      if (trackModelState) {
        setModelTestResults((prev) => ({
          ...prev,
          [testKey]: {
            success: false,
            message: failedResult.message,
            time: 0,
            timestamp: Date.now(),
            errorCode: null,
          },
        }));
      }

      if (!silent) {
        showError(failedResult.message);
      }

      return failedResult;
    } finally {
      if (trackModelState && !signal.aborted) {
        setTestingModels((prev) => {
          const newSet = new Set(prev);
          newSet.delete(normalizedModel);
          return newSet;
        });
      }
    }
  };

  // Test channel - 单个模型测试，参考旧版实现
  const testChannel = async (
    record,
    model,
    endpointType = '',
    stream = false,
    options = {},
  ) =>
    performChannelTest(record, model, endpointType, stream, {
      ...options,
      signal: model ? modelTests.signal() : rowTests.signal(),
    });

  const runTagChannelsTest = async () => {
    if (!showTagTestModal || tagTestLoading || tagTestSubmitting) return;
    const signal = tagTests.signal();
    const targets = resolveTagTestTargets(
      tagTestChannels,
      tagTestScope,
      selectedTagTestChannelIds,
    );

    if (targets.length === 0) {
      showError(t('请先选择要测试的渠道'));
      return;
    }

    if (tagTestMode === 'model' && !selectedTagTestModel) {
      showError(t('请选择要测试的模型'));
      return;
    }

    setTagTestSubmitting(true);
    try {
      const results = [];
      for (const channel of targets) {
        const result = await performChannelTest(
          channel,
          tagTestMode === 'model' ? selectedTagTestModel : '',
          '',
          false,
          {
            signal,
            silent: true,
            trackModelState: false,
            promptEnableOnSuccess: false,
          },
        );
        if (signal.aborted) return;
        results.push(result);
      }

      const successChannels = results
        .filter(isLiveTestSuccess)
        .map((result) => result.channel);
      const { preflight: preflightCount, skipped } =
        summarizeModelTests(results);
      const summary = buildTagTestSummary(
        currentTagTestGroup?.tag ||
          currentTagTestGroup?.key ||
          currentTagTestGroup?.name,
        successChannels.length,
        targets.length - preflightCount - skipped,
      );

      if (preflightCount > 0)
        showInfo(
          t('视频配置预检 {{count}} 项，不计入生成成功或失败。', {
            count: preflightCount,
          }),
        );
      if (skipped) showInfo(`${t('已跳过')}: ${skipped}`);
      if (preflightCount + skipped === targets.length) {
        closeTagTestModal();
        return;
      }
      if (summary.tone === 'success') {
        showSuccess(summary.message);
      } else if (summary.tone === 'error') {
        showError(summary.message);
      } else {
        showInfo(summary.message);
      }

      if (successChannels.length > 0) {
        await refresh();
        if (signal.aborted) return;
      }
      closeTagTestModal();

      const channelsToEnable = successChannels.filter((channel) =>
        shouldPromptEnableChannelAfterManualTest(channel),
      );
      if (channelsToEnable.length > 0) {
        await promptEnableChannelsAfterSuccess(channelsToEnable);
      }
    } finally {
      if (!signal.aborted) setTagTestSubmitting(false);
    }
  };

  // 批量测试单个渠道的所有模型，参考旧版实现
  const batchTestModels = async () => {
    if (!currentTestChannel || !currentTestChannel.models) {
      showError(t('渠道模型信息不完整'));
      return;
    }

    const models = currentTestChannel.models
      .split(',')
      .filter((model) =>
        model.toLowerCase().includes(modelSearchKeyword.toLowerCase()),
      );

    if (models.length === 0) {
      showError(t('没有找到匹配的模型'));
      return;
    }

    if (isBatchTesting || testingModels.size) return;
    const signal = modelTests.signal();
    setIsBatchTesting(true);

    // 清空该渠道之前的测试结果
    setModelTestResults((prev) => {
      const newResults = { ...prev };
      models.forEach((model) => {
        const testKey = `${currentTestChannel.id}-${model}`;
        delete newResults[testKey];
      });
      return newResults;
    });

    try {
      showInfo(
        t('开始批量测试 ${count} 个模型，已清空上次结果...').replace(
          '${count}',
          models.length,
        ),
      );

      // 提高并发数量以加快测试速度，参考旧版的并发限制
      const concurrencyLimit = 5;
      const results = [];

      for (let i = 0; i < models.length; i += concurrencyLimit) {
        if (signal.aborted) return;
        const batch = models.slice(i, i + concurrencyLimit);
        showInfo(
          t('正在测试第 ${current} - ${end} 个模型 (共 ${total} 个)')
            .replace('${current}', i + 1)
            .replace('${end}', Math.min(i + concurrencyLimit, models.length))
            .replace('${total}', models.length),
        );

        const batchResults = await Promise.all(
          batch.map((model) =>
            performChannelTest(
              currentTestChannel,
              model,
              selectedEndpointType,
              isStreamTest,
              { signal },
            ),
          ),
        );
        if (signal.aborted) return;
        results.push(...batchResults);
        if (i + concurrencyLimit < models.length) {
          await new Promise((resolve) => setTimeout(resolve, 100));
        }
      }

      const counts = summarizeModelTests(results);
      const message = t(
        '批量检查完成：真实测试成功 {{success}}，失败 {{failed}}，视频配置预检 {{preflight}}。',
        counts,
      );
      showInfo(
        counts.skipped
          ? `${message} ${t('已跳过')}: ${counts.skipped}`
          : message,
      );
    } catch (error) {
      if (!signal.aborted)
        showError(t('批量测试过程中发生错误: ') + error.message);
    } finally {
      if (!signal.aborted) setIsBatchTesting(false);
    }
  };

  const handleCloseModal = () => {
    modelTests.stop();
    if (isBatchTesting) showInfo(t('关闭弹窗，已停止批量测试'));

    setShowModelTestModal(false);
    setModelSearchKeyword('');
    setIsBatchTesting(false);
    setTestingModels(new Set());
    setSelectedModelKeys([]);
    setModelTablePage(1);
    setSelectedEndpointType('');
    setIsStreamTest(false);
    // 可选择性保留测试结果，这里不清空以便用户查看
  };

  const upstreamUpdates = useChannelUpstreamUpdates({
    t,
    refresh,
  });

  const availableCategoryKeys = useMemo(() => {
    const keys = [CHANNEL_CATEGORY_ALL];
    Object.entries(categoryCounts).forEach(([k, v]) => {
      if (k !== CHANNEL_CATEGORY_ALL && v > 0) keys.push(String(k));
    });
    return keys;
  }, [categoryCounts]);

  return {
    usageOptions,
    changeUsageOptions,
    usageMeta,
    usageError,
    // 基础状态s
    channels,
    loading: loading || deleting,
    activePage,
    pageSize,
    channelCount,
    groupCatalog,
    idSort,
    enableTagMode,
    enableBatchDelete,
    statusFilter,
    compactMode,
    globalPassThroughEnabled,
    channelConcurrencySnapshot,

    // Permissions & ownership states
    canManageChannel,
    canTestChannel,
    canReadAll,
    canTestAny,
    canManageAny,
    canManageAll,
    isOwnScopeOnly,
    canReadLogs,
    ownerOptions,
    ownerFilter,
    handleOwnerFilterChange,
    ownerTargets,
    setOwnerTargets,
    assigningOwner,
    openOwnerAssignment,
    batchSetOwnerValue,
    setBatchSetOwnerValue,

    // UI 状态s
    showEdit,
    setShowEdit,
    editingChannel,
    setEditingChannel,
    showEditTag,
    setShowEditTag,
    editingTag,
    setEditingTag,
    selectedChannels,
    setSelectedChannels,
    showBatchSetTag,
    setShowBatchSetTag,
    batchSetTagValue,
    setBatchSetTagValue,

    // Column states
    visibleColumns,
    showColumnSelector,
    setShowColumnSelector,
    COLUMN_KEYS,

    // Display category states
    activeCategoryKey,
    handleCategoryChange,
    categoryCounts,
    availableCategoryKeys,

    // Model test states
    showModelTestModal,
    setShowModelTestModal,
    currentTestChannel,
    setCurrentTestChannel,
    modelSearchKeyword,
    setModelSearchKeyword,
    modelTestResults,
    setModelTestResults,
    testingModels,
    selectedModelKeys,
    setSelectedModelKeys,
    isBatchTesting,
    modelTablePage,
    setModelTablePage,
    selectedEndpointType,
    setSelectedEndpointType,
    isStreamTest,
    setIsStreamTest,
    allSelectingRef,
    showTagTestModal,
    currentTagTestGroup,
    tagTestMode,
    tagTestScope,
    setTagTestScope,
    tagTestLoading,
    tagTestSubmitting,
    tagTestChannels,
    selectedTagTestChannelIds,
    setSelectedTagTestChannelIds,
    tagTestModelOptions,
    selectedTagTestModel,
    setSelectedTagTestModel,

    // Multi-key management states
    showMultiKeyManageModal,
    setShowMultiKeyManageModal,
    currentMultiKeyChannel,
    setCurrentMultiKeyChannel,

    // Form
    formApi,
    setFormApi,
    formInitValues,

    // Helpers
    t,
    isMobile,

    // Upstream updates
    ...upstreamUpdates,

    // 函数集合
    loadChannels,
    searchChannels,
    refresh,
    manageChannel,
    manageTag,
    handlePageChange,
    handlePageSizeChange,
    copySelectedChannel,
    updateChannelProperty,
    submitTagEdit,
    closeEdit,
    handleRow,
    batchSetChannelTag,
    batchSetChannelOwner,
    batchDeleteChannels,
    testAllChannels,
    deleteAllDisabledChannels,
    updateAllChannelsBalance,
    updateChannelBalance,
    fixChannelsAbilities,
    checkOllamaVersion,
    testChannel,
    openTagTestModal,
    closeTagTestModal,
    runTagChannelsTest,
    batchTestModels,
    handleCloseModal,

    // Column functions
    handleColumnVisibilityChange,
    handleSelectAll,
    initDefaultColumns,
    getDefaultColumnVisibility,

    // Setters
    setIdSort,
    handleTagModeChange,
    setEnableBatchDelete,
    setStatusFilter,
    setCompactMode,
    setActivePage,
  };
};
