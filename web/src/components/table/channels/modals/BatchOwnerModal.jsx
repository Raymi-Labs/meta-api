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
  ownerTargets,
  setOwnerTargets,
  assigningOwner,
  canManageAll,
  batchSetChannelOwner,
  batchSetOwnerValue,
  setBatchSetOwnerValue,
  ownerOptions,
  t,
}) => {
  if (!canManageAll || !ownerTargets.length) return null;
  const single = ownerTargets.length === 1 ? ownerTargets[0] : null;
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
      title={single ? t('指派归属人') : t('批量指派归属人')}
      visible
      confirmLoading={assigningOwner}
      onOk={batchSetChannelOwner}
      okButtonProps={{
        disabled: batchSetOwnerValue == null || assigningOwner,
      }}
      onCancel={() => !assigningOwner && setOwnerTargets([])}
      maskClosable={false}
      centered={true}
      width={'min(448px, 95vw)'}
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
        disabled={assigningOwner}
        placeholder={t('请选择归属人')}
        value={batchSetOwnerValue}
        optionList={optionList}
        onChange={(value) => setBatchSetOwnerValue(value)}
      />
      <div className='mt-4'>
        <Typography.Text type='secondary'>
          {single
            ? `#${single.id} · ${single.name}`
            : t('已选择 ${count} 个渠道').replace(
                '${count}',
                ownerTargets.length,
              )}
        </Typography.Text>
      </div>
    </Modal>
  );
};

export default BatchOwnerModal;
