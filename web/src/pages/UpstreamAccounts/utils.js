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
import dayjs from 'dayjs';

export const DEFAULT_BALANCE_ALERT_THRESHOLD_USD = 50;
// Custom group names are strings, including the literal '__unconfigured__'.
export const UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP = -1;

export const createDefaultUpstreamAccountDraft = () => ({
  id: 0,
  name: '',
  remark: '',
  account_type: 'newapi',
  base_url: '',
  user_id: 0,
  email: '',
  access_token: '',
  access_token_masked: '',
  password: '',
  password_masked: '',
  resource_display_mode: 'both',
  enabled: true,
  group_name: '',
  balance_alert_threshold_usd: null,
});

export const normalizeUpstreamAccountType = (value) =>
  String(value || '')
    .trim()
    .toLowerCase() === 'sub2api'
    ? 'sub2api'
    : 'newapi';

export const normalizeUpstreamAccountResourceDisplayMode = (
  value,
  accountType = 'newapi',
) => {
  if (normalizeUpstreamAccountType(accountType) === 'sub2api') {
    return 'wallet';
  }
  switch (String(value || '').trim()) {
    case 'wallet':
      return 'wallet';
    case 'subscription':
      return 'subscription';
    default:
      return 'both';
  }
};

export const normalizeUpstreamAccountBaseUrl = (value) => {
  let next = String(value || '').trim();
  if (!next) return '';
  if (!/^[a-z][a-z0-9+.-]*:\/\//i.test(next)) {
    next = `https://${next}`;
  }
  return next.replace(/\/+$/, '');
};

export const getUpstreamAccountSuggestedName = (baseUrl) => {
  const normalized = normalizeUpstreamAccountBaseUrl(baseUrl);
  if (!normalized) return '';
  try {
    return new URL(normalized).host.replace(/^www\./i, '');
  } catch (error) {
    return normalized
      .replace(/^[a-z][a-z0-9+.-]*:\/\//i, '')
      .split('/')[0]
      .replace(/^www\./i, '');
  }
};

// Strip known API endpoints while preserving a console mounted under a subpath.
export const getUpstreamAccountWebsiteUrl = (rawUrl) => {
  const trimmed = String(rawUrl || '').trim();
  if (!trimmed || /[\\\s]/.test(trimmed)) return '';
  const authority = trimmed.replace(/^https?:\/\//i, '').split(/[/?#]/, 1)[0];
  if (!authority || authority.includes('@') || authority.endsWith(':'))
    return '';
  if (
    !/^https?:\/\//i.test(trimmed) &&
    /^[a-z][a-z0-9+.-]*:/i.test(trimmed) &&
    !/^(?:localhost|[^:]+\.[^:]+):\d+$/i.test(authority)
  ) {
    return '';
  }
  try {
    const parsed = new URL(normalizeUpstreamAccountBaseUrl(trimmed));
    if (
      !['http:', 'https:'].includes(parsed.protocol) ||
      !parsed.hostname ||
      parsed.port === '0' ||
      parsed.username ||
      parsed.password
    ) {
      return '';
    }
    const path = parsed.pathname
      .replace(/\/+$/, '')
      .replace(/(?:\/(?:v1\/usage|api\/v1|v1beta|v1))+$/i, '');
    return parsed.origin + path;
  } catch {
    return '';
  }
};

export const createUpstreamAccountDraftFromCandidate = (candidate) => {
  const base = createDefaultUpstreamAccountDraft();
  if (!candidate) return base;
  const baseUrl = normalizeUpstreamAccountBaseUrl(
    candidate.base_url || candidate.host || '',
  );
  const accountType = normalizeUpstreamAccountType(
    candidate.suggested_account_type || 'newapi',
  );
  return {
    ...base,
    account_type: accountType,
    resource_display_mode:
      accountType === 'sub2api' ? 'wallet' : base.resource_display_mode,
    base_url: baseUrl,
    name:
      String(candidate.suggested_name || '').trim() ||
      getUpstreamAccountSuggestedName(baseUrl),
  };
};

export const filterUnconfiguredCandidates = (candidates, options = {}) => {
  const { searchQuery = '', includeDisabledOnly = false } = options;
  let result = Array.isArray(candidates) ? [...candidates] : [];
  if (!includeDisabledOnly) {
    result = result.filter((item) => item?.has_active_channel !== false);
  }
  const q = String(searchQuery || '')
    .trim()
    .toLowerCase();
  if (!q) return result;
  return result.filter((item) => {
    const directFields = [
      item?.host,
      item?.suggested_name,
      item?.base_url,
      ...(Array.isArray(item?.channel_urls) ? item.channel_urls : []),
    ];
    if (
      directFields.some((field) =>
        String(field || '')
          .toLowerCase()
          .includes(q),
      )
    ) {
      return true;
    }
    return (
      Array.isArray(item?.channels) &&
      item.channels.some((channel) =>
        [
          channel?.name,
          channel?.type_name,
          channel?.group,
          channel?.tag,
          channel?.base_url,
        ].some((field) =>
          String(field || '')
            .toLowerCase()
            .includes(q),
        ),
      )
    );
  });
};

export const UPSTREAM_ACCOUNT_GROUP_NAME_MAX_LENGTH = 64;

export const normalizeUpstreamAccountGroupName = (value) =>
  Array.from(String(value ?? '').trim())
    .slice(0, UPSTREAM_ACCOUNT_GROUP_NAME_MAX_LENGTH)
    .join('');

const isBlankValue = (value) =>
  value === null ||
  value === undefined ||
  (typeof value === 'string' && value.trim() === '');

/**
 * 规范账户独立警戒线（USD）：空值 → null（继承全局），0 → 0（关闭预警），
 * 有效非负数 → 数值；非法值（负数、NaN）同样回落为 null。
 */
export const normalizeBalanceAlertThresholdUSD = (value) => {
  if (isBlankValue(value)) return null;
  const num = Number(value);
  if (!Number.isFinite(num) || num < 0) return null;
  return num;
};

export const prepareUpstreamAccountDraftForSave = (
  draft,
  { allowSuggestedName = true } = {},
) => {
  const baseUrl = normalizeUpstreamAccountBaseUrl(draft?.base_url);
  const suggestedName = getUpstreamAccountSuggestedName(baseUrl);
  const accountType = normalizeUpstreamAccountType(draft?.account_type);

  // 分组名始终显式发送（'' 表示清空分组）；警戒线空值统一为 null（继承全局），
  // 0 表示关闭该账户预警，正数为独立警戒线（USD）。
  const groupName = normalizeUpstreamAccountGroupName(draft?.group_name);
  const balanceAlertThresholdUsd = normalizeBalanceAlertThresholdUSD(
    draft?.balance_alert_threshold_usd,
  );

  return {
    ...draft,
    account_type: accountType,
    name:
      String(draft?.name || '').trim() ||
      (allowSuggestedName ? suggestedName : ''),
    remark: String(draft?.remark || '').trim(),
    base_url: baseUrl,
    email: String(draft?.email || '').trim(),
    access_token: String(draft?.access_token || '').trim(),
    password: String(draft?.password || '').trim(),
    user_id: accountType === 'sub2api' ? 0 : Number(draft?.user_id || 0),
    resource_display_mode: normalizeUpstreamAccountResourceDisplayMode(
      draft?.resource_display_mode,
      accountType,
    ),
    group_name: groupName,
    balance_alert_threshold_usd: balanceAlertThresholdUsd,
  };
};

export const getUpstreamAccountDraftValidation = (draft, options) => {
  const prepared = prepareUpstreamAccountDraftForSave(draft, options);
  const errors = {};
  if (!prepared.name) {
    errors.name = '请输入账户名称';
  }
  if (!prepared.base_url) {
    errors.base_url = '请输入上游地址';
  } else {
    try {
      const parsed = new URL(prepared.base_url);
      if (!['http:', 'https:'].includes(parsed.protocol)) {
        errors.base_url = '请输入有效的 URL';
      }
    } catch (error) {
      errors.base_url = '请输入有效的 URL';
    }
  }
  if (prepared.account_type === 'sub2api') {
    if (!prepared.email) {
      errors.email = '请输入邮箱';
    }
    if (!prepared.password && !String(prepared?.password_masked || '').trim()) {
      errors.password = '请输入密码';
    }
  } else {
    if (!Number.isInteger(prepared.user_id) || prepared.user_id <= 0) {
      errors.user_id = '请输入有效的用户 ID';
    }
    if (
      !prepared.access_token &&
      !String(prepared?.access_token_masked || '').trim()
    ) {
      errors.access_token = '请输入 access token';
    }
  }
  const firstError = Object.values(errors)[0] || '';
  return {
    prepared,
    errors,
    isValid: !firstError,
    firstError,
  };
};

export const getWalletStatusMeta = (status, t) =>
  ({
    ready: { color: 'green', label: t('运行中') },
    needs_baseline: { color: 'orange', label: t('建立基线中') },
    failed: { color: 'red', label: t('异常') },
    not_configured: { color: 'grey', label: t('未配置') },
    disabled: { color: 'grey', label: t('已停用') },
  })[status] || { color: 'grey', label: t('待同步') };

// Tailwind 主题只开放 Semi 设计令牌色（见 tailwind.config.js），因此风险色调统一使用
// semi-color-* 令牌，既能正确渲染，也会随暗色模式自动切换。
const RESOURCE_RISK_TONES = {
  critical: {
    accentBorderColor: 'var(--semi-color-danger)',
    amountTone: 'text-semi-color-danger',
    badgeTone: 'bg-semi-color-danger-light-default text-semi-color-danger',
    statusBarTone:
      'border border-semi-color-danger-light-active bg-semi-color-danger-light-default text-semi-color-danger',
    priority: 40,
  },
  warning: {
    accentBorderColor: 'var(--semi-color-warning)',
    amountTone: 'text-semi-color-warning',
    badgeTone: 'bg-semi-color-warning-light-default text-semi-color-warning',
    statusBarTone:
      'border border-semi-color-warning-light-active bg-semi-color-warning-light-default text-semi-color-warning',
    priority: 20,
  },
  healthy: {
    accentBorderColor: 'var(--semi-color-success)',
    amountTone: 'text-semi-color-success',
    badgeTone: 'bg-semi-color-success-light-default text-semi-color-success',
    statusBarTone: '',
    priority: 0,
  },
  neutral: {
    accentBorderColor: 'var(--semi-color-text-2)',
    amountTone: 'text-semi-color-text-0',
    badgeTone: 'bg-semi-color-fill-1 text-semi-color-text-1',
    statusBarTone: '',
    priority: -1,
  },
};

const getResourceRiskTone = (level = 'neutral') =>
  RESOURCE_RISK_TONES[level] || RESOURCE_RISK_TONES.neutral;

/**
 * 风险标签以中文源串作为 i18n key，在渲染层通过 t() 动态翻译。
 * 静态扫描无法识别动态 key，因此在此集中登记，由单元测试校验全部语言包均已覆盖。
 */
export const UPSTREAM_ACCOUNT_RISK_I18N_KEYS = [
  '余额正常',
  '正常',
  '余额告急',
  '告急',
  '钱包余额告急',
  '低于警戒线',
  '钱包余额低于警戒线',
  '未获取到订阅数据',
  '未知',
  '订阅正常',
  '订阅即将到期',
  '1天内到期',
  '订阅临近到期',
  '7天内到期',
  '同步失败',
  '已停用',
  '待同步',
];

const HEALTHY_WALLET_RISK = {
  kind: 'wallet',
  level: 'healthy',
  label: '余额正常',
  statusLabel: '正常',
  statusText: '',
};

/**
 * 获取钱包风险等级，支持账户独立警戒线与全局默认警戒线。
 * @param {Object} account - 账户对象
 * @param {Object} options - { globalThresholdUSD }
 */
const getWalletRiskMeta = (account, options = {}) => {
  const { globalThresholdUSD = DEFAULT_BALANCE_ALERT_THRESHOLD_USD } = options;
  const alertThreshold = resolveAccountBalanceAlertThreshold(
    account,
    globalThresholdUSD,
  );
  if (alertThreshold.disabled) return HEALTHY_WALLET_RISK;

  const balance = Number(account?.wallet_balance_usd || 0);
  const effectiveThreshold = alertThreshold.thresholdUSD;
  if (balance >= effectiveThreshold) return HEALTHY_WALLET_RISK;

  const minCritical = Math.min(effectiveThreshold * 0.2, 10);
  if (balance <= 0 || balance < minCritical) {
    return {
      kind: 'wallet',
      level: 'critical',
      label: '余额告急',
      statusLabel: '告急',
      statusText: '钱包余额告急',
    };
  }
  return {
    kind: 'wallet',
    level: 'warning',
    label: '低于警戒线',
    statusLabel: '低于警戒线',
    statusText: '钱包余额低于警戒线',
  };
};

const getSubscriptionRiskMeta = (account) => {
  if (!account?.has_subscription_data) {
    return {
      kind: 'subscription',
      level: 'neutral',
      label: '未获取到订阅数据',
      statusLabel: '未知',
      statusText: '',
    };
  }
  const expireAt = Number(account?.subscription_earliest_expire_at || 0);
  if (expireAt <= 0) {
    return {
      kind: 'subscription',
      level: 'healthy',
      label: '订阅正常',
      statusLabel: '正常',
      statusText: '',
    };
  }
  const hoursLeft = dayjs.unix(expireAt).diff(dayjs(), 'hour', true);
  if (hoursLeft <= 24) {
    return {
      kind: 'subscription',
      level: 'critical',
      label: '订阅即将到期',
      statusLabel: '1天内到期',
      statusText: '订阅即将到期',
    };
  }
  if (hoursLeft <= 24 * 7) {
    return {
      kind: 'subscription',
      level: 'warning',
      label: '订阅临近到期',
      statusLabel: '7天内到期',
      statusText: '订阅临近到期',
    };
  }
  return {
    kind: 'subscription',
    level: 'healthy',
    label: '订阅正常',
    statusLabel: '正常',
    statusText: '',
  };
};

const getRiskPriority = (risk) => {
  const tone = getResourceRiskTone(risk?.level);
  const kindBias = risk?.kind === 'subscription' ? 2 : 1;
  return tone.priority + kindBias;
};

export const formatUpstreamExpiryDate = (timestamp, t) => {
  const next = Number(timestamp || 0);
  if (next <= 0) return t('无到期时间');
  return dayjs.unix(next).format('YYYY-MM-DD');
};

export const formatUpstreamSubscriptionRemaining = (account, status, t) => {
  if (!account?.has_subscription_data) return '--';
  if (account?.subscription_has_unlimited) return t('不限额');
  return formatMoney(account?.subscription_remaining_quota_usd, status);
};

// 默认模式按快照隐藏空订阅。显式只看订阅时保留状态，避免整张卡片没有指标。
export const shouldShowUpstreamAccountSubscription = (account) => {
  if (!account) return false;
  const mode = normalizeUpstreamAccountResourceDisplayMode(
    account.resource_display_mode,
    account.account_type,
  );
  return (
    mode === 'subscription' ||
    (mode === 'both' && !!account.has_subscription_data)
  );
};

export const buildAccountResourceMetrics = (
  account,
  siteStatus,
  t,
  options = {},
) => {
  const { defaultAlertThresholdUSD = DEFAULT_BALANCE_ALERT_THRESHOLD_USD } =
    options;

  const status = getUpstreamAccountDisplay(account, siteStatus);
  const accountStatus = account?.status || '';
  // 停用优先于同步失败：停用账户无论最近一次同步结果如何都统一中性展示并沉底。
  const isDisabled =
    account?.enabled === false ||
    accountStatus === 'disabled' ||
    accountStatus === 'not_configured';
  const hasFailedSync = !isDisabled && accountStatus === 'failed';
  const resourceDisplayMode = normalizeUpstreamAccountResourceDisplayMode(
    account?.resource_display_mode,
    account?.account_type,
  );
  const showWallet =
    resourceDisplayMode === 'both' || resourceDisplayMode === 'wallet';
  const showSubscription = shouldShowUpstreamAccountSubscription(account);
  const hasWallet = hasAccountWalletSnapshot(account);

  const buildWalletMetric = (risk, overrides = {}) => {
    const tone = getResourceRiskTone(risk?.level);
    const metaItems = [
      {
        label: t('累计已用'),
        value: hasWallet
          ? formatMoney(account?.wallet_used_total_usd, status)
          : '--',
      },
    ];

    // 添加警戒线信息
    const alertMeta = resolveAccountBalanceAlertThreshold(
      account,
      defaultAlertThresholdUSD,
    );
    if (alertMeta.disabled) {
      metaItems.push({
        label: t('低余额预警'),
        value: t('已关闭'),
      });
    } else {
      metaItems.push({
        label: t('警戒线'),
        value: formatMoney(alertMeta.thresholdUSD, status),
      });
    }

    return {
      key: 'wallet',
      kind: 'wallet',
      risk,
      title: t('钱包余额'),
      value:
        overrides.value ??
        (hasWallet ? formatMoney(account?.wallet_balance_usd, status) : '--'),
      valueTone: overrides.valueTone || tone.amountTone,
      badgeTone: overrides.badgeTone || tone.badgeTone,
      statusLabel: overrides.statusLabel || t(risk?.statusLabel || '正常'),
      metaItems,
    };
  };

  const buildSubscriptionMetric = (risk, overrides = {}) => {
    const tone = getResourceRiskTone(risk?.level);
    const hasSubscriptionData = !!account?.has_subscription_data;
    return {
      key: 'subscription',
      kind: 'subscription',
      risk,
      title: t('订阅剩余'),
      value:
        overrides.value ??
        (hasSubscriptionData
          ? formatUpstreamSubscriptionRemaining(account, status, t)
          : '--'),
      valueTone: overrides.valueTone || tone.amountTone,
      badgeTone: overrides.badgeTone || tone.badgeTone,
      statusLabel:
        overrides.statusLabel ||
        (hasSubscriptionData ? t(risk?.statusLabel || '正常') : t('未获取')),
      metaItems: hasSubscriptionData
        ? [
            {
              label: t('订阅已用'),
              value: formatMoney(account?.subscription_used_quota_usd, status),
            },
            {
              label: t('最早到期'),
              value: formatUpstreamExpiryDate(
                account?.subscription_earliest_expire_at,
                t,
              ),
            },
          ]
        : [
            {
              label: t('订阅状态'),
              value: t('未获取到订阅数据'),
            },
          ],
    };
  };

  if (hasFailedSync) {
    const neutralTone = getResourceRiskTone('neutral');
    return {
      metrics: [
        ...(showWallet
          ? [
              buildWalletMetric(
                {
                  kind: 'wallet',
                  level: 'neutral',
                  statusLabel: '同步失败',
                },
                {
                  value: '--',
                  valueTone: neutralTone.amountTone,
                  badgeTone: neutralTone.badgeTone,
                  statusLabel: t('同步失败'),
                },
              ),
            ]
          : []),
        ...(showSubscription
          ? [
              buildSubscriptionMetric(
                {
                  kind: 'subscription',
                  level: 'neutral',
                  statusLabel: '同步失败',
                },
                {
                  value: '--',
                  valueTone: neutralTone.amountTone,
                  badgeTone: neutralTone.badgeTone,
                  statusLabel: t('同步失败'),
                },
              ),
            ]
          : []),
      ],
      statusBar: null,
      accentBorderColor: neutralTone.accentBorderColor,
    };
  }

  if (isDisabled) {
    const neutralTone = getResourceRiskTone('neutral');
    return {
      metrics: [
        ...(showWallet
          ? [
              buildWalletMetric(
                {
                  kind: 'wallet',
                  level: 'neutral',
                  statusLabel: '已停用',
                },
                {
                  valueTone: neutralTone.amountTone,
                  badgeTone: neutralTone.badgeTone,
                  statusLabel: t('已停用'),
                },
              ),
            ]
          : []),
        ...(showSubscription
          ? [
              buildSubscriptionMetric(
                {
                  kind: 'subscription',
                  level: 'neutral',
                  statusLabel: '已停用',
                },
                {
                  valueTone: neutralTone.amountTone,
                  badgeTone: neutralTone.badgeTone,
                  statusLabel: t('已停用'),
                },
              ),
            ]
          : []),
      ],
      statusBar: null,
      accentBorderColor: neutralTone.accentBorderColor,
    };
  }

  const metrics = [];
  if (showWallet) {
    // 从未成功同步过余额：显示 -- 且中性状态，不参与低余额判断
    if (!hasWallet) {
      // 未同步：显示 -- 且中性状态
      const neutralTone = getResourceRiskTone('neutral');
      metrics.push(
        buildWalletMetric(
          {
            kind: 'wallet',
            level: 'neutral',
            statusLabel: '待同步',
          },
          {
            value: '--',
            valueTone: neutralTone.amountTone,
            badgeTone: neutralTone.badgeTone,
            statusLabel: t('待同步'),
          },
        ),
      );
    } else {
      const walletRisk = getWalletRiskMeta(account, {
        globalThresholdUSD: defaultAlertThresholdUSD,
      });
      metrics.push(buildWalletMetric(walletRisk));
    }
  }

  if (showSubscription) {
    const subscriptionRisk = getSubscriptionRiskMeta(account);
    metrics.push(buildSubscriptionMetric(subscriptionRisk));
  }

  const riskCandidates = metrics
    .map((item) => item.risk)
    .filter(
      (item) => item && (item.level === 'warning' || item.level === 'critical'),
    )
    .sort((left, right) => getRiskPriority(right) - getRiskPriority(left));

  const sharedRisk = riskCandidates[0] || null;
  const sharedRiskTone = getResourceRiskTone(sharedRisk?.level);
  const walletBalanceText = formatMoney(account?.wallet_balance_usd, status);
  const expiryDateText = formatUpstreamExpiryDate(
    account?.subscription_earliest_expire_at,
    t,
  );
  const topAccent =
    metrics
      .map((item) => getResourceRiskTone(item.risk?.level))
      .sort((left, right) => right.priority - left.priority)[0] ||
    getResourceRiskTone('healthy');

  let sharedRiskText = '';
  if (sharedRisk?.kind === 'wallet') {
    const alertMeta = resolveAccountBalanceAlertThreshold(
      account,
      defaultAlertThresholdUSD,
    );
    const thresholdText = formatMoney(alertMeta.thresholdUSD, status);
    sharedRiskText =
      sharedRisk.level === 'critical'
        ? t('钱包余额告急，当前 {{value}}', { value: walletBalanceText })
        : t('钱包余额低于警戒线 {{threshold}}，当前 {{value}}', {
            threshold: thresholdText,
            value: walletBalanceText,
          });
  } else if (sharedRisk?.kind === 'subscription') {
    sharedRiskText =
      sharedRisk.level === 'critical'
        ? t('订阅即将到期，最早 {{date}}', { date: expiryDateText })
        : t('订阅临近到期，最早 {{date}}', { date: expiryDateText });
  }

  return {
    metrics,
    statusBar: sharedRisk
      ? {
          text: sharedRiskText,
          tone: sharedRiskTone.statusBarTone,
        }
      : null,
    accentBorderColor: topAccent.accentBorderColor,
  };
};

export const getAccountBalanceVisualMeta = (
  account,
  status,
  t,
  options = {},
) => {
  const { defaultAlertThresholdUSD = DEFAULT_BALANCE_ALERT_THRESHOLD_USD } =
    options;
  const { metrics, statusBar, accentBorderColor } = buildAccountResourceMetrics(
    account,
    status,
    t,
    { defaultAlertThresholdUSD },
  );
  const walletMetric = metrics.find((item) => item.key === 'wallet');
  return {
    level: walletMetric?.risk?.level || 'neutral',
    label: walletMetric?.risk?.label ? t(walletMetric.risk.label) : '',
    helper: '',
    accentColor: accentBorderColor,
    amountTone: walletMetric?.valueTone || 'text-semi-color-text-0',
    badgeTone:
      walletMetric?.badgeTone || 'bg-semi-color-fill-1 text-semi-color-text-1',
    noticeTone: statusBar?.tone || '',
    showNotice: !!statusBar,
  };
};

/**
 * 详情抽屉等摘要位置的金额色调。直接复用 buildAccountResourceMetrics 的结论，
 * 保证同步失败 / 已停用 / 待同步账户与卡片一致地呈现为中性色。
 */
export const getAccountResourceSummaryTones = (account, options = {}) => {
  const { defaultAlertThresholdUSD = DEFAULT_BALANCE_ALERT_THRESHOLD_USD } =
    options;
  const neutral = getResourceRiskTone('neutral').amountTone;
  if (!account) return { wallet: neutral, subscription: neutral };
  const { metrics } = buildAccountResourceMetrics(
    { ...account, resource_display_mode: 'both', account_type: 'newapi' },
    undefined,
    (key) => key,
    { defaultAlertThresholdUSD },
  );
  const toneOf = (key) =>
    metrics.find((item) => item.key === key)?.valueTone || neutral;
  return {
    wallet: toneOf('wallet'),
    subscription: toneOf('subscription'),
  };
};

const toPositiveRate = (value) => {
  const rate = Number(value);
  return Number.isFinite(rate) && rate > 0 ? rate : 1;
};

const baseUSD = { quota_display_type: 'USD' };

// Keep the upstream snapshot separate from the global threshold's site currency.
// Old snapshots and incomplete rates can only establish the base USD amount.
export const getUpstreamAccountDisplay = (account, siteStatus) => {
  if (account?.account_type === 'sub2api') return baseUSD;
  if (account?.account_type !== 'newapi') return siteStatus;
  const display = account.remote_display;
  switch (display?.quota_display_type) {
    case 'CNY':
      return Number.isFinite(display.usd_exchange_rate) &&
        display.usd_exchange_rate > 0
        ? display
        : baseUSD;
    case 'CUSTOM':
      return Number.isFinite(display.custom_currency_exchange_rate) &&
        display.custom_currency_exchange_rate > 0
        ? display
        : baseUSD;
    case 'TOKENS':
      return Number.isFinite(account.remote_quota_per_unit) &&
        account.remote_quota_per_unit > 0
        ? { ...display, quota_per_unit: account.remote_quota_per_unit }
        : baseUSD;
    default:
      return baseUSD;
  }
};

export const getDisplayCurrency = (status) => {
  const displayType = status?.quota_display_type || 'USD';
  if (displayType === 'TOKENS' && status.quota_per_unit > 0) {
    return { symbol: 'Tokens ', rate: status.quota_per_unit };
  }
  if (displayType === 'CNY') {
    return { symbol: '¥', rate: toPositiveRate(status?.usd_exchange_rate) };
  }
  if (displayType === 'CUSTOM') {
    return {
      symbol: status?.custom_currency_symbol || '¤',
      rate: toPositiveRate(status?.custom_currency_exchange_rate),
    };
  }
  return { symbol: '$', rate: 1 };
};

export const formatMoney = (value, status, digits) => {
  const { symbol, rate } = getDisplayCurrency(status);
  const amount = Number(value ?? 0) * rate;
  if (!Number.isFinite(amount)) return '--';
  const type = status?.quota_display_type;
  const precision =
    type === 'TOKENS' ? 0 : (digits ?? (type === 'CNY' ? 2 : 3));
  // Tiny balances must not look like an empty wallet.
  if (amount !== 0 && Math.abs(amount) < 0.5 * 10 ** -precision) {
    return symbol + Number(amount.toPrecision(3));
  }
  return (
    symbol +
    amount.toLocaleString('en-US', {
      minimumFractionDigits: precision,
      maximumFractionDigits: precision,
    })
  );
};

/**
 * 解析账户的有效余额警戒线
 * @param {Object} account - 账户对象
 * @param {number} globalThresholdUSD - 全局默认警戒线（USD），缺省 50
 * @returns {{ thresholdUSD: number, source: 'custom'|'global', disabled: boolean }}
 */
export const resolveAccountBalanceAlertThreshold = (
  account,
  globalThresholdUSD = DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
) => {
  const customThreshold = normalizeBalanceAlertThresholdUSD(
    account?.balance_alert_threshold_usd,
  );
  if (customThreshold !== null) {
    return {
      thresholdUSD: customThreshold,
      source: 'custom',
      disabled: customThreshold === 0,
    };
  }
  const normalizedGlobal =
    normalizeBalanceAlertThresholdUSD(globalThresholdUSD);
  const thresholdUSD =
    normalizedGlobal === null
      ? DEFAULT_BALANCE_ALERT_THRESHOLD_USD
      : normalizedGlobal;
  return {
    thresholdUSD,
    source: 'global',
    disabled: thresholdUSD === 0,
  };
};

const roundTo = (value, digits) => {
  const factor = 10 ** digits;
  return Math.round(value * factor) / factor;
};

/**
 * USD 转本地显示币种（用于输入框初始值）。空值返回 ''，保留 4 位小数去除浮点噪声。
 */
export const usdToDisplayThreshold = (usdValue, status) => {
  if (isBlankValue(usdValue)) return '';
  const num = Number(usdValue);
  if (!Number.isFinite(num)) return '';
  return roundTo(num * getDisplayCurrency(status).rate, 4);
};

/**
 * 本地显示币种转 USD（与后端 decimal(18,6) 精度一致）。空值或非法值返回 null。
 */
export const displayThresholdToUSD = (displayValue, status) => {
  if (isBlankValue(displayValue)) return null;
  const num = Number(displayValue);
  if (!Number.isFinite(num)) return null;
  return roundTo(num / getDisplayCurrency(status).rate, 6);
};

/**
 * 账户是否已有至少一次成功的余额快照。
 */
export const hasAccountWalletSnapshot = (account) =>
  Number(account?.last_success_at || 0) > 0 ||
  Number(account?.snapshot_count || 0) > 0;

const isAccountDisabledForAlert = (account) => {
  const status = account?.status || '';
  return (
    account?.enabled === false ||
    status === 'disabled' ||
    status === 'not_configured'
  );
};

/**
 * 判断账户是否参与钱包余额预警与排序
 * 需要同时满足：
 * 1. enabled !== false 且 status !== 'disabled' 且 status !== 'not_configured'
 * 2. 展示钱包（resource_display_mode !== 'subscription'）
 * 3. status !== 'failed'
 * 4. 有至少一次有效余额同步快照
 */
export const shouldAccountParticipateInWalletAlert = (account) => {
  if (!account || isAccountDisabledForAlert(account)) return false;
  if ((account?.status || '') === 'failed') return false;

  const resourceDisplayMode = normalizeUpstreamAccountResourceDisplayMode(
    account?.resource_display_mode,
    account?.account_type,
  );
  if (resourceDisplayMode === 'subscription') return false;

  return hasAccountWalletSnapshot(account);
};

/**
 * 账户当前是否低于（有效）余额警戒线。
 * 失败 / 停用 / 未同步 / 纯订阅账户永远返回 false；警戒线为 0（关闭）时返回 false。
 */
export const isAccountBelowBalanceAlert = (
  account,
  defaultAlertThresholdUSD = DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
) => {
  if (!shouldAccountParticipateInWalletAlert(account)) return false;
  const { thresholdUSD, disabled } = resolveAccountBalanceAlertThreshold(
    account,
    defaultAlertThresholdUSD,
  );
  if (disabled) return false;
  return Number(account?.wallet_balance_usd || 0) < thresholdUSD;
};

const compareGroupNames = (left, right) => left.localeCompare(right, 'zh-CN');

/**
 * 收集所有不重复的分组名称（按中文拼音 / 字母顺序排序）
 */
export const collectUpstreamAccountGroups = (accounts) => {
  const groupSet = new Set();
  (Array.isArray(accounts) ? accounts : []).forEach((acc) => {
    const groupName = String(acc?.group_name || '').trim();
    if (groupName) groupSet.add(groupName);
  });
  return Array.from(groupSet).sort(compareGroupNames);
};

export const UPSTREAM_ACCOUNT_VIEW_MODES = ['flat', 'grouped'];
export const UPSTREAM_ACCOUNT_SORT_OPTIONS = [
  'balance_asc',
  'balance_desc',
  'name_asc',
  'last_synced_desc',
];

/**
 * 校验 localStorage 中的视图偏好，非法值回落为默认值。
 */
export const normalizeUpstreamAccountViewPrefs = (prefs) => ({
  viewMode: UPSTREAM_ACCOUNT_VIEW_MODES.includes(prefs?.viewMode)
    ? prefs.viewMode
    : 'flat',
  sortBy: UPSTREAM_ACCOUNT_SORT_OPTIONS.includes(prefs?.sortBy)
    ? prefs.sortBy
    : 'balance_asc',
});

/**
 * 按搜索词与分组筛选账户（不排序、不叠加“仅看预警”，不修改入参）。
 */
export const filterUpstreamAccountsByScope = (accounts, options = {}) => {
  const { searchQuery = '', groupFilter = '__all__' } = options;
  let result = Array.isArray(accounts) ? [...accounts] : [];

  const q = String(searchQuery || '')
    .trim()
    .toLowerCase();
  if (q) {
    result = result.filter((item) =>
      [item?.name, item?.base_url, item?.group_name, item?.remark].some(
        (field) =>
          String(field || '')
            .toLowerCase()
            .includes(q),
      ),
    );
  }

  if (groupFilter && groupFilter !== '__all__') {
    if (groupFilter === UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP) {
      return [];
    }
    if (groupFilter === '__ungrouped__') {
      result = result.filter((item) => !String(item?.group_name || '').trim());
    } else {
      result = result.filter(
        (item) => String(item?.group_name || '').trim() === groupFilter,
      );
    }
  }
  return result;
};

/**
 * 排序分层：
 * - Tier 0：低于警戒线（始终置顶）
 * - Tier 1：参与余额判断的正常账户（按用户选择排序）
 * - Tier 2：启用但不参与余额判断（同步失败 > 待同步 > 纯订阅）
 * - Tier 3：已停用 / 未配置（沉底）
 */
const getUpstreamAccountSortTier = (account, defaultAlertThresholdUSD) => {
  if (isAccountDisabledForAlert(account)) return { tier: 3, rank: 0 };
  if (isAccountBelowBalanceAlert(account, defaultAlertThresholdUSD)) {
    return { tier: 0, rank: 0 };
  }
  if (shouldAccountParticipateInWalletAlert(account)) {
    return { tier: 1, rank: 0 };
  }
  if ((account?.status || '') === 'failed') return { tier: 2, rank: 0 };
  const resourceDisplayMode = normalizeUpstreamAccountResourceDisplayMode(
    account?.resource_display_mode,
    account?.account_type,
  );
  if (resourceDisplayMode !== 'subscription') {
    // 展示钱包但还没有任何成功快照：待同步
    return { tier: 2, rank: 1 };
  }
  return { tier: 2, rank: 2 };
};

const compareAccountNames = (a, b) =>
  String(a?.name || '')
    .toLowerCase()
    .localeCompare(String(b?.name || '').toLowerCase(), 'zh-CN');

const compareAccountIds = (a, b) => Number(a?.id || 0) - Number(b?.id || 0);

const compareByUserSort = (a, b, sortBy) => {
  const aBalance = Number(a?.wallet_balance_usd || 0);
  const bBalance = Number(b?.wallet_balance_usd || 0);
  switch (sortBy) {
    case 'balance_desc':
      return bBalance - aBalance;
    case 'name_asc':
      return compareAccountNames(a, b);
    case 'last_synced_desc':
      return Number(b?.last_synced_at || 0) - Number(a?.last_synced_at || 0);
    case 'balance_asc':
    default:
      return aBalance - bBalance;
  }
};

/**
 * 过滤并排序账户（返回新数组，绝不原地修改入参）
 * @param {Array} accounts - 账户数组
 * @param {Object} options - 选项
 *   - searchQuery: 搜索关键词
 *   - groupFilter: '__all__' | '__ungrouped__' | 具体分组名
 *   - sortBy: 'balance_asc' | 'balance_desc' | 'name_asc' | 'last_synced_desc'
 *   - onlyAlerts: 仅显示低余额预警账户
 *   - globalAlertThresholdUSD: 全局警戒线（用于判断预警）
 * @returns {Array} 排序后的账户
 */
export const filterAndSortUpstreamAccounts = (accounts, options = {}) => {
  const {
    sortBy = 'balance_asc',
    onlyAlerts = false,
    globalAlertThresholdUSD = DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
  } = options;

  let result = filterUpstreamAccountsByScope(accounts, options);
  if (onlyAlerts) {
    result = result.filter((item) =>
      isAccountBelowBalanceAlert(item, globalAlertThresholdUSD),
    );
  }

  const tiers = new Map(
    result.map((item) => [
      item,
      getUpstreamAccountSortTier(item, globalAlertThresholdUSD),
    ]),
  );

  return result.sort((a, b) => {
    const aTier = tiers.get(a);
    const bTier = tiers.get(b);
    if (aTier.tier !== bTier.tier) return aTier.tier - bTier.tier;

    if (aTier.tier === 0) {
      // 预警区：余额从少到多 → 警戒缺口从大到小 → 名称 → ID
      const aBalance = Number(a?.wallet_balance_usd || 0);
      const bBalance = Number(b?.wallet_balance_usd || 0);
      if (aBalance !== bBalance) return aBalance - bBalance;
      const aGap =
        resolveAccountBalanceAlertThreshold(a, globalAlertThresholdUSD)
          .thresholdUSD - aBalance;
      const bGap =
        resolveAccountBalanceAlertThreshold(b, globalAlertThresholdUSD)
          .thresholdUSD - bBalance;
      if (aGap !== bGap) return bGap - aGap;
    } else if (aTier.tier === 1) {
      const diff = compareByUserSort(a, b, sortBy);
      if (diff !== 0) return diff;
    } else if (aTier.tier === 2) {
      if (aTier.rank !== bTier.rank) return aTier.rank - bTier.rank;
    }

    return compareAccountNames(a, b) || compareAccountIds(a, b);
  });
};

/**
 * 按分组构建账户分组视图数据（入参应为已排序账户，组内保持原顺序）。
 * 返回 [{ id, type: 'alert' | 'group' | 'ungrouped', groupName, accounts }]；
 * 低于警戒线的账户跨组汇总到首个 alert 分区，不会在原分组中重复出现。
 * 标题由渲染层按 type 翻译，此处不生成任何展示文案。
 */
export const buildUpstreamAccountGroupSections = (
  sortedAccounts,
  options = {},
) => {
  const { globalAlertThresholdUSD = DEFAULT_BALANCE_ALERT_THRESHOLD_USD } =
    options;
  const list = Array.isArray(sortedAccounts) ? sortedAccounts : [];

  const alertAccounts = [];
  const groupMap = new Map();
  const ungrouped = [];
  list.forEach((account) => {
    if (isAccountBelowBalanceAlert(account, globalAlertThresholdUSD)) {
      alertAccounts.push(account);
      return;
    }
    const groupName = String(account?.group_name || '').trim();
    if (!groupName) {
      ungrouped.push(account);
      return;
    }
    if (!groupMap.has(groupName)) groupMap.set(groupName, []);
    groupMap.get(groupName).push(account);
  });

  const sections = [];
  if (alertAccounts.length > 0) {
    sections.push({
      id: '__alerts__',
      type: 'alert',
      groupName: '',
      accounts: alertAccounts,
    });
  }
  Array.from(groupMap.keys())
    .sort(compareGroupNames)
    .forEach((groupName) => {
      sections.push({
        id: `group:${groupName}`,
        type: 'group',
        groupName,
        accounts: groupMap.get(groupName),
      });
    });
  if (ungrouped.length > 0) {
    sections.push({
      id: '__ungrouped__',
      type: 'ungrouped',
      groupName: '',
      accounts: ungrouped,
    });
  }
  return sections;
};
