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

import React, { useState } from 'react';
import {
  Button,
  Banner,
  Skeleton,
  Spin,
  Tabs,
  TabPane,
  Tooltip,
} from '@douyinfe/semi-ui';
import { getCurrencyConfig, getQuotaPerUnit } from '../../helpers/render';
import { formatPaymentMoney } from '../../helpers/paymentCurrency';
import { getEpayCryptoMethod } from '../../helpers/epayMethods';
import SubscriptionPlansCard from './SubscriptionPlansCard';
import CryptoPaymentNotice from './CryptoPaymentNotice';
import PaymentMethodIcon from './PaymentMethodIcon';
import {
  formatInteger,
  formatPresetQuota,
  estimatePrice,
  paymentBucket,
  recommendedPreset,
  presetGrid,
} from './walletFormat';

const RechargeCard = ({
  t,
  enableOnlineTopUp,
  enableStripeTopUp,
  enableCreemTopUp,
  enableWaffoTopUp,
  creemProducts,
  creemPreTopUp,
  presetAmounts,
  selectedPreset,
  selectPresetAmount,
  topUpCount,
  minTopUp,
  renderQuotaWithAmount,
  setTopUpCount,
  setSelectedPreset,
  amountLoading,
  payMethods,
  selectPayMethod,
  openPaymentConfirm,
  paymentLoading,
  payWay,
  basis,
  locale,
  paymentQuote,
  discounts,
  statusLoading,
  topupInfoError = false,
  onRetryTopupInfo,
  subscriptionLoading = false,
  subscriptionPlans = [],
  billingPreference,
  onChangeBillingPreference,
  activeSubscriptions = [],
  activeQuantityByPlan = {},
  allSubscriptions = [],
  stripeRenewals = [],
  stripeSubscriptionsEnabled = false,
  reloadSubscriptionSelf,
}) => {
  const [tab, setTab] = useState('topup');
  const shouldShowTabs =
    !subscriptionLoading &&
    (subscriptionPlans.length > 0 || stripeRenewals.length > 0);
  const activeTab = shouldShowTabs ? tab : 'topup';
  const currency = getCurrencyConfig();
  const recommended = recommendedPreset(presetAmounts);
  const grid = presetGrid(presetAmounts.length);
  const selectedMethod = payMethods.find((method) => method.type === payWay);
  const minimum = Math.max(minTopUp, Number(selectedMethod?.min_topup) || 0);
  const currentQuote =
    !amountLoading &&
    paymentQuote.count === topUpCount &&
    paymentQuote.method === payWay &&
    paymentQuote.amount > 0
      ? paymentQuote
      : null;
  const quoteDiscount = discounts?.[topUpCount] || 1;
  const formatMoney = (value, code) =>
    value > 0 ? formatPaymentMoney(value, code, locale) : '—';
  const estimated = (count, discount) =>
    count === topUpCount && currentQuote
      ? currentQuote.amount
      : estimatePrice(basis, count, discount);
  const price = (count, discount) =>
    formatMoney(
      estimated(count, discount),
      count === topUpCount && currentQuote
        ? currentQuote.currency
        : basis?.currency,
    );
  const overMaximum = payWay === 'stripe' && topUpCount > 10000;
  const belowStripeMinimum =
    payWay === 'stripe' &&
    (topUpCount < minimum ||
      (currentQuote?.currency === 'USD' && currentQuote.amount < 0.5));
  const conversion = activeTab === 'topup' && currency.type !== 'USD' && (
    <small>
      1 $ ={' '}
      {(currency.type === 'TOKENS'
        ? getQuotaPerUnit()
        : Number(currency.rate)
      ).toLocaleString('en-US', {
        minimumFractionDigits: 2,
        maximumFractionDigits: 2,
      })}{' '}
      {currency.type === 'TOKENS' ? 'Tokens' : currency.symbol}
    </small>
  );
  const form = (
    <>
      {statusLoading ? (
        <Skeleton.Paragraph active rows={3} />
      ) : topupInfoError ? (
        <div role='alert' className='wallet-actions'>
          {t('加载失败')}
          <Button onClick={onRetryTopupInfo}>{t('重试')}</Button>
        </div>
      ) : (
        <>
          {(enableOnlineTopUp || enableStripeTopUp || enableWaffoTopUp) && (
            <>
              <h3>{t('选择充值额度')}</h3>
              <div
                className='wallet-preset-grid'
                style={{
                  '--columns': grid.columns,
                  '--custom-span': grid.span,
                  '--mobile-span': grid.mobileSpan,
                }}
              >
                {presetAmounts.map((preset) => {
                  const { value, discount } = preset;
                  const limit =
                    value < minimum
                      ? t('此支付方式最低充值金额为') +
                        ' ' +
                        formatInteger(minimum)
                      : payWay === 'stripe' && value > 10000
                        ? '≤ 10,000'
                        : '';
                  const discountLabel = t('折');
                  return (
                    <button
                      type='button'
                      className='wallet-preset'
                      key={value}
                      aria-pressed={selectedPreset === value}
                      onClick={() => selectPresetAmount(preset)}
                    >
                      <span className='wallet-preset-title'>
                        <strong>{formatPresetQuota(value, currency)}</strong>
                        {discount < 1 ? (
                          <small className='wallet-discount'>
                            {discountLabel !== '折'
                              ? ((1 - discount) * 100).toFixed(1)
                              : (discount * 10).toFixed(1)}
                            {discountLabel === 'скидка'
                              ? '% ' + discountLabel
                              : discountLabel}
                          </small>
                        ) : (
                          value === recommended && <small>{t('推荐')}</small>
                        )}
                      </span>
                      <span className='wallet-preset-price'>
                        {limit || price(value, discount)}{' '}
                        {!limit &&
                          discount < 1 &&
                          estimated(value, discount) > 0 && (
                            <del>
                              {formatMoney(
                                estimated(value, discount) / discount,
                                basis?.currency,
                              )}
                            </del>
                          )}
                      </span>
                    </button>
                  );
                })}
                {selectedPreset !== null ? (
                  <button
                    type='button'
                    className='wallet-preset wallet-custom'
                    onClick={() => setSelectedPreset(null)}
                  >
                    <strong>{t('自定义金额')}</strong>
                    <span>
                      {t('最低')} {renderQuotaWithAmount(minTopUp)}
                    </span>
                  </button>
                ) : (
                  <label className='wallet-preset wallet-custom is-selected'>
                    <input
                      autoFocus
                      inputMode='numeric'
                      pattern='[0-9]*'
                      aria-label={t('自定义金额')}
                      placeholder={t('自定义金额')}
                      value={topUpCount}
                      onChange={(event) => {
                        const raw = event.target.value;
                        if (/^\d*$/.test(raw))
                          setTopUpCount(
                            raw ? Math.min(Number(raw), 999999999) || '' : '',
                          );
                      }}
                      onBlur={(event) => {
                        if (
                          topUpCount === '' &&
                          event.relatedTarget?.closest(
                            '[data-wallet-payment-method]',
                          )
                        )
                          return;
                        if (topUpCount < minTopUp) setTopUpCount(minTopUp);
                      }}
                    />
                    <span className='wallet-preset-price'>
                      {price(topUpCount, quoteDiscount)}
                    </span>
                  </label>
                )}
              </div>
              <div className='wallet-pay-footer'>
                <div>
                  <h3>{t('选择支付方式')}</h3>
                  <div className='wallet-actions'>
                    {payMethods.map((method) => {
                      const bucket = paymentBucket(method.type);
                      const enabled = {
                        epay: enableOnlineTopUp,
                        stripe: enableStripeTopUp,
                        waffo: enableWaffoTopUp,
                      }[bucket];
                      const below =
                        topUpCount !== '' &&
                        Number(method.min_topup) > Number(topUpCount);
                      const button = (
                        <Button
                          key={method.type}
                          data-wallet-payment-method
                          aria-pressed={payWay === method.type}
                          disabled={!enabled || below || amountLoading}
                          onClick={() => selectPayMethod(method.type)}
                          icon={<PaymentMethodIcon method={method} />}
                        >
                          {method.name}
                        </Button>
                      );
                      return below ? (
                        <Tooltip
                          key={method.type}
                          content={
                            t('此支付方式最低充值金额为') +
                            ' ' +
                            formatInteger(Number(method.min_topup))
                          }
                        >
                          <span>{button}</span>
                        </Tooltip>
                      ) : (
                        button
                      );
                    })}
                    {!payMethods.length &&
                      t('暂无可用的支付方式，请联系管理员配置')}
                  </div>
                  <span className='wallet-pay-method-note'>
                    {t('预计支付金额会按当前支付方式实时计算')}
                  </span>
                  {getEpayCryptoMethod(payWay) && (
                    <CryptoPaymentNotice method={payWay} />
                  )}
                  {belowStripeMinimum && (
                    <p className='wallet-warning'>
                      {topUpCount < minimum
                        ? t('此支付方式最低充值金额为') +
                          ' ' +
                          formatInteger(minimum)
                        : t(
                            '{{method}} 最低支付金额为 US$0.50，请调整充值数量，使预计支付金额不低于 US$0.50。',
                            { method: selectedMethod?.name || 'Stripe' },
                          )}
                    </p>
                  )}
                </div>
                <div className='wallet-checkout'>
                  <div>
                    <span>
                      {t('到账额度：')}
                      <b>
                        {formatPresetQuota(Number(topUpCount), currency, 2)}
                      </b>
                    </span>
                    <span>
                      {t('预计支付金额：')}
                      <strong>
                        {amountLoading ? (
                          <Spin
                            size='small'
                            aria-label={t('价格重新计算中...')}
                          />
                        ) : payWay ? (
                          price(topUpCount, quoteDiscount)
                        ) : (
                          t('请选择支付方式')
                        )}
                      </strong>
                    </span>
                  </div>
                  <Button
                    theme='solid'
                    type='primary'
                    disabled={
                      !payWay ||
                      amountLoading ||
                      topUpCount < minimum ||
                      belowStripeMinimum ||
                      overMaximum
                    }
                    onClick={openPaymentConfirm}
                    loading={paymentLoading}
                  >
                    {t('充值')}
                  </Button>
                </div>
              </div>
            </>
          )}
          {enableCreemTopUp && creemProducts.length > 0 && (
            <section>
              <h3>{t('Creem 充值')}</h3>
              <div className='wallet-creem'>
                {creemProducts.map((product) => (
                  <button
                    type='button'
                    className='wallet-preset'
                    key={product.productId}
                    onClick={() => creemPreTopUp(product)}
                  >
                    <strong>{product.name}</strong>
                    <span>
                      {t('充值额度')}: {formatInteger(Number(product.quota))}
                    </span>
                    <b>
                      {formatMoney(product.price, product.currency || 'USD')}
                    </b>
                  </button>
                ))}
              </div>
            </section>
          )}
          {!(
            enableOnlineTopUp ||
            enableStripeTopUp ||
            enableCreemTopUp ||
            enableWaffoTopUp
          ) && (
            <Banner
              type='info'
              closeIcon={null}
              description={t(
                '管理员未开启在线充值功能，请联系管理员开启或使用兑换码充值。',
              )}
            />
          )}
        </>
      )}
    </>
  );
  return (
    <section className='wallet-panel wallet-recharge'>
      {shouldShowTabs ? (
        <Tabs
          type='line'
          activeKey={activeTab}
          onChange={setTab}
          tabBarExtraContent={conversion}
        >
          <TabPane tab={t('额度充值')} itemKey='topup'>
            {form}
          </TabPane>
          <TabPane tab={t('订阅套餐')} itemKey='subscription'>
            <SubscriptionPlansCard
              t={t}
              loading={subscriptionLoading}
              plans={subscriptionPlans}
              payMethods={payMethods}
              enableOnlineTopUp={enableOnlineTopUp}
              enableStripeTopUp={stripeSubscriptionsEnabled}
              stripeRenewals={stripeRenewals}
              enableCreemTopUp={enableCreemTopUp}
              billingPreference={billingPreference}
              onChangeBillingPreference={onChangeBillingPreference}
              activeSubscriptions={activeSubscriptions}
              activeQuantityByPlan={activeQuantityByPlan}
              allSubscriptions={allSubscriptions}
              reloadSubscriptionSelf={reloadSubscriptionSelf}
              withCard={false}
            />
          </TabPane>
        </Tabs>
      ) : (
        <>
          <header className='wallet-heading'>
            <h2>{t('账户充值')}</h2>
            {conversion}
          </header>
          {form}
        </>
      )}
    </section>
  );
};
export default RechargeCard;
