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

import React, { useEffect, useState } from 'react';
import { Banner } from '@douyinfe/semi-ui';
import { useTranslation } from 'react-i18next';
import { API } from '../../helpers/apiCore';
import { retirementChanged } from '../../hooks/common/useRetirementCount';

export default function RetirementNotices({ userId }) {
  const { t } = useTranslation();
  const [items, setItems] = useState([]);
  useEffect(() => {
    if (!userId) return;
    let active;
    const load = async () => {
      if (document.hidden) return;
      active?.abort();
      const request = new AbortController();
      active = request;
      try {
        const { data } = await API.get('/api/user/retirement_notices', {
          headers: { 'New-API-User': userId },
          disableDuplicate: true,
          skipGlobalLoading: true,
          skipErrorHandler: true,
          signal: request.signal,
        });
        if (!request.signal.aborted && data.success) setItems(data.data);
      } catch {
        /* Optional notices do not block the console. */
      }
    };
    load();
    const timer = setInterval(load, 3600000);
    window.addEventListener(retirementChanged, load);
    document.addEventListener('visibilitychange', load);
    return () => {
      clearInterval(timer);
      active?.abort();
      window.removeEventListener(retirementChanged, load);
      document.removeEventListener('visibilitychange', load);
    };
  }, [userId]);
  return items.map((r) => {
    const key = `retirement:${userId}:${r.model_name}:${r.effective_at}:${r.final}`;
    if (localStorage.getItem(key) || r.effective_at <= Date.now() / 1000)
      return null;
    return (
      <Banner
        key={key}
        type='warning'
        description={`${t('即将下架')} · ${r.model_name} · ${new Date(r.effective_at * 1000).toLocaleString()}`}
        onClose={() => localStorage.setItem(key, '1')}
      />
    );
  });
}
