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

import { useLayoutEffect, useRef, useState } from 'react';
import { showError } from '../../../../../helpers';

// Semi Form can submit twice before React paints the disabled button.
// Keep the dialog on the same target until the write settles.
export function useChannelEditorSubmit({
  visible,
  target,
  loading,
  save,
  close,
}) {
  const pending = useRef(null);
  const [saving, setSaving] = useState(false);
  useLayoutEffect(() => {
    setSaving(false);
    return () => {
      pending.current = null;
    };
  }, [visible, target]);

  const submit = async (values) => {
    if (!visible || loading || pending.current) return;
    const attempt = {};
    const current = () => pending.current === attempt;
    pending.current = attempt;
    setSaving(true);
    try {
      await save(values, current);
    } catch (error) {
      if (current()) {
        showError(
          error.response?.status === 401
            ? error
            : error.response?.data?.message || error.message,
        );
      }
    } finally {
      if (current()) {
        pending.current = null;
        setSaving(false);
      }
    }
  };

  const cancel = () => {
    if (!pending.current) close();
  };
  return { submit, saving, cancel };
}
