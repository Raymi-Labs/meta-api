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
import { MODEL_MAPPING_EXAMPLE } from './channelEditorHelpers.js';
import { Button, Card, Form, Space, Tooltip } from '@douyinfe/semi-ui';
import { IconCode, IconSearch } from '@douyinfe/semi-icons';
import JSONEditor from '../../../../common/ui/JSONEditor';
import { MODEL_DISCOVERY_CHANNEL_TYPES } from '../../../../../constants';
import {
  copy,
  selectFilter,
  showError,
  showInfo,
  showSuccess,
} from '../../../../../helpers';

export default function ChannelModelSection({
  Text,
  mappingOpen,
  setMappingOpen,
  mappingSummary,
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
}) {
  return (
    <Card className='channel-editor-card mb-6'>
      {/* Header: Model Config */}
      <div className='channel-editor-section-head mb-2'>
        <span className='channel-editor-section-icon'>
          <IconCode size={16} />
        </span>
        <div>
          <Text className='text-lg font-medium'>{t('模型配置')}</Text>
          <div className='channel-editor-section-description'>
            {t('模型选择和映射设置')}
          </div>
        </div>
      </div>

      <Form.Select
        field='models'
        label={t('模型')}
        placeholder={t('请选择该渠道所支持的模型')}
        rules={[{ required: true, message: t('请选择模型') }]}
        multiple
        filter={selectFilter}
        allowCreate
        autoClearSearchValue={false}
        searchPosition='dropdown'
        optionList={modelOptions}
        onSearch={(value) => setModelSearchValue(value)}
        innerBottomSlot={
          modelSearchHintText ? (
            <Text className='px-3 py-2 block text-xs !text-semi-color-text-2'>
              {modelSearchHintText}
            </Text>
          ) : null
        }
        style={{ width: '100%' }}
        onChange={(value) => handleInputChange('models', value)}
        renderSelectedItem={(optionNode) => {
          const modelName = String(optionNode?.value ?? '');
          return {
            isRenderInTag: true,
            content: (
              <span
                className='cursor-pointer select-none'
                role='button'
                tabIndex={0}
                title={t('点击复制模型名称')}
                onClick={async (e) => {
                  e.stopPropagation();
                  const ok = await copy(modelName);
                  if (ok) {
                    showSuccess(t('已复制：{{name}}', { name: modelName }));
                  } else {
                    showError(t('复制失败'));
                  }
                }}
              >
                {optionNode.label || modelName}
              </span>
            ),
          };
        }}
        extraText={
          <Space wrap>
            <Button
              size='small'
              type='primary'
              onClick={() => handleInputChange('models', basicModels)}
            >
              {t('填入相关模型')}
            </Button>
            <Button
              size='small'
              type='secondary'
              onClick={() => handleInputChange('models', fullModels)}
            >
              {t('填入所有模型')}
            </Button>
            {MODEL_DISCOVERY_CHANNEL_TYPES.has(inputs.type) && (
              <Button
                size='small'
                type='tertiary'
                loading={modelFetchLoading}
                onClick={() => fetchUpstreamModelList('models')}
              >
                {t('获取模型列表')}
              </Button>
            )}
            {inputs.type === 4 && isEdit && (
              <Button
                size='small'
                type='primary'
                theme='light'
                onClick={() => setOllamaModalVisible(true)}
              >
                {t('Ollama 模型管理')}
              </Button>
            )}
            <Button
              size='small'
              type='warning'
              onClick={() => handleInputChange('models', [])}
            >
              {t('清除所有模型')}
            </Button>
            <Button
              size='small'
              type='tertiary'
              onClick={() => {
                if (inputs.models.length === 0) {
                  showInfo(t('没有模型可以复制'));
                  return;
                }
                try {
                  copy(inputs.models.join(','));
                  showSuccess(t('模型列表已复制到剪贴板'));
                } catch (error) {
                  showError(t('复制失败'));
                }
              }}
            >
              {t('复制所有模型')}
            </Button>
            {modelGroups &&
              modelGroups.length > 0 &&
              modelGroups.map((group) => (
                <Button
                  key={group.id}
                  size='small'
                  type='primary'
                  onClick={() => {
                    let items = [];
                    try {
                      if (Array.isArray(group.items)) {
                        items = group.items;
                      } else if (typeof group.items === 'string') {
                        const parsed = JSON.parse(group.items || '[]');
                        if (Array.isArray(parsed)) items = parsed;
                      }
                    } catch {}
                    const current =
                      formApiRef.current?.getValue('models') ||
                      inputs.models ||
                      [];
                    const merged = Array.from(
                      new Set(
                        [...current, ...items]
                          .map((m) => (m || '').trim())
                          .filter(Boolean),
                      ),
                    );
                    handleInputChange('models', merged);
                  }}
                >
                  {group.name}
                </Button>
              ))}
          </Space>
        }
      />

      <Form.Input
        field='custom_model'
        label={t('自定义模型名称')}
        placeholder={t('输入自定义模型名称')}
        onChange={(value) => setCustomModel(value.trim())}
        value={customModel}
        suffix={
          <Button size='small' type='primary' onClick={addCustomModels}>
            {t('填入')}
          </Button>
        }
      />

      <Form.Input
        field='test_model'
        label={t('默认测试模型')}
        placeholder={t('不填则为模型列表第一个')}
        onChange={(value) => handleInputChange('test_model', value)}
        showClear
      />

      <details
        className='channel-editor-disclosure'
        open={mappingOpen}
        onToggle={(event) => setMappingOpen(event.currentTarget.open)}
      >
        <summary className='channel-editor-disclosure-summary'>
          <span>{t('模型重定向')}</span>
          <span className='channel-editor-disclosure-count'>
            {mappingSummary}
          </span>
        </summary>
        <div className='channel-editor-disclosure-content'>
          <JSONEditor
            key={`model_mapping-${isEdit ? channelId : 'new'}`}
            field='model_mapping'
            label={t('模型重定向')}
            placeholder={
              t(
                '此项可选，用于修改请求体中的模型名称，为一个 JSON 字符串，键为请求中模型名称，值为要替换的模型名称，例如：',
              ) + `\n${JSON.stringify(MODEL_MAPPING_EXAMPLE, null, 2)}`
            }
            value={inputs.model_mapping || ''}
            onChange={(value) => handleInputChange('model_mapping', value)}
            template={MODEL_MAPPING_EXAMPLE}
            templateLabel={t('填入模板')}
            editorType='keyValue'
            formApi={formApiRef.current}
            renderStringValueSuffix={({ pairKey, value }) => {
              if (!MODEL_DISCOVERY_CHANNEL_TYPES.has(inputs.type)) {
                return null;
              }
              const disabled = !String(pairKey ?? '').trim();
              return (
                <Tooltip content={t('选择模型')}>
                  <Button
                    type='tertiary'
                    theme='borderless'
                    size='small'
                    icon={<IconSearch size={14} />}
                    disabled={disabled}
                    onClick={(e) => {
                      e.stopPropagation();
                      openModelMappingValueModal({ pairKey, value });
                    }}
                  />
                </Tooltip>
              );
            }}
            extraText={t('键为请求中的模型名称，值为要替换的模型名称')}
            extraFooter={
              <Space>
                <Button
                  size='small'
                  type='danger'
                  theme='borderless'
                  onClick={clearModelMapping}
                >
                  {t('清空重定向')}
                </Button>
              </Space>
            }
          />
        </div>
      </details>
    </Card>
  );
}
