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
import { Button, Card, Form, Tooltip } from '@douyinfe/semi-ui';
import { IconBolt, IconInfoCircle } from '@douyinfe/semi-icons';
import VMCapacityFields from '.././VMCapacityFields';
import { CAPABILITY_MODE_OPTIONS } from './channelEditorHelpers.js';

export default function ChannelExtraSection({
  setChannelExtraSettingsOpen,
  extraSummary,
  channelExtraSettingsOpen,
  channelSettings,
  crsSites,
  handleChannelOtherSettingsChange,
  handleChannelSettingsChange,
  inputs,
  t,
}) {
  return (
    <Card className='channel-editor-card mb-6'>
      <details
        className='channel-editor-disclosure'
        open={channelExtraSettingsOpen}
        onToggle={(event) =>
          setChannelExtraSettingsOpen(event.currentTarget.open)
        }
      >
        <summary className='channel-editor-disclosure-summary'>
          <span className='channel-editor-section-icon'>
            <IconBolt size={16} />
          </span>
          <span className='channel-editor-disclosure-label'>
            {t('渠道额外设置')}
            <span className='channel-editor-disclosure-description'></span>
          </span>
          <span className='channel-editor-disclosure-count'>
            {extraSummary}
          </span>
        </summary>
        <div className='channel-editor-disclosure-content'>
          {/* Header: Channel Extra Settings */}

          <Form.Switch
            field='cpa_user_identity_enabled'
            label={t('CPA 用户身份转发')}
            checkedText={t('开')}
            uncheckedText={t('关')}
            onChange={(value) =>
              handleChannelSettingsChange('cpa_user_identity_enabled', value)
            }
            extraText={t(
              '仅对可信 CPA 渠道开启，使用登录用户 ID 覆盖身份请求头，用于跨令牌识别同一用户。',
            )}
          />
          {inputs.cpa_user_identity_enabled && (
            <Form.Input
              field='cpa_instance_id'
              label={t('New API 实例标识')}
              placeholder='newapi-main'
              maxLength={64}
              onChange={(value) =>
                handleChannelSettingsChange('cpa_instance_id', value)
              }
              extraText={t(
                '同一站点的 CPA 渠道填写相同标识，不同站点不要重复；使用字母或数字开头，允许字母、数字、点、下划线和短横线，最多 64 位。',
              )}
            />
          )}

          {inputs.type === 14 && (
            <Form.Switch
              field='claude_beta_query'
              label={t('Claude 强制 beta=true')}
              checkedText={t('开')}
              uncheckedText={t('关')}
              onChange={(value) =>
                handleChannelOtherSettingsChange('claude_beta_query', value)
              }
              extraText={t(
                '开启后，该渠道请求 Claude 时将强制追加 ?beta=true（无需客户端手动传参）',
              )}
            />
          )}

          {inputs.type === 14 && (
            <Form.Switch
              field='claude_incremental_cache_enabled'
              label={t('Claude 增量缓存')}
              checkedText={t('开')}
              uncheckedText={t('关')}
              onChange={(value) =>
                handleChannelSettingsChange(
                  'claude_incremental_cache_enabled',
                  value,
                )
              }
              extraText={t(
                '仅对 OpenAI Chat Completions 转 Claude 的请求生效；每轮在最后一个用户内容块追加缓存断点，使历史缓存随对话增长。首次请求可能产生缓存创建费用',
              )}
            />
          )}

          {inputs.type === 14 && (
            <Form.Select
              field='claude_thinking_signature_heal_mode'
              label={t('Claude 思考签名自愈')}
              optionList={CAPABILITY_MODE_OPTIONS.map((option) => ({
                label: t(option.label),
                value: option.value,
              }))}
              onChange={(value) =>
                handleChannelSettingsChange(
                  'claude_thinking_signature_heal_mode',
                  value || 'inherit',
                )
              }
              extraText={t(
                '覆盖全局 Claude 思考签名自愈开关。强制关闭时遇到无效签名拒绝将直接返回上游错误，不剥离历史思考块重试；透传请求体模式下始终不生效。',
              )}
            />
          )}

          {inputs.type === 1 && (
            <Form.Switch
              field='force_format'
              label={t('强制格式化')}
              checkedText={t('开')}
              uncheckedText={t('关')}
              onChange={(value) =>
                handleChannelSettingsChange('force_format', value)
              }
              extraText={t(
                '强制将响应格式化为 OpenAI 标准格式（只适用于OpenAI渠道类型）',
              )}
            />
          )}

          <Form.Switch
            field='thinking_to_content'
            label={t('思考内容转换')}
            checkedText={t('开')}
            uncheckedText={t('关')}
            onChange={(value) =>
              handleChannelSettingsChange('thinking_to_content', value)
            }
            extraText={t(
              '将 reasoning_content 转换为 <think> 标签拼接到内容中',
            )}
          />

          <Form.Switch
            field='pass_through_body_enabled'
            label={t('透传请求体')}
            checkedText={t('开')}
            uncheckedText={t('关')}
            onChange={(value) =>
              handleChannelSettingsChange('pass_through_body_enabled', value)
            }
            extraText={t('启用请求体透传功能')}
          />

          <Form.InputNumber
            field='nonstream_response_header_timeout_sec'
            label={t('非流式响应头超时（秒）')}
            min={0}
            max={600}
            precision={0}
            onChange={(value) =>
              handleChannelSettingsChange(
                'nonstream_response_header_timeout_sec',
                value ?? 0,
              )
            }
            style={{ width: '100%' }}
            extraText={t(
              '0 为继承全局；非流式文本与视频提交生效，最长 600 秒。流式、生图和后台轮询不变，总超时及反向代理限制仍生效。',
            )}
          />
          <Form.InputNumber
            field='stream_response_header_timeout_sec'
            label={{
              text: t('流式响应头超时（秒）'),
              extra: (
                <Tooltip
                  trigger='click'
                  content={t(
                    '0 继承全局；用于流式 Chat、Responses 和 Gemini 生成请求，最长 600 秒。仅延长等待响应头，不改变正文读取和总超时。',
                  )}
                >
                  <Button
                    htmlType='button'
                    type='tertiary'
                    theme='borderless'
                    size='small'
                    icon={<IconInfoCircle />}
                    aria-label={`${t('流式响应头超时（秒）')}：${t('说明')}`}
                  />
                </Tooltip>
              ),
            }}
            min={0}
            max={600}
            precision={0}
            onChange={(value) =>
              handleChannelSettingsChange(
                'stream_response_header_timeout_sec',
                value ?? 0,
              )
            }
            style={{ width: '100%' }}
          />
          <Form.Input
            field='proxy'
            label={t('代理地址')}
            placeholder={t('例如: socks5://user:pass@host:port')}
            onChange={(value) => handleChannelSettingsChange('proxy', value)}
            showClear
            extraText={t('用于配置网络代理，支持 socks5 协议')}
          />

          <Form.InputNumber
            field='max_concurrency'
            label={t('渠道最大并发')}
            min={0}
            onChange={(value) =>
              handleChannelSettingsChange('max_concurrency', value)
            }
            style={{ width: '100%' }}
            placeholder={t('0 表示使用全局默认')}
            extraText={t(
              '该渠道的在途并发上限，0 表示使用全局默认值。需在「运营设置」开启渠道并发控制后生效；超过上限时请求会切换到其它未满渠道，全部满时进入有界等待或返回 503',
            )}
          />

          <VMCapacityFields
            value={channelSettings.upstream_capacity}
            channelType={inputs.type}
            onChange={(value) =>
              handleChannelSettingsChange('upstream_capacity', value)
            }
          />

          <Form.InputNumber
            field='rpm_limit'
            label={t('渠道每分钟请求上限')}
            min={0}
            onChange={(value) =>
              handleChannelSettingsChange('rpm_limit', value)
            }
            style={{ width: '100%' }}
            placeholder={t('0 表示使用全局默认')}
            extraText={t(
              '该渠道在 RPM 统计窗口内允许进入的请求数，0 表示使用全局默认值；全局也为 0 时不限制',
            )}
          />

          <Form.Select
            field='crs_site_id'
            label={t('绑定 CRS 站点')}
            placeholder={t('不绑定')}
            optionList={crsSites.map((site) => ({
              label: site.name || site.host,
              value: site.id,
            }))}
            showClear
            filter
            onChange={(value) => {
              const siteId = Number(value) || 0;
              handleChannelSettingsChange('crs_site_id', siteId);
              if (!siteId) {
                handleChannelSettingsChange('crs_auto_manage', false);
              }
            }}
            extraText={t('显式绑定账号池，避免按域名猜测渠道归属')}
          />

          <Form.Select
            field='crs_platform'
            label={t('CRS 账号池类型')}
            optionList={[
              { label: 'OpenAI Responses', value: 'openai-responses' },
              { label: 'OpenAI', value: 'openai' },
            ]}
            onChange={(value) =>
              handleChannelSettingsChange('crs_platform', value)
            }
          />

          <Form.Switch
            field='crs_auto_manage'
            label={t('CRS 自动禁用与恢复')}
            checkedText={t('开')}
            uncheckedText={t('关')}
            disabled={!inputs.crs_site_id}
            onChange={(value) =>
              handleChannelSettingsChange('crs_auto_manage', value)
            }
            extraText={t(
              '账号池连续两次不可用时禁用，连续两次恢复后仅恢复由 CRS 禁用的渠道',
            )}
          />

          <Form.TextArea
            field='system_prompt'
            label={t('系统提示词')}
            placeholder={t('输入系统提示词，用户的系统提示词将优先于此设置')}
            onChange={(value) =>
              handleChannelSettingsChange('system_prompt', value)
            }
            autosize
            showClear
            extraText={t(
              '用户优先：如果用户在请求中指定了系统提示词，将优先使用用户的设置',
            )}
          />
          <Form.Switch
            field='system_prompt_override'
            label={t('系统提示词拼接')}
            checkedText={t('开')}
            uncheckedText={t('关')}
            onChange={(value) =>
              handleChannelSettingsChange('system_prompt_override', value)
            }
            extraText={t(
              '如果用户请求中包含系统提示词，则使用此设置拼接到用户的系统提示词前面',
            )}
          />

          <Form.Select
            field='client_restriction_mode'
            label={t('客户端限制')}
            placeholder={t('不限制')}
            optionList={[
              { label: t('不限制'), value: '' },
              { label: t('仅允许（白名单）'), value: 'allowlist' },
              { label: t('禁止（黑名单）'), value: 'blocklist' },
            ]}
            onChange={(value) =>
              handleChannelSettingsChange('client_restriction_mode', value)
            }
            extraText={t('限制哪些客户端工具可以使用该渠道')}
          />

          {inputs.client_restriction_mode && (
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
                handleChannelSettingsChange('client_restriction_clients', value)
              }
            />
          )}
        </div>
      </details>
    </Card>
  );
}
