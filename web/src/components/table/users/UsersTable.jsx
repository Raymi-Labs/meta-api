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

import React, { useContext, useMemo, useState } from 'react';
import { Empty } from '@douyinfe/semi-ui';
import CardTable from '../../common/ui/CardTable';
import {
  IllustrationNoResult,
  IllustrationNoResultDark,
} from '@douyinfe/semi-illustrations';
import { getUsersColumns } from './UsersColumnDefs';
import AssignUserRolesModal from './modals/AssignUserRolesModal';
import EnableDisableUserModal from './modals/EnableDisableUserModal';
import DeleteUserModal from './modals/DeleteUserModal';
import ResetPasskeyModal from './modals/ResetPasskeyModal';
import ResetTwoFAModal from './modals/ResetTwoFAModal';
import UserSubscriptionsModal from './modals/UserSubscriptionsModal';
import UserInviteRelationsSheet from './modals/UserInviteRelationsSheet';
import ContentSafetyReviewModal from './modals/ContentSafetyReviewModal';
import { UserContext } from '../../../context/User';
import {
  ADMIN_PERMISSIONS,
  hasAdminPerm,
  hasAnyAdminPerm,
  isRootUser,
} from '../../../helpers/adminPermissions';
import { getStoredUser } from '../../../helpers/storage';

const initialInviteRelationsState = {
  visible: false,
  currentUser: null,
  historyStack: [],
};

const UsersTable = (usersData) => {
  const {
    users,
    loading,
    activePage,
    pageSize,
    userCount,
    compactMode,
    rowSelection,
    handlePageChange,
    handlePageSizeChange,
    handleRow,
    setEditingUser,
    setShowEditUser,
    manageUser,
    assignUserRoles,
    adminRoles = [],
    refresh,
    resetUserPasskey,
    resetUserTwoFA,
    blacklistUserIP,
    t,
  } = usersData;

  const [userState] = useContext(UserContext);
  const currentUser = userState?.user || getStoredUser();
  const permissions = useMemo(
    () => ({
      isRoot: isRootUser(currentUser),
      canManageUser: hasAdminPerm(ADMIN_PERMISSIONS.USER_MANAGE, currentUser),
      canDeleteUser: hasAdminPerm(ADMIN_PERMISSIONS.USER_DELETE, currentUser),
      canManageRisk: hasAdminPerm(ADMIN_PERMISSIONS.USER_RISK, currentUser),
      canViewSub: hasAnyAdminPerm(
        [
          ADMIN_PERMISSIONS.SUBSCRIPTION_READ,
          ADMIN_PERMISSIONS.SUBSCRIPTION_MANAGE,
          ADMIN_PERMISSIONS.USER_READ,
        ],
        currentUser,
      ),
    }),
    [currentUser],
  );

  // 弹窗状态
  const [showAssignRolesModal, setShowAssignRolesModal] = useState(false);
  const [showEnableDisableModal, setShowEnableDisableModal] = useState(false);
  const [showDeleteModal, setShowDeleteModal] = useState(false);
  const [modalUser, setModalUser] = useState(null);
  const [enableDisableAction, setEnableDisableAction] = useState('');
  const [showResetPasskeyModal, setShowResetPasskeyModal] = useState(false);
  const [showResetTwoFAModal, setShowResetTwoFAModal] = useState(false);
  const [showUserSubscriptionsModal, setShowUserSubscriptionsModal] =
    useState(false);
  const [showContentSafetyReviewModal, setShowContentSafetyReviewModal] =
    useState(false);
  const [inviteRelationsState, setInviteRelationsState] = useState(
    initialInviteRelationsState,
  );

  // Modal handlers
  const showAssignRolesUserModal = (user) => {
    setModalUser(user);
    setShowAssignRolesModal(true);
  };

  const showEnableDisableUserModal = (user, action) => {
    setModalUser(user);
    setEnableDisableAction(action);
    setShowEnableDisableModal(true);
  };

  const showDeleteUserModal = (user) => {
    setModalUser(user);
    setShowDeleteModal(true);
  };

  const showResetPasskeyUserModal = (user) => {
    setModalUser(user);
    setShowResetPasskeyModal(true);
  };

  const showResetTwoFAUserModal = (user) => {
    setModalUser(user);
    setShowResetTwoFAModal(true);
  };

  const showUserSubscriptionsUserModal = (user) => {
    setModalUser(user);
    setShowUserSubscriptionsModal(true);
  };

  const showContentSafetyReviewUserModal = (user) => {
    setModalUser(user);
    setShowContentSafetyReviewModal(true);
  };

  const showInviteRelationsUserModal = (user) => {
    if (!user?.id) {
      return;
    }
    setInviteRelationsState({
      visible: true,
      currentUser: user,
      historyStack: [user],
    });
  };

  const navigateInviteRelationsTargetUser = (user) => {
    if (!user?.id) {
      return;
    }
    setInviteRelationsState((prev) => {
      if (!prev.visible) {
        return {
          visible: true,
          currentUser: user,
          historyStack: [user],
        };
      }
      if (prev.currentUser?.id === user.id) {
        return prev;
      }
      return {
        ...prev,
        visible: true,
        currentUser: user,
        historyStack: [...prev.historyStack, user],
      };
    });
  };

  const closeInviteRelationsSheet = () => {
    setInviteRelationsState(initialInviteRelationsState);
  };

  const goBackInviteRelationsUser = () => {
    setInviteRelationsState((prev) => {
      if (prev.historyStack.length <= 1) {
        return prev;
      }
      const nextHistoryStack = prev.historyStack.slice(0, -1);
      return {
        ...prev,
        currentUser: nextHistoryStack[nextHistoryStack.length - 1] || null,
        historyStack: nextHistoryStack,
      };
    });
  };

  // Modal confirm handlers
  const handleEnableDisableConfirm = () => {
    manageUser(modalUser.id, enableDisableAction, modalUser);
    setShowEnableDisableModal(false);
  };

  const handleResetPasskeyConfirm = async () => {
    await resetUserPasskey(modalUser);
    setShowResetPasskeyModal(false);
  };

  const handleResetTwoFAConfirm = async () => {
    await resetUserTwoFA(modalUser);
    setShowResetTwoFAModal(false);
  };

  // Get all columns
  const columns = useMemo(() => {
    return getUsersColumns({
      t,
      setEditingUser,
      setShowEditUser,
      showAssignRolesModal: showAssignRolesUserModal,
      showEnableDisableModal: showEnableDisableUserModal,
      showDeleteModal: showDeleteUserModal,
      showResetPasskeyModal: showResetPasskeyUserModal,
      showResetTwoFAModal: showResetTwoFAUserModal,
      showUserSubscriptionsModal: showUserSubscriptionsUserModal,
      showContentSafetyReviewModal: showContentSafetyReviewUserModal,
      showInviteRelationsModal: showInviteRelationsUserModal,
      openInviteRelationsUser: showInviteRelationsUserModal,
      blacklistUserIP,
      permissions,
    });
  }, [
    t,
    setEditingUser,
    setShowEditUser,
    showAssignRolesUserModal,
    showEnableDisableUserModal,
    showDeleteUserModal,
    showResetPasskeyUserModal,
    showResetTwoFAUserModal,
    showUserSubscriptionsUserModal,
    showContentSafetyReviewUserModal,
    showInviteRelationsUserModal,
    blacklistUserIP,
    permissions,
  ]);

  // Handle compact mode by removing fixed positioning
  const tableColumns = useMemo(() => {
    return compactMode
      ? columns.map((col) => {
          if (col.dataIndex === 'operate') {
            const { fixed, ...rest } = col;
            return rest;
          }
          return col;
        })
      : columns;
  }, [compactMode, columns]);

  return (
    <>
      <CardTable
        columns={tableColumns}
        dataSource={users}
        scroll={compactMode ? undefined : { x: 'max-content' }}
        pagination={{
          currentPage: activePage,
          pageSize: pageSize,
          total: userCount,
          pageSizeOpts: [10, 20, 50, 100],
          showSizeChanger: true,
          onPageSizeChange: handlePageSizeChange,
          onPageChange: handlePageChange,
        }}
        hidePagination={true}
        loading={loading}
        rowSelection={rowSelection}
        onRow={handleRow}
        empty={
          <Empty
            image={<IllustrationNoResult style={{ width: 150, height: 150 }} />}
            darkModeImage={
              <IllustrationNoResultDark style={{ width: 150, height: 150 }} />
            }
            description={t('搜索无结果')}
            style={{ padding: 30 }}
          />
        }
        className='overflow-hidden'
        size='middle'
      />

      {/* Modal components */}
      <AssignUserRolesModal
        visible={showAssignRolesModal}
        onCancel={() => setShowAssignRolesModal(false)}
        onConfirm={assignUserRoles}
        user={modalUser}
        adminRoles={adminRoles}
        t={t}
      />

      <EnableDisableUserModal
        visible={showEnableDisableModal}
        onCancel={() => setShowEnableDisableModal(false)}
        onConfirm={handleEnableDisableConfirm}
        user={modalUser}
        action={enableDisableAction}
        t={t}
      />

      <DeleteUserModal
        visible={showDeleteModal}
        onCancel={() => setShowDeleteModal(false)}
        user={modalUser}
        users={users}
        activePage={activePage}
        refresh={refresh}
        manageUser={manageUser}
        t={t}
      />

      <ResetPasskeyModal
        visible={showResetPasskeyModal}
        onCancel={() => setShowResetPasskeyModal(false)}
        onConfirm={handleResetPasskeyConfirm}
        user={modalUser}
        t={t}
      />

      <ResetTwoFAModal
        visible={showResetTwoFAModal}
        onCancel={() => setShowResetTwoFAModal(false)}
        onConfirm={handleResetTwoFAConfirm}
        user={modalUser}
        t={t}
      />

      <UserSubscriptionsModal
        visible={showUserSubscriptionsModal}
        onCancel={() => setShowUserSubscriptionsModal(false)}
        user={modalUser}
        t={t}
        onSuccess={() => refresh?.()}
      />

      <ContentSafetyReviewModal
        visible={showContentSafetyReviewModal}
        onCancel={() => setShowContentSafetyReviewModal(false)}
        user={modalUser}
        onChanged={() => refresh?.()}
        t={t}
      />

      <UserInviteRelationsSheet
        visible={inviteRelationsState.visible}
        onCancel={closeInviteRelationsSheet}
        user={inviteRelationsState.currentUser}
        onNavigateUser={navigateInviteRelationsTargetUser}
        onBack={goBackInviteRelationsUser}
        canGoBack={inviteRelationsState.historyStack.length > 1}
        t={t}
      />
    </>
  );
};

export default UsersTable;
