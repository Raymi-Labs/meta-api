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

import React, { useState } from 'react';
import { createRoot } from 'react-dom/client';
import { LocaleProvider } from '@douyinfe/semi-ui';
import zh from '@douyinfe/semi-ui/lib/es/locale/source/zh_CN';
import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';
import AddUserModal from '../../src/components/table/users/modals/AddUserModal';
import EditUserModal from '../../src/components/table/users/modals/EditUserModal';
import EditRedemptionModal from '../../src/components/table/redemptions/modals/EditRedemptionModal';
import AddEditSubscriptionModal from '../../src/components/table/subscriptions/modals/AddEditSubscriptionModal';
import EditModelModal from '../../src/components/table/models/modals/EditModelModal';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '../../src/index.css';

localStorage.setItem('quota_per_unit', '500000');

i18n.use(initReactI18next).init({
  lng: 'zh',
  resources: { zh: { translation: {} } },
  interpolation: { escapeValue: false },
});
const plan = {
  id: 7,
  title: '团队月度套餐',
  subtitle: '团队工作区',
  price_amount: 19,
  duration_unit: 'month',
  duration_value: 1,
  total_amount: 500000,
};
const drawers = {
  'add-user': '添加用户',
  'edit-user': '编辑用户',
  redemption: '兑换码',
  subscription: '订阅套餐',
  model: '模型',
};

function App() {
  const [target, setTarget] = useState(null);
  const [record, setRecord] = useState(1);
  const close = () => setTarget(null);
  const shared = { handleClose: close, refresh: () => {} };
  return (
    <LocaleProvider locale={zh}>
      <nav hidden={!!target}>
        {Object.entries(drawers).map(([key, label]) => (
          <button
            key={key}
            id={`open-${key}`}
            onClick={() => {
              setRecord(1);
              setTarget(key);
            }}
          >
            {label}
          </button>
        ))}
      </nav>
      {target === 'model' || target === 'redemption' ? (
        <button hidden id='next-record' onClick={() => setRecord(2)}>
          B
        </button>
      ) : null}
      {target === 'add-user' && <AddUserModal {...shared} visible />}
      {target === 'edit-user' && (
        <EditUserModal {...shared} visible editingUser={{ id: 1 }} />
      )}
      {target === 'subscription' && (
        <AddEditSubscriptionModal
          {...shared}
          visible
          editingPlan={{ plan }}
          placement='right'
          t={i18n.t.bind(i18n)}
        />
      )}
      {target === 'redemption' && (
        <EditRedemptionModal
          {...shared}
          visiable
          editingRedemption={{ id: record }}
        />
      )}
      {target === 'model' && (
        <EditModelModal {...shared} visiable editingModel={{ id: record }} />
      )}
    </LocaleProvider>
  );
}

createRoot(document.getElementById('root')).render(<App />);
