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
import { Modal, Highlight } from '@douyinfe/semi-ui';
import { getChannelModels, getChannelIcon } from '../../../../../helpers';
import { mergeChannelJsonObject } from '.././channelFormUtils';
import { normalizeVMCapacitySettings } from '../../../../../helpers/channelCapacity';

export const handleChannelInputChange = (
  name,
  value,
  {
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
  },
) => {
  if (isIonetChannel && isEdit && ['type', 'key', 'base_url'].includes(name)) {
    return;
  }
  if (formApiRef.current) {
    formApiRef.current.setValue(name, value);
  }
  if (name === 'models' && Array.isArray(value)) {
    value = Array.from(new Set(value.map((m) => (m || '').trim())));
  }

  if (name === 'base_url' && value.endsWith('/v1')) {
    Modal.confirm({
      title: '警告',
      content:
        '不需要在末尾加/v1，New API会自动处理，添加后可能导致请求失败，是否继续？',
      onOk: () => {
        setInputs((inputs) => ({ ...inputs, [name]: value }));
      },
    });
    return;
  }
  setInputs((inputs) => ({ ...inputs, [name]: value }));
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
      case 45:
        localModels = getChannelModels(value);
        setInputs((prevInputs) => ({
          ...prevInputs,
          base_url: 'https://ark.cn-beijing.volces.com',
        }));
        break;
      default:
        localModels = getChannelModels(value);
        break;
    }
    if (inputs.models.length === 0) {
      setInputs((inputs) => ({ ...inputs, models: localModels }));
    }
    setBasicModels(localModels);

    // 重置手动输入模式状态
    setUseManualInput(false);

    if (value === 57) {
      setBatch(false);
      setMultiToSingle(false);
      setMultiKeyMode('random');
      setVertexKeys([]);
      setVertexFileList([]);
      if (formApiRef.current) {
        formApiRef.current.setValue('vertex_files', []);
      }
      setInputs((prev) => ({ ...prev, vertex_files: [] }));
    }
  }
  //setAutoBan
};

export const renderChannelOptionItem = (
  renderProps,
  { channelSearchValue },
) => {
  const {
    disabled,
    selected,
    label,
    value,
    focused,
    className,
    style,
    onMouseEnter,
    onClick,
    ...rest
  } = renderProps;

  const searchWords = channelSearchValue ? [channelSearchValue] : [];

  // 构建样式类名
  const optionClassName = [
    'flex items-center gap-3 px-3 py-2 transition-all duration-200 rounded-lg mx-2 my-1',
    focused && 'bg-blue-50 shadow-sm',
    selected &&
      'bg-blue-100 text-blue-700 shadow-lg ring-2 ring-blue-200 ring-opacity-50',
    disabled && 'opacity-50 cursor-not-allowed',
    !disabled && 'hover:bg-gray-50 hover:shadow-md cursor-pointer',
    className,
  ]
    .filter(Boolean)
    .join(' ');

  return (
    <div
      style={style}
      className={optionClassName}
      onClick={() => !disabled && onClick()}
      onMouseEnter={(e) => onMouseEnter()}
    >
      <div className='flex items-center gap-3 w-full'>
        <div className='flex-shrink-0 w-5 h-5 flex items-center justify-center'>
          {getChannelIcon(value)}
        </div>
        <div className='flex-1 min-w-0'>
          <Highlight
            sourceString={label}
            searchWords={searchWords}
            className='text-sm font-medium truncate'
          />
        </div>
        {selected && (
          <div className='flex-shrink-0 text-blue-600'>
            <svg width='16' height='16' viewBox='0 0 16 16' fill='currentColor'>
              <path d='M13.78 4.22a.75.75 0 010 1.06l-7.25 7.25a.75.75 0 01-1.06 0L2.22 9.28a.75.75 0 011.06-1.06L6 10.94l6.72-6.72a.75.75 0 011.06 0z' />
            </svg>
          </div>
        )}
      </div>
    </div>
  );
};

export const updateChannelSettings = (
  key,
  value,
  { formApiRef, setChannelSettings, setInputs },
) => {
  // 更新内部状态
  setChannelSettings((prev) => ({ ...prev, [key]: value }));

  // 同步更新到表单字段
  if (formApiRef.current) {
    formApiRef.current.setValue(key, value);
  }

  // 基于原始 setting 合并，避免编辑一个字段时删除当前前端不认识的配置。
  setInputs((prev) => {
    const settingsJson = JSON.stringify(
      mergeChannelJsonObject(prev.setting, { [key]: value }),
    );
    if (formApiRef.current) {
      formApiRef.current.setValue('setting', settingsJson);
    }
    return { ...prev, [key]: value, setting: settingsJson };
  });
};

export const updateChannelOtherSettings = (
  key,
  value,
  { formApiRef, setChannelSettings, setInputs },
) => {
  // 更新内部状态
  setChannelSettings((prev) => ({ ...prev, [key]: value }));

  // 同步更新到表单字段
  if (formApiRef.current) {
    formApiRef.current.setValue(key, value);
  }

  // 基于原始 settings 合并，保留后端新增或当前页面尚未展示的字段。
  setInputs((prev) => {
    const settingsJson = JSON.stringify(
      mergeChannelJsonObject(prev.settings, { [key]: value }),
    );
    if (formApiRef.current) {
      formApiRef.current.setValue('settings', settingsJson);
    }
    return { ...prev, [key]: value, settings: settingsJson };
  });
};

export const resetChannelEditorState = ({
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
}) => {
  resolveStatusCodeRiskConfirm(false);
  formApiRef.current?.reset();
  // 重置渠道设置状态
  setChannelSettings({
    nonstream_response_header_timeout_sec: 0,
    stream_response_header_timeout_sec: 0,
    upstream_capacity: normalizeVMCapacitySettings(),
    force_format: false,
    cpa_user_identity_enabled: false,
    cpa_instance_id: '',
    thinking_to_content: false,
    proxy: '',
    pass_through_body_enabled: false,
    chat_completions_to_responses_mode: 'inherit',
    claude_incremental_cache_enabled: true,
    system_prompt: '',
    system_prompt_override: false,
    client_restriction_mode: '',
    client_restriction_clients: [],
    crs_site_id: 0,
    crs_platform: 'openai-responses',
    crs_auto_manage: false,
  });
  // 重置密钥模式状态
  setKeyMode('append');
  // 重置企业账户状态
  setIsEnterpriseAccount(false);
  // 重置豆包隐藏入口状态
  setDoubaoApiEditUnlocked(false);
  doubaoApiClickCountRef.current = 0;
  setModelSearchValue('');
  setMappingOpen(false);
  setAdvancedSettingsOpen(false);
  setQuotaSettingsOpen(false);
  setChannelExtraSettingsOpen(false);
  // 清空表单中的key_mode字段
  if (formApiRef.current) {
    formApiRef.current.setValue('key_mode', undefined);
  }
  // 重置本地输入，避免下次打开残留上一次的 JSON 字段值
  setInputs(getInitValues());
  // 重置密钥显示状态
  resetKeyDisplayState();
  setClipboardConfig(null);
};
