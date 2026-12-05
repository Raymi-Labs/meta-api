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
  modelDiscoveryRequest,
  modelDiscoveryNotice,
} from '../../../../helpers/channelModelDiscovery';
import React, { useEffect, useState, useRef, useMemo } from 'react';

import {
  handleChannelInputChange,
  renderChannelOptionItem,
  updateChannelSettings,
  updateChannelOtherSettings,
  resetChannelEditorState,
} from './editor/channelEditorHandlers.js';

import { loadChannelDetails } from './editor/loadChannelDetails.js';
import { submitChannelForm } from './editor/submitChannelForm.js';
import './editor/channelEditor.css';
import { getChannelEditorDisclosureState } from './editor/channelEditorHelpers.js';
import ChannelBasicSection from './editor/ChannelBasicSection';
import ChannelApiSection from './editor/ChannelApiSection';
import ChannelModelSection from './editor/ChannelModelSection';
import ChannelAdvancedSection from './editor/ChannelAdvancedSection';
import ChannelGroupSection from './editor/ChannelGroupSection';
import ChannelQuotaSection from './editor/ChannelQuotaSection';
import ChannelExtraSection from './editor/ChannelExtraSection';
import { useTranslation } from 'react-i18next';
import { CHANNEL_DISPLAY_VENDORS } from '../../../../helpers/channelCategory';
import {
  API,
  showError,
  showInfo,
  showSuccess,
  verifyJSON,
} from '../../../../helpers';
import {
  currencyAmountToQuota,
  renderCurrencyQuota,
  quotaToCurrencyAmount,
} from '../../../../helpers/quota';
import { useIsMobile } from '../../../../hooks/common/useIsMobile';
import {
  CHANNEL_OPTIONS,
  MODEL_FETCHABLE_CHANNEL_TYPES,
  MODEL_DISCOVERY_CHANNEL_TYPES,
} from '../../../../constants';
import {
  SideSheet,
  Space,
  Spin,
  Button,
  Select,
  Typography,
  Checkbox,
  Banner,
  Modal,
  ImagePreview,
  Card,
  Tag,
  Form,
  Row,
  Col,
  Highlight,
  Input,
  Tooltip,
  Progress,
} from '@douyinfe/semi-ui';
import {
  getChannelModels,
  copy,
  getChannelIcon,
  getModelCategories,
  renderGroupOption,
  selectFilter,
} from '../../../../helpers';
import ReasoningAdaptationEditor from './ReasoningAdaptationEditor';
import VMCapacityFields from './VMCapacityFields';
import { normalizeVMCapacitySettings } from '../../../../helpers/channelCapacity';
import {
  readReasoningAdaptation,
  buildReasoningAdaptation,
} from '../../../../helpers/channelReasoningAdaptation';

import ModelSelectModal from './ModelSelectModal';
import SingleModelSelectModal from './SingleModelSelectModal';
import OllamaModelModal from './OllamaModelModal';
import CodexOAuthModal from './CodexOAuthModal';
import ParamOverrideEditorModal from './ParamOverrideEditorModal';
import JSONEditor from '../../../common/ui/JSONEditor';
import SecureVerificationModal from '../../../common/modals/SecureVerificationModal';
import StatusCodeRiskGuardModal from './StatusCodeRiskGuardModal';
import ChannelKeyDisplay from '../../../common/ui/ChannelKeyDisplay';
import { useSecureVerification } from '../../../../hooks/common/useSecureVerification';
import { parseChannelConnectionString } from '../../../../helpers/token';
import { createApiCalls } from '../../../../services/secureVerification';
import {
  buildTokenGroupVendorOptions,
  filterTokenGroupsByVendor,
  resolveTokenGroupVendor,
  sortTokenGroupOptions,
} from '../../tokens/tokenGroupUtils';
import {
  collectInvalidStatusCodeEntries,
  collectNewDisallowedStatusCodeRedirects,
} from './statusCodeRiskGuard';
import {
  areChannelGroupsEqual,
  mergeChannelFormValues,
  mergeChannelJsonObject,
  normalizeChannelGroups,
  parseChannelJsonObject,
} from './channelFormUtils';
import {
  IconSave,
  IconClose,
  IconServer,
  IconSetting,
  IconCode,
  IconGlobe,
  IconBolt,
  IconSearch,
  IconChevronUp,
  IconChevronDown,
  IconCalendar,
  IconInfoCircle,
} from '@douyinfe/semi-icons';

const { Text, Title } = Typography;

const EditChannelModal = (props) => {
  const { t } = useTranslation();
  const channelId = props.editingChannel.id;
  const isEdit = channelId !== undefined;
  const [loading, setLoading] = useState(isEdit);
  const isMobile = useIsMobile();
  const handleCancel = () => {
    props.handleClose();
  };
  const originInputs = {
    name: '',
    type: 1,
    channel_vendor: 'auto',
    reasoning_adaptation_mode: 'auto',
    reasoning_adaptation_rules: '[]',
    key: '',
    openai_organization: '',
    max_input_tokens: 0,
    base_url: '',
    other: '',
    model_mapping: '',
    status_code_mapping: '',
    models: [],
    auto_ban: 1,
    test_model: '',
    groups: [],
    priority: 0,
    weight: 0,
    tag: '',
    multi_key_mode: 'random',
    // 渠道额外设置的默认值
    force_format: false,
    cpa_user_identity_enabled: false,
    cpa_instance_id: '',
    thinking_to_content: false,
    proxy: '',
    nonstream_response_header_timeout_sec: 0,
    stream_response_header_timeout_sec: 0,
    pass_through_body_enabled: false,
    chat_completions_to_responses_mode: 'inherit',
    claude_incremental_cache_enabled: true,
    system_prompt: '',
    system_prompt_override: false,
    max_concurrency: 0,
    upstream_capacity: normalizeVMCapacitySettings(),
    rpm_limit: 0,
    settings: '',
    // 客户端限制设置
    client_restriction_mode: '',
    client_restriction_clients: [],
    // 仅 Vertex: 密钥格式（存入 settings.vertex_key_type）
    vertex_key_type: 'json',
    vertex_project_id: '',
    // 仅 AWS: 密钥格式和区域（存入 settings.aws_key_type 和 settings.aws_region）
    aws_key_type: 'ak_sk',
    // 企业账户设置
    is_enterprise_account: false,
    // 字段透传控制默认值
    allow_service_tier: false,
    paid_service_tiers_json: '',
    disable_store: false, // false = 允许透传（默认开启）
    allow_safety_identifier: false,
    allow_include_obfuscation: false,
    allow_inference_geo: false,
    chat_stream_options_mode: 'inherit',
    responses_api_mode: 'inherit',
    responses_stream_options_mode: 'inherit',
    claude_beta_query: false,
    upstream_model_update_check_enabled: false,
    upstream_model_update_auto_sync_enabled: false,
    upstream_model_update_last_check_time: 0,
    upstream_model_update_last_detected_models: [],
    upstream_model_update_ignored_models: '',
    // 周期配额限制
    quota_policy_enabled: false,
    quota_policy_period: 'day',
    quota_policy_quota_limit: 0,
    quota_policy_count_limit: 0,
  };
  const [batch, setBatch] = useState(false);
  const [multiToSingle, setMultiToSingle] = useState(false);
  const [multiKeyMode, setMultiKeyMode] = useState('random');
  const [autoBan, setAutoBan] = useState(true);
  const [inputs, setInputs] = useState(originInputs);
  const [originModelOptions, setOriginModelOptions] = useState([]);
  const [modelOptions, setModelOptions] = useState([]);
  const [groupOptions, setGroupOptions] = useState([]);
  const [groupVendor, setGroupVendor] = useState('');
  const [basicModels, setBasicModels] = useState([]);
  const [fullModels, setFullModels] = useState([]);
  const [modelGroups, setModelGroups] = useState([]);
  const [customModel, setCustomModel] = useState('');
  const [modelSearchValue, setModelSearchValue] = useState('');
  const [modalImageUrl, setModalImageUrl] = useState('');
  const [isModalOpenurl, setIsModalOpenurl] = useState(false);
  const [modelModalVisible, setModelModalVisible] = useState(false);
  const [fetchedModels, setFetchedModels] = useState([]);
  const [fetchedModelSource, setFetchedModelSource] = useState('');
  const [modelFetchLoading, setModelFetchLoading] = useState(false);
  const modelFetchSequence = useRef(0);
  const discoveryConfig = JSON.stringify(
    modelDiscoveryRequest(inputs, channelId),
  );
  const discoveryConfigRef = useRef(discoveryConfig);
  discoveryConfigRef.current = discoveryConfig;
  useEffect(() => {
    modelFetchSequence.current += 1;
    setFetchedModels([]);
    setFetchedModelSource('');
    setModelFetchLoading(false);
    setModelModalVisible(false);
    setModelMappingValueModalVisible(false);
  }, [discoveryConfig, props.visible]);
  useEffect(
    () => () => {
      modelFetchSequence.current += 1;
    },
    [],
  );
  const [modelMappingValueModalVisible, setModelMappingValueModalVisible] =
    useState(false);
  const [modelMappingValueModalModels, setModelMappingValueModalModels] =
    useState([]);
  const [modelMappingValueKey, setModelMappingValueKey] = useState('');
  const [modelMappingValueSelected, setModelMappingValueSelected] =
    useState('');
  const [ollamaModalVisible, setOllamaModalVisible] = useState(false);
  const formApiRef = useRef(null);
  const [vertexKeys, setVertexKeys] = useState([]);
  const [vertexFileList, setVertexFileList] = useState([]);
  const vertexErroredNames = useRef(new Set()); // 避免重复报错
  const [isMultiKeyChannel, setIsMultiKeyChannel] = useState(false);
  const [channelSearchValue, setChannelSearchValue] = useState('');
  const [useManualInput, setUseManualInput] = useState(false); // 是否使用手动输入模式
  const [keyMode, setKeyMode] = useState('append'); // 密钥模式：replace（覆盖）或 append（追加）

  const orderedGroupOptions = useMemo(() => {
    return sortTokenGroupOptions(groupOptions);
  }, [groupOptions]);

  const groupVendorOptions = useMemo(
    () => buildTokenGroupVendorOptions(orderedGroupOptions, t('多厂商通用')),
    [orderedGroupOptions, t],
  );

  const selectedGroupValues = useMemo(() => {
    if (Array.isArray(inputs.groups)) return inputs.groups;
    if (typeof inputs.groups === 'string') {
      return inputs.groups
        .split(',')
        .map((group) => group.trim())
        .filter(Boolean);
    }
    return [];
  }, [inputs.groups]);

  const visibleGroupOptions = useMemo(
    () => filterTokenGroupsByVendor(orderedGroupOptions, groupVendor),
    [orderedGroupOptions, groupVendor],
  );

  const visibleSelectedGroupValues = useMemo(
    () =>
      selectedGroupValues.filter(
        (group) => resolveTokenGroupVendor(group) === groupVendor,
      ),
    [selectedGroupValues, groupVendor],
  );
  const [isEnterpriseAccount, setIsEnterpriseAccount] = useState(false); // 是否为企业账户
  const [doubaoApiEditUnlocked, setDoubaoApiEditUnlocked] = useState(false); // 豆包渠道自定义 API 地址隐藏入口
  const redirectModelList = useMemo(() => {
    const mapping = inputs.model_mapping;
    if (typeof mapping !== 'string') return [];
    const trimmed = mapping.trim();
    if (!trimmed) return [];
    try {
      const parsed = JSON.parse(trimmed);
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        return [];
      }
      const values = Object.values(parsed)
        .map((value) => (typeof value === 'string' ? value.trim() : undefined))
        .filter((value) => value);
      return Array.from(new Set(values));
    } catch (error) {
      return [];
    }
  }, [inputs.model_mapping]);
  const redirectModelKeyList = useMemo(() => {
    const mapping = inputs.model_mapping;
    if (typeof mapping !== 'string') return [];
    const trimmed = mapping.trim();
    if (!trimmed) return [];
    try {
      const parsed = JSON.parse(trimmed);
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        return [];
      }
      return Array.from(
        new Set(
          Object.keys(parsed)
            .map((value) => (typeof value === 'string' ? value.trim() : ''))
            .filter(Boolean),
        ),
      );
    } catch (error) {
      return [];
    }
  }, [inputs.model_mapping]);
  const modelSearchMatchedCount = useMemo(() => {
    const keyword = modelSearchValue.trim();
    if (!keyword) {
      return modelOptions.length;
    }
    return modelOptions.reduce(
      (count, option) => count + (selectFilter(keyword, option) ? 1 : 0),
      0,
    );
  }, [modelOptions, modelSearchValue]);
  const modelSearchHintText = useMemo(() => {
    const keyword = modelSearchValue.trim();
    if (!keyword || modelSearchMatchedCount !== 0) {
      return '';
    }
    return t('未匹配到模型，按回车键可将「{{name}}」作为自定义模型名添加', {
      name: keyword,
    });
  }, [modelSearchMatchedCount, modelSearchValue, t]);
  const [isIonetChannel, setIsIonetChannel] = useState(false);
  const [ionetMetadata, setIonetMetadata] = useState(null);
  const [codexOAuthModalVisible, setCodexOAuthModalVisible] = useState(false);
  const [codexCredentialRefreshing, setCodexCredentialRefreshing] =
    useState(false);
  const [paramOverrideEditorVisible, setParamOverrideEditorVisible] =
    useState(false);
  const [clipboardConfig, setClipboardConfig] = useState(null);
  const [mappingOpen, setMappingOpen] = useState(false);
  const [advancedSettingsOpen, setAdvancedSettingsOpen] = useState(false);
  const [quotaSettingsOpen, setQuotaSettingsOpen] = useState(false);
  const [channelExtraSettingsOpen, setChannelExtraSettingsOpen] =
    useState(false);
  const disclosureSummary = getChannelEditorDisclosureState({
    ...inputs,
    ...(formApiRef.current?.getValues?.() || {}),
  });

  // 周期配额相关状态
  const [quotaUsage, setQuotaUsage] = useState(null);
  const [inheritedTagPolicy, setInheritedTagPolicy] = useState(null);
  const [quotaUsageRefreshTick, setQuotaUsageRefreshTick] = useState(0);

  // 密钥显示状态
  const [keyDisplayState, setKeyDisplayState] = useState({
    showModal: false,
    keyData: '',
  });

  // 专门的2FA验证状态（用于TwoFactorAuthModal）
  const [show2FAVerifyModal, setShow2FAVerifyModal] = useState(false);
  const [verifyCode, setVerifyCode] = useState('');

  useEffect(() => {
    if (!isEdit) {
      setIsIonetChannel(false);
      setIonetMetadata(null);
    }
  }, [isEdit]);

  const handleOpenIonetDeployment = () => {
    if (!ionetMetadata?.deployment_id) {
      return;
    }
    const targetUrl = `/console/deployment?deployment_id=${ionetMetadata.deployment_id}`;
    window.open(targetUrl, '_blank', 'noopener');
  };
  const [verifyLoading, setVerifyLoading] = useState(false);
  const statusCodeRiskConfirmResolverRef = useRef(null);
  const [statusCodeRiskConfirmVisible, setStatusCodeRiskConfirmVisible] =
    useState(false);
  const [statusCodeRiskDetailItems, setStatusCodeRiskDetailItems] = useState(
    [],
  );

  // 表单块导航相关状态
  const formSectionRefs = useRef({
    basicInfo: null,
    apiConfig: null,
    modelConfig: null,
    advancedSettings: null,
    quotaSettings: null,
    channelExtraSettings: null,
  });
  const [currentSectionIndex, setCurrentSectionIndex] = useState(0);
  const formSections = [
    'basicInfo',
    'apiConfig',
    'modelConfig',
    'advancedSettings',
    'quotaSettings',
    'channelExtraSettings',
  ];
  const formContainerRef = useRef(null);
  const doubaoApiClickCountRef = useRef(0);
  const initialModelsRef = useRef([]);
  const initialGroupsRef = useRef([]);
  const initialModelMappingRef = useRef('');
  const initialStatusCodeMappingRef = useRef('');

  const toggleAdvancedSettings = (open) => {
    setAdvancedSettingsOpen(open);
  };

  // 2FA状态更新辅助函数
  const updateTwoFAState = (updates) => {
    setTwoFAState((prev) => ({ ...prev, ...updates }));
  };
  // 使用通用安全验证 Hook
  const {
    isModalVisible,
    verificationMethods,
    verificationState,
    withVerification,
    executeVerification,
    cancelVerification,
    setVerificationCode,
    switchVerificationMethod,
  } = useSecureVerification({
    onSuccess: (result) => {
      // 验证成功后显示密钥
      console.log('Verification success, result:', result);
      if (result && result.success && result.data?.key) {
        showSuccess(t('密钥获取成功'));
        setKeyDisplayState({
          showModal: true,
          keyData: result.data.key,
        });
      } else if (result && result.key) {
        // 直接返回了 key（没有包装在 data 中）
        showSuccess(t('密钥获取成功'));
        setKeyDisplayState({
          showModal: true,
          keyData: result.key,
        });
      }
    },
  });

  // 重置密钥显示状态
  const resetKeyDisplayState = () => {
    setKeyDisplayState({
      showModal: false,
      keyData: '',
    });
  };

  // 重置2FA验证状态
  const reset2FAVerifyState = () => {
    setShow2FAVerifyModal(false);
    setVerifyCode('');
    setVerifyLoading(false);
  };

  // 表单导航功能
  const scrollToSection = (sectionKey) => {
    const sectionElement = formSectionRefs.current[sectionKey];
    if (sectionElement) {
      sectionElement.scrollIntoView({
        behavior: 'smooth',
        block: 'start',
        inline: 'nearest',
      });
    }
  };

  const navigateToSection = (direction) => {
    const availableSections = formSections.filter((section) => {
      if (section === 'apiConfig') {
        return showApiConfigCard;
      }
      return true;
    });

    let newIndex;
    if (direction === 'up') {
      newIndex =
        currentSectionIndex > 0
          ? currentSectionIndex - 1
          : availableSections.length - 1;
    } else {
      newIndex =
        currentSectionIndex < availableSections.length - 1
          ? currentSectionIndex + 1
          : 0;
    }

    setCurrentSectionIndex(newIndex);
    scrollToSection(availableSections[newIndex]);
  };

  const handleApiConfigSecretClick = () => {
    if (inputs.type !== 45) return;
    const next = doubaoApiClickCountRef.current + 1;
    doubaoApiClickCountRef.current = next;
    if (next >= 10) {
      setDoubaoApiEditUnlocked((unlocked) => {
        if (!unlocked) {
          showInfo(t('已解锁豆包自定义 API 地址编辑'));
        }
        return true;
      });
    }
  };

  // 渠道额外设置状态
  const [channelSettings, setChannelSettings] = useState({
    upstream_capacity: normalizeVMCapacitySettings(),
    nonstream_response_header_timeout_sec: 0,
    stream_response_header_timeout_sec: 0,
    force_format: false,
    cpa_user_identity_enabled: false,
    cpa_instance_id: '',
    thinking_to_content: false,
    proxy: '',
    pass_through_body_enabled: false,
    chat_completions_to_responses_mode: 'inherit',
    system_prompt: '',
    client_restriction_mode: '',
    client_restriction_clients: [],
    crs_site_id: 0,
    crs_platform: 'openai-responses',
    crs_auto_manage: false,
  });
  const [crsSites, setCrsSites] = useState([]);

  useEffect(() => {
    if (!props.visible) return;
    let cancelled = false;
    API.get('/api/crs/sites')
      .then((res) => {
        if (!cancelled && res.data?.success) {
          setCrsSites(res.data.data || []);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [props.visible]);
  const showApiConfigCard = true; // 控制是否显示 API 配置卡片
  const getInitValues = () => ({ ...originInputs });

  // 处理渠道额外设置的更新
  const handleChannelSettingsChange = (key, value) =>
    updateChannelSettings(key, value, {
      formApiRef,
      setChannelSettings,
      setInputs,
    });

  const handleChannelOtherSettingsChange = (key, value) =>
    updateChannelOtherSettings(key, value, {
      formApiRef,
      setChannelSettings,
      setInputs,
    });

  const applyClipboardConfig = (config) => {
    if (!config) return;
    setInputs((prev) => ({
      ...prev,
      key: config.key,
      base_url: config.url,
    }));
    if (formApiRef.current) {
      formApiRef.current.setValue('key', config.key);
      formApiRef.current.setValue('base_url', config.url);
    }
    setClipboardConfig(null);
    showSuccess(t('连接信息已填入'));
  };

  const pasteFromClipboard = async () => {
    if (!navigator?.clipboard?.readText) {
      showError(t('无法读取剪贴板'));
      return;
    }
    try {
      const text = await navigator.clipboard.readText();
      const parsed = parseChannelConnectionString(text);
      if (parsed) {
        applyClipboardConfig(parsed);
      } else {
        showInfo(t('剪贴板中未检测到连接信息'));
      }
    } catch {
      showError(t('无法读取剪贴板'));
    }
  };

  const isIonetLocked = isIonetChannel && isEdit;

  const formatUnixTime = (timestamp) => {
    const value = Number(timestamp || 0);
    if (!value) {
      return t('暂无');
    }
    return new Date(value * 1000).toLocaleString();
  };

  const handleInputChange = (name, value) =>
    handleChannelInputChange(name, value, {
      formApiRef,
      getChannelModels,
      inputs,
      isEdit,
      isIonetChannel,
      setBasicModels,
      setBatch,
      setInputs,
      setMultiKeyMode,
      setMultiToSingle,
      setUseManualInput,
      setVertexFileList,
      setVertexKeys,
    });

  const formatJsonField = (fieldName) => {
    const rawValue = (inputs?.[fieldName] ?? '').trim();
    if (!rawValue) return;

    try {
      const parsed = JSON.parse(rawValue);
      handleInputChange(fieldName, JSON.stringify(parsed, null, 2));
    } catch (error) {
      showError(`${t('JSON格式错误')}: ${error.message}`);
    }
  };

  const clearModelMapping = () => {
    handleInputChange('model_mapping', '');
    if (formApiRef.current) {
      formApiRef.current.setValue('model_mapping', '');
    }
  };

  const loadChannel = () =>
    loadChannelDetails({
      API,
      channelId,
      formApiRef,
      getChannelModels,
      initialGroupsRef,
      initialModelMappingRef,
      initialModelsRef,
      initialStatusCodeMappingRef,
      normalizeChannelGroups,
      normalizeVMCapacitySettings,
      quotaToCurrencyAmount,
      readReasoningAdaptation,
      setAutoBan,
      setBasicModels,
      setBatch,
      setChannelSettings,
      setGroupVendor,
      setInputs,
      setMappingOpen,
      setAdvancedSettingsOpen,
      setQuotaSettingsOpen,
      setChannelExtraSettingsOpen,
      setIonetMetadata,
      setIsEnterpriseAccount,
      setIsIonetChannel,
      setIsMultiKeyChannel,
      setLoading,
      setMultiKeyMode,
      setMultiToSingle,
      showError,
    });

  const fetchUpstreamModelList = async (name, options = {}) => {
    const sequence = ++modelFetchSequence.current;
    const config = discoveryConfig;
    setModelFetchLoading(true);
    try {
      const res = await API.post(
        '/api/channel/fetch_models',
        JSON.parse(config),
        {
          skipErrorHandler: true,
        },
      );
      if (
        sequence !== modelFetchSequence.current ||
        config !== discoveryConfigRef.current
      )
        return null;
      if (!res?.data?.success) {
        showError(t(res?.data?.message || '获取模型列表失败'));
        return null;
      }
      const models = Array.from(
        new Set(
          (res.data.data || [])
            .map((item) =>
              typeof item === 'string'
                ? item.trim()
                : (item?.id || item?.model_name || '').trim(),
            )
            .filter(Boolean),
        ),
      );
      setFetchedModels(models);
      setFetchedModelSource(res.data.source || 'upstream');
      if (!options.silent) setModelModalVisible(true);
      return models;
    } catch (error) {
      if (sequence === modelFetchSequence.current)
        showError(t(error?.response?.data?.message || '获取模型列表失败'));
      return null;
    } finally {
      if (sequence === modelFetchSequence.current) setModelFetchLoading(false);
    }
  };

  const openModelMappingValueModal = async ({ pairKey, value }) => {
    const mappingKey = String(pairKey ?? '').trim();
    if (!mappingKey) return;

    if (!MODEL_DISCOVERY_CHANNEL_TYPES.has(inputs.type)) {
      return;
    }

    let modelsToUse = fetchedModels;
    if (!Array.isArray(modelsToUse) || modelsToUse.length === 0) {
      const fetched = await fetchUpstreamModelList('models', { silent: true });
      if (!Array.isArray(fetched)) return;
      modelsToUse = fetched;
    }

    if (!Array.isArray(modelsToUse) || modelsToUse.length === 0) {
      showInfo(t('暂无模型'));
      return;
    }

    const normalizedModelsToUse = Array.from(
      new Set(
        modelsToUse.map((model) => String(model ?? '').trim()).filter(Boolean),
      ),
    );
    const currentValue = String(value ?? '').trim();

    setModelMappingValueModalModels(normalizedModelsToUse);
    setModelMappingValueKey(mappingKey);
    setModelMappingValueSelected(
      normalizedModelsToUse.includes(currentValue) ? currentValue : '',
    );
    setModelMappingValueModalVisible(true);
  };

  const fetchModels = async () => {
    try {
      let res = await API.get(`/api/channel/models`);
      const localModelOptions = res.data.data.map((model) => {
        const id = (model.id || '').trim();
        return {
          key: id,
          label: id,
          value: id,
        };
      });
      setOriginModelOptions(localModelOptions);
      setFullModels(res.data.data.map((model) => model.id));
      setBasicModels(
        res.data.data
          .filter((model) => {
            return model.id.startsWith('gpt-') || model.id.startsWith('text-');
          })
          .map((model) => model.id),
      );
    } catch (error) {
      showError(error.message);
    }
  };

  const fetchGroups = async () => {
    try {
      let res = await API.get(`/api/group/`);
      if (res === undefined) {
        return;
      }
      setGroupOptions(
        res.data.data.map((group) => ({
          label: group,
          value: group,
        })),
      );
    } catch (error) {
      showError(error.message);
    }
  };

  useEffect(() => {
    if (groupVendorOptions.length === 0) {
      setGroupVendor('');
      return;
    }

    if (groupVendorOptions.some((option) => option.value === groupVendor)) {
      return;
    }

    const firstSelectedVendor = selectedGroupValues
      .map((group) => resolveTokenGroupVendor(group))
      .find((vendor) =>
        groupVendorOptions.some((option) => option.value === vendor),
      );
    setGroupVendor(firstSelectedVendor || groupVendorOptions[0].value);
  }, [groupVendor, groupVendorOptions, selectedGroupValues]);

  const fetchModelGroups = async () => {
    try {
      const res = await API.get('/api/prefill_group?type=model');
      if (res?.data?.success) {
        setModelGroups(res.data.data || []);
      }
    } catch (error) {
      // ignore
    }
  };

  // 查看渠道密钥（透明验证）
  const handleShow2FAModal = async () => {
    try {
      // 使用 withVerification 包装，会自动处理需要验证的情况
      const result = await withVerification(
        createApiCalls.viewChannelKey(channelId),
        {
          title: t('查看渠道密钥'),
          description: t('为了保护账户安全，请验证您的身份。'),
          preferredMethod: 'passkey', // 优先使用 Passkey
        },
      );

      // 如果直接返回了结果（已验证），显示密钥
      if (result && result.success && result.data?.key) {
        showSuccess(t('密钥获取成功'));
        setKeyDisplayState({
          showModal: true,
          keyData: result.data.key,
        });
      }
    } catch (error) {
      console.error('Failed to view channel key:', error);
      showError(error.message || t('获取密钥失败'));
    }
  };

  const handleCodexOAuthGenerated = (key) => {
    handleInputChange('key', key);
    formatJsonField('key');
  };

  const handleRefreshCodexCredential = async () => {
    if (!isEdit) return;

    setCodexCredentialRefreshing(true);
    try {
      const res = await API.post(
        `/api/channel/${channelId}/codex/refresh`,
        {},
        { skipErrorHandler: true },
      );
      if (!res?.data?.success) {
        throw new Error(res?.data?.message || 'Failed to refresh credential');
      }
      showSuccess(t('凭证已刷新'));
    } catch (error) {
      showError(error.message || t('刷新失败'));
    } finally {
      setCodexCredentialRefreshing(false);
    }
  };

  useEffect(() => {
    if (inputs.type !== 45) {
      doubaoApiClickCountRef.current = 0;
      setDoubaoApiEditUnlocked(false);
    }
  }, [inputs.type]);

  useEffect(() => {
    const modelMap = new Map();

    originModelOptions.forEach((option) => {
      const v = (option.value || '').trim();
      if (!modelMap.has(v)) {
        modelMap.set(v, option);
      }
    });

    inputs.models.forEach((model) => {
      const v = (model || '').trim();
      if (!modelMap.has(v)) {
        modelMap.set(v, {
          key: v,
          label: v,
          value: v,
        });
      }
    });

    const categories = getModelCategories(t);
    const optionsWithIcon = Array.from(modelMap.values()).map((opt) => {
      const modelName = opt.value;
      let icon = null;
      for (const [key, category] of Object.entries(categories)) {
        if (key !== 'all' && category.filter({ model_name: modelName })) {
          icon = category.icon;
          break;
        }
      }
      return {
        ...opt,
        label: (
          <span className='flex items-center gap-1'>
            {icon}
            {modelName}
          </span>
        ),
      };
    });

    setModelOptions(optionsWithIcon);
  }, [originModelOptions, inputs.models, t]);

  useEffect(() => {
    fetchModels().then();
    fetchGroups().then();
    if (!isEdit) {
      setGroupVendor('');
      setInputs(originInputs);
      if (formApiRef.current) {
        formApiRef.current.setValues(originInputs);
      }
      let localModels = getChannelModels(inputs.type);
      setBasicModels(localModels);
      setInputs((inputs) => ({ ...inputs, models: localModels }));
    }
  }, [props.editingChannel.id]);

  useEffect(() => {
    if (formApiRef.current) {
      formApiRef.current.setValues(inputs);
    }
  }, [inputs]);

  useEffect(() => {
    setModelSearchValue('');
    if (props.visible) {
      if (isEdit) {
        loadChannel();
      } else {
        formApiRef.current?.setValues(getInitValues());
      }
      fetchModelGroups();
      // 重置手动输入模式状态
      setUseManualInput(false);
      // 重置导航状态
      setCurrentSectionIndex(0);
      if (!isEdit) {
        setMappingOpen(false);
        setAdvancedSettingsOpen(false);
        setQuotaSettingsOpen(false);
        setChannelExtraSettingsOpen(false);
        setGroupVendor('');
        try {
          navigator?.clipboard
            ?.readText?.()
            ?.then((text) => {
              const parsed = parseChannelConnectionString(text);
              if (parsed) {
                setClipboardConfig(parsed);
              }
            })
            .catch(() => {});
        } catch {}
      }
    } else {
      // 统一的模态框关闭重置逻辑
      resetModalState();
    }
  }, [props.visible, channelId]);

  useEffect(() => {
    if (!isEdit) {
      initialModelsRef.current = [];
      initialGroupsRef.current = [];
      initialModelMappingRef.current = '';
      initialStatusCodeMappingRef.current = '';
    }
  }, [isEdit, props.visible]);

  // 获取当前渠道的周期配额用量
  useEffect(() => {
    if (!props.visible || !isEdit || !channelId) {
      setQuotaUsage(null);
      return;
    }
    let cancelled = false;
    (async () => {
      try {
        const res = await API.get(`/api/channel/${channelId}/quota_usage`);
        if (!cancelled && res?.data?.success) {
          const payload = res.data.data || {};
          if (!payload.found) {
            setQuotaUsage(null);
            return;
          }
          const usage = payload.usage || {};
          const policy = payload.policy || {};
          setQuotaUsage({
            scope: usage.scope || 'channel',
            period: usage.period || policy.period || '',
            period_start: usage.period_start || 0,
            period_end: usage.period_end || 0,
            used_quota: Number(usage.used_quota) || 0,
            used_count: Number(usage.used_count) || 0,
            quota_limit: Number(policy.quota_limit) || 0,
            count_limit: Number(policy.count_limit) || 0,
          });
        }
      } catch (e) {}
    })();
    return () => {
      cancelled = true;
    };
  }, [props.visible, isEdit, channelId, quotaUsageRefreshTick]);

  // 自身未启用时，拉取标签策略用于"将继承"提示
  useEffect(() => {
    if (!props.visible || inputs.quota_policy_enabled) {
      setInheritedTagPolicy(null);
      return;
    }
    const tagName = (inputs.tag || '').trim();
    if (!tagName) {
      setInheritedTagPolicy(null);
      return;
    }
    let cancelled = false;
    (async () => {
      try {
        const res = await API.get(
          `/api/channel/tag/quota_policy?tag=${encodeURIComponent(tagName)}`,
        );
        if (!cancelled && res?.data?.success) {
          const payload = res.data.data || {};
          setInheritedTagPolicy(payload.found ? payload.quota_policy : null);
        }
      } catch (e) {
        // ignore
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [props.visible, inputs.tag, inputs.quota_policy_enabled]);

  useEffect(() => {
    return () => {
      if (statusCodeRiskConfirmResolverRef.current) {
        statusCodeRiskConfirmResolverRef.current(false);
        statusCodeRiskConfirmResolverRef.current = null;
      }
    };
  }, []);

  // 统一的模态框重置函数
  const resetModalState = () =>
    resetChannelEditorState({
      getInitValues,
      normalizeVMCapacitySettings,
      formApiRef,
      resolveStatusCodeRiskConfirm,
      setChannelSettings,
      setKeyMode,
      setIsEnterpriseAccount,
      setDoubaoApiEditUnlocked,
      doubaoApiClickCountRef,
      setModelSearchValue,
      setInputs,
      resetKeyDisplayState,
      setClipboardConfig,
      setMappingOpen,
      setAdvancedSettingsOpen,
      setQuotaSettingsOpen,
      setChannelExtraSettingsOpen,
      setGroupVendor,
    });

  const handleVertexUploadChange = ({ fileList }) => {
    vertexErroredNames.current.clear();
    (async () => {
      let validFiles = [];
      let keys = [];
      const errorNames = [];
      for (const item of fileList) {
        const fileObj = item.fileInstance;
        if (!fileObj) continue;
        try {
          const txt = await fileObj.text();
          keys.push(JSON.parse(txt));
          validFiles.push(item);
        } catch (err) {
          if (!vertexErroredNames.current.has(item.name)) {
            errorNames.push(item.name);
            vertexErroredNames.current.add(item.name);
          }
        }
      }

      // 非批量模式下只保留一个文件（最新选择的），避免重复叠加
      if (!batch && validFiles.length > 1) {
        validFiles = [validFiles[validFiles.length - 1]];
        keys = [keys[keys.length - 1]];
      }

      setVertexKeys(keys);
      setVertexFileList(validFiles);
      if (formApiRef.current) {
        formApiRef.current.setValue('vertex_files', validFiles);
      }
      setInputs((prev) => ({ ...prev, vertex_files: validFiles }));

      if (errorNames.length > 0) {
        showError(
          t('以下文件解析失败，已忽略：{{list}}', {
            list: errorNames.join(', '),
          }),
        );
      }
    })();
  };

  const confirmMissingModelMappings = (missingModels) =>
    new Promise((resolve) => {
      const modal = Modal.confirm({
        title: t('模型未加入列表，可能无法调用'),
        content: (
          <div className='text-sm leading-6'>
            <div>
              {t(
                '模型重定向里的下列模型尚未添加到“模型”列表，调用时会因为缺少可用模型而失败：',
              )}
            </div>
            <div className='font-mono text-xs break-all text-red-600 mt-1'>
              {missingModels.join(', ')}
            </div>
            <div className='mt-2'>
              {t(
                '你可以在“自定义模型名称”处手动添加它们，然后点击填入后再提交，或者直接使用下方操作自动处理。',
              )}
            </div>
          </div>
        ),
        centered: true,
        footer: (
          <Space align='center' className='w-full justify-end'>
            <Button
              type='tertiary'
              onClick={() => {
                modal.destroy();
                resolve('cancel');
              }}
            >
              {t('返回修改')}
            </Button>
            <Button
              type='primary'
              theme='light'
              onClick={() => {
                modal.destroy();
                resolve('submit');
              }}
            >
              {t('直接提交')}
            </Button>
            <Button
              type='primary'
              theme='solid'
              onClick={() => {
                modal.destroy();
                resolve('add');
              }}
            >
              {t('添加后提交')}
            </Button>
          </Space>
        ),
      });
    });

  const resolveStatusCodeRiskConfirm = (confirmed) => {
    setStatusCodeRiskConfirmVisible(false);
    setStatusCodeRiskDetailItems([]);
    if (statusCodeRiskConfirmResolverRef.current) {
      statusCodeRiskConfirmResolverRef.current(confirmed);
      statusCodeRiskConfirmResolverRef.current = null;
    }
  };

  const confirmStatusCodeRisk = (detailItems) =>
    new Promise((resolve) => {
      statusCodeRiskConfirmResolverRef.current = resolve;
      setStatusCodeRiskDetailItems(detailItems);
      setStatusCodeRiskConfirmVisible(true);
    });

  const hasModelConfigChanged = (normalizedModels, modelMappingStr) => {
    if (!isEdit) return true;
    const initialModels = initialModelsRef.current;
    if (normalizedModels.length !== initialModels.length) {
      return true;
    }
    for (let i = 0; i < normalizedModels.length; i++) {
      if (normalizedModels[i] !== initialModels[i]) {
        return true;
      }
    }
    const normalizedMapping = (modelMappingStr || '').trim();
    const initialMapping = (initialModelMappingRef.current || '').trim();
    return normalizedMapping !== initialMapping;
  };

  const submit = () =>
    submitChannelForm({
      API,
      areChannelGroupsEqual,
      batch,
      buildReasoningAdaptation,
      channelId,
      collectInvalidStatusCodeEntries,
      collectNewDisallowedStatusCodeRedirects,
      confirmMissingModelMappings,
      confirmStatusCodeRisk,
      currencyAmountToQuota,
      formApiRef,
      handleInputChange,
      hasModelConfigChanged,
      initialGroupsRef,
      initialStatusCodeMappingRef,
      inputs,
      isEdit,
      isMultiKeyChannel,
      keyMode,
      loading,
      mergeChannelFormValues,
      multiKeyMode,
      multiToSingle,
      normalizeChannelGroups,
      normalizeVMCapacitySettings,
      originInputs,
      parseChannelJsonObject,
      props,
      setInputs,
      showError,
      showInfo,
      showSuccess,
      t,
      useManualInput,
      verifyJSON,
      vertexFileList,
      vertexKeys,
    });

  // 密钥去重函数
  const deduplicateKeys = () => {
    const currentKey = formApiRef.current?.getValue('key') || inputs.key || '';

    if (!currentKey.trim()) {
      showInfo(t('请先输入密钥'));
      return;
    }

    // 按行分割密钥
    const keyLines = currentKey.split('\n');
    const beforeCount = keyLines.length;

    // 使用哈希表去重，保持原有顺序
    const keySet = new Set();
    const deduplicatedKeys = [];

    keyLines.forEach((line) => {
      const trimmedLine = line.trim();
      if (trimmedLine && !keySet.has(trimmedLine)) {
        keySet.add(trimmedLine);
        deduplicatedKeys.push(trimmedLine);
      }
    });

    const afterCount = deduplicatedKeys.length;
    const deduplicatedKeyText = deduplicatedKeys.join('\n');

    // 更新表单和状态
    if (formApiRef.current) {
      formApiRef.current.setValue('key', deduplicatedKeyText);
    }
    handleInputChange('key', deduplicatedKeyText);

    // 显示去重结果
    const message = t(
      '去重完成：去重前 {{before}} 个密钥，去重后 {{after}} 个密钥',
      {
        before: beforeCount,
        after: afterCount,
      },
    );

    if (beforeCount === afterCount) {
      showInfo(t('未发现重复密钥'));
    } else {
      showSuccess(message);
    }
  };

  const addCustomModels = () => {
    if (customModel.trim() === '') return;
    const modelArray = customModel.split(',').map((model) => model.trim());

    let localModels = [...inputs.models];
    let localModelOptions = [...modelOptions];
    const addedModels = [];

    modelArray.forEach((model) => {
      if (model && !localModels.includes(model)) {
        localModels.push(model);
        localModelOptions.push({
          key: model,
          label: model,
          value: model,
        });
        addedModels.push(model);
      }
    });

    setModelOptions(localModelOptions);
    setCustomModel('');
    handleInputChange('models', localModels);

    if (addedModels.length > 0) {
      showSuccess(
        t('已新增 {{count}} 个模型：{{list}}', {
          count: addedModels.length,
          list: addedModels.join(', '),
        }),
      );
    } else {
      showInfo(t('未发现新增模型'));
    }
  };

  const batchAllowed = (!isEdit || isMultiKeyChannel) && inputs.type !== 57;
  const batchExtra = batchAllowed ? (
    <Space>
      {!isEdit && (
        <Checkbox
          disabled={isEdit}
          checked={batch}
          onChange={(e) => {
            const checked = e.target.checked;

            if (!checked && vertexFileList.length > 1) {
              Modal.confirm({
                title: t('切换为单密钥模式'),
                content: t(
                  '将仅保留第一个密钥文件，其余文件将被移除，是否继续？',
                ),
                onOk: () => {
                  const firstFile = vertexFileList[0];
                  const firstKey = vertexKeys[0] ? [vertexKeys[0]] : [];

                  setVertexFileList([firstFile]);
                  setVertexKeys(firstKey);

                  formApiRef.current?.setValue('vertex_files', [firstFile]);
                  setInputs((prev) => ({ ...prev, vertex_files: [firstFile] }));

                  setBatch(false);
                  setMultiToSingle(false);
                  setMultiKeyMode('random');
                },
                onCancel: () => {
                  setBatch(true);
                },
                centered: true,
              });
              return;
            }

            setBatch(checked);
            if (!checked) {
              setMultiToSingle(false);
              setMultiKeyMode('random');
            } else {
              // 批量模式下禁用手动输入，并清空手动输入的内容
              setUseManualInput(false);
              if (inputs.type === 41) {
                // 清空手动输入的密钥内容
                if (formApiRef.current) {
                  formApiRef.current.setValue('key', '');
                }
                handleInputChange('key', '');
              }
            }
          }}
        >
          {t('批量创建')}
        </Checkbox>
      )}
      {batch && (
        <>
          <Checkbox
            disabled={isEdit}
            checked={multiToSingle}
            onChange={() => {
              setMultiToSingle((prev) => {
                const nextValue = !prev;
                setInputs((prevInputs) => {
                  const newInputs = { ...prevInputs };
                  if (nextValue) {
                    newInputs.multi_key_mode = multiKeyMode;
                  } else {
                    delete newInputs.multi_key_mode;
                  }
                  return newInputs;
                });
                return nextValue;
              });
            }}
          >
            {t('密钥聚合模式')}
          </Checkbox>

          {inputs.type !== 41 && (
            <Button
              size='small'
              type='tertiary'
              theme='outline'
              onClick={deduplicateKeys}
              style={{ textDecoration: 'underline' }}
            >
              {t('密钥去重')}
            </Button>
          )}
        </>
      )}
    </Space>
  ) : null;

  const channelOptionList = useMemo(
    () =>
      CHANNEL_OPTIONS.map((opt) => ({
        ...opt,
        // 保持 label 为纯文本以支持搜索
        label: opt.label,
      })),
    [],
  );

  const renderChannelOption = (renderProps) =>
    renderChannelOptionItem(renderProps, { channelSearchValue });

  return (
    <>
      <SideSheet
        placement={isEdit ? 'right' : 'left'}
        title={
          <Space>
            <Tag color='blue' shape='circle'>
              {isEdit ? t('编辑') : t('新建')}
            </Tag>
            <Title heading={4} className='m-0'>
              {isEdit ? t('更新渠道信息') : t('创建新的渠道')}
            </Title>
          </Space>
        }
        bodyStyle={{ padding: '0' }}
        visible={props.visible}
        width={isMobile ? '100%' : 600}
        footer={
          <div className='channel-editor-footer'>
            <div className='channel-editor-footer-navigation'>
              {!isEdit && (
                <Button
                  size='small'
                  type='tertiary'
                  icon={<IconBolt />}
                  onClick={pasteFromClipboard}
                >
                  {t('从剪贴板粘贴配置')}
                </Button>
              )}
              <div className='channel-editor-footer-arrows'>
                <Button
                  size='small'
                  type='tertiary'
                  icon={<IconChevronUp />}
                  onClick={() => navigateToSection('up')}
                  style={{
                    borderRadius: '50%',
                    width: '32px',
                    height: '32px',
                    padding: 0,
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                  }}
                  title={t('上一个表单块')}
                />
                <Button
                  size='small'
                  type='tertiary'
                  icon={<IconChevronDown />}
                  onClick={() => navigateToSection('down')}
                  style={{
                    borderRadius: '50%',
                    width: '32px',
                    height: '32px',
                    padding: 0,
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                  }}
                  title={t('下一个表单块')}
                />
              </div>
            </div>
            <Space className='channel-editor-footer-actions'>
              <Button
                theme='solid'
                loading={loading}
                disabled={loading}
                onClick={() => formApiRef.current?.submitForm()}
                icon={<IconSave />}
              >
                {t('提交')}
              </Button>
              <Button
                theme='light'
                type='primary'
                onClick={handleCancel}
                icon={<IconClose />}
              >
                {t('取消')}
              </Button>
            </Space>
          </div>
        }
        closeIcon={null}
        onCancel={() => handleCancel()}
      >
        <Form
          key={isEdit ? 'edit' : 'new'}
          initValues={originInputs}
          getFormApi={(api) => (formApiRef.current = api)}
          onSubmit={submit}
        >
          {() => (
            <Spin spinning={loading}>
              <div className='p-2 space-y-3' ref={formContainerRef}>
                {!isEdit && clipboardConfig && (
                  <Banner
                    type='info'
                    description={
                      <div className='flex items-center justify-between gap-2'>
                        <span>{t('检测到剪贴板中的连接信息')}</span>
                        <div className='flex gap-1'>
                          <Button
                            size='small'
                            theme='solid'
                            type='primary'
                            onClick={() =>
                              applyClipboardConfig(clipboardConfig)
                            }
                          >
                            {t('自动填入')}
                          </Button>
                          <Button
                            size='small'
                            type='tertiary'
                            onClick={() => setClipboardConfig(null)}
                          >
                            {t('忽略')}
                          </Button>
                        </div>
                      </div>
                    }
                  />
                )}
                <div ref={(el) => (formSectionRefs.current.basicInfo = el)}>
                  <ChannelBasicSection
                    {...{
                      Text,
                      batch,
                      batchExtra,
                      channelId,
                      channelOptionList,
                      codexCredentialRefreshing,
                      codexOAuthModalVisible,
                      formApiRef,
                      formatJsonField,
                      handleChannelOtherSettingsChange,
                      handleCodexOAuthGenerated,
                      handleInputChange,
                      handleOpenIonetDeployment,
                      handleRefreshCodexCredential,
                      handleShow2FAModal,
                      handleVertexUploadChange,
                      inputs,
                      ionetMetadata,
                      isEdit,
                      isIonetChannel,
                      isIonetLocked,
                      isMultiKeyChannel,
                      keyMode,
                      multiToSingle,
                      renderChannelOption,
                      setBatch,
                      setChannelSearchValue,
                      setCodexOAuthModalVisible,
                      setInputs,
                      setIsEnterpriseAccount,
                      setKeyMode,
                      setMultiKeyMode,
                      setUseManualInput,
                      setVertexFileList,
                      setVertexKeys,
                      t,
                      useManualInput,
                      vertexFileList,
                    }}
                  />
                </div>

                {/* API Configuration Card */}
                {showApiConfigCard && (
                  <div ref={(el) => (formSectionRefs.current.apiConfig = el)}>
                    <ChannelApiSection
                      {...{
                        Text,
                        doubaoApiEditUnlocked,
                        handleApiConfigSecretClick,
                        handleChannelOtherSettingsChange,
                        handleInputChange,
                        inputs,
                        isIonetLocked,
                        t,
                      }}
                    />
                  </div>
                )}

                {/* Model Configuration Card */}
                <div ref={(el) => (formSectionRefs.current.modelConfig = el)}>
                  <ChannelModelSection
                    {...{
                      Text,
                      mappingOpen,
                      setMappingOpen,
                      mappingSummary: disclosureSummary.mappingSummary,
                      addCustomModels,
                      basicModels,
                      channelId,
                      clearModelMapping,
                      customModel,
                      fetchUpstreamModelList,
                      formApiRef,
                      fullModels,
                      handleInputChange,
                      inputs,
                      isEdit,
                      modelFetchLoading,
                      modelGroups,
                      modelOptions,
                      modelSearchHintText,
                      openModelMappingValueModal,
                      setCustomModel,
                      setModelSearchValue,
                      setOllamaModalVisible,
                      t,
                    }}
                  />
                </div>

                {/* Advanced Settings Card */}
                <div
                  ref={(el) => (formSectionRefs.current.advancedSettings = el)}
                >
                  <ChannelGroupSection
                    {...{
                      groupVendor,
                      groupVendorOptions,
                      handleInputChange,
                      renderGroupOption,
                      resolveTokenGroupVendor,
                      selectFilter,
                      selectedGroupValues,
                      setGroupVendor,
                      t,
                      visibleGroupOptions,
                      visibleSelectedGroupValues,
                    }}
                  />
                  <ChannelAdvancedSection
                    {...{
                      Text,
                      advancedSettingsOpen,
                      advancedSummary: disclosureSummary.advancedSummary,
                      autoBan,
                      channelId,
                      formApiRef,
                      formatJsonField,
                      formatUnixTime,
                      handleChannelOtherSettingsChange,
                      handleChannelSettingsChange,
                      handleInputChange,
                      inputs,
                      isEdit,
                      setAutoBan,
                      setInputs,
                      setParamOverrideEditorVisible,
                      t,
                      toggleAdvancedSettings,
                    }}
                  />
                </div>

                {/* Quota Policy Card */}
                <div ref={(el) => (formSectionRefs.current.quotaSettings = el)}>
                  <ChannelQuotaSection
                    {...{
                      Text,
                      quotaSettingsOpen,
                      setQuotaSettingsOpen,
                      quotaSummary: disclosureSummary.quotaSummary,
                      formatUnixTime,
                      handleInputChange,
                      inheritedTagPolicy,
                      inputs,
                      isEdit,
                      quotaUsage,
                      setQuotaUsageRefreshTick,
                      t,
                    }}
                  />
                </div>

                {/* Channel Extra Settings Card */}
                <div
                  ref={(el) =>
                    (formSectionRefs.current.channelExtraSettings = el)
                  }
                >
                  <ChannelExtraSection
                    {...{
                      Text,
                      channelExtraSettingsOpen,
                      setChannelExtraSettingsOpen,
                      extraSummary: disclosureSummary.extraSummary,
                      channelSettings,
                      crsSites,
                      handleChannelOtherSettingsChange,
                      handleChannelSettingsChange,
                      inputs,
                      t,
                    }}
                  />
                </div>
              </div>
            </Spin>
          )}
        </Form>
        <ImagePreview
          src={modalImageUrl}
          visible={isModalOpenurl}
          onVisibleChange={(visible) => setIsModalOpenurl(visible)}
        />
      </SideSheet>
      <StatusCodeRiskGuardModal
        visible={statusCodeRiskConfirmVisible}
        detailItems={statusCodeRiskDetailItems}
        onCancel={() => resolveStatusCodeRiskConfirm(false)}
        onConfirm={() => resolveStatusCodeRiskConfirm(true)}
      />
      {/* 使用通用安全验证模态框 */}
      <SecureVerificationModal
        visible={isModalVisible}
        verificationMethods={verificationMethods}
        verificationState={verificationState}
        onVerify={executeVerification}
        onCancel={cancelVerification}
        onCodeChange={setVerificationCode}
        onMethodSwitch={switchVerificationMethod}
        title={verificationState.title}
        description={verificationState.description}
      />

      {/* 使用ChannelKeyDisplay组件显示密钥 */}
      <Modal
        title={
          <div className='flex items-center'>
            <div className='w-8 h-8 rounded-full bg-green-100 dark:bg-green-900 flex items-center justify-center mr-3'>
              <svg
                className='w-4 h-4 text-green-600 dark:text-green-400'
                fill='currentColor'
                viewBox='0 0 20 20'
              >
                <path
                  fillRule='evenodd'
                  d='M5 9V7a5 5 0 0110 0v2a2 2 0 012 2v5a2 2 0 01-2 2H5a2 2 0 01-2-2v-5a2 2 0 012-2zm8-2v2H7V7a3 3 0 016 0z'
                  clipRule='evenodd'
                />
              </svg>
            </div>
            {t('渠道密钥信息')}
          </div>
        }
        visible={keyDisplayState.showModal}
        onCancel={resetKeyDisplayState}
        footer={
          <Button type='primary' onClick={resetKeyDisplayState}>
            {t('完成')}
          </Button>
        }
        width={700}
        style={{ maxWidth: '90vw' }}
      >
        <ChannelKeyDisplay
          keyData={keyDisplayState.keyData}
          showSuccessIcon={true}
          successText={t('密钥获取成功')}
          showWarning={true}
          warningText={t(
            '请妥善保管密钥信息，不要泄露给他人。如有安全疑虑，请及时更换密钥。',
          )}
        />
      </Modal>

      <ParamOverrideEditorModal
        visible={paramOverrideEditorVisible}
        value={inputs.param_override || ''}
        onCancel={() => setParamOverrideEditorVisible(false)}
        onSave={(nextValue) => {
          handleInputChange('param_override', nextValue);
          setParamOverrideEditorVisible(false);
        }}
      />

      <ModelSelectModal
        visible={modelModalVisible}
        models={fetchedModels}
        notice={modelDiscoveryNotice(fetchedModelSource, t)}
        selected={inputs.models}
        redirectModels={redirectModelList}
        redirectSourceModels={redirectModelKeyList}
        onConfirm={(selectedModels) => {
          handleInputChange('models', selectedModels);
          showSuccess(t('模型列表已更新'));
          setModelModalVisible(false);
        }}
        onCancel={() => setModelModalVisible(false)}
      />

      <SingleModelSelectModal
        visible={modelMappingValueModalVisible}
        notice={modelDiscoveryNotice(fetchedModelSource, t)}
        models={modelMappingValueModalModels}
        selected={modelMappingValueSelected}
        onConfirm={(selectedModel) => {
          const modelName = String(selectedModel ?? '').trim();
          if (!modelName) {
            showError(t('请先选择模型！'));
            return;
          }

          const mappingKey = String(modelMappingValueKey ?? '').trim();
          if (!mappingKey) {
            setModelMappingValueModalVisible(false);
            return;
          }

          let parsed = {};
          const currentMapping = inputs.model_mapping;
          if (typeof currentMapping === 'string' && currentMapping.trim()) {
            try {
              parsed = JSON.parse(currentMapping);
            } catch (error) {
              parsed = {};
            }
          } else if (
            currentMapping &&
            typeof currentMapping === 'object' &&
            !Array.isArray(currentMapping)
          ) {
            parsed = currentMapping;
          }
          if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
            parsed = {};
          }

          parsed[mappingKey] = modelName;
          const nextMapping = JSON.stringify(parsed, null, 2);
          handleInputChange('model_mapping', nextMapping);
          if (formApiRef.current) {
            formApiRef.current.setValue('model_mapping', nextMapping);
          }
          setModelMappingValueModalVisible(false);
        }}
        onCancel={() => setModelMappingValueModalVisible(false)}
      />

      <OllamaModelModal
        visible={ollamaModalVisible}
        onCancel={() => setOllamaModalVisible(false)}
        channelId={channelId}
        channelInfo={inputs}
        onModelsUpdate={(options = {}) => {
          // 当模型更新后，重新获取模型列表以更新表单
          fetchUpstreamModelList('models', { silent: !!options.silent });
        }}
        onApplyModels={({ mode, modelIds } = {}) => {
          if (!Array.isArray(modelIds) || modelIds.length === 0) {
            return;
          }
          const existingModels = Array.isArray(inputs.models)
            ? inputs.models.map(String)
            : [];
          const incoming = modelIds.map(String);
          const nextModels = Array.from(
            new Set([...existingModels, ...incoming]),
          );

          handleInputChange('models', nextModels);
          if (formApiRef.current) {
            formApiRef.current.setValue('models', nextModels);
          }
          showSuccess(t('模型列表已追加更新'));
        }}
      />
    </>
  );
};

export default EditChannelModal;
