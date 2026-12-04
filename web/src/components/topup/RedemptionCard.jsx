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
import { Button, Input } from '@douyinfe/semi-ui';
import { Gift } from 'lucide-react';
import { renderQuota } from '../../helpers';

export default function RedemptionCard({
  t,
  user,
  unavailable,
  code,
  onCodeChange,
  onRedeem,
  submitting,
  topUpLink,
  openTopUpLink,
  onCreate,
}) {
  const known = !unavailable && Number.isFinite(user?.transferable_quota);
  return (
    <section className='wallet-panel'>
      <header className='wallet-heading'>
        <h2>
          <Gift size={17} />
          {t('兑换码充值')}
        </h2>
        {topUpLink && (
          <Button size='small' onClick={openTopUpLink}>
            {t('购买兑换码')}
          </Button>
        )}
      </header>
      <form
        className='wallet-input-row'
        onSubmit={(event) => {
          event.preventDefault();
          onRedeem();
        }}
      >
        <Input
          aria-label={t('请输入兑换码')}
          placeholder={t('请输入兑换码')}
          value={code}
          onChange={onCodeChange}
          showClear
        />
        <Button
          htmlType='submit'
          theme='solid'
          type='primary'
          loading={submitting}
        >
          {t('立即兑换')}
        </Button>
      </form>
      <div className='wallet-create-redemption'>
        <div>
          <p>{t('将可转赠额度生成兑换码，赠送给其他用户')}</p>
          <small>
            {t('可创建兑换码额度')}:{' '}
            {known
              ? renderQuota(user.transferable_quota, 2, {
                  groupThousands: true,
                })
              : '—'}
          </small>
        </div>
        <Button
          disabled={!known || !Number.isFinite(user?.quota)}
          onClick={onCreate}
        >
          {t('创建兑换码')}
        </Button>
      </div>
    </section>
  );
}
