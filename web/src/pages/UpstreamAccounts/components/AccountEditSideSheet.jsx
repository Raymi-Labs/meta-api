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
  Input,
  InputNumber,
  Modal,
  Select,
  SideSheet,
  Switch,
  Typography,
} from '@douyinfe/semi-ui';
import { Save, Trash2 } from 'lucide-react';
import { useIsMobile } from '@/hooks/common/useIsMobile';
import {
  displayThresholdToUSD,
  formatMoney,
  getDisplayCurrency,
  getUpstreamAccountSuggestedName,
  normalizeUpstreamAccountGroupName,
  normalizeUpstreamAccountResourceDisplayMode,
  resolveAccountBalanceAlertThreshold,
  UPSTREAM_ACCOUNT_GROUP_NAME_MAX_LENGTH,
  usdToDisplayThreshold,
} from '../utils';

const { Text, Title } = Typography;

const FieldMessage = ({ message, tone = 'muted' }) => {
  if (!message) return null;
  const className =
    tone === 'error' ? 'mt-1 block text-sm text-red-500' : 'mt-1 block';
  return (
    <Text
      type={tone === 'error' ? 'danger' : 'tertiary'}
      size='small'
      className={className}
    >
      {message}
    </Text>
  );
};

const SectionBlock = ({ title, subtitle, children }) => (
  <div className='rounded-2xl border border-semi-color-border bg-semi-color-bg-1 p-4'>
    <div className='mb-4'>
      <Title heading={6} style={{ margin: 0 }}>
        {title}
      </Title>
      {subtitle ? (
        <Text type='tertiary' size='small' className='mt-1 block'>
          {subtitle}
        </Text>
      ) : null}
    </div>
    <div className='grid gap-4'>{children}</div>
  </div>
);

const AccountEditSideSheet = ({
  visible,
  onClose,
  accountDraft,
  updateAccountDraftField,
  normalizeAccountDraftBaseUrl,
  touchAccountDraftField,
  accountDraftErrors,
  accountDraftCanSave,
  accountDraftValidation,
  saveAccount,
  deleteAccount,
  savingAccount,
  deletingAccountId,
  availableGroups = [],
  defaultAlertThresholdUSD,
  status,
  t,
}) => {
  const isEditing = !!accountDraft.id;
  const { symbol: currencySymbol, rate: currencyRate } =
    getDisplayCurrency(status);
  const isUSDDisplay = currencySymbol === '$' && currencyRate === 1;
  const currentGroupName = normalizeUpstreamAccountGroupName(
    accountDraft.group_name,
  );
  const groupOptions = useMemo(() => {
    const names = new Set(
      (Array.isArray(availableGroups) ? availableGroups : [])
        .map((name) => normalizeUpstreamAccountGroupName(name))
        .filter(Boolean),
    );
    if (currentGroupName) names.add(currentGroupName);
    return Array.from(names).map((name) => ({ label: name, value: name }));
  }, [availableGroups, currentGroupName]);

  // 独立警戒线输入框维护本地显示币种的原始输入，只在打开抽屉、切换账户或显示币种变化时
  // 从草稿（USD）初始化；输入期间不回写，避免 CNY 等汇率换算造成的抖动和小数点被吞。
  const [thresholdInput, setThresholdInput] = useState('');
  useEffect(() => {
    if (!visible) return;
    setThresholdInput(
      usdToDisplayThreshold(accountDraft.balance_alert_threshold_usd, status),
    );
    // 仅在抽屉打开 / 切换账户 / 显示币种变化时初始化
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [visible, accountDraft.id, currencySymbol, currencyRate]);

  const handleThresholdChange = (value) => {
    setThresholdInput(value);
    if (value === '' || value === null || value === undefined) {
      // 清空 = 继承全局，必须写 null，绝不能当作 0（关闭预警）
      updateAccountDraftField('balance_alert_threshold_usd', null);
      return;
    }
    const num = Number(value);
    if (!Number.isFinite(num) || num < 0) return;
    updateAccountDraftField(
      'balance_alert_threshold_usd',
      num === 0 ? 0 : displayThresholdToUSD(num, status),
    );
  };

  const effectiveAlert = resolveAccountBalanceAlertThreshold(
    accountDraft,
    defaultAlertThresholdUSD,
  );
  const globalThresholdText = formatMoney(
    resolveAccountBalanceAlertThreshold(null, defaultAlertThresholdUSD)
      .thresholdUSD,
    status,
    2,
  );
  let effectiveAlertText;
  if (effectiveAlert.source === 'custom') {
    effectiveAlertText = effectiveAlert.disabled
      ? t('已关闭预警')
      : `${t('自定义警戒线')} ${formatMoney(effectiveAlert.thresholdUSD, status, 2)}`;
  } else {
    effectiveAlertText = effectiveAlert.disabled
      ? `${t('继承全局')} · ${t('已关闭预警')}`
      : `${t('继承全局')} ${globalThresholdText}`;
  }
  const isMobile = useIsMobile();
  const preparedDraft = accountDraftValidation?.prepared || accountDraft;
  const accountType = preparedDraft.account_type || 'newapi';
  const isSub2API = accountType === 'sub2api';
  const displayMode = preparedDraft.resource_display_mode || 'both';
  const suggestedName = getUpstreamAccountSuggestedName(accountDraft.base_url);
  const showAutoNameHint =
    !isEditing &&
    suggestedName &&
    String(accountDraft.name || '').trim() === suggestedName;
  const urlPreview =
    preparedDraft.base_url &&
    preparedDraft.base_url !== String(accountDraft.base_url || '').trim()
      ? preparedDraft.base_url
      : '';
  const footerHint = accountDraftCanSave
    ? isEditing
      ? t('保存后可继续手动同步余额')
      : isSub2API
        ? t('创建后会登录 sub2api 并自动同步一次余额')
        : t('创建后会自动同步一次余额状态')
    : t(accountDraftValidation?.firstError || '请先补全必填信息');

  return (
    <SideSheet
      visible={visible}
      onCancel={onClose}
      title={isEditing ? t('编辑账户') : t('新建账户')}
      width={isMobile ? '100%' : 520}
      footer={
        <div className='flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between'>
          <Text
            type={accountDraftCanSave ? 'tertiary' : 'danger'}
            size='small'
            className='max-w-[280px] leading-5'
          >
            {footerHint}
          </Text>
          <div className='flex items-center justify-end gap-2'>
            {isEditing ? (
              <Button
                type='danger'
                theme='light'
                icon={<Trash2 size={14} />}
                loading={deletingAccountId === accountDraft.id}
                onClick={() => {
                  Modal.confirm({
                    title: t('确认删除'),
                    content: t(
                      '确定要删除账户「{{name}}」吗？删除后无法恢复。',
                      {
                        name: accountDraft.name || t('未命名'),
                      },
                    ),
                    okText: t('确认删除'),
                    cancelText: t('取消'),
                    okButtonProps: { type: 'danger' },
                    onOk: () => deleteAccount(accountDraft.id),
                  });
                }}
              >
                {t('删除')}
              </Button>
            ) : null}
            <Button
              theme='solid'
              type='primary'
              icon={<Save size={14} />}
              loading={savingAccount}
              disabled={!accountDraftCanSave}
              onClick={saveAccount}
            >
              {isEditing ? t('保存账户') : t('创建账户')}
            </Button>
          </div>
        </div>
      }
    >
      <div className='space-y-4'>
        <SectionBlock
          title={t('连接信息')}
          subtitle={t('选择上游类型后填写对应凭证，系统会自动帮你规范输入')}
        >
          <div>
            <Text type='tertiary' size='small' className='mb-1 block'>
              {t('账户类型')}
            </Text>
            <Select
              value={accountType}
              onChange={(value) =>
                updateAccountDraftField('account_type', value)
              }
              optionList={[
                { label: 'new-api', value: 'newapi' },
                { label: 'sub2api', value: 'sub2api' },
              ]}
              style={{ width: '100%' }}
            />
            <FieldMessage
              message={
                isSub2API
                  ? t('sub2api 使用邮箱密码登录后读取钱包余额')
                  : t('new-api 使用用户 ID 和 access token 读取钱包余额')
              }
            />
          </div>

          <div>
            <Text type='tertiary' size='small' className='mb-1 block'>
              {t('URL')}
            </Text>
            <Input
              value={accountDraft.base_url}
              onChange={(value) => updateAccountDraftField('base_url', value)}
              onBlur={normalizeAccountDraftBaseUrl}
              placeholder='https://your-new-api.example.com'
            />
            <FieldMessage
              message={
                accountDraftErrors.base_url ||
                (urlPreview
                  ? t('将自动规范为 {{url}}', { url: urlPreview })
                  : t('支持直接输入域名，离开输入框时会自动补全 https'))
              }
              tone={accountDraftErrors.base_url ? 'error' : 'muted'}
            />
          </div>

          {isSub2API ? (
            <>
              <div>
                <Text type='tertiary' size='small' className='mb-1 block'>
                  {t('邮箱')}
                </Text>
                <Input
                  value={accountDraft.email}
                  onChange={(value) => updateAccountDraftField('email', value)}
                  onBlur={() => touchAccountDraftField('email')}
                  placeholder={t('邮箱地址')}
                />
                <FieldMessage
                  message={
                    accountDraftErrors.email ||
                    t('填写 sub2api 登录邮箱，用于获取临时访问令牌')
                  }
                  tone={accountDraftErrors.email ? 'error' : 'muted'}
                />
              </div>

              <div>
                <Text type='tertiary' size='small' className='mb-1 block'>
                  {t('密码')}
                </Text>
                <Input
                  value={accountDraft.password}
                  onChange={(value) =>
                    updateAccountDraftField('password', value)
                  }
                  onBlur={() => touchAccountDraftField('password')}
                  mode='password'
                  placeholder={
                    accountDraft.password_masked
                      ? t('留空则保留当前密码')
                      : t('输入 sub2api 登录密码')
                  }
                />
                <FieldMessage
                  message={
                    accountDraftErrors.password ||
                    (accountDraft.password_masked
                      ? t('当前密码: {{password}}。如需更换，直接输入新密码', {
                          password: accountDraft.password_masked,
                        })
                      : t('密码会加密保存，仅用于后台同步余额'))
                  }
                  tone={accountDraftErrors.password ? 'error' : 'muted'}
                />
              </div>
            </>
          ) : (
            <>
              <div>
                <Text type='tertiary' size='small' className='mb-1 block'>
                  {t('用户 ID')}
                </Text>
                <InputNumber
                  min={1}
                  value={accountDraft.user_id || 0}
                  onChange={(value) =>
                    updateAccountDraftField('user_id', value)
                  }
                  onBlur={() => touchAccountDraftField('user_id')}
                  style={{ width: '100%' }}
                />
                <FieldMessage
                  message={
                    accountDraftErrors.user_id ||
                    t('填写远端 new-api 的用户 ID，用于读取钱包余额')
                  }
                  tone={accountDraftErrors.user_id ? 'error' : 'muted'}
                />
              </div>

              <div>
                <Text type='tertiary' size='small' className='mb-1 block'>
                  {t('密钥')}
                </Text>
                <Input
                  value={accountDraft.access_token}
                  onChange={(value) =>
                    updateAccountDraftField('access_token', value)
                  }
                  onBlur={() => touchAccountDraftField('access_token')}
                  mode='password'
                  placeholder={
                    accountDraft.access_token_masked
                      ? t('留空则保留当前密钥')
                      : t('输入上游 access token')
                  }
                />
                <FieldMessage
                  message={
                    accountDraftErrors.access_token ||
                    (accountDraft.access_token_masked
                      ? t(
                          '当前密钥: {{token}}。如需更换，直接输入新的 access token',
                          { token: accountDraft.access_token_masked },
                        )
                      : t('创建后会立即尝试同步余额，建议直接填写可用密钥'))
                  }
                  tone={accountDraftErrors.access_token ? 'error' : 'muted'}
                />
              </div>
            </>
          )}
        </SectionBlock>

        <SectionBlock
          title={t('账户信息')}
          subtitle={t('名称支持自动生成，你也可以手动覆盖')}
        >
          <div>
            <Text type='tertiary' size='small' className='mb-1 block'>
              {t('名称')}
            </Text>
            <Input
              value={accountDraft.name}
              onChange={(value) => updateAccountDraftField('name', value)}
              onBlur={() => touchAccountDraftField('name')}
              placeholder={t('例如：主站账号 / 包月账号 / 备用账号')}
            />
            <FieldMessage
              message={
                accountDraftErrors.name ||
                (showAutoNameHint
                  ? t('已根据 URL 自动命名为 {{name}}，你可以直接改', {
                      name: suggestedName,
                    })
                  : t('建议用能区分来源或用途的名称，后面选账户会更快'))
              }
              tone={accountDraftErrors.name ? 'error' : 'muted'}
            />
          </div>

          <div className='flex items-center justify-between rounded-xl border border-semi-color-border bg-semi-color-fill-0 px-3 py-2.5'>
            <div>
              <Text strong size='small'>
                {t('启用账户')}
              </Text>
              <Text type='tertiary' size='small' className='ml-2'>
                {t('关闭后会保留配置，但不再参与余额判断')}
              </Text>
            </div>
            <Switch
              checked={accountDraft.enabled !== false}
              onChange={(checked) =>
                updateAccountDraftField('enabled', checked)
              }
              size='small'
            />
          </div>

          {!isSub2API ? (
            <div>
              <Text type='tertiary' size='small' className='mb-1 block'>
                {t('卡片展示')}
              </Text>
              <Select
                value={displayMode}
                onChange={(value) =>
                  updateAccountDraftField('resource_display_mode', value)
                }
                optionList={[
                  { label: t('同时显示钱包和订阅'), value: 'both' },
                  { label: t('只显示钱包'), value: 'wallet' },
                  { label: t('只显示订阅'), value: 'subscription' },
                ]}
                style={{ width: '100%' }}
              />
              <FieldMessage
                message={t('用来控制卡片和详情里展示的钱包/订阅信息')}
              />
            </div>
          ) : (
            <div className='rounded-xl border border-semi-color-border bg-semi-color-fill-0 px-3 py-2.5'>
              <Text strong size='small'>
                {t('卡片展示')}
              </Text>
              <Text type='tertiary' size='small' className='ml-2'>
                {t('sub2api 暂只显示钱包余额')}
              </Text>
            </div>
          )}

          <div>
            <Text type='tertiary' size='small' className='mb-1 block'>
              {t('备注')}
            </Text>
            <Input
              value={accountDraft.remark}
              onChange={(value) => updateAccountDraftField('remark', value)}
              placeholder={t('例如：主站、备用、包月账户')}
            />
            <FieldMessage message={t('可选，用来补充用途、来源或账户特征')} />
          </div>
        </SectionBlock>

        <SectionBlock
          title={t('分组与预警')}
          subtitle={t('管理账户分组和设置个性化余额警戒线')}
        >
          <div data-testid='upstream-account-group-field'>
            <Text type='tertiary' size='small' className='mb-1 block'>
              {t('账户分组')}
            </Text>
            <Select
              value={currentGroupName ? currentGroupName : undefined}
              onChange={(value) =>
                updateAccountDraftField(
                  'group_name',
                  value === undefined || value === null
                    ? ''
                    : normalizeUpstreamAccountGroupName(value),
                )
              }
              optionList={groupOptions}
              allowCreate
              filter
              showClear
              inputProps={{ maxLength: UPSTREAM_ACCOUNT_GROUP_NAME_MAX_LENGTH }}
              defaultActiveFirstOption={false}
              placeholder={t('选择或输入分组名')}
              emptyContent={t('输入名称即可创建新分组')}
              style={{ width: '100%' }}
            />
            <FieldMessage message={t('留空表示未分组，可创建新分组')} />
          </div>

          {normalizeUpstreamAccountResourceDisplayMode(
            accountDraft.resource_display_mode,
            accountDraft.account_type,
          ) !== 'subscription' ? (
            <div data-testid='upstream-account-threshold-field'>
              <Text type='tertiary' size='small' className='mb-1 block'>
                {t('独立余额警戒线（可选）')}
              </Text>
              <InputNumber
                value={thresholdInput}
                onChange={handleThresholdChange}
                prefix={currencySymbol}
                min={0}
                showClear
                style={{ width: '100%' }}
                aria-label={t('独立余额警戒线（可选）')}
                placeholder={t('留空继承全局（当前 {{value}}）', {
                  value: globalThresholdText,
                })}
              />
              <FieldMessage
                message={t('当前生效：{{value}}', {
                  value: effectiveAlertText,
                })}
              />
              <FieldMessage
                message={t(
                  '留空表示继承全局默认值，填 0 表示该账户关闭低余额预警',
                )}
              />
              {!isUSDDisplay ? (
                <FieldMessage
                  message={t('当前显示为 {{currency}}，实际存储为 USD', {
                    currency: currencySymbol,
                  })}
                />
              ) : null}
            </div>
          ) : null}
        </SectionBlock>
      </div>
    </SideSheet>
  );
};

export default AccountEditSideSheet;
