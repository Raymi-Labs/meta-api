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
  Modal,
  Typography,
  Card,
  Spin,
} from '@douyinfe/semi-ui';
import { CreditCard } from 'lucide-react';
import {
  formatThresholdValue,
  getEpayCryptoMethod,
  getEpayCryptoMinAmount,
  getEpayCryptoReferenceMoney,
  shouldWarnEpayCryptoReference,
} from '../../../helpers/epayMethods';
import { formatPaymentMoney } from '../../../helpers/paymentCurrency';
import { formatInteger, formatPresetQuota } from '../walletFormat';
import CryptoPaymentNotice from '../CryptoPaymentNotice';
import PaymentMethodIcon from '../PaymentMethodIcon';

const { Text } = Typography;

const PaymentConfirmModal = ({
  t,
  open,
  onlineTopUp,
  handleCancel,
  confirmLoading,
  topUpCount,
  renderQuotaWithAmount,
  amountLoading,
  renderAmount,
  payWay,
  payMethods = [],
  // 新增：用于显示折扣明细
  amountNumber,
  quoteCurrency = 'CNY',
  hasValidQuote = true,
  usdExchangeRate = 7.3,
  locale,
  discountRate,
  threshold = null,
  currency = null,
  suggestedAmountLabel = '',
  onAdjustAmount,
}) => {
  const payMethod = payMethods.find((method) => method.type === payWay) || {
    type: payWay,
    name:
      payWay === 'alipay'
        ? t('支付宝')
        : payWay === 'wxpay'
          ? t('微信')
          : payWay === 'stripe'
            ? 'Stripe'
            : payWay,
  };
  const crypto = getEpayCryptoMethod(payMethod);
  const minCryptoAmount =
    threshold?.minCryptoAmount ??
    (crypto ? getEpayCryptoMinAmount(payMethod) : 0);
  const referenceMoney =
    threshold?.referenceMoney ??
    (minCryptoAmount > 0
      ? getEpayCryptoReferenceMoney(payMethod, usdExchangeRate)
      : 0);
  const isHardBlocked = !amountLoading && !!threshold?.hardBlocked;
  const belowCryptoReference =
    !amountLoading &&
    !isHardBlocked &&
    (threshold
      ? !!threshold.softCryptoWarning
      : shouldWarnEpayCryptoReference({
          method: payMethod,
          amount: amountNumber,
          currency: quoteCurrency,
          usdExchangeRate,
        }));
  const canConfirm = !amountLoading && hasValidQuote && !isHardBlocked;
  const methodDisplayName = payMethod.name || payWay;

  let blockingMessage = '';
  if (isHardBlocked) {
    if (threshold.overStripeMax) {
      blockingMessage = t('{{method}} 单次充值数量不能超过 10,000。', {
        method: methodDisplayName,
      });
    } else if (threshold.invalidTokensStep) {
      blockingMessage = t(
        '{{method}} 充值数量必须为 {{step}} 的整数倍，请调整充值数量。',
        {
          method: methodDisplayName,
          step: formatInteger(threshold.tokensStep),
        },
      );
    } else if (threshold.belowStripeUsdMin) {
      blockingMessage = t(
        '{{method}} 最低支付金额为 US$0.50，请调整充值数量，使预计支付金额不低于 US$0.50。',
        { method: payMethod.name || 'Stripe' },
      );
    } else if (threshold.belowMinMoney) {
      const formattedMinMoney = formatPaymentMoney(
        threshold.minMoney,
        'CNY',
        locale,
      );
      const formattedCurrent = formatPaymentMoney(amountNumber, 'CNY', locale);
      blockingMessage =
        minCryptoAmount > 0 && crypto
          ? t(
              '{{method}} 最低交易金额为 {{minCrypto}} {{coin}}（最低实付 {{minMoney}}），当前预计实付 {{currentMoney}}，请提高充值额度或更换其他支付方式。',
              {
                method: methodDisplayName,
                minCrypto: formatThresholdValue(minCryptoAmount, 6),
                coin: crypto.coin,
                minMoney: formattedMinMoney,
                currentMoney: formattedCurrent,
              },
            )
          : t(
              '{{method}} 最低实付金额为 {{minMoney}}，当前预计实付 {{currentMoney}}，请提高充值额度或更换其他支付方式。',
              {
                method: methodDisplayName,
                minMoney: formattedMinMoney,
                currentMoney: formattedCurrent,
              },
            );
    } else if (threshold.belowQuota) {
      const formattedMinQuota = currency
        ? formatPresetQuota(threshold.minimumQuota, currency)
        : renderQuotaWithAmount(threshold.minimumQuota);
      blockingMessage = t(
        '{{method}} 最低充值额度为 {{minQuota}}，请调整充值数量或更换其他支付方式。',
        {
          method: methodDisplayName,
          minQuota: formattedMinQuota,
        },
      );
    }
  }

  const hasDiscount =
    !amountLoading &&
    discountRate &&
    discountRate > 0 &&
    discountRate < 1 &&
    amountNumber > 0;
  const originalAmount = hasDiscount ? amountNumber / discountRate : 0;
  const discountAmount = hasDiscount ? originalAmount - amountNumber : 0;
  return (
    <Modal
      title={
        <div className='flex items-center'>
          <CreditCard className='mr-2' size={18} />
          {t('充值确认')}
        </div>
      }
      visible={open}
      onOk={canConfirm ? onlineTopUp : undefined}
      okButtonProps={{ disabled: !canConfirm }}
      onCancel={handleCancel}
      maskClosable={false}
      size='small'
      centered
      confirmLoading={confirmLoading}
    >
      <div className='space-y-4'>
        <Card className='!rounded-xl !border-0 bg-slate-50 dark:bg-slate-800'>
          <div className='space-y-3'>
            <div className='flex justify-between items-center'>
              <Text strong className='text-slate-700 dark:text-slate-200'>
                {t('充值数量')}：
              </Text>
              <Text className='text-slate-900 dark:text-slate-100'>
                {renderQuotaWithAmount(topUpCount)}
              </Text>
            </div>
            <div className='flex justify-between items-center'>
              <Text strong className='text-slate-700 dark:text-slate-200'>
                {t('预计支付金额')}：
              </Text>
              <div className='flex flex-col items-end'>
                <div className='flex items-baseline space-x-2'>
                  <Text strong className='font-bold' style={{ color: 'red' }}>
                    {amountLoading || !(amountNumber > 0)
                      ? '—'
                      : renderAmount()}
                  </Text>
                  {hasDiscount && (
                    <Text size='small' className='text-rose-500'>
                      {Math.round(discountRate * 100)}%
                    </Text>
                  )}
                </div>
                <div className='mt-1 min-h-[20px] flex items-center justify-end'>
                  {amountLoading ? (
                    <>
                      <Spin size='small' />
                      <Text
                        size='small'
                        type='tertiary'
                        className='ml-2 text-right'
                      >
                        {t('价格重新计算中...')}
                      </Text>
                    </>
                  ) : null}
                </div>
              </div>
            </div>
            {hasDiscount && !amountLoading && (
              <>
                <div className='flex justify-between items-center'>
                  <Text className='text-slate-500 dark:text-slate-400'>
                    {t('原价')}：
                  </Text>
                  <Text delete className='text-slate-500 dark:text-slate-400'>
                    {renderAmount(originalAmount)}
                  </Text>
                </div>
                <div className='flex justify-between items-center'>
                  <Text className='text-slate-500 dark:text-slate-400'>
                    {t('优惠')}：
                  </Text>
                  <Text className='text-emerald-600 dark:text-emerald-400'>
                    {`- ${renderAmount(discountAmount)}`}
                  </Text>
                </div>
              </>
            )}
            <div className='flex justify-between items-center'>
              <Text strong className='text-slate-700 dark:text-slate-200'>
                {t('支付方式')}：
              </Text>
              <div className='flex items-center'>
                <PaymentMethodIcon
                  method={payMethod}
                  size={16}
                  className='mr-2'
                />
                <Text className='text-slate-900 dark:text-slate-100'>
                  {payMethod.name}
                </Text>
              </div>
            </div>
            <Text type='tertiary' size='small' className='block text-right'>
              {t('最终金额以支付页面显示为准')}
            </Text>
          </div>
        </Card>
        {isHardBlocked && blockingMessage ? (
          <Banner
            type='danger'
            closeIcon={null}
            className='!rounded-xl'
            description={
              <div className='space-y-2'>
                <div>{blockingMessage}</div>
                {suggestedAmountLabel && onAdjustAmount && (
                  <div>
                    <Button size='small' theme='light' onClick={onAdjustAmount}>
                      {t('调整为 {{amount}}', { amount: suggestedAmountLabel })}
                    </Button>
                  </div>
                )}
              </div>
            }
          />
        ) : belowCryptoReference && crypto ? (
          <Banner
            type='warning'
            closeIcon={null}
            className='!rounded-xl'
            description={
              <div className='space-y-2'>
                <div>
                  {t(
                    '{{method}} 最低交易金额为 {{minCrypto}} {{coin}}（参考约 {{referenceMoney}}，以收银台实时汇率为准）。当前预计实付 {{currentMoney}}，可能低于收银台最低要求导致下单失败，建议提高充值额度。',
                    {
                      method: payMethod.name,
                      minCrypto: formatThresholdValue(minCryptoAmount, 6),
                      coin: crypto.coin,
                      referenceMoney: formatPaymentMoney(
                        referenceMoney,
                        'CNY',
                        locale,
                      ),
                      currentMoney: formatPaymentMoney(
                        amountNumber,
                        'CNY',
                        locale,
                      ),
                    },
                  )}
                </div>
                <Text size='small' type='secondary' className='block'>
                  {t(
                    '请使用 {{network}} 网络支付 {{coin}}，并核对收银台的代币合约、地址和精确数量，请勿跨链或重复转账。',
                    { network: crypto.network, coin: crypto.coin },
                  )}
                </Text>
                {suggestedAmountLabel && onAdjustAmount && (
                  <div>
                    <Button size='small' theme='light' onClick={onAdjustAmount}>
                      {t('调整为 {{amount}}', { amount: suggestedAmountLabel })}
                    </Button>
                  </div>
                )}
              </div>
            }
          />
        ) : (
          crypto && <CryptoPaymentNotice method={payMethod} locale={locale} />
        )}
      </div>
    </Modal>
  );
};

export default PaymentConfirmModal;
