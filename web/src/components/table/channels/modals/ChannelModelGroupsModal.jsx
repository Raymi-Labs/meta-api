import React, { useMemo, useState } from 'react';
import {
  Button,
  Empty,
  Input,
  Modal,
  Select,
  Spin,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { IconSearch } from '@douyinfe/semi-icons';
import { searchChannelModelGroups } from '../channelModelGroups';
import { selectFilter } from '../../../../helpers';

export default function ChannelModelGroupsModal({
  catalog,
  onClose,
  onPick,
  t,
}) {
  const [search, setSearch] = useState('');
  const [vendor, setVendor] = useState('');
  const { rows, vendorOptions, loading, error, reload } = catalog;
  const results = useMemo(
    () => searchChannelModelGroups(rows, vendor, search),
    [rows, vendor, search],
  );
  return (
    <Modal
      visible
      title={t('模型分组')}
      onCancel={onClose}
      footer={null}
      width={'min(760px, 95vw)'}
      centered
    >
      <div className='mb-3 flex flex-col gap-2 sm:flex-row'>
        <Select
          className='w-full sm:w-48'
          placeholder={t('全部厂商')}
          optionList={vendorOptions}
          value={vendor || undefined}
          onChange={setVendor}
          filter={selectFilter}
          showClear
        />
        <Input
          className='flex-1'
          prefix={<IconSearch />}
          placeholder={t('搜索厂商、模型或分组')}
          value={search}
          onChange={setSearch}
          showClear
        />
      </div>
      <Typography.Text type='tertiary' size='small'>
        {t('点击分组可筛选你有权查看的渠道。')}
      </Typography.Text>
      <div className='mt-2 overflow-y-auto' style={{ maxHeight: '58vh' }}>
        {loading ? (
          <div className='p-6 text-center'>
            <Spin />
          </div>
        ) : error ? (
          <Empty description={t('加载失败')}>
            <Button onClick={reload}>{t('重试')}</Button>
          </Empty>
        ) : results.length === 0 ? (
          <Empty description={t('搜索无结果')} />
        ) : (
          results.map(({ vendor, group, models }) => (
            <div
              key={JSON.stringify([vendor, group])}
              className='flex flex-col gap-2 border-t border-solid border-[var(--semi-color-border)] py-3 sm:flex-row sm:gap-4'
            >
              <div className='flex flex-wrap items-start gap-2 sm:w-48 sm:shrink-0 sm:flex-col'>
                <Typography.Text strong>{vendor}</Typography.Text>
                <Button
                  size='small'
                  theme='light'
                  className='max-w-full'
                  onClick={() => onPick(vendor, group)}
                >
                  <span className='truncate' title={group}>
                    {group}
                  </span>
                </Button>
              </div>
              <div className='flex min-w-0 flex-wrap content-start gap-1'>
                {models.map((name) => (
                  <Tag key={name} className='max-w-full' title={name}>
                    {name}
                  </Tag>
                ))}
              </div>
            </div>
          ))
        )}
      </div>
    </Modal>
  );
}
