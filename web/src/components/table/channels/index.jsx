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

import React, { useContext } from 'react';
import { UserContext } from '../../../context/User';
import {
  ADMIN_MODULE_PERMISSIONS,
  ADMIN_PERMISSIONS,
  getUserAdminPermissionSet,
} from '../../../helpers/adminPermissions';
import { Banner } from '@douyinfe/semi-ui';
import { IconAlertTriangle } from '@douyinfe/semi-icons';
import CardPro from '../../common/ui/CardPro';
import ChannelUsageToolbar from './ChannelUsageToolbar';
import ChannelsTable from './ChannelsTable';
import ChannelsActions from './ChannelsActions';
import ChannelsFilters from './ChannelsFilters';
import ChannelsTabs from './ChannelsTabs';
import { useChannelsData } from '../../../hooks/channels/useChannelsData';
import { useIsMobile } from '../../../hooks/common/useIsMobile';
import BatchTagModal from './modals/BatchTagModal';
import BatchOwnerModal from './modals/BatchOwnerModal';
import ModelTestModal from './modals/ModelTestModal';
import TagTestModal from './modals/TagTestModal';
import ColumnSelectorModal from './modals/ColumnSelectorModal';
import EditChannelModal from './modals/EditChannelModal';
import EditTagModal from './modals/EditTagModal';
import MultiKeyManageModal from './modals/MultiKeyManageModal';
import ChannelUpstreamUpdateModal from './modals/ChannelUpstreamUpdateModal';
import { createCardProPagination } from '../../../helpers/utils';

const ChannelsPage = () => {
  const [state] = useContext(UserContext);
  const user = state?.user;
  // A /self refresh can revoke global access without changing the account.
  // Discard the previous scope's rows, pending assignments and open editors.
  const permissions = getUserAdminPermissionSet(user);
  const scope = JSON.stringify([
    user?.id,
    user?.role,
    user?.group,
    user?.is_root,
    [
      ...ADMIN_MODULE_PERMISSIONS.channel,
      ADMIN_PERMISSIONS.RELAY_ADMIN_MODELS,
    ].filter((perm) => permissions.has(perm)),
  ]);
  return <ChannelsView key={scope} />;
};

const ChannelsView = () => {
  const channelsData = useChannelsData();
  const isMobile = useIsMobile();

  return (
    <>
      {/* Modals */}
      <ColumnSelectorModal {...channelsData} />
      <EditTagModal
        groupCatalog={channelsData.groupCatalog}
        visible={channelsData.showEditTag}
        tag={channelsData.editingTag}
        handleClose={() => channelsData.setShowEditTag(false)}
        refresh={channelsData.refresh}
      />
      <EditChannelModal
        groupCatalog={channelsData.groupCatalog}
        refresh={channelsData.refresh}
        visible={channelsData.showEdit}
        handleClose={channelsData.closeEdit}
        editingChannel={channelsData.editingChannel}
      />
      <BatchTagModal {...channelsData} />
      <BatchOwnerModal {...channelsData} />
      <ModelTestModal {...channelsData} />
      <TagTestModal
        visible={channelsData.showTagTestModal}
        currentTagTestGroup={channelsData.currentTagTestGroup}
        tagTestMode={channelsData.tagTestMode}
        tagTestScope={channelsData.tagTestScope}
        setTagTestScope={channelsData.setTagTestScope}
        tagTestChannels={channelsData.tagTestChannels}
        tagTestLoading={channelsData.tagTestLoading}
        tagTestSubmitting={channelsData.tagTestSubmitting}
        selectedTagTestChannelIds={channelsData.selectedTagTestChannelIds}
        setSelectedTagTestChannelIds={channelsData.setSelectedTagTestChannelIds}
        tagTestModelOptions={channelsData.tagTestModelOptions}
        selectedTagTestModel={channelsData.selectedTagTestModel}
        setSelectedTagTestModel={channelsData.setSelectedTagTestModel}
        onCancel={channelsData.closeTagTestModal}
        onConfirm={channelsData.runTagChannelsTest}
        t={channelsData.t}
      />
      <MultiKeyManageModal
        visible={channelsData.showMultiKeyManageModal}
        onCancel={() => channelsData.setShowMultiKeyManageModal(false)}
        channel={channelsData.currentMultiKeyChannel}
        onRefresh={channelsData.refresh}
      />
      <ChannelUpstreamUpdateModal
        visible={channelsData.showUpstreamUpdateModal}
        addModels={channelsData.upstreamUpdateAddModels}
        removeModels={channelsData.upstreamUpdateRemoveModels}
        preferredTab={channelsData.upstreamUpdatePreferredTab}
        key={channelsData.upstreamUpdateChannel?.id || 'closed'}
        previewLoading={channelsData.upstreamPreviewLoading}
        previewError={channelsData.upstreamPreviewError}
        confirmLoading={channelsData.upstreamApplyLoading}
        onConfirm={channelsData.applyUpstreamUpdates}
        onCancel={channelsData.closeUpstreamUpdateModal}
      />

      {/* Main Content */}
      {channelsData.isOwnScopeOnly ? (
        <Banner
          type='info'
          closeIcon={null}
          description={channelsData.t(
            '这里只显示归属你的渠道，包括其他管理员指派给你的渠道。',
          )}
          style={{ marginBottom: 12 }}
        />
      ) : null}
      {channelsData.globalPassThroughEnabled ? (
        <Banner
          type='warning'
          closeIcon={null}
          icon={
            <IconAlertTriangle
              size='large'
              style={{ color: 'var(--semi-color-warning)' }}
            />
          }
          description={channelsData.t(
            '已开启全局请求透传：参数覆写、模型重定向、渠道适配等 NewAPI 内置功能将失效，非最佳实践；如因此产生问题，请勿提交 issue 反馈。',
          )}
          style={{ marginBottom: 12 }}
        />
      ) : null}
      <CardPro
        type='type3'
        tabsArea={<ChannelsTabs {...channelsData} />}
        actionsArea={<ChannelsActions {...channelsData} />}
        searchArea={
          <div className='w-full'>
            <ChannelUsageToolbar {...channelsData} />
            <ChannelsFilters {...channelsData} />
          </div>
        }
        paginationArea={createCardProPagination({
          currentPage: channelsData.activePage,
          pageSize: channelsData.pageSize,
          total: channelsData.channelCount,
          onPageChange: channelsData.handlePageChange,
          onPageSizeChange: channelsData.handlePageSizeChange,
          isMobile: isMobile,
          t: channelsData.t,
        })}
        t={channelsData.t}
      >
        <ChannelsTable {...channelsData} />
      </CardPro>
    </>
  );
};

export default ChannelsPage;
