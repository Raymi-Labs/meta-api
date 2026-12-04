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
import {
  CAPABILITY_MODE_OPTIONS,
  STATUS_CODE_MAPPING_EXAMPLE,
} from './channelEditorHelpers.js';
import { Button, Card, Col, Form, Row, Select, Space } from '@douyinfe/semi-ui';
import {
  IconChevronDown,
  IconChevronUp,
  IconCode,
  IconSetting,
} from '@douyinfe/semi-icons';
import JSONEditor from '../../../../common/ui/JSONEditor';
import { MODEL_FETCHABLE_CHANNEL_TYPES } from '../../../../../constants';
import { renderGroupOption, selectFilter } from '../../../../../helpers';
import { resolveTokenGroupVendor } from '../../../tokens/tokenGroupUtils';

export default function ChannelAdvancedSection({
  Text,
  advancedSettingsOpen,
  advancedSummary,
  autoBan,
  channelId,
  formApiRef,
  formatJsonField,
  formatUnixTime,
  groupVendor,
  groupVendorOptions,
  handleChannelOtherSettingsChange,
  handleChannelSettingsChange,
  handleInputChange,
  inputs,
  isEdit,
  selectedGroupValues,
  setAutoBan,
  setGroupVendor,
  setInputs,
  setParamOverrideEditorVisible,
  t,
  toggleAdvancedSettings,
  visibleGroupOptions,
  visibleSelectedGroupValues,
}) {
  return (
    <details
      className='channel-editor-disclosure'
      open={advancedSettingsOpen}
      onToggle={(event) => toggleAdvancedSettings(event.currentTarget.open)}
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
        <Button
          size='small'
          type='tertiary'
          theme='borderless'
          icon={
            advancedSettingsOpen ? (
              <IconChevronUp size={14} />
            ) : (
              <IconChevronDown size={14} />
            )
          }
          onClick={(event) => {
            event.preventDefault();
            event.stopPropagation();
            toggleAdvancedSettings(!advancedSettingsOpen);
          }}
        >
          {advancedSettingsOpen ? t('收起') : t('展开')}
        </Button>
      </summary>
      <div className='channel-editor-disclosure-content'>
        <Card className='channel-editor-card mb-6'>
          <Form.Input
            field='tag'
            label={t('渠道标签')}
            placeholder={t('渠道标签')}
            showClear
            onChange={(value) => handleInputChange('tag', value)}
          />
          <Form.TextArea
            field='remark'
            label={t('备注')}
            placeholder={t('请输入备注（仅管理员可见）')}
            maxLength={255}
            showClear
            onChange={(value) => handleInputChange('remark', value)}
          />

          <Row gutter={12}>
            <Col span={12}>
              <Form.InputNumber
                field='priority'
                label={t('渠道优先级')}
                placeholder={t('渠道优先级')}
                min={0}
                onNumberChange={(value) => handleInputChange('priority', value)}
                style={{ width: '100%' }}
              />
            </Col>
            <Col span={12}>
              <Form.InputNumber
                field='weight'
                label={t('渠道权重')}
                placeholder={t('渠道权重')}
                min={0}
                onNumberChange={(value) => handleInputChange('weight', value)}
                style={{ width: '100%' }}
              />
            </Col>
          </Row>

          <Form.Switch
            field='auto_ban'
            label={t('是否自动禁用')}
            checkedText={t('开')}
            uncheckedText={t('关')}
            onChange={(value) => {
              setAutoBan(value);
              handleInputChange('auto_ban', value);
            }}
            extraText={t('仅当自动禁用开启时有效，关闭后不会自动禁用该渠道')}
            initValue={autoBan}
          />

          {MODEL_FETCHABLE_CHANNEL_TYPES.has(inputs.type) && (
            <>
              <Form.Switch
                field='upstream_model_update_check_enabled'
                label={t('是否检测上游模型更新')}
                checkedText={t('开')}
                uncheckedText={t('关')}
                onChange={(value) =>
                  handleChannelOtherSettingsChange(
                    'upstream_model_update_check_enabled',
                    value,
                  )
                }
                extraText={t('开启后由后端定时任务检测该渠道上游模型变化')}
              />

              <Form.Switch
                field='upstream_model_update_auto_sync_enabled'
                label={t('是否自动同步上游模型更新')}
                checkedText={t('开')}
                uncheckedText={t('关')}
                disabled={!inputs.upstream_model_update_check_enabled}
                onChange={(value) =>
                  handleChannelOtherSettingsChange(
                    'upstream_model_update_auto_sync_enabled',
                    value,
                  )
                }
                extraText={t('开启后检测到新增模型会自动加入当前渠道模型列表')}
              />

              <div className='text-xs text-gray-500 mb-2'>
                {t('上次检测时间')}:{' '}
                {formatUnixTime(inputs.upstream_model_update_last_check_time)}
              </div>

              <Form.Input
                field='upstream_model_update_ignored_models'
                label={t('已忽略模型')}
                placeholder={t(
                  '例如：gpt-4.1-nano,regex:^claude-.*$,regex:^sora-.*$',
                )}
                onChange={(value) =>
                  handleInputChange(
                    'upstream_model_update_ignored_models',
                    value,
                  )
                }
                extraText={t('支持精确匹配；使用 regex: 开头可按正则匹配。')}
                showClear
              />

              <div className='text-xs text-gray-500 mb-3 break-all'>
                {t('待加入模型')}:{' '}
                {Array.isArray(
                  inputs.upstream_model_update_last_detected_models,
                ) &&
                inputs.upstream_model_update_last_detected_models.length > 0
                  ? inputs.upstream_model_update_last_detected_models
                      .map((model) => String(model || '').trim())
                      .filter(Boolean)
                      .join(', ')
                  : t('暂无')}
              </div>
            </>
          )}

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
            onChange={(value) => handleInputChange('param_override', value)}
            extraText={
              <div className='flex flex-col gap-2'>
                <div className='flex gap-2 flex-wrap items-center'>
                  <Button
                    size='small'
                    type='primary'
                    icon={<IconCode size={14} />}
                    onClick={() => setParamOverrideEditorVisible(true)}
                  >
                    {t('可视化编辑')}
                  </Button>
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
                    onClick={() => formatJsonField('param_override')}
                  >
                    {t('格式化')}
                  </Text>
                </div>
                <Text type='tertiary' size='small'>
                  {t(
                    '默认推荐使用可视化编辑；下方原始 JSON 输入可作为回退方式。',
                  )}
                </Text>
              </div>
            }
            showClear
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
                            '*': true,
                            're:^X-Trace-.*$': true,
                            'X-Foo': '{client_header:X-Foo}',
                            Authorization: 'Bearer {api_key}',
                            'User-Agent':
                              'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36 Edg/139.0.0.0',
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
                    onClick={() =>
                      handleInputChange(
                        'header_override',
                        JSON.stringify(
                          {
                            '*': true,
                          },
                          null,
                          2,
                        ),
                      )
                    }
                  >
                    {t('填入透传模版')}
                  </Text>
                  <Text
                    className='!text-semi-color-primary cursor-pointer'
                    onClick={() => formatJsonField('header_override')}
                  >
                    {t('格式化')}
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
            showClear
          />

          <JSONEditor
            key={`status_code_mapping-${isEdit ? channelId : 'new'}`}
            field='status_code_mapping'
            label={t('状态码复写')}
            placeholder={
              t(
                '此项可选，用于复写返回的状态码，仅影响本地判断，不修改返回到上游的状态码，比如将claude渠道的400错误复写为500（用于重试），请勿滥用该功能，例如：',
              ) +
              '\n' +
              JSON.stringify(STATUS_CODE_MAPPING_EXAMPLE, null, 2)
            }
            value={inputs.status_code_mapping || ''}
            onChange={(value) =>
              handleInputChange('status_code_mapping', value)
            }
            template={STATUS_CODE_MAPPING_EXAMPLE}
            templateLabel={t('填入模板')}
            editorType='keyValue'
            formApi={formApiRef.current}
            extraText={t('键为原状态码，值为要复写的状态码，仅影响本地判断')}
          />

          {/* 字段透传控制 - OpenAI 渠道 */}
          {inputs.type === 1 && (
            <>
              <div className='mt-4 mb-2 text-sm font-medium text-gray-700'>
                {t('字段透传控制')}
              </div>

              <Form.Select
                field='chat_stream_options_mode'
                label={t('Chat stream_options 支持')}
                optionList={CAPABILITY_MODE_OPTIONS}
                value={inputs.chat_stream_options_mode || 'inherit'}
                onChange={(value) =>
                  handleChannelOtherSettingsChange(
                    'chat_stream_options_mode',
                    value,
                  )
                }
                extraText={t(
                  '控制 chat/completions 请求是否允许保留或自动补全 stream_options。第三方 OpenAI 兼容上游不完整时，建议保持继承或强制关闭。',
                )}
              />

              <Form.Select
                field='responses_api_mode'
                label={t('Responses API 支持')}
                optionList={CAPABILITY_MODE_OPTIONS}
                value={inputs.responses_api_mode || 'inherit'}
                onChange={(value) =>
                  handleChannelOtherSettingsChange('responses_api_mode', value)
                }
                extraText={t(
                  '控制该渠道是否允许 chat -> responses 桥接以及直接走 /v1/responses。未知兼容站建议保持继承或强制关闭。',
                )}
              />

              <Form.Select
                field='chat_completions_to_responses_mode'
                label={t('Chat 转 Responses 桥接')}
                optionList={CAPABILITY_MODE_OPTIONS}
                value={inputs.chat_completions_to_responses_mode || 'inherit'}
                onChange={(value) =>
                  handleChannelSettingsChange(
                    'chat_completions_to_responses_mode',
                    value,
                  )
                }
                extraText={t(
                  '控制 /v1/chat/completions 请求是否自动桥接到 /v1/responses。上游只支持 Chat Completions 时请强制关闭。',
                )}
              />

              <Form.Select
                field='responses_stream_options_mode'
                label={t('Responses stream_options 支持')}
                optionList={CAPABILITY_MODE_OPTIONS}
                value={inputs.responses_stream_options_mode || 'inherit'}
                onChange={(value) =>
                  handleChannelOtherSettingsChange(
                    'responses_stream_options_mode',
                    value,
                  )
                }
                extraText={t(
                  '控制 /v1/responses 的 stream_options 是否允许保留。若上游会报 Unsupported parameter: stream_options，可强制关闭。',
                )}
              />

              <Form.Switch
                field='allow_service_tier'
                label={t('允许 service_tier 透传')}
                checkedText={t('开')}
                uncheckedText={t('关')}
                onChange={(value) =>
                  handleChannelOtherSettingsChange('allow_service_tier', value)
                }
                extraText={t(
                  'service_tier 字段用于指定服务层级，允许透传可能导致实际计费高于预期。默认关闭以避免额外费用',
                )}
              />

              <Form.TextArea
                field='paid_service_tiers_json'
                label={t('按模型开放加速档位')}
                placeholder={'{"gpt-6-astra":["priority","ultrafast"]}'}
                autosize={{ minRows: 2, maxRows: 6 }}
                onChange={(value) =>
                  setInputs((prev) => ({
                    ...prev,
                    paid_service_tiers_json: value,
                  }))
                }
                extraText={t(
                  'priority按2倍、ultrafast按6倍计费；仅填写本渠道已验证支持的模型。',
                )}
              />
              <Form.Switch
                field='disable_store'
                label={t('禁用 store 透传')}
                checkedText={t('开')}
                uncheckedText={t('关')}
                onChange={(value) =>
                  handleChannelOtherSettingsChange('disable_store', value)
                }
                extraText={t(
                  'store 字段用于授权 OpenAI 存储请求数据以评估和优化产品。默认关闭，开启后可能导致 Codex 无法正常使用',
                )}
              />

              <Form.Switch
                field='allow_safety_identifier'
                label={t('允许 safety_identifier 透传')}
                checkedText={t('开')}
                uncheckedText={t('关')}
                onChange={(value) =>
                  handleChannelOtherSettingsChange(
                    'allow_safety_identifier',
                    value,
                  )
                }
                extraText={t(
                  'safety_identifier 字段用于帮助 OpenAI 识别可能违反使用政策的应用程序用户。默认关闭以保护用户隐私',
                )}
              />

              <Form.Switch
                field='allow_include_obfuscation'
                label={t('允许 stream_options.include_obfuscation 透传')}
                checkedText={t('开')}
                uncheckedText={t('关')}
                onChange={(value) =>
                  handleChannelOtherSettingsChange(
                    'allow_include_obfuscation',
                    value,
                  )
                }
                extraText={t(
                  'include_obfuscation 用于控制 Responses 流混淆字段。默认关闭以避免客户端关闭该安全保护',
                )}
              />
            </>
          )}

          {/* 字段透传控制 - Claude 渠道 */}
          {inputs.type === 14 && (
            <>
              <div className='mt-4 mb-2 text-sm font-medium text-gray-700'>
                {t('字段透传控制')}
              </div>

              <Form.Select
                field='chat_stream_options_mode'
                label={t('Chat stream_options 支持')}
                optionList={CAPABILITY_MODE_OPTIONS}
                value={inputs.chat_stream_options_mode || 'inherit'}
                onChange={(value) =>
                  handleChannelOtherSettingsChange(
                    'chat_stream_options_mode',
                    value,
                  )
                }
                extraText={t(
                  '控制桥接到 OpenAI chat 兼容格式时是否允许保留或自动补全 stream_options。',
                )}
              />

              <Form.Select
                field='responses_api_mode'
                label={t('Responses API 支持')}
                optionList={CAPABILITY_MODE_OPTIONS}
                value={inputs.responses_api_mode || 'inherit'}
                onChange={(value) =>
                  handleChannelOtherSettingsChange('responses_api_mode', value)
                }
                extraText={t(
                  '控制 chat -> responses 桥接是否启用。若上游不支持 /v1/responses，可强制关闭。',
                )}
              />

              <Form.Select
                field='chat_completions_to_responses_mode'
                label={t('Chat 转 Responses 桥接')}
                optionList={CAPABILITY_MODE_OPTIONS}
                value={inputs.chat_completions_to_responses_mode || 'inherit'}
                onChange={(value) =>
                  handleChannelSettingsChange(
                    'chat_completions_to_responses_mode',
                    value,
                  )
                }
                extraText={t(
                  '控制 /v1/chat/completions 请求是否自动桥接到 /v1/responses。上游只支持 Chat Completions 时请强制关闭。',
                )}
              />

              <Form.Select
                field='responses_stream_options_mode'
                label={t('Responses stream_options 支持')}
                optionList={CAPABILITY_MODE_OPTIONS}
                value={inputs.responses_stream_options_mode || 'inherit'}
                onChange={(value) =>
                  handleChannelOtherSettingsChange(
                    'responses_stream_options_mode',
                    value,
                  )
                }
                extraText={t(
                  '控制桥接到 /v1/responses 时是否允许保留 stream_options。',
                )}
              />

              <Form.Switch
                field='allow_service_tier'
                label={t('允许 service_tier 透传')}
                checkedText={t('开')}
                uncheckedText={t('关')}
                onChange={(value) =>
                  handleChannelOtherSettingsChange('allow_service_tier', value)
                }
                extraText={t(
                  'service_tier 字段用于指定服务层级，允许透传可能导致实际计费高于预期。默认关闭以避免额外费用',
                )}
              />

              <Form.Switch
                field='allow_inference_geo'
                label={t('允许 inference_geo 透传')}
                checkedText={t('开')}
                uncheckedText={t('关')}
                onChange={(value) =>
                  handleChannelOtherSettingsChange('allow_inference_geo', value)
                }
                extraText={t(
                  'inference_geo 字段用于控制 Claude 数据驻留推理区域。默认关闭以避免未经授权透传地域信息',
                )}
              />
            </>
          )}
        </Card>
      </div>
    </details>
  );
}
