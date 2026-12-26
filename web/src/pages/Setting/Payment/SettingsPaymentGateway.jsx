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

import { EpayWalletManager } from './EpayWalletManager';
import React, { useEffect, useState, useRef } from 'react';
import {
  Button,
  Form,
  Input,
  InputNumber,
  Row,
  Col,
  Typography,
  Spin,
  Switch,
} from '@douyinfe/semi-ui';
const { Text } = Typography;
import {
  API,
  removeTrailingSlash,
  showError,
  showSuccess,
  verifyJSON,
} from '../../../helpers';
import { useTranslation } from 'react-i18next';
import {
  DEFAULT_EPAY_CRYPTO_MIN_AMOUNT,
  EPAY_CRYPTO_METHODS,
  MAX_PAY_METHOD_MIN_TOPUP,
  formatThresholdValue,
  getEpayCryptoThresholds,
  isEpayCryptoEnabled,
  parseEpayMethods,
  setEpayCryptoEnabled,
  setEpayCryptoThresholds,
} from '../../../helpers/epayMethods';

function formatPayMethodsValidationError(error, t) {
  switch (error?.code) {
    case 'empty_type':
      return t('充值方式第 {{index}} 项缺少有效的 type 字段', {
        index: error.index || 1,
      });
    case 'duplicate_type':
      return t('充值方式存在重复的 type：{{type}}', {
        type: error.methodType || '',
      });
    case 'invalid_min_topup':
      return t('充值方式 {{type}} 的 min_topup 须为 0 至 {{max}} 的整数', {
        type: error.methodType || '',
        max: MAX_PAY_METHOD_MIN_TOPUP,
      });
    case 'invalid_min_money':
      return t('充值方式 {{type}} 的 min_money 须为非负数字且最多 2 位小数', {
        type: error.methodType || '',
      });
    case 'invalid_min_crypto_amount':
      return t(
        '充值方式 {{type}} 的 min_crypto_amount 须为非负数字且最多 6 位小数',
        { type: error.methodType || '' },
      );
    default:
      return t(
        '充值方式设置须为 JSON 数组，且每项的 type 及其他字段均为字符串',
      );
  }
}

export default function SettingsPaymentGateway(props) {
  const { t } = useTranslation();
  const [walletState, setWalletState] = useState(null);
  const [loading, setLoading] = useState(false);
  const [inputs, setInputs] = useState({
    PayAddress: '',
    EpayId: '',
    EpayKey: '',
    Price: 7.3,
    MinTopUp: 1,
    TopupGroupRatio: '',
    CustomCallbackAddress: '',
    PayMethods: '',
    AmountOptions: '',
    AmountDiscount: '',
  });
  const [originInputs, setOriginInputs] = useState({});
  const [cryptoMinAmountText, setCryptoMinAmountText] = useState('');
  const cryptoMinAmountDirtyRef = useRef(false);
  const formApiRef = useRef(null);

  useEffect(() => {
    if (props.options && formApiRef.current) {
      const currentInputs = {
        PayAddress: props.options.PayAddress || '',
        EpayId: props.options.EpayId || '',
        EpayKey: props.options.EpayKey || '',
        Price:
          props.options.Price !== undefined
            ? parseFloat(props.options.Price)
            : 7.3,
        MinTopUp:
          props.options.MinTopUp !== undefined
            ? parseFloat(props.options.MinTopUp)
            : 1,
        TopupGroupRatio: props.options.TopupGroupRatio || '',
        CustomCallbackAddress: props.options.CustomCallbackAddress || '',
        PayMethods: props.options.PayMethods || '',
        AmountOptions: props.options.AmountOptions || '',
        AmountDiscount: props.options.AmountDiscount || '',
      };

      // 美化 JSON 展示
      try {
        if (currentInputs.AmountOptions) {
          currentInputs.AmountOptions = JSON.stringify(
            JSON.parse(currentInputs.AmountOptions),
            null,
            2,
          );
        }
      } catch {}
      try {
        if (currentInputs.AmountDiscount) {
          currentInputs.AmountDiscount = JSON.stringify(
            JSON.parse(currentInputs.AmountDiscount),
            null,
            2,
          );
        }
      } catch {}

      setInputs(currentInputs);
      setOriginInputs({ ...currentInputs });
      formApiRef.current.setValues(currentInputs);
    }
  }, [props.options]);

  const cryptoThresholds = getEpayCryptoThresholds(inputs.PayMethods);
  const hasEnabledCrypto = cryptoThresholds.enabledCount > 0;
  const configuredCryptoMinAmount = hasEnabledCrypto
    ? cryptoThresholds.configuredMinCrypto
    : null;
  const effectiveCryptoMinAmount = hasEnabledCrypto
    ? cryptoThresholds.minCryptoAmount
    : DEFAULT_EPAY_CRYPTO_MIN_AMOUNT;
  const effectiveCryptoMinMoney = hasEnabledCrypto
    ? cryptoThresholds.minMoney
    : null;

  useEffect(() => {
    const syncedText =
      configuredCryptoMinAmount === null
        ? ''
        : formatThresholdValue(configuredCryptoMinAmount, 6);
    cryptoMinAmountDirtyRef.current = false;
    setCryptoMinAmountText((prev) => {
      const trimmedPrev = prev.trim();
      if (
        trimmedPrev !== '' &&
        /^\d+(\.\d{0,6})?$/.test(trimmedPrev) &&
        formatThresholdValue(Number(trimmedPrev), 6) === syncedText
      ) {
        return prev;
      }
      return syncedText;
    });
  }, [configuredCryptoMinAmount, hasEnabledCrypto]);
  const usdExchangeRate =
    Number(props.options?.USDExchangeRate) > 0
      ? Number(props.options.USDExchangeRate)
      : 7.3;
  const referenceCryptoCny =
    Number(effectiveCryptoMinAmount) > 0
      ? (
          Math.ceil(
            Number(effectiveCryptoMinAmount) * usdExchangeRate * 100 - 1e-9,
          ) / 100
        ).toFixed(2)
      : '';

  const handleFormChange = (values) => {
    // Semi may reuse its values object; derive the switch from a fresh snapshot.
    setInputs({ ...values });
  };

  const toggleCrypto = (type, enabled) => {
    try {
      const payMethods = setEpayCryptoEnabled(
        inputs.PayMethods,
        type,
        enabled,
        hasEnabledCrypto
          ? {
              minCryptoAmount: configuredCryptoMinAmount,
              minMoney: effectiveCryptoMinMoney,
            }
          : {},
      );
      formApiRef.current.setValue('PayMethods', payMethods);
    } catch (error) {
      showError(formatPayMethodsValidationError(error, t));
    }
  };

  const updateCryptoMinAmount = (value) => {
    if (!hasEnabledCrypto) return;
    const raw =
      value === '' || value === null || value === undefined
        ? ''
        : String(value).trim();
    if (raw !== '' && !/^\d*(\.\d{0,6})?$/.test(raw)) return;
    cryptoMinAmountDirtyRef.current = true;
    setCryptoMinAmountText(raw);
    if (raw !== '' && !/^\d+(\.\d{1,6})?$/.test(raw)) return;
    const normalized = raw === '' ? null : raw;
    try {
      const payMethods = setEpayCryptoThresholds(inputs.PayMethods, {
        minCryptoAmount: normalized,
      });
      formApiRef.current.setValue('PayMethods', payMethods);
    } catch (error) {
      showError(formatPayMethodsValidationError(error, t));
    }
  };

  const handleCryptoMinAmountBlur = () => {
    if (!hasEnabledCrypto || !cryptoMinAmountDirtyRef.current) return;
    cryptoMinAmountDirtyRef.current = false;
    const raw = cryptoMinAmountText.trim();
    if (raw === '') return;
    const normalizedRaw = /^\.\d{1,6}$/.test(raw) ? `0${raw}` : raw;
    const stripped = normalizedRaw.replace(/\.$/, '');
    if (/^\d+(\.\d{1,6})?$/.test(stripped)) {
      const formatted = formatThresholdValue(Number(stripped), 6);
      setCryptoMinAmountText(formatted);
      if (stripped !== raw) {
        try {
          const payMethods = setEpayCryptoThresholds(inputs.PayMethods, {
            minCryptoAmount: formatted,
          });
          formApiRef.current.setValue('PayMethods', payMethods);
        } catch (error) {
          showError(formatPayMethodsValidationError(error, t));
        }
      }
    } else {
      setCryptoMinAmountText(
        configuredCryptoMinAmount === null
          ? ''
          : String(configuredCryptoMinAmount),
      );
    }
  };

  const updateCryptoMinMoney = (value) => {
    if (!hasEnabledCrypto) return;
    const normalized =
      value === '' || value === null || value === undefined
        ? null
        : Number(value);
    if (normalized !== null && (!Number.isFinite(normalized) || normalized < 0))
      return;
    try {
      const payMethods = setEpayCryptoThresholds(inputs.PayMethods, {
        minMoney: normalized,
      });
      formApiRef.current.setValue('PayMethods', payMethods);
    } catch (error) {
      showError(formatPayMethodsValidationError(error, t));
    }
  };

  const submitPayAddress = async () => {
    if (props.options.ServerAddress === '') {
      showError(t('请先填写服务器地址'));
      return;
    }

    if (originInputs['TopupGroupRatio'] !== inputs.TopupGroupRatio) {
      if (!verifyJSON(inputs.TopupGroupRatio)) {
        showError(t('充值分组倍率不是合法的 JSON 字符串'));
        return;
      }
    }

    if (originInputs['PayMethods'] !== inputs.PayMethods) {
      try {
        parseEpayMethods(inputs.PayMethods);
      } catch (error) {
        showError(formatPayMethodsValidationError(error, t));
        return;
      }
    }

    if (
      originInputs['AmountOptions'] !== inputs.AmountOptions &&
      inputs.AmountOptions.trim() !== ''
    ) {
      if (!verifyJSON(inputs.AmountOptions)) {
        showError(t('自定义充值数量选项不是合法的 JSON 数组'));
        return;
      }
    }

    if (
      originInputs['AmountDiscount'] !== inputs.AmountDiscount &&
      inputs.AmountDiscount.trim() !== ''
    ) {
      if (!verifyJSON(inputs.AmountDiscount)) {
        showError(t('充值金额折扣配置不是合法的 JSON 对象'));
        return;
      }
    }

    setLoading(true);
    try {
      const options = [
        { key: 'PayAddress', value: removeTrailingSlash(inputs.PayAddress) },
      ];

      if (inputs.EpayId !== '') {
        options.push({ key: 'EpayId', value: inputs.EpayId });
      }
      if (inputs.EpayKey !== undefined && inputs.EpayKey !== '') {
        options.push({ key: 'EpayKey', value: inputs.EpayKey });
      }
      if (inputs.Price !== '') {
        options.push({ key: 'Price', value: inputs.Price.toString() });
      }
      if (inputs.MinTopUp !== '') {
        options.push({ key: 'MinTopUp', value: inputs.MinTopUp.toString() });
      }
      if (inputs.CustomCallbackAddress !== '') {
        options.push({
          key: 'CustomCallbackAddress',
          value: inputs.CustomCallbackAddress,
        });
      }
      if (originInputs['TopupGroupRatio'] !== inputs.TopupGroupRatio) {
        options.push({ key: 'TopupGroupRatio', value: inputs.TopupGroupRatio });
      }
      if (originInputs['PayMethods'] !== inputs.PayMethods) {
        options.push({
          key: 'PayMethods',
          value: JSON.stringify(parseEpayMethods(inputs.PayMethods)),
        });
      }
      if (originInputs['AmountOptions'] !== inputs.AmountOptions) {
        options.push({
          key: 'payment_setting.amount_options',
          value: inputs.AmountOptions,
        });
      }
      if (originInputs['AmountDiscount'] !== inputs.AmountDiscount) {
        options.push({
          key: 'payment_setting.amount_discount',
          value: inputs.AmountDiscount,
        });
      }

      // 发送请求
      const requestQueue = options.map((opt) =>
        API.put('/api/option/', {
          key: opt.key,
          value: opt.value,
        }),
      );

      const results = await Promise.all(requestQueue);

      // 检查所有请求是否成功
      const errorResults = results.filter((res) => !res.data.success);
      if (errorResults.length > 0) {
        errorResults.forEach((res) => {
          showError(res.data.message);
        });
      } else {
        showSuccess(t('更新成功'));
        // 更新本地存储的原始值
        setOriginInputs({ ...inputs });
        props.refresh && props.refresh();
      }
    } catch (error) {
      showError(t('更新失败'));
    }
    setLoading(false);
  };

  return (
    <Spin spinning={loading}>
      <Form
        initValues={inputs}
        onValueChange={handleFormChange}
        getFormApi={(api) => (formApiRef.current = api)}
      >
        <Form.Section text={t('支付设置')}>
          <Text>
            {t(
              '（当前仅支持易支付接口，默认使用上方服务器地址作为回调地址！）',
            )}
          </Text>
          <Row gutter={{ xs: 8, sm: 16, md: 24, lg: 24, xl: 24, xxl: 24 }}>
            <Col xs={24} sm={24} md={8} lg={8} xl={8}>
              <Form.Input
                field='PayAddress'
                label={t('支付地址')}
                placeholder={t('例如：https://yourdomain.com')}
              />
            </Col>
            <Col xs={24} sm={24} md={8} lg={8} xl={8}>
              <Form.Input
                field='EpayId'
                label={t('易支付商户ID')}
                placeholder={t('例如：0001')}
              />
            </Col>
            <Col xs={24} sm={24} md={8} lg={8} xl={8}>
              <Form.Input
                field='EpayKey'
                label={t('易支付商户密钥')}
                placeholder={t('敏感信息不会发送到前端显示')}
                type='password'
              />
            </Col>
          </Row>
          <Row
            gutter={{ xs: 8, sm: 16, md: 24, lg: 24, xl: 24, xxl: 24 }}
            style={{ marginTop: 16 }}
          >
            <Col xs={24} sm={24} md={8} lg={8} xl={8}>
              <Form.Input
                field='CustomCallbackAddress'
                label={t('回调地址')}
                placeholder={t('例如：https://yourdomain.com')}
              />
            </Col>
            <Col xs={24} sm={24} md={8} lg={8} xl={8}>
              <Form.InputNumber
                field='Price'
                precision={2}
                label={t('充值价格（x元/美金）')}
                placeholder={t('例如：7，就是7元/美金')}
              />
            </Col>
            <Col xs={24} sm={24} md={8} lg={8} xl={8}>
              <Form.InputNumber
                field='MinTopUp'
                label={t('最低充值美元数量')}
                placeholder={t('例如：2，就是最低充值2$')}
              />
            </Col>
          </Row>
          <Form.TextArea
            field='TopupGroupRatio'
            label={t('充值分组倍率')}
            placeholder={t('为一个 JSON 文本，键为组名称，值为倍率')}
            autosize
          />
          <Form.TextArea
            field='PayMethods'
            label={t('充值方式设置')}
            placeholder={t('为一个 JSON 文本')}
            autosize
          />
          <Form.Slot label={t('虚拟币支付')}>
            <EpayWalletManager state={walletState} onState={setWalletState} />
            {['USDT', 'USDC'].map((coin) => (
              <div key={coin} className='mb-4'>
                <Text strong>{coin}</Text>
                <div className='grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-3 gap-3 mt-2'>
                  {EPAY_CRYPTO_METHODS.filter(
                    (method) => method.coin === coin,
                  ).map((method) => (
                    <div key={method.type} className='flex items-center gap-3'>
                      <Switch
                        checked={isEpayCryptoEnabled(
                          inputs.PayMethods,
                          method.type,
                        )}
                        onChange={(enabled) =>
                          toggleCrypto(method.type, enabled)
                        }
                        disabled={
                          loading ||
                          (!isEpayCryptoEnabled(
                            inputs.PayMethods,
                            method.type,
                          ) &&
                            (!walletState ||
                              walletState.failed ||
                              (walletState.configured &&
                                !walletState.networks.some(
                                  (n) => n.type === method.type && n.ready,
                                ))))
                        }
                        aria-label={t('启用 {{method}}', {
                          method: method.name,
                        })}
                      />
                      <Text>{method.network}</Text>
                    </div>
                  ))}
                </div>
              </div>
            ))}
            <div className='mt-3 mb-3 pt-3 border-t border-[var(--semi-color-border)]'>
              <Row gutter={{ xs: 8, sm: 16, md: 24 }}>
                <Col xs={24} sm={12} md={8}>
                  <div className='mb-1'>
                    <Text strong>{t('最低稳定币交易金额（USDT / USDC）')}</Text>
                  </div>
                  <Input
                    value={cryptoMinAmountText}
                    inputMode='decimal'
                    disabled={loading || !hasEnabledCrypto}
                    style={{ width: '100%' }}
                    placeholder={t('默认 5，填 0 关闭提示')}
                    onChange={updateCryptoMinAmount}
                    onBlur={handleCryptoMinAmountBlur}
                  />
                </Col>
                <Col xs={24} sm={12} md={8}>
                  <div className='mb-1'>
                    <Text strong>{t('最低实付金额（CNY，选填）')}</Text>
                  </div>
                  <InputNumber
                    value={effectiveCryptoMinMoney ?? ''}
                    min={0}
                    precision={2}
                    disabled={loading || !hasEnabledCrypto}
                    style={{ width: '100%' }}
                    placeholder={
                      referenceCryptoCny
                        ? t('例如：{{amount}}（留空仅提示不拦截）', {
                            amount: referenceCryptoCny,
                          })
                        : t('留空仅提示不拦截')
                    }
                    onChange={updateCryptoMinMoney}
                  />
                </Col>
              </Row>
              {!hasEnabledCrypto && (
                <Text type='tertiary' size='small' className='block mt-2'>
                  {t('请先开启至少一个 USDT / USDC 网络开关后再配置门槛。')}
                </Text>
              )}
              {(cryptoThresholds.mixedMinCrypto ||
                cryptoThresholds.mixedMinMoney) && (
                <Text type='warning' size='small' className='block mt-2'>
                  {t(
                    '部分网络在上方 JSON 中单独设置了门槛，修改此处会统一更新全部已启用稳定币网络。',
                  )}
                </Text>
              )}
              <Text type='tertiary' size='small' className='block mt-2'>
                {referenceCryptoCny
                  ? t(
                      '按当前站点参考汇率（1 USD ≈ ¥{{rate}}），{{amount}} USDT/USDC 约 ¥{{cny}}。留空最低实付金额时前端仅作提醒不阻断；填写后余额充值与套餐购买低于该实付金额均会被拦截。',
                      {
                        rate: usdExchangeRate,
                        amount: effectiveCryptoMinAmount,
                        cny: referenceCryptoCny,
                      },
                    )
                  : t(
                      '填 0 可关闭最低稳定币交易金额提示；填写最低实付金额后，余额充值与套餐购买低于该实付金额均会被拦截。',
                    )}
              </Text>
            </div>
            <div className='mt-2 space-y-1'>
              {!walletState?.configured && (
                <Text type='secondary' className='block'>
                  {t(
                    '复用上方易支付地址、商户 ID 和密钥。请先在 Epay 商户中心为每个币种和网络完成 BEpusdt 到账测试、启用并设为该组合的默认通道，再打开对应开关。',
                  )}
                </Text>
              )}
              <Text type='secondary' className='block'>
                {t(
                  '订单按人民币计价，客户使用所选网络的 USDT 或 USDC 付款。BEpusdt、钱包及各链代币合约在 Epay / 网关配置；同名代币的跨链版本不一定通用。',
                )}
              </Text>
              <Text type='tertiary' className='block'>
                {t(
                  '开关与充值方式设置同步，保存后同时用于余额充值和套餐购买；关闭不影响已创建订单的到账通知。',
                )}
              </Text>
            </div>
          </Form.Slot>

          <Row
            gutter={{ xs: 8, sm: 16, md: 24, lg: 24, xl: 24, xxl: 24 }}
            style={{ marginTop: 16 }}
          >
            <Col span={24}>
              <Form.TextArea
                field='AmountOptions'
                label={t('自定义充值数量选项')}
                placeholder={t(
                  '为一个 JSON 数组，例如：[10, 20, 50, 100, 200, 500]',
                )}
                autosize
                extraText={t(
                  '设置用户可选择的充值数量选项，例如：[10, 20, 50, 100, 200, 500]',
                )}
              />
            </Col>
          </Row>

          <Row
            gutter={{ xs: 8, sm: 16, md: 24, lg: 24, xl: 24, xxl: 24 }}
            style={{ marginTop: 16 }}
          >
            <Col span={24}>
              <Form.TextArea
                field='AmountDiscount'
                label={t('充值金额折扣配置')}
                placeholder={t(
                  '为一个 JSON 对象，例如：{"100": 0.95, "200": 0.9, "500": 0.85}',
                )}
                autosize
                extraText={t(
                  '设置不同充值金额对应的折扣，键为充值金额，值为折扣率，例如：{"100": 0.95, "200": 0.9, "500": 0.85}',
                )}
              />
            </Col>
          </Row>

          <Button onClick={submitPayAddress}>{t('更新支付设置')}</Button>
        </Form.Section>
      </Form>
    </Spin>
  );
}
