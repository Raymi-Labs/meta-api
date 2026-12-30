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

export const MODEL_MAPPING_EXAMPLE = {
  'gpt-3.5-turbo': 'gpt-3.5-turbo-0125',
};
export const STATUS_CODE_MAPPING_EXAMPLE = { 400: '500' };
export const REGION_EXAMPLE = {
  default: 'global',
  'gemini-1.5-pro-002': 'europe-west2',
  'gemini-1.5-flash-002': 'europe-west2',
  'claude-3-5-sonnet-20240620': 'europe-west1',
};
export const CAPABILITY_MODE_OPTIONS = [
  { label: '继承默认', value: 'inherit' },
  { label: '强制开启', value: 'enabled' },
  { label: '强制关闭', value: 'disabled' },
];
export function type2secretPrompt(type) {
  switch (type) {
    case 15:
      return '按照如下格式输入：APIKey|SecretKey';
    case 18:
      return '按照如下格式输入：APPID|APISecret|APIKey';
    case 22:
      return '按照如下格式输入：APIKey-AppId，例如：fastgpt-0sp2gtvfdgyi4k30jwlgwf1i-64f335d84283f05518e9e041';
    case 23:
      return '按照如下格式输入：AppId|SecretId|SecretKey';
    case 33:
      return '按照如下格式输入：Ak|Sk|Region';
    case 45:
      return '请输入渠道对应的鉴权密钥, 豆包语音输入：AppId|AccessToken';
    case 50:
      return '按照如下格式输入: AccessKey|SecretKey, 如果上游是New API，则直接输ApiKey';
    case 51:
      return '按照如下格式输入: AccessKey|SecretAccessKey';
    case 57:
      return '请输入 JSON 格式的 OAuth 凭据（必须包含 access_token 和 account_id）';
    default:
      return '请输入渠道对应的鉴权密钥';
  }
}
function parseObject(value) {
  if (value && typeof value === 'object' && !Array.isArray(value)) return value;
  if (typeof value !== 'string' || !value.trim()) return {};
  try {
    const parsed = JSON.parse(value);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? parsed
      : {};
  } catch {
    return {};
  }
}
function hasConfiguredValue(value) {
  if (Array.isArray(value)) return value.length > 0;
  if (typeof value === 'boolean') return value;
  if (typeof value === 'number') return value !== 0;
  if (value && typeof value === 'object') return Object.keys(value).length > 0;
  if (typeof value === 'string')
    return value.trim() !== '' && value !== 'inherit';
  return false;
}
function configuredCount(value) {
  const keys = Object.keys(parseObject(value));
  if (keys.length) return keys.length;
  return hasConfiguredValue(value) ? 1 : 0;
}
function configurationStatus(count, t) {
  if (typeof t !== 'function') return count ? `已配置 ${count} 项` : '未配置';
  return count
    ? t('已配置 {{configuredCount}} 项', { configuredCount: count })
    : t('未配置');
}
const summary = (label, count, t) =>
  `${typeof t === 'function' ? t(label) : label} · ${configurationStatus(count, t)}`;
export function getChannelEditorDisclosureState(inputs = {}, t) {
  const mappingCount = configuredCount(inputs.model_mapping);
  const advancedKeys = [
    'tag',
    'remark',
    'priority',
    'weight',
    'param_override',
    'header_override',
    'status_code_mapping',
    'chat_stream_options_mode',
    'responses_api_mode',
    'chat_completions_to_responses_mode',
    'responses_stream_options_mode',
    'allow_service_tier',
    'allow_inference_geo',
    'paid_service_tiers_json',
    'disable_store',
    'allow_safety_identifier',
    'allow_include_obfuscation',
    'upstream_model_update_check_enabled',
    'upstream_model_update_auto_sync_enabled',
    'upstream_model_update_ignored_models',
  ];
  let advancedCount = advancedKeys.reduce(
    (count, key) => count + (hasConfiguredValue(inputs[key]) ? 1 : 0),
    0,
  );
  // Existing channels default auto_ban to 1. Only count the explicit disabled state.
  if (inputs.auto_ban !== undefined && Number(inputs.auto_ban) === 0)
    advancedCount++;
  const quotaCount = [
    'quota_policy_enabled',
    'quota_policy_quota_limit',
    'quota_policy_count_limit',
  ].reduce(
    (count, key) => count + (hasConfiguredValue(inputs[key]) ? 1 : 0),
    0,
  );
  const extraKeys = [
    'proxy',
    'force_format',
    'cpa_user_identity_enabled',
    'cpa_instance_id',
    'thinking_to_content',
    'pass_through_body_enabled',
    'claude_beta_query',
    'claude_thinking_signature_heal_mode',
    'max_concurrency',
    'rpm_limit',
    'nonstream_response_header_timeout_sec',
    'stream_response_header_timeout_sec',
    'system_prompt',
    'system_prompt_override',
    'crs_site_id',
    'crs_auto_manage',
    'client_restriction_mode',
    'client_restriction_clients',
  ];
  let extraCount = extraKeys.reduce(
    (count, key) => count + (hasConfiguredValue(inputs[key]) ? 1 : 0),
    0,
  );
  if (inputs.claude_incremental_cache_enabled === false) extraCount++;
  if (inputs.upstream_capacity?.enabled === true) extraCount++;
  if (Number(inputs.crs_site_id) > 0 && hasConfiguredValue(inputs.crs_platform))
    extraCount++;
  return {
    mapping: mappingCount > 0,
    advanced: advancedCount > 0,
    quota: quotaCount > 0,
    extra: extraCount > 0,
    mappingCount,
    advancedCount,
    quotaCount,
    extraCount,
    mappingSummary: summary('模型重定向', mappingCount, t),
    advancedSummary: summary('高级设置', advancedCount, t),
    quotaSummary: summary('周期配额限制', quotaCount, t),
    extraSummary: summary('渠道额外设置', extraCount, t),
  };
}
export function getTagEditorDisclosureState(
  inputs = {},
  quotaPolicy = null,
  t,
) {
  const modelCount =
    (Array.isArray(inputs.models) ? inputs.models.length : 0) +
    configuredCount(inputs.model_mapping);
  const advancedCount = [
    'param_override',
    'header_override',
    'client_restriction_mode',
    'client_restriction_clients',
  ].reduce(
    (count, key) => count + (hasConfiguredValue(inputs[key]) ? 1 : 0),
    0,
  );
  const groupsCount = Array.isArray(inputs.groups) ? inputs.groups.length : 0;
  const quotaPolicyEnabled =
    inputs.quota_policy_enabled !== undefined
      ? inputs.quota_policy_enabled === true
      : quotaPolicy?.enabled === true;
  const quotaPolicyQuotaLimit =
    inputs.quota_policy_quota_limit !== undefined
      ? inputs.quota_policy_quota_limit
      : quotaPolicy?.quota_limit;
  const quotaPolicyCountLimit =
    inputs.quota_policy_count_limit !== undefined
      ? inputs.quota_policy_count_limit
      : quotaPolicy?.count_limit;
  const quotaCount =
    (quotaPolicyEnabled ? 1 : 0) +
    (Number(quotaPolicyQuotaLimit) > 0 ? 1 : 0) +
    (Number(quotaPolicyCountLimit) > 0 ? 1 : 0);
  return {
    model: modelCount > 0,
    advanced: advancedCount > 0,
    groups: groupsCount > 0,
    quota: quotaCount > 0,
    modelSummary: summary('模型配置', modelCount, t),
    advancedSummary: summary('高级设置', advancedCount, t),
    groupsSummary: summary('分组设置', groupsCount, t),
    quotaSummary: configurationStatus(quotaCount, t),
  };
}
