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
import {
  Button,
  Empty,
  Modal,
  Popover,
  Space,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { EyeOff, Link2, Plus, RotateCcw } from 'lucide-react';
import UpstreamWebsiteLink from './UpstreamWebsiteLink';

const { Text, Title } = Typography;

const CHANNEL_STATUS_DOT = {
  1: 'bg-semi-color-success',
  3: 'bg-semi-color-warning',
};

export const UnconfiguredCandidateCard = ({
  candidate,
  canManage = false,
  canIgnore,
  discoveryBusy,
  ignoringHost,
  onConfigure,
  onIgnore,
  onLink,
  t,
}) => {
  const displayName = candidate.suggested_name || candidate.host;
  const channels = Array.isArray(candidate.channels) ? candidate.channels : [];
  const previewChannels = channels.slice(0, 3);
  const extraCount = Math.max(0, channels.length - previewChannels.length);
  const channelUrls = Array.isArray(candidate.channel_urls)
    ? candidate.channel_urls
    : [];

  const allChannelsContent = (
    <div className='max-h-[60vh] w-80 max-w-[calc(100vw-48px)] space-y-2.5 overflow-y-auto p-3'>
      <Text strong size='small' className='block'>
        {t('关联渠道 ({{count}})', { count: channels.length })}
      </Text>
      <div className='max-h-56 space-y-1.5 overflow-y-auto'>
        {channels.map((ch) => (
          <div
            key={ch.id}
            className='rounded-lg border border-semi-color-border bg-semi-color-fill-0 px-2.5 py-1.5 text-xs'
          >
            <div className='flex items-center justify-between gap-2'>
              <span className='flex min-w-0 items-center gap-1.5 font-medium text-semi-color-text-0'>
                <span
                  className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                    CHANNEL_STATUS_DOT[ch.status] || 'bg-semi-color-text-3'
                  }`}
                />
                <span className='truncate'>{ch.name || `#${ch.id}`}</span>
              </span>
              <Tag size='small' color='grey'>
                {ch.type_name || `#${ch.type}`}
              </Tag>
            </div>
            <div className='mt-1 truncate font-mono text-[11px] text-semi-color-text-2'>
              {ch.base_url}
            </div>
          </div>
        ))}
      </div>
      {channelUrls.length > 0 ? (
        <div className='border-t border-semi-color-border pt-2'>
          <Text type='tertiary' size='small' className='mb-1 block'>
            {t('原始渠道地址')}
          </Text>
          <div className='space-y-0.5 font-mono text-[11px] text-semi-color-text-2'>
            {channelUrls.map((url) => (
              <div key={url} className='break-all'>
                {url}
              </div>
            ))}
          </div>
        </div>
      ) : null}
    </div>
  );

  return (
    <div
      className='flex min-w-0 flex-col justify-between rounded-xl border border-dashed border-l-4 border-semi-color-border bg-semi-color-bg-1 transition-colors'
      style={{
        borderLeftStyle: 'solid',
        borderLeftColor: candidate.has_active_channel
          ? 'var(--semi-color-primary)'
          : 'var(--semi-color-text-2)',
      }}
      data-unconfigured-card={candidate.host}
      data-unconfigured-name={displayName}
    >
      <div>
        <div className='flex flex-wrap items-start justify-between gap-x-3 gap-y-2 px-4 pt-3 pb-2'>
          <div className='min-w-[12rem] flex-1'>
            <div className='flex min-w-0 flex-wrap items-center gap-2'>
              <UpstreamWebsiteLink
                url={candidate.base_url || candidate.host}
                t={t}
              >
                <Title
                  heading={6}
                  ellipsis
                  style={{ margin: 0, maxWidth: '100%', color: 'inherit' }}
                >
                  {displayName}
                </Title>
              </UpstreamWebsiteLink>
              <Tag color='grey' size='small'>
                {t('未配置')}
              </Tag>
              <Tag
                color={candidate.has_active_channel ? 'blue' : 'grey'}
                size='small'
              >
                {t('{{count}} 个渠道', { count: candidate.channel_count || 0 })}
              </Tag>
              {candidate.has_active_channel === false ? (
                <Tag color='grey' size='small'>
                  {t('仅已停用')}
                </Tag>
              ) : null}
            </div>
            <Text
              type='tertiary'
              size='small'
              className='mt-1 block truncate font-mono'
            >
              {candidate.base_url}
            </Text>
          </div>
        </div>

        <div className='px-4 pb-3'>
          <div className='rounded-xl border border-semi-color-border bg-semi-color-fill-0 p-3'>
            <div className='flex flex-wrap items-center gap-x-3 gap-y-1 text-xs'>
              <span className='font-medium text-semi-color-success'>
                {t('启用 {{count}}', {
                  count: candidate.enabled_channel_count || 0,
                })}
              </span>
              {(candidate.auto_disabled_channel_count || 0) > 0 ? (
                <span className='font-medium text-semi-color-warning'>
                  {t('自动停用 {{count}}', {
                    count: candidate.auto_disabled_channel_count,
                  })}
                </span>
              ) : null}
              {(candidate.disabled_channel_count || 0) > 0 ? (
                <span className='text-semi-color-text-2'>
                  {t('已停用 {{count}}', {
                    count: candidate.disabled_channel_count,
                  })}
                </span>
              ) : null}
            </div>

            {previewChannels.length > 0 ? (
              <div className='mt-2 space-y-1.5'>
                {previewChannels.map((ch) => (
                  <div
                    key={ch.id}
                    className='flex items-center justify-between gap-2 text-xs'
                  >
                    <span className='flex min-w-0 items-center gap-1.5 text-semi-color-text-0'>
                      <span
                        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                          CHANNEL_STATUS_DOT[ch.status] ||
                          'bg-semi-color-text-3'
                        }`}
                      />
                      <span className='truncate'>{ch.name || `#${ch.id}`}</span>
                    </span>
                    <span className='max-w-[60%] truncate text-semi-color-text-2'>
                      {ch.type_name || `#${ch.type}`}
                      {ch.tag ? ` · ${ch.tag}` : ''}
                    </span>
                  </div>
                ))}
                <Popover
                  content={allChannelsContent}
                  trigger='click'
                  position='bottomLeft'
                  showArrow={false}
                >
                  <button
                    type='button'
                    className='mt-1 inline-flex cursor-pointer items-center border-0 bg-transparent p-0 text-xs font-medium text-semi-color-primary hover:underline'
                  >
                    {extraCount > 0
                      ? t('更多渠道') + ` (+${extraCount})`
                      : t('关联渠道 ({{count}})', {
                          count: channels.length,
                        })}
                  </button>
                </Popover>
              </div>
            ) : null}
          </div>
        </div>
      </div>

      {canManage ? (
        <div className='flex flex-wrap items-center justify-end gap-2 border-t border-semi-color-border px-4 py-2.5'>
          {canIgnore ? (
            <Button
              type='tertiary'
              size='small'
              disabled={discoveryBusy}
              icon={<EyeOff size={13} />}
              loading={ignoringHost === candidate.host}
              onClick={() => onIgnore(candidate.host)}
              data-unconfigured-ignore={candidate.host}
            >
              {t('忽略')}
            </Button>
          ) : null}
          {onLink ? (
            <Button
              size='small'
              disabled={discoveryBusy}
              icon={<Link2 size={13} />}
              onClick={() => onLink(candidate.host)}
              data-unconfigured-link={candidate.host}
            >
              {t('关联站点')}
            </Button>
          ) : null}
          <Button
            theme='solid'
            type='primary'
            size='small'
            icon={<Plus size={13} />}
            disabled={discoveryBusy}
            onClick={() => onConfigure(candidate)}
            data-unconfigured-configure={candidate.host}
          >
            {t('配置添加')}
          </Button>
        </div>
      ) : null}
    </div>
  );
};

export const IgnoredDiscoveryModal = ({
  visible,
  onClose,
  items,
  canManage,
  canIgnore,
  discoveryBusy,
  restoringHost,
  onRestore,
  onConfigure,
  t,
}) => (
  <Modal
    title={t('已忽略的站点')}
    visible={visible}
    onCancel={onClose}
    footer={null}
    width={560}
    style={{ maxWidth: 'calc(100vw - 32px)' }}
  >
    {items.length === 0 ? (
      <Empty image={null} description={t('当前没有关联渠道')} />
    ) : (
      <div
        className='max-h-[60vh] space-y-2.5 overflow-y-auto py-1'
        data-testid='ignored-discovery-list'
      >
        {items.map((item) => {
          const displayName = item.suggested_name || item.host;
          return (
            <div
              key={item.host}
              className='flex flex-wrap items-center justify-between gap-3 rounded-xl border border-semi-color-border bg-semi-color-fill-0 px-3 py-2.5'
              data-ignored-host={item.host}
            >
              <div className='min-w-0 flex-1'>
                <div className='flex min-w-0 items-center gap-2'>
                  <UpstreamWebsiteLink url={item.base_url || item.host} t={t}>
                    <span className='truncate font-medium'>{displayName}</span>
                  </UpstreamWebsiteLink>
                  <Tag size='small' color='grey'>
                    {item.channel_count > 0
                      ? t('{{count}} 个渠道', { count: item.channel_count })
                      : t('当前没有关联渠道')}
                  </Tag>
                </div>
                <Text
                  type='tertiary'
                  size='small'
                  className='mt-0.5 block truncate font-mono'
                >
                  {item.base_url}
                </Text>
              </div>
              {canManage ? (
                <Space spacing={6} className='shrink-0'>
                  {canIgnore ? (
                    <Button
                      size='small'
                      type='tertiary'
                      disabled={discoveryBusy}
                      icon={<RotateCcw size={13} />}
                      loading={restoringHost === item.host}
                      onClick={() => onRestore(item.host)}
                      data-ignored-restore={item.host}
                    >
                      {t('恢复')}
                    </Button>
                  ) : null}
                  <Button
                    disabled={discoveryBusy}
                    size='small'
                    type='primary'
                    theme='light'
                    icon={<Plus size={13} />}
                    onClick={() => {
                      onClose();
                      onConfigure(item);
                    }}
                    data-ignored-configure={item.host}
                  >
                    {t('直接配置')}
                  </Button>
                </Space>
              ) : null}
            </div>
          );
        })}
      </div>
    )}
  </Modal>
);
