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
import { Link } from 'react-router-dom';
import { Tag } from '@douyinfe/semi-ui';
import {
  getUserAdminRoles,
  isRootUser,
  isAdmin,
  renderQuota,
} from '../../../../helpers';

const UserInfoHeader = ({ t, userState }) => {
  const user = userState?.user;
  const name = user?.username || '—';
  const adminRoles = getUserAdminRoles(user);
  const roleLabel = isRootUser(user)
    ? t('超级管理员')
    : adminRoles.length > 0
      ? adminRoles.map((r) => r.name).join(' / ')
      : isAdmin()
        ? t('管理员')
        : t('普通用户');
  return (
    <header className='personal-panel personal-identity'>
      <div className='personal-identity-main'>
        <span className='personal-initial' aria-hidden='true'>
          {Array.from(name)[0].toUpperCase()}
        </span>
        <div className='min-w-0'>
          <h1>{name}</h1>
          <div className='personal-meta'>
            <Tag>{roleLabel}</Tag>
            <span>ID: {user?.id ?? '—'}</span>
            <span>
              {t('用户分组')}: {user?.group || t('默认')}
            </span>
          </div>
        </div>
      </div>
      <div className='personal-shortcuts'>
        <span>
          {t('当前余额')}{' '}
          <strong>
            {renderQuota(user?.quota ?? 0, 2, { groupThousands: true })}
          </strong>
        </span>
        <div className='personal-shortcut-links'>
          <Link to='/console/topup'>{t('钱包管理')}</Link>
          <Link to='/console/overview'>{t('个人总览')}</Link>
        </div>
      </div>
    </header>
  );
};
export default UserInfoHeader;
