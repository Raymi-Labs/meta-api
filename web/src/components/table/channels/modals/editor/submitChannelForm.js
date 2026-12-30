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

import { parseCatalogLimits } from '../../../../../helpers/channelReasoningAdaptation.js';

export const submitChannelForm = async ({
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
  isCurrent,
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
}) => {
  const formValues = formApiRef.current ? formApiRef.current.getValues() : {};
  let localInputs = mergeChannelFormValues(formValues, inputs);

  if (localInputs.type === 57) {
    if (batch) {
      showInfo(t('Codex 渠道不支持批量创建'));
      return;
    }

    const rawKey = (localInputs.key || '').trim();
    if (!isEdit && rawKey === '') {
      showInfo(t('请输入密钥！'));
      return;
    }

    if (rawKey !== '') {
      if (!verifyJSON(rawKey)) {
        showInfo(t('密钥必须是合法的 JSON 格式！'));
        return;
      }
      try {
        const parsed = JSON.parse(rawKey);
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
          showInfo(t('密钥必须是 JSON 对象'));
          return;
        }
        const accessToken = String(parsed.access_token || '').trim();
        const accountId = String(parsed.account_id || '').trim();
        if (!accessToken) {
          showInfo(t('密钥 JSON 必须包含 access_token'));
          return;
        }
        if (!accountId) {
          showInfo(t('密钥 JSON 必须包含 account_id'));
          return;
        }
        localInputs.key = JSON.stringify(parsed);
      } catch (error) {
        showInfo(t('密钥必须是合法的 JSON 格式！'));
        return;
      }
    }
  }

  if (localInputs.type === 41) {
    const keyType = localInputs.vertex_key_type || 'json';
    if (keyType === 'api_key') {
      // 直接作为普通字符串密钥处理
      if (!isEdit && (!localInputs.key || localInputs.key.trim() === '')) {
        showInfo(t('请输入密钥！'));
        return;
      }
    } else {
      // JSON 服务账号密钥
      if (useManualInput) {
        if (localInputs.key && localInputs.key.trim() !== '') {
          try {
            const parsedKey = JSON.parse(localInputs.key);
            localInputs.key = JSON.stringify(parsedKey);
          } catch (err) {
            showError(t('密钥格式无效，请输入有效的 JSON 格式密钥'));
            return;
          }
        } else if (!isEdit) {
          showInfo(t('请输入密钥！'));
          return;
        }
      } else {
        // 文件上传模式
        let keys = vertexKeys;
        if (keys.length === 0 && vertexFileList.length > 0) {
          try {
            const parsed = await Promise.all(
              vertexFileList.map(async (item) => {
                const fileObj = item.fileInstance;
                if (!fileObj) return null;
                const txt = await fileObj.text();
                return JSON.parse(txt);
              }),
            );
            keys = parsed.filter(Boolean);
          } catch (err) {
            showError(t('解析密钥文件失败: {{msg}}', { msg: err.message }));
            return;
          }
        }
        if (keys.length === 0) {
          if (!isEdit) {
            showInfo(t('请上传密钥文件！'));
            return;
          } else {
            delete localInputs.key;
          }
        } else {
          localInputs.key = batch
            ? JSON.stringify(keys)
            : JSON.stringify(keys[0]);
        }
      }
    }
  }

  // 如果是编辑模式且 key 为空字符串，避免提交空值覆盖旧密钥
  if (isEdit && (!localInputs.key || localInputs.key.trim() === '')) {
    delete localInputs.key;
  }
  delete localInputs.vertex_files;

  if (!isEdit && (!localInputs.name || !localInputs.key)) {
    showInfo(t('请填写渠道名称和渠道密钥！'));
    return;
  }
  if (!Array.isArray(localInputs.models) || localInputs.models.length === 0) {
    showInfo(t('请至少选择一个模型！'));
    return;
  }
  localInputs.groups = normalizeChannelGroups(localInputs.groups);
  if (localInputs.groups.length === 0) {
    showInfo(t('请选择分组'));
    return;
  }
  if (
    [45, 60].includes(localInputs.type) &&
    (!localInputs.base_url || localInputs.base_url.trim() === '')
  ) {
    showInfo(t('请输入API地址！'));
    return;
  }
  const hasModelMapping =
    typeof localInputs.model_mapping === 'string' &&
    localInputs.model_mapping.trim() !== '';
  let parsedModelMapping = null;
  if (hasModelMapping) {
    if (!verifyJSON(localInputs.model_mapping)) {
      showInfo(t('模型映射必须是合法的 JSON 格式！'));
      return;
    }
    try {
      parsedModelMapping = JSON.parse(localInputs.model_mapping);
    } catch (error) {
      showInfo(t('模型映射必须是合法的 JSON 格式！'));
      return;
    }
  }

  const normalizedModels = (localInputs.models || [])
    .map((model) => (model || '').trim())
    .filter(Boolean);
  localInputs.models = normalizedModels;

  if (
    parsedModelMapping &&
    typeof parsedModelMapping === 'object' &&
    !Array.isArray(parsedModelMapping)
  ) {
    const modelSet = new Set(normalizedModels);
    const missingModels = Object.keys(parsedModelMapping)
      .map((key) => (key || '').trim())
      .filter((key) => key && !modelSet.has(key));
    const shouldPromptMissing =
      missingModels.length > 0 &&
      hasModelConfigChanged(normalizedModels, localInputs.model_mapping);
    if (shouldPromptMissing) {
      const confirmAction = await confirmMissingModelMappings(missingModels);
      if (!isCurrent() || confirmAction === 'cancel') {
        return;
      }
      if (confirmAction === 'add') {
        const updatedModels = Array.from(
          new Set([...normalizedModels, ...missingModels]),
        );
        localInputs.models = updatedModels;
        handleInputChange('models', updatedModels);
      }
    }
  }

  const invalidStatusCodeEntries = collectInvalidStatusCodeEntries(
    localInputs.status_code_mapping,
  );
  if (invalidStatusCodeEntries.length > 0) {
    showError(
      `${t('状态码复写包含无效的状态码')}: ${invalidStatusCodeEntries.join(', ')}`,
    );
    return;
  }

  const riskyStatusCodeRedirects = collectNewDisallowedStatusCodeRedirects(
    initialStatusCodeMappingRef.current,
    localInputs.status_code_mapping,
  );
  if (riskyStatusCodeRedirects.length > 0) {
    const confirmed = await confirmStatusCodeRisk(riskyStatusCodeRedirects);
    if (!confirmed) {
      return;
    }
  }

  if (localInputs.base_url && localInputs.base_url.endsWith('/')) {
    localInputs.base_url = localInputs.base_url.slice(
      0,
      localInputs.base_url.length - 1,
    );
  }
  if (localInputs.type === 18 && localInputs.other === '') {
    localInputs.other = 'v2.1';
  }

  const normalizedClientRestrictionClients = (
    localInputs.client_restriction_clients || []
  )
    .map((client) => (typeof client === 'string' ? client.trim() : ''))
    .filter(Boolean);
  localInputs.client_restriction_clients = normalizedClientRestrictionClients;
  if (
    localInputs.client_restriction_mode === 'allowlist' &&
    normalizedClientRestrictionClients.length === 0
  ) {
    showError(t('白名单模式至少选择一个客户端'));
    return;
  }
  if (localInputs.crs_auto_manage && !(Number(localInputs.crs_site_id) > 0)) {
    showError(t('开启 CRS 自动管理前请选择 CRS 站点'));
    return;
  }

  // 基于原始 setting 合并，避免无修改提交或编辑单个字段时丢失未知配置。
  const originalChannelExtraSettings = parseChannelJsonObject(
    localInputs.setting,
  );
  const originalQuotaPolicy =
    originalChannelExtraSettings.quota_policy &&
    typeof originalChannelExtraSettings.quota_policy === 'object' &&
    !Array.isArray(originalChannelExtraSettings.quota_policy)
      ? originalChannelExtraSettings.quota_policy
      : {};

  const nonstreamHeaderTimeout = Number(
    localInputs.nonstream_response_header_timeout_sec ?? 0,
  );
  if (
    !Number.isInteger(nonstreamHeaderTimeout) ||
    nonstreamHeaderTimeout < 0 ||
    nonstreamHeaderTimeout > 600
  ) {
    showError(t('非流式响应头超时必须为 0 到 600 的整数'));
    return;
  }
  const streamHeaderTimeout = Number(
    localInputs.stream_response_header_timeout_sec ?? 0,
  );
  if (
    !Number.isInteger(streamHeaderTimeout) ||
    streamHeaderTimeout < 0 ||
    streamHeaderTimeout > 600
  ) {
    showError(t('流式响应头超时必须为 0 到 600 的整数'));
    return;
  }

  let reasoningAdaptation;
  try {
    reasoningAdaptation = buildReasoningAdaptation(
      localInputs.reasoning_adaptation_mode || 'inherit',
      localInputs.reasoning_adaptation_rules,
    );
  } catch (error) {
    showError(t('思考参数适配配置无效') + ': ' + error.message);
    return;
  }
  // 生成渠道额外设置JSON
  const channelExtraSettings = {
    ...originalChannelExtraSettings,
    reasoning_adaptation: reasoningAdaptation,
    force_format: localInputs.force_format || false,
    cpa_user_identity_enabled: localInputs.cpa_user_identity_enabled === true,
    cpa_instance_id: (localInputs.cpa_instance_id || '').trim(),
    thinking_to_content: localInputs.thinking_to_content || false,
    proxy: localInputs.proxy || '',
    nonstream_response_header_timeout_sec: nonstreamHeaderTimeout,
    stream_response_header_timeout_sec: streamHeaderTimeout,
    pass_through_body_enabled: localInputs.pass_through_body_enabled || false,
    chat_completions_to_responses_mode:
      localInputs.chat_completions_to_responses_mode || 'inherit',
    claude_incremental_cache_enabled:
      localInputs.claude_incremental_cache_enabled ?? true,
    claude_thinking_signature_heal_mode:
      localInputs.claude_thinking_signature_heal_mode || 'inherit',
    system_prompt: localInputs.system_prompt || '',
    system_prompt_override: localInputs.system_prompt_override || false,
    max_concurrency: Math.max(0, Number(localInputs.max_concurrency) || 0),
    upstream_capacity: normalizeVMCapacitySettings(
      localInputs.upstream_capacity,
    ),
    rpm_limit: Math.max(0, Number(localInputs.rpm_limit) || 0),
    client_restriction_mode: localInputs.client_restriction_mode || '',
    client_restriction_clients: normalizedClientRestrictionClients,
    crs_site_id: Math.max(0, Number(localInputs.crs_site_id) || 0),
    crs_platform: localInputs.crs_platform || 'openai-responses',
    crs_auto_manage: localInputs.crs_auto_manage === true,
    quota_policy: {
      ...originalQuotaPolicy,
      enabled: !!localInputs.quota_policy_enabled,
      period: localInputs.quota_policy_period || 'day',
      quota_limit: currencyAmountToQuota(localInputs.quota_policy_quota_limit),
      count_limit: Math.max(
        0,
        Number(localInputs.quota_policy_count_limit) || 0,
      ),
    },
  };
  if (localInputs.reasoning_catalog_limits_text !== undefined) {
    try {
      const limits = parseCatalogLimits(
        localInputs.reasoning_catalog_limits_text,
      );
      if (Object.keys(limits).length)
        channelExtraSettings.reasoning_catalog_limits = limits;
      else delete channelExtraSettings.reasoning_catalog_limits;
    } catch {
      showError(t('请按模型名称填写不重复的档位数组'));
      return;
    }
    delete localInputs.reasoning_catalog_limits_text;
  }
  localInputs.setting = JSON.stringify(channelExtraSettings);

  // 处理 settings 字段（包括企业账户设置和字段透传控制）
  let settings = parseChannelJsonObject(localInputs.settings);
  if (localInputs.type === 1) {
    try {
      const tiers = JSON.parse(localInputs.paid_service_tiers_json || '{}');
      if (!tiers || typeof tiers !== 'object' || Array.isArray(tiers))
        throw new Error();
      if (Object.keys(tiers).length) settings.paid_service_tiers = tiers;
      else delete settings.paid_service_tiers;
    } catch {
      showError(t('加速档位配置必须是模型到档位列表的JSON对象'));
      return;
    }
  } else delete settings.paid_service_tiers;

  // type === 20: 设置企业账户标识，无论是true还是false都要传到后端
  if (localInputs.type === 20) {
    settings.openrouter_enterprise = localInputs.is_enterprise_account === true;
  }

  // type === 33 (AWS): 保存 aws_key_type 到 settings
  if (localInputs.type === 33) {
    settings.aws_key_type = localInputs.aws_key_type || 'ak_sk';
  }

  // type === 41 (Vertex): 始终保存 vertex_key_type 到 settings，避免编辑时被重置
  if (localInputs.type === 41) {
    settings.vertex_key_type = localInputs.vertex_key_type || 'json';
    settings.vertex_project_id = (localInputs.vertex_project_id || '').trim();
  } else {
    delete settings.vertex_key_type;
    delete settings.vertex_project_id;
  }

  const capabilityModes = [
    'chat_stream_options_mode',
    'responses_api_mode',
    'responses_stream_options_mode',
  ];
  capabilityModes.forEach((key) => {
    const value = localInputs[key] || 'inherit';
    if (value === 'inherit') {
      delete settings[key];
    } else {
      settings[key] = value;
    }
  });

  // type === 1 (OpenAI) 或 type === 14 (Claude): 设置字段透传控制（显式保存布尔值）
  if (localInputs.type === 1 || localInputs.type === 14) {
    settings.allow_service_tier = localInputs.allow_service_tier === true;
    // 仅 OpenAI 渠道需要 store / safety_identifier / include_obfuscation
    if (localInputs.type === 1) {
      settings.disable_store = localInputs.disable_store === true;
      settings.allow_safety_identifier =
        localInputs.allow_safety_identifier === true;
      settings.allow_include_obfuscation =
        localInputs.allow_include_obfuscation === true;
    }
    if (localInputs.type === 14) {
      settings.allow_inference_geo = localInputs.allow_inference_geo === true;
      settings.claude_beta_query = localInputs.claude_beta_query === true;
    }
  }

  settings.upstream_model_update_check_enabled =
    localInputs.upstream_model_update_check_enabled === true;
  settings.upstream_model_update_auto_sync_enabled =
    settings.upstream_model_update_check_enabled &&
    localInputs.upstream_model_update_auto_sync_enabled === true;
  settings.upstream_model_update_ignored_models = Array.from(
    new Set(
      String(localInputs.upstream_model_update_ignored_models || '')
        .split(',')
        .map((model) => model.trim())
        .filter(Boolean),
    ),
  );
  if (
    !Array.isArray(settings.upstream_model_update_last_detected_models) ||
    !settings.upstream_model_update_check_enabled
  ) {
    settings.upstream_model_update_last_detected_models = [];
  }
  if (
    !Array.isArray(settings.upstream_model_update_last_removed_models) ||
    !settings.upstream_model_update_check_enabled
  ) {
    settings.upstream_model_update_last_removed_models = [];
  }
  if (typeof settings.upstream_model_update_last_check_time !== 'number') {
    settings.upstream_model_update_last_check_time = 0;
  }

  localInputs.settings = JSON.stringify(settings);

  // 清理不需要发送到后端的字段
  delete localInputs.reasoning_adaptation_mode;
  delete localInputs.reasoning_adaptation_rules;
  delete localInputs.force_format;
  delete localInputs.cpa_user_identity_enabled;
  delete localInputs.cpa_instance_id;
  delete localInputs.thinking_to_content;
  delete localInputs.client_restriction_mode;
  delete localInputs.client_restriction_clients;
  delete localInputs.proxy;
  delete localInputs.nonstream_response_header_timeout_sec;
  delete localInputs.stream_response_header_timeout_sec;
  delete localInputs.pass_through_body_enabled;
  delete localInputs.claude_thinking_signature_heal_mode;
  delete localInputs.system_prompt;
  delete localInputs.system_prompt_override;
  delete localInputs.is_enterprise_account;
  delete localInputs.quota_policy_enabled;
  delete localInputs.quota_policy_period;
  delete localInputs.quota_policy_quota_limit;
  delete localInputs.quota_policy_count_limit;
  // 顶层的 vertex_key_type 不应发送给后端
  delete localInputs.vertex_key_type;
  delete localInputs.vertex_project_id;
  // 顶层的 aws_key_type 不应发送给后端
  delete localInputs.aws_key_type;
  // 清理字段透传控制的临时字段
  delete localInputs.allow_service_tier;
  delete localInputs.paid_service_tiers_json;
  delete localInputs.disable_store;
  delete localInputs.allow_safety_identifier;
  delete localInputs.allow_include_obfuscation;
  delete localInputs.allow_inference_geo;
  delete localInputs.chat_stream_options_mode;
  delete localInputs.responses_api_mode;
  delete localInputs.responses_stream_options_mode;
  delete localInputs.claude_beta_query;
  delete localInputs.upstream_model_update_check_enabled;
  delete localInputs.upstream_model_update_auto_sync_enabled;
  delete localInputs.upstream_model_update_last_check_time;
  delete localInputs.upstream_model_update_last_detected_models;
  delete localInputs.upstream_model_update_ignored_models;

  let res;
  localInputs.auto_ban = localInputs.auto_ban ? 1 : 0;
  localInputs.models = localInputs.models.join(',');
  localInputs.group_touched = !areChannelGroupsEqual(
    localInputs.groups,
    initialGroupsRef.current,
  );
  localInputs.group = (localInputs.groups || []).join(',');

  let mode = 'single';
  if (batch) {
    mode = multiToSingle ? 'multi_to_single' : 'batch';
  }

  // A file read or confirmation can finish after a permission change.
  if (!isCurrent()) return;
  const config = { skipErrorHandler: true };
  if (isEdit) {
    res = await API.put(
      `/api/channel/`,
      {
        ...localInputs,
        id: parseInt(channelId),
        key_mode: isMultiKeyChannel ? keyMode : undefined, // 只在多key模式下传递
      },
      config,
    );
  } else {
    res = await API.post(
      `/api/channel/`,
      {
        mode: mode,
        multi_key_mode: mode === 'multi_to_single' ? multiKeyMode : undefined,
        channel: localInputs,
      },
      config,
    );
  }
  if (!isCurrent()) return;
  const { success, message } = res.data;
  if (success) {
    if (isEdit) {
      showSuccess(t('渠道更新成功！'));
    } else {
      showSuccess(t('渠道创建成功！'));
      setInputs(originInputs);
    }
    props.refresh();
    props.handleClose();
  } else {
    showError(message || t('保存失败，请重试'));
  }
};
