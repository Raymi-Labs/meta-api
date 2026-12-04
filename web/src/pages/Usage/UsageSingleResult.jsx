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
import { Button, Card, Collapsible, Tag, Typography } from '@douyinfe/semi-ui';
import {
  Infinity,
  KeyRound,
  Layers,
  MessageSquareText,
  Package,
  TableProperties,
} from 'lucide-react';
import CardTable from '../../components/common/ui/CardTable';
import {
  formatUsageQuota,
  formatNumber,
  formatTimestamp,
  formatExactNumber,
  RuntimeLimitPanel,
  OverviewCard,
  ProgressBlock,
  ShareBreakdown,
  MetaItem,
} from './UsageSharedBlocks';

import { getPercent } from './usageResultHelpers';

export default function UsageSingleResult({
  t,
  renderPeriodTabs,
  singleStatus,
  usageData,
  singlePackageText,
  periodLabel,
  statsData,
  singleDistribution,
  singleTokenItems,
  statsLoading,
  modelShareItems,
  detailTotal,
  handleToggleDetails,
  detailOpen,
  detailColumns,
  detailRows,
  detailLoading,
  detailPage,
  detailPageSize,
  handleDetailPageSizeChange,
  handleDetailPageChange,
}) {
  const { Title, Text } = Typography;
  return (
    <section className='usage-section'>
      <div className='usage-section-header usage-section-header--compact'>
        <div>
          <Text className='usage-section-eyebrow'>{t('查询结果')}</Text>
          <Title heading={5} className='usage-section-title'>
            {t('API 信息')}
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
                  <KeyRound size={16} />
                  {t('API 信息')}
                </span>
                <Tag color={singleStatus?.color || 'grey'} size='small'>
                  {t(singleStatus?.text || '未知')}
                </Tag>
              </div>
            </div>
            <div className='usage-card-body usage-card-body--hero'>
              <div className='usage-primary-stat'>
                <div className='usage-primary-stat__main'>
                  <div className='usage-primary-stat__eyebrow'>
                    {usageData.group || t('默认分组')}
                  </div>
                  <div className='usage-primary-stat__title'>
                    {usageData.name || '-'}
                  </div>
                </div>
                <div className='usage-primary-stat__value'>
                  <span>
                    {usageData.unlimited_quota
                      ? t('无限')
                      : formatUsageQuota(usageData.total_available)}
                  </span>
                  <small>{t('剩余额度')}</small>
                </div>
              </div>

              <div className='usage-overview-grid usage-overview-grid--compact'>
                <OverviewCard
                  label={t('总额度')}
                  value={
                    usageData.unlimited_quota
                      ? t('无限')
                      : formatUsageQuota(usageData.total_granted || 0)
                  }
                  sub={`${t('已使用')} ${formatUsageQuota(
                    usageData.total_used || 0,
                  )}`}
                />
                <OverviewCard
                  label={t('允许所有模型')}
                  value={usageData.model_limits_enabled ? t('否') : t('是')}
                  sub={usageData.group || t('默认分组')}
                />
              </div>

              {usageData.unlimited_quota ? (
                <div className='usage-unlimited-inline'>
                  <Infinity size={18} />
                  <span>
                    {t('已使用')} {formatUsageQuota(usageData.total_used || 0)}
                  </span>
                </div>
              ) : (
                <ProgressBlock
                  label={t('总额度使用进度')}
                  value={`${formatUsageQuota(
                    usageData.total_used || 0,
                  )} / ${formatUsageQuota(usageData.total_granted || 0)}`}
                  percent={getPercent(
                    usageData.total_used,
                    usageData.total_granted,
                  )}
                  helper={`${t('已使用')} ${formatUsageQuota(
                    usageData.total_used || 0,
                  )} · ${t('剩余')} ${formatUsageQuota(
                    usageData.total_available || 0,
                  )}`}
                />
              )}

              <div className='usage-secondary-panel'>
                <div className='usage-secondary-panel__head'>
                  <span className='usage-card-title'>
                    <Package size={15} />
                    {t('套餐信息')}
                  </span>
                </div>
                {usageData.package_enabled ? (
                  <ProgressBlock
                    label={t('套餐用量')}
                    value={`${formatUsageQuota(
                      usageData.package_used_quota || 0,
                    )} / ${formatUsageQuota(
                      usageData.package_limit_quota || 0,
                    )}`}
                    percent={getPercent(
                      usageData.package_used_quota,
                      usageData.package_limit_quota,
                    )}
                    helper={singlePackageText}
                    tone='teal'
                  />
                ) : (
                  <div className='usage-inline-placeholder'>
                    {singlePackageText}
                  </div>
                )}
              </div>

              <div className='usage-meta-grid usage-meta-grid--wide'>
                <MetaItem
                  label={t('创建时间')}
                  value={formatTimestamp(usageData.created_time) || '-'}
                />
                <MetaItem
                  label={t('过期时间')}
                  value={
                    usageData.expires_at
                      ? formatTimestamp(usageData.expires_at)
                      : t('永不过期')
                  }
                />
                <MetaItem
                  label={t('最近访问')}
                  value={formatTimestamp(usageData.accessed_time) || '-'}
                />
                <MetaItem
                  label={t('总额度')}
                  value={
                    usageData.unlimited_quota
                      ? t('无限')
                      : formatUsageQuota(usageData.total_granted || 0)
                  }
                />
                <RuntimeLimitPanel data={usageData} t={t} />
              </div>
            </div>
          </div>
        </Card>

        <div className='usage-kpi-grid'>
          <OverviewCard
            label={`${periodLabel}${t('请求')}`}
            value={
              statsData ? formatNumber(statsData.period_request_count) : '--'
            }
            sub={
              statsData
                ? `${formatNumber(singleDistribution.total)} Token`
                : t('统计返回后显示')
            }
          />
          <OverviewCard
            label={`${periodLabel}${t('消费')}`}
            value={
              statsData ? formatUsageQuota(statsData.period_quota || 0) : '--'
            }
            sub={
              statsData && (statsData.rpm > 0 || statsData.tpm > 0)
                ? `${statsData.rpm || 0} RPM / ${formatNumber(
                    statsData.tpm || 0,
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
                    {formatNumber(singleDistribution.total)} Token
                  </span>
                </div>
                <Text className='usage-card-head__description'>
                  {t('总计包含非缓存输入、输出、缓存创建与缓存读取。')}
                </Text>
              </div>
              <div className='usage-card-body'>
                <ShareBreakdown
                  items={singleTokenItems}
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
                    {statsData
                      ? formatUsageQuota(statsData.period_quota || 0)
                      : ''}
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
                          {formatUsageQuota(statsData?.period_quota || 0)}
                        </strong>
                      </div>
                      <div className='usage-model-board__item'>
                        <span>{`${periodLabel} Token`}</span>
                        <strong>
                          {formatNumber(singleDistribution.total)}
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

        <Card className='usage-card'>
          <div className='usage-card-shell'>
            <div className='usage-card-head usage-card-head--action'>
              <div className='usage-card-head__main'>
                <div className='usage-card-title-wrap'>
                  <span className='usage-card-title'>
                    <TableProperties size={16} />
                    {t('调用明细')}
                  </span>
                  {detailTotal > 0 ? (
                    <span className='usage-card-title__aside'>
                      {formatExactNumber(detailTotal)} {t('次请求')}
                    </span>
                  ) : null}
                </div>
                <Text className='usage-card-head__description'>
                  {t('默认收起，需要时再展开查看当前周期内的调用记录。')}
                </Text>
              </div>
              <Button
                className='usage-detail-toggle'
                theme='light'
                onClick={handleToggleDetails}
              >
                {detailOpen ? t('收起') : t('展开')}
              </Button>
            </div>
            <Collapsible isOpen={detailOpen} keepDOM>
              <div className='usage-card-body usage-card-body--details'>
                <CardTable
                  columns={detailColumns}
                  dataSource={detailRows}
                  rowKey='id'
                  loading={detailLoading}
                  className='usage-log-table'
                  pagination={{
                    currentPage: detailPage,
                    pageSize: detailPageSize,
                    total: detailTotal,
                    pageSizeOpts: [10, 20, 50],
                    showSizeChanger: true,
                    onPageSizeChange: handleDetailPageSizeChange,
                    onPageChange: handleDetailPageChange,
                  }}
                  empty={
                    <div className='usage-placeholder'>{t('暂无调用明细')}</div>
                  }
                />
              </div>
            </Collapsible>
          </div>
        </Card>
      </div>
    </section>
  );
}
