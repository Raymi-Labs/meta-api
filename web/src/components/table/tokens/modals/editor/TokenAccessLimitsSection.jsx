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
import { selectFilter } from '../../../../../helpers';
import { Typography, Form, Col, Row } from '@douyinfe/semi-ui';
import { IconLink } from '@douyinfe/semi-icons';
import TokenRoutingEditor from '../../TokenRoutingEditor';
import { readTokenRouting } from '../../tokenRouting';
import { hasAccessLimits } from './tokenEditorHelpers';
import TokenChannelLimitsField from './TokenChannelLimitsField';

export default function TokenAccessLimitsSection({
  advancedSectionRef,
  t,
  values,
  models,
  selectableGroups,
  modelGroups,
  groupsLoading,
  healthPending,
  groupsError,
  formApiRef,
  isAdminUser,
  channelLimitTagMode,
  updateChannelLimitTagMode,
  sanitizeChannelLimits,
  getStoredChannelLimitValues,
  channelOptions,
  channelTagGroups,
  getChannelTagSelectionCount,
  applyChannelLimitValues,
  removeChannelLimitValues,
  toggleChannelTagGroup,
  getChannelTagSummary,
  toggleSingleChannelLimit,
}) {
  const { Text } = Typography;
  return (
    <details className='token-editor__section' ref={advancedSectionRef}>
      <summary>
        {t('高级设置')}
        <span>
          {hasAccessLimits(values) ? t('已设置访问限制') : t('未设置额外限制')}
        </span>
      </summary>
      {/* 访问限制 */}
      <div className='token-editor__block'>
        <div className='flex items-center mb-2'>
          <span className='token-editor__icon'>
            <IconLink size={16} />
          </span>
          <div>
            <Text className='text-lg font-medium'>{t('访问限制')}</Text>
            <div className='text-xs text-[var(--semi-color-text-2)]'>
              {t('设置令牌的访问限制')}
            </div>
          </div>
        </div>
        <Row gutter={12}>
          <Col span={24}>
            <Form.Select
              field='model_limits'
              label={t('模型限制列表')}
              placeholder={t('请选择该令牌支持的模型，留空支持所有模型')}
              multiple
              optionList={models}
              extraText={t(
                '留空允许所选分组内全部模型；选择多个模型后可分别指定分组。',
              )}
              filter={selectFilter}
              autoClearSearchValue={false}
              searchPosition='dropdown'
              showClear
              style={{ width: '100%' }}
            />
            {/* Two or more groups chosen in the picker turn this on. */}
            <Form.Switch
              field='routing_enabled'
              noLabel
              fieldStyle={{ display: 'none' }}
            />
            <Form.Input
              field='routing_config'
              noLabel
              fieldStyle={{ display: 'none' }}
            />
            {values.routing_enabled && (
              <TokenRoutingEditor
                showGroupSelect={false}
                value={values.routing_config}
                groups={selectableGroups(values)}
                models={values.model_limits || []}
                modelGroups={modelGroups}
                disabled={groupsLoading || healthPending || groupsError}
                onChange={(raw) => {
                  formApiRef.current?.setValue('routing_config', raw);
                  formApiRef.current?.setValue(
                    'group',
                    readTokenRouting(raw).groups[0] || '',
                  );
                }}
              />
            )}
          </Col>
          <Col
            span={24}
            style={{
              display: values.routing_enabled ? 'none' : 'block',
            }}
          >
            <div
              style={{
                display: values.group === 'auto' ? 'block' : 'none',
              }}
            >
              <Form.Switch
                field='cross_group_retry'
                label={t('跨分组重试')}
                extraText={t(
                  '开启后，当前分组渠道失败时会按顺序尝试下一个分组的渠道',
                )}
              />
            </div>
          </Col>
          {isAdminUser && values.payer !== 'enterprise' && (
            <TokenChannelLimitsField
              t={t}
              channelLimitTagMode={channelLimitTagMode}
              updateChannelLimitTagMode={updateChannelLimitTagMode}
              sanitizeChannelLimits={sanitizeChannelLimits}
              getStoredChannelLimitValues={getStoredChannelLimitValues}
              channelOptions={channelOptions}
              channelTagGroups={channelTagGroups}
              getChannelTagSelectionCount={getChannelTagSelectionCount}
              applyChannelLimitValues={applyChannelLimitValues}
              removeChannelLimitValues={removeChannelLimitValues}
              toggleChannelTagGroup={toggleChannelTagGroup}
              getChannelTagSummary={getChannelTagSummary}
              toggleSingleChannelLimit={toggleSingleChannelLimit}
            />
          )}
          <Col span={24}>
            <Form.TextArea
              field='allow_ips'
              label={t('IP白名单（支持CIDR表达式）')}
              placeholder={t('允许的IP，一行一个，不填写则不限制')}
              autosize
              rows={1}
              extraText={t(
                '请勿过度信任此功能，IP可能被伪造，请配合nginx和cdn等网关使用',
              )}
              showClear
              style={{ width: '100%' }}
            />
          </Col>
          <Col xs={24} sm={8}>
            <Form.InputNumber
              field='max_concurrency'
              label={t('并发上限')}
              min={0}
              style={{ width: '100%' }}
              extraText={t('0 表示不限制')}
            />
          </Col>
          <Col xs={24} sm={8}>
            <Form.InputNumber
              field='window_request_limit'
              label={t('窗口请求上限')}
              min={0}
              style={{ width: '100%' }}
              extraText={t('0 表示不限制')}
            />
          </Col>
          <Col xs={24} sm={8}>
            <Form.InputNumber
              field='window_seconds'
              label={t('窗口时长（秒）')}
              min={0}
              style={{ width: '100%' }}
              extraText={t('与窗口请求上限配合使用，0 表示不限制')}
            />
          </Col>
        </Row>
      </div>
    </details>
  );
}
