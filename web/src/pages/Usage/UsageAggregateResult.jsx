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
import { Card, Tag, Typography } from '@douyinfe/semi-ui';
import { KeyRound, Layers, MessageSquareText, Wallet } from 'lucide-react';
import {
  formatUsageQuota,
  formatNumber,
  getRuntimeLimitText,
  OverviewCard,
  ProgressBlock,
  ShareBreakdown,
  MetaItem,
} from './UsageSharedBlocks';

import {
  TOKEN_STATUS_MAP,
  getPercent,
  getDistribution,
  getIdentity,
} from './usageResultHelpers';

export default function UsageAggregateResult({
  t,
  renderPeriodTabs,
  aggregateSummary,
  invalidKeys,
  periodLabel,
  aggregateDistribution,
  aggregateTokenItems,
  statsLoading,
  modelShareItems,
  aggregateDetails,
}) {
  const { Title, Text } = Typography;
  return (
    <>
      <section className='usage-section'>
        <div className='usage-section-header usage-section-header--compact'>
          <div>
            <Title heading={5} className='usage-section-title'>
              {t('聚合结果')}
            </Title>
          </div>
          {renderPeriodTabs()}
        </div>

        <div className='usage-results-stack'>
          <Card className='usage-card usage-card--hero'>
            <div className='usage-card-shell'>
              <div className='usage-card-head'>
                <div className='usage-card-title-wrap'>
                  <span className='usage-card-title'>
                    <Wallet size={16} />
                    {t('聚合额度概览')}
                  </span>
                  <Tag color='blue' size='small'>
                    {formatNumber(aggregateSummary.valid_key_count)} Key
                  </Tag>
                </div>
              </div>
              <div className='usage-card-body usage-card-body--hero'>
                <div className='usage-primary-stat'>
                  <div className='usage-primary-stat__main'>
                    <div className='usage-primary-stat__eyebrow'>
                      {invalidKeys.length
                        ? `${t('无效 Key')} ${formatNumber(invalidKeys.length)}`
                        : t('全部命中')}
                    </div>
                    <div className='usage-primary-stat__title'>
                      {t('总剩余额度')}
                    </div>
                  </div>
                  <div className='usage-primary-stat__value'>
                    <span>
                      {formatUsageQuota(aggregateSummary.total_available || 0)}
                    </span>
                    <small>{t('已聚合 Key')}</small>
                  </div>
                </div>

                <div className='usage-overview-grid usage-overview-grid--compact'>
                  <OverviewCard
                    label={t('已聚合 Key')}
                    value={formatNumber(aggregateSummary.valid_key_count)}
                    sub={
                      invalidKeys.length
                        ? `${t('无效 Key')} ${formatNumber(invalidKeys.length)}`
                        : t('全部命中')
                    }
                  />
                  <OverviewCard
                    label={t('总额度')}
                    value={formatUsageQuota(
                      aggregateSummary.total_granted || 0,
                    )}
                    sub={`${t('已使用')} ${formatUsageQuota(
                      aggregateSummary.total_used || 0,
                    )}`}
                  />
                </div>

                <ProgressBlock
                  label={t('总额度使用进度')}
                  value={`${formatUsageQuota(
                    aggregateSummary.total_used || 0,
                  )} / ${formatUsageQuota(
                    aggregateSummary.total_granted || 0,
                  )}`}
                  percent={getPercent(
                    aggregateSummary.total_used,
                    aggregateSummary.total_granted,
                  )}
                  helper={`${t('已使用')} ${formatUsageQuota(
                    aggregateSummary.total_used || 0,
                  )} · ${t('剩余')} ${formatUsageQuota(
                    aggregateSummary.total_available || 0,
                  )}`}
                />

                <div className='usage-meta-grid usage-meta-grid--wide'>
                  <MetaItem
                    label={t('已聚合 Key')}
                    value={formatNumber(aggregateSummary.valid_key_count)}
                  />
                  <MetaItem
                    label={t('无效 Key')}
                    value={formatNumber(invalidKeys.length)}
                  />
                  <MetaItem
                    label={t('总额度')}
                    value={formatUsageQuota(
                      aggregateSummary.total_granted || 0,
                    )}
                  />
                  <MetaItem
                    label={t('已使用')}
                    value={formatUsageQuota(aggregateSummary.total_used || 0)}
                  />
                </div>
              </div>
            </div>
          </Card>

          <div className='usage-kpi-grid'>
            <OverviewCard
              label={`${periodLabel}${t('请求')}`}
              value={formatNumber(aggregateSummary.period_request_count)}
              sub={`${formatNumber(aggregateDistribution.total)} Token`}
            />
            <OverviewCard
              label={`${periodLabel}${t('消费')}`}
              value={formatUsageQuota(aggregateSummary.period_quota || 0)}
              sub={
                aggregateSummary.rpm > 0 || aggregateSummary.tpm > 0
                  ? `${aggregateSummary.rpm || 0} RPM / ${formatNumber(
                      aggregateSummary.tpm || 0,
                    )} TPM`
                  : t('统计返回后显示')
              }
            />
          </div>

          <div className='usage-distribution-grid'>
            <Card className='usage-card'>
              <div className='usage-card-shell'>
                <div className='usage-card-head'>
                  <div className='usage-card-title-wrap'>
                    <span className='usage-card-title'>
                      <MessageSquareText size={16} />
                      {t('Token 使用分布')}
                    </span>
                    <span className='usage-card-title__aside'>
                      {formatNumber(aggregateDistribution.total)} Token
                    </span>
                  </div>
                  <Text className='usage-card-head__description'>
                    {t('总计包含非缓存输入、输出、缓存创建与缓存读取。')}
                  </Text>
                </div>
                <div className='usage-card-body'>
                  <ShareBreakdown
                    items={aggregateTokenItems}
                    emptyText={t('暂无统计数据')}
                  />
                </div>
              </div>
            </Card>

            <Card className='usage-card usage-card--list'>
              <div className='usage-card-shell'>
                <div className='usage-card-head'>
                  <div className='usage-card-title-wrap'>
                    <span className='usage-card-title'>
                      <Layers size={16} />
                      {t('模型使用统计')}
                    </span>
                    <span className='usage-card-title__aside'>
                      {formatUsageQuota(aggregateSummary.period_quota || 0)}
                    </span>
                  </div>
                </div>
                <div className='usage-card-body usage-card-body--list'>
                  {statsLoading ? (
                    <div className='usage-placeholder'>{t('加载中')}</div>
                  ) : modelShareItems.length ? (
                    <div className='usage-model-board'>
                      <div className='usage-model-board__summary'>
                        <div className='usage-model-board__item'>
                          <span>{`${periodLabel}${t('消费')}`}</span>
                          <strong>
                            {formatUsageQuota(
                              aggregateSummary.period_quota || 0,
                            )}
                          </strong>
                        </div>
                        <div className='usage-model-board__item'>
                          <span>{`${periodLabel} Token`}</span>
                          <strong>
                            {formatNumber(aggregateDistribution.total)}
                          </strong>
                        </div>
                      </div>
                      <ShareBreakdown
                        items={modelShareItems}
                        emptyText={t('暂无统计数据')}
                      />
                    </div>
                  ) : (
                    <div className='usage-placeholder'>{t('暂无统计数据')}</div>
                  )}
                </div>
              </div>
            </Card>
          </div>
        </div>
      </section>

      <section className='usage-section'>
        <div className='usage-section-header'>
          <Text className='usage-section-eyebrow'>{t('每 Key 明细')}</Text>
        </div>
        <div className='usage-key-list'>
          {aggregateDetails.length ? (
            aggregateDetails.map((item) => {
              const itemStatus = TOKEN_STATUS_MAP[item.status] || {
                text: '未知',
                color: 'grey',
              };
              const itemDistribution = getDistribution(item);
              return (
                <Card className='usage-card' key={getIdentity(item)}>
                  <div className='usage-card-shell'>
                    <div className='usage-card-head'>
                      <div className='usage-card-title-wrap'>
                        <span className='usage-card-title'>
                          <KeyRound size={16} />
                          {item.name || item.masked_key || item.raw_key || '-'}
                        </span>
                        <Tag color={itemStatus.color} size='small'>
                          {t(itemStatus.text)}
                        </Tag>
                      </div>
                    </div>
                    <div className='usage-card-body'>
                      <div className='usage-key-detail__meta'>
                        <span>{item.group || t('默认分组')}</span>
                        <span>{`${periodLabel}${t('请求')} ${formatNumber(item.period_request_count)}`}</span>
                        <span>{`${periodLabel}${t('消费')} ${formatUsageQuota(item.period_quota || 0)}`}</span>
                        <span>{`${formatNumber(itemDistribution.total)} Token`}</span>
                        <span>{getRuntimeLimitText(item, t)}</span>
                      </div>

                      {!item.unlimited_quota ? (
                        <ProgressBlock
                          label={t('额度概览')}
                          value={`${formatUsageQuota(item.total_used || 0)} / ${formatUsageQuota(item.total_granted || 0)}`}
                          percent={getPercent(
                            item.total_used,
                            item.total_granted,
                          )}
                          helper={`${t('剩余')} ${formatUsageQuota(item.total_available || 0)}${item.package_enabled ? ` · ${t('套餐用量')} ${formatUsageQuota(item.package_used_quota || 0)} / ${formatUsageQuota(item.package_limit_quota || 0)}` : ''}`}
                        />
                      ) : (
                        <div className='usage-inline-placeholder'>
                          {t('该 Key 不受总额度限制')}
                        </div>
                      )}
                    </div>
                  </div>
                </Card>
              );
            })
          ) : (
            <div className='usage-placeholder'>{t('暂无统计数据')}</div>
          )}
        </div>
      </section>
    </>
  );
}
