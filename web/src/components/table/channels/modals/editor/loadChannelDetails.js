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

import React from 'react';
import { getChannelEditorDisclosureState } from './channelEditorHelpers.js';
import { API, getChannelModels, showError } from '../../../../../helpers';
import { normalizeChannelGroups } from '.././channelFormUtils';
import { normalizeVMCapacitySettings } from '../../../../../helpers/channelCapacity';
import { quotaToCurrencyAmount } from '../../../../../helpers/quota';
import { readReasoningAdaptation } from '../../../../../helpers/channelReasoningAdaptation';

export const loadChannelDetails = async ({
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
  setIonetMetadata,
  setIsEnterpriseAccount,
  setIsIonetChannel,
  setIsMultiKeyChannel,
  setLoading,
  setMappingOpen,
  setAdvancedSettingsOpen,
  setQuotaSettingsOpen,
  setChannelExtraSettingsOpen,
  setMultiKeyMode,
  setMultiToSingle,
  showError,
}) => {
  setLoading(true);
  let res = await API.get(`/api/channel/${channelId}`);
  if (res === undefined) {
    setLoading(false);
    return;
  }
  const { success, message, data } = res.data;
  if (success) {
    if (data.models === '') {
      data.models = [];
    } else {
      data.models = data.models.split(',');
    }
    if (data.group === '') {
      data.groups = [];
    } else {
      data.groups = data.group.split(',');
    }
    initialGroupsRef.current = normalizeChannelGroups(data.groups);
    if (data.model_mapping !== '') {
      data.model_mapping = JSON.stringify(
        JSON.parse(data.model_mapping),
        null,
        2,
      );
    }
    const chInfo = data.channel_info || {};
    const isMulti = chInfo.is_multi_key === true;
    setIsMultiKeyChannel(isMulti);
    if (isMulti) {
      setBatch(true);
      setMultiToSingle(true);
      const modeVal = chInfo.multi_key_mode || 'random';
      setMultiKeyMode(modeVal);
      data.multi_key_mode = modeVal;
    } else {
      setBatch(false);
      setMultiToSingle(false);
    }
    // 解析渠道额外设置并合并到data中
    if (data.setting) {
      try {
        const parsedSettings = JSON.parse(data.setting);
        data.force_format = parsedSettings.force_format || false;
        data.cpa_user_identity_enabled =
          parsedSettings.cpa_user_identity_enabled === true;
        data.cpa_instance_id = parsedSettings.cpa_instance_id || '';
        data.thinking_to_content = parsedSettings.thinking_to_content || false;
        data.proxy = parsedSettings.proxy || '';
        data.nonstream_response_header_timeout_sec =
          parsedSettings.nonstream_response_header_timeout_sec ?? 0;
        data.stream_response_header_timeout_sec =
          parsedSettings.stream_response_header_timeout_sec ?? 0;
        data.pass_through_body_enabled =
          parsedSettings.pass_through_body_enabled || false;
        data.chat_completions_to_responses_mode =
          parsedSettings.chat_completions_to_responses_mode || 'inherit';
        data.claude_incremental_cache_enabled =
          parsedSettings.claude_incremental_cache_enabled ?? true;
        data.system_prompt = parsedSettings.system_prompt || '';
        data.system_prompt_override =
          parsedSettings.system_prompt_override || false;
        data.max_concurrency = Number(parsedSettings.max_concurrency) || 0;
        data.upstream_capacity = normalizeVMCapacitySettings(
          parsedSettings.upstream_capacity,
        );
        data.rpm_limit = Number(parsedSettings.rpm_limit) || 0;
        data.client_restriction_mode =
          parsedSettings.client_restriction_mode || '';
        data.client_restriction_clients =
          parsedSettings.client_restriction_clients || [];
        data.crs_site_id = Number(parsedSettings.crs_site_id) || 0;
        data.crs_platform = parsedSettings.crs_platform || 'openai-responses';
        data.crs_auto_manage = parsedSettings.crs_auto_manage === true;
        const qp = parsedSettings.quota_policy || {};
        data.quota_policy_enabled = !!qp.enabled;
        data.quota_policy_period = qp.period || 'day';
        data.quota_policy_quota_limit = quotaToCurrencyAmount(qp.quota_limit);
        data.quota_policy_count_limit = Number(qp.count_limit) || 0;
      } catch (error) {
        console.error('解析渠道设置失败:', error);
        data.force_format = false;
        data.cpa_user_identity_enabled = false;
        data.cpa_instance_id = '';
        data.thinking_to_content = false;
        data.proxy = '';
        data.nonstream_response_header_timeout_sec = 0;
        data.stream_response_header_timeout_sec = 0;
        data.pass_through_body_enabled = false;
        data.chat_completions_to_responses_mode = 'inherit';
        data.claude_incremental_cache_enabled = true;
        data.system_prompt = '';
        data.system_prompt_override = false;
        data.max_concurrency = 0;
        data.rpm_limit = 0;
        data.client_restriction_mode = '';
        data.client_restriction_clients = [];
        data.crs_site_id = 0;
        data.crs_platform = 'openai-responses';
        data.crs_auto_manage = false;
        data.quota_policy_enabled = false;
        data.quota_policy_period = 'day';
        data.quota_policy_quota_limit = 0;
        data.quota_policy_count_limit = 0;
      }
    } else {
      data.force_format = false;
      data.cpa_user_identity_enabled = false;
      data.cpa_instance_id = '';
      data.thinking_to_content = false;
      data.claude_incremental_cache_enabled = true;
      data.proxy = '';
      data.nonstream_response_header_timeout_sec = 0;
      data.stream_response_header_timeout_sec = 0;
      data.pass_through_body_enabled = false;
      data.chat_completions_to_responses_mode = 'inherit';
      data.system_prompt = '';
      data.system_prompt_override = false;
      data.max_concurrency = 0;
      data.rpm_limit = 0;
      data.client_restriction_mode = '';
      data.client_restriction_clients = [];
      data.crs_site_id = 0;
      data.crs_platform = 'openai-responses';
      data.crs_auto_manage = false;
      data.quota_policy_enabled = false;
      data.quota_policy_period = 'day';
      data.quota_policy_quota_limit = 0;
      data.quota_policy_count_limit = 0;
    }

    Object.assign(data, readReasoningAdaptation(data.setting));

    if (data.settings) {
      try {
        const parsedSettings = JSON.parse(data.settings);
        data.azure_responses_version =
          parsedSettings.azure_responses_version || '';
        // 读取 Vertex 密钥格式
        data.vertex_key_type = parsedSettings.vertex_key_type || 'json';
        data.vertex_project_id = parsedSettings.vertex_project_id || '';
        // 读取 AWS 密钥格式和区域
        data.aws_key_type = parsedSettings.aws_key_type || 'ak_sk';
        // 读取企业账户设置
        data.is_enterprise_account =
          parsedSettings.openrouter_enterprise === true;
        // 读取字段透传控制设置
        data.allow_service_tier = parsedSettings.allow_service_tier || false;
        data.paid_service_tiers_json = parsedSettings.paid_service_tiers
          ? JSON.stringify(parsedSettings.paid_service_tiers, null, 2)
          : '';
        data.disable_store = parsedSettings.disable_store || false;
        data.allow_safety_identifier =
          parsedSettings.allow_safety_identifier || false;
        data.allow_include_obfuscation =
          parsedSettings.allow_include_obfuscation || false;
        data.allow_inference_geo = parsedSettings.allow_inference_geo || false;
        data.chat_stream_options_mode =
          parsedSettings.chat_stream_options_mode || 'inherit';
        data.responses_api_mode =
          parsedSettings.responses_api_mode || 'inherit';
        data.responses_stream_options_mode =
          parsedSettings.responses_stream_options_mode || 'inherit';
        data.claude_beta_query = parsedSettings.claude_beta_query || false;
        data.upstream_model_update_check_enabled =
          parsedSettings.upstream_model_update_check_enabled === true;
        data.upstream_model_update_auto_sync_enabled =
          parsedSettings.upstream_model_update_auto_sync_enabled === true;
        data.upstream_model_update_last_check_time =
          Number(parsedSettings.upstream_model_update_last_check_time) || 0;
        data.upstream_model_update_last_detected_models = Array.isArray(
          parsedSettings.upstream_model_update_last_detected_models,
        )
          ? parsedSettings.upstream_model_update_last_detected_models
          : [];
        data.upstream_model_update_ignored_models = Array.isArray(
          parsedSettings.upstream_model_update_ignored_models,
        )
          ? parsedSettings.upstream_model_update_ignored_models.join(',')
          : '';
      } catch (error) {
        console.error('解析其他设置失败:', error);
        data.azure_responses_version = '';
        data.region = '';
        data.vertex_key_type = 'json';
        data.vertex_project_id = '';
        data.aws_key_type = 'ak_sk';
        data.is_enterprise_account = false;
        data.allow_service_tier = false;
        data.paid_service_tiers_json = '';
        data.disable_store = false;
        data.allow_safety_identifier = false;
        data.allow_include_obfuscation = false;
        data.allow_inference_geo = false;
        data.chat_stream_options_mode = 'inherit';
        data.responses_api_mode = 'inherit';
        data.responses_stream_options_mode = 'inherit';
        data.claude_beta_query = false;
        data.upstream_model_update_check_enabled = false;
        data.upstream_model_update_auto_sync_enabled = false;
        data.upstream_model_update_last_check_time = 0;
        data.upstream_model_update_last_detected_models = [];
        data.upstream_model_update_ignored_models = '';
      }
    } else {
      // 兼容历史数据：老渠道没有 settings 时，默认按 json 展示
      data.vertex_key_type = 'json';
      data.vertex_project_id = '';
      data.aws_key_type = 'ak_sk';
      data.is_enterprise_account = false;
      data.allow_service_tier = false;
      data.paid_service_tiers_json = '';
      data.disable_store = false;
      data.allow_safety_identifier = false;
      data.allow_include_obfuscation = false;
      data.allow_inference_geo = false;
      data.chat_stream_options_mode = 'inherit';
      data.responses_api_mode = 'inherit';
      data.responses_stream_options_mode = 'inherit';
      data.claude_beta_query = false;
      data.upstream_model_update_check_enabled = false;
      data.upstream_model_update_auto_sync_enabled = false;
      data.upstream_model_update_last_check_time = 0;
      data.upstream_model_update_last_detected_models = [];
      data.upstream_model_update_ignored_models = '';
    }

    if (
      data.type === 45 &&
      (!data.base_url ||
        (typeof data.base_url === 'string' && data.base_url.trim() === ''))
    ) {
      data.base_url = 'https://ark.cn-beijing.volces.com';
    }

    data.channel_vendor = data.channel_vendor || 'auto';

    setGroupVendor('');
    const disclosure = getChannelEditorDisclosureState(data);
    setMappingOpen(disclosure.mapping);
    setAdvancedSettingsOpen(disclosure.advanced);
    setQuotaSettingsOpen(disclosure.quota);
    setChannelExtraSettingsOpen(disclosure.extra);
    setInputs(data);
    if (formApiRef.current) {
      formApiRef.current.setValues(data, { isOverride: true });
    }
    if (data.auto_ban === 0) {
      setAutoBan(false);
    } else {
      setAutoBan(true);
    }
    // 同步企业账户状态
    setIsEnterpriseAccount(data.is_enterprise_account || false);
    setBasicModels(getChannelModels(data.type));
    // 同步更新channelSettings状态显示
    setChannelSettings({
      force_format: data.force_format,
      thinking_to_content: data.thinking_to_content,
      proxy: data.proxy,
      nonstream_response_header_timeout_sec:
        data.nonstream_response_header_timeout_sec,
      stream_response_header_timeout_sec:
        data.stream_response_header_timeout_sec,
      pass_through_body_enabled: data.pass_through_body_enabled,
      chat_completions_to_responses_mode:
        data.chat_completions_to_responses_mode || 'inherit',
      claude_incremental_cache_enabled:
        data.claude_incremental_cache_enabled ?? true,
      system_prompt: data.system_prompt,
      system_prompt_override: data.system_prompt_override || false,
      max_concurrency: data.max_concurrency || 0,
      upstream_capacity: normalizeVMCapacitySettings(data.upstream_capacity),
      rpm_limit: data.rpm_limit || 0,
      crs_site_id: data.crs_site_id || 0,
      crs_platform: data.crs_platform || 'openai-responses',
      crs_auto_manage: data.crs_auto_manage || false,
    });
    initialModelsRef.current = (data.models || [])
      .map((model) => (model || '').trim())
      .filter(Boolean);
    initialModelMappingRef.current = data.model_mapping || '';
    initialStatusCodeMappingRef.current = data.status_code_mapping || '';

    let parsedIonet = null;
    if (data.other_info) {
      try {
        const maybeMeta = JSON.parse(data.other_info);
        if (
          maybeMeta &&
          typeof maybeMeta === 'object' &&
          maybeMeta.source === 'ionet'
        ) {
          parsedIonet = maybeMeta;
        }
      } catch (error) {
        // ignore parse error
      }
    }
    const managedByIonet = !!parsedIonet;
    setIsIonetChannel(managedByIonet);
    setIonetMetadata(parsedIonet);
    // console.log(data);
  } else {
    showError(message);
  }
  setLoading(false);
};
