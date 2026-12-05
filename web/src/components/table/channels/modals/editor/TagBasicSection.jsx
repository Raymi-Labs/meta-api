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
import { Banner, Card, Form, Space } from '@douyinfe/semi-ui';
import { IconBookmark } from '@douyinfe/semi-icons';

export default function TagBasicSection({
  Text,
  clearBaseURL,
  handleInputChange,
  t,
}) {
  return (
    <Card className='channel-editor-card mb-6'>
      {/* Header: Tag Info */}
      <div className='channel-editor-section-head mb-2'>
        <span className='channel-editor-section-icon'>
          <IconBookmark size={16} />
        </span>
        <div>
          <Text className='text-lg font-medium'>{t('标签信息')}</Text>
          <div className='channel-editor-section-description'>
            {t('标签的基本配置')}
          </div>
        </div>
      </div>

      <Banner
        type='warning'
        description={t('所有编辑均为覆盖操作，留空则不更改')}
        className='!rounded-lg mb-4'
      />

      <div className='space-y-4'>
        <Form.Input
          field='new_tag'
          label={t('标签名称')}
          placeholder={t('请输入新标签，留空则解散标签')}
          onChange={(value) => handleInputChange('new_tag', value)}
        />

        <Form.Select
          field='auto_ban'
          label={t('是否自动禁用')}
          placeholder={t('不更改')}
          optionList={[
            { label: t('开启'), value: '1' },
            { label: t('关闭'), value: '0' },
          ]}
          onChange={(value) => handleInputChange('auto_ban', value)}
          extraText={t(
            '设置后会批量修改该标签下所有渠道的自动禁用开关，留空则不更改',
          )}
        />

        <Form.Input
          field='base_url'
          label={t('API地址')}
          placeholder={t('请输入 API 地址，留空则不更改')}
          onChange={(value) => handleInputChange('base_url', value)}
          extraText={
            <Space>
              <Text type='tertiary' size='small'>
                {t('设置后会批量修改该标签下所有渠道的 API 地址')}
              </Text>
              <Text
                className='!text-semi-color-primary cursor-pointer'
                onClick={clearBaseURL}
              >
                {t('清空API地址')}
              </Text>
              <Text
                className='!text-semi-color-primary cursor-pointer'
                onClick={() => handleInputChange('base_url', null)}
              >
                {t('不更改')}
              </Text>
            </Space>
          }
        />
      </div>
    </Card>
  );
}
