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

import React, { useEffect, useRef, useState } from 'react';
import { Button, Input } from '@douyinfe/semi-ui';
import { Copy, Check, ArrowUpRight, Gift, ChevronDown } from 'lucide-react';
import InviteTierPanel from '../common/invitation/InviteTierPanel';
import InvitePromotionModal from './modals/InvitePromotionModal';
import { formatInteger } from './walletFormat';

const InvitationCard = ({
  t,
  userState,
  renderQuota,
  onOpenTransfer,
  onOpenWithdrawal,
  openWithdrawalHistory,
  affLink,
  affCode,
  onSaveAffCode,
  handleAffLinkClick,
  onOpenInviteCommissions,
}) => {
  const [newCode, setNewCode] = useState('');
  const [promotionVisible, setPromotionVisible] = useState(false);
  const [savingCode, setSavingCode] = useState(false);
  const hasAvailableReward =
    !!userState?.user?.aff_quota && userState?.user?.aff_quota > 0;

  const [expanded, setExpanded] = useState(false);
  const [copied, setCopied] = useState(false);
  const timer = useRef(null);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      clearTimeout(timer.current);
    };
  }, []);
  async function copyLink() {
    if (!affLink || !(await handleAffLinkClick()) || !mounted.current) return;
    clearTimeout(timer.current);
    setCopied(true);
    timer.current = setTimeout(() => setCopied(false), 1800);
  }
  async function save() {
    setSavingCode(true);
    try {
      if (await onSaveAffCode(newCode)) setNewCode('');
    } finally {
      setSavingCode(false);
    }
  }
  const user = userState?.user;
  return (
    <section className='wallet-panel'>
      <header className='wallet-heading'>
        <h2>
          <Gift size={17} />
          {t('邀请奖励')}
        </h2>
        <div className='wallet-actions'>
          <Button
            size='small'
            onClick={() => setPromotionVisible(true)}
            disabled={!affLink}
          >
            {t('推广素材与点击统计')}
          </Button>
          <Button size='small' onClick={openWithdrawalHistory}>
            {t('我的提现记录')}
          </Button>
        </div>
      </header>
      {user?.id && <InviteTierPanel userId={user.id} />}
      <div className='wallet-rewards'>
        <div>
          <span>{t('待使用收益')}</span>
          <strong>
            {renderQuota(user?.aff_quota || 0, 2, { groupThousands: true })}
          </strong>
        </div>
        <div>
          <span>{t('总收益')}</span>
          <strong>
            {renderQuota(user?.aff_history_quota || 0, 2, {
              groupThousands: true,
            })}
          </strong>
        </div>
        <div
          role='button'
          tabIndex={0}
          title={t('查看邀请返佣明细')}
          onClick={onOpenInviteCommissions}
          onKeyDown={(event) => {
            if (event.key === 'Enter' || event.key === ' ') {
              event.preventDefault();
              onOpenInviteCommissions();
            }
          }}
        >
          <span>
            {t('邀请人数')} <ArrowUpRight size={13} />
          </span>
          <strong>{formatInteger(user?.aff_count || 0)}</strong>
        </div>
      </div>
      <div className='wallet-heading'>
        <div className='wallet-actions'>
          <Button
            size='small'
            disabled={!hasAvailableReward}
            onClick={onOpenTransfer}
          >
            {t('划转到余额')}
          </Button>
          <Button
            size='small'
            disabled={!hasAvailableReward}
            onClick={onOpenWithdrawal}
          >
            {t('提现')}
          </Button>
        </div>
        <Button
          size='small'
          theme='borderless'
          type='tertiary'
          aria-expanded={expanded}
          onClick={() => setExpanded(!expanded)}
          icon={
            <ChevronDown
              size={14}
              style={{ transform: expanded ? 'rotate(180deg)' : undefined }}
            />
          }
        >
          {t('奖励说明')}
        </Button>
      </div>
      <div className='wallet-input-row'>
        <Input
          readonly
          aria-label={t('邀请链接')}
          prefix={t('邀请链接')}
          value={affLink}
        />
        <Button
          disabled={!affLink}
          onClick={copyLink}
          icon={copied ? <Check size={14} /> : <Copy size={14} />}
        >
          {copied ? t('已复制') : t('复制')}
        </Button>
      </div>
      <div className='wallet-input-row'>
        <Input
          aria-label={t('专属邀请码')}
          prefix={t('专属邀请码')}
          value={newCode}
          onChange={setNewCode}
          placeholder={
            affCode
              ? t('当前') + ': ' + affCode
              : t('4-32位字母数字，好记好分享')
          }
        />
        <Button
          loading={savingCode}
          disabled={!newCode || newCode === affCode}
          onClick={save}
        >
          {t('保存')}
        </Button>
      </div>
      <div
        className='wallet-rules'
        data-open={expanded}
        aria-hidden={!expanded}
      >
        <div>
          <ul>
            <li>{t('邀请好友注册，好友充值后您可获得相应奖励')}</li>
            <li>{t('通过划转功能将奖励额度转入到您的账户余额中')}</li>
            <li>{t('也可以提交提现申请，管理员审核后通过支付宝转账')}</li>
            <li>{t('邀请的好友越多，获得的奖励越多')}</li>
          </ul>
        </div>
      </div>
      <InvitePromotionModal
        visible={promotionVisible}
        onCancel={() => setPromotionVisible(false)}
        affLink={affLink}
      />
    </section>
  );
};
export default InvitationCard;
