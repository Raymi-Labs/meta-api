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
import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Button, Input, Modal, Tag, Typography } from '@douyinfe/semi-ui';
import { useTranslation } from 'react-i18next';
import { API, showError, showSuccess } from '../../../helpers';
import { EPAY_CRYPTO_METHODS } from '../../../helpers/epayMethods';
import { isVerificationRequiredError } from '../../../helpers/secureApiCall';
import { useSecureVerification } from '../../../hooks/common/useSecureVerification';
import SecureVerificationModal from '../../../components/common/modals/SecureVerificationModal';

const endpoint = '/api/option/epay-wallet';
const requestConfig = {
  skipErrorHandler: true,
  disableDuplicate: true,
  timeout: 15000,
};
const { Text } = Typography;

export function EpayWalletManager({ state, onState }) {
  const { t } = useTranslation();
  const sequence = useRef(0);
  const [reading, setReading] = useState(false);
  const refresh = useCallback(async () => {
    const request = ++sequence.current;
    setReading(true);
    try {
      const { data } = await API.get(endpoint, requestConfig);
      if (request === sequence.current)
        onState(data.success ? data.data : { failed: true });
    } catch {
      if (request === sequence.current) onState({ failed: true });
    } finally {
      if (request === sequence.current) setReading(false);
    }
  }, [onState]);
  useEffect(() => {
    refresh();
    return () => {
      sequence.current++;
    };
  }, [refresh]);

  if (!state?.configured) {
    return (
      <div className='flex flex-wrap items-center gap-2 mb-4'>
        <Text type='tertiary'>
          {t('易支付')} · {t('收款钱包')} ·{' '}
          {state?.failed ? t('暂不可用') : reading ? '…' : t('未配置')}
        </Text>
        <Button
          htmlType='button'
          size='small'
          onClick={refresh}
          loading={reading}
        >
          {t('刷新')}
        </Button>
      </div>
    );
  }
  return <WalletPanel state={state} refresh={refresh} reading={reading} />;
}

function WalletPanel({ state, refresh, reading }) {
  const { t } = useTranslation();
  const verification = useSecureVerification();
  const [network, setNetwork] = useState('usdt.trc20');
  const [draft, setDraft] = useState(null);
  const [checkout, setCheckout] = useState(null);
  const [amount, setAmount] = useState('1.00');
  const [writing, setWriting] = useState(false);
  const guard = useRef(false);
  const current = state.networks.find((n) => n.type === network);
  const methods = EPAY_CRYPTO_METHODS;
  const selected = methods.find((m) => m.type === network);
  const wallets = state.wallets.filter((w) => w.network === network);
  const busy = writing || reading || verification.isModalVisible;
  const labels = {
    none: t('未测试'),
    created: t('待支付订单'),
    waiting: t('等待到账'),
    creating: t('等待到账'),
    expired: t('已过期'),
    paid: t('测试到账'),
    unknown: t('未知'),
  };
  useEffect(() => {
    if (!checkout) return;
    function onReturn() {
      if (document.visibilityState === 'visible' && !guard.current) refresh();
    }
    document.addEventListener('visibilitychange', onReturn);
    return () => document.removeEventListener('visibilitychange', onReturn);
  }, [checkout, refresh]);

  const submit = async (payload) => {
    if (guard.current) return;
    const send = async () => {
      if (guard.current) return;
      guard.current = true;
      setWriting(true);
      try {
        const { data } = await API.post(endpoint, payload, requestConfig);
        if (data.success) {
          setDraft(null);
          setCheckout(
            data.data.checkout
              ? {
                  ...data.data,
                  revision: payload.revision,
                  amount: payload.amount,
                }
              : null,
          );
          showSuccess(
            payload.action === 'test' ? t('已创建测试单') : t('保存成功'),
          );
        } else {
          showError(data.message || t('更新失败'));
        }
      } catch (e) {
        if (isVerificationRequiredError(e)) throw e;
        // A timeout may follow a successful write. Read state, never retry it.
        showError(t('结果未知，请刷新后核对'));
      } finally {
        guard.current = false;
        setWriting(false);
      }
      await refresh();
    };
    await verification.withVerification(send);
  };
  const ref = (w) => ({ id: w.id, revision: w.revision, network });
  const activate = (w) =>
    Modal.confirm({
      title: t('启用并设为默认'),
      content: (
        <div className='break-words'>
          <p>{t('切换后，新订单将使用此钱包。请核对网络和地址。')}</p>
          <b>
            {selected.name} · {w.name}
          </b>
          <div className='font-mono break-all'>{w.address}</div>
        </div>
      ),
      okText: t('确认启用'),
      cancelText: t('取消'),
      onOk: () =>
        submit({
          action: 'activate',
          ...ref(w),
          default_id: current.default_id,
        }),
    });
  const amountOK =
    /^\d{1,3}(\.\d{1,2})?$/.test(amount) &&
    Number(amount) >= 0.1 &&
    Number(amount) <= 100;
  return (
    <section
      aria-label={t('收款钱包')}
      className='mb-5 rounded-xl border border-solid border-[var(--semi-color-border)] p-4 min-w-0'
    >
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-2'>
          <Text strong>
            {t('易支付')} · {t('收款钱包')}
          </Text>
          <Tag>
            {state.saved} / {state.limit}
          </Tag>
        </div>
        <Button
          htmlType='button'
          size='small'
          onClick={refresh}
          disabled={busy}
          loading={reading}
        >
          {t('刷新')}
        </Button>
      </div>
      <div className='my-2 text-sm text-[var(--semi-color-text-2)]'>
        {t('先测试到账，再设为默认。开放网络还需打开下方开关并保存。')}
      </div>
      <div className='flex flex-wrap items-center gap-2'>
        <select
          aria-label={t('币种与网络')}
          value={network}
          disabled={busy}
          onChange={(e) => {
            setNetwork(e.target.value);
            setDraft(null);
            setCheckout(null);
            setAmount('1.00');
          }}
          className='max-w-full rounded-lg px-3 h-9 bg-[var(--semi-color-fill-0)] text-[var(--semi-color-text-0)]'
        >
          {methods.map((m) => (
            <option key={m.type} value={m.type}>
              {m.name}
            </option>
          ))}
        </select>
        {current?.ready ? (
          <Tag color='green'>{t('默认钱包可用')}</Tag>
        ) : !current?.available ? (
          <Tag>{t('暂不可用')}</Tag>
        ) : null}
        <Button
          htmlType='button'
          theme='light'
          disabled={
            busy || !current?.available || state.saved >= state.limit || !!draft
          }
          onClick={() => setDraft({ name: '', address: '' })}
        >
          {t('新增钱包')}
        </Button>
      </div>
      {draft && (
        <div className='mt-3 grid gap-2'>
          <Text strong>
            {draft.id ? t('编辑') : t('新增钱包')} · {selected.name}
          </Text>
          <Input
            aria-label={t('名称')}
            placeholder={t('名称')}
            maxLength={30}
            value={draft.name}
            onChange={(name) => setDraft({ ...draft, name })}
            disabled={busy}
          />
          <Input
            aria-label={t('收款地址')}
            placeholder={t('收款地址')}
            maxLength={128}
            autoComplete='off'
            value={draft.address}
            onChange={(address) => setDraft({ ...draft, address })}
            disabled={busy}
          />
          <Text type='secondary'>
            {t('只填收款地址，请勿填写私钥或助记词。')}
          </Text>
          <div className='flex gap-2'>
            <Button
              htmlType='button'
              theme='solid'
              onClick={() =>
                submit({
                  ...draft,
                  action: draft.id ? 'edit' : 'add',
                  network,
                  address: draft.address.trim(),
                  name: draft.name.trim(),
                })
              }
              disabled={busy || !current?.available || !draft.address.trim()}
            >
              {t('保存')}
            </Button>
            <Button
              htmlType='button'
              onClick={() => setDraft(null)}
              disabled={busy}
            >
              {t('取消')}
            </Button>
          </div>
        </div>
      )}
      {!wallets.length && !draft && (
        <div className='pt-3'>
          <Text type='tertiary'>{t('暂无数据')}</Text>
        </div>
      )}
      {wallets.length > 0 && current?.available && (
        <div className='mt-4 flex flex-wrap items-center gap-2'>
          <Text>{t('测试金额')} (CNY)</Text>
          <Input
            aria-label={t('测试金额')}
            style={{ width: 100 }}
            value={amount}
            onChange={setAmount}
            maxLength={6}
            inputMode='decimal'
            disabled={busy}
            validateStatus={amountOK ? 'default' : 'error'}
          />
          <Text type='tertiary'>0.10 – 100.00</Text>
        </div>
      )}
      {wallets.map((w) => {
        const isDefault = w.id === current?.default_id;
        const pending = ['waiting', 'created', 'creating', 'unknown'].includes(
          w.test,
        );
        const link =
          checkout?.id === w.id && checkout.revision === w.revision && pending;
        return (
          <article
            key={w.id}
            className='mt-3 pt-3 border-t border-[var(--semi-color-border)] min-w-0'
          >
            <div className='flex flex-wrap items-center gap-2'>
              <Text strong className='break-all'>
                {w.name}
              </Text>
              {isDefault && <Tag color='blue'>{t('默认')}</Tag>}
              <Tag color={w.tested ? 'green' : 'grey'}>
                {w.tested ? t('已验收') : t('待验收')}
              </Tag>
              <Tag>{w.enabled ? t('已启用') : t('未启用')}</Tag>
            </div>
            <div className='my-2 break-all font-mono text-sm select-all'>
              {w.address}
            </div>
            <div
              aria-live='polite'
              className='flex flex-wrap gap-x-4 gap-y-1 mb-2'
            >
              <Text type='secondary'>
                {t('测试')} · {labels[w.test] || t('未知')}
              </Text>
              <Text type='secondary'>
                {t('最近业务到账')} ·{' '}
                {w.last_paid ? w.last_paid + ' (UTC+8)' : t('暂无')}
              </Text>
            </div>
            <div className='flex flex-wrap items-center gap-2'>
              {!w.tested && !w.enabled && !isDefault && !pending && (
                <Button
                  htmlType='button'
                  size='small'
                  disabled={busy || !current?.available || !!draft}
                  onClick={() =>
                    setDraft({ ...ref(w), name: w.name, address: w.address })
                  }
                >
                  {t('编辑')}
                </Button>
              )}
              <Button
                htmlType='button'
                size='small'
                disabled={
                  busy ||
                  !!draft ||
                  !current?.available ||
                  !amountOK ||
                  ['creating', 'unknown'].includes(w.test)
                }
                onClick={() => submit({ action: 'test', ...ref(w), amount })}
              >
                {t('创建测试单')}
              </Button>
              {w.tested && !(isDefault && w.enabled) && (
                <Button
                  htmlType='button'
                  theme='solid'
                  size='small'
                  disabled={busy || !!draft || !current?.available}
                  onClick={() => activate(w)}
                >
                  {t('启用并设为默认')}
                </Button>
              )}
              {link && (
                <a
                  href={checkout.checkout}
                  target='_blank'
                  rel='noopener noreferrer'
                  className='font-medium text-[var(--semi-color-primary)]'
                >
                  {t('打开测试收银台')} · ¥{checkout.amount} ↗
                </a>
              )}
            </div>
          </article>
        );
      })}
      <SecureVerificationModal
        visible={verification.isModalVisible}
        verificationMethods={verification.verificationMethods}
        verificationState={verification.verificationState}
        onVerify={verification.executeVerification}
        onCancel={verification.cancelVerification}
        onCodeChange={verification.setVerificationCode}
        onMethodSwitch={verification.switchVerificationMethod}
        title={t('收款钱包')}
      />
    </section>
  );
}
