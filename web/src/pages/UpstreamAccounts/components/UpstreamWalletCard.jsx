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
import React, { useEffect, useMemo, useState } from 'react';
import {
  Button,
  Card,
  Empty,
  Input,
  InputNumber,
  Modal,
  Popover,
  Radio,
  RadioGroup,
  Select,
  Space,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import {
  AlertCircle,
  AlertTriangle,
  Compass,
  Link2,
  Pencil,
  RefreshCw,
  Search,
  Trash2,
} from 'lucide-react';
import { timestamp2string } from '../../../helpers';
import {
  buildAccountResourceMetrics,
  buildUpstreamAccountGroupSections,
  collectUpstreamAccountGroups,
  displayThresholdToUSD,
  filterAndSortUpstreamAccounts,
  filterUnconfiguredCandidates,
  filterUpstreamAccountsByScope,
  formatMoney,
  getDisplayCurrency,
  getUpstreamAccountDisplay,
  getUpstreamAccountSuggestedName,
  getWalletStatusMeta,
  isAccountBelowBalanceAlert,
  normalizeUpstreamAccountViewPrefs,
  UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP,
  usdToDisplayThreshold,
} from '../utils';
import SiteAliasModal from './SiteAliasModal';
import UpstreamWebsiteLink from './UpstreamWebsiteLink';
import {
  IgnoredDiscoveryModal,
  UnconfiguredCandidateCard,
} from './UnconfiguredSites';
import AccountDetailSideSheet from './AccountDetailSideSheet';
import AccountEditSideSheet from './AccountEditSideSheet';

const { Text, Title } = Typography;

const VIEW_PREFS_STORAGE_KEY = 'upstreamAccountsViewPrefs';

const readViewPrefs = () => {
  try {
    const raw = localStorage.getItem(VIEW_PREFS_STORAGE_KEY);
    return normalizeUpstreamAccountViewPrefs(raw ? JSON.parse(raw) : null);
  } catch (error) {
    return normalizeUpstreamAccountViewPrefs(null);
  }
};

const writeViewPrefs = (prefs) => {
  try {
    localStorage.setItem(VIEW_PREFS_STORAGE_KEY, JSON.stringify(prefs));
  } catch (error) {
    // 隐私模式或存储被禁用时仅放弃记忆偏好，不影响页面使用
  }
};

const ResourceMetric = ({ metric }) => (
  <div className='rounded-xl border border-semi-color-border bg-semi-color-fill-0 p-3'>
    <div className='flex items-start justify-between gap-3'>
      <div className='min-w-0 flex-1'>
        <Text type='tertiary' size='small'>
          {metric.title}
        </Text>
        <div className='mt-2 flex flex-wrap items-baseline gap-2'>
          <span
            className={`break-all text-2xl font-bold tabular-nums ${metric.valueTone}`}
          >
            {metric.value}
          </span>
          <span
            className={`rounded-full px-2 py-0.5 text-xs font-medium ${metric.badgeTone}`}
          >
            {metric.statusLabel}
          </span>
        </div>
      </div>
    </div>
    {metric.metaItems?.length ? (
      <div className='mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-semi-color-text-2'>
        {metric.metaItems.map((item) => (
          <span key={`${metric.key}-${item.label}`}>
            {item.label}{' '}
            <span className='font-medium text-semi-color-text-0'>
              {item.value}
            </span>
          </span>
        ))}
      </div>
    ) : null}
  </div>
);

const AccountCard = ({
  item,
  statusMeta,
  resourceMeta,
  syncingAccountId,
  syncAccount,
  openEditSideSheet,
  openDetailSideSheet,
  deleteAccount,
  deletingAccountId,
  canManage = false,
  t,
}) => {
  const domainLabel = getUpstreamAccountSuggestedName(item.base_url);
  const syncTime = item.last_synced_at
    ? timestamp2string(item.last_synced_at)
    : '-';

  const stopCardEvent = (event) => {
    event?.stopPropagation?.();
  };

  const confirmDelete = (event) => {
    stopCardEvent(event);
    Modal.confirm({
      title: t('确认删除'),
      content: t('确定要删除账户「{{name}}」吗？删除后无法恢复。', {
        name: item.name || t('未命名'),
      }),
      okText: t('确认删除'),
      cancelText: t('取消'),
      okButtonProps: { type: 'danger' },
      onOk: () => deleteAccount(item.id),
    });
  };

  return (
    <div
      className='min-w-0 rounded-xl border border-l-4 bg-semi-color-bg-1 transition-colors'
      style={{ borderLeftColor: resourceMeta.accentBorderColor }}
      data-upstream-account-card={item.id}
      data-upstream-account-name={item.name}
    >
      <div className='flex flex-wrap items-start justify-between gap-x-3 gap-y-2 px-4 pt-3 pb-2'>
        <div className='min-w-[12rem] flex-1'>
          <div className='flex min-w-0 flex-wrap items-center gap-2'>
            <UpstreamWebsiteLink url={item.base_url} t={t}>
              <Title
                heading={6}
                ellipsis
                style={{ margin: 0, maxWidth: '100%', color: 'inherit' }}
              >
                {item.name}
              </Title>
            </UpstreamWebsiteLink>
            {item.group_name ? (
              <Tag
                color='blue'
                size='small'
                data-upstream-account-group={item.group_name}
              >
                {item.group_name}
              </Tag>
            ) : null}
            <Tag color={statusMeta.color} size='small'>
              {statusMeta.label}
            </Tag>
            <Tag
              color={item.account_type === 'sub2api' ? 'purple' : 'blue'}
              size='small'
            >
              {item.account_type === 'sub2api' ? 'sub2api' : 'new-api'}
            </Tag>
          </div>
          {domainLabel ? (
            <Text
              type='tertiary'
              size='small'
              className='mt-1 block truncate font-mono'
            >
              {domainLabel}
            </Text>
          ) : null}
        </div>
        <div className='shrink-0' onClick={stopCardEvent}>
          <Space spacing={4}>
            <Button
              type='tertiary'
              onClick={() => openDetailSideSheet(item.id)}
              size='small'
            >
              {t('详情')}
            </Button>
            {canManage ? (
              <>
                <Button
                  type='tertiary'
                  icon={<RefreshCw size={14} />}
                  loading={syncingAccountId === item.id}
                  onClick={() => syncAccount(item.id)}
                  size='small'
                  aria-label={t('同步账户')}
                />
                <Button
                  type='tertiary'
                  icon={<Pencil size={14} />}
                  onClick={() => openEditSideSheet(item.id)}
                  size='small'
                  aria-label={t('编辑账户')}
                />
                <Button
                  type='danger'
                  theme='borderless'
                  icon={<Trash2 size={14} />}
                  loading={deletingAccountId === item.id}
                  onClick={confirmDelete}
                  size='small'
                  aria-label={t('删除账户')}
                />
              </>
            ) : null}
          </Space>
        </div>
      </div>

      <div className='px-4 pb-3'>
        <div className='space-y-3'>
          {resourceMeta.metrics.map((metric) => (
            <ResourceMetric key={metric.key} metric={metric} />
          ))}
        </div>

        {/* 统一状态行：错误 > 警告 > statusBar > 正常同步时间 */}
        {item.error_message ? (
          <div className='mt-3 flex items-start gap-1.5 rounded-lg bg-semi-color-danger-light-default px-3 py-2 text-xs text-semi-color-danger'>
            <AlertCircle size={12} className='mt-0.5 shrink-0' />
            <div className='min-w-0 break-words'>
              <span>{item.error_message}</span>
              <div className='mt-1 opacity-70'>
                {t('同步')} <span className='font-medium'>{syncTime}</span>
              </div>
            </div>
          </div>
        ) : item.status === 'needs_baseline' || item.status === 'failed' ? (
          <div className='mt-3 flex items-start gap-1.5 rounded-lg bg-semi-color-warning-light-default px-3 py-2 text-xs text-semi-color-warning'>
            <AlertCircle size={12} className='mt-0.5 shrink-0' />
            <div>
              <span>
                {item.status === 'needs_baseline'
                  ? t('需要至少 2 次成功同步才能计算用量')
                  : t('远端同步失败，请检查配置或网络')}
              </span>
              {item.snapshot_count != null && (
                <span className='ml-1 opacity-70'>
                  {t('(快照 {{count}} 个)', { count: item.snapshot_count })}
                </span>
              )}
              <div className='mt-1 opacity-70'>
                {t('同步')} <span className='font-medium'>{syncTime}</span>
              </div>
            </div>
          </div>
        ) : resourceMeta.statusBar ? (
          <div
            className={`mt-3 flex flex-wrap items-center justify-between gap-2 rounded-lg px-3 py-2 text-xs font-medium ${resourceMeta.statusBar.tone}`}
          >
            <div className='flex min-w-0 items-center gap-2'>
              <AlertTriangle size={13} className='shrink-0' />
              <span>{resourceMeta.statusBar.text}</span>
            </div>
            <Text type='tertiary' size='small'>
              {syncTime}
            </Text>
          </div>
        ) : (
          <div className='mt-3 text-xs text-semi-color-text-2'>
            {t('同步')}{' '}
            <span className='font-medium text-semi-color-text-0'>
              {syncTime}
            </span>
          </div>
        )}
      </div>
    </div>
  );
};

const isValidThresholdInput = (value) =>
  value !== '' &&
  value !== null &&
  value !== undefined &&
  Number.isFinite(Number(value)) &&
  Number(value) >= 0;

const AlertThresholdPopover = ({ value, onSave, saving, status, t }) => {
  const { symbol, rate } = getDisplayCurrency(status);
  const [visible, setVisible] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [showError, setShowError] = useState(false);
  const [inputValue, setInputValue] = useState(() =>
    usdToDisplayThreshold(value, status),
  );

  // 外部值（如初始设置异步加载完成）或显示币种变化时，未在编辑中则同步输入框
  useEffect(() => {
    if (!dirty) setInputValue(usdToDisplayThreshold(value, status));
    // status 以 symbol/rate 代表其影响，避免对象引用变化导致的重复同步
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value, symbol, rate, dirty]);

  const open = () => {
    setInputValue(usdToDisplayThreshold(value, status));
    setDirty(false);
    setShowError(false);
    setVisible(true);
  };

  const close = () => {
    setVisible(false);
    setDirty(false);
    setShowError(false);
  };

  const handleSave = async () => {
    if (!isValidThresholdInput(inputValue)) {
      setShowError(true);
      return;
    }
    const usdValue = displayThresholdToUSD(Number(inputValue), status);
    const saved = await onSave(usdValue);
    if (saved) close();
  };

  const content = (
    <div
      className='w-64 max-w-[calc(100vw-48px)] space-y-3 p-3'
      data-testid='global-alert-threshold-popover'
    >
      <div>
        <Text type='tertiary' size='small' className='mb-1 block'>
          {t('全局余额警戒线')}
        </Text>
        <InputNumber
          value={inputValue}
          onChange={(next) => {
            setInputValue(next);
            setDirty(true);
            setShowError(false);
          }}
          onEnterPress={handleSave}
          prefix={symbol}
          min={0}
          style={{ width: '100%' }}
          aria-label={t('全局余额警戒线')}
        />
        {showError ? (
          <Text type='danger' size='small' className='mt-1 block'>
            {t('请输入不小于 0 的有效金额')}
          </Text>
        ) : (
          <Text type='tertiary' size='small' className='mt-1 block'>
            {t('设为 0 表示关闭全局默认预警')}
          </Text>
        )}
      </div>
      <div className='flex gap-2'>
        <Button size='small' onClick={close} style={{ flex: 1 }}>
          {t('取消')}
        </Button>
        <Button
          theme='solid'
          type='primary'
          size='small'
          loading={saving}
          onClick={handleSave}
          style={{ flex: 1 }}
        >
          {t('保存')}
        </Button>
      </div>
    </div>
  );

  return (
    <Popover
      content={content}
      position='bottomRight'
      trigger='custom'
      visible={visible}
      onClickOutSide={close}
      onEscKeyDown={close}
      closeOnEsc
      showArrow={false}
    >
      <Button
        type='tertiary'
        size='small'
        onClick={() => (visible ? close() : open())}
        data-testid='global-alert-threshold-trigger'
      >
        {t('警戒线')} {formatMoney(value, status)}
      </Button>
    </Popover>
  );
};

const UpstreamWalletCard = ({
  accounts,
  accountDraft,
  updateAccountDraftField,
  normalizeAccountDraftBaseUrl,
  touchAccountDraftField,
  accountDraftErrors,
  accountDraftCanSave,
  accountDraftValidation,
  editingAccount,
  accountTrend,
  accountTrendLoading,
  saveAccount,
  syncAccount,
  deleteAccount,
  savingAccount,
  syncingAccountId,
  deletingAccountId,
  detailSideSheetVisible,
  formatMoney: formatMoneyProp = formatMoney,
  status,
  openDetailSideSheet,
  closeDetailSideSheet,
  openEditSideSheet,
  sideSheetVisible,
  closeSideSheet,
  defaultAlertThresholdUSD,
  savingAlertThreshold,
  saveDefaultAlertThreshold,
  unconfiguredItems = [],
  ignoredDiscoveryItems = [],
  configuredSites = {},
  siteAliases = {},
  savingSiteAlias = false,
  changeSiteAlias,
  unconfiguredChannelScope = 'none',
  unconfiguredLoading = false,
  unconfiguredError = false,
  ignoringHost = '',
  restoringHost = '',
  loadUnconfigured,
  openCreateSideSheetFromCandidate,
  ignoreDiscoveryHost,
  restoreDiscoveryHost,
  canManage = false,
  t,
}) => {
  const formatMoneyFn =
    typeof formatMoneyProp === 'function' ? formatMoneyProp : formatMoney;
  const [initialPrefs] = useState(readViewPrefs);
  const [searchQuery, setSearchQuery] = useState('');
  const [groupFilter, setGroupFilter] = useState('__all__');
  const [sortBy, setSortBy] = useState(initialPrefs.sortBy);
  const [viewMode, setViewMode] = useState(initialPrefs.viewMode);
  const [onlyAlerts, setOnlyAlerts] = useState(false);
  const [includeDisabledUnconfigured, setIncludeDisabledUnconfigured] =
    useState(false);
  const [ignoredModalVisible, setIgnoredModalVisible] = useState(false);
  const [aliasCandidate, setAliasCandidate] = useState(null);
  const canIgnore = canManage && unconfiguredChannelScope === 'all';
  const canAddAlias = canIgnore && Object.keys(configuredSites).length > 0;
  const showAliases =
    unconfiguredChannelScope === 'all' &&
    (canAddAlias || Object.keys(siteAliases).length > 0);
  const discoveryBusy =
    unconfiguredLoading || !!ignoringHost || !!restoringHost || savingSiteAlias;

  useEffect(() => {
    if (!showAliases) setAliasCandidate(null);
  }, [showAliases]);

  useEffect(() => {
    if (!ignoredDiscoveryItems.length) setIgnoredModalVisible(false);
  }, [ignoredDiscoveryItems.length]);

  useEffect(() => {
    writeViewPrefs({ viewMode, sortBy });
  }, [viewMode, sortBy]);

  const availableGroups = useMemo(
    () => collectUpstreamAccountGroups(accounts),
    [accounts],
  );

  // 当前筛选的分组被改名或清空后自动回到“全部分组”，避免停留在不存在的选项上
  useEffect(() => {
    if (
      groupFilter !== '__all__' &&
      groupFilter !== '__ungrouped__' &&
      (groupFilter === UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP
        ? unconfiguredChannelScope === 'none'
        : !availableGroups.includes(groupFilter))
    ) {
      setGroupFilter('__all__');
    }
  }, [availableGroups, groupFilter, unconfiguredChannelScope]);

  const isUnconfiguredFilter =
    groupFilter === UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP;

  const matchingCandidates = useMemo(
    () =>
      filterUnconfiguredCandidates(unconfiguredItems, {
        searchQuery,
        includeDisabledOnly: true,
      }),
    [unconfiguredItems, searchQuery],
  );
  const activeCandidates = useMemo(
    () =>
      matchingCandidates.filter((item) => item.has_active_channel !== false),
    [matchingCandidates],
  );
  const activeUnconfiguredTotal = activeCandidates.length;
  const disabledOnlyUnconfiguredTotal =
    matchingCandidates.length - activeUnconfiguredTotal;
  const filteredUnconfigured = includeDisabledUnconfigured
    ? matchingCandidates
    : activeCandidates;

  const hasAnyDiscoveryData =
    unconfiguredItems.length > 0 || ignoredDiscoveryItems.length > 0;

  const showUnconfiguredSection =
    unconfiguredChannelScope !== 'none' &&
    !onlyAlerts &&
    (isUnconfiguredFilter ||
      (groupFilter === '__all__' &&
        (matchingCandidates.length > 0 ||
          (!searchQuery.trim() && ignoredDiscoveryItems.length > 0))));

  const showUnconfiguredBanner =
    unconfiguredChannelScope !== 'none' &&
    !onlyAlerts &&
    (activeUnconfiguredTotal > 0 || isUnconfiguredFilter);

  // 预警数量基于“搜索 + 分组”后的范围计算，不受“仅看预警”影响，
  // 以保证切换到仅看预警后依然可以看到入口并切回全部。
  const alertCount = useMemo(
    () =>
      filterUpstreamAccountsByScope(accounts, {
        searchQuery,
        groupFilter,
      }).filter((item) =>
        isAccountBelowBalanceAlert(item, defaultAlertThresholdUSD),
      ).length,
    [accounts, searchQuery, groupFilter, defaultAlertThresholdUSD],
  );

  const filteredAndSorted = useMemo(
    () =>
      filterAndSortUpstreamAccounts(accounts, {
        searchQuery,
        groupFilter,
        sortBy,
        onlyAlerts,
        globalAlertThresholdUSD: defaultAlertThresholdUSD,
      }),
    [
      accounts,
      searchQuery,
      groupFilter,
      sortBy,
      onlyAlerts,
      defaultAlertThresholdUSD,
    ],
  );

  const sections = useMemo(
    () =>
      viewMode === 'grouped'
        ? buildUpstreamAccountGroupSections(filteredAndSorted, {
            globalAlertThresholdUSD: defaultAlertThresholdUSD,
          })
        : [],
    [viewMode, filteredAndSorted, defaultAlertThresholdUSD],
  );

  const hasActiveFilters =
    !!searchQuery.trim() || groupFilter !== '__all__' || onlyAlerts;

  const resetFilters = () => {
    setSearchQuery('');
    setGroupFilter('__all__');
    setOnlyAlerts(false);
  };

  const renderAccountCard = (item) => (
    <AccountCard
      key={item.id}
      item={item}
      statusMeta={getWalletStatusMeta(item.status, t)}
      resourceMeta={buildAccountResourceMetrics(item, status, t, {
        defaultAlertThresholdUSD,
      })}
      syncingAccountId={syncingAccountId}
      syncAccount={syncAccount}
      openEditSideSheet={openEditSideSheet}
      openDetailSideSheet={openDetailSideSheet}
      deleteAccount={deleteAccount}
      deletingAccountId={deletingAccountId}
      canManage={canManage}
      t={t}
    />
  );

  const renderUnconfiguredSection = () => {
    if (!showUnconfiguredSection) return null;
    return (
      <section
        data-upstream-section='unconfigured'
        data-upstream-section-name={t('未配置')}
      >
        <div className='mb-3 flex flex-wrap items-center justify-between gap-2 rounded-lg bg-semi-color-fill-1 px-3 py-2'>
          <div className='flex min-w-0 flex-wrap items-center gap-2'>
            <Compass
              size={15}
              className='shrink-0 text-semi-color-primary'
              aria-hidden='true'
            />
            <Title heading={6} ellipsis style={{ margin: 0 }}>
              {t('未配置')}
            </Title>
            <Tag
              size='small'
              color={filteredUnconfigured.length > 0 ? 'blue' : 'grey'}
              shape='circle'
              data-upstream-section-count={filteredUnconfigured.length}
            >
              {filteredUnconfigured.length}
            </Tag>
            <Text type='tertiary' size='small' className='hidden sm:inline'>
              {t('来自渠道 URL 自动发现')}
            </Text>
          </div>
          <div className='flex flex-wrap items-center gap-1.5'>
            {disabledOnlyUnconfiguredTotal > 0 ? (
              <Button
                size='small'
                type={includeDisabledUnconfigured ? 'primary' : 'tertiary'}
                theme={includeDisabledUnconfigured ? 'light' : 'borderless'}
                onClick={() => setIncludeDisabledUnconfigured((prev) => !prev)}
                data-testid='toggle-disabled-unconfigured'
              >
                {t('含已停用渠道 ({{count}})', {
                  count: disabledOnlyUnconfiguredTotal,
                })}
              </Button>
            ) : null}
            {ignoredDiscoveryItems.length > 0 ? (
              <Button
                size='small'
                type='tertiary'
                theme='borderless'
                onClick={() => setIgnoredModalVisible(true)}
                data-testid='open-ignored-discovery-modal'
              >
                {t('已忽略 ({{count}})', {
                  count: ignoredDiscoveryItems.length,
                })}
              </Button>
            ) : null}
            {typeof loadUnconfigured === 'function' ? (
              <Button
                size='small'
                type='tertiary'
                theme='borderless'
                icon={<RefreshCw size={13} />}
                loading={unconfiguredLoading}
                onClick={loadUnconfigured}
                aria-label={t('刷新未配置发现')}
              />
            ) : null}
          </div>
        </div>
        {filteredUnconfigured.length > 0 ? (
          <div className='grid gap-3 md:grid-cols-2 2xl:grid-cols-3'>
            {filteredUnconfigured.map((candidate) => (
              <UnconfiguredCandidateCard
                key={candidate.host}
                candidate={candidate}
                canManage={canManage}
                canIgnore={canIgnore}
                discoveryBusy={discoveryBusy}
                ignoringHost={ignoringHost}
                onConfigure={openCreateSideSheetFromCandidate}
                onIgnore={ignoreDiscoveryHost}
                onLink={canAddAlias ? setAliasCandidate : null}
                t={t}
              />
            ))}
          </div>
        ) : isUnconfiguredFilter ? (
          <div className='rounded-xl border border-dashed border-semi-color-border bg-semi-color-fill-0 px-4 py-6 text-center'>
            <Text type='tertiary' size='small'>
              {unconfiguredLoading
                ? t('正在加载')
                : searchQuery.trim() && !matchingCandidates.length
                  ? t('没有匹配的账户')
                  : disabledOnlyUnconfiguredTotal ||
                      ignoredDiscoveryItems.length
                    ? t('暂无未配置的活跃渠道站点')
                    : t('所有渠道站点均已配置监控')}
            </Text>
          </div>
        ) : null}
      </section>
    );
  };

  const getSectionTitle = (section) => {
    if (section.type === 'alert') return t('低于警戒线');
    if (section.type === 'ungrouped') return t('未分组');
    return section.groupName;
  };

  const renderAccountList = () => {
    if (isUnconfiguredFilter) {
      return renderUnconfiguredSection();
    }

    if (filteredAndSorted.length === 0 && !showUnconfiguredSection) {
      return (
        <Empty
          image={null}
          description={
            hasActiveFilters
              ? t('没有匹配的账户')
              : canManage
                ? t('点击右上角新建账户')
                : t('暂无数据')
          }
        >
          {hasActiveFilters ? (
            <Button
              type='primary'
              theme='light'
              size='small'
              onClick={resetFilters}
            >
              {t('重置筛选')}
            </Button>
          ) : null}
        </Empty>
      );
    }

    if (viewMode === 'grouped') {
      return (
        <div className='space-y-6'>
          {sections.map((section) => {
            const isAlert = section.type === 'alert';
            return (
              <section
                key={section.id}
                data-upstream-section={section.type}
                data-upstream-section-name={section.groupName}
              >
                <div
                  className={`mb-3 flex items-center justify-between gap-2 rounded-lg px-3 py-2 ${
                    isAlert
                      ? 'bg-semi-color-warning-light-default text-semi-color-warning'
                      : 'bg-semi-color-fill-1'
                  }`}
                >
                  <div className='flex min-w-0 items-center gap-2'>
                    {isAlert ? (
                      <AlertTriangle size={15} className='shrink-0' />
                    ) : null}
                    <Title
                      heading={6}
                      ellipsis
                      style={{ margin: 0, color: 'inherit' }}
                    >
                      {getSectionTitle(section)}
                    </Title>
                  </div>
                  <Tag
                    size='small'
                    color={isAlert ? 'orange' : 'grey'}
                    shape='circle'
                    data-upstream-section-count={section.accounts.length}
                  >
                    {section.accounts.length}
                  </Tag>
                </div>
                <div className='grid gap-3 md:grid-cols-2 2xl:grid-cols-3'>
                  {section.accounts.map(renderAccountCard)}
                </div>
              </section>
            );
          })}
          {renderUnconfiguredSection()}
        </div>
      );
    }

    return (
      <div className='space-y-6'>
        {filteredAndSorted.length > 0 ? (
          <div className='grid gap-3 md:grid-cols-2 2xl:grid-cols-3'>
            {filteredAndSorted.map(renderAccountCard)}
          </div>
        ) : null}
        {renderUnconfiguredSection()}
      </div>
    );
  };

  const groupFilterOptions = useMemo(() => {
    const options = [{ label: t('全部分组'), value: '__all__' }];
    if (
      unconfiguredChannelScope !== 'none' &&
      (hasAnyDiscoveryData || isUnconfiguredFilter)
    ) {
      options.push({
        label:
          activeUnconfiguredTotal > 0
            ? `${t('未配置')} (${activeUnconfiguredTotal})`
            : t('未配置'),
        value: UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP,
      });
    }
    options.push({ label: t('未分组'), value: '__ungrouped__' });
    availableGroups.forEach((group) => {
      options.push({ label: group, value: group });
    });
    return options;
  }, [
    activeUnconfiguredTotal,
    availableGroups,
    hasAnyDiscoveryData,
    isUnconfiguredFilter,
    t,
    unconfiguredChannelScope,
  ]);

  return (
    <Card bordered={false} className='rounded-xl'>
      {unconfiguredError ? (
        <div
          role='alert'
          data-testid='upstream-discovery-error'
          className='mb-3 flex flex-wrap items-center justify-between gap-2 rounded-lg bg-semi-color-warning-light-default px-3 py-2 text-sm text-semi-color-warning'
        >
          <span>
            {t('未配置')} · {t('渠道加载失败')}
          </span>
          <Button
            size='small'
            type='tertiary'
            loading={unconfiguredLoading}
            onClick={loadUnconfigured}
          >
            {t('重试')}
          </Button>
        </div>
      ) : null}
      {accounts.length > 0 ||
      hasAnyDiscoveryData ||
      isUnconfiguredFilter ||
      showAliases ? (
        <div className='space-y-3'>
          {/* 工具栏 */}
          <div
            className='space-y-3 rounded-lg border border-semi-color-border bg-semi-color-fill-0 p-3'
            data-testid='upstream-account-toolbar'
          >
            <div className='flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center'>
              <Input
                prefix={<Search size={14} />}
                placeholder={t('搜索名称、域名、分组、备注')}
                value={searchQuery}
                onChange={setSearchQuery}
                showClear
                size='small'
                className='w-full sm:w-auto sm:min-w-[220px] sm:max-w-[300px] sm:flex-1'
                aria-label={t('搜索名称、域名、分组、备注')}
              />
              <div className='grid grid-cols-2 gap-2 sm:flex sm:items-center'>
                <Select
                  value={groupFilter}
                  onChange={(nextValue) => {
                    setGroupFilter(nextValue);
                    if (nextValue === UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP) {
                      setOnlyAlerts(false);
                    }
                  }}
                  optionList={groupFilterOptions}
                  size='small'
                  className='w-full sm:w-auto'
                  style={{ minWidth: 140 }}
                  data-testid='upstream-account-group-filter'
                />
                <Select
                  value={sortBy}
                  onChange={setSortBy}
                  optionList={[
                    { label: t('余额 ↑ 少'), value: 'balance_asc' },
                    { label: t('余额 ↓ 多'), value: 'balance_desc' },
                    { label: t('名称 A-Z'), value: 'name_asc' },
                    { label: t('最近同步'), value: 'last_synced_desc' },
                  ]}
                  size='small'
                  className='w-full sm:w-auto'
                  style={{ minWidth: 140 }}
                  data-testid='upstream-account-sort'
                />
              </div>
              <div className='flex flex-wrap items-center gap-2'>
                <RadioGroup
                  value={viewMode}
                  onChange={(event) => setViewMode(event.target.value)}
                  type='button'
                  size='small'
                >
                  <Radio value='flat'>{t('平铺')}</Radio>
                  <Radio value='grouped'>{t('按分组')}</Radio>
                </RadioGroup>
                {showAliases ? (
                  <Button
                    size='small'
                    type='tertiary'
                    icon={<Link2 size={14} />}
                    onClick={() => setAliasCandidate('')}
                    disabled={discoveryBusy}
                    data-testid='manage-site-aliases'
                  >
                    {t('站点别名')}
                  </Button>
                ) : null}
                {canManage ? (
                  <AlertThresholdPopover
                    value={defaultAlertThresholdUSD}
                    onSave={saveDefaultAlertThreshold}
                    saving={savingAlertThreshold}
                    status={status}
                    t={t}
                  />
                ) : null}
              </div>
            </div>
            {alertCount > 0 || onlyAlerts ? (
              <div
                className='flex flex-wrap items-center justify-between gap-2 rounded-lg bg-semi-color-warning-light-default px-2.5 py-2 text-xs text-semi-color-warning'
                data-testid='upstream-account-alert-banner'
              >
                <span className='flex min-w-0 items-center gap-1.5'>
                  <AlertTriangle size={13} className='shrink-0' />
                  {alertCount > 0
                    ? t('{{count}} 个账户低于余额警戒线，已排在最前面', {
                        count: alertCount,
                      })
                    : t('当前筛选范围内没有低于余额警戒线的账户')}
                </span>
                <Button
                  type='tertiary'
                  size='small'
                  onClick={() => setOnlyAlerts((prev) => !prev)}
                >
                  {onlyAlerts ? t('查看全部') : t('仅看预警')}
                </Button>
              </div>
            ) : null}
            {showUnconfiguredBanner ? (
              <div
                className='flex flex-wrap items-center justify-between gap-2 rounded-lg bg-semi-color-primary-light-default px-2.5 py-2 text-xs text-semi-color-primary'
                data-testid='upstream-account-unconfigured-banner'
              >
                <span className='flex min-w-0 items-center gap-1.5'>
                  <Compass size={13} className='shrink-0' />
                  {activeUnconfiguredTotal > 0
                    ? t('发现 {{count}} 个渠道站点尚未配置监控', {
                        count: activeUnconfiguredTotal,
                      })
                    : t('暂无未配置的活跃渠道站点')}
                </span>
                <Button
                  type='tertiary'
                  size='small'
                  onClick={() =>
                    setGroupFilter((prev) =>
                      prev === UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP
                        ? '__all__'
                        : UPSTREAM_ACCOUNT_UNCONFIGURED_GROUP,
                    )
                  }
                >
                  {isUnconfiguredFilter ? t('查看全部') : t('查看未配置')}
                </Button>
              </div>
            ) : null}
          </div>

          {/* 账户列表或分组视图 */}
          {renderAccountList()}
        </div>
      ) : (
        <Empty
          image={null}
          description={
            unconfiguredLoading
              ? t('正在加载')
              : canManage
                ? t('点击右上角新建账户')
                : t('暂无数据')
          }
        />
      )}

      {showAliases && aliasCandidate !== null ? (
        <SiteAliasModal
          initialHost={aliasCandidate}
          sites={configuredSites}
          aliases={siteAliases}
          busy={discoveryBusy}
          canManage={canManage}
          onChange={changeSiteAlias}
          onClose={() => setAliasCandidate(null)}
          t={t}
        />
      ) : null}

      <IgnoredDiscoveryModal
        visible={ignoredModalVisible}
        onClose={() => setIgnoredModalVisible(false)}
        items={ignoredDiscoveryItems}
        canManage={canManage}
        canIgnore={canIgnore}
        discoveryBusy={discoveryBusy}
        restoringHost={restoringHost}
        onRestore={restoreDiscoveryHost}
        onConfigure={openCreateSideSheetFromCandidate}
        t={t}
      />

      <AccountEditSideSheet
        visible={sideSheetVisible}
        onClose={closeSideSheet}
        accountDraft={accountDraft}
        updateAccountDraftField={updateAccountDraftField}
        normalizeAccountDraftBaseUrl={normalizeAccountDraftBaseUrl}
        touchAccountDraftField={touchAccountDraftField}
        accountDraftErrors={accountDraftErrors}
        accountDraftCanSave={accountDraftCanSave}
        accountDraftValidation={accountDraftValidation}
        saveAccount={saveAccount}
        deleteAccount={deleteAccount}
        savingAccount={savingAccount}
        deletingAccountId={deletingAccountId}
        availableGroups={availableGroups}
        defaultAlertThresholdUSD={defaultAlertThresholdUSD}
        status={getUpstreamAccountDisplay(
          accounts.find(
            (item) =>
              item.id === accountDraft.id &&
              item.account_type === accountDraft.account_type &&
              item.base_url === accountDraft.base_url,
          ) ?? accountDraft,
          status,
        )}
        t={t}
      />

      <AccountDetailSideSheet
        visible={detailSideSheetVisible}
        onClose={closeDetailSideSheet}
        account={editingAccount}
        accountTrend={accountTrend}
        accountTrendLoading={accountTrendLoading}
        formatMoney={formatMoneyFn}
        status={status}
        defaultAlertThresholdUSD={defaultAlertThresholdUSD}
        t={t}
      />
    </Card>
  );
};

export default UpstreamWalletCard;
