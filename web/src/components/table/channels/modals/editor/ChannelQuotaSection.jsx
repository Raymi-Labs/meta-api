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
  Banner,
  Button,
  Card,
  Col,
  Form,
  Progress,
  Row,
  Tag,
} from '@douyinfe/semi-ui';
import { IconCalendar } from '@douyinfe/semi-icons';
import { renderCurrencyQuota } from '../../../../../helpers/quota';

export default function ChannelQuotaSection({
  setQuotaSettingsOpen,
  quotaSummary,
  quotaSettingsOpen,
  Text,
  formatUnixTime,
  handleInputChange,
  inheritedTagPolicy,
  inputs,
  isEdit,
  quotaUsage,
  setQuotaUsageRefreshTick,
  t,
}) {
  return (
    <Card className='channel-editor-card mb-6'>
      <details
        className='channel-editor-disclosure'
        open={quotaSettingsOpen}
        onToggle={(event) => setQuotaSettingsOpen(event.currentTarget.open)}
      >
        <summary className='channel-editor-disclosure-summary'>
          <span className='channel-editor-section-icon'>
            <IconCalendar size={16} />
          </span>
          <span className='channel-editor-disclosure-label'>
            {t('周期配额限制')}
            <span className='channel-editor-disclosure-description'></span>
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
            extraText={t(
              '开启后将忽略所属标签的共享池配额；关闭则继承所属标签的策略（若有）',
            )}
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

          {!inputs.quota_policy_enabled && inheritedTagPolicy?.enabled && (
            <Banner
              type='info'
              closeIcon={null}
              className='!rounded-lg mt-4'
              description={t(
                '将继承标签 「{{tag}}」 的共享池配额：周期 {{period}}，金额上限 {{quota}}，次数上限 {{count}}',
                {
                  tag: (inputs.tag || '').trim(),
                  period:
                    inheritedTagPolicy.period === 'day'
                      ? t('日')
                      : inheritedTagPolicy.period === 'week'
                        ? t('周')
                        : t('月'),
                  quota:
                    Number(inheritedTagPolicy.quota_limit) > 0
                      ? renderCurrencyQuota(
                          Number(inheritedTagPolicy.quota_limit),
                        )
                      : t('无限'),
                  count:
                    Number(inheritedTagPolicy.count_limit) > 0
                      ? inheritedTagPolicy.count_limit
                      : t('无限'),
                },
              )}
            />
          )}

          {isEdit && quotaUsage && (
            <div className='mt-4 p-3 rounded-xl bg-semi-color-fill-0'>
              <div className='flex items-center justify-between mb-2'>
                <Text className='text-sm font-medium'>
                  {t('当前周期用量')}
                  {quotaUsage.scope === 'tag' && (
                    <Tag
                      size='small'
                      color='blue'
                      shape='circle'
                      className='ml-2'
                    >
                      {t('标签共享池')}
                    </Tag>
                  )}
                </Text>
                <Button
                  size='small'
                  theme='borderless'
                  onClick={() => setQuotaUsageRefreshTick((tick) => tick + 1)}
                >
                  {t('刷新')}
                </Button>
              </div>
              {Number(quotaUsage.quota_limit) > 0 && (
                <div className='mb-2'>
                  <div className='flex justify-between text-xs mb-1'>
                    <span>{t('周期内已用金额')}</span>
                    <span>
                      {renderCurrencyQuota(Number(quotaUsage.used_quota || 0))}{' '}
                      / {renderCurrencyQuota(Number(quotaUsage.quota_limit))}
                    </span>
                  </div>
                  <Progress
                    percent={Math.min(
                      100,
                      Math.floor(
                        (Number(quotaUsage.used_quota || 0) /
                          Math.max(1, Number(quotaUsage.quota_limit))) *
                          100,
                      ),
                    )}
                    showInfo={false}
                    size='small'
                  />
                </div>
              )}
              {Number(quotaUsage.count_limit) > 0 && (
                <div className='mb-2'>
                  <div className='flex justify-between text-xs mb-1'>
                    <span>{t('周期内已调用次数')}</span>
                    <span>
                      {Number(quotaUsage.used_count || 0)} /{' '}
                      {Number(quotaUsage.count_limit)}
                    </span>
                  </div>
                  <Progress
                    percent={Math.min(
                      100,
                      Math.floor(
                        (Number(quotaUsage.used_count || 0) /
                          Math.max(1, Number(quotaUsage.count_limit))) *
                          100,
                      ),
                    )}
                    showInfo={false}
                    size='small'
                  />
                </div>
              )}
              <div className='text-xs text-gray-500 mt-2'>
                {t('周期窗口')}: {formatUnixTime(quotaUsage.period_start)}{' '}
                {t('至')} {formatUnixTime(quotaUsage.period_end)}
              </div>
            </div>
          )}
        </div>
      </details>
    </Card>
  );
}
