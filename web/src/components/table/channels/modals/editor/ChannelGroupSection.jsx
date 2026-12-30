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
import { Button, Card, Form, Select, Tag } from '@douyinfe/semi-ui';
import { IconUser } from '@douyinfe/semi-icons';
import { selectFilter } from '../../../../../helpers';
import { filterChannelGroup } from '../../channelModelGroups';
import { normalizeChannelGroups } from '../channelFormUtils';

export function ChannelGroupPicker({
  catalog,
  selected,
  handleInputChange,
  placeholder,
  t,
}) {
  const [vendor, setVendor] = useState('');
  const {
    options,
    pickerVendorOptions,
    pickerByVendor,
    loading,
    error,
    reload,
  } = catalog;
  const filter = pickerByVendor.get(vendor);
  const values = normalizeChannelGroups(selected);
  const visible = new Set((filter || options).map((option) => option.value));
  // A vendor is just a view. Keep selections outside it, including old
  // groups that have since been removed from system settings.
  const hidden = values.filter((name) => !visible.has(name));

  return (
    <Form.Slot label={t('分组')}>
      <div className='channel-editor-group-picker flex flex-col gap-2 w-full'>
        {error && (
          <Button type='warning' onClick={reload}>
            {t('加载失败，请重试')}
          </Button>
        )}
        <Select
          value={filter ? vendor : undefined}
          placeholder={t('全部厂商')}
          optionList={pickerVendorOptions}
          filter={selectFilter}
          onSelect={setVendor}
          onClear={() => setVendor('')}
          showClear
          style={{ width: '100%' }}
        />
        <Select
          value={values.filter((name) => visible.has(name))}
          placeholder={placeholder || t('请选择分组')}
          multiple
          loading={loading}
          allowAdditions={!filter}
          additionLabel={t('请在系统设置页面编辑分组倍率以添加新的分组：')}
          optionList={filter || options}
          filter={filterChannelGroup}
          onChange={(next) => {
            const keep = values.filter(
              (name) => !visible.has(name) || next.includes(name),
            );
            handleInputChange(
              'groups',
              normalizeChannelGroups([...keep, ...next]),
            );
          }}
          style={{ width: '100%' }}
        />
        {hidden.length > 0 && (
          <div className='flex flex-wrap gap-1'>
            {hidden.map((name) => (
              <Tag
                key={name}
                closable
                onClose={() =>
                  handleInputChange(
                    'groups',
                    values.filter((value) => value !== name),
                  )
                }
              >
                {name}
              </Tag>
            ))}
          </div>
        )}
      </div>
    </Form.Slot>
  );
}

export default function ChannelGroupSection(props) {
  return (
    <Card className='channel-editor-card channel-editor-group-section mb-6'>
      <div className='channel-editor-section-head'>
        <span className='channel-editor-section-icon'>
          <IconUser size={16} />
        </span>
        <span className='text-lg font-medium'>{props.t('分组与路由')}</span>
      </div>
      <ChannelGroupPicker {...props} />
    </Card>
  );
}
