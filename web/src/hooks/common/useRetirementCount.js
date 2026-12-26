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

import { useContext, useEffect, useState } from 'react';
import { UserContext } from '../../context/User';
import { API } from '../../helpers/apiCore';
import {
  ADMIN_MODULE_PERMISSIONS,
  hasAnyAdminPerm,
} from '../../helpers/adminPermissions';
import { getStoredUser } from '../../helpers/storage';

export const retirementPath = '/api/models/retirements';
export const retirementChanged = 'model-retirement-changed';

export function useRetirementCount() {
  const [state] = useContext(UserContext);
  const user = state?.user || getStoredUser();
  const id = hasAnyAdminPerm(ADMIN_MODULE_PERMISSIONS.models, user) && user?.id;
  const [badge, setBadge] = useState(null);
  useEffect(() => {
    if (!id) return;
    let sequence = 0;
    const refresh = async (event) => {
      const seq = ++sequence;
      if (event?.detail?.userId === id) {
        setBadge({ id, count: event.detail.count });
        return;
      }
      if (document.hidden) return;
      try {
        const { data } = await API.get(`${retirementPath}/pending`, {
          skipGlobalLoading: true,
          skipErrorHandler: true,
          params: { viewer: id },
        });
        if (seq === sequence)
          setBadge({ id, count: data.success ? data.data : 0 });
      } catch {
        if (seq === sequence) setBadge(null);
      }
    };
    refresh();
    const timer = setInterval(refresh, 60000);
    window.addEventListener(retirementChanged, refresh);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      sequence++;
      clearInterval(timer);
      window.removeEventListener(retirementChanged, refresh);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [id]);
  return badge?.id === id ? badge.count : 0;
}
