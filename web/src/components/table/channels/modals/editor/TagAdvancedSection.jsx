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
import { Card, Form } from '@douyinfe/semi-ui';
import { IconSetting } from '@douyinfe/semi-icons';

export default function TagAdvancedSection({
  setAdvancedSettingsOpen,
  advancedSummary,
  advancedSettingsOpen,
  Text,
  handleInputChange,
  inputs,
  t,
}) {
  return (
    <Card className='channel-editor-card mb-6'>
      <details
        className='channel-editor-disclosure'
        open={advancedSettingsOpen}
        onToggle={(event) => setAdvancedSettingsOpen(event.currentTarget.open)}
      >
        <summary className='channel-editor-disclosure-summary'>
          <span className='channel-editor-section-icon'>
            <IconSetting size={16} />
          </span>
          <span className='channel-editor-disclosure-label'>
            {t('高级设置')}
            <span className='channel-editor-disclosure-description'>
              {t('渠道的高级配置选项')}
            </span>
          </span>
          <span className='channel-editor-disclosure-count'>
            {advancedSummary}
          </span>
        </summary>
        <div className='channel-editor-disclosure-content'>
          {/* Header: Advanced Settings */}

          <div className='space-y-4'>
            <Form.TextArea
              field='param_override'
              label={t('参数覆盖')}
              placeholder={
                t('此项可选，用于覆盖请求参数。不支持覆盖 stream 参数') +
                '\n' +
                t('旧格式（直接覆盖）：') +
                '\n{\n  "temperature": 0,\n  "max_tokens": 1000\n}' +
                '\n\n' +
                t('新格式（支持条件判断与json自定义）：') +
                '\n{\n  "operations": [\n    {\n      "path": "temperature",\n      "mode": "set",\n      "value": 0.7,\n      "conditions": [\n        {\n          "path": "model",\n          "mode": "prefix",\n          "value": "gpt"\n        }\n      ]\n    }\n  ]\n}'
              }
              autosize
              showClear
              onChange={(value) => handleInputChange('param_override', value)}
              extraText={
                <div className='flex gap-2 flex-wrap'>
                  <Text
                    className='!text-semi-color-primary cursor-pointer'
                    onClick={() =>
                      handleInputChange(
                        'param_override',
                        JSON.stringify({ temperature: 0 }, null, 2),
                      )
                    }
                  >
                    {t('旧格式模板')}
                  </Text>
                  <Text
                    className='!text-semi-color-primary cursor-pointer'
                    onClick={() =>
                      handleInputChange(
                        'param_override',
                        JSON.stringify(
                          {
                            operations: [
                              {
                                path: 'temperature',
                                mode: 'set',
                                value: 0.7,
                                conditions: [
                                  {
                                    path: 'model',
                                    mode: 'prefix',
                                    value: 'gpt',
                                  },
                                ],
                                logic: 'AND',
                              },
                            ],
                          },
                          null,
                          2,
                        ),
                      )
                    }
                  >
                    {t('新格式模板')}
                  </Text>
                  <Text
                    className='!text-semi-color-primary cursor-pointer'
                    onClick={() => handleInputChange('param_override', null)}
                  >
                    {t('不更改')}
                  </Text>
                </div>
              }
            />

            <Form.TextArea
              field='header_override'
              label={t('请求头覆盖')}
              placeholder={
                t('此项可选，用于覆盖请求头参数') +
                '\n' +
                t('格式示例：') +
                '\n{\n  "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36 Edg/139.0.0.0",\n  "Authorization": "Bearer {api_key}"\n}'
              }
              autosize
              showClear
              onChange={(value) => handleInputChange('header_override', value)}
              extraText={
                <div className='flex flex-col gap-1'>
                  <div className='flex gap-2 flex-wrap items-center'>
                    <Text
                      className='!text-semi-color-primary cursor-pointer'
                      onClick={() =>
                        handleInputChange(
                          'header_override',
                          JSON.stringify(
                            {
                              'User-Agent':
                                'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36 Edg/139.0.0.0',
                              Authorization: 'Bearer {api_key}',
                            },
                            null,
                            2,
                          ),
                        )
                      }
                    >
                      {t('填入模板')}
                    </Text>
                    <Text
                      className='!text-semi-color-primary cursor-pointer'
                      onClick={() => handleInputChange('header_override', null)}
                    >
                      {t('不更改')}
                    </Text>
                  </div>
                  <div>
                    <Text type='tertiary' size='small'>
                      {t('支持变量：')}
                    </Text>
                    <div className='text-xs text-tertiary ml-2'>
                      <div>
                        {t('渠道密钥')}: {'{api_key}'}
                      </div>
                    </div>
                  </div>
                </div>
              }
            />

            <Form.Select
              field='client_restriction_mode'
              label={t('客户端限制')}
              placeholder={t('不更改')}
              optionList={[
                { label: t('不限制'), value: '' },
                { label: t('仅允许（白名单）'), value: 'allowlist' },
                { label: t('禁止（黑名单）'), value: 'blocklist' },
              ]}
              onChange={(value) =>
                handleInputChange('client_restriction_mode', value)
              }
              showClear
              extraText={t(
                '限制哪些客户端工具可以使用该标签下的渠道，留空则不更改',
              )}
            />

            {inputs.client_restriction_mode !== null &&
              inputs.client_restriction_mode !== undefined &&
              inputs.client_restriction_mode !== '' && (
                <Form.Select
                  field='client_restriction_clients'
                  label={t('客户端列表')}
                  placeholder={t('选择客户端工具')}
                  multiple
                  filter
                  optionList={[
                    { label: 'Claude Code CLI', value: 'claude-code' },
                    { label: 'Codex CLI', value: 'codex-cli' },
                    { label: 'Gemini CLI', value: 'gemini-cli' },
                    { label: 'Droid CLI', value: 'droid-cli' },
                    { label: 'Aider', value: 'aider' },
                    { label: 'Cursor', value: 'cursor' },
                    { label: 'Windsurf', value: 'windsurf' },
                    { label: 'Cline', value: 'cline' },
                    { label: 'Roo Code', value: 'roo-code' },
                    { label: 'Continue', value: 'continue' },
                    { label: 'Trae', value: 'trae' },
                    { label: 'Zed', value: 'zed' },
                    { label: 'JetBrains AI', value: 'jetbrains' },
                    { label: 'Augment', value: 'augment' },
                    { label: 'Cherry Studio', value: 'cherry-studio' },
                    { label: 'ChatBox', value: 'chatbox' },
                    { label: 'NextChat', value: 'nextchat' },
                    { label: 'LobeChat', value: 'lobechat' },
                    { label: 'Open WebUI', value: 'open-webui' },
                    { label: 'LibreChat', value: 'librechat' },
                    { label: 'TypingMind', value: 'typingmind' },
                    { label: 'OpenCat', value: 'opencat' },
                    { label: 'BotGem', value: 'botgem' },
                    { label: 'Jan', value: 'jan' },
                    { label: t('API 直连'), value: 'api-direct' },
                  ]}
                  style={{ width: '100%' }}
                  onChange={(value) =>
                    handleInputChange('client_restriction_clients', value)
                  }
                />
              )}
          </div>
        </div>
      </details>
    </Card>
  );
}
