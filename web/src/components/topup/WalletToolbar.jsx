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
import { Button } from '@douyinfe/semi-ui';
import { RefreshCw, Receipt } from 'lucide-react';
import WalletAutoTopup from './WalletAutoTopup';

export default function WalletToolbar({
  t,
  enableStripeTopUp,
  balanceLoading,
  refreshWallet,
  openHistoryTab,
}) {
  return (
    <header className='wallet-page-toolbar'>
      <h1>{t('钱包管理')}</h1>
      <div className='wallet-actions'>
        <WalletAutoTopup t={t} enabled={enableStripeTopUp} />
        <Button onClick={() => openHistoryTab('invoices')}>
          {t('申请发票')}
        </Button>
        <Button
          icon={<Receipt size={15} />}
          onClick={() => openHistoryTab('records')}
        >
          {t('账单')}
        </Button>
        <Button
          className='wallet-refresh'
          icon={<RefreshCw size={15} />}
          loading={balanceLoading}
          onClick={refreshWallet}
          aria-label={t('刷新')}
          title={t('刷新')}
        />
      </div>
    </header>
  );
}
