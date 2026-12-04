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
import { Card, Form, Select, Space } from '@douyinfe/semi-ui';
import { IconUser } from '@douyinfe/semi-icons';
import { renderGroupOption, selectFilter } from '../../../../../helpers';
import { resolveTokenGroupVendor } from '../../../tokens/tokenGroupUtils';

export default function ChannelGroupSection({
  groupVendor,
  groupVendorOptions,
  handleInputChange,
  renderGroupOption,
  resolveTokenGroupVendor,
  selectFilter,
  selectedGroupValues,
  setGroupVendor,
  t,
  visibleGroupOptions,
  visibleSelectedGroupValues,
}) {
  return (
    <Card className='channel-editor-card channel-editor-group-section mb-6'>
      <div className='channel-editor-section-heading'>
        <span className='channel-editor-section-icon'>
          <IconUser size={16} />
        </span>
        <span className='text-lg font-medium'>{t('分组与路由')}</span>
      </div>
      <Form.Slot label={t('分组')}>
        <Space vertical align='start' spacing='tight' style={{ width: '100%' }}>
          <Select
            value={groupVendor}
            placeholder={t('先选择供应商')}
            optionList={groupVendorOptions}
            filter={selectFilter}
            onChange={setGroupVendor}
            style={{ width: '100%' }}
          />
          <Select
            value={visibleSelectedGroupValues}
            placeholder={
              groupVendor ? t('请选择该供应商下的分组') : t('先选择供应商')
            }
            multiple
            disabled={!groupVendor}
            allowAdditions
            additionLabel={t('请在系统设置页面编辑分组倍率以添加新的分组：')}
            optionList={visibleGroupOptions}
            filter={selectFilter}
            renderOptionItem={renderGroupOption}
            onChange={(value) => {
              const hiddenGroups = selectedGroupValues.filter(
                (group) => resolveTokenGroupVendor(group) !== groupVendor,
              );
              handleInputChange('groups', [...hiddenGroups, ...value]);
            }}
            style={{ width: '100%' }}
          />
        </Space>
      </Form.Slot>
    </Card>
  );
}
