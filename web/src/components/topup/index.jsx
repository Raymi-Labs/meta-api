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

import { paymentCentsToQuota } from '../../helpers/quota';
import React, {
  useCallback,
  useEffect,
  useState,
  useContext,
  useRef,
} from 'react';
import { useSearchParams } from 'react-router-dom';
import {
  API,
  showError,
  showInfo,
  showSuccess,
  getCurrencyConfig,
  renderQuota,
  renderQuotaWithAmount,
  getQuotaPerUnit,
  setUserData,
  timestamp2string,
  isRootUser,
} from '../../helpers';
import {
  displayAmountToQuota,
  quotaToDisplayAmount,
} from '../../helpers/quota';
import {
  createPaymentQuote,
  formatPaymentMoney,
} from '../../helpers/paymentCurrency';
import {
  redirectToPayment,
  submitPaymentForm,
} from '../../helpers/paymentNavigation';
import { Button, Modal, Select } from '@douyinfe/semi-ui';
import { useTranslation } from 'react-i18next';
import { useDebouncedCallback } from 'use-debounce';
import { BellRing } from 'lucide-react';
import { copy } from '../../helpers/clipboard';
import RedemptionCard from './RedemptionCard';
import WalletToolbar from './WalletToolbar';
import {
  computeMinimumEligibleCount,
  estimatePrice,
  evaluatePaymentThresholds,
  paymentBucket,
  quoteBasis,
  formatInteger,
  formatPresetQuota,
  meetsPaymentMinimum,
  resolveEffectiveMinTopUp,
  resolvePayMethod,
} from './walletFormat';
import { UserContext } from '../../context/User';
import { StatusContext } from '../../context/Status';
import {
  AFF_WITHDRAWAL_MINIMUM_PAYMENT_CNY,
  AFF_WITHDRAWAL_MINIMUM_QUOTA,
  meetsAffWithdrawalMinimum,
} from '../../constants';

import { useVisibleRefresh } from '../../hooks/common/useVisibleRefresh';
import RechargeCard from './RechargeCard';
import WalletOverview from './WalletOverview';
import './wallet.css';
import InvitationCard from './InvitationCard';
import TransferModal from './modals/TransferModal';
import WithdrawalModal from './modals/WithdrawalModal';
import PaymentConfirmModal from './modals/PaymentConfirmModal';
import TopupHistoryModal from './modals/TopupHistoryModal';
import InviteCommissionModal from './modals/InviteCommissionModal';
import WalletRedemptionModal from './modals/WalletRedemptionModal';
import SubscriptionIssuanceModal from '../subscriptions/SubscriptionIssuanceModal';

const EMPTY_PAYMENT_QUOTE = Object.freeze({
  amount: 0,
  currency: '',
  estimated: true,
});

const roundCurrencyAmountUp = (amount) => {
  const numericAmount = Number(amount || 0);
  const cents = Math.round(numericAmount * 100);
  return Math.ceil(cents - 0.01) / 100;
};

const roundCurrencyAmountDown = (amount) => {
  const numericAmount = Number(amount || 0);
  return Math.floor(numericAmount * 100 + 1e-8) / 100;
};

const getInviteOrigin = (serverAddress = '') => {
  const configuredOrigin = String(serverAddress || '')
    .trim()
    .replace(/\/+$/, '');
  if (configuredOrigin) return configuredOrigin;
  return window.location.origin.replace(/\/$/, '');
};

const TopUpContent = () => {
  const { t, i18n } = useTranslation();
  const [userState, userDispatch] = useContext(UserContext);
  const [statusState] = useContext(StatusContext);

  const [redemptionCode, setRedemptionCode] = useState('');
  const [paymentQuote, setPaymentQuote] = useState(EMPTY_PAYMENT_QUOTE);
  const initialCurrency = getCurrencyConfig();
  const initialMinTopUp =
    resolveEffectiveMinTopUp(
      statusState?.status?.min_topup || 1,
      'epay',
      initialCurrency.type,
      getQuotaPerUnit(),
    ) || 1;
  const [minTopUp, setMinTopUp] = useState(initialMinTopUp);
  const [gatewayMinTopUps, setGatewayMinTopUps] = useState({
    epay: initialMinTopUp,
    stripe: initialMinTopUp,
    waffo: 1,
  });
  const [topUpCount, setTopUpCount] = useState(initialMinTopUp);
  const [topUpLink, setTopUpLink] = useState(
    statusState?.status?.top_up_link || '',
  );
  const [enableOnlineTopUp, setEnableOnlineTopUp] = useState(
    statusState?.status?.enable_online_topup || false,
  );

  const [enableStripeTopUp, setEnableStripeTopUp] = useState(
    statusState?.status?.enable_stripe_topup || false,
  );
  const [statusLoading, setStatusLoading] = useState(true);
  const [topupInfoLoading, setTopupInfoLoading] = useState(true);
  const [topupInfoError, setTopupInfoError] = useState(false);

  // Creem 状态
  const [creemProducts, setCreemProducts] = useState([]);
  const [enableCreemTopUp, setEnableCreemTopUp] = useState(false);
  const [creemOpen, setCreemOpen] = useState(false);
  const [selectedCreemProduct, setSelectedCreemProduct] = useState(null);
  const [enableWaffoTopUp, setEnableWaffoTopUp] = useState(false);
  const [quoteBases, setQuoteBases] = useState({});

  const [isSubmitting, setIsSubmitting] = useState(false);
  const [open, setOpen] = useState(false);
  const [payWay, setPayWay] = useState('');
  const [payMethodManual, setPayMethodManual] = useState(false);
  const [customAmountActive, setCustomAmountActive] = useState(false);
  const [amountLoading, setAmountLoading] = useState(false);
  const [paymentLoading, setPaymentLoading] = useState(false);
  const [confirmLoading, setConfirmLoading] = useState(false);
  const [payMethods, setPayMethods] = useState([]);

  const aliveRef = useRef(true);
  const quotaRequestRef = useRef(0);
  const [balanceLoading, setBalanceLoading] = useState(true);
  const [balanceError, setBalanceError] = useState(false);
  const paymentBusyRef = useRef(false);
  const paymentSessionRef = useRef(0);
  const keepConfirmOpenRef = useRef(false);
  const redeemBusyRef = useRef(false);
  const [confirmedPayment, setConfirmedPayment] = useState(null);
  const currentPaymentRef = useRef(null);
  currentPaymentRef.current = { count: topUpCount, way: payWay };
  const affOriginRef = useRef('');
  const amountRequestRef = useRef(0);

  const resetPaymentQuote = useCallback(() => {
    amountRequestRef.current += 1;
    setPaymentQuote(EMPTY_PAYMENT_QUOTE);
    setAmountLoading(false);
  }, []);

  // 邀请状态
  const [affLink, setAffLink] = useState('');
  const [affCode, setAffCode] = useState('');
  const [openTransfer, setOpenTransfer] = useState(false);
  const [openWithdrawal, setOpenWithdrawal] = useState(false);
  const [openInviteCommissions, setOpenInviteCommissions] = useState(false);
  const [openWalletRedemption, setOpenWalletRedemption] = useState(false);
  const [withdrawalTier, setWithdrawalTier] = useState(null);
  const [withdrawalSubmitting, setWithdrawalSubmitting] = useState(false);
  const [alipayAccount, setAlipayAccount] = useState('');
  const [alipayName, setAlipayName] = useState('');
  const [transferAmount, setTransferAmount] = useState(() => {
    const minTransferAmount = quotaToDisplayAmount(getQuotaPerUnit());
    return getCurrencyConfig().type === 'TOKENS'
      ? minTransferAmount
      : roundCurrencyAmountUp(minTransferAmount);
  });
  const [withdrawalAmount, setWithdrawalAmount] = useState(() => {
    const minWithdrawalAmount = quotaToDisplayAmount(
      AFF_WITHDRAWAL_MINIMUM_QUOTA,
    );
    return getCurrencyConfig().type === 'TOKENS'
      ? minWithdrawalAmount
      : roundCurrencyAmountUp(minWithdrawalAmount);
  });
  const [historyInitialTab, setHistoryInitialTab] = useState('records');

  // 计费弹窗状态
  const [openHistory, setOpenHistory] = useState(false);
  const [redeemTargetModalOpen, setRedeemTargetModalOpen] = useState(false);
  const [redeemTargetOptions, setRedeemTargetOptions] = useState([]);
  const [redeemTargetPlanTitle, setRedeemTargetPlanTitle] = useState('');
  const [selectedRenewTargetId, setSelectedRenewTargetId] = useState(0);

  // 套餐兑换方式选择弹窗状态
  const [purchaseModeModalOpen, setPurchaseModeModalOpen] = useState(false);
  const [purchaseModePlanTitle, setPurchaseModePlanTitle] = useState('');
  const [selectedPurchaseMode, setSelectedPurchaseMode] = useState('stack');
  const [pendingSubscriptionIssuances, setPendingSubscriptionIssuances] =
    useState([]);
  const [subscriptionIssuanceId, setSubscriptionIssuanceId] = useState(0);
  const [subscriptionIssuanceVisible, setSubscriptionIssuanceVisible] =
    useState(false);

  // 订阅状态
  const [subscriptionPlans, setSubscriptionPlans] = useState([]);
  const [subscriptionLoading, setSubscriptionLoading] = useState(true);
  const [billingPreference, setBillingPreference] =
    useState('subscription_first');
  const [activeSubscriptions, setActiveSubscriptions] = useState([]);
  const [activeQuantityByPlan, setActiveQuantityByPlan] = useState({});
  const [stripeRenewals, setStripeRenewals] = useState([]);
  const [stripeSubscriptionsEnabled, setStripeSubscriptionsEnabled] =
    useState(false);
  const [allSubscriptions, setAllSubscriptions] = useState([]);

  // 预设充值金额选项
  const [presetAmounts, setPresetAmounts] = useState([]);
  const [selectedPreset, setSelectedPreset] = useState(null);

  // 充值配置数据
  const [topupInfo, setTopupInfo] = useState({
    amount_options: [],
    discount: {},
    usd_exchange_rate: 0,
    epay_unit_price: '',
  });

  const usdExchangeRate =
    Number(topupInfo.usd_exchange_rate) ||
    Number(statusState?.status?.usd_exchange_rate) ||
    7.3;

  const activeMinTopUp = payWay
    ? gatewayMinTopUps[paymentBucket(payWay)] || minTopUp
    : minTopUp;

  const getBucketBasis = useCallback(
    (bucket) => {
      if (quoteBases[bucket]) return quoteBases[bucket];
      if (bucket === 'epay') {
        const currency = getCurrencyConfig();
        const quotaPerUnit = getQuotaPerUnit();
        const exactPrice =
          topupInfo.epay_unit_price && Number(topupInfo.epay_unit_price) > 0
            ? String(topupInfo.epay_unit_price)
            : Number(statusState?.status?.price) > 0
              ? String(statusState.status.price)
              : '';
        if (!exactPrice) return null;
        return {
          exactUnitPrice: exactPrice,
          unitRate:
            Number(exactPrice) /
            (currency.type === 'TOKENS' ? quotaPerUnit : 1),
          currency: 'CNY',
        };
      }
      return null;
    },
    [quoteBases, statusState?.status?.price, topupInfo.epay_unit_price],
  );

  const estimateMoneyForMethod = useCallback(
    (method, count) => {
      if (!method?.type) return null;
      const numericCount = Number(count);
      if (!Number.isFinite(numericCount) || numericCount <= 0) return null;
      if (
        !amountLoading &&
        paymentQuote.count === numericCount &&
        paymentQuote.method === method.type &&
        paymentQuote.amount > 0
      ) {
        return { amount: paymentQuote.amount, currency: paymentQuote.currency };
      }
      const bucket = paymentBucket(method.type);
      const basis = getBucketBasis(bucket);
      const discount = topupInfo.discount?.[numericCount] || 1;
      const currency = getCurrencyConfig();
      const amount = estimatePrice(basis, numericCount, discount, {
        currencyType: currency.type,
        quotaPerUnit: getQuotaPerUnit(),
      });
      if (!amount || amount <= 0) return null;
      return { amount, currency: basis?.currency || '' };
    },
    [amountLoading, getBucketBasis, paymentQuote, topupInfo.discount],
  );

  const isPayMethodEnabled = (paymentMethod) => {
    if (!paymentMethod) return false;
    if (paymentMethod === 'stripe') return enableStripeTopUp;
    if (paymentMethod === 'waffo' || paymentMethod.startsWith('waffo:')) {
      return enableWaffoTopUp;
    }
    return enableOnlineTopUp;
  };

  const canUsePayMethodForAmount = (paymentMethod, amountValue) => {
    if (!paymentMethod || !isPayMethodEnabled(paymentMethod)) return false;
    const payMethod = payMethods.find((item) => item.type === paymentMethod);
    const currency = getCurrencyConfig();
    return (
      !!payMethod &&
      meetsPaymentMinimum(payMethod, amountValue, {
        currencyType: currency.type,
        quotaPerUnit: getQuotaPerUnit(),
        gatewayMinTopUps,
      })
    );
  };

  const topUp = async (renewTargetSubscriptionId = 0, purchaseMode = '') => {
    if (!aliveRef.current || redeemBusyRef.current) return;
    const code = redemptionCode.trim();
    if (!code) {
      showInfo(t('请输入兑换码！'));
      return;
    }
    redeemBusyRef.current = true;
    setIsSubmitting(true);
    try {
      const payload = {
        key: code,
        renew_target_subscription_id: renewTargetSubscriptionId || 0,
      };
      if (purchaseMode) {
        payload.purchase_mode = purchaseMode;
      }
      const res = await API.post('/api/user/redeem', payload, {
        skipErrorHandler: true,
      });
      if (!aliveRef.current) return;
      const { success, message, data } = res.data;
      if (success) {
        showSuccess(t('兑换成功！'));
        if (data?.benefit_type === 'subscription') {
          setSubscriptionIssuanceId(Number(data?.issuance_id || 0));
          setSubscriptionIssuanceVisible(true);
          Modal.success({
            title: t('套餐待发放已创建'),
            content:
              data?.action_summary ||
              t('已生成套餐待发放记录，请继续选择叠加或续费方式。'),
            centered: true,
          });
          await getSubscriptionSelf();
        } else {
          Modal.success({
            title: t('兑换成功！'),
            content: t('成功兑换额度：') + renderQuota(data?.quota_added || 0),
            centered: true,
          });
          // Refresh both quota fields from the server; a redeemed code may not be transferable.
          await getUserQuota();
        }
        setRedemptionCode('');
        setRedeemTargetModalOpen(false);
        setRedeemTargetOptions([]);
        setRedeemTargetPlanTitle('');
        setSelectedRenewTargetId(0);
        setPurchaseModeModalOpen(false);
        setPurchaseModePlanTitle('');
        setSelectedPurchaseMode('stack');
      } else {
        if (data?.code === 'redeem_select_purchase_mode') {
          setPurchaseModePlanTitle(data?.plan_title || '');
          setSelectedPurchaseMode('stack');
          setPurchaseModeModalOpen(true);
          return;
        }
        if (data?.code === 'redeem_select_renew_target') {
          const options = (data?.options || [])
            .map((item) => item?.subscription)
            .filter(Boolean);
          setRedeemTargetOptions(options);
          setRedeemTargetPlanTitle(data?.plan_title || '');
          setSelectedRenewTargetId(Number(options?.[0]?.id || 0));
          setRedeemTargetModalOpen(true);
          return;
        }
        showError(message);
      }
    } catch (err) {
      const status = err?.response?.status;
      const body = err?.response?.data;
      if (status === 429 || body?.error?.code === 'rate_limited') {
        const retry = Number(body?.error?.retry_after) || 60;
        const scope = body?.error?.scope;
        if (scope === 'RDF') {
          showError(t('兑换失败次数过多，{{sec}} 秒后再试', { sec: retry }));
        } else {
          showError(t('兑换次数过于频繁，{{sec}} 秒后再试', { sec: retry }));
        }
      } else {
        showError(t('请求失败'));
      }
    } finally {
      redeemBusyRef.current = false;
      if (aliveRef.current) setIsSubmitting(false);
    }
  };

  const openTopUpLink = () => {
    if (!topUpLink) {
      showError(t('超级管理员未设置充值链接！'));
      return;
    }
    window.open(topUpLink, '_blank');
  };

  const fetchQuotedAmount = async (
    value,
    paymentMethod = payWay,
    options = {},
  ) => {
    const { showErrorToast = false } = options;
    const normalizedValue = Number(value ?? topUpCount);
    if (!paymentMethod) {
      resetPaymentQuote();
      return null;
    }

    const requestId = amountRequestRef.current + 1;
    amountRequestRef.current = requestId;
    setAmountLoading(true);

    try {
      const endpoint =
        paymentMethod === 'stripe'
          ? '/api/user/stripe/amount'
          : paymentMethod === 'waffo' || paymentMethod.startsWith('waffo:')
            ? '/api/user/waffo/amount'
            : '/api/user/amount';
      const res = await API.post(endpoint, {
        amount: parseFloat(normalizedValue),
      });
      if (requestId !== amountRequestRef.current) return null;
      if (res?.data?.message === 'success') {
        const quote = createPaymentQuote(
          res.data.data,
          res.data.currency,
          paymentMethod,
          res.data.estimated,
        );
        if (quote) {
          setPaymentQuote({
            ...quote,
            count: normalizedValue,
            method: paymentMethod,
          });
          const bucket = paymentBucket(paymentMethod);
          const currency = getCurrencyConfig();
          const basis = quoteBasis(
            quote,
            normalizedValue,
            topupInfo.discount?.[normalizedValue],
            {
              exactUnitPrice: res.data.unit_price || '',
              currencyType: currency.type,
              quotaPerUnit: getQuotaPerUnit(),
            },
          );
          setQuoteBases((previous) => ({ ...previous, [bucket]: basis }));
          return quote;
        }
      }
      setPaymentQuote(EMPTY_PAYMENT_QUOTE);
      if (showErrorToast) showError(res?.data?.data || t('获取金额失败'));
      return null;
    } catch (err) {
      if (requestId === amountRequestRef.current) {
        setPaymentQuote(EMPTY_PAYMENT_QUOTE);
      }
      return null;
    } finally {
      if (requestId === amountRequestRef.current) setAmountLoading(false);
    }
  };

  const debouncedGetAmount = useDebouncedCallback((value, options = {}) => {
    fetchQuotedAmount(value, options.paymentMethod || payWay, options);
  }, 400);

  const selectPayMethod = (payment) => {
    if (!isPayMethodEnabled(payment)) return;
    setPayMethodManual(true);
    setPayWay(payment);
  };

  const adjustConfirmAmount = (targetCount) => {
    if (paymentBusyRef.current) return;
    const normalized = Number(targetCount);
    if (!Number.isSafeInteger(normalized) || normalized <= 0) return;
    const targetWay = confirmedPayment?.way || payWay;
    if (!targetWay) return;
    paymentSessionRef.current++;
    keepConfirmOpenRef.current = true;
    setPayMethodManual(true);
    const matchedPreset = presetAmounts.find(
      (preset) => preset.value === normalized,
    );
    setSelectedPreset(matchedPreset ? matchedPreset.value : null);
    setCustomAmountActive(!matchedPreset);
    setTopUpCount(normalized);
    setConfirmedPayment({ count: normalized, way: targetWay, quote: null });
  };

  const openPaymentConfirm = async () => {
    if (!payWay) {
      showError(t('请选择支付方式'));
      return;
    }
    const payMethod = payMethods.find((item) => item.type === payWay);
    if (!payMethod || !isPayMethodEnabled(payWay)) {
      showError(t('请选择支付方式'));
      return;
    }
    const numericCount = topUpCount === '' ? NaN : Number(topUpCount);
    if (!Number.isFinite(numericCount) || numericCount <= 0) {
      showError(t('请输入有效的充值数量'));
      return;
    }
    const currency = getCurrencyConfig();
    const quotaPerUnit = getQuotaPerUnit();
    const preEstimate = estimateMoneyForMethod(payMethod, numericCount);
    const preCheck = evaluatePaymentThresholds({
      method: payMethod,
      count: numericCount,
      minTopUp: activeMinTopUp,
      estimatedMoney: preEstimate?.amount || 0,
      currency: preEstimate?.currency || '',
      usdExchangeRate,
      currencyType: currency.type,
      quotaPerUnit,
    });
    if (
      preCheck.overStripeMax ||
      preCheck.invalidTokensStep ||
      preCheck.belowQuota
    ) {
      debouncedGetAmount.cancel();
      paymentSessionRef.current++;
      setConfirmedPayment({
        count: numericCount,
        way: payWay,
        quote: {
          amount: preEstimate?.amount || 0,
          currency:
            preEstimate?.currency ||
            (paymentBucket(payWay) === 'epay' ? 'CNY' : 'USD'),
          fallback: true,
        },
      });
      setOpen(true);
      return;
    }

    setPaymentLoading(true);
    try {
      debouncedGetAmount.cancel();
      const quote = await fetchQuotedAmount(numericCount, payWay, {
        showErrorToast: true,
      });
      if (
        aliveRef.current &&
        quote?.amount > 0 &&
        currentPaymentRef.current.count === numericCount &&
        currentPaymentRef.current.way === payWay
      ) {
        paymentSessionRef.current++;
        setConfirmedPayment({ count: numericCount, way: payWay, quote });
        setOpen(true);
      }
    } catch (error) {
    } finally {
      setPaymentLoading(false);
    }
  };

  const creemPreTopUp = (product) => {
    if (!product?.productId) {
      showError(t('产品配置错误'));
      return;
    }
    paymentSessionRef.current++;
    setSelectedCreemProduct(product);
    setCreemOpen(true);
  };

  const onlineTopUp = async () => {
    if (
      !aliveRef.current ||
      paymentBusyRef.current ||
      !confirmedPayment ||
      !open ||
      confirmedPayment.count !== topUpCount ||
      confirmedPayment.way !== payWay ||
      !confirmedPayment.quote?.amount
    )
      return;
    paymentBusyRef.current = true;
    const paymentSession = paymentSessionRef.current;
    setConfirmLoading(true);
    try {
      const isWaffo = payWay === 'waffo' || payWay.startsWith('waffo:');
      const endpoint =
        payWay === 'stripe'
          ? '/api/user/stripe/pay'
          : isWaffo
            ? '/api/user/waffo/pay'
            : '/api/user/pay';
      const payload = { amount: parseInt(topUpCount), payment_method: payWay };
      if (payWay.startsWith('waffo:')) {
        const payMethodIndex = Number(payWay.split(':')[1]);
        if (Number.isFinite(payMethodIndex))
          payload.pay_method_index = payMethodIndex;
      }
      const res = await API.post(endpoint, payload);
      if (!aliveRef.current || paymentSession !== paymentSessionRef.current)
        return;
      if (res?.data?.message === 'success') {
        let redirected;
        if (payWay === 'stripe') {
          redirected = redirectToPayment(res.data.data?.pay_link);
        } else if (isWaffo) {
          redirected = redirectToPayment(res.data.data?.payment_url);
        } else {
          redirected = submitPaymentForm(res.data.url, res.data.data);
        }
        if (!redirected) showError(t('支付失败'));
      } else {
        const errorMessage =
          res?.data?.message === 'error' && typeof res?.data?.data === 'string'
            ? res.data.data
            : res?.data?.message || t('支付失败');
        showError(errorMessage);
      }
    } catch (err) {
      showError(err?.response?.data?.message || err?.message || t('支付失败'));
    } finally {
      if (paymentSession === paymentSessionRef.current) setOpen(false);
      paymentBusyRef.current = false;
      setConfirmLoading(false);
    }
  };

  const onlineCreemTopUp = async () => {
    if (
      !aliveRef.current ||
      paymentBusyRef.current ||
      !selectedCreemProduct?.productId
    )
      return;
    paymentBusyRef.current = true;
    const paymentSession = paymentSessionRef.current;
    setConfirmLoading(true);
    try {
      const res = await API.post('/api/user/creem/pay', {
        product_id: selectedCreemProduct.productId,
        payment_method: 'creem',
      });
      if (!aliveRef.current || paymentSession !== paymentSessionRef.current)
        return;
      if (res?.data?.message === 'success') {
        if (!redirectToPayment(res.data.data?.checkout_url)) {
          showError(t('支付失败'));
        }
      } else {
        const errorMessage =
          res?.data?.message === 'error' && typeof res?.data?.data === 'string'
            ? res.data.data
            : res?.data?.message || t('支付失败');
        showError(errorMessage);
      }
    } catch (err) {
      showError(err?.response?.data?.message || err?.message || t('支付失败'));
    } finally {
      paymentBusyRef.current = false;
      if (paymentSession === paymentSessionRef.current) setCreemOpen(false);
      setConfirmLoading(false);
    }
  };

  const getUserQuota = async (silent = false) => {
    if (!aliveRef.current || (silent && balanceLoading)) return;
    const request = ++quotaRequestRef.current;
    if (!silent) {
      setBalanceLoading(true);
      setBalanceError(false);
    }
    try {
      const res = await API.get('/api/user/self', {
        disableDuplicate: true,
        skipErrorHandler: true,
      });
      if (!aliveRef.current || request !== quotaRequestRef.current) return;
      if (!res.data?.success || !res.data.data)
        throw new Error('Missing account');
      setBalanceError(false);
      userDispatch({ type: 'login', payload: res.data.data });
      setUserData(res.data.data);
    } catch {
      if (aliveRef.current && request === quotaRequestRef.current)
        setBalanceError(true);
    } finally {
      if (aliveRef.current && request === quotaRequestRef.current)
        setBalanceLoading(false);
    }
  };
  useVisibleRefresh(() => getUserQuota(true));

  const refreshWallet = () => {
    getUserQuota();
    getSubscriptionSelf();
  };

  const getSubscriptionPlans = async () => {
    setSubscriptionLoading(true);
    try {
      const res = await API.get('/api/subscription/plans');
      if (res.data?.success) setSubscriptionPlans(res.data.data || []);
    } catch {
      if (aliveRef.current) showError(t('请求失败，请重试'));
    } finally {
      setSubscriptionLoading(false);
    }
  };

  const getSubscriptionSelf = async () => {
    if (!aliveRef.current) return;
    try {
      const res = await API.get('/api/subscription/self');
      if (!aliveRef.current) return;
      if (res.data?.success) {
        const d = res.data.data;
        setBillingPreference(d?.billing_preference || 'subscription_first');
        setActiveSubscriptions(d?.subscriptions || []);
        setActiveQuantityByPlan(d?.active_quantity_by_plan || {});
        setAllSubscriptions(d?.all_subscriptions || []);
        setStripeRenewals(d?.stripe_renewals || []);
        setStripeSubscriptionsEnabled(!!d?.stripe_configured);
        setPendingSubscriptionIssuances(d?.pending_issuances || []);
      }
    } catch (e) {}
  };

  const updateBillingPreference = async (pref) => {
    const previousPref = billingPreference;
    setBillingPreference(pref);
    try {
      const res = await API.put('/api/subscription/self/preference', {
        billing_preference: pref,
      });
      if (!res.data?.success) setBillingPreference(previousPref);
    } catch (e) {
      setBillingPreference(previousPref);
    }
  };

  const getTopupInfo = async () => {
    setTopupInfoLoading(true);
    setTopupInfoError(false);
    try {
      const res = await API.get('/api/user/topup/info');
      if (!res.data?.success) {
        setTopupInfoError(true);
        return;
      }
      const data = res.data.data;
      setTopupInfo({
        amount_options: data.amount_options || [],
        discount: data.discount || {},
        usd_exchange_rate: Number(data.usd_exchange_rate) || 0,
        epay_unit_price: data.epay_unit_price
          ? String(data.epay_unit_price)
          : '',
      });
      let pMethods = Array.isArray(data.pay_methods)
        ? data.pay_methods
        : JSON.parse(data.pay_methods || '[]');
      const enableWaffo = !!data.enable_waffo_topup;
      const waffoMethods = Array.isArray(data.waffo_pay_methods)
        ? data.waffo_pay_methods
        : [];
      if (enableWaffo && waffoMethods.length > 0) {
        pMethods = pMethods.filter((m) => m.type !== 'waffo');
        pMethods = [
          ...pMethods,
          ...waffoMethods.map((method, index) => ({
            ...method,
            name: method.name || `Waffo ${index + 1}`,
            type: `waffo:${index}`,
            min_topup: data.waffo_min_topup || 1,
            color: method.color || 'rgba(var(--semi-blue-5), 1)',
          })),
        ];
      }
      setPayMethods(pMethods.filter((m) => m.name && m.type));
      setEnableStripeTopUp(!!data.enable_stripe_topup);
      setEnableOnlineTopUp(!!data.enable_online_topup);
      setEnableCreemTopUp(!!data.enable_creem_topup);
      setEnableWaffoTopUp(enableWaffo);

      const currency = getCurrencyConfig();
      const quotaPerUnit = getQuotaPerUnit();
      const epayMinTopUp =
        Number(data.effective_min_topup) ||
        resolveEffectiveMinTopUp(
          data.min_topup,
          'epay',
          currency.type,
          quotaPerUnit,
        ) ||
        1;
      const stripeMinTopUp =
        Number(data.effective_stripe_min_topup) ||
        resolveEffectiveMinTopUp(
          data.stripe_min_topup,
          'stripe',
          currency.type,
          quotaPerUnit,
        ) ||
        1;
      const waffoMinTopUp = Number(data.waffo_min_topup) || 1;
      setGatewayMinTopUps({
        epay: epayMinTopUp,
        stripe: stripeMinTopUp,
        waffo: waffoMinTopUp,
      });
      const mTopUp = data.enable_online_topup
        ? epayMinTopUp
        : data.enable_stripe_topup
          ? stripeMinTopUp
          : enableWaffo
            ? waffoMinTopUp
            : 1;
      setMinTopUp(mTopUp);
      setPayMethodManual(false);
      setCustomAmountActive(false);
      setCreemProducts(JSON.parse(data.creem_products || '[]'));
      const values = data.amount_options?.length
        ? data.amount_options.map(Number)
        : [1, 5, 10, 30, 50, 100, 300, 500].map((m) => mTopUp * m);
      const presets = values
        .filter((value) => Number.isSafeInteger(value) && value > 0)
        .map((value) => ({ value, discount: data.discount?.[value] || 1 }));
      setPresetAmounts(presets);
      const first = presets.find((preset) => preset.value >= mTopUp);
      setSelectedPreset(first?.value ?? null);
      setTopUpCount(first?.value ?? mTopUp);
    } catch (e) {
      setTopupInfoError(true);
    } finally {
      setTopupInfoLoading(false);
    }
  };

  const getAffLink = async (
    serverAddress = statusState?.status?.server_address,
  ) => {
    const res = await API.get('/api/user/aff');
    if (res.data?.success) {
      const inviteOrigin = getInviteOrigin(serverAddress);
      setAffCode(res.data.data);
      setAffLink(`${inviteOrigin}/i/${res.data.data}`);
      affOriginRef.current = inviteOrigin;
    }
  };

  const saveAffCode = async (code) => {
    const res = await API.put('/api/user/aff', { aff_code: code });
    const { success, message } = res.data;
    if (success) {
      showSuccess(t('专属邀请码已更新'));
      await getAffLink();
    } else {
      showError(message);
    }
    return success;
  };

  const handleAffLinkClick = async () => {
    if (!affLink) {
      showError(t('查询失败，请稍后重试'));
      return;
    }
    const copied = await copy(affLink);
    if (copied) showSuccess(t('复制成功'));
    return copied;
  };

  const transfer = async () => {
    const transferQuota = displayAmountToQuota(transferAmount);
    if (transferQuota < getQuotaPerUnit()) return;
    const res = await API.post(`/api/user/aff_transfer`, {
      quota: transferQuota,
    });
    if (res.data?.success) {
      getUserQuota();
      setOpenTransfer(false);
    }
  };

  const submitWithdrawal = async () => {
    const withdrawalQuota = displayAmountToQuota(withdrawalAmount);
    const quotaPerUnit = Number(getQuotaPerUnit() || 0);
    const topUpPrice = Number(statusState?.status?.price || 0);
    if (
      withdrawalTier?.enabled
        ? withdrawalQuota <
          (paymentCentsToQuota(
            withdrawalTier.minimum_withdrawal_cents,
            topUpPrice,
          ) ?? Infinity)
        : !meetsAffWithdrawalMinimum(withdrawalQuota, quotaPerUnit, topUpPrice)
    ) {
      showError(
        `${t('提现额度不能低于最低额度')}：${renderQuota(
          withdrawalTier?.enabled
            ? paymentCentsToQuota(
                withdrawalTier.minimum_withdrawal_cents,
                topUpPrice,
              )
            : AFF_WITHDRAWAL_MINIMUM_QUOTA,
        )} / ¥${(withdrawalTier?.enabled ? withdrawalTier.minimum_withdrawal_cents / 100 : AFF_WITHDRAWAL_MINIMUM_PAYMENT_CNY).toFixed(2)}`,
      );
      return;
    }
    if (!alipayAccount.trim()) {
      showError(t('请输入支付宝账号'));
      return;
    }
    if (!alipayName.trim()) {
      showError(t('请输入支付宝实名姓名'));
      return;
    }

    setWithdrawalSubmitting(true);
    try {
      const res = await API.post('/api/user/aff-withdrawals', {
        quota: withdrawalQuota,
        alipay_account: alipayAccount.trim(),
        alipay_name: alipayName.trim(),
      });
      if (res.data?.success) {
        showSuccess(t('提现申请已提交'));
        setOpenWithdrawal(false);
        setAlipayAccount('');
        setAlipayName('');
        await getUserQuota();
      } else {
        showError(res.data?.message || t('提交提现失败'));
      }
    } catch (e) {
      const msg = e?.response?.data?.message || e?.message || t('提交提现失败');
      showError(msg);
    } finally {
      setWithdrawalSubmitting(false);
    }
  };

  const openHistoryTab = (tab) => {
    setHistoryInitialTab(tab);
    setOpenHistory(true);
  };

  const [searchParams, setSearchParams] = useSearchParams();
  useEffect(() => {
    const tab = searchParams.get('tab');
    if (['withdrawals', 'my-withdrawals', 'invoices'].includes(tab)) {
      openHistoryTab(tab);
      const next = new URLSearchParams(searchParams);
      next.delete('tab');
      setSearchParams(next, { replace: true });
    }
  }, [searchParams]);

  const tryOpenTransfer = () => {
    const minQuota = getQuotaPerUnit();
    const currentQuota = Number(userState?.user?.aff_quota || 0);
    if (currentQuota < minQuota) {
      showError(
        t('待使用收益不足最低划转额度 {{min}}', {
          min: renderQuota(minQuota),
        }),
      );
      return;
    }
    const isTokens = getCurrencyConfig().type === 'TOKENS';
    const minDisplay = isTokens
      ? minQuota
      : roundCurrencyAmountUp(quotaToDisplayAmount(minQuota));
    const maxDisplay = isTokens
      ? currentQuota
      : roundCurrencyAmountDown(quotaToDisplayAmount(currentQuota));
    const initial = Math.min(minDisplay, maxDisplay) || minDisplay;
    setTransferAmount(initial);
    setOpenTransfer(true);
  };

  const tryOpenWithdrawal = async () => {
    let tier;
    try {
      const { data } = await API.get('/api/invite/tier/status');
      if (!data?.success) throw new Error(data?.message);
      tier = data.data;
      setWithdrawalTier(tier);
    } catch (e) {
      showError(e.message || t('加载失败'));
      return;
    }
    const minQuota = tier?.enabled
      ? paymentCentsToQuota(
          tier.minimum_withdrawal_cents,
          statusState?.status?.price,
        )
      : AFF_WITHDRAWAL_MINIMUM_QUOTA;
    if (minQuota === null) {
      showError(t('提现换算配置不合法'));
      return;
    }

    const currentQuota = Number(userState?.user?.aff_quota || 0);
    if (currentQuota < minQuota) {
      showError(
        t('待使用收益不足最低提现额度 {{min}}', {
          min: renderQuota(minQuota),
        }),
      );
      return;
    }
    const isTokens = getCurrencyConfig().type === 'TOKENS';
    const minDisplay = isTokens
      ? minQuota
      : roundCurrencyAmountUp(quotaToDisplayAmount(minQuota));
    const maxDisplay = isTokens
      ? currentQuota
      : roundCurrencyAmountDown(quotaToDisplayAmount(currentQuota));
    const initial = Math.min(minDisplay, maxDisplay) || minDisplay;
    setWithdrawalAmount(initial);
    setOpenWithdrawal(true);
  };

  const selectPresetAmount = (preset) => {
    const currency = getCurrencyConfig();
    setPayMethodManual(false);
    setCustomAmountActive(false);
    setTopUpCount(preset.value);
    setSelectedPreset(preset.value);
    const nextPayMethod = resolvePayMethod(
      payMethods,
      payWay,
      preset.value,
      preset.value,
      isPayMethodEnabled,
      {
        preserveSelected: false,
        estimateMoneyForMethod,
        currencyType: currency.type,
        quotaPerUnit: getQuotaPerUnit(),
        gatewayMinTopUps,
      },
    );
    if (nextPayMethod !== payWay) setPayWay(nextPayMethod);
  };

  useEffect(() => {
    aliveRef.current = true;
    return () => {
      aliveRef.current = false;
      quotaRequestRef.current++;
      amountRequestRef.current++;
      debouncedGetAmount.cancel();
    };
  }, []);

  useEffect(() => {
    getUserQuota();
    getTopupInfo();
    getSubscriptionPlans();
    getSubscriptionSelf();
  }, []);

  useEffect(() => {
    const inviteOrigin = getInviteOrigin(statusState?.status?.server_address);
    if (affOriginRef.current === inviteOrigin) return;
    getAffLink(statusState?.status?.server_address);
  }, [statusState?.status?.server_address]);

  useEffect(() => {
    if (statusState?.status) {
      setTopUpLink(statusState.status.top_up_link || '');
      setStatusLoading(false);
    }
  }, [statusState?.status]);

  useEffect(() => {
    const currency = getCurrencyConfig();
    const nextPayMethod = resolvePayMethod(
      payMethods,
      payWay,
      topUpCount,
      selectedPreset,
      isPayMethodEnabled,
      {
        preserveSelected: payMethodManual || customAmountActive,
        estimateMoneyForMethod,
        currencyType: currency.type,
        quotaPerUnit: getQuotaPerUnit(),
        gatewayMinTopUps,
      },
    );
    if (nextPayMethod !== payWay) setPayWay(nextPayMethod);
    if (!nextPayMethod) resetPaymentQuote();
  }, [
    payMethods,
    payWay,
    payMethodManual,
    customAmountActive,
    topUpCount,
    selectedPreset,
    gatewayMinTopUps,
    enableOnlineTopUp,
    enableStripeTopUp,
    enableWaffoTopUp,
    estimateMoneyForMethod,
    resetPaymentQuote,
  ]);

  useEffect(() => {
    debouncedGetAmount.cancel();
    paymentSessionRef.current++;
    const keepOpen = keepConfirmOpenRef.current;
    keepConfirmOpenRef.current = false;
    if (!keepOpen) {
      setOpen(false);
      setConfirmedPayment(null);
    }
    resetPaymentQuote();
    const isEpay = paymentBucket(payWay) === 'epay';
    const currency = getCurrencyConfig();
    const step = Math.round(Number(getQuotaPerUnit()) || 0);
    const numericCount = topUpCount === '' ? NaN : Number(topUpCount);
    const invalidTokensStep =
      currency.type === 'TOKENS' &&
      step > 0 &&
      Number.isSafeInteger(numericCount) &&
      numericCount > 0 &&
      numericCount % step !== 0;
    if (
      !payWay ||
      !isPayMethodEnabled(payWay) ||
      topUpCount === '' ||
      numericCount < activeMinTopUp ||
      invalidTokensStep ||
      (payWay === 'stripe' && numericCount > 10000) ||
      (!isEpay && !canUsePayMethodForAmount(payWay, numericCount))
    ) {
      return;
    }

    if (keepOpen) {
      const session = paymentSessionRef.current;
      fetchQuotedAmount(numericCount, payWay, { showErrorToast: true }).then(
        (quote) => {
          if (
            aliveRef.current &&
            session === paymentSessionRef.current &&
            currentPaymentRef.current.count === numericCount &&
            currentPaymentRef.current.way === payWay &&
            quote?.amount > 0
          ) {
            setConfirmedPayment({ count: numericCount, way: payWay, quote });
          }
        },
      );
      return;
    }

    debouncedGetAmount(topUpCount, { paymentMethod: payWay });
    return () => debouncedGetAmount.cancel();
  }, [payWay, topUpCount, activeMinTopUp, resetPaymentQuote]);

  const updateWalletQuota = (remainingQuota, remainingTransferableQuota) => {
    if (!aliveRef.current || !userState.user) return;
    quotaRequestRef.current++;
    setBalanceError(false);
    setBalanceLoading(false);
    const updatedUser = {
      ...userState.user,
      quota: Number(remainingQuota || 0),
      transferable_quota: Number(remainingTransferableQuota || 0),
    };
    userDispatch({ type: 'login', payload: updatedUser });
    setUserData(updatedUser);
  };

  const confirmWay = confirmedPayment?.way || payWay;
  const confirmCount = confirmedPayment?.count ?? topUpCount;
  const confirmMethod = payMethods.find((method) => method.type === confirmWay);
  const confirmCurrency = getCurrencyConfig();
  const confirmQuotaPerUnit = getQuotaPerUnit();
  const confirmMinTopUp = confirmWay
    ? gatewayMinTopUps[paymentBucket(confirmWay)] || minTopUp
    : minTopUp;
  const confirmThreshold = evaluatePaymentThresholds({
    method: confirmMethod,
    count: confirmCount,
    minTopUp: confirmMinTopUp,
    estimatedMoney: confirmedPayment?.quote?.amount || 0,
    currency: confirmedPayment?.quote?.currency || '',
    usdExchangeRate,
    currencyType: confirmCurrency.type,
    quotaPerUnit: confirmQuotaPerUnit,
  });
  const confirmHasValidQuote =
    !!confirmedPayment?.quote?.amount && !confirmedPayment?.quote?.fallback;
  const confirmSuggestedCount =
    confirmMethod &&
    ((confirmThreshold.hardBlocked && !confirmThreshold.overStripeMax) ||
      confirmThreshold.softCryptoWarning)
      ? computeMinimumEligibleCount({
          minimumQuota: confirmThreshold.minimumQuota,
          targetMoney: confirmThreshold.targetMoney,
          basis: getBucketBasis(paymentBucket(confirmWay)),
          discounts: topupInfo.discount,
          currencyType: confirmCurrency.type,
          quotaPerUnit: confirmQuotaPerUnit,
          maxCount: confirmWay === 'stripe' ? 10000 : 999999999,
          currentCount: Number(confirmCount) || 0,
        })
      : null;
  const confirmSuggestedLabel =
    Number.isSafeInteger(confirmSuggestedCount) &&
    confirmSuggestedCount > 0 &&
    confirmSuggestedCount !== Number(confirmCount)
      ? formatPresetQuota(confirmSuggestedCount, confirmCurrency)
      : '';

  return (
    <div className='wallet-page' data-onboarding='wallet-management-panel'>
      <TransferModal
        t={t}
        openTransfer={openTransfer}
        transfer={transfer}
        handleTransferCancel={() => setOpenTransfer(false)}
        userState={userState}
        renderQuota={renderQuota}
        getQuotaPerUnit={getQuotaPerUnit}
        transferAmount={transferAmount}
        setTransferAmount={setTransferAmount}
      />
      <WithdrawalModal
        t={t}
        visible={openWithdrawal}
        onOk={submitWithdrawal}
        onCancel={() => setOpenWithdrawal(false)}
        confirmLoading={withdrawalSubmitting}
        tierStatus={withdrawalTier}
        userState={userState}
        renderQuota={renderQuota}
        getQuotaPerUnit={getQuotaPerUnit}
        topUpPrice={Number(statusState?.status?.price || 0)}
        withdrawalAmount={withdrawalAmount}
        setWithdrawalAmount={setWithdrawalAmount}
        alipayAccount={alipayAccount}
        setAlipayAccount={setAlipayAccount}
        alipayName={alipayName}
        setAlipayName={setAlipayName}
      />
      <InviteCommissionModal
        visible={openInviteCommissions}
        onCancel={() => setOpenInviteCommissions(false)}
        t={t}
      />
      <WalletRedemptionModal
        visible={openWalletRedemption}
        onCancel={() => setOpenWalletRedemption(false)}
        walletQuota={userState?.user?.quota || 0}
        transferableQuota={userState?.user?.transferable_quota || 0}
        isAdmin={isRootUser(userState?.user)}
        onQuotaChanged={updateWalletQuota}
        t={t}
      />
      <PaymentConfirmModal
        t={t}
        open={open}
        onlineTopUp={onlineTopUp}
        handleCancel={() => {
          paymentSessionRef.current++;
          setOpen(false);
          setConfirmedPayment(null);
        }}
        confirmLoading={confirmLoading}
        topUpCount={confirmedPayment?.count ?? topUpCount}
        renderQuotaWithAmount={(count) =>
          formatPresetQuota(
            Number(count),
            confirmCurrency,
            confirmCurrency.type === 'TOKENS' ? 0 : 2,
          )
        }
        amountLoading={amountLoading}
        renderAmount={(value = confirmedPayment?.quote?.amount) =>
          formatPaymentMoney(
            value,
            confirmedPayment?.quote?.currency,
            i18n.resolvedLanguage || i18n.language,
          )
        }
        payWay={confirmWay}
        payMethods={payMethods}
        amountNumber={confirmedPayment?.quote?.amount}
        quoteCurrency={confirmedPayment?.quote?.currency}
        hasValidQuote={confirmHasValidQuote}
        usdExchangeRate={usdExchangeRate}
        locale={i18n.resolvedLanguage || i18n.language}
        discountRate={topupInfo?.discount?.[confirmedPayment?.count] || 1.0}
        threshold={confirmThreshold}
        currency={confirmCurrency}
        suggestedAmountLabel={confirmSuggestedLabel}
        onAdjustAmount={
          confirmSuggestedLabel
            ? () => adjustConfirmAmount(confirmSuggestedCount)
            : undefined
        }
      />
      <TopupHistoryModal
        visible={openHistory}
        onCancel={() => setOpenHistory(false)}
        t={t}
        initialTab={historyInitialTab}
      />
      <SubscriptionIssuanceModal
        visible={subscriptionIssuanceVisible}
        issuanceId={subscriptionIssuanceId}
        onCancel={() => {
          setSubscriptionIssuanceVisible(false);
          setSubscriptionIssuanceId(0);
        }}
        onSuccess={() => {
          setSubscriptionIssuanceVisible(false);
          setSubscriptionIssuanceId(0);
          getSubscriptionSelf();
        }}
      />

      <WalletToolbar
        t={t}
        enableStripeTopUp={enableStripeTopUp}
        balanceLoading={balanceLoading}
        refreshWallet={refreshWallet}
        openHistoryTab={openHistoryTab}
      />
      {pendingSubscriptionIssuances.length > 0 && (
        <section className='wallet-panel wallet-pending'>
          <BellRing size={16} />
          <strong>{t('待完成动作')}</strong>
          <span>
            {t('套餐待发放')} (
            {formatInteger(pendingSubscriptionIssuances.length)})
          </span>
          <Button
            size='small'
            onClick={() => {
              setSubscriptionIssuanceId(
                Number(pendingSubscriptionIssuances[0].id),
              );
              setSubscriptionIssuanceVisible(true);
            }}
          >
            {t('继续')}
          </Button>
        </section>
      )}
      <WalletOverview
        user={userState?.user}
        loading={balanceLoading}
        error={balanceError}
        onRefresh={refreshWallet}
        t={t}
      />
      <RechargeCard
        t={t}
        enableOnlineTopUp={enableOnlineTopUp}
        enableStripeTopUp={enableStripeTopUp}
        enableCreemTopUp={enableCreemTopUp}
        enableWaffoTopUp={enableWaffoTopUp}
        creemProducts={creemProducts}
        creemPreTopUp={creemPreTopUp}
        presetAmounts={presetAmounts}
        selectedPreset={selectedPreset}
        selectPresetAmount={selectPresetAmount}
        discounts={topupInfo.discount}
        paymentQuote={paymentQuote}
        basis={payWay && getBucketBasis(paymentBucket(payWay))}
        usdExchangeRate={usdExchangeRate}
        locale={i18n.resolvedLanguage || i18n.language}
        topUpCount={topUpCount}
        minTopUp={activeMinTopUp}
        setTopUpCount={(value) => {
          setCustomAmountActive(true);
          setTopUpCount(value);
        }}
        setSelectedPreset={(value) => {
          setCustomAmountActive(value === null);
          setSelectedPreset(value);
        }}
        amountLoading={amountLoading}
        payMethods={payMethods}
        selectPayMethod={selectPayMethod}
        openPaymentConfirm={openPaymentConfirm}
        paymentLoading={paymentLoading}
        payWay={payWay}
        statusLoading={statusLoading || topupInfoLoading}
        topupInfoError={topupInfoError}
        onRetryTopupInfo={getTopupInfo}
        subscriptionLoading={subscriptionLoading}
        subscriptionPlans={subscriptionPlans}
        billingPreference={billingPreference}
        onChangeBillingPreference={updateBillingPreference}
        activeSubscriptions={activeSubscriptions}
        activeQuantityByPlan={activeQuantityByPlan}
        allSubscriptions={allSubscriptions}
        stripeRenewals={stripeRenewals}
        stripeSubscriptionsEnabled={stripeSubscriptionsEnabled}
        reloadSubscriptionSelf={getSubscriptionSelf}
      />
      <div className='wallet-secondary'>
        <RedemptionCard
          t={t}
          topUpLink={topUpLink}
          openTopUpLink={openTopUpLink}
          code={redemptionCode}
          onCodeChange={setRedemptionCode}
          onRedeem={() => topUp()}
          submitting={isSubmitting}
          user={userState?.user}
          unavailable={balanceLoading || balanceError}
          onCreate={() => setOpenWalletRedemption(true)}
        />
        <InvitationCard
          t={t}
          userState={userState}
          renderQuota={renderQuota}
          onOpenTransfer={tryOpenTransfer}
          onOpenWithdrawal={tryOpenWithdrawal}
          openWithdrawalHistory={() => openHistoryTab('my-withdrawals')}
          affLink={affLink}
          affCode={affCode}
          onSaveAffCode={saveAffCode}
          handleAffLinkClick={handleAffLinkClick}
          onOpenInviteCommissions={() => setOpenInviteCommissions(true)}
        />
      </div>

      <Modal
        title={t('选择续费目标')}
        visible={redeemTargetModalOpen}
        onOk={() =>
          topUp(selectedRenewTargetId, selectedPurchaseMode || 'renew')
        }
        onCancel={() => {
          setRedeemTargetModalOpen(false);
          setSelectedRenewTargetId(0);
        }}
        size='small'
        centered
        confirmLoading={isSubmitting}
      >
        <p>
          {t('当前套餐存在多条可续费订阅，请选择要续费的目标')}：
          {redeemTargetPlanTitle || '-'}
        </p>
        <Select
          value={selectedRenewTargetId}
          onChange={(v) => setSelectedRenewTargetId(Number(v || 0))}
          style={{ width: '100%' }}
          optionList={redeemTargetOptions.map((sub) => ({
            label: `${t('订阅')} #${sub.id} · ${t('到期时间')} ${timestamp2string(sub.end_time)}`,
            value: sub.id,
          }))}
        />
      </Modal>
      <Modal
        title={t('选择兑换方式')}
        visible={purchaseModeModalOpen}
        onOk={() => {
          setPurchaseModeModalOpen(false);
          topUp(0, selectedPurchaseMode);
        }}
        onCancel={() => setPurchaseModeModalOpen(false)}
        size='small'
        centered
        confirmLoading={isSubmitting}
      >
        <p>
          {t('您正在兑换套餐')}：{purchaseModePlanTitle || '-'}
        </p>
        <p>{t('请选择兑换方式')}：</p>
        <Select
          value={selectedPurchaseMode}
          onChange={setSelectedPurchaseMode}
          style={{ width: '100%' }}
          optionList={[
            { label: t('叠加（新增一条订阅）'), value: 'stack' },
            { label: t('续费（延长现有订阅）'), value: 'renew' },
          ]}
        />
      </Modal>
      <Modal
        title={t('确定要充值 $')}
        visible={creemOpen}
        onOk={onlineCreemTopUp}
        onCancel={() => {
          paymentSessionRef.current++;
          setCreemOpen(false);
        }}
        maskClosable={false}
        size='small'
        centered
        confirmLoading={confirmLoading}
      >
        {selectedCreemProduct && (
          <div className='space-y-2'>
            <p>
              {t('产品名称')}：{selectedCreemProduct.name}
            </p>
            <p>
              {t('价格')}：{selectedCreemProduct.currency === 'EUR' ? '€' : '$'}
              {selectedCreemProduct.price}
            </p>
            <p>
              {t('充值额度')}：{selectedCreemProduct.quota}
            </p>
            <p>{t('是否确认充值？')}</p>
          </div>
        )}
      </Modal>
    </div>
  );
};

const TopUp = () => {
  const [userState] = useContext(UserContext);
  return (
    <TopUpContent key={`${userState?.user?.id}:${userState?.user?.role}`} />
  );
};
export default TopUp;
