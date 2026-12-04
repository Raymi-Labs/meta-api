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
import { Card, Form } from '@douyinfe/semi-ui';
import { IconUser } from '@douyinfe/semi-icons';

export default function TagGroupsSection({
  setGroupsSettingsOpen,
  groupsSummary,
  groupsSettingsOpen,
  Text,
  groupOptions,
  handleInputChange,
  t,
}) {
  return (
    <Card className='channel-editor-card'>
      <details
        className='channel-editor-disclosure'
        open={groupsSettingsOpen}
        onToggle={(event) => setGroupsSettingsOpen(event.currentTarget.open)}
      >
        <summary className='channel-editor-disclosure-summary'>
          <span className='channel-editor-section-icon'>
            <IconUser size={16} />
          </span>
          <span className='channel-editor-disclosure-label'>
            {t('分组设置')}
            <span className='channel-editor-disclosure-description'>
              {t('用户分组配置')}
            </span>
          </span>
          <span className='channel-editor-disclosure-count'>
            {groupsSummary}
          </span>
        </summary>
        <div className='channel-editor-disclosure-content'>
          {/* Header: Group Settings */}

          <div className='space-y-4'>
            <Form.Select
              field='groups'
              label={t('分组')}
              placeholder={t('请选择可以使用该渠道的分组，留空则不更改')}
              multiple
              allowAdditions
              additionLabel={t('请在系统设置页面编辑分组倍率以添加新的分组：')}
              optionList={groupOptions}
              style={{ width: '100%' }}
              onChange={(value) => handleInputChange('groups', value)}
            />
          </div>
        </div>
      </details>
    </Card>
  );
}
