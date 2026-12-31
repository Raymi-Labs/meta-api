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
import { Empty, SideSheet, Spin, Tag, Typography } from '@douyinfe/semi-ui';
import UpstreamWebsiteLink from './UpstreamWebsiteLink';
import { useIsMobile } from '@/hooks/common/useIsMobile';
import dayjs from 'dayjs';
import {
  buildAccountResourceMetrics,
  DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
  formatMoney as defaultFormatMoney,
  formatUpstreamExpiryDate,
  getUpstreamAccountDisplay,
  getUpstreamAccountSuggestedName,
  hasAccountWalletSnapshot,
  resolveAccountBalanceAlertThreshold,
} from '../utils';

const { Text, Title } = Typography;

const SummaryItem = ({ label, value, tone = 'text-semi-color-text-0' }) => (
  <div className='rounded-xl border border-semi-color-border bg-semi-color-fill-0 p-3'>
    <Text type='tertiary' size='small'>
      {label}
    </Text>
    <div
      className={`mt-2 break-all text-lg font-semibold tabular-nums ${tone}`}
    >
      {value}
    </div>
  </div>
);

const SubscriptionRow = ({ item, formatMoney, t, status }) => {
  const remainingValue = item.has_unlimited
    ? t('不限额')
    : formatMoney(item.remaining_quota_usd, status);
  const totalValue = item.has_unlimited
    ? t('不限额')
    : formatMoney(item.total_quota_usd, status);

  return (
    <div className='rounded-xl border border-semi-color-border bg-semi-color-fill-0 p-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div>
          <Text strong>{`${t('订阅')} #${item.subscription_id}`}</Text>
          <Text type='tertiary' size='small' className='ml-2'>
            {item.plan_id ? `${t('计划')} #${item.plan_id}` : t('未绑定计划')}
          </Text>
        </div>
        <Tag color='blue' size='small'>
          {item.status || t('运行中')}
        </Tag>
      </div>
      <div className='mt-3 grid gap-3 md:grid-cols-2 xl:grid-cols-4'>
        <SummaryItem label={t('订阅剩余')} value={remainingValue} />
        <SummaryItem
          label={t('订阅已用')}
          value={formatMoney(item.used_quota_usd, status)}
        />
        <SummaryItem label={t('订阅总额')} value={totalValue} />
        <SummaryItem
          label={t('到期日期')}
          value={formatUpstreamExpiryDate(item.end_time, t)}
        />
      </div>
      <div className='mt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-semi-color-text-2'>
        <span>
          {t('开始时间')}{' '}
          <span className='font-medium text-semi-color-text-0'>
            {item.start_time > 0
              ? dayjs.unix(item.start_time).format('YYYY-MM-DD')
              : '-'}
          </span>
        </span>
      </div>
    </div>
  );
};

const getBalanceAlertDescription = (
  account,
  defaultAlertThresholdUSD,
  status,
  formatMoney,
  t,
) => {
  const alert = resolveAccountBalanceAlertThreshold(
    account,
    defaultAlertThresholdUSD,
  );
  if (alert.source === 'custom') {
    return alert.disabled
      ? t('已关闭预警')
      : `${t('自定义警戒线')} ${formatMoney(alert.thresholdUSD, status)}`;
  }
  return alert.disabled
    ? `${t('继承全局')} · ${t('已关闭预警')}`
    : `${t('继承全局')} ${formatMoney(alert.thresholdUSD, status)}`;
};

const AccountDetailSideSheet = ({
  visible,
  onClose,
  account,
  accountTrend,
  accountTrendLoading,
  formatMoney: formatMoneyProp,
  status: siteStatus,
  defaultAlertThresholdUSD = DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
  t,
}) => {
  const status = getUpstreamAccountDisplay(account, siteStatus);
  const formatMoney =
    typeof formatMoneyProp === 'function'
      ? formatMoneyProp
      : defaultFormatMoney;
  const subscriptions =
    !accountTrend?.account?.id || accountTrend.account.id === account?.id
      ? accountTrend?.subscriptions || []
      : [];
  const isMobile = useIsMobile();
  const domainLabel = getUpstreamAccountSuggestedName(account?.base_url);
  // 与卡片共用同一套展示结论：失败 / 停用 / 待同步时钱包显示 -- 或中性色
  const { metrics } = account
    ? buildAccountResourceMetrics(account, siteStatus, t, {
        defaultAlertThresholdUSD,
      })
    : { metrics: [] };
  const walletMetric = metrics.find((item) => item.key === 'wallet');
  const subscriptionMetric = metrics.find(
    (item) => item.key === 'subscription',
  );
  const showWallet = !!walletMetric;
  const showSubscription = !!subscriptionMetric;
  const groupName = String(account?.group_name || '').trim();

  return (
    <SideSheet
      visible={visible}
      onCancel={onClose}
      width={isMobile ? '100%' : 720}
      title={account?.name || t('账户详情')}
    >
      <Spin spinning={showSubscription && accountTrendLoading}>
        {account ? (
          <div className='space-y-4' data-testid='upstream-account-detail'>
            <div className='rounded-2xl border border-semi-color-border bg-semi-color-bg-1 p-4'>
              <div className='mb-3'>
                <div className='flex flex-wrap items-center gap-2'>
                  <Title heading={6} style={{ margin: 0 }}>
                    {t('账户总览')}
                  </Title>
                  <Tag
                    color={groupName ? 'blue' : 'grey'}
                    size='small'
                    data-testid='upstream-account-detail-group'
                  >
                    {groupName || t('未分组')}
                  </Tag>
                </div>
                <UpstreamWebsiteLink
                  url={account.base_url}
                  className='mt-1 text-xs text-semi-color-primary'
                  t={t}
                >
                  <span className='truncate'>
                    {domainLabel || account.base_url}
                  </span>
                </UpstreamWebsiteLink>
                {domainLabel && domainLabel !== account.base_url ? (
                  <Text type='tertiary' size='small' className='mt-1 block'>
                    {account.base_url}
                  </Text>
                ) : null}
                {showWallet ? (
                  <Text
                    size='small'
                    className='mt-2 block'
                    data-testid='upstream-account-detail-alert'
                  >
                    <Text type='tertiary' size='small'>
                      {t('余额警戒线')}
                    </Text>{' '}
                    <Text strong size='small'>
                      {getBalanceAlertDescription(
                        account,
                        defaultAlertThresholdUSD,
                        status,
                        formatMoney,
                        t,
                      )}
                    </Text>
                  </Text>
                ) : null}
              </div>
              <div
                className={
                  showWallet && showSubscription
                    ? 'grid gap-3 md:grid-cols-2 xl:grid-cols-4'
                    : 'grid gap-3 md:grid-cols-2'
                }
              >
                {showWallet ? (
                  <SummaryItem
                    label={t('钱包剩余')}
                    value={walletMetric?.value ?? '--'}
                    tone={walletMetric?.valueTone}
                  />
                ) : null}
                {showWallet ? (
                  <SummaryItem
                    label={t('累计已用')}
                    value={
                      hasAccountWalletSnapshot(account)
                        ? formatMoney(account.wallet_used_total_usd, status)
                        : '--'
                    }
                  />
                ) : null}
                {showSubscription ? (
                  <SummaryItem
                    label={t('订阅剩余')}
                    value={subscriptionMetric?.value ?? '--'}
                    tone={subscriptionMetric?.valueTone}
                  />
                ) : null}
                {showSubscription ? (
                  <SummaryItem
                    label={t('最早到期')}
                    value={
                      account.has_subscription_data
                        ? formatUpstreamExpiryDate(
                            account.subscription_earliest_expire_at,
                            t,
                          )
                        : '--'
                    }
                  />
                ) : null}
              </div>
            </div>

            {showSubscription ? (
              <div className='rounded-2xl border border-semi-color-border bg-semi-color-bg-1 p-4'>
                <div className='mb-3'>
                  <Title heading={6} style={{ margin: 0 }}>
                    {t('订阅明细')}
                  </Title>
                  <Text type='tertiary' size='small' className='mt-1 block'>
                    {t('按最早到期时间排序')}
                  </Text>
                </div>
                {subscriptions.length > 0 ? (
                  <div className='space-y-3'>
                    {subscriptions.map((item) => (
                      <SubscriptionRow
                        key={item.subscription_id}
                        item={item}
                        formatMoney={formatMoney}
                        status={status}
                        t={t}
                      />
                    ))}
                  </div>
                ) : (
                  <Empty image={null} description={t('未获取到订阅数据')} />
                )}
              </div>
            ) : null}
          </div>
        ) : (
          <Empty image={null} description={t('请选择一个账户')} />
        )}
      </Spin>
    </SideSheet>
  );
};

export default AccountDetailSideSheet;
