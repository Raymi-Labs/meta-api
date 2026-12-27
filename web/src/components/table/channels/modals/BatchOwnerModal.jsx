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
import { Modal, Select, Typography } from '@douyinfe/semi-ui';

const BatchOwnerModal = ({
  showBatchSetOwner,
  setShowBatchSetOwner,
  batchSetChannelOwner,
  batchSetOwnerValue,
  setBatchSetOwnerValue,
  ownerOptions,
  selectedChannels,
  t,
}) => {
  const optionList = [
    {
      label: t('未指派（仅全站管理员可见）'),
      value: 0,
    },
    ...(ownerOptions || [])
      .filter((item) => item.assignable)
      .map((item) => ({
        label:
          item.display_name && item.display_name !== item.username
            ? `${item.username} (${item.display_name})`
            : item.username,
        value: item.id,
      })),
  ];

  return (
    <Modal
      title={t('批量指派归属人')}
      visible={showBatchSetOwner}
      onOk={batchSetChannelOwner}
      okButtonProps={{
        disabled: batchSetOwnerValue == null || selectedChannels.length === 0,
      }}
      onCancel={() => setShowBatchSetOwner(false)}
      maskClosable={false}
      centered={true}
      size='small'
      className='!rounded-lg'
    >
      <div className='mb-3'>
        <Typography.Text>
          {t('请选择新的渠道归属人。可执行的操作由其角色权限决定。')}
        </Typography.Text>
      </div>
      <Select
        style={{ width: '100%' }}
        filter
        placeholder={t('请选择归属人')}
        value={batchSetOwnerValue}
        optionList={optionList}
        onChange={(value) => setBatchSetOwnerValue(value)}
      />
      <div className='mt-4'>
        <Typography.Text type='secondary'>
          {t('已选择 ${count} 个渠道').replace(
            '${count}',
            selectedChannels.length,
          )}
        </Typography.Text>
      </div>
    </Modal>
  );
};

export default BatchOwnerModal;
