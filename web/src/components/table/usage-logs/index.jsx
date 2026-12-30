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
import { Banner, Button } from '@douyinfe/semi-ui';
import { UserContext } from '../../../context/User';
import './usageLogs.css';
import LogsTable from './UsageLogsTable';
import LogsActions from './UsageLogsActions';
import LogsFilters from './UsageLogsFilters';
import LogsStats from './UsageLogsStats';
import ColumnSelectorModal from './modals/ColumnSelectorModal';
import UserInfoModal from './modals/UserInfoModal';
import ChannelAffinityUsageCacheModal from './modals/ChannelAffinityUsageCacheModal';
import ParamOverrideModal from './modals/ParamOverrideModal';
import TopUsersDrawer from './modals/TopUsersDrawer';
import LogGroupSummaryModal from './modals/LogGroupSummaryModal';
import RequestContentLogModal from './modals/RequestContentLogModal';
import { useLogsData } from '../../../hooks/usage-logs/useUsageLogsData';
import { useIsMobile } from '../../../hooks/common/useIsMobile';
import { createCardProPagination } from '../../../helpers/utils';
import {
  ADMIN_PERMISSIONS,
  hasAdminPerm,
} from '../../../helpers/adminPermissions';

const LogsPageContent = ({ admin }) => {
  const logsData = useLogsData(admin);
  const isMobile = useIsMobile();

  return (
    <>
      {/* Modals */}
      <ColumnSelectorModal {...logsData} />
      <UserInfoModal {...logsData} />
      <ChannelAffinityUsageCacheModal {...logsData} />
      <ParamOverrideModal {...logsData} />
      <TopUsersDrawer {...logsData} />
      {logsData.isAdminUser && <LogGroupSummaryModal {...logsData} />}
      {logsData.isAdminUser && logsData.canReadLogContent && (
        <RequestContentLogModal {...logsData} />
      )}

      {/* Main Content */}
      {logsData.fromChannelUsage && (
        <Banner
          type='info'
          closeIcon={null}
          style={{ marginBottom: 12 }}
          description={logsData.t(
            '已带入渠道与时间筛选。渠道用量汇总消费和错误日志；本页额度统计仅包含消费记录，全部日志还可能包含退款等记录。',
          )}
        />
      )}
      <section className='usage-logs-page'>
        <LogsActions {...logsData} />
        <LogsFilters {...logsData} isMobile={isMobile} />
        <LogsStats {...logsData} />
        {logsData.listError ? (
          <div className='usage-logs-error' role='alert'>
            <p>{logsData.listError}</p>
            <Button onClick={logsData.retryList} loading={logsData.loading}>
              {logsData.t('重试')}
            </Button>
          </div>
        ) : (
          <LogsTable {...logsData} />
        )}
        {!logsData.listError && (
          <div className='usage-logs-pagination'>
            {createCardProPagination({
              currentPage: logsData.activePage,
              pageSize: logsData.pageSize,
              total: logsData.logCount,
              onPageChange: logsData.handlePageChange,
              onPageSizeChange: logsData.handlePageSizeChange,
              isMobile,
              t: logsData.t,
            })}
          </div>
        )}
      </section>
    </>
  );
};

const LogsPage = () => {
  const [userState] = useContext(UserContext);
  const canReadAllLogs = hasAdminPerm(
    ADMIN_PERMISSIONS.LOG_READ,
    userState?.user,
  );
  return (
    <LogsPageContent
      admin={canReadAllLogs}
      key={`${userState?.user?.id}:${userState?.user?.role}:${canReadAllLogs ? '1' : '0'}`}
    />
  );
};
export default LogsPage;
