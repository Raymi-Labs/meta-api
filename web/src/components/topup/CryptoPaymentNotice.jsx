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
import { Banner } from '@douyinfe/semi-ui';
import { useTranslation } from 'react-i18next';
import {
  formatThresholdValue,
  getEpayCryptoMethod,
  getEpayCryptoMinAmount,
  getPayMethodMinMoney,
} from '../../helpers/epayMethods';
import { formatPaymentMoney } from '../../helpers/paymentCurrency';

export default function CryptoPaymentNotice({ method, locale }) {
  const { t, i18n } = useTranslation();
  const crypto = getEpayCryptoMethod(method);
  if (!crypto) return null;

  const minCrypto = getEpayCryptoMinAmount(method);
  const minMoney = getPayMethodMinMoney(method);
  const activeLocale = locale || i18n.resolvedLanguage || i18n.language;
  const formattedMinCrypto =
    minCrypto > 0 ? formatThresholdValue(minCrypto, 6) : '';
  const formattedMinMoney =
    minMoney > 0 ? formatPaymentMoney(minMoney, 'CNY', activeLocale) : '';

  let description;
  if (formattedMinCrypto && formattedMinMoney) {
    description = t(
      '订单以人民币计价，最低交易金额为 {{minCrypto}} {{coin}}（最低实付 {{minMoney}}，具体以收银台实时换算为准）。请使用 {{network}} 网络支付 {{coin}}，并核对收银台的代币合约、地址和精确数量；到账确认后自动更新订单，请勿跨链或重复转账。',
      {
        minCrypto: formattedMinCrypto,
        minMoney: formattedMinMoney,
        network: crypto.network,
        coin: crypto.coin,
      },
    );
  } else if (formattedMinCrypto) {
    description = t(
      '订单以人民币计价，最低交易金额为 {{minCrypto}} {{coin}}（具体以收银台实时换算为准）。请使用 {{network}} 网络支付 {{coin}}，并核对收银台的代币合约、地址和精确数量；到账确认后自动更新订单，请勿跨链或重复转账。',
      {
        minCrypto: formattedMinCrypto,
        network: crypto.network,
        coin: crypto.coin,
      },
    );
  } else if (formattedMinMoney) {
    description = t(
      '订单以人民币计价，最低实付金额为 {{minMoney}}。请使用 {{network}} 网络支付 {{coin}}，并核对收银台的代币合约、地址和精确数量；到账确认后自动更新订单，请勿跨链或重复转账。',
      {
        minMoney: formattedMinMoney,
        network: crypto.network,
        coin: crypto.coin,
      },
    );
  } else {
    description = t(
      '订单以人民币计价。请使用 {{network}} 网络支付 {{coin}}，并核对收银台的代币合约、地址和精确数量；到账确认后自动更新订单，请勿跨链或重复转账。',
      { network: crypto.network, coin: crypto.coin },
    );
  }

  return (
    <Banner
      type='info'
      closeIcon={null}
      className='wallet-crypto-notice'
      description={description}
    />
  );
}
