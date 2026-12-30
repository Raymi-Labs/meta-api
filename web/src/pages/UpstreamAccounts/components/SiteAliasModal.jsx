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
import {
  Button,
  Input,
  Modal,
  Popconfirm,
  Select,
  Typography,
} from '@douyinfe/semi-ui';
import { ArrowRight, Link2Off } from 'lucide-react';

const SiteAliasModal = ({
  initialHost,
  sites,
  aliases,
  busy,
  canManage,
  onChange,
  onClose,
  t,
}) => {
  const [host, setHost] = useState(initialHost);
  const [target, setTarget] = useState();
  const options = Object.keys(sites)
    .sort()
    .map((value) => ({
      value,
      label: [value, ...sites[value]].filter(Boolean).join(' · '),
    }));
  const links = Object.entries(aliases).sort(([a], [b]) => a.localeCompare(b));
  const add = async () => {
    if (await onChange(host, target)) {
      if (initialHost) {
        onClose();
      } else {
        setHost('');
        setTarget(undefined);
      }
    }
  };

  return (
    <Modal
      visible
      title={t('站点别名')}
      onCancel={onClose}
      footer={null}
      width={560}
      style={{ maxWidth: 'calc(100vw - 32px)' }}
    >
      <div
        className='max-h-[68vh] space-y-4 overflow-y-auto py-1'
        data-testid='site-alias-modal'
      >
        <Typography.Text type='tertiary' size='small'>
          {t('别名仅用于识别已配置的站点，不改变渠道请求或监控地址。')}
        </Typography.Text>
        {canManage && options.length > 0 ? (
          <div className='space-y-3'>
            <label className='block'>
              <span className='mb-1.5 block text-sm font-medium'>
                {t('别名地址')}
              </span>
              <Input
                value={host}
                placeholder='https://api.example.com · 192.0.2.10:8080'
                disabled={busy}
                onChange={setHost}
                data-testid='site-alias-host'
              />
            </label>
            <div>
              <div className='mb-1.5 text-sm font-medium'>
                {t('已监控站点')}
              </div>
              <Select
                value={target}
                onChange={setTarget}
                optionList={options}
                filter
                disabled={busy}
                placeholder={t('搜索域名或账户名称')}
                aria-label={t('已监控站点')}
                style={{ width: '100%' }}
                data-testid='site-alias-target'
              />
            </div>
            <div className='flex justify-end'>
              <Button
                theme='solid'
                disabled={
                  busy ||
                  !host.trim() ||
                  !target ||
                  !Object.hasOwn(sites, target)
                }
                onClick={add}
                data-testid='site-alias-save'
              >
                {t('关联站点')}
              </Button>
            </div>
          </div>
        ) : null}
        {links.length > 0 ? (
          <div className='divide-y divide-semi-color-border border-t border-semi-color-border'>
            {links.map(([alias, site]) => (
              <div
                key={alias}
                className='flex items-center justify-between gap-2 py-3'
                data-site-alias={alias}
              >
                <div className='flex min-w-0 flex-1 flex-wrap items-center gap-1.5 text-sm'>
                  <span className='break-all font-mono'>{alias}</span>
                  <ArrowRight
                    size={14}
                    className='shrink-0 text-semi-color-text-2'
                  />
                  <span className='break-all font-medium'>{site}</span>
                  {!Object.hasOwn(sites, site) ? (
                    <Typography.Text type='warning' size='small'>
                      {t('目标站点已无监控')}
                    </Typography.Text>
                  ) : null}
                </div>
                {canManage ? (
                  <Popconfirm
                    title={t('确认解除关联？')}
                    content={<span className='break-all'>{alias}</span>}
                    onConfirm={() => onChange(alias, site, true)}
                  >
                    <Button
                      type='tertiary'
                      size='small'
                      disabled={busy}
                      icon={<Link2Off size={14} />}
                      data-unlink-alias={alias}
                    >
                      {t('解除关联')}
                    </Button>
                  </Popconfirm>
                ) : null}
              </div>
            ))}
          </div>
        ) : null}
      </div>
    </Modal>
  );
};

export default SiteAliasModal;
