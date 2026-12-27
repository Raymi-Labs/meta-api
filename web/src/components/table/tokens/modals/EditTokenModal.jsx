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

import React, { useEffect, useState, useContext, useRef, useMemo } from 'react';
import {
  API,
  showError,
  showInfo,
  showSuccess,
  timestamp2string,
  getModelCategories,
  ADMIN_PERMISSIONS,
  hasAdminPerm,
} from '../../../../helpers';
import { quotaToUSDAmount, usdAmountToQuota } from '../../../../helpers/quota';
import { useIsMobile } from '../../../../hooks/common/useIsMobile';
import { useGroupHealth } from '../../../../hooks/group-health/useGroupHealth';
import { TokenGroupHealth } from '../TokenGroupHealth';
import {
  Button,
  SideSheet,
  Modal,
  Space,
  Spin,
  Typography,
  Card,
  Tag,
  Form,
  Col,
  Row,
} from '@douyinfe/semi-ui';
import { IconSave } from '@douyinfe/semi-icons';
import { useTranslation } from 'react-i18next';
import TokenGroupMultiPicker from '../TokenGroupMultiPicker';
import {
  formPatchForSelection,
  selectionFromForm,
} from '../tokenGroupSelection';
import {
  catalogGroupNames,
  loadTokenGroupCatalog,
  peekTokenGroupCatalog,
} from '../tokenGroupCatalog';
import {
  readTokenRouting,
  tokenRoutingPayload,
  tokenRoutingModelPreview,
} from '../tokenRouting';
import TokenModelCopyList from '../TokenModelCopyList';
import { UserContext } from '../../../../context/User';
import { useEnterpriseSelf } from '../../../../hooks/enterprise/useEnterpriseSelf';
import { StatusContext } from '../../../../context/Status';
import {
  filterTokenGroupsByHealth,
  resolveTokenGroupVendor,
} from '../tokenGroupUtils';
import {
  normalizeChannelLimitValues,
  sortChannelOptions,
  hasAccessLimits,
  hasQuotaSettings,
} from './editor/tokenEditorHelpers';
import TokenQuotaExpirySection from './editor/TokenQuotaExpirySection';
import TokenAccessLimitsSection from './editor/TokenAccessLimitsSection';

const { Text, Title } = Typography;
const TOKEN_CHANNEL_LIMIT_TAG_MODE_KEY = 'token-channel-limit-tag-mode';
const readStoredChannelLimitTagMode = () => {
  if (typeof window === 'undefined') {
    return false;
  }
  return localStorage.getItem(TOKEN_CHANNEL_LIMIT_TAG_MODE_KEY) === 'true';
};

const EditTokenModal = (props) => {
  const { t } = useTranslation();
  const enterprise = useEnterpriseSelf();
  const [statusState, statusDispatch] = useContext(StatusContext);
  const [loading, setLoading] = useState(false);
  const isMobile = useIsMobile();
  const formApiRef = useRef(null);
  const nameFieldRef = useRef(null);
  const loadedTokenValuesRef = useRef(null);
  const [models, setModels] = useState([]);
  const [availableGroups, setAvailableGroups] = useState({
    userId: null,
    groups: [],
  });
  const [userState] = useContext(UserContext);
  const groupRequestRef = useRef(0);
  const groupHealth = useGroupHealth({ enabled: Boolean(props.visiable) });
  const healthPending =
    groupHealth.loading && !groupHealth.data && !groupHealth.error;
  const selectableGroups = (values) =>
    filterTokenGroupsByHealth(
      availableGroups.userId === userState?.user?.id
        ? availableGroups.groups
        : [],
      groupHealth,
      values.routing_enabled
        ? readTokenRouting(values.routing_config).groups
        : [values.group],
    );
  const groupHealthByName = useMemo(
    () =>
      new Map(
        (groupHealth.data?.groups || []).map((stats) => [stats.group, stats]),
      ),
    [groupHealth.data],
  );
  const [channelOptions, setChannelOptions] = useState([]);
  const [tokenMode, setTokenMode] = useState('standard');
  const isAdminUser = hasAdminPerm(ADMIN_PERMISSIONS.RELAY_SPECIFY_CHANNEL);
  const isEdit = props.editingToken.id !== undefined;
  const isSellableToken = props.editingToken?.source_type === 'sellable_token';
  const channelRequestRef = useRef(0);
  const [channelLimitTagMode, setChannelLimitTagMode] = useState(
    readStoredChannelLimitTagMode,
  );
  const [groupsLoading, setGroupsLoading] = useState(false);
  const [groupsError, setGroupsError] = useState(false);
  const [modelsLoading, setModelsLoading] = useState(false);
  const [modelsError, setModelsError] = useState(false);
  const [modelGroups, setModelGroups] = useState({});
  const [channelsLoading, setChannelsLoading] = useState(false);
  const [channelsError, setChannelsError] = useState(false);
  const [tokenReady, setTokenReady] = useState(false);
  const [selectedGroup, setSelectedGroup] = useState('');
  const modelRequestRef = useRef(0);
  const tokenRequestRef = useRef(0);
  const submittingRef = useRef(false);
  const editorSessionRef = useRef(0);
  const quotaSectionRef = useRef(null);
  const advancedSectionRef = useRef(null);
  const Dialog = isEdit ? SideSheet : Modal;

  const getInitValues = () => ({
    name: '',
    remain_quota: 0,
    remain_amount: 0,
    expired_time: -1,
    unlimited_quota: true,
    model_limits_enabled: false,
    model_limits: [],
    channel_limits_enabled: false,
    channel_limits: [],
    allow_ips: '',
    group: '',
    routing_enabled: false,
    routing_config: '',
    group_vendor: '',
    cross_group_retry: false,
    // New tokens fall back to platform groups by default; the picker's
    // checkbox explains the price impact. Edits keep the stored value.
    auto_group_fallback: true,
    max_concurrency: 0,
    window_request_limit: 0,
    window_seconds: 0,
    tokenCount: 1,
    // 付款方只在创建时选择，默认企业；个人用户没有这一项。
    payer: enterprise.isMember ? 'enterprise' : 'personal',
    enterprise_limit_amount: 0,
    package_enabled: false,
    package_limit_amount: 0,
    package_limit_quota: 0,
    package_period: 'daily',
    package_period_mode: 'relative',
    package_custom_seconds: 86400,
    package_used_quota: 0,
    package_next_reset_time: 0,
  });

  const applyLoadedTokenValues = () => {
    if (!formApiRef.current) return;
    const values = loadedTokenValuesRef.current;
    if (!values) return;
    formApiRef.current.setValues(values);
    if (isEdit) {
      if (quotaSectionRef.current)
        quotaSectionRef.current.open = hasQuotaSettings(values);
      if (advancedSectionRef.current)
        advancedSectionRef.current.open = hasAccessLimits(values);
    }
    if (values.package_limit_amount !== undefined) {
      // 首次挂载时显式回填套餐额度，避免初始 0.00 残留。
      formApiRef.current.setValue(
        'package_limit_amount',
        values.package_limit_amount,
      );
    }
  };

  const handleCancel = () => {
    editorSessionRef.current += 1;
    setChannelLimitTagMode(readStoredChannelLimitTagMode());
    props.handleClose();
  };

  const setExpiredTime = (month, day, hour, minute) => {
    let now = new Date();
    let timestamp = now.getTime() / 1000;
    let seconds = month * 30 * 24 * 60 * 60;
    seconds += day * 24 * 60 * 60;
    seconds += hour * 60 * 60;
    seconds += minute * 60;
    if (!formApiRef.current) return;
    if (seconds !== 0) {
      timestamp += seconds;
      formApiRef.current.setValue('expired_time', timestamp2string(timestamp));
    } else {
      formApiRef.current.setValue('expired_time', -1);
    }
  };

  const buildModelOptions = (data) => {
    const categories = getModelCategories(t);
    return data.map((model) => {
      let icon = null;
      for (const [key, category] of Object.entries(categories)) {
        if (key !== 'all' && category.filter({ model_name: model })) {
          icon = category.icon;
          break;
        }
      }
      return {
        label: (
          <span className='flex items-center gap-1'>
            {icon}
            {model}
          </span>
        ),
        value: model,
      };
    });
  };

  const syncModelLimitsWithOptions = (optionList, shouldNotify = false) => {
    if (!formApiRef.current) return;
    const allowedValues = new Set(optionList.map((item) => item.value));
    const currentValues = formApiRef.current.getValue('model_limits') || [];
    const nextValues = currentValues.filter((model) =>
      allowedValues.has(model),
    );
    if (nextValues.length === currentValues.length) return;
    formApiRef.current.setValue('model_limits', nextValues);
    if (loadedTokenValuesRef.current) {
      loadedTokenValuesRef.current = {
        ...loadedTokenValuesRef.current,
        model_limits: nextValues,
      };
    }
    if (shouldNotify) {
      showInfo(t('已自动移除当前分组不可用的模型限制'));
    }
  };

  const buildChannelOptions = (data) => {
    return (Array.isArray(data) ? data : []).map((channel) => {
      const channelId = String(channel.id);
      const rawChannelName = `${channel.name} (#${channel.id})`;
      const available = channel.available !== false;
      const channelName = available
        ? rawChannelName
        : `${rawChannelName}（${t('已保存，当前不可选')}）`;
      const channelTag =
        typeof channel.tag === 'string' ? channel.tag.trim() : '';
      const matchedGroupsArray = Array.isArray(channel.matched_groups)
        ? channel.matched_groups
        : [];
      const matchedModelsArray = Array.isArray(channel.matched_models)
        ? channel.matched_models
        : [];
      const matchedGroups = Array.isArray(channel.matched_groups)
        ? channel.matched_groups.join(', ')
        : '';
      const matchedModels = Array.isArray(channel.matched_models)
        ? channel.matched_models.slice(0, 3).join(', ')
        : '';
      const hiddenModelCount = Array.isArray(channel.matched_models)
        ? Math.max(channel.matched_models.length - 3, 0)
        : 0;
      const summaryParts = [];
      if (matchedGroups) {
        summaryParts.push(`${t('分组')}: ${matchedGroups}`);
      }
      if (matchedModels) {
        summaryParts.push(
          `${t('模型')}: ${matchedModels}${hiddenModelCount > 0 ? ` +${hiddenModelCount}` : ''}`,
        );
      }
      if (!available) {
        summaryParts.push(t('该渠道已保存在令牌限制中，当前不可重新选择'));
      }
      const summary = summaryParts.join(' | ');
      return {
        label: (
          <div className='flex flex-col'>
            <span className={available ? '' : 'text-gray-500'}>
              {channelName}
            </span>
            {summary ? (
              <span className='text-xs text-gray-500'>{summary}</span>
            ) : null}
          </div>
        ),
        value: channelId,
        disabled: !available,
        available,
        rawChannelName,
        channelName,
        channelSummary: summary,
        channelTag,
        matchedGroups: matchedGroupsArray,
        matchedModels: matchedModelsArray,
      };
    });
  };

  const createPreservedChannelOption = (channelId, fallbackOption) => {
    const value = String(channelId);
    const rawChannelName =
      fallbackOption?.rawChannelName ||
      fallbackOption?.channelName ||
      `${t('渠道')} #${value}`;
    const channelName = `${rawChannelName}（${t('已保存，当前不可选')}）`;
    const matchedGroups = Array.isArray(fallbackOption?.matchedGroups)
      ? fallbackOption.matchedGroups
      : [];
    const matchedModels = Array.isArray(fallbackOption?.matchedModels)
      ? fallbackOption.matchedModels
      : [];
    const summaryParts = [];
    if (matchedGroups.length > 0) {
      summaryParts.push(`${t('分组')}: ${matchedGroups.join(', ')}`);
    }
    if (matchedModels.length > 0) {
      const visibleModels = matchedModels.slice(0, 3).join(', ');
      const hiddenModelCount = Math.max(matchedModels.length - 3, 0);
      summaryParts.push(
        `${t('模型')}: ${visibleModels}${hiddenModelCount > 0 ? ` +${hiddenModelCount}` : ''}`,
      );
    }
    summaryParts.push(t('该渠道已保存在令牌限制中，当前不可重新选择'));
    const channelSummary = summaryParts.join(' | ');
    return {
      label: (
        <div className='flex flex-col'>
          <span className='text-gray-500'>{channelName}</span>
          <span className='text-xs text-gray-500'>{channelSummary}</span>
        </div>
      ),
      value,
      disabled: true,
      available: false,
      rawChannelName,
      channelName,
      channelSummary,
      channelTag:
        typeof fallbackOption?.channelTag === 'string'
          ? fallbackOption.channelTag
          : '',
      matchedGroups,
      matchedModels,
    };
  };

  const mergePreservedChannelOptions = (optionList, selectedChannelLimits) => {
    const mergedMap = new Map(
      (optionList || []).map((option) => [String(option.value), option]),
    );
    const fallbackMap = new Map(
      channelOptions.map((option) => [String(option.value), option]),
    );
    normalizeChannelLimitValues(selectedChannelLimits).forEach((channelId) => {
      if (mergedMap.has(channelId)) {
        return;
      }
      mergedMap.set(
        channelId,
        createPreservedChannelOption(channelId, fallbackMap.get(channelId)),
      );
    });
    return sortChannelOptions(Array.from(mergedMap.values()));
  };

  const alignChannelLimitValues = (
    channelLimits,
    optionList = channelOptions,
  ) => {
    const allowedValues = optionList.map((item) => String(item.value));
    const selectedSet = new Set(normalizeChannelLimitValues(channelLimits));
    return allowedValues.filter((channelId) => selectedSet.has(channelId));
  };

  const applyChannelLimitValues = (
    channelLimits,
    optionList = channelOptions,
  ) => {
    if (!formApiRef.current) return;
    const nextValues = alignChannelLimitValues(channelLimits, optionList);
    formApiRef.current.setValue('channel_limits', nextValues);
    if (loadedTokenValuesRef.current) {
      loadedTokenValuesRef.current = {
        ...loadedTokenValuesRef.current,
        channel_limits: nextValues,
      };
    }
  };

  const getStoredChannelLimitValues = () => {
    const formValues = formApiRef.current?.getValue('channel_limits');
    const normalizedFormValues = normalizeChannelLimitValues(
      Array.isArray(formValues) ? formValues : [],
    );
    if (normalizedFormValues.length > 0) {
      return normalizedFormValues;
    }
    return normalizeChannelLimitValues(
      loadedTokenValuesRef.current?.channel_limits,
    );
  };

  const syncChannelLimitsWithOptions = (optionList, shouldNotify = false) => {
    if (!formApiRef.current) return;
    const currentValues = getStoredChannelLimitValues();
    const nextValues = alignChannelLimitValues(currentValues, optionList);
    // 始终重新应用，避免中间请求污染表单值后无法恢复
    applyChannelLimitValues(nextValues, optionList);
    if (shouldNotify && nextValues.length < currentValues.length) {
      showInfo(t('已自动移除当前分组或模型限制下不可用的渠道'));
    }
  };

  const loadModels = async (groupValue = '', shouldNotify = false) => {
    const requestId = ++modelRequestRef.current;
    setModelsLoading(true);
    setModelsError(false);
    try {
      let res = await API.get(`/api/token/models`, {
        disableDuplicate: true,
        params: {
          group: groupValue,
          payer:
            formApiRef.current?.getValue('payer') === 'enterprise'
              ? 'enterprise'
              : undefined,
          detail: true,
          routing_config: tokenRoutingModelPreview(
            formApiRef.current?.getValues(),
          ),
          auto_group_fallback: !!(
            formApiRef.current?.getValue('auto_group_fallback') ??
            getInitValues().auto_group_fallback
          ),
        },
      });
      if (requestId !== modelRequestRef.current) return;
      const { success, message, data } = res.data;
      if (success) {
        const localModelOptions = buildModelOptions(
          Array.isArray(data)
            ? data.map((item) => (typeof item === 'string' ? item : item.name))
            : [],
        );
        setModelGroups(
          Object.fromEntries(
            (Array.isArray(data) ? data : [])
              .filter((item) => Array.isArray(item?.groups))
              .map((item) => [item.name, item.groups]),
          ),
        );
        setModels(localModelOptions);
        if (shouldNotify && !formApiRef.current?.getValue('routing_enabled'))
          syncModelLimitsWithOptions(localModelOptions, true);
      } else {
        setModels([]);
        setModelsError(true);
        showError(t(message));
      }
    } catch {
      if (requestId === modelRequestRef.current) {
        setModels([]);
        setModelsError(true);
      }
    } finally {
      if (requestId === modelRequestRef.current) setModelsLoading(false);
    }
  };

  const loadChannels = async (
    groupValue = '',
    modelLimits = [],
    shouldNotify = false,
  ) => {
    const channelPayer = isEdit
      ? props.editingToken.payer
      : formApiRef.current?.getValue('payer');
    if (!isAdminUser || isSellableToken || channelPayer === 'enterprise') {
      setChannelOptions([]);
      return [];
    }
    const requestId = ++channelRequestRef.current;
    setChannelsLoading(true);
    setChannelsError(false);
    let res;
    try {
      res = await API.get(`/api/token/channels`, {
        disableDuplicate: true,
        params: {
          group: groupValue,
          routing_config: tokenRoutingPayload(
            formApiRef.current?.getValues() || {},
          ),
          auto_group_fallback: !!(
            formApiRef.current?.getValue('auto_group_fallback') ??
            getInitValues().auto_group_fallback
          ),
          model_limits: Array.isArray(modelLimits)
            ? modelLimits.join(',')
            : String(modelLimits || ''),
          token_id: isEdit ? props.editingToken.id : undefined,
        },
      });
    } catch {
      if (requestId === channelRequestRef.current) {
        setChannelOptions([]);
        setChannelsError(true);
        setChannelsLoading(false);
      }
      return [];
    }
    if (requestId !== channelRequestRef.current) return [];
    setChannelsLoading(false);
    const { success, message, data } = res.data;
    if (success) {
      const selectedChannelLimits = getStoredChannelLimitValues();
      const localChannelOptions = mergePreservedChannelOptions(
        buildChannelOptions(data),
        selectedChannelLimits,
      );
      setChannelOptions(localChannelOptions);
      if (shouldNotify) syncChannelLimitsWithOptions(localChannelOptions, true);
      return localChannelOptions;
    } else {
      setChannelsError(true);
      setChannelOptions([]);
      showError(t(message));
      return [];
    }
  };

  const loadGroups = async (payerArg) => {
    // 企业付款的令牌按企业计费用户组取可选分组；重试按钮会传入事件对象，这里只认字符串。
    const payer =
      typeof payerArg === 'string'
        ? payerArg
        : isEdit
          ? props.editingToken.payer
          : (formApiRef.current?.getValue('payer') ?? getInitValues().payer);
    const requestId = ++groupRequestRef.current;
    setGroupsLoading(true);
    setGroupsError(false);
    setAvailableGroups({ userId: null, groups: [] });
    let res;
    try {
      // A reopened or account-switched dialog needs a fresh permission snapshot,
      // not another subscriber to a previous account's in-flight GET.
      res = await API.get(`/api/user/self/groups`, {
        disableDuplicate: true,
        params: payer === 'enterprise' ? { payer } : undefined,
      });
    } catch {
      if (requestId === groupRequestRef.current) {
        setGroupsError(true);
        setGroupsLoading(false);
      }
      return;
    }
    if (requestId !== groupRequestRef.current) return;
    setGroupsLoading(false);
    const { success, message, data } = res.data;
    if (success) {
      let localGroupOptions = Object.entries(data).map(([group, info]) => ({
        label: info.desc,
        value: group,
        ratio: info.ratio,
      }));
      // Existing auto tokens remain editable; new tokens choose a preferred group.
      if (!isEdit) {
        localGroupOptions = localGroupOptions.filter(
          ({ value }) => value !== 'auto',
        );
      }
      setAvailableGroups({
        userId: userState?.user?.id,
        groups: localGroupOptions,
      });
    } else {
      setGroupsError(true);
      showError(t(message));
    }
  };

  const loadToken = async () => {
    const requestId = ++tokenRequestRef.current;
    setTokenReady(false);
    loadedTokenValuesRef.current = null;
    setLoading(true);
    try {
      let res = await API.get(`/api/token/${props.editingToken.id}`, {
        disableDuplicate: true,
      });
      if (requestId !== tokenRequestRef.current) return;
      const { success, message, data } = res.data;
      if (success) {
        if (data.expired_time !== -1) {
          data.expired_time = timestamp2string(data.expired_time);
        }
        if (data.model_limits !== '') {
          data.model_limits = data.model_limits.split(',');
        } else {
          data.model_limits = [];
        }
        if (data.channel_limits !== '') {
          data.channel_limits = data.channel_limits.split(',');
        } else {
          data.channel_limits = [];
        }
        if (!data.package_period || data.package_period === 'none') {
          data.package_period = 'daily';
        }
        data.remain_amount = quotaToUSDAmount(data.remain_quota || 0);
        data.package_limit_amount = quotaToUSDAmount(
          data.package_limit_quota || 0,
        );
        data.group_vendor = resolveTokenGroupVendor(data.group);
        data.enterprise_limit_amount = quotaToUSDAmount(
          data.enterprise_limit_quota || 0,
        );
        data.routing_enabled = !!data.routing_config;
        if (data.routing_enabled) {
          // Multi-group tokens keep fallback in the routing config; the legacy
          // flag never applied to them, so it must not pre-check the box.
          data.auto_group_fallback = readTokenRouting(
            data.routing_config,
          ).auto_fallback;
        }
        loadedTokenValuesRef.current = { ...getInitValues(), ...data };
        applyLoadedTokenValues();
        await loadModels(data.group || '');
        if (requestId !== tokenRequestRef.current) return;
        const loadedOptions = await loadChannels(
          data.group || '',
          data.model_limits || [],
        );
        if (requestId !== tokenRequestRef.current) return;
        // 渠道选项加载完成后，重新同步 channel_limits 确保回显正确
        if (
          Array.isArray(data.channel_limits) &&
          data.channel_limits.length > 0 &&
          loadedOptions.length > 0
        ) {
          applyChannelLimitValues(data.channel_limits, loadedOptions);
        }
        setTokenMode(data.package_enabled ? 'package' : 'standard');
        setTokenReady(true);
      } else {
        showError(message);
      }
    } catch {
      if (requestId === tokenRequestRef.current)
        showError(t('令牌加载失败，请重新打开'));
    } finally {
      if (requestId === tokenRequestRef.current) setLoading(false);
    }
  };

  // Model -> groups catalog (with vendors) for the picker's vendor column,
  // built from every explicit group this account may use. It only filters the
  // group list. The tokens page prefetches it; a cached copy shows at once.
  const [modelCatalog, setModelCatalog] = useState({
    data: null,
    loading: false,
    error: false,
  });
  const [modelVendors, setModelVendors] = useState({});
  const catalogRequestRef = useRef(0);
  const loadModelCatalog = async (force = false) => {
    const userId = userState?.user?.id;
    const names = catalogGroupNames(availableGroups.groups);
    const requestId = ++catalogRequestRef.current;
    if (!names.length) {
      setModelCatalog({
        data: force ? {} : null,
        loading: false,
        error: false,
      });
      setModelVendors({});
      return;
    }
    const cached = !force && peekTokenGroupCatalog(userId, names);
    if (cached) {
      setModelCatalog({ data: cached.catalog, loading: false, error: false });
      setModelVendors(cached.vendors);
      if (cached.fresh) return;
    } else {
      setModelCatalog((prev) => ({ ...prev, loading: true, error: false }));
    }
    try {
      const value = await loadTokenGroupCatalog(userId, names, { force });
      if (requestId !== catalogRequestRef.current) return;
      setModelCatalog({ data: value.catalog, loading: false, error: false });
      setModelVendors(value.vendors);
    } catch {
      // A stale cached copy stays usable; only an empty picker shows the error.
      if (requestId === catalogRequestRef.current && !cached)
        setModelCatalog({ data: null, loading: false, error: true });
    }
  };
  useEffect(() => {
    if (props.visiable && availableGroups.userId === userState?.user?.id)
      loadModelCatalog();
    return () => {
      catalogRequestRef.current += 1;
    };
  }, [props.visiable, availableGroups, userState?.user?.id]);

  const applyGroupSelection = (next) => {
    const api = formApiRef.current;
    if (!api) return;
    const patch = formPatchForSelection(
      next,
      api.getValues(),
      readTokenRouting,
    );
    // routing_config before group: each setValue reloads models, and the last
    // reload must see the final pair.
    api.setValue('routing_enabled', patch.routing_enabled);
    api.setValue('routing_config', patch.routing_config);
    api.setValue('group', patch.group);
  };
  const syncRoutingFallback = (checked) => {
    const api = formApiRef.current;
    if (!api?.getValue('routing_enabled')) return;
    const config = readTokenRouting(api.getValue('routing_config'));
    api.setValue(
      'routing_config',
      JSON.stringify({
        groups: config.groups,
        model_groups: config.model_groups,
        ...(checked ? { auto_fallback: true } : {}),
      }),
    );
  };

  useEffect(() => {
    setAvailableGroups({ userId: null, groups: [] });
    if (props.visiable) loadGroups();
    return () => {
      groupRequestRef.current += 1;
    };
  }, [props.visiable, props.editingToken.id, userState?.user?.id]);

  useEffect(() => {
    editorSessionRef.current += 1;
    submittingRef.current = false;
    setTokenReady(false);
    setSelectedGroup('');
    if (quotaSectionRef.current) quotaSectionRef.current.open = false;
    if (advancedSectionRef.current) advancedSectionRef.current.open = false;
    if (props.visiable) {
      setChannelLimitTagMode(readStoredChannelLimitTagMode());
      if (isEdit) {
        loadToken();
      } else {
        loadedTokenValuesRef.current = null;
        formApiRef.current?.setValues(getInitValues());
        setTokenMode('standard');
        setLoading(false);
        setModels([]);
        setModelsError(false);
        setModelsLoading(false);
        setChannelOptions([]);
        setChannelsError(false);
        setChannelsLoading(false);
      }
    } else {
      loadedTokenValuesRef.current = null;
      formApiRef.current?.reset();
      setChannelOptions([]);
      setChannelLimitTagMode(readStoredChannelLimitTagMode());
    }
    return () => {
      editorSessionRef.current += 1;
      tokenRequestRef.current += 1;
      modelRequestRef.current += 1;
      channelRequestRef.current += 1;
    };
  }, [props.visiable, props.editingToken.id, userState?.user?.id]);

  const channelTagGroups = useMemo(() => {
    const tagGroupMap = new Map();
    const untaggedChannels = [];

    channelOptions
      .filter((option) => option.available !== false)
      .forEach((option) => {
        const channelTag = (option.channelTag || '').trim();
        if (!channelTag) {
          untaggedChannels.push(option);
          return;
        }

        if (!tagGroupMap.has(channelTag)) {
          tagGroupMap.set(channelTag, {
            tag: channelTag,
            value: `tag:${channelTag}`,
            channelIds: [],
            channels: [],
            matchedGroupsSet: new Set(),
            matchedModelsSet: new Set(),
          });
        }

        const tagGroup = tagGroupMap.get(channelTag);
        tagGroup.channelIds.push(option.value);
        tagGroup.channels.push(option);
        (option.matchedGroups || []).forEach((groupName) =>
          tagGroup.matchedGroupsSet.add(groupName),
        );
        (option.matchedModels || []).forEach((modelName) =>
          tagGroup.matchedModelsSet.add(modelName),
        );
      });

    return {
      tagGroups: Array.from(tagGroupMap.values())
        .map((tagGroup) => ({
          ...tagGroup,
          matchedGroups: Array.from(tagGroup.matchedGroupsSet).sort(),
          matchedModels: Array.from(tagGroup.matchedModelsSet).sort(),
        }))
        .sort((a, b) => a.tag.localeCompare(b.tag, 'zh-CN')),
      untaggedChannels,
    };
  }, [channelOptions]);

  const updateChannelLimitTagMode = (enabled) => {
    setChannelLimitTagMode(enabled);
  };

  const getChannelTagSelectionCount = (selectedSet, channelIds) => {
    return channelIds.reduce(
      (count, channelId) =>
        count + (selectedSet.has(String(channelId)) ? 1 : 0),
      0,
    );
  };

  const getChannelTagSummary = (tagGroup) => {
    const summaryParts = [`${tagGroup.channelIds.length}${t(' 个渠道')}`];
    if (tagGroup.matchedGroups.length > 0) {
      summaryParts.push(`${t('分组')}: ${tagGroup.matchedGroups.join(', ')}`);
    }
    if (tagGroup.matchedModels.length > 0) {
      const visibleModels = tagGroup.matchedModels.slice(0, 3).join(', ');
      const hiddenModelCount = Math.max(tagGroup.matchedModels.length - 3, 0);
      summaryParts.push(
        `${t('模型')}: ${visibleModels}${hiddenModelCount > 0 ? ` +${hiddenModelCount}` : ''}`,
      );
    }
    return summaryParts.join(' | ');
  };

  const toggleChannelTagGroup = (tagGroup, checked) => {
    const currentValues = formApiRef.current?.getValue('channel_limits') || [];
    const selectedSet = new Set(
      currentValues.map((channelId) => String(channelId)),
    );
    tagGroup.channelIds.forEach((channelId) => {
      if (checked) {
        selectedSet.add(String(channelId));
      } else {
        selectedSet.delete(String(channelId));
      }
    });
    applyChannelLimitValues(Array.from(selectedSet));
  };

  const toggleSingleChannelLimit = (channelId, checked) => {
    const currentValues = formApiRef.current?.getValue('channel_limits') || [];
    const selectedSet = new Set(currentValues.map((value) => String(value)));
    if (checked) {
      selectedSet.add(String(channelId));
    } else {
      selectedSet.delete(String(channelId));
    }
    applyChannelLimitValues(Array.from(selectedSet));
  };

  const removeChannelLimitValues = (channelIds) => {
    const currentValues = formApiRef.current?.getValue('channel_limits') || [];
    const removingSet = new Set(
      (channelIds || []).map((channelId) => String(channelId)),
    );
    const nextValues = currentValues.filter(
      (channelId) => !removingSet.has(String(channelId)),
    );
    applyChannelLimitValues(nextValues);
  };

  const switchTokenMode = (mode) => {
    setTokenMode(mode);
    if (!formApiRef.current) return;
    const isPackage = mode === 'package';
    formApiRef.current.setValue('package_enabled', isPackage);
    if (isPackage) {
      const currentPeriod = formApiRef.current.getValue('package_period');
      if (!currentPeriod || currentPeriod === 'none') {
        formApiRef.current.setValue('package_period', 'daily');
      }
      const currentLimit = Number(
        formApiRef.current.getValue('package_limit_quota') || 0,
      );
      if (currentLimit <= 0) {
        formApiRef.current.setValue('package_limit_amount', 10);
        formApiRef.current.setValue(
          'package_limit_quota',
          usdAmountToQuota(10),
        );
      }
    } else {
      formApiRef.current.setValue('package_limit_amount', 0);
      formApiRef.current.setValue('package_period', 'daily');
      formApiRef.current.setValue('package_limit_quota', 0);
      formApiRef.current.setValue('package_custom_seconds', 86400);
      formApiRef.current.setValue('package_used_quota', 0);
      formApiRef.current.setValue('package_next_reset_time', 0);
    }
  };

  const normalizePackageFields = (localInputs) => {
    const isPackage = tokenMode === 'package';
    localInputs.package_enabled = isPackage;
    if (!isPackage) {
      localInputs.package_limit_amount = 0;
      localInputs.package_limit_quota = 0;
      localInputs.package_period = 'none';
      localInputs.package_period_mode = 'relative';
      localInputs.package_custom_seconds = 0;
      localInputs.package_used_quota = 0;
      localInputs.package_next_reset_time = 0;
      return { ok: true };
    }
    localInputs.package_limit_amount = Number(
      localInputs.package_limit_amount || 0,
    );
    localInputs.package_limit_quota = usdAmountToQuota(
      localInputs.package_limit_amount,
    );
    localInputs.package_used_quota =
      parseInt(localInputs.package_used_quota, 10) || 0;
    localInputs.package_next_reset_time =
      parseInt(localInputs.package_next_reset_time, 10) || 0;
    const period = (localInputs.package_period || '').trim();
    if (!['hourly', 'daily', 'weekly', 'monthly', 'custom'].includes(period)) {
      return { ok: false, message: t('套餐周期无效') };
    }
    localInputs.package_period = period;
    // custom 周期本身就是相对的，强制设为 relative
    if (period === 'custom') {
      localInputs.package_period_mode = 'relative';
    } else {
      const mode = (localInputs.package_period_mode || '').trim();
      localInputs.package_period_mode = ['relative', 'natural'].includes(mode)
        ? mode
        : 'relative';
    }
    if (localInputs.package_limit_quota <= 0) {
      return { ok: false, message: t('周期金额必须大于 0') };
    }
    if (period === 'custom') {
      localInputs.package_custom_seconds =
        parseInt(localInputs.package_custom_seconds, 10) || 0;
      if (localInputs.package_custom_seconds <= 0) {
        return { ok: false, message: t('自定义周期秒数必须大于 0') };
      }
    } else {
      localInputs.package_custom_seconds = 0;
    }
    if (localInputs.package_used_quota < 0) {
      localInputs.package_used_quota = 0;
    }
    if (localInputs.package_next_reset_time < 0) {
      localInputs.package_next_reset_time = 0;
    }
    return { ok: true };
  };

  const normalizeRemainQuotaFields = (localInputs) => {
    localInputs.remain_amount = Number(localInputs.remain_amount || 0);
    if (localInputs.unlimited_quota) {
      localInputs.remain_quota = parseInt(localInputs.remain_quota, 10) || 0;
      return { ok: true };
    }
    localInputs.remain_quota = usdAmountToQuota(localInputs.remain_amount);
    if (localInputs.remain_quota < 0) {
      localInputs.remain_quota = 0;
    }
    return { ok: true };
  };

  const normalizeRuntimeLimitFields = (localInputs) => {
    localInputs.max_concurrency =
      parseInt(localInputs.max_concurrency, 10) || 0;
    localInputs.window_request_limit =
      parseInt(localInputs.window_request_limit, 10) || 0;
    localInputs.window_seconds = parseInt(localInputs.window_seconds, 10) || 0;

    if (localInputs.max_concurrency < 0) {
      return { ok: false, message: t('并发上限不能小于 0') };
    }
    if (localInputs.window_request_limit < 0) {
      return { ok: false, message: t('窗口请求上限不能小于 0') };
    }
    if (localInputs.window_seconds < 0) {
      return { ok: false, message: t('窗口时长不能小于 0') };
    }
    if (
      localInputs.window_request_limit > 0 &&
      localInputs.window_seconds <= 0
    ) {
      return {
        ok: false,
        message: t('设置请求窗口限制时，窗口时长必须大于 0'),
      };
    }
    if (
      localInputs.window_seconds > 0 &&
      localInputs.window_request_limit <= 0
    ) {
      return {
        ok: false,
        message: t('设置窗口时长时，请同时设置窗口请求上限'),
      };
    }
    return { ok: true };
  };

  const generateRandomSuffix = () => {
    const characters =
      'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';
    let result = '';
    for (let i = 0; i < 6; i++) {
      result += characters.charAt(
        Math.floor(Math.random() * characters.length),
      );
    }
    return result;
  };

  const sanitizeModelLimits = (modelLimits) => {
    if (formApiRef.current?.getValue('routing_enabled'))
      return modelLimits || [];
    if (
      isEdit &&
      formApiRef.current?.getValue('group') ===
        loadedTokenValuesRef.current?.group
    )
      return modelLimits || [];
    const allowedValues = new Set(models.map((item) => item.value));
    return (modelLimits || []).filter((model) => allowedValues.has(model));
  };

  const sanitizeChannelLimits = (channelLimits) => {
    if (
      isEdit &&
      formApiRef.current?.getValue('group') ===
        loadedTokenValuesRef.current?.group
    )
      return channelLimits || [];
    return alignChannelLimitValues(channelLimits);
  };

  const submit = async (values) => {
    if (
      submittingRef.current ||
      loading ||
      (isEdit && !tokenReady) ||
      groupsLoading ||
      healthPending ||
      groupsError ||
      modelsLoading ||
      modelsError ||
      channelsLoading ||
      channelsError
    )
      return;
    if (
      (!isEdit || values.group !== loadedTokenValuesRef.current?.group) &&
      !availableGroups.groups.some((group) => group.value === values.group)
    ) {
      showError(t('请选择令牌分组'));
      return;
    }
    if (values.routing_enabled) {
      const config = readTokenRouting(tokenRoutingPayload(values));
      if (
        !config.groups.length ||
        Object.values(config.model_groups).some((groups) => !groups.length)
      ) {
        showError(t('请为 Key 和每条模型规则选择有效分组'));
        return;
      }
    }
    submittingRef.current = true;
    const session = editorSessionRef.current;
    const isCurrentSession = () => session === editorSessionRef.current;
    setLoading(true);
    try {
      if (isEdit) {
        let { tokenCount: _tc, ...localInputs } = values;
        if (!isSellableToken) {
          const remainResult = normalizeRemainQuotaFields(localInputs);
          if (!remainResult.ok) {
            showError(remainResult.message);
            setLoading(false);
            return;
          }
          const packageResult = normalizePackageFields(localInputs);
          if (!packageResult.ok) {
            showError(packageResult.message);
            setLoading(false);
            return;
          }
          const runtimeLimitResult = normalizeRuntimeLimitFields(localInputs);
          if (!runtimeLimitResult.ok) {
            showError(runtimeLimitResult.message);
            setLoading(false);
            return;
          }
          localInputs.model_limits = sanitizeModelLimits(
            localInputs.model_limits,
          );
          localInputs.channel_limits = isAdminUser
            ? sanitizeChannelLimits(localInputs.channel_limits)
            : loadedTokenValuesRef.current?.channel_limits || [];
          delete localInputs.remain_amount;
          delete localInputs.package_limit_amount;
          if (localInputs.expired_time !== -1) {
            let time = Date.parse(localInputs.expired_time);
            if (isNaN(time)) {
              showError(t('过期时间格式错误！'));
              setLoading(false);
              return;
            }
            localInputs.expired_time = Math.ceil(time / 1000);
          }
          localInputs.model_limits = localInputs.model_limits.join(',');
          localInputs.model_limits_enabled =
            localInputs.model_limits.length > 0;
          localInputs.channel_limits = localInputs.channel_limits.join(',');
          // An empty effective list after a transfer still blocks routing.
          // Do not remove that restriction while editing an unrelated field.
          const loaded = loadedTokenValuesRef.current;
          localInputs.channel_limits_enabled =
            localInputs.channel_limits.length > 0 ||
            (loaded?.channel_limits_enabled === true && !loaded.channel_limits?.length);
          localInputs.routing_config = tokenRoutingPayload(values);
          delete localInputs.routing_enabled;
          delete localInputs.group_vendor;
        } else {
          localInputs = {
            name: localInputs.name,
            group: localInputs.group,
            status: props.editingToken.status,
          };
        }
        if (values.payer === 'enterprise' && !isSellableToken) {
          localInputs.enterprise_limit_quota = usdAmountToQuota(
            Number(values.enterprise_limit_amount || 0),
          );
        }
        // 付款方创建后不可更改，后端只认库里的值。
        delete localInputs.enterprise_limit_amount;
        delete localInputs.payer;
        let res = await API.put(`/api/token/`, {
          ...localInputs,
          id: parseInt(props.editingToken.id),
        });
        if (!isCurrentSession()) return;
        const { success, message } = res.data;
        if (success) {
          if (typeof window !== 'undefined') {
            localStorage.setItem(
              TOKEN_CHANNEL_LIMIT_TAG_MODE_KEY,
              channelLimitTagMode ? 'true' : 'false',
            );
          }
          showSuccess(t('令牌更新成功！'));
          props.refresh();
          props.handleClose();
        } else {
          showError(t(message));
        }
      } else {
        const count = parseInt(values.tokenCount, 10) || 1;
        let successCount = 0;
        for (let i = 0; i < count; i++) {
          if (!isCurrentSession()) return;
          let { tokenCount: _tc, ...localInputs } = values;
          const baseName =
            values.name.trim() === '' ? 'default' : values.name.trim();
          if (i !== 0 || values.name.trim() === '') {
            localInputs.name = `${baseName}-${generateRandomSuffix()}`;
          } else {
            localInputs.name = baseName;
          }
          const remainResult = normalizeRemainQuotaFields(localInputs);
          if (!remainResult.ok) {
            showError(remainResult.message);
            setLoading(false);
            break;
          }
          localInputs.model_limits = sanitizeModelLimits(
            localInputs.model_limits,
          );
          localInputs.channel_limits = isAdminUser
            ? sanitizeChannelLimits(localInputs.channel_limits)
            : [];

          if (localInputs.expired_time !== -1) {
            let time = Date.parse(localInputs.expired_time);
            if (isNaN(time)) {
              showError(t('过期时间格式错误！'));
              setLoading(false);
              break;
            }
            localInputs.expired_time = Math.ceil(time / 1000);
          }
          localInputs.model_limits = localInputs.model_limits.join(',');
          localInputs.model_limits_enabled =
            localInputs.model_limits.length > 0;
          localInputs.channel_limits = localInputs.channel_limits.join(',');
          localInputs.channel_limits_enabled =
            localInputs.channel_limits.length > 0;
          localInputs.routing_config = tokenRoutingPayload(values);
          delete localInputs.routing_enabled;
          delete localInputs.group_vendor;
          const packageResult = normalizePackageFields(localInputs);
          if (!packageResult.ok) {
            showError(packageResult.message);
            setLoading(false);
            break;
          }
          const runtimeLimitResult = normalizeRuntimeLimitFields(localInputs);
          if (!runtimeLimitResult.ok) {
            showError(runtimeLimitResult.message);
            setLoading(false);
            break;
          }
          delete localInputs.remain_amount;
          delete localInputs.package_limit_amount;
          if (localInputs.payer === 'enterprise') {
            // 企业令牌不支持周期套餐与渠道限制，额度上限单独提交。
            localInputs.package_enabled = false;
            localInputs.channel_limits = '';
            localInputs.channel_limits_enabled = false;
            localInputs.enterprise_limit_quota = usdAmountToQuota(
              Number(localInputs.enterprise_limit_amount || 0),
            );
          } else {
            localInputs.payer = 'personal';
          }
          delete localInputs.enterprise_limit_amount;
          let res = await API.post(`/api/token/`, localInputs);
          if (!isCurrentSession()) return;
          const { success, message } = res.data;
          if (success) {
            successCount++;
          } else {
            showError(t(message));
            break;
          }
        }
        if (successCount > 0) {
          if (typeof window !== 'undefined') {
            localStorage.setItem(
              TOKEN_CHANNEL_LIMIT_TAG_MODE_KEY,
              channelLimitTagMode ? 'true' : 'false',
            );
          }
          showSuccess(t('令牌创建成功，请在列表页面点击复制获取令牌！'));
          props.refresh();
          props.handleClose();
        }
      }
    } catch {
      if (isCurrentSession()) showError(t('保存失败，请重试'));
    } finally {
      if (isCurrentSession()) {
        submittingRef.current = false;
        setLoading(false);
      }
    }
  };

  return (
    <Dialog
      {...(isEdit
        ? { placement: 'right', className: 'token-edit-dialog' }
        : { className: 'token-create-dialog', centered: true })}
      title={
        <Space>
          {isEdit ? (
            <Tag color='blue' shape='circle'>
              {t('更新')}
            </Tag>
          ) : (
            <Tag color='green' shape='circle'>
              {t('新建')}
            </Tag>
          )}
          <Title heading={4} className='m-0'>
            {isEdit ? t('更新令牌信息') : t('创建新的令牌')}
          </Title>
        </Space>
      }
      bodyStyle={{ padding: '0' }}
      visible={props.visiable}
      width={isMobile ? '100%' : isEdit ? 600 : 1040}
      footer={
        <div className='token-editor__footer'>
          <Space>
            <Button
              theme='light'
              className='!rounded-lg'
              onClick={handleCancel}
            >
              {t('取消')}
            </Button>
            <Button
              theme='solid'
              className='!rounded-lg token-editor__submit'
              onClick={() => formApiRef.current?.submitForm()}
              icon={<IconSave />}
              disabled={
                loading ||
                groupsLoading ||
                healthPending ||
                groupsError ||
                modelsLoading ||
                modelsError ||
                channelsLoading ||
                channelsError ||
                (isEdit ? !tokenReady : !selectedGroup)
              }
              loading={loading}
            >
              {t(isEdit ? '提交' : '创建令牌')}
            </Button>
          </Space>
        </div>
      }
      closeIcon={null}
      onCancel={() => handleCancel()}
    >
      <Spin spinning={loading}>
        <Form
          key={`${userState?.user?.id}:${props.editingToken.id ?? 'new'}`}
          initValues={getInitValues()}
          getFormApi={(api) => {
            formApiRef.current = api;
            applyLoadedTokenValues();
          }}
          onValueChange={(values, changedValues) => {
            setSelectedGroup(values.group || '');
            if (
              !isEdit &&
              Object.prototype.hasOwnProperty.call(changedValues, 'payer')
            ) {
              // 付款方不同，可选分组与模型目录也不同，已选分组作废。
              if (values.payer === 'enterprise') switchTokenMode('standard');
              formApiRef.current?.setValue('group', '');
              formApiRef.current?.setValue('routing_enabled', false);
              formApiRef.current?.setValue('routing_config', '');
              loadGroups(values.payer);
              return;
            }
            if (
              Object.prototype.hasOwnProperty.call(
                changedValues,
                'routing_config',
              ) ||
              Object.prototype.hasOwnProperty.call(
                changedValues,
                'routing_enabled',
              ) ||
              Object.prototype.hasOwnProperty.call(changedValues, 'group') ||
              Object.prototype.hasOwnProperty.call(
                changedValues,
                'auto_group_fallback',
              )
            ) {
              if (
                values.routing_enabled &&
                !readTokenRouting(values.routing_config).groups.length
              ) {
                modelRequestRef.current++;
                channelRequestRef.current++;
                setModels([]);
                setModelGroups({});
                setChannelOptions([]);
                setModelsLoading(false);
                setChannelsLoading(false);
                setModelsError(false);
                setChannelsError(false);
                return;
              }
              if (values.group) {
                const nextVendor = resolveTokenGroupVendor(values.group);
                if (
                  formApiRef.current?.getValue('group_vendor') !== nextVendor
                ) {
                  formApiRef.current?.setValue('group_vendor', nextVendor);
                }
              }
              if (
                !values.routing_enabled ||
                readTokenRouting(values.routing_config).groups.length
              )
                loadModels(
                  values.group || '',
                  !isEdit ||
                    (tokenReady &&
                      (values.group !== loadedTokenValuesRef.current?.group ||
                        values.auto_group_fallback !==
                          loadedTokenValuesRef.current?.auto_group_fallback)),
                );
              if (
                !values.routing_enabled ||
                readTokenRouting(values.routing_config).groups.length
              )
                loadChannels(
                  values.group || '',
                  formApiRef.current?.getValue('model_limits') || [],
                  !isEdit ||
                    (tokenReady &&
                      (values.group !== loadedTokenValuesRef.current?.group ||
                        values.auto_group_fallback !==
                          loadedTokenValuesRef.current?.auto_group_fallback)),
                );
            }
            if (
              Object.prototype.hasOwnProperty.call(
                changedValues,
                'model_limits',
              )
            ) {
              loadChannels(
                formApiRef.current?.getValue('group') || '',
                values.model_limits || [],
                !isEdit || tokenReady,
              );
            }
          }}
          onSubmit={submit}
          onSubmitFail={(errs) => {
            if (!String(formApiRef.current?.getValue('name') || '').trim()) {
              nameFieldRef.current?.scrollIntoView({ block: 'nearest' });
              nameFieldRef.current
                ?.querySelector('input')
                ?.focus({ preventScroll: true });
              return;
            }
            if (quotaSectionRef.current) quotaSectionRef.current.open = true;
            if (advancedSectionRef.current)
              advancedSectionRef.current.open = true;
            const first = Object.values(errs || {})[0];
            if (first) {
              showError(Array.isArray(first) ? first[0] : first);
            }
            formApiRef.current?.scrollToError();
          }}
        >
          {({ values }) => (
            <div className='token-editor p-2'>
              {isSellableToken ? (
                <Card className='!rounded-2xl shadow-sm border-0 mb-4 bg-[var(--semi-color-primary-light-default)]'>
                  <Text className='text-sm'>
                    {t(
                      '当前为可售令牌，仅会保存名称和分组修改，其余额度与限制配置保持只读。',
                    )}
                  </Text>
                </Card>
              ) : null}

              {/* 基础信息 */}
              <Card className='token-editor__basic !rounded-lg border-0'>
                <Row gutter={12}>
                  <Col span={24} className='token-editor__name'>
                    <div ref={nameFieldRef}>
                      <Form.Input
                        field='name'
                        label={t('名称')}
                        placeholder={t('请输入名称')}
                        rules={[
                          {
                            required: true,
                            whitespace: true,
                            message: t('请输入令牌名称'),
                          },
                        ]}
                        showClear
                      />
                    </div>
                  </Col>
                  {isEdit && values.payer === 'enterprise' && (
                    <Col span={24}>
                      <Tag color='blue'>{t('企业')}</Tag>
                    </Col>
                  )}
                  {!isEdit && enterprise.isMember && (
                    <Col span={24}>
                      <Form.RadioGroup
                        field='payer'
                        label={t('付款方')}
                        type='button'
                        extraText={t('创建后不能更改付款方。')}
                      >
                        <Form.Radio value='enterprise'>{t('企业')}</Form.Radio>
                        <Form.Radio value='personal'>{t('个人')}</Form.Radio>
                      </Form.RadioGroup>
                    </Col>
                  )}
                  <Col span={24}>
                    <Form.Input
                      field='group'
                      noLabel
                      fieldStyle={{ display: 'none' }}
                      rules={
                        isEdit
                          ? []
                          : [{ required: true, message: t('请选择令牌分组') }]
                      }
                    />
                    <TokenGroupMultiPicker
                      key={`${userState?.user?.id}:${props.editingToken.id ?? 'new'}:${props.visiable}`}
                      userId={userState?.user?.id}
                      multiple={!isSellableToken}
                      groups={selectableGroups(values).filter(
                        ({ value }) =>
                          value !== 'auto' ||
                          (isEdit &&
                            loadedTokenValuesRef.current?.group === 'auto'),
                      )}
                      value={selectionFromForm(values, readTokenRouting)}
                      onChange={applyGroupSelection}
                      loading={groupsLoading || healthPending}
                      error={groupsError}
                      onRetry={loadGroups}
                      catalog={modelCatalog.data}
                      catalogLoading={modelCatalog.loading}
                      catalogError={modelCatalog.error}
                      onCatalogRetry={() => loadModelCatalog(true)}
                      modelVendors={modelVendors}
                      footer={
                        !isSellableToken &&
                        values.group !== 'auto' && (
                          <div className='token-group-multi__fallback token-editor__auto-choice'>
                            <Form.Checkbox
                              field='auto_group_fallback'
                              noLabel
                              onChange={(event) =>
                                syncRoutingFallback(!!event?.target?.checked)
                              }
                            >
                              {t(
                                '所选分组都不可用时，再按平台顺序尝试其他分组',
                              )}
                            </Form.Checkbox>
                            <Text type='tertiary' size='small'>
                              {t(
                                '按实际使用的分组计费，平台分组可能比你选的更贵。',
                              )}
                            </Text>
                          </div>
                        )
                      }
                      details={(group) => (
                        <>
                          <TokenGroupHealth
                            group={group}
                            stats={groupHealthByName.get(group)}
                            loading={groupHealth.loading}
                            error={groupHealth.error}
                            onRetry={groupHealth.refresh}
                            collectionEnabled={
                              groupHealth.data?.enabled !== false
                            }
                            collectionData={groupHealth.data}
                          />
                          <div className='text-xs mt-2 break-words'>
                            {t('支持模型')}：
                            {modelsLoading ? (
                              t('加载中...')
                            ) : modelsError ? (
                              t('暂不可用')
                            ) : models.length ? (
                              <TokenModelCopyList
                                key={values.group}
                                models={models}
                              />
                            ) : (
                              t('暂无可用模型')
                            )}
                          </div>
                        </>
                      )}
                    />
                    {modelsError && (
                      <div role='alert'>
                        {t('模型加载失败')}{' '}
                        <Button
                          htmlType='button'
                          onClick={() => loadModels(values.group || '')}
                        >
                          {t('重试')}
                        </Button>
                      </div>
                    )}
                    {channelsError && (
                      <div role='alert'>
                        {t('渠道加载失败')}{' '}
                        <Button
                          htmlType='button'
                          onClick={() =>
                            loadChannels(
                              values.group || '',
                              values.model_limits || [],
                            )
                          }
                        >
                          {t('重试')}
                        </Button>
                      </div>
                    )}
                  </Col>
                </Row>
              </Card>

              {!isSellableToken && (
                <>
                  <TokenQuotaExpirySection
                    quotaSectionRef={quotaSectionRef}
                    t={t}
                    tokenMode={tokenMode}
                    values={values}
                    isSellableToken={isSellableToken}
                    switchTokenMode={switchTokenMode}
                    setExpiredTime={setExpiredTime}
                    isEdit={isEdit}
                  />

                  <TokenAccessLimitsSection
                    advancedSectionRef={advancedSectionRef}
                    t={t}
                    values={values}
                    models={models}
                    selectableGroups={selectableGroups}
                    modelGroups={modelGroups}
                    groupsLoading={groupsLoading}
                    healthPending={healthPending}
                    groupsError={groupsError}
                    formApiRef={formApiRef}
                    isAdminUser={isAdminUser}
                    channelLimitTagMode={channelLimitTagMode}
                    updateChannelLimitTagMode={updateChannelLimitTagMode}
                    sanitizeChannelLimits={sanitizeChannelLimits}
                    getStoredChannelLimitValues={getStoredChannelLimitValues}
                    channelOptions={channelOptions}
                    channelTagGroups={channelTagGroups}
                    getChannelTagSelectionCount={getChannelTagSelectionCount}
                    applyChannelLimitValues={applyChannelLimitValues}
                    removeChannelLimitValues={removeChannelLimitValues}
                    toggleChannelTagGroup={toggleChannelTagGroup}
                    getChannelTagSummary={getChannelTagSummary}
                    toggleSingleChannelLimit={toggleSingleChannelLimit}
                  />
                </>
              )}
            </div>
          )}
        </Form>
      </Spin>
    </Dialog>
  );
};

export default EditTokenModal;
