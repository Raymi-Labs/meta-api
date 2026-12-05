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
import { Banner, Card, Form } from '@douyinfe/semi-ui';
import { IconGlobe } from '@douyinfe/semi-icons';

export default function ChannelApiSection({
  Text,
  doubaoApiEditUnlocked,
  handleApiConfigSecretClick,
  handleChannelOtherSettingsChange,
  handleInputChange,
  inputs,
  isIonetLocked,
  t,
}) {
  return (
    <Card className='channel-editor-card mb-6'>
      {/* Header: API Config */}
      <div
        className='channel-editor-section-head mb-2'
        onClick={handleApiConfigSecretClick}
      >
        <span className='channel-editor-section-icon'>
          <IconGlobe size={16} />
        </span>
        <div>
          <Text className='text-lg font-medium'>{t('API 配置')}</Text>
          <div className='channel-editor-section-description'>
            {t('API 地址和相关配置')}
          </div>
        </div>
      </div>

      {inputs.type === 40 && (
        <Banner
          type='info'
          description={
            <div>
              <Text strong>{t('邀请链接')}:</Text>
              <Text
                link
                underline
                className='ml-2 cursor-pointer'
                onClick={() =>
                  window.open('https://cloud.siliconflow.cn/i/hij0YNTZ')
                }
              >
                https://cloud.siliconflow.cn/i/hij0YNTZ
              </Text>
            </div>
          }
          className='!rounded-lg'
        />
      )}

      {inputs.type === 3 && (
        <>
          <Banner
            type='warning'
            description={t(
              '2025年5月10日后添加的渠道，不需要再在部署的时候移除模型名称中的"."',
            )}
            className='!rounded-lg'
          />
          <div>
            <Form.Input
              field='base_url'
              label='AZURE_OPENAI_ENDPOINT'
              placeholder={t(
                '请输入 AZURE_OPENAI_ENDPOINT，例如：https://docs-test-001.openai.azure.com',
              )}
              onChange={(value) => handleInputChange('base_url', value)}
              showClear
              disabled={isIonetLocked}
            />
          </div>
          <div>
            <Form.Input
              field='other'
              label={t('默认 API 版本')}
              placeholder={t('请输入默认 API 版本，例如：2025-04-01-preview')}
              onChange={(value) => handleInputChange('other', value)}
              showClear
            />
          </div>
          <div>
            <Form.Input
              field='azure_responses_version'
              label={t('默认 Responses API 版本，为空则使用上方版本')}
              placeholder={t('例如：preview')}
              onChange={(value) =>
                handleChannelOtherSettingsChange(
                  'azure_responses_version',
                  value,
                )
              }
              showClear
            />
          </div>
        </>
      )}

      {inputs.type === 8 && (
        <>
          <Banner
            type='warning'
            description={t(
              '如果你对接的是上游One API或者New API等转发项目，请使用OpenAI类型，不要使用此类型，除非你知道你在做什么。',
            )}
            className='!rounded-lg'
          />
          <div>
            <Form.Input
              field='base_url'
              label={t('完整的 Base URL，支持变量{model}')}
              placeholder={t(
                '请输入完整的URL，例如：https://api.openai.com/v1/chat/completions',
              )}
              onChange={(value) => handleInputChange('base_url', value)}
              showClear
              disabled={isIonetLocked}
            />
          </div>
        </>
      )}

      {inputs.type === 37 && (
        <Banner
          type='warning'
          description={t(
            'Dify渠道只适配chatflow和agent，并且agent不支持图片！',
          )}
          className='!rounded-lg'
        />
      )}

      {inputs.type !== 3 &&
        inputs.type !== 8 &&
        inputs.type !== 22 &&
        inputs.type !== 36 &&
        (inputs.type !== 45 || doubaoApiEditUnlocked) && (
          <div>
            <Form.Input
              field='base_url'
              label={t('API地址')}
              placeholder={
                inputs.type === 60
                  ? 'https://api.example.com'
                  : t(
                      '此项可选，用于通过自定义API地址来进行 API 调用，末尾不要带/v1和/',
                    )
              }
              rules={
                inputs.type === 60
                  ? [{ required: true, message: t('请输入API地址！') }]
                  : undefined
              }
              onChange={(value) => handleInputChange('base_url', value)}
              showClear
              disabled={isIonetLocked}
              extraText={
                inputs.type === 60
                  ? undefined
                  : t(
                      '对于官方渠道，new-api已经内置地址，除非是第三方代理站点或者Azure的特殊接入地址，否则不需要填写',
                    )
              }
            />
          </div>
        )}

      {inputs.type === 22 && (
        <div>
          <Form.Input
            field='base_url'
            label={t('私有部署地址')}
            placeholder={t(
              '请输入私有部署地址，格式为：https://fastgpt.run/api/openapi',
            )}
            onChange={(value) => handleInputChange('base_url', value)}
            showClear
            disabled={isIonetLocked}
          />
        </div>
      )}

      {inputs.type === 36 && (
        <div>
          <Form.Input
            field='base_url'
            label={t(
              '注意非Chat API，请务必填写正确的API地址，否则可能导致无法使用',
            )}
            placeholder={t(
              '请输入到 /suno 前的路径，通常就是域名，例如：https://api.example.com',
            )}
            onChange={(value) => handleInputChange('base_url', value)}
            showClear
            disabled={isIonetLocked}
          />
        </div>
      )}

      {inputs.type === 45 && !doubaoApiEditUnlocked && (
        <div>
          <Form.Select
            field='base_url'
            label={t('API地址')}
            placeholder={t('请选择API地址')}
            onChange={(value) => handleInputChange('base_url', value)}
            optionList={[
              {
                value: 'https://ark.cn-beijing.volces.com',
                label: 'https://ark.cn-beijing.volces.com',
              },
              {
                value: 'https://ark.ap-southeast.bytepluses.com',
                label: 'https://ark.ap-southeast.bytepluses.com',
              },
              {
                value: 'doubao-coding-plan',
                label: 'Doubao Coding Plan',
              },
            ]}
            defaultValue='https://ark.cn-beijing.volces.com'
            disabled={isIonetLocked}
          />
        </div>
      )}
    </Card>
  );
}
