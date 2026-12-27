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
import { Button, Form, Select } from '@douyinfe/semi-ui';
import { IconSearch } from '@douyinfe/semi-icons';
import { selectFilter } from '../../../helpers';
import { resolveChannelCategoryGroupVendor } from '../../../helpers/channelCategory';
import {
  TOKEN_GROUP_OTHER_VENDOR,
  buildTokenGroupVendorOptions,
  filterTokenGroupsByVendor,
  resolveTokenGroupVendor,
  sortTokenGroupOptions,
} from '../tokens/tokenGroupUtils';

const ChannelsFilters = ({
  usageOptions,
  canReadAll,
  canManageAny,
  ownerFilter,
  ownerOptions,
  handleOwnerFilterChange,
  setActivePage,
  setEditingChannel,
  setShowEdit,
  refresh,
  setShowColumnSelector,
  formInitValues,
  setFormApi,
  searchChannels,
  enableTagMode,
  formApi,
  groupOptions,
  loading,
  searching,
  activeCategoryKey,
  t,
}) => {
  const ownerSelectOptions = React.useMemo(
    () => [
      { label: t('全部归属人'), value: '' },
      { label: t('未指派'), value: '0' },
      ...(ownerOptions || []).map((item) => ({
        label:
          item.display_name && item.display_name !== item.username
            ? `${item.username} (${item.display_name})`
            : item.username,
        value: String(item.id),
      })),
    ],
    [ownerOptions, t],
  );
  const [groupVendor, setGroupVendor] = React.useState('');
  const orderedGroupOptions = React.useMemo(
    () => sortTokenGroupOptions(groupOptions),
    [groupOptions],
  );
  const groupVendorOptions = React.useMemo(
    () => buildTokenGroupVendorOptions(orderedGroupOptions, t('多厂商通用')),
    [orderedGroupOptions, t],
  );
  const categoryGroupVendor = React.useMemo(
    () =>
      resolveChannelCategoryGroupVendor(
        activeCategoryKey,
        groupVendorOptions.map((option) => option.value),
        enableTagMode,
      ),
    [activeCategoryKey, enableTagMode, groupVendorOptions],
  );
  const visibleGroupOptions = React.useMemo(
    () =>
      filterTokenGroupsByVendor(orderedGroupOptions, groupVendor, true).map(
        (option) => {
          if (
            groupVendor !== TOKEN_GROUP_OTHER_VENDOR &&
            resolveTokenGroupVendor(option.value) === TOKEN_GROUP_OTHER_VENDOR
          ) {
            return {
              ...option,
              label: `${t('多厂商通用')} · ${option.label}`,
            };
          }
          return option;
        },
      ),
    [groupVendor, orderedGroupOptions, t],
  );

  React.useEffect(() => {
    setGroupVendor(categoryGroupVendor || '');
  }, [activeCategoryKey, categoryGroupVendor, enableTagMode]);

  const handleGroupVendorChange = (vendor) => {
    const hadSelectedGroup = Boolean(formApi?.getValue('searchGroup'));
    setGroupVendor(vendor || '');
    if (!hadSelectedGroup) return;
    formApi.setValue('searchGroup', null);
    setTimeout(() => searchChannels(enableTagMode), 0);
  };

  return (
    <div className='flex flex-col md:flex-row justify-between items-center gap-2 w-full'>
      <div className='flex gap-2 w-full md:w-auto order-2 md:order-1'>
        {canManageAny && (
          <Button
            size='small'
            theme='light'
            type='primary'
            className='w-full md:w-auto'
            onClick={() => {
              setEditingChannel({
                id: undefined,
              });
              setShowEdit(true);
            }}
          >
            {t('添加渠道')}
          </Button>
        )}

        <Button
          size='small'
          type='tertiary'
          className='w-full md:w-auto'
          onClick={refresh}
        >
          {t('刷新')}
        </Button>

        <Button
          size='small'
          type='tertiary'
          onClick={() => setShowColumnSelector(true)}
          className='w-full md:w-auto'
        >
          {usageOptions?.enabled ? t('配置视图列设置') : t('列设置')}
        </Button>
      </div>

      <div className='flex flex-col md:flex-row items-center gap-2 w-full md:w-auto order-1 md:order-2'>
        <Form
          initValues={formInitValues}
          getFormApi={(api) => setFormApi(api)}
          onSubmit={() => searchChannels(enableTagMode)}
          allowEmpty={true}
          autoComplete='off'
          layout='horizontal'
          trigger='change'
          stopValidateWithError={false}
          className='flex flex-col md:flex-row items-center gap-2 w-full'
        >
          <div className='relative w-full md:w-48'>
            <Form.Input
              size='small'
              field='searchKeyword'
              prefix={<IconSearch />}
              placeholder={t('渠道ID，名称，密钥，API地址')}
              showClear
              pure
            />
          </div>
          <div className='w-full md:w-32'>
            <Form.Input
              size='small'
              field='searchModel'
              prefix={<IconSearch />}
              placeholder={t('模型关键字')}
              showClear
              pure
            />
          </div>
          <div className='w-full md:w-32'>
            <Select
              size='small'
              value={groupVendor || undefined}
              placeholder={t('全部供应商')}
              optionList={groupVendorOptions}
              className='w-full'
              showClear
              filter={selectFilter}
              pure
              onChange={handleGroupVendorChange}
            />
          </div>
          <div className='w-full md:w-40'>
            <Form.Select
              size='small'
              field='searchGroup'
              placeholder={groupVendor ? t('全部分组') : t('先选择供应商')}
              optionList={[
                { label: t('全部分组'), value: null },
                ...visibleGroupOptions,
              ]}
              className='w-full'
              showClear
              disabled={!groupVendor}
              filter={selectFilter}
              pure
              onChange={() => {
                // 延迟执行搜索，让表单值先更新
                setTimeout(() => {
                  searchChannels(enableTagMode);
                }, 0);
              }}
            />
          </div>
          {canReadAll && (
            <div className='w-full md:w-36'>
              <Select
                size='small'
                value={ownerFilter}
                placeholder={t('全部归属人')}
                optionList={ownerSelectOptions}
                className='w-full'
                filter={selectFilter}
                pure
                onChange={(val) => handleOwnerFilterChange(val ?? '')}
              />
            </div>
          )}
          <Button
            size='small'
            type='tertiary'
            htmlType='submit'
            loading={loading || searching}
            className='w-full md:w-auto'
          >
            {t('查询')}
          </Button>
          <Button
            size='small'
            type='tertiary'
            onClick={() => {
              if (formApi) {
                formApi.reset();
                setGroupVendor(categoryGroupVendor || '');
                if (canReadAll && ownerFilter !== '') {
                  handleOwnerFilterChange('', { skipReload: true });
                }
                // 重置后立即查询，使用setTimeout确保表单重置完成
                setTimeout(() => {
                  setActivePage(1);
                  refresh(1, '');
                }, 100);
              }
            }}
            className='w-full md:w-auto'
          >
            {t('重置')}
          </Button>
        </Form>
      </div>
    </div>
  );
};

export default ChannelsFilters;
