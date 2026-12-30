import { useCallback, useContext, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { UserContext } from '../../context/User';
import { API } from '../../helpers/apiCore';
import { channelGroupCatalog } from '../../components/table/channels/channelModelGroups';

const empty = channelGroupCatalog([]);

// The page and its editors share one snapshot. Opening an editor refreshes
// the shared snapshot so newly created groups appear without reloading the
// page. Standalone editors fetch their own when opened. Never reuse a
// previous account's response.
export function useChannelGroupCatalog({ shared, enabled = true } = {}) {
  const { t } = useTranslation();
  const userId = useContext(UserContext)?.[0]?.user?.id;
  const [state, setState] = useState(null);
  const sequence = useRef(0);
  const wasSharedEnabled = useRef(false);
  const other = t('其他');
  const reload = useCallback(async () => {
    const request = ++sequence.current;
    setState((old) => ({
      userId,
      data: old?.userId === userId ? old?.data : empty,
      loading: true,
    }));
    try {
      const res = await API.get('/api/group/', {
        params: { with_models: true },
        disableDuplicate: true,
        skipErrorHandler: true,
      });
      if (request !== sequence.current) return;
      if (!res?.data?.success) throw new Error('Group catalog unavailable');
      setState({ userId, data: channelGroupCatalog(res.data.data, other) });
    } catch {
      if (request === sequence.current)
        setState({ userId, data: empty, error: true });
    }
  }, [userId, other]);
  const sharedReload = shared?.reload;
  const local = enabled && !shared;
  useEffect(() => {
    if (local) reload();
    return () => {
      sequence.current++;
    };
  }, [local, reload]);
  useEffect(() => {
    const active = Boolean(enabled && sharedReload);
    if (active && !wasSharedEnabled.current) {
      sharedReload();
    }
    wasSharedEnabled.current = active;
  }, [enabled, sharedReload]);
  if (shared) return shared;
  const current = state?.userId === userId ? state : null;
  return {
    ...(current?.data || empty),
    loading: !current || !!current.loading,
    error: !!current?.error,
    reload,
  };
}
