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
  Button,
  DatePicker,
  Space,
  Typography,
  Form,
  Col,
  Row,
  withField,
} from '@douyinfe/semi-ui';
import { IconCreditCard } from '@douyinfe/semi-icons';

// Keep -1 in the form and API. Passing it to DatePicker selects the Unix epoch.
const ExpiryField = withField(function ExpiryPicker({ value, ...props }) {
  return <DatePicker {...props} value={value === -1 ? null : value} />;
});

export default function TokenQuotaExpirySection({
  quotaSectionRef,
  t,
  tokenMode,
  values,
  isSellableToken,
  switchTokenMode,
  setExpiredTime,
  isEdit,
}) {
  const { Text } = Typography;
  return (
    <details className='token-editor__section' ref={quotaSectionRef}>
      <summary>
        {t('额度与有效期')}
        <span>
          {tokenMode === 'package' ? t('套餐令牌') + ' · ' : ''}
          {values.unlimited_quota
            ? t('无限额度')
            : String(values.remain_amount ?? 0) + ' USD'}{' '}
          ·{' '}
          {values.expired_time === -1
            ? t('永不过期')
            : String(values.expired_time || '')}
        </span>
      </summary>
      {!isSellableToken && values.payer !== 'enterprise' && (
        <div className='token-editor__block'>
          <div className='flex items-center mb-2'>
            <span className='token-editor__icon'>
              <IconCreditCard size={16} />
            </span>
            <div>
              <Text className='text-lg font-medium'>{t('创建模式')}</Text>
              <div className='text-xs text-[var(--semi-color-text-2)]'>
                {t('标准令牌保持现有体验；套餐令牌可按周期配置额度')}
              </div>
            </div>
          </div>
          <Space wrap>
            <Button
              type={tokenMode === 'standard' ? 'primary' : 'tertiary'}
              theme={tokenMode === 'standard' ? 'solid' : 'light'}
              onClick={() => switchTokenMode('standard')}
            >
              {t('标准令牌')}
            </Button>
            <Button
              type={tokenMode === 'package' ? 'primary' : 'tertiary'}
              theme={tokenMode === 'package' ? 'solid' : 'light'}
              onClick={() => switchTokenMode('package')}
            >
              {t('套餐令牌')}
            </Button>
          </Space>
        </div>
      )}

      <div className='token-editor__block'>
        <Row gutter={12}>
          {!isSellableToken && (
            <>
              <Col xs={24} sm={24} md={24} lg={10} xl={10}>
                <ExpiryField
                  field='expired_time'
                  label={t('过期时间')}
                  type='dateTime'
                  dropdownClassName='token-editor__expiry-popup'
                  placeholder={
                    values.expired_time === -1
                      ? t('永不过期')
                      : t('请选择过期时间')
                  }
                  rules={[
                    {
                      required: true,
                      message: t('请选择过期时间'),
                    },
                    {
                      validator: (rule, value) => {
                        // 允许 -1 表示永不过期，空值交给必填校验处理。
                        if (value === -1 || !value) return Promise.resolve();
                        const time = Date.parse(value);
                        if (isNaN(time)) {
                          return Promise.reject(t('过期时间格式错误！'));
                        }
                        if (time <= Date.now()) {
                          return Promise.reject(
                            t('过期时间不能早于当前时间！'),
                          );
                        }
                        return Promise.resolve();
                      },
                    },
                  ]}
                  showClear
                  style={{ width: '100%' }}
                />
              </Col>
              <Col xs={24} sm={24} md={24} lg={14} xl={14}>
                <Form.Slot label={t('过期时间快捷设置')}>
                  <Space wrap>
                    <Button
                      theme='light'
                      type='primary'
                      onClick={() => setExpiredTime(0, 0, 0, 0)}
                    >
                      {t('永不过期')}
                    </Button>
                    <Button
                      theme='light'
                      type='tertiary'
                      onClick={() => setExpiredTime(1, 0, 0, 0)}
                    >
                      {t('一个月')}
                    </Button>
                    <Button
                      theme='light'
                      type='tertiary'
                      onClick={() => setExpiredTime(0, 1, 0, 0)}
                    >
                      {t('一天')}
                    </Button>
                    <Button
                      theme='light'
                      type='tertiary'
                      onClick={() => setExpiredTime(0, 0, 1, 0)}
                    >
                      {t('一小时')}
                    </Button>
                  </Space>
                </Form.Slot>
              </Col>
              {!isEdit && (
                <Col span={24}>
                  <Form.InputNumber
                    field='tokenCount'
                    label={t('新建数量')}
                    min={1}
                    extraText={t('批量创建时会在名称后自动添加随机后缀')}
                    rules={[
                      {
                        required: true,
                        message: t('请输入新建数量'),
                      },
                    ]}
                    style={{ width: '100%' }}
                  />
                </Col>
              )}
            </>
          )}
        </Row>
      </div>
      {/* 额度设置 */}
      {values.payer === 'enterprise' ? (
        <div className='token-editor__block'>
          <Row gutter={12}>
            <Col span={24}>
              <Form.InputNumber
                field='enterprise_limit_amount'
                label={t('令牌额度上限 (USD)')}
                prefix='$'
                min={0}
                precision={2}
                extraText={t('0 表示不单独限制，只受成员额度约束')}
                style={{ width: '100%' }}
              />
            </Col>
          </Row>
        </div>
      ) : (
        <div className='token-editor__block'>
          <div className='flex items-center mb-2'>
            <span className='token-editor__icon'>
              <IconCreditCard size={16} />
            </span>
            <div>
              <Text className='text-lg font-medium'>{t('额度设置')}</Text>
              <div className='text-xs text-[var(--semi-color-text-2)]'>
                {t('设置令牌可用额度和数量')}
              </div>
            </div>
          </div>
          <Row gutter={12}>
            <Col span={24}>
              <Form.InputNumber
                field='remain_amount'
                label={t('总额度金额 (USD)')}
                placeholder={t('例如 500（USD）')}
                prefix='$'
                min={0}
                precision={2}
                disabled={values.unlimited_quota}
                rules={
                  values.unlimited_quota
                    ? []
                    : [
                        {
                          required: true,
                          message: t('请输入总额度金额（USD）'),
                        },
                      ]
                }
                extraText={t('按 USD 输入，仅用于换算，实际保存的是额度')}
                style={{ width: '100%' }}
              />
            </Col>
            <Col span={24}>
              <Form.Switch
                field='unlimited_quota'
                label={t('无限额度')}
                size='default'
                extraText={t(
                  '令牌的额度仅用于限制令牌本身的最大额度使用量，实际的使用受到账户的剩余额度限制',
                )}
              />
            </Col>
          </Row>
        </div>
      )}

      {tokenMode === 'package' && values.payer !== 'enterprise' && (
        <div className='token-editor__block'>
          <div className='flex items-center mb-2'>
            <span className='token-editor__icon'>
              <IconCreditCard size={16} />
            </span>
            <div>
              <Text className='text-lg font-medium'>{t('套餐配置')}</Text>
              <div className='text-xs text-[var(--semi-color-text-2)]'>
                {t('仅设置周期和每周期额度，计费规则保持不变')}
              </div>
            </div>
          </div>
          <Row gutter={12}>
            <Col span={24}>
              <Form.Select
                field='package_period'
                label={t('套餐周期')}
                optionList={[
                  { label: t('每小时'), value: 'hourly' },
                  { label: t('每日'), value: 'daily' },
                  { label: t('每周'), value: 'weekly' },
                  { label: t('每月'), value: 'monthly' },
                  { label: t('自定义'), value: 'custom' },
                ]}
                style={{ width: '100%' }}
              />
            </Col>
            <Col
              span={24}
              style={{
                display: values.package_period === 'custom' ? 'none' : 'block',
              }}
            >
              <Form.Select
                field='package_period_mode'
                label={t('周期模式')}
                optionList={[
                  { label: t('相对周期'), value: 'relative' },
                  { label: t('自然周期'), value: 'natural' },
                ]}
                extraText={
                  values.package_period_mode === 'natural'
                    ? t('每日/每周一/每月1号 00:00 重置')
                    : t('从激活时间起按固定间隔重置')
                }
                style={{ width: '100%' }}
              />
            </Col>
            <Col span={24}>
              <Form.InputNumber
                field='package_limit_amount'
                label={t('周期金额 (USD)')}
                placeholder={t('例如 10（USD）')}
                prefix='$'
                min={0}
                precision={2}
                style={{ width: '100%' }}
                rules={[
                  {
                    required: true,
                    message: t('请输入周期金额（USD）'),
                  },
                ]}
              />
            </Col>
            <Col
              span={24}
              style={{
                display: values.package_period === 'custom' ? 'block' : 'none',
              }}
            >
              <Form.InputNumber
                field='package_custom_seconds'
                label={t('自定义周期秒数')}
                min={1}
                extraText={t('例如 86400 表示每天重置')}
                style={{ width: '100%' }}
              />
            </Col>
          </Row>
        </div>
      )}
    </details>
  );
}
