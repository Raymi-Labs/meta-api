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
import { Banner, Button, Card, Form, Space } from '@douyinfe/semi-ui';
import { IconCode } from '@douyinfe/semi-icons';
import { selectFilter } from '../../../../../helpers';

export default function TagModelSection({
  setModelSettingsOpen,
  modelSummary,
  modelSettingsOpen,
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
}) {
  return (
    <Card className='channel-editor-card mb-6'>
      <details
        className='channel-editor-disclosure'
        open={modelSettingsOpen}
        onToggle={(event) => setModelSettingsOpen(event.currentTarget.open)}
      >
        <summary className='channel-editor-disclosure-summary'>
          <span className='channel-editor-section-icon'>
            <IconCode size={16} />
          </span>
          <span className='channel-editor-disclosure-label'>
            {t('模型配置')}
            <span className='channel-editor-disclosure-description'>
              {t('模型选择和映射设置')}
            </span>
          </span>
          <span className='channel-editor-disclosure-count'>
            {modelSummary}
          </span>
        </summary>
        <div className='channel-editor-disclosure-content'>
          {/* Header: Model Config */}

          <div className='space-y-4'>
            <Banner
              type='info'
              description={t(
                '当前模型列表为该标签下所有渠道模型列表最长的一个，并非所有渠道的并集，请注意可能导致某些渠道模型丢失。',
              )}
              className='!rounded-lg mb-4'
            />
            <Form.Select
              field='models'
              label={t('模型')}
              placeholder={t('请选择该渠道所支持的模型，留空则不更改')}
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
            />

            <Form.Input
              field='custom_model'
              label={t('自定义模型名称')}
              placeholder={t('输入自定义模型名称')}
              onChange={(value) => setCustomModel(value.trim())}
              suffix={
                <Button size='small' type='primary' onClick={addCustomModels}>
                  {t('填入')}
                </Button>
              }
            />

            <Form.TextArea
              field='model_mapping'
              label={t('模型重定向')}
              placeholder={t(
                '此项可选，用于修改请求体中的模型名称，为一个 JSON 字符串，键为请求中模型名称，值为要替换的模型名称，留空则不更改',
              )}
              autosize
              onChange={(value) => handleInputChange('model_mapping', value)}
              extraText={
                <Space>
                  <Text
                    className='!text-semi-color-primary cursor-pointer'
                    onClick={() =>
                      handleInputChange(
                        'model_mapping',
                        JSON.stringify(MODEL_MAPPING_EXAMPLE, null, 2),
                      )
                    }
                  >
                    {t('填入模板')}
                  </Text>
                  <Text
                    className='!text-semi-color-primary cursor-pointer'
                    onClick={clearModelMapping}
                  >
                    {t('清空重定向')}
                  </Text>
                  <Text
                    className='!text-semi-color-primary cursor-pointer'
                    onClick={() => handleInputChange('model_mapping', '')}
                  >
                    {t('不更改')}
                  </Text>
                </Space>
              }
            />
          </div>
        </div>
      </details>
    </Card>
  );
}
