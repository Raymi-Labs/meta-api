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

import React, { useState, useEffect, useRef, useMemo } from 'react';

import './editor/channelEditor.css';
import { getTagEditorDisclosureState } from './editor/channelEditorHelpers.js';
import { useChannelEditorSubmit } from './editor/useChannelEditorSubmit';
import TagBasicSection from './editor/TagBasicSection';
import TagQuotaSection from './editor/TagQuotaSection';
import TagModelSection from './editor/TagModelSection';
import TagAdvancedSection from './editor/TagAdvancedSection';
import TagGroupsSection from './editor/TagGroupsSection';
import { useChannelGroupCatalog } from '../../../../hooks/channels/useChannelGroupCatalog';
import {
  API,
  showError,
  showInfo,
  showSuccess,
  showWarning,
  verifyJSON,
  selectFilter,
} from '../../../../helpers';
import {
  currencyAmountToQuota,
  quotaToCurrencyAmount,
} from '../../../../helpers/quota';
import {
  SideSheet,
  Space,
  Button,
  Typography,
  Spin,
  Tag,
  Form,
} from '@douyinfe/semi-ui';
import { IconSave, IconClose } from '@douyinfe/semi-icons';
import { getChannelModels } from '../../../../helpers';
import { useTranslation } from 'react-i18next';
import { useIsMobile } from '../../../../hooks/common/useIsMobile';

const { Text, Title } = Typography;

const MODEL_MAPPING_EXAMPLE = {
  'gpt-3.5-turbo': 'gpt-3.5-turbo-0125',
};

const EditTagModal = (props) => {
  const { t } = useTranslation();
  const { visible, tag, handleClose, refresh } = props;
  const isMobile = useIsMobile();
  const [loading, setLoading] = useState(false);
  const [originModelOptions, setOriginModelOptions] = useState([]);
  const [modelOptions, setModelOptions] = useState([]);
  const groupCatalog = useChannelGroupCatalog({
    shared: props.groupCatalog,
    enabled: visible,
  });
  const [customModel, setCustomModel] = useState('');
  const [modelSearchValue, setModelSearchValue] = useState('');
  const originInputs = {
    tag: '',
    new_tag: null,
    base_url: null,
    auto_ban: null,
    model_mapping: null,
    groups: [],
    models: [],
    param_override: null,
    header_override: null,
    client_restriction_mode: null,
    client_restriction_clients: [],
    quota_policy_enabled: false,
    quota_policy_period: 'day',
    quota_policy_quota_limit: 0,
    quota_policy_count_limit: 0,
  };
  const [inputs, setInputs] = useState(originInputs);
  // The tag endpoint suggests the longest list from a single channel.
  // Sending that suggestion unedited would replace every member's models.
  const initialModels = useRef('');
  const modelsEdited = useRef(false);
  const [quotaPolicyOriginal, setQuotaPolicyOriginal] = useState(null);
  const [canEditQuota, setCanEditQuota] = useState(false);
  const [tagQuotaUsage, setTagQuotaUsage] = useState(null);
  const [modelMappingClearRequested, setModelMappingClearRequested] =
    useState(false);
  const [baseUrlClearRequested, setBaseUrlClearRequested] = useState(false);
  const [tagSectionsOpen, setTagSectionsOpen] = useState({
    quota: false,
    model: false,
    advanced: false,
    groups: false,
  });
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
  const formApiRef = useRef(null);
  const getInitValues = () => ({ ...originInputs });
  const tagDisclosureSummary = getTagEditorDisclosureState(
    { ...inputs, ...(formApiRef.current?.getValues?.() || {}) },
    quotaPolicyOriginal,
    t,
  );

  const handleInputChange = (name, value) => {
    if (name === 'models') modelsEdited.current = true;
    if (name === 'model_mapping') {
      setModelMappingClearRequested(false);
    }
    if (name === 'base_url') {
      setBaseUrlClearRequested(false);
    }
    setInputs((inputs) => ({ ...inputs, [name]: value }));
    if (formApiRef.current) {
      formApiRef.current.setValue(name, value);
    }
    if (name === 'type') {
      let localModels = [];
      switch (value) {
        case 2:
          localModels = [
            'mj_imagine',
            'mj_variation',
            'mj_reroll',
            'mj_blend',
            'mj_upscale',
            'mj_describe',
            'mj_uploads',
          ];
          break;
        case 5:
          localModels = [
            'swap_face',
            'mj_imagine',
            'mj_video',
            'mj_edits',
            'mj_variation',
            'mj_reroll',
            'mj_blend',
            'mj_upscale',
            'mj_describe',
            'mj_zoom',
            'mj_shorten',
            'mj_modal',
            'mj_inpaint',
            'mj_custom_zoom',
            'mj_high_variation',
            'mj_low_variation',
            'mj_pan',
            'mj_uploads',
          ];
          break;
        case 36:
          localModels = ['suno_music', 'suno_lyrics'];
          break;
        case 53:
          localModels = [
            'NousResearch/Hermes-4-405B-FP8',
            'Qwen/Qwen3-235B-A22B-Thinking-2507',
            'Qwen/Qwen3-Coder-480B-A35B-Instruct-FP8',
            'Qwen/Qwen3-235B-A22B-Instruct-2507',
            'zai-org/GLM-4.5-FP8',
            'openai/gpt-oss-120b',
            'deepseek-ai/DeepSeek-R1-0528',
            'deepseek-ai/DeepSeek-R1',
            'deepseek-ai/DeepSeek-V3-0324',
            'deepseek-ai/DeepSeek-V3.1',
          ];
          break;
        default:
          localModels = getChannelModels(value);
          break;
      }
      if (inputs.models.length === 0) {
        setInputs((inputs) => ({ ...inputs, models: localModels }));
      }
    }
  };

  const clearModelMapping = () => {
    setModelMappingClearRequested(true);
    setInputs((inputs) => ({ ...inputs, model_mapping: '' }));
    if (formApiRef.current) {
      formApiRef.current.setValue('model_mapping', '');
    }
  };

  const clearBaseURL = () => {
    setBaseUrlClearRequested(true);
    setInputs((inputs) => ({ ...inputs, base_url: '' }));
    if (formApiRef.current) {
      formApiRef.current.setValue('base_url', '');
    }
  };

  const fetchModels = async () => {
    try {
      let res = await API.get(`/api/channel/models`);
      let localModelOptions = res.data.data.map((model) => ({
        label: model.id,
        value: model.id,
      }));
      setOriginModelOptions(localModelOptions);
    } catch (error) {
      showError(error.message);
    }
  };

  const handleSave = async (values, isCurrent) => {
    const formVals = values || formApiRef.current?.getValues() || {};
    let data = { tag };
    if (modelMappingClearRequested) {
      data.model_mapping = '';
    } else if (formVals.model_mapping) {
      if (!verifyJSON(formVals.model_mapping)) {
        showInfo('模型映射必须是合法的 JSON 格式！');
        return;
      }
      data.model_mapping = formVals.model_mapping;
    }
    if (baseUrlClearRequested) {
      data.base_url = '';
    } else if (
      formVals.base_url !== undefined &&
      formVals.base_url !== null &&
      String(formVals.base_url).trim() !== ''
    ) {
      data.base_url = String(formVals.base_url).trim().replace(/\/+$/, '');
    }
    if (inputs.groups?.length) {
      data.groups = inputs.groups.join(',');
    }
    const models = inputs.models?.join(',');
    if (modelsEdited.current && models && models !== initialModels.current) {
      data.models = models;
    }
    if (
      formVals.param_override !== undefined &&
      formVals.param_override !== null
    ) {
      if (typeof formVals.param_override !== 'string') {
        showInfo('参数覆盖必须是合法的 JSON 格式！');
        return;
      }
      const trimmedParamOverride = formVals.param_override.trim();
      if (trimmedParamOverride !== '' && !verifyJSON(trimmedParamOverride)) {
        showInfo('参数覆盖必须是合法的 JSON 格式！');
        return;
      }
      data.param_override = trimmedParamOverride;
    }
    if (
      formVals.header_override !== undefined &&
      formVals.header_override !== null
    ) {
      if (typeof formVals.header_override !== 'string') {
        showInfo('请求头覆盖必须是合法的 JSON 格式！');
        return;
      }
      const trimmedHeaderOverride = formVals.header_override.trim();
      if (trimmedHeaderOverride !== '' && !verifyJSON(trimmedHeaderOverride)) {
        showInfo('请求头覆盖必须是合法的 JSON 格式！');
        return;
      }
      data.header_override = trimmedHeaderOverride;
    }
    if (
      formVals.auto_ban !== undefined &&
      formVals.auto_ban !== null &&
      formVals.auto_ban !== ''
    ) {
      data.auto_ban = Number(formVals.auto_ban);
    }
    // Handle client restriction
    if (
      formVals.client_restriction_mode !== undefined &&
      formVals.client_restriction_mode !== null
    ) {
      const normalizedClientRestrictionClients = (
        formVals.client_restriction_clients || []
      )
        .map((client) => (typeof client === 'string' ? client.trim() : ''))
        .filter(Boolean);
      if (
        formVals.client_restriction_mode === 'allowlist' &&
        normalizedClientRestrictionClients.length === 0
      ) {
        showInfo('白名单模式至少选择一个客户端');
        return;
      }
      data.client_restriction_mode = formVals.client_restriction_mode;
      data.client_restriction_clients = normalizedClientRestrictionClients;
    }
    const newTag = formVals.new_tag ?? tag;
    const hasTagFields = newTag !== tag || Object.keys(data).length > 1;
    const savePolicy = quotaPolicyChanged(formVals);
    if (!hasTagFields && !savePolicy) {
      showWarning(t('没有需要保存的更改'));
      return;
    }
    if (savePolicy && !newTag.trim()) {
      showError(t('标签不能为空'));
      return;
    }
    const config = { skipErrorHandler: true };
    if (hasTagFields) {
      const res = await API.put(
        '/api/channel/tag',
        { ...data, new_tag: newTag },
        config,
      );
      if (!isCurrent()) return;
      if (!res?.data?.success) {
        showError(res?.data?.message || t('保存失败，请重试'));
        return;
      }
    }
    if (savePolicy) {
      try {
        const res = await API.put(
          '/api/channel/tag/quota_policy',
          {
            tag: newTag,
            quota_policy: {
              enabled: !!formVals.quota_policy_enabled,
              period: formVals.quota_policy_period || 'day',
              quota_limit: currencyAmountToQuota(
                formVals.quota_policy_quota_limit,
              ),
              count_limit: Math.max(
                0,
                Number(formVals.quota_policy_count_limit) || 0,
              ),
            },
          },
          config,
        );
        if (!res?.data?.success)
          throw new Error(res?.data?.message || t('保存失败，请重试'));
      } catch (error) {
        if (!isCurrent()) return;
        if (!hasTagFields) throw error;
        // The first write already committed and may have renamed the tag.
        // Never retry that mutation against a stale or newly shared tag.
        refresh();
        handleClose();
        const reason = error.response?.data?.message || error.message;
        showError(
          `${t('标签')} ${newTag} ${t('已保存')}，${t('周期配额（标签共享池）')}${t('保存失败')}。 ${reason}`,
        );
        return;
      }
    }
    if (!isCurrent()) return;
    showSuccess(t('保存成功'));
    setModelMappingClearRequested(false);
    setBaseUrlClearRequested(false);
    refresh();
    handleClose();
  };

  const { submit, saving, cancel } = useChannelEditorSubmit({
    visible,
    target: tag,
    loading,
    save: handleSave,
    close: handleClose,
  });

  const quotaPolicyChanged = (formVals) => {
    if (!canEditQuota) return false;
    const original = quotaPolicyOriginal || {
      enabled: false,
      period: 'day',
      quota_limit: 0,
      count_limit: 0,
    };
    return (
      !!formVals.quota_policy_enabled !== !!original.enabled ||
      (formVals.quota_policy_period || 'day') !== (original.period || 'day') ||
      (Number(formVals.quota_policy_quota_limit) || 0) !==
        (Number(original.quota_limit) || 0) ||
      (Number(formVals.quota_policy_count_limit) || 0) !==
        (Number(original.count_limit) || 0)
    );
  };

  useEffect(() => {
    let localModelOptions = [...originModelOptions];
    inputs.models.forEach((model) => {
      if (!localModelOptions.find((option) => option.label === model)) {
        localModelOptions.push({
          label: model,
          value: model,
        });
      }
    });
    setModelOptions(localModelOptions);
  }, [originModelOptions, inputs.models]);

  useEffect(() => {
    if (!visible || !tag) return;
    let cancelled = false;
    initialModels.current = '';
    modelsEdited.current = false;
    setCustomModel('');
    setCanEditQuota(false);
    setQuotaPolicyOriginal(null);
    setTagQuotaUsage(null);
    const fetchTagModels = async () => {
      if (!tag) return;
      setLoading(true);
      try {
        const res = await API.get(
          `/api/channel/tag/models?tag=${encodeURIComponent(tag)}`,
          { disableDuplicate: true },
        );
        if (cancelled || modelsEdited.current) return;
        if (res?.data?.success) {
          initialModels.current = res.data.data || '';
          const models = initialModels.current
            ? initialModels.current.split(',')
            : [];
          setInputs((draft) => ({ ...draft, models }));
          setTagSectionsOpen((state) => ({
            ...state,
            model: models.length > 0,
          }));
        } else {
          showError(res.data.message);
        }
      } catch (error) {
        if (!cancelled) showError(error.message);
      } finally {
        if (!cancelled) setLoading(false);
      }
    };

    const fetchQuotaPolicy = async () => {
      if (!tag) {
        setQuotaPolicyOriginal(null);
        return;
      }
      try {
        const res = await API.get(
          `/api/channel/tag/quota_policy?tag=${encodeURIComponent(tag)}`,
          { disableDuplicate: true, skipErrorHandler: true },
        );
        if (cancelled) return;
        if (res?.data?.success) {
          const payload = res.data.data || {};
          setCanEditQuota(payload.can_manage === true);
          const policy = payload.found ? payload.quota_policy : null;
          const displayPolicy = policy
            ? {
                ...policy,
                quota_limit: quotaToCurrencyAmount(policy.quota_limit),
              }
            : null;
          setQuotaPolicyOriginal(displayPolicy);
          setTagSectionsOpen((state) => ({
            ...state,
            quota: getTagEditorDisclosureState(
              {
                quota_policy_enabled: policy?.enabled === true,
                quota_policy_quota_limit: displayPolicy?.quota_limit,
                quota_policy_count_limit: policy?.count_limit,
              },
              policy,
            ).quota,
          }));
          if (policy) {
            handleInputChange('quota_policy_enabled', !!policy.enabled);
            handleInputChange('quota_policy_period', policy.period || 'day');
            handleInputChange(
              'quota_policy_quota_limit',
              quotaToCurrencyAmount(policy.quota_limit),
            );
            handleInputChange(
              'quota_policy_count_limit',
              Number(policy.count_limit) || 0,
            );
          }
        }
      } catch (error) {
        // ignore
      }
    };

    const fetchQuotaUsage = async () => {
      if (!tag) {
        setTagQuotaUsage(null);
        return;
      }
      try {
        const res = await API.get(
          `/api/channel/tag/quota_usage?tag=${encodeURIComponent(tag)}`,
          { disableDuplicate: true, skipErrorHandler: true },
        );
        if (cancelled) return;
        if (res?.data?.success) {
          const payload = res.data.data || {};
          if (!payload.found) {
            setTagQuotaUsage(null);
            return;
          }
          const usage = payload.usage || {};
          const policy = payload.policy || {};
          setTagQuotaUsage({
            period: usage.period || policy.period || '',
            period_start: usage.period_start || 0,
            period_end: usage.period_end || 0,
            used_quota: Number(usage.used_quota) || 0,
            used_count: Number(usage.used_count) || 0,
            quota_limit: Number(policy.quota_limit) || 0,
            count_limit: Number(policy.count_limit) || 0,
          });
        }
      } catch (error) {
        // ignore
      }
    };

    fetchModels().then();
    fetchTagModels().then();
    fetchQuotaPolicy().then();
    fetchQuotaUsage().then();
    setModelSearchValue('');
    setTagSectionsOpen({
      quota: false,
      model: false,
      advanced: false,
      groups: false,
    });
    setModelMappingClearRequested(false);
    setBaseUrlClearRequested(false);
    if (formApiRef.current) {
      formApiRef.current.setValues({
        ...getInitValues(),
        tag: tag,
        new_tag: tag,
      });
    }

    setInputs({
      ...originInputs,
      tag: tag,
      new_tag: tag,
    });
    return () => {
      cancelled = true;
    };
  }, [visible, tag]);

  useEffect(() => {
    if (formApiRef.current) {
      formApiRef.current.setValues(inputs);
    }
  }, [inputs]);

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
          text: model,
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

  return (
    <SideSheet
      placement='right'
      title={
        <Space>
          <Tag color='blue' shape='circle'>
            {t('编辑')}
          </Tag>
          <Title heading={4} className='m-0'>
            {t('编辑标签')}
          </Title>
        </Space>
      }
      bodyStyle={{ padding: '0' }}
      visible={visible}
      width={isMobile ? '100%' : 600}
      onCancel={cancel}
      footer={
        <div className='channel-editor-footer'>
          <Space>
            <Button
              theme='solid'
              onClick={() => formApiRef.current?.submitForm()}
              loading={loading || saving}
              disabled={loading || saving}
              icon={<IconSave />}
            >
              {t('保存')}
            </Button>
            <Button
              theme='light'
              type='primary'
              disabled={saving}
              onClick={cancel}
              icon={<IconClose />}
            >
              {t('取消')}
            </Button>
          </Space>
        </div>
      }
      closeIcon={null}
    >
      <Form
        key={tag || 'edit'}
        initValues={getInitValues()}
        getFormApi={(api) => (formApiRef.current = api)}
        onSubmit={submit}
      >
        {() => (
          <Spin spinning={loading || saving}>
            <div className='p-2'>
              <TagBasicSection
                {...{ Text, clearBaseURL, handleInputChange, t }}
              />

              {canEditQuota && (
                <TagQuotaSection
                  {...{
                    Text,
                    handleInputChange,
                    inputs,
                    t,
                    tagQuotaUsage,
                    quotaSettingsOpen: tagSectionsOpen.quota,
                    setQuotaSettingsOpen: (open) =>
                      setTagSectionsOpen((state) => ({
                        ...state,
                        quota: open,
                      })),
                    quotaSummary: tagDisclosureSummary.quotaSummary,
                  }}
                />
              )}

              <TagModelSection
                {...{
                  MODEL_MAPPING_EXAMPLE,
                  Text,
                  addCustomModels,
                  clearModelMapping,
                  handleInputChange,
                  modelOptions,
                  modelSearchHintText,
                  setCustomModel,
                  setModelSearchValue,
                  t,
                  modelSettingsOpen: tagSectionsOpen.model,
                  setModelSettingsOpen: (open) =>
                    setTagSectionsOpen((state) => ({ ...state, model: open })),
                  modelSummary: tagDisclosureSummary.modelSummary,
                }}
              />

              <TagAdvancedSection
                {...{
                  Text,
                  handleInputChange,
                  inputs,
                  t,
                  advancedSettingsOpen: tagSectionsOpen.advanced,
                  setAdvancedSettingsOpen: (open) =>
                    setTagSectionsOpen((state) => ({
                      ...state,
                      advanced: open,
                    })),
                  advancedSummary: tagDisclosureSummary.advancedSummary,
                }}
              />

              <TagGroupsSection
                {...{
                  catalog: groupCatalog,
                  selected: inputs.groups,
                  handleInputChange,
                  t,
                  groupsSettingsOpen: tagSectionsOpen.groups,
                  setGroupsSettingsOpen: (open) =>
                    setTagSectionsOpen((state) => ({ ...state, groups: open })),
                  groupsSummary: tagDisclosureSummary.groupsSummary,
                }}
              />
            </div>
          </Spin>
        )}
      </Form>
    </SideSheet>
  );
};

export default EditTagModal;
