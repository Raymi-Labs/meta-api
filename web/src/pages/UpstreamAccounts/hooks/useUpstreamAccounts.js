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
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { API, showError, showSuccess } from '../../../helpers';
import i18n from '../../../i18n/i18n';
import {
  createDefaultUpstreamAccountDraft,
  createUpstreamAccountDraftFromCandidate,
  normalizeBalanceAlertThresholdUSD,
  getUpstreamAccountDraftValidation,
  getUpstreamAccountSuggestedName,
  normalizeUpstreamAccountBaseUrl,
  normalizeUpstreamAccountType,
  prepareUpstreamAccountDraftForSave,
  shouldShowUpstreamAccountSubscription,
  DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
} from '../utils';

const UPSTREAM_ACCOUNTS_API = '/api/upstream_accounts';

export const useUpstreamAccounts = (walletActive) => {
  const [accounts, setAccounts] = useState([]);
  const [accountsLoading, setAccountsLoading] = useState(true);
  const [accountDraft, setAccountDraft] = useState(
    createDefaultUpstreamAccountDraft(),
  );
  const [editingAccountId, setEditingAccountId] = useState(0);
  const [savingAccount, setSavingAccount] = useState(false);
  const [syncingAccountId, setSyncingAccountId] = useState(0);
  const [syncingAllAccounts, setSyncingAllAccounts] = useState(false);
  const [deletingAccountId, setDeletingAccountId] = useState(0);
  const [accountTrendLoading, setAccountTrendLoading] = useState(false);
  const [accountTrend, setAccountTrend] = useState(null);
  const [sideSheetVisible, setSideSheetVisible] = useState(false);
  const [detailSideSheetVisible, setDetailSideSheetVisible] = useState(false);
  const [accountDraftTouched, setAccountDraftTouched] = useState({});
  const [accountDraftSubmitted, setAccountDraftSubmitted] = useState(false);
  const [accountNameManuallyEdited, setAccountNameManuallyEdited] =
    useState(false);
  const [defaultAlertThresholdUSD, setDefaultAlertThresholdUSD] = useState(
    DEFAULT_BALANCE_ALERT_THRESHOLD_USD,
  );
  const [savingAlertThreshold, setSavingAlertThreshold] = useState(false);
  const [unconfiguredItems, setUnconfiguredItems] = useState([]);
  const [ignoredDiscoveryItems, setIgnoredDiscoveryItems] = useState([]);
  const [configuredSites, setConfiguredSites] = useState({});
  const [siteAliases, setSiteAliases] = useState({});
  const [savingSiteAlias, setSavingSiteAlias] = useState(false);
  const [unconfiguredChannelScope, setUnconfiguredChannelScope] =
    useState('none');
  const [unconfiguredLoading, setUnconfiguredLoading] = useState(false);
  const [unconfiguredError, setUnconfiguredError] = useState(false);
  const [ignoringHost, setIgnoringHost] = useState('');
  const [restoringHost, setRestoringHost] = useState('');
  // 全局警戒线设置的写入版本号：保存发起后，任何更早发起的读取 / 保存响应都不得覆盖新值
  const alertSettingsVersionRef = useRef(0);
  const discoveryRequestVersionRef = useRef(0);
  const accountsRequestVersionRef = useRef(0);
  const saveInFlight = useRef(false);

  const editingAccount = useMemo(
    () =>
      accounts.find((item) => item.id === Number(editingAccountId || 0)) ||
      null,
    [accounts, editingAccountId],
  );

  const loadAccounts = useCallback(async () => {
    const version = ++accountsRequestVersionRef.current;
    setAccountsLoading(true);
    try {
      const res = await API.get(UPSTREAM_ACCOUNTS_API, {
        disableDuplicate: true,
      });
      if (accountsRequestVersionRef.current !== version) return [];
      if (!res.data.success) {
        showError(res.data.message);
        return [];
      }
      const nextAccounts = Array.isArray(res.data.data) ? res.data.data : [];
      setAccounts(nextAccounts);
      return nextAccounts;
    } catch (error) {
      if (accountsRequestVersionRef.current === version) showError(error);
      return [];
    } finally {
      if (accountsRequestVersionRef.current === version)
        setAccountsLoading(false);
    }
  }, []);

  const loadDefaultAlertThreshold = useCallback(async () => {
    const requestVersion = alertSettingsVersionRef.current;
    try {
      const res = await API.get(`${UPSTREAM_ACCOUNTS_API}/settings`);
      if (alertSettingsVersionRef.current !== requestVersion) return;
      if (!res.data.success) {
        showError(res.data.message);
        return;
      }
      const nextUSD = normalizeBalanceAlertThresholdUSD(
        res.data.data?.default_balance_alert_threshold_usd,
      );
      if (nextUSD !== null) setDefaultAlertThresholdUSD(nextUSD);
    } catch (error) {
      if (alertSettingsVersionRef.current !== requestVersion) return;
      showError(error);
    }
  }, []);

  const loadUnconfigured = useCallback(async () => {
    const requestVersion = ++discoveryRequestVersionRef.current;
    setUnconfiguredLoading(true);
    try {
      // A refresh after a write must never reuse the pre-write GET.
      const res = await API.get(`${UPSTREAM_ACCOUNTS_API}/unconfigured`, {
        disableDuplicate: true,
        skipErrorHandler: true,
        skipGlobalLoading: true,
      });
      if (discoveryRequestVersionRef.current !== requestVersion) return;
      const data = res.data?.data;
      if (
        !res.data?.success ||
        !['none', 'own', 'all'].includes(data?.channel_scope) ||
        !Array.isArray(data.items) ||
        !Array.isArray(data.ignored)
      ) {
        throw new Error('Invalid upstream discovery response');
      }
      setUnconfiguredError(false);
      setUnconfiguredChannelScope(data.channel_scope);
      setConfiguredSites(
        data.channel_scope === 'all' ? data.configured_sites || {} : {},
      );
      setSiteAliases(
        data.channel_scope === 'all' ? data.site_aliases || {} : {},
      );
      setUnconfiguredItems(data.channel_scope === 'none' ? [] : data.items);
      setIgnoredDiscoveryItems(
        data.channel_scope === 'none' ? [] : data.ignored,
      );
    } catch {
      if (discoveryRequestVersionRef.current !== requestVersion) return;
      setUnconfiguredError(true);
      setUnconfiguredChannelScope('none');
      setConfiguredSites({});
      setSiteAliases({});
      setUnconfiguredItems([]);
      setIgnoredDiscoveryItems([]);
    } finally {
      if (discoveryRequestVersionRef.current === requestVersion) {
        setUnconfiguredLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    loadAccounts();
    loadDefaultAlertThreshold();
  }, [loadAccounts, loadDefaultAlertThreshold]);

  // CRS / CPA sites can change while this tab stays mounted.
  useEffect(() => {
    if (walletActive) loadUnconfigured();
  }, [walletActive, loadUnconfigured]);

  useEffect(() => {
    if (!accounts.length) {
      if (editingAccountId) setEditingAccountId(0);
      setAccountTrend(null);
      return;
    }
    const current = accounts.find(
      (item) => item.id === Number(editingAccountId || 0),
    );
    if (current) return;
    const nextAccount =
      accounts.find((item) => item.enabled !== false) || accounts[0];
    setEditingAccountId(nextAccount?.id || 0);
  }, [accounts, editingAccountId]);

  useEffect(() => {
    setAccountTrend(null);
    if (
      !detailSideSheetVisible ||
      !shouldShowUpstreamAccountSubscription(editingAccount)
    ) {
      setAccountTrendLoading(false);
      return;
    }

    // 关闭抽屉、切换账户或刷新快照后，旧请求不能覆盖当前明细或加载状态。
    let active = true;
    const loadAccountTrend = async () => {
      setAccountTrendLoading(true);
      try {
        const end = Math.floor(Date.now() / 1000);
        const res = await API.get(
          `${UPSTREAM_ACCOUNTS_API}/${editingAccount.id}/trend`,
          {
            params: {
              start_timestamp: end - 7 * 24 * 60 * 60,
              end_timestamp: end,
              granularity: 'day',
            },
            disableDuplicate: true,
            skipErrorHandler: true,
            skipGlobalLoading: true,
          },
        );
        if (!active) return;
        if (!res.data.success) return showError(res.data.message);
        setAccountTrend(res.data.data || null);
      } catch (error) {
        if (active) showError(error);
      } finally {
        if (active) setAccountTrendLoading(false);
      }
    };
    loadAccountTrend();
    return () => {
      active = false;
    };
  }, [detailSideSheetVisible, editingAccount]);

  const resetAccountDraftUiState = useCallback(() => {
    setAccountDraftTouched({});
    setAccountDraftSubmitted(false);
    setAccountNameManuallyEdited(false);
  }, []);

  const touchAccountDraftField = useCallback((field) => {
    if (!field) return;
    setAccountDraftTouched((prev) =>
      prev[field] ? prev : { ...prev, [field]: true },
    );
  }, []);

  const updateAccountDraftField = useCallback(
    (field, value) => {
      if (!field) return;
      touchAccountDraftField(field);
      if (field === 'name') setAccountNameManuallyEdited(true);
      setAccountDraft((prev) => {
        const normalizedValue =
          field === 'account_type'
            ? normalizeUpstreamAccountType(value)
            : value;
        const next = {
          ...prev,
          [field]: field === 'user_id' ? Number(value || 0) : normalizedValue,
        };
        if (field === 'account_type') {
          if (normalizedValue === 'sub2api') {
            next.user_id = 0;
            next.resource_display_mode = 'wallet';
          } else if (prev.account_type === 'sub2api') {
            next.resource_display_mode = 'both';
          }
        }
        if (field === 'base_url' && !accountNameManuallyEdited && !prev.id) {
          const suggestedName = getUpstreamAccountSuggestedName(value);
          if (suggestedName) next.name = suggestedName;
        }
        return next;
      });
    },
    [accountNameManuallyEdited, touchAccountDraftField],
  );

  const normalizeAccountDraftBaseUrl = useCallback(() => {
    touchAccountDraftField('base_url');
    setAccountDraft((prev) => {
      const normalizedBaseUrl = normalizeUpstreamAccountBaseUrl(prev.base_url);
      const next = { ...prev, base_url: normalizedBaseUrl };
      if (!accountNameManuallyEdited && !prev.id) {
        const suggestedName =
          getUpstreamAccountSuggestedName(normalizedBaseUrl);
        if (suggestedName) next.name = suggestedName;
      }
      return next;
    });
  }, [accountNameManuallyEdited, touchAccountDraftField]);

  const accountDraftValidation = useMemo(
    () =>
      getUpstreamAccountDraftValidation(accountDraft, {
        allowSuggestedName: !accountNameManuallyEdited,
      }),
    [accountDraft, accountNameManuallyEdited],
  );

  const accountDraftErrors = useMemo(() => {
    const visibleErrors = {};
    Object.entries(accountDraftValidation.errors).forEach(
      ([field, message]) => {
        if (accountDraftSubmitted || accountDraftTouched[field]) {
          visibleErrors[field] = message;
        }
      },
    );
    return visibleErrors;
  }, [
    accountDraftSubmitted,
    accountDraftTouched,
    accountDraftValidation.errors,
  ]);

  const resetAccountDraft = useCallback(() => {
    setAccountDraft(createDefaultUpstreamAccountDraft());
    resetAccountDraftUiState();
  }, [resetAccountDraftUiState]);

  const openCreateSideSheet = useCallback(() => {
    setAccountDraft(createDefaultUpstreamAccountDraft());
    resetAccountDraftUiState();
    setSideSheetVisible(true);
  }, [resetAccountDraftUiState]);

  const openCreateSideSheetFromCandidate = useCallback(
    (candidate) => {
      setAccountDraft(createUpstreamAccountDraftFromCandidate(candidate));
      resetAccountDraftUiState();
      setSideSheetVisible(true);
    },
    [resetAccountDraftUiState],
  );

  const openEditSideSheet = useCallback(
    (accountId) => {
      const account = accounts.find((item) => item.id === accountId);
      if (!account) return;
      setAccountDraft({
        id: account.id,
        name: account.name || '',
        remark: account.remark || '',
        account_type: account.account_type || 'newapi',
        base_url: account.base_url || '',
        user_id: account.user_id || 0,
        email: account.email || '',
        access_token: '',
        access_token_masked: account.access_token_masked || '',
        password: '',
        password_masked: account.password_masked || '',
        resource_display_mode: account.resource_display_mode || 'both',
        enabled: account.enabled !== false,
        group_name: account.group_name || '',
        balance_alert_threshold_usd:
          account.balance_alert_threshold_usd ?? null,
      });
      setAccountDraftTouched({});
      setAccountDraftSubmitted(false);
      setAccountNameManuallyEdited(true);
      setSideSheetVisible(true);
    },
    [accounts],
  );

  const closeSideSheet = useCallback(() => {
    if (!saveInFlight.current) setSideSheetVisible(false);
  }, []);

  const openDetailSideSheet = useCallback((accountId) => {
    if (!accountId) return;
    setEditingAccountId(Number(accountId));
    setDetailSideSheetVisible(true);
  }, []);

  const closeDetailSideSheet = useCallback(
    () => setDetailSideSheetVisible(false),
    [],
  );

  const syncAccountInternal = useCallback(
    async (accountId, options = {}) => {
      const { suppressReadyToast = false, suppressNeedsBaselineToast = false } =
        options;
      if (!accountId) return false;
      setSyncingAccountId(accountId);
      try {
        const res = await API.post(
          `${UPSTREAM_ACCOUNTS_API}/${accountId}/sync`,
        );
        if (!res.data.success) {
          showError(res.data.message);
          return false;
        }
        const syncedStatus = res.data.data?.status;
        if (syncedStatus === 'failed') {
          showError(
            '同步失败' +
              (res.data.data?.error_message
                ? `：${res.data.data.error_message}`
                : ''),
          );
        } else if (
          syncedStatus === 'needs_baseline' &&
          !suppressNeedsBaselineToast
        ) {
          showSuccess('首次同步完成，下次开始统计近 7 天已用');
        } else if (!suppressReadyToast) {
          showSuccess('账户数据已刷新');
        }
        return syncedStatus !== 'failed';
      } catch (error) {
        showError(error);
        return false;
      } finally {
        // The record already exists even if the first sync was rejected or timed out.
        await loadAccounts();
        setSyncingAccountId((current) => (current === accountId ? 0 : current));
      }
    },
    [loadAccounts],
  );

  const saveAccount = useCallback(async () => {
    if (saveInFlight.current) return;
    setAccountDraftSubmitted(true);
    const validation = getUpstreamAccountDraftValidation(accountDraft, {
      allowSuggestedName: !accountNameManuallyEdited,
    });
    if (!validation.isValid) {
      showError(validation.firstError);
      return;
    }
    saveInFlight.current = true;
    setSavingAccount(true);
    try {
      const preparedDraft = prepareUpstreamAccountDraftForSave(accountDraft, {
        allowSuggestedName: !accountNameManuallyEdited,
      });
      const isEditing = !!preparedDraft.id;
      const method = isEditing ? 'put' : 'post';
      const url = isEditing
        ? `${UPSTREAM_ACCOUNTS_API}/${preparedDraft.id}`
        : UPSTREAM_ACCOUNTS_API;
      const res = await API[method](url, preparedDraft);
      if (!res.data.success) return showError(res.data.message);
      const saved = res.data.data;
      const id = saved?.id || preparedDraft.id;
      // Publish only the response (masked credentials). Release the form before
      // remote sync so a later response cannot close a new draft.
      if (saved?.id) {
        ++accountsRequestVersionRef.current;
        setAccountsLoading(false);
        setAccounts((prev) => [
          ...prev.filter((item) => item.id !== id),
          saved,
        ]);
        setEditingAccountId(id);
      }
      setSideSheetVisible(false);
      resetAccountDraft();
      showSuccess(
        isEditing ? '上游账户已更新' : '上游账户已创建，正在自动同步',
      );
      loadUnconfigured();
      if (!isEditing && id > 0) {
        syncAccountInternal(id);
      } else {
        loadAccounts();
      }
    } catch (error) {
      showError(error);
    } finally {
      saveInFlight.current = false;
      setSavingAccount(false);
    }
  }, [
    accountDraft,
    accountNameManuallyEdited,
    loadAccounts,
    loadUnconfigured,
    resetAccountDraft,
    syncAccountInternal,
  ]);

  const syncAccount = useCallback(
    async (accountId, options = {}) => {
      await syncAccountInternal(accountId, options);
    },
    [syncAccountInternal],
  );

  const syncAllAccounts = useCallback(async () => {
    setSyncingAllAccounts(true);
    try {
      const res = await API.post(`${UPSTREAM_ACCOUNTS_API}/sync_all`);
      if (!res.data.success) return showError(res.data.message);
      showSuccess('全部账户已刷新');
      await Promise.all([loadAccounts(), loadUnconfigured()]);
    } catch (error) {
      showError(error);
    } finally {
      setSyncingAllAccounts(false);
    }
  }, [loadAccounts, loadUnconfigured]);

  const deleteAccount = useCallback(
    async (accountId) => {
      if (!accountId) return;
      setDeletingAccountId(accountId);
      try {
        const res = await API.delete(`${UPSTREAM_ACCOUNTS_API}/${accountId}`);
        if (!res.data.success) return showError(res.data.message);
        showSuccess('上游账户已删除');
        await Promise.all([loadAccounts(), loadUnconfigured()]);
        if (Number(editingAccountId || 0) === Number(accountId)) {
          setDetailSideSheetVisible(false);
          setAccountTrend(null);
        }
        setSideSheetVisible(false);
        resetAccountDraft();
      } catch (error) {
        showError(error);
      } finally {
        setDeletingAccountId(0);
      }
    },
    [editingAccountId, loadAccounts, loadUnconfigured, resetAccountDraft],
  );

  const changeSiteAlias = useCallback(
    async (host, targetHost, remove = false) => {
      setSavingSiteAlias(true);
      try {
        const res = await API.post(
          `${UPSTREAM_ACCOUNTS_API}/site_aliases${remove ? '/remove' : ''}`,
          { host: host.trim(), target_host: targetHost },
        );
        if (!res.data.success) {
          showError(res.data.message);
          return false;
        }
        showSuccess(remove ? i18n.t('已解除关联') : i18n.t('已关联站点'));
        await loadUnconfigured();
        return true;
      } catch (error) {
        showError(error);
        return false;
      } finally {
        setSavingSiteAlias(false);
      }
    },
    [loadUnconfigured],
  );

  const ignoreDiscoveryHost = useCallback(
    async (host) => {
      if (!host) return false;
      setIgnoringHost(host);
      try {
        const res = await API.post(
          `${UPSTREAM_ACCOUNTS_API}/unconfigured/ignore`,
          { host },
        );
        if (!res.data.success) {
          showError(res.data.message);
          return false;
        }
        showSuccess(i18n.t('已忽略该站点，可在已忽略列表中恢复'));
        await loadUnconfigured();
        return true;
      } catch (error) {
        showError(error);
        return false;
      } finally {
        setIgnoringHost('');
      }
    },
    [loadUnconfigured],
  );

  const restoreDiscoveryHost = useCallback(
    async (host) => {
      if (!host) return false;
      setRestoringHost(host);
      try {
        const res = await API.post(
          `${UPSTREAM_ACCOUNTS_API}/unconfigured/restore`,
          { host },
        );
        if (!res.data.success) {
          showError(res.data.message);
          return false;
        }
        showSuccess(i18n.t('已恢复到未配置分组'));
        await loadUnconfigured();
        return true;
      } catch (error) {
        showError(error);
        return false;
      } finally {
        setRestoringHost('');
      }
    },
    [loadUnconfigured],
  );

  const saveDefaultAlertThreshold = useCallback(async (nextUSD) => {
    const normalizedUSD = normalizeBalanceAlertThresholdUSD(nextUSD);
    if (normalizedUSD === null) {
      showError(i18n.t('请输入不小于 0 的有效金额'));
      return false;
    }
    const requestVersion = ++alertSettingsVersionRef.current;
    setSavingAlertThreshold(true);
    try {
      const res = await API.put(`${UPSTREAM_ACCOUNTS_API}/settings`, {
        default_balance_alert_threshold_usd: normalizedUSD,
      });
      if (!res.data.success) {
        showError(res.data.message);
        return false;
      }
      if (alertSettingsVersionRef.current === requestVersion) {
        const savedUSD = normalizeBalanceAlertThresholdUSD(
          res.data.data?.default_balance_alert_threshold_usd,
        );
        setDefaultAlertThresholdUSD(
          savedUSD === null ? normalizedUSD : savedUSD,
        );
      }
      showSuccess(i18n.t('全局余额警戒线已保存'));
      return true;
    } catch (error) {
      showError(error);
      return false;
    } finally {
      if (alertSettingsVersionRef.current === requestVersion) {
        setSavingAlertThreshold(false);
      }
    }
  }, []);

  return {
    accounts,
    accountsLoading,
    accountDraft,
    setAccountDraft,
    updateAccountDraftField,
    normalizeAccountDraftBaseUrl,
    touchAccountDraftField,
    accountDraftErrors,
    accountDraftCanSave: accountDraftValidation.isValid,
    accountDraftValidation,
    editingAccountId,
    setEditingAccountId,
    editingAccount,
    accountTrend,
    accountTrendLoading,
    savingAccount,
    syncingAccountId,
    syncingAllAccounts,
    deletingAccountId,
    sideSheetVisible,
    detailSideSheetVisible,
    saveAccount,
    syncAccount,
    syncAllAccounts,
    deleteAccount,
    resetAccountDraft,
    loadAccounts,
    loadUnconfigured,
    openCreateSideSheet,
    openCreateSideSheetFromCandidate,
    openEditSideSheet,
    closeSideSheet,
    openDetailSideSheet,
    closeDetailSideSheet,
    defaultAlertThresholdUSD,
    savingAlertThreshold,
    saveDefaultAlertThreshold,
    unconfiguredItems,
    ignoredDiscoveryItems,
    configuredSites,
    siteAliases,
    savingSiteAlias,
    changeSiteAlias,
    unconfiguredChannelScope,
    unconfiguredLoading,
    unconfiguredError,
    ignoringHost,
    restoringHost,
    ignoreDiscoveryHost,
    restoreDiscoveryHost,
  };
};
