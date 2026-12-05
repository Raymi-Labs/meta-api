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
import { Card, Col, Form, Progress, Row } from '@douyinfe/semi-ui';
import { IconCalendar } from '@douyinfe/semi-icons';
import { renderCurrencyQuota } from '../../../../../helpers/quota';

export default function TagQuotaSection({
  setQuotaSettingsOpen,
  quotaSummary,
  quotaSettingsOpen,
  Text,
  handleInputChange,
  inputs,
  t,
  tagQuotaUsage,
}) {
  return (
    <Card className='channel-editor-card mb-6'>
      <details
        className='channel-editor-disclosure'
        open={quotaSettingsOpen}
        onToggle={(event) => setQuotaSettingsOpen(event.currentTarget.open)}
      >
        <summary className='channel-editor-disclosure-summary'>
          <span className='channel-editor-disclosure-label'>
            <span className='channel-editor-section-head'>
              <span className='channel-editor-section-icon' aria-hidden='true'>
                <IconCalendar size={16} />
              </span>
              {t('周期配额（标签共享池）')}
            </span>
            <span className='channel-editor-disclosure-description'>
              {t(
                '该标签下所有渠道用量之和达到上限后整组自动禁用，下个周期开始整组自动恢复。仅对未单独配置周期限额的渠道生效。',
              )}
            </span>
          </span>
          <span className='channel-editor-disclosure-count'>
            {quotaSummary}
          </span>
        </summary>
        <div className='channel-editor-disclosure-content'>
          <Form.Switch
            field='quota_policy_enabled'
            label={t('启用周期限额')}
            checkedText={t('开')}
            uncheckedText={t('关')}
            onChange={(value) =>
              handleInputChange('quota_policy_enabled', value)
            }
          />

          {inputs.quota_policy_enabled && (
            <>
              <Form.Select
                field='quota_policy_period'
                label={t('统计周期')}
                optionList={[
                  { label: t('日（每日 0 点重置）'), value: 'day' },
                  { label: t('周（每 7 天重置）'), value: 'week' },
                  { label: t('月（每月重置）'), value: 'month' },
                ]}
                onChange={(value) =>
                  handleInputChange('quota_policy_period', value)
                }
                style={{ width: '100%' }}
              />

              <Row gutter={12}>
                <Col span={12}>
                  <Form.InputNumber
                    field='quota_policy_quota_limit'
                    label={t('周期内金额上限（0=无限）')}
                    placeholder={t('按系统货币填写')}
                    min={0}
                    precision={2}
                    onNumberChange={(value) =>
                      handleInputChange('quota_policy_quota_limit', value)
                    }
                    style={{ width: '100%' }}
                  />
                </Col>
                <Col span={12}>
                  <Form.InputNumber
                    field='quota_policy_count_limit'
                    label={t('周期内调用次数上限（0=无限）')}
                    placeholder={t('每次成功请求计 1 次')}
                    min={0}
                    precision={0}
                    onNumberChange={(value) =>
                      handleInputChange('quota_policy_count_limit', value)
                    }
                    style={{ width: '100%' }}
                  />
                </Col>
              </Row>
            </>
          )}

          {tagQuotaUsage && (
            <div className='mt-4 p-3 rounded-xl bg-semi-color-fill-0'>
              <Text className='text-sm font-medium block mb-2'>
                {t('当前周期共享池用量')}
              </Text>
              {Number(tagQuotaUsage.quota_limit) > 0 && (
                <div className='mb-2'>
                  <div className='flex justify-between text-xs mb-1'>
                    <span>{t('周期内已用金额')}</span>
                    <span>
                      {renderCurrencyQuota(
                        Number(tagQuotaUsage.used_quota || 0),
                      )}{' '}
                      / {renderCurrencyQuota(Number(tagQuotaUsage.quota_limit))}
                    </span>
                  </div>
                  <Progress
                    percent={Math.min(
                      100,
                      Math.floor(
                        (Number(tagQuotaUsage.used_quota || 0) /
                          Math.max(1, Number(tagQuotaUsage.quota_limit))) *
                          100,
                      ),
                    )}
                    showInfo={false}
                    size='small'
                  />
                </div>
              )}
              {Number(tagQuotaUsage.count_limit) > 0 && (
                <div className='mb-2'>
                  <div className='flex justify-between text-xs mb-1'>
                    <span>{t('周期内已调用次数')}</span>
                    <span>
                      {Number(tagQuotaUsage.used_count || 0)} /{' '}
                      {Number(tagQuotaUsage.count_limit)}
                    </span>
                  </div>
                  <Progress
                    percent={Math.min(
                      100,
                      Math.floor(
                        (Number(tagQuotaUsage.used_count || 0) /
                          Math.max(1, Number(tagQuotaUsage.count_limit))) *
                          100,
                      ),
                    )}
                    showInfo={false}
                    size='small'
                  />
                </div>
              )}
              <div className='text-xs text-gray-500 mt-2'>
                {t('周期窗口')}:{' '}
                {tagQuotaUsage.period_start
                  ? new Date(
                      Number(tagQuotaUsage.period_start) * 1000,
                    ).toLocaleString()
                  : '-'}{' '}
                {t('至')}{' '}
                {tagQuotaUsage.period_end
                  ? new Date(
                      Number(tagQuotaUsage.period_end) * 1000,
                    ).toLocaleString()
                  : '-'}
              </div>
            </div>
          )}
        </div>
      </details>
    </Card>
  );
}
