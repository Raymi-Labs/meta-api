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
import { describe, it, expect } from 'bun:test';
import fs from 'node:fs';
import path from 'node:path';
import {
  DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
  UPSTREAM_ACCOUNT_RISK_I18N_KEYS,
  UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP,
  buildAccountResourceMetrics,
  buildUpstreamAccountGroupSections,
  collectUpstreamAccountGroups,
  createUpstreamAccountDraftFromCandidate,
  displayThresholdToUSD,
  filterAndSortUpstreamAccounts,
  filterUnconfiguredCandidates,
  filterUpstreamAccountsByScope,
  getAccountResourceSummaryTones,
  getDisplayCurrency,
  getUpstreamAccountDisplay,
  getUpstreamAccountWebsiteUrl,
  isAccountBelowBalanceAlert,
  normalizeBalanceAlertThresholdUSD,
  normalizeUpstreamAccountViewPrefs,
  prepareUpstreamAccountDraftForSave,
  resolveAccountBalanceAlertThreshold,
  shouldAccountParticipateInWalletAlert,
  shouldShowUpstreamAccountSubscription,
  usdToDisplayThreshold,
} from './utils';

const identityT = (key, values) =>
  values
    ? Object.entries(values).reduce(
        (text, [name, value]) => text.replace(`{{${name}}}`, value),
        key,
      )
    : key;

const USD = { quota_display_type: 'USD' };
const CNY = { quota_display_type: 'CNY', usd_exchange_rate: 7.3 };

const synced = {
  enabled: true,
  status: 'ready',
  account_type: 'newapi',
  resource_display_mode: 'both',
  last_success_at: 1796400000,
  snapshot_count: 3,
  balance_alert_threshold_usd: null,
};

// 与浏览器验收脚本一致的 8 个夹具账户
const fixtureAccounts = () => [
  {
    ...synced,
    id: 1,
    name: '主力-A',
    group_name: '主力线路',
    wallet_balance_usd: 80,
    balance_alert_threshold_usd: 200,
    last_synced_at: 1796400100,
  },
  {
    ...synced,
    id: 2,
    name: '中转-低额',
    group_name: '备用中转',
    wallet_balance_usd: 12.5,
    last_synced_at: 1796400200,
  },
  {
    ...synced,
    id: 3,
    name: '主力-告急',
    group_name: '主力线路',
    wallet_balance_usd: 4.2,
    last_synced_at: 1796400300,
  },
  {
    ...synced,
    id: 4,
    name: '备用-小号',
    group_name: '备用中转',
    wallet_balance_usd: 18,
    balance_alert_threshold_usd: 10,
    last_synced_at: 1796400400,
  },
  {
    ...synced,
    id: 5,
    name: '大额-直连',
    group_name: '',
    wallet_balance_usd: 320,
    last_synced_at: 1796400050,
  },
  {
    ...synced,
    id: 6,
    name: '纯订阅包月',
    group_name: '包月池',
    resource_display_mode: 'subscription',
    wallet_balance_usd: 0,
    has_subscription_data: true,
    subscription_remaining_quota_usd: 60,
    last_synced_at: 1796400500,
  },
  {
    ...synced,
    id: 7,
    name: '同步异常号',
    group_name: '备用中转',
    status: 'failed',
    error_message: '远端 502',
    wallet_balance_usd: 0,
    last_synced_at: 1796400600,
  },
  {
    ...synced,
    id: 8,
    name: '已停用旧号',
    group_name: '备用中转',
    enabled: false,
    status: 'disabled',
    wallet_balance_usd: 0,
    last_synced_at: 1796400700,
  },
];

const names = (list) => list.map((item) => item.name);

describe('upstream wallet display', () => {
  const site = {
    quota_display_type: 'CUSTOM',
    custom_currency_symbol: '⚡',
    custom_currency_exchange_rate: 9,
  };
  const account = {
    ...synced,
    remote_display: CNY,
    remote_quota_per_unit: 1000,
    wallet_balance_usd: 3208,
    wallet_used_total_usd: 12.5,
  };
  const render = (overrides) =>
    buildAccountResourceMetrics({ ...account, ...overrides }, site, identityT);
  const balance = (overrides) => render(overrides).metrics[0].value;

  it('uses the snapshot currency for wallet, usage, threshold and subscriptions', () => {
    const { metrics } = render({
      has_subscription_data: true,
      subscription_remaining_quota_usd: 8,
      subscription_used_quota_usd: 2,
    });
    expect(metrics[0].value).toBe('¥23,418.40');
    expect(metrics[0].metaItems.map((item) => item.value)).toEqual([
      '¥91.25',
      '¥365.00',
    ]);
    expect(metrics[1].value).toBe('¥58.40');
    expect(metrics[1].metaItems[0].value).toBe('¥14.60');
    expect(
      displayThresholdToUSD(365, getUpstreamAccountDisplay(account, site)),
    ).toBe(50);
    expect(site.custom_currency_exchange_rate).toBe(9);
  });

  it('compares normalized balances even when their labels use different currencies', () => {
    const cny = { ...account, id: 1, wallet_balance_usd: 12.5 };
    const usd = {
      ...account,
      id: 2,
      wallet_balance_usd: 35,
      remote_display: USD,
    };
    expect(render(cny).statusBar.text).toContain('¥365.00，当前 ¥91.25');
    expect(
      filterAndSortUpstreamAccounts([usd, cny], { onlyAlerts: true }).map(
        (a) => a.id,
      ),
    ).toEqual([1, 2]);
    expect(render({ wallet_balance_usd: 50 }).statusBar).toBeNull();
  });

  it('handles custom units, raw tokens, USD, negative and very small balances', () => {
    expect(
      balance({
        remote_display: {
          quota_display_type: 'CUSTOM',
          custom_currency_symbol: '★',
          custom_currency_exchange_rate: 2,
        },
      }),
    ).toBe('★6,416.000');
    expect(balance({ remote_display: { quota_display_type: 'TOKENS' } })).toBe(
      'Tokens 3,208,000',
    );
    expect(balance({ remote_display: USD })).toBe('$3,208.000');
    expect(balance({ account_type: 'sub2api' })).toBe('$3,208.000');
    expect(balance({ wallet_balance_usd: -2 })).toBe('¥-14.60');
    expect(balance({ wallet_balance_usd: 0.0001 })).toBe('¥0.00073');
    expect(balance({ wallet_balance_usd: 0 })).toBe('¥0.00');
  });

  it('does not assume a local rate when a snapshot is old or invalid', () => {
    for (const remote_display of [
      undefined,
      {},
      { ...CNY, usd_exchange_rate: 0 },
      { ...CNY, usd_exchange_rate: Infinity },
    ]) {
      expect(balance({ remote_display })).toBe('$3,208.000');
    }
    expect(balance({ status: 'failed' })).toBe('--');
    expect(balance({ last_success_at: 0, snapshot_count: 0 })).toBe('--');
    expect(
      balance({ enabled: false, last_success_at: 0, snapshot_count: 0 }),
    ).toBe('--');
  });
});

describe('resolveAccountBalanceAlertThreshold', () => {
  it('returns custom threshold when valid positive number', () => {
    expect(
      resolveAccountBalanceAlertThreshold(
        { balance_alert_threshold_usd: 100 },
        50,
      ),
    ).toEqual({ thresholdUSD: 100, source: 'custom', disabled: false });
  });

  it('returns disabled when custom threshold is 0', () => {
    expect(
      resolveAccountBalanceAlertThreshold(
        { balance_alert_threshold_usd: 0 },
        50,
      ),
    ).toEqual({ thresholdUSD: 0, source: 'custom', disabled: true });
  });

  it('inherits global threshold when custom is null / blank', () => {
    for (const value of [null, undefined, '']) {
      expect(
        resolveAccountBalanceAlertThreshold(
          { balance_alert_threshold_usd: value },
          30,
        ),
      ).toEqual({ thresholdUSD: 30, source: 'global', disabled: false });
    }
  });

  it('treats global 0 as disabled and falls back to default for invalid global', () => {
    expect(resolveAccountBalanceAlertThreshold({}, 0)).toEqual({
      thresholdUSD: 0,
      source: 'global',
      disabled: true,
    });
    expect(resolveAccountBalanceAlertThreshold({}, null).thresholdUSD).toBe(
      DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
    );
    expect(resolveAccountBalanceAlertThreshold({}, -5).thresholdUSD).toBe(
      DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
    );
  });
});

describe('shouldAccountParticipateInWalletAlert / isAccountBelowBalanceAlert', () => {
  it('excludes disabled, failed, subscription-only and never-synced accounts', () => {
    const base = { ...synced, wallet_balance_usd: 1 };
    expect(
      shouldAccountParticipateInWalletAlert({ ...base, enabled: false }),
    ).toBe(false);
    expect(
      shouldAccountParticipateInWalletAlert({ ...base, status: 'disabled' }),
    ).toBe(false);
    expect(
      shouldAccountParticipateInWalletAlert({
        ...base,
        status: 'not_configured',
      }),
    ).toBe(false);
    expect(
      shouldAccountParticipateInWalletAlert({ ...base, status: 'failed' }),
    ).toBe(false);
    expect(
      shouldAccountParticipateInWalletAlert({
        ...base,
        resource_display_mode: 'subscription',
      }),
    ).toBe(false);
    expect(
      shouldAccountParticipateInWalletAlert({
        ...base,
        last_success_at: 0,
        snapshot_count: 0,
      }),
    ).toBe(false);
    expect(shouldAccountParticipateInWalletAlert(base)).toBe(true);
    expect(shouldAccountParticipateInWalletAlert(null)).toBe(false);
  });

  it('uses the independent threshold over the global one', () => {
    // 主力号 $80 / 独立 $200：低于警戒线
    expect(
      isAccountBelowBalanceAlert(
        { ...synced, wallet_balance_usd: 80, balance_alert_threshold_usd: 200 },
        50,
      ),
    ).toBe(true);
    // 备用号 $15 / 独立 $10：即使低于全局 $50 也不预警
    expect(
      isAccountBelowBalanceAlert(
        { ...synced, wallet_balance_usd: 15, balance_alert_threshold_usd: 10 },
        50,
      ),
    ).toBe(false);
    // 独立 0：关闭预警
    expect(
      isAccountBelowBalanceAlert(
        { ...synced, wallet_balance_usd: 0, balance_alert_threshold_usd: 0 },
        50,
      ),
    ).toBe(false);
  });

  it('never alerts subscription-only, failed or disabled accounts with $0 wallet', () => {
    const [, , , , , subscription, failed, disabled] = fixtureAccounts();
    for (const account of [subscription, failed, disabled]) {
      expect(isAccountBelowBalanceAlert(account, 50)).toBe(false);
    }
  });
});

describe('collectUpstreamAccountGroups', () => {
  it('collects unique trimmed names sorted with zh-CN collation', () => {
    const groups = collectUpstreamAccountGroups([
      { group_name: '主力线路' },
      { group_name: ' 备用中转 ' },
      { group_name: '包月池' },
      { group_name: '主力线路' },
      { group_name: '' },
      { group_name: null },
    ]);
    expect(groups).toEqual(
      ['主力线路', '备用中转', '包月池'].sort((a, b) =>
        a.localeCompare(b, 'zh-CN'),
      ),
    );
    expect(collectUpstreamAccountGroups(undefined)).toEqual([]);
  });
});

describe('filterAndSortUpstreamAccounts', () => {
  const ALERTS = ['主力-告急', '中转-低额', '主力-A'];
  const TAIL = ['同步异常号', '纯订阅包月', '已停用旧号'];

  it('puts Tier 0 alerts first, then normal, Tier 2, Tier 3 (balance_asc)', () => {
    expect(
      names(
        filterAndSortUpstreamAccounts(fixtureAccounts(), {
          globalAlertThresholdUSD: 50,
        }),
      ),
    ).toEqual([...ALERTS, '备用-小号', '大额-直连', ...TAIL]);
  });

  it('keeps Tier 0 pinned in the same order for every sort option', () => {
    const cases = {
      balance_desc: ['大额-直连', '备用-小号'],
      name_asc: ['备用-小号', '大额-直连'].sort((a, b) =>
        a.toLowerCase().localeCompare(b.toLowerCase(), 'zh-CN'),
      ),
      last_synced_desc: ['备用-小号', '大额-直连'],
    };
    for (const [sortBy, normal] of Object.entries(cases)) {
      expect(
        names(
          filterAndSortUpstreamAccounts(fixtureAccounts(), {
            sortBy,
            globalAlertThresholdUSD: 50,
          }),
        ),
      ).toEqual([...ALERTS, ...normal, ...TAIL]);
    }
  });

  it('orders Tier 2 as failed > unsynced > subscription and sinks disabled subscription to Tier 3', () => {
    const accounts = [
      {
        ...synced,
        id: 21,
        name: 'disabled-subscription',
        enabled: false,
        status: 'disabled',
        resource_display_mode: 'subscription',
      },
      {
        ...synced,
        id: 22,
        name: 'subscription',
        resource_display_mode: 'subscription',
      },
      {
        ...synced,
        id: 23,
        name: 'unsynced',
        status: '',
        last_success_at: 0,
        snapshot_count: 0,
      },
      { ...synced, id: 24, name: 'failed', status: 'failed' },
      { ...synced, id: 25, name: 'healthy', wallet_balance_usd: 500 },
      {
        ...synced,
        id: 26,
        name: 'not-configured',
        status: 'not_configured',
        wallet_balance_usd: 1,
      },
    ];
    const result = names(
      filterAndSortUpstreamAccounts(accounts, { globalAlertThresholdUSD: 50 }),
    );
    expect(result.slice(0, 4)).toEqual([
      'healthy',
      'failed',
      'unsynced',
      'subscription',
    ]);
    expect(result.slice(4).sort()).toEqual([
      'disabled-subscription',
      'not-configured',
    ]);
  });

  it('never mutates the input array', () => {
    const input = Object.freeze(fixtureAccounts());
    const before = names(input);
    const result = filterAndSortUpstreamAccounts(input, {
      globalAlertThresholdUSD: 50,
    });
    expect(names(input)).toEqual(before);
    expect(result).not.toBe(input);
  });

  it('applies search, group filter and onlyAlerts', () => {
    expect(
      names(
        filterAndSortUpstreamAccounts(fixtureAccounts(), {
          groupFilter: '主力线路',
          globalAlertThresholdUSD: 50,
        }),
      ),
    ).toEqual(['主力-告急', '主力-A']);
    expect(
      names(
        filterAndSortUpstreamAccounts(fixtureAccounts(), {
          groupFilter: '__ungrouped__',
          globalAlertThresholdUSD: 50,
        }),
      ),
    ).toEqual(['大额-直连']);
    expect(
      names(
        filterAndSortUpstreamAccounts(fixtureAccounts(), {
          onlyAlerts: true,
          globalAlertThresholdUSD: 50,
        }),
      ),
    ).toEqual(ALERTS);
    expect(
      names(
        filterAndSortUpstreamAccounts(fixtureAccounts(), {
          searchQuery: '  备用中转 ',
          globalAlertThresholdUSD: 50,
        }),
      ),
    ).toEqual(['中转-低额', '备用-小号', '同步异常号', '已停用旧号']);
  });

  it('recomputes alerts when the global threshold changes', () => {
    expect(
      names(
        filterAndSortUpstreamAccounts(fixtureAccounts(), {
          onlyAlerts: true,
          globalAlertThresholdUSD: 10,
        }),
      ),
    ).toEqual(['主力-告急', '主力-A']);
  });
});

describe('filterUpstreamAccountsByScope', () => {
  it('returns a copy filtered by search and group only', () => {
    const input = fixtureAccounts();
    const result = filterUpstreamAccountsByScope(input, {
      groupFilter: '备用中转',
    });
    expect(result).not.toBe(input);
    expect(result.length).toBe(4);
    expect(filterUpstreamAccountsByScope(null)).toEqual([]);
  });
});

describe('buildUpstreamAccountGroupSections', () => {
  it('builds a cross-group alert section followed by named groups and ungrouped', () => {
    const sorted = filterAndSortUpstreamAccounts(fixtureAccounts(), {
      globalAlertThresholdUSD: 50,
    });
    const sections = buildUpstreamAccountGroupSections(sorted, {
      globalAlertThresholdUSD: 50,
    });
    expect(sections[0]).toMatchObject({
      id: '__alerts__',
      type: 'alert',
      groupName: '',
    });
    expect(names(sections[0].accounts)).toEqual([
      '主力-告急',
      '中转-低额',
      '主力-A',
    ]);
    // 预警账户保留原分组字段，便于卡片继续展示分组 Tag
    expect(sections[0].accounts.map((item) => item.group_name)).toEqual([
      '主力线路',
      '备用中转',
      '主力线路',
    ]);

    const named = sections.filter((section) => section.type === 'group');
    expect(named.map((section) => section.groupName)).toEqual(
      ['包月池', '备用中转'].sort((a, b) => a.localeCompare(b, 'zh-CN')),
    );
    expect(
      names(named.find((section) => section.groupName === '备用中转').accounts),
    ).toEqual(['备用-小号', '同步异常号', '已停用旧号']);
    // 所有成员都在预警区的分组不会出现空分区
    expect(named.some((section) => section.groupName === '主力线路')).toBe(
      false,
    );

    const last = sections.at(-1);
    expect(last).toMatchObject({ id: '__ungrouped__', type: 'ungrouped' });
    expect(names(last.accounts)).toEqual(['大额-直连']);

    // 不重复、不遗漏
    const all = sections.flatMap((section) =>
      section.accounts.map((item) => item.id),
    );
    expect(all.length).toBe(8);
    expect(new Set(all).size).toBe(8);
    // 不生成任何展示文案
    for (const section of sections) expect(section.name).toBeUndefined();
  });

  it('omits the alert section when nothing is below threshold', () => {
    const sections = buildUpstreamAccountGroupSections(
      [
        {
          ...synced,
          id: 1,
          name: 'a',
          group_name: 'g',
          wallet_balance_usd: 100,
        },
      ],
      { globalAlertThresholdUSD: 50 },
    );
    expect(sections.map((section) => section.type)).toEqual(['group']);
  });
});

describe('prepareUpstreamAccountDraftForSave', () => {
  const draft = {
    id: 3,
    name: 'n',
    base_url: 'example.com',
    account_type: 'newapi',
    user_id: 1,
  };

  it('normalizes blank thresholds to an explicit null (inherit global)', () => {
    for (const value of ['', '   ', null, undefined]) {
      const prepared = prepareUpstreamAccountDraftForSave({
        ...draft,
        balance_alert_threshold_usd: value,
      });
      expect(prepared.balance_alert_threshold_usd).toBeNull();
      expect(JSON.stringify(prepared)).toContain(
        '"balance_alert_threshold_usd":null',
      );
    }
  });

  it('keeps 0 (alert off) and positive numbers, drops invalid values', () => {
    expect(
      prepareUpstreamAccountDraftForSave({
        ...draft,
        balance_alert_threshold_usd: 0,
      }).balance_alert_threshold_usd,
    ).toBe(0);
    expect(
      prepareUpstreamAccountDraftForSave({
        ...draft,
        balance_alert_threshold_usd: '12.5',
      }).balance_alert_threshold_usd,
    ).toBe(12.5);
    expect(
      prepareUpstreamAccountDraftForSave({
        ...draft,
        balance_alert_threshold_usd: -1,
      }).balance_alert_threshold_usd,
    ).toBeNull();
    expect(normalizeBalanceAlertThresholdUSD('abc')).toBeNull();
  });

  it('always sends group_name, trimmed and capped at 64 characters', () => {
    const cleared = prepareUpstreamAccountDraftForSave({
      ...draft,
      group_name: undefined,
    });
    expect(cleared.group_name).toBe('');
    expect(JSON.stringify(cleared)).toContain('"group_name":""');
    expect(
      prepareUpstreamAccountDraftForSave({
        ...draft,
        group_name: '  主力线路  ',
      }).group_name,
    ).toBe('主力线路');
    expect(
      Array.from(
        prepareUpstreamAccountDraftForSave({
          ...draft,
          group_name: '组'.repeat(80),
        }).group_name,
      ).length,
    ).toBe(64);
  });
});

describe('currency conversion', () => {
  it('converts thresholds between USD and the display currency', () => {
    expect(usdToDisplayThreshold(50, USD)).toBe(50);
    expect(usdToDisplayThreshold(50, CNY)).toBe(365);
    expect(displayThresholdToUSD(365, CNY)).toBe(50);
    expect(
      usdToDisplayThreshold(10, {
        quota_display_type: 'CUSTOM',
        custom_currency_symbol: '€',
        custom_currency_exchange_rate: 0.9,
      }),
    ).toBe(9);
  });

  it('keeps blank input blank and removes float noise', () => {
    expect(usdToDisplayThreshold(null, CNY)).toBe('');
    expect(usdToDisplayThreshold('', CNY)).toBe('');
    expect(displayThresholdToUSD('', CNY)).toBeNull();
    expect(displayThresholdToUSD(null, CNY)).toBeNull();
    // 12.34 CNY 往返不产生抖动
    const usd = displayThresholdToUSD(12.34, CNY);
    expect(usdToDisplayThreshold(usd, CNY)).toBe(12.34);
    expect(usdToDisplayThreshold(0.1 + 0.2, USD)).toBe(0.3);
  });

  it('falls back to rate 1 for invalid exchange rates', () => {
    expect(
      getDisplayCurrency({ quota_display_type: 'CNY', usd_exchange_rate: 0 })
        .rate,
    ).toBe(1);
    expect(
      getDisplayCurrency({
        quota_display_type: 'CNY',
        usd_exchange_rate: '7.2',
      }).rate,
    ).toBe(7.2);
  });
});

describe('buildAccountResourceMetrics / getAccountResourceSummaryTones consistency', () => {
  const NEUTRAL = 'text-semi-color-text-0';
  const walletOf = (account) =>
    buildAccountResourceMetrics(account, USD, identityT, {
      defaultAlertThresholdUSD: 50,
    }).metrics.find((item) => item.key === 'wallet');

  it('isolates failed accounts: wallet shows -- with neutral tone', () => {
    const failed = fixtureAccounts()[6];
    expect(walletOf(failed).value).toBe('--');
    expect(walletOf(failed).valueTone).toBe(NEUTRAL);
    expect(
      getAccountResourceSummaryTones(failed, { defaultAlertThresholdUSD: 50 }),
    ).toEqual({
      wallet: NEUTRAL,
      subscription: NEUTRAL,
    });
  });

  it('isolates disabled accounts (enabled=false) with neutral tones', () => {
    const disabled = { ...fixtureAccounts()[7], status: 'ready' };
    expect(walletOf(disabled).valueTone).toBe(NEUTRAL);
    expect(walletOf(disabled).statusLabel).toBe('已停用');
    expect(
      getAccountResourceSummaryTones(disabled, { defaultAlertThresholdUSD: 50 })
        .wallet,
    ).toBe(NEUTRAL);
  });

  it('isolates never-synced accounts: wallet shows -- with neutral tone', () => {
    const unsynced = {
      ...synced,
      id: 9,
      last_success_at: 0,
      snapshot_count: 0,
      wallet_balance_usd: 0,
    };
    expect(walletOf(unsynced).value).toBe('--');
    expect(walletOf(unsynced).statusLabel).toBe('待同步');
    expect(
      getAccountResourceSummaryTones(unsynced, { defaultAlertThresholdUSD: 50 })
        .wallet,
    ).toBe(NEUTRAL);
  });

  it('agrees on alert tones and honours the independent threshold', () => {
    const [mainA, , critical, backup] = fixtureAccounts();
    for (const account of [mainA, critical, backup]) {
      expect(
        getAccountResourceSummaryTones(account, {
          defaultAlertThresholdUSD: 50,
        }).wallet,
      ).toBe(walletOf(account).valueTone);
    }
    expect(walletOf(mainA).risk.level).toBe('warning');
    expect(walletOf(critical).risk.level).toBe('critical');
    expect(walletOf(backup).risk.level).toBe('healthy');
    expect(
      walletOf({ ...mainA, balance_alert_threshold_usd: 0 }).metaItems.map(
        (item) => item.value,
      ),
    ).toContain('已关闭');
  });

  it('hides the unconfigured subscription metric in default both mode across statuses', () => {
    const [normal, , , , , , failed, disabled] = fixtureAccounts();
    const unsynced = {
      ...synced,
      id: 9,
      last_success_at: 0,
      snapshot_count: 0,
      has_subscription_data: false,
    };
    for (const account of [normal, unsynced, failed, disabled]) {
      const { metrics } = buildAccountResourceMetrics(
        {
          ...account,
          resource_display_mode: 'both',
          has_subscription_data: false,
        },
        USD,
        identityT,
        { defaultAlertThresholdUSD: 50 },
      );
      expect(metrics.map((item) => item.key)).toEqual(['wallet']);
    }
  });

  it('shows subscription metric in both mode once subscription data exists', () => {
    const account = {
      ...synced,
      id: 10,
      name: '钱包加订阅',
      wallet_balance_usd: 120,
      resource_display_mode: 'both',
      has_subscription_data: true,
      subscription_remaining_quota_usd: 45,
      subscription_used_quota_usd: 15,
      subscription_earliest_expire_at:
        Math.floor(Date.now() / 1000) + 30 * 86400,
    };
    const { metrics } = buildAccountResourceMetrics(account, USD, identityT, {
      defaultAlertThresholdUSD: 50,
    });
    expect(metrics.map((item) => item.key)).toEqual(['wallet', 'subscription']);
    expect(metrics[1].value).toBe('$45.000');

    const failedWithSub = { ...account, status: 'failed' };
    const failedMetrics = buildAccountResourceMetrics(
      failedWithSub,
      USD,
      identityT,
      { defaultAlertThresholdUSD: 50 },
    ).metrics;
    expect(failedMetrics.map((item) => item.key)).toEqual([
      'wallet',
      'subscription',
    ]);
    expect(failedMetrics[1].statusLabel).toBe('同步失败');
  });

  it('keeps the subscription metric for explicit subscription-only mode even without data', () => {
    const subOnlyEmpty = {
      ...synced,
      id: 11,
      resource_display_mode: 'subscription',
      has_subscription_data: false,
    };
    const { metrics } = buildAccountResourceMetrics(
      subOnlyEmpty,
      USD,
      identityT,
      { defaultAlertThresholdUSD: 50 },
    );
    expect(metrics.map((item) => item.key)).toEqual(['subscription']);
    expect(metrics[0].value).toBe('--');
    expect(metrics[0].statusLabel).toBe('未获取');
  });

  it('keeps exhausted and unlimited subscriptions when the snapshot contains data', () => {
    for (const unlimited of [false, true]) {
      const { metrics } = buildAccountResourceMetrics(
        {
          ...synced,
          has_subscription_data: true,
          subscription_remaining_quota_usd: 0,
          subscription_has_unlimited: unlimited,
        },
        USD,
        identityT,
      );
      expect(metrics.find((item) => item.key === 'subscription')?.value).toBe(
        unlimited ? '不限额' : '$0.000',
      );
    }
  });
});

describe('shouldShowUpstreamAccountSubscription', () => {
  it('follows display mode and subscription availability', () => {
    expect(shouldShowUpstreamAccountSubscription(null)).toBe(false);
    expect(
      shouldShowUpstreamAccountSubscription({
        account_type: 'newapi',
        resource_display_mode: 'both',
        has_subscription_data: false,
      }),
    ).toBe(false);
    expect(
      shouldShowUpstreamAccountSubscription({
        account_type: 'newapi',
        resource_display_mode: 'both',
        has_subscription_data: true,
      }),
    ).toBe(true);
    expect(
      shouldShowUpstreamAccountSubscription({
        account_type: 'newapi',
        resource_display_mode: 'wallet',
        has_subscription_data: true,
      }),
    ).toBe(false);
    expect(
      shouldShowUpstreamAccountSubscription({
        account_type: 'newapi',
        resource_display_mode: 'subscription',
        has_subscription_data: false,
      }),
    ).toBe(true);
    expect(
      shouldShowUpstreamAccountSubscription({
        account_type: 'sub2api',
        resource_display_mode: 'both',
        has_subscription_data: true,
      }),
    ).toBe(false);
  });
});

describe('normalizeUpstreamAccountViewPrefs', () => {
  it('accepts only whitelisted values', () => {
    expect(
      normalizeUpstreamAccountViewPrefs({
        viewMode: 'grouped',
        sortBy: 'name_asc',
      }),
    ).toEqual({
      viewMode: 'grouped',
      sortBy: 'name_asc',
    });
    expect(
      normalizeUpstreamAccountViewPrefs({
        viewMode: 'table',
        sortBy: '__proto__',
      }),
    ).toEqual({ viewMode: 'flat', sortBy: 'balance_asc' });
    expect(normalizeUpstreamAccountViewPrefs(null)).toEqual({
      viewMode: 'flat',
      sortBy: 'balance_asc',
    });
  });
});

describe('website url normalization and channel discovery helpers', () => {
  it('builds safe clickable website urls and strips API suffixes only', () => {
    expect(getUpstreamAccountWebsiteUrl('https://relay.example.com')).toBe(
      'https://relay.example.com',
    );
    expect(getUpstreamAccountWebsiteUrl('https://relay.example.com/v1/')).toBe(
      'https://relay.example.com',
    );
    expect(
      getUpstreamAccountWebsiteUrl('https://sub.example.com/api/v1/'),
    ).toBe('https://sub.example.com');
    expect(
      getUpstreamAccountWebsiteUrl('https://sub.example.com/v1/usage?foo=1#a'),
    ).toBe('https://sub.example.com');
    expect(
      getUpstreamAccountWebsiteUrl('https://relay.example.com/v1beta'),
    ).toBe('https://relay.example.com');
    expect(
      getUpstreamAccountWebsiteUrl('https://relay.example.com:8443/newapi/v1'),
    ).toBe('https://relay.example.com:8443/newapi');
    expect(getUpstreamAccountWebsiteUrl('relay.example.com')).toBe(
      'https://relay.example.com',
    );
    expect(getUpstreamAccountWebsiteUrl('relay.example.com:8443/team/v1')).toBe(
      'https://relay.example.com:8443/team',
    );
    expect(getUpstreamAccountWebsiteUrl('[::1]:8000/v1')).toBe(
      'https://[::1]:8000',
    );
    for (const invalid of [
      'https://user:pass@example.com',
      'https://trusted.example@other.example',
      '//other.example',
      '/relative/path',
      'https:///other.example',
      'https://bad.example:0',
      'javascript:123',
    ]) {
      expect(getUpstreamAccountWebsiteUrl(invalid)).toBe('');
    }
    expect(getUpstreamAccountWebsiteUrl('javascript:alert(1)')).toBe('');
    expect(getUpstreamAccountWebsiteUrl('data:text/html,hi')).toBe('');
    expect(getUpstreamAccountWebsiteUrl('ftp://files.example.com')).toBe('');
    expect(getUpstreamAccountWebsiteUrl('')).toBe('');
  });

  it('pre-fills account draft from unconfigured discovery candidate', () => {
    const draft = createUpstreamAccountDraftFromCandidate({
      host: 'relay.example.com',
      base_url: 'https://relay.example.com',
      suggested_name: 'relay.example.com',
      suggested_account_type: 'newapi',
    });
    expect(draft.id).toBe(0);
    expect(draft.base_url).toBe('https://relay.example.com');
    expect(draft.name).toBe('relay.example.com');
    expect(draft.account_type).toBe('newapi');
    expect(draft.enabled).toBe(true);

    const subDraft = createUpstreamAccountDraftFromCandidate({
      host: 'sub.example.com',
      suggested_account_type: 'sub2api',
    });
    expect(subDraft.account_type).toBe('sub2api');
    expect(subDraft.resource_display_mode).toBe('wallet');
    expect(subDraft.base_url).toBe('https://sub.example.com');
    expect(subDraft.name).toBe('sub.example.com');
  });

  it('filters unconfigured candidates by active state and search terms across channels', () => {
    const candidates = [
      {
        host: 'alpha.example.com',
        base_url: 'https://alpha.example.com',
        suggested_name: 'alpha.example.com',
        has_active_channel: true,
        channel_urls: ['https://alpha.example.com/v1'],
        channels: [
          {
            id: 1,
            name: '主力Claude',
            type_name: 'Anthropic',
            group: 'vip',
            tag: '主线',
            base_url: 'https://alpha.example.com/v1',
          },
        ],
      },
      {
        host: 'retired.example.com',
        base_url: 'https://retired.example.com',
        suggested_name: 'retired.example.com',
        has_active_channel: false,
        channel_urls: ['https://retired.example.com/v1'],
        channels: [
          {
            id: 2,
            name: '旧备用',
            type_name: 'OpenAI',
            group: 'default',
            tag: '',
            base_url: 'https://retired.example.com/v1',
          },
        ],
      },
    ];

    const namedGroup = [{ name: 'relay', group_name: '__unconfigured__' }];
    expect(
      filterUpstreamAccountsByScope(namedGroup, {
        groupFilter: '__unconfigured__',
      }),
    ).toEqual(namedGroup);
    expect(filterUnconfiguredCandidates(candidates).map((c) => c.host)).toEqual(
      ['alpha.example.com'],
    );
    expect(
      filterUnconfiguredCandidates(candidates, {
        includeDisabledOnly: true,
      }).map((c) => c.host),
    ).toEqual(['alpha.example.com', 'retired.example.com']);
    expect(
      filterUnconfiguredCandidates(candidates, { searchQuery: '主线' }).map(
        (c) => c.host,
      ),
    ).toEqual(['alpha.example.com']);
    expect(
      filterUnconfiguredCandidates(candidates, {
        searchQuery: '旧备用',
        includeDisabledOnly: true,
      }).map((c) => c.host),
    ).toEqual(['retired.example.com']);
    expect(
      filterUpstreamAccountsByScope(fixtureAccounts(), {
        groupFilter: UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP,
      }),
    ).toEqual([]);
  });
});

describe('dynamic risk labels are translated in every locale', () => {
  const localeDir = path.join(import.meta.dir, '../../i18n/locales');
  const locales = fs
    .readdirSync(localeDir)
    .filter((file) => file.endsWith('.json'));

  it('covers all 17 site languages', () => {
    expect(locales.length).toBe(17);
  });

  for (const file of locales) {
    it(`${file} contains every dynamic risk key`, () => {
      const dictionary = JSON.parse(
        fs.readFileSync(path.join(localeDir, file), 'utf8'),
      ).translation;
      for (const key of [
        ...UPSTREAM_ACCOUNT_RISK_I18N_KEYS,
        '低于警戒线',
        '全局余额警戒线已保存',
        '重置筛选',
        '继承全局',
        '自定义警戒线',
        '已关闭预警',
        '未分组',
        '打开网站 {{url}}',
        '来自渠道 URL 自动发现',
        '发现 {{count}} 个渠道站点尚未配置监控',
        '查看未配置',
        '启用 {{count}}',
        '自动停用 {{count}}',
        '已停用 {{count}}',
        '仅已停用',
        '配置添加',
        '恢复',
        '直接配置',
        '已忽略 ({{count}})',
        '已忽略的站点',
        '含已停用渠道 ({{count}})',
        '更多渠道',
        '关联渠道 ({{count}})',
        '原始渠道地址',
        '刷新未配置发现',
        '暂无未配置的活跃渠道站点',
        '所有渠道站点均已配置监控',
        '当前没有关联渠道',
        '已忽略该站点，可在已忽略列表中恢复',
        '已恢复到未配置分组',
      ]) {
        expect(typeof dictionary[key]).toBe('string');
        expect(dictionary[key].trim().length).toBeGreaterThan(0);
        // 非中文/日文语言不得残留汉字
        if (!/^(zh|ja)/.test(file)) {
          expect(/[一-鿿]/.test(dictionary[key])).toBe(false);
        }
      }
    });
  }
});
