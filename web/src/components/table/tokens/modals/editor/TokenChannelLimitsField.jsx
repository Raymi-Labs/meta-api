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
import { selectFilter } from '../../../../../helpers';
import {
  Checkbox,
  Select,
  Switch,
  Typography,
  Tag,
  Form,
  Col,
} from '@douyinfe/semi-ui';

export default function TokenChannelLimitsField({
  t,
  channelLimitTagMode,
  updateChannelLimitTagMode,
  sanitizeChannelLimits,
  getStoredChannelLimitValues,
  channelOptions,
  channelTagGroups,
  getChannelTagSelectionCount,
  applyChannelLimitValues,
  removeChannelLimitValues,
  toggleChannelTagGroup,
  getChannelTagSummary,
  toggleSingleChannelLimit,
}) {
  const { Text } = Typography;
  return (
    <Col span={24}>
      <Form.Slot
        label={
          <div className='flex w-full flex-wrap items-center justify-between gap-x-3 gap-y-1'>
            <span>{t('渠道限制列表')}</span>
            <div className='flex min-w-0 items-center gap-2'>
              <Text className='text-xs text-[var(--semi-color-text-2)]'>
                {t('标签聚合显示')}
              </Text>
              <Switch
                size='small'
                className='shrink-0'
                checked={channelLimitTagMode}
                onChange={updateChannelLimitTagMode}
              />
            </div>
          </div>
        }
      >
        {(() => {
          const selectedChannelValues = sanitizeChannelLimits(
            getStoredChannelLimitValues(),
          );
          const selectedChannelSet = new Set(
            selectedChannelValues.map((channelId) => String(channelId)),
          );
          const selectedUnavailableChannels = channelOptions.filter(
            (option) =>
              option.available === false &&
              selectedChannelSet.has(option.value),
          );
          const selectedTagItems = channelTagGroups.tagGroups
            .map((tagGroup) => {
              const selectedCount = getChannelTagSelectionCount(
                selectedChannelSet,
                tagGroup.channelIds,
              );
              if (selectedCount <= 0) {
                return null;
              }
              return {
                ...tagGroup,
                selectedCount,
                selectedChannelIds: tagGroup.channelIds.filter((channelId) =>
                  selectedChannelSet.has(String(channelId)),
                ),
              };
            })
            .filter(Boolean);
          const selectedUntaggedChannels =
            channelTagGroups.untaggedChannels.filter((option) =>
              selectedChannelSet.has(option.value),
            );

          if (!channelLimitTagMode) {
            return (
              <Select
                value={selectedChannelValues}
                placeholder={t(
                  '请选择该令牌允许使用的渠道，留空表示不限制渠道',
                )}
                multiple
                optionList={channelOptions}
                filter={selectFilter}
                autoClearSearchValue={false}
                searchPosition='dropdown'
                renderSelectedItem={(optionNode) => {
                  const channelName =
                    optionNode?.channelName ||
                    optionNode?.value ||
                    t('未知渠道');
                  return {
                    isRenderInTag: true,
                    content: (
                      <span
                        className='cursor-default select-none'
                        title={optionNode?.channelSummary || channelName}
                      >
                        {channelName}
                      </span>
                    ),
                  };
                }}
                onChange={(nextValues) =>
                  applyChannelLimitValues(nextValues || [])
                }
                showClear
                style={{ width: '100%' }}
              />
            );
          }

          return (
            <div className='rounded-xl border border-[var(--semi-color-border)] bg-[var(--semi-color-fill-0)] px-3 py-3'>
              {selectedTagItems.length > 0 ||
              selectedUntaggedChannels.length > 0 ||
              selectedUnavailableChannels.length > 0 ? (
                <div className='mb-3 flex flex-wrap gap-2'>
                  {selectedTagItems.map((tagGroup) => (
                    <Tag
                      key={tagGroup.value}
                      closable
                      size='small'
                      color={
                        tagGroup.selectedCount === tagGroup.channelIds.length
                          ? 'blue'
                          : 'orange'
                      }
                      shape='circle'
                      onClose={() =>
                        removeChannelLimitValues(tagGroup.selectedChannelIds)
                      }
                    >
                      {tagGroup.selectedCount === tagGroup.channelIds.length
                        ? tagGroup.tag
                        : t('{{tag}}（已选 {{selected}}/{{total}}）', {
                            tag: tagGroup.tag,
                            selected: tagGroup.selectedCount,
                            total: tagGroup.channelIds.length,
                          })}
                    </Tag>
                  ))}
                  {selectedUntaggedChannels.map((option) => (
                    <Tag
                      key={option.value}
                      closable
                      size='small'
                      color='cyan'
                      shape='circle'
                      onClose={() => removeChannelLimitValues([option.value])}
                    >
                      {option.channelName}
                    </Tag>
                  ))}
                  {selectedUnavailableChannels.map((option) => (
                    <Tag
                      key={option.value}
                      closable
                      size='small'
                      color='grey'
                      shape='circle'
                      onClose={() => removeChannelLimitValues([option.value])}
                    >
                      {option.channelName}
                    </Tag>
                  ))}
                </div>
              ) : (
                <div className='mb-3 text-xs text-[var(--semi-color-text-2)]'>
                  {t('当前未选择任何渠道限制')}
                </div>
              )}

              <div className='flex max-h-64 flex-col gap-2 overflow-y-auto pr-1'>
                {channelTagGroups.tagGroups.map((tagGroup) => {
                  const selectedCount = getChannelTagSelectionCount(
                    selectedChannelSet,
                    tagGroup.channelIds,
                  );
                  return (
                    <div
                      key={tagGroup.value}
                      className='rounded-xl border border-[var(--semi-color-border)] bg-[var(--semi-color-bg-0)] px-3 py-2'
                    >
                      <Checkbox
                        checked={
                          selectedCount === tagGroup.channelIds.length &&
                          tagGroup.channelIds.length > 0
                        }
                        indeterminate={
                          selectedCount > 0 &&
                          selectedCount < tagGroup.channelIds.length
                        }
                        onChange={(e) =>
                          toggleChannelTagGroup(tagGroup, e.target.checked)
                        }
                      >
                        <div className='flex flex-col gap-1'>
                          <span className='text-sm font-medium'>
                            {tagGroup.tag}
                          </span>
                          <span className='text-xs text-[var(--semi-color-text-2)]'>
                            {selectedCount > 0
                              ? `${t('已选')} ${selectedCount}/${tagGroup.channelIds.length} | `
                              : ''}
                            {getChannelTagSummary(tagGroup)}
                          </span>
                        </div>
                      </Checkbox>
                    </div>
                  );
                })}

                {channelTagGroups.untaggedChannels.map((option) => (
                  <div
                    key={option.value}
                    className='rounded-xl border border-[var(--semi-color-border)] bg-[var(--semi-color-bg-0)] px-3 py-2'
                  >
                    <Checkbox
                      checked={selectedChannelSet.has(option.value)}
                      onChange={(e) =>
                        toggleSingleChannelLimit(option.value, e.target.checked)
                      }
                    >
                      <div className='flex flex-col gap-1'>
                        <span className='text-sm font-medium'>
                          {option.channelName}
                        </span>
                        {option.channelSummary ? (
                          <span className='text-xs text-[var(--semi-color-text-2)]'>
                            {option.channelSummary}
                          </span>
                        ) : null}
                      </div>
                    </Checkbox>
                  </div>
                ))}

                {channelTagGroups.tagGroups.length === 0 &&
                channelTagGroups.untaggedChannels.length === 0 ? (
                  <div className='py-2 text-sm text-[var(--semi-color-text-2)]'>
                    {t('当前分组和模型限制下暂无可选渠道')}
                  </div>
                ) : null}
              </div>

              {channelTagGroups.tagGroups.length > 0 ? (
                <div className='mt-3 text-xs text-[var(--semi-color-text-2)]'>
                  {t(
                    '勾选标签会一次性选中该标签下全部渠道；关闭已选标签会移除该标签下当前已选渠道',
                  )}
                </div>
              ) : null}
            </div>
          );
        })()}
        <div className='mt-1 text-xs text-[var(--semi-color-text-2)]'>
          {t('仅管理员可配置；可选渠道会随分组和模型限制自动联动')}
        </div>
      </Form.Slot>
    </Col>
  );
}
