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
import { Button, Checkbox, Modal, Radio, RadioGroup } from '@douyinfe/semi-ui';

// 只保存未确认的修改；关闭/取消时丢弃，重新打开读取当前角色的已保存值。
export default function LogColumnSelector({
  columns,
  visibleColumns,
  setVisibleColumns,
  getDefaultColumnVisibility,
  showColumnSelector,
  setShowColumnSelector,
  billingDisplayMode,
  setBillingDisplayMode,
  t,
}) {
  const [pendingColumns, setDraft] = useState(null);
  const [pendingMode, setMode] = useState(null);
  const draft = pendingColumns ?? visibleColumns;
  const mode = pendingMode ?? billingDisplayMode;
  const close = () => {
    setShowColumnSelector(false);
    setDraft(null);
    setMode(null);
  };
  const all = columns.every(({ key }) => draft[key]);
  const any = columns.some(({ key }) => draft[key]);
  const isTokensDisplay =
    mode && localStorage.getItem('quota_display_type') === 'TOKENS';

  const apply = () => {
    const next = getDefaultColumnVisibility();
    for (const { key } of columns) next[key] = !!draft[key];
    setVisibleColumns(next);
    if (setBillingDisplayMode) setBillingDisplayMode(mode);
    close();
  };

  return (
    <Modal
      title={t('列设置')}
      visible={showColumnSelector}
      onCancel={close}
      footer={
        <div className='flex flex-wrap justify-end gap-y-2'>
          <Button onClick={() => setDraft(getDefaultColumnVisibility())}>
            {t('重置')}
          </Button>
          <Button onClick={close}>{t('取消')}</Button>
          <Button theme='solid' onClick={apply} disabled={!any}>
            {t('确定')}
          </Button>
        </div>
      }
    >
      {mode && (
        <div style={{ marginBottom: 16 }}>
          <div style={{ marginBottom: 8, fontWeight: 600 }}>
            {t('计费显示模式')}
          </div>
          <RadioGroup
            type='button'
            value={mode}
            onChange={(event) => setMode(event?.target?.value ?? event)}
          >
            <Radio value='price'>
              {isTokensDisplay ? t('价格模式') : t('价格模式（默认）')}
            </Radio>
            <Radio value='ratio'>
              {isTokensDisplay ? t('倍率模式（默认）') : t('倍率模式')}
            </Radio>
          </RadioGroup>
        </div>
      )}
      <div style={{ marginBottom: 20 }}>
        <Checkbox
          checked={all}
          indeterminate={any && !all}
          onChange={() =>
            setDraft(Object.fromEntries(columns.map(({ key }) => [key, !all])))
          }
        >
          {t('全选')}
        </Checkbox>
      </div>
      <div
        className='grid grid-cols-2 gap-4 max-h-96 overflow-y-auto rounded-lg p-4'
        style={{ border: '1px solid var(--semi-color-border)' }}
      >
        {columns.map(({ key, title }) => (
          <Checkbox
            key={key}
            checked={!!draft[key]}
            onChange={(e) => setDraft({ ...draft, [key]: e.target.checked })}
          >
            {title}
          </Checkbox>
        ))}
      </div>
    </Modal>
  );
}
