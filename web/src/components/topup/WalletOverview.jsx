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
import { Button, Skeleton } from '@douyinfe/semi-ui';
import { Activity, TrendingUp, Wallet } from 'lucide-react';
import { renderQuota } from '../../helpers';

import { formatInteger } from './walletFormat';

export default function WalletOverview({ user, loading, error, onRefresh, t }) {
  const quota = (value) =>
    typeof value === 'number' && Number.isFinite(value)
      ? renderQuota(value, 2, { groupThousands: true })
      : '—';
  const stats = [
    { label: '当前余额', value: quota(user?.quota), Icon: Wallet },
    { label: '历史消耗', value: quota(user?.used_quota), Icon: TrendingUp },
    {
      label: '请求次数',
      value: formatInteger(user?.request_count),
      Icon: Activity,
    },
  ];
  return (
    <section aria-label={t('账户统计')}>
      <div className='wallet-statistics'>
        {stats.map(({ label, value, Icon }) => (
          <div
            className='wallet-panel wallet-stat'
            key={label}
            aria-busy={loading}
          >
            <div>
              {t(label)}
              <Icon size={17} aria-hidden />
            </div>
            {loading ? (
              <Skeleton.Title active style={{ width: 110, height: 30 }} />
            ) : (
              <strong>{error ? '—' : value}</strong>
            )}
          </div>
        ))}
      </div>
      {error && (
        <div className='wallet-pending' role='alert'>
          {t('加载失败，请重试')}
          <Button size='small' onClick={onRefresh}>
            {t('重试')}
          </Button>
        </div>
      )}
    </section>
  );
}
