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
import { Button, Select, Typography } from '@douyinfe/semi-ui';
import { Languages } from 'lucide-react';
import { SITE_LANGUAGES } from '../../../../helpers/siteLanguage';
import { useSiteLanguage } from '../../../../hooks/common/useSiteLanguage';

const languageOptions = SITE_LANGUAGES.map(([value, label]) => ({
  value,
  label,
}));

const PreferencesSettings = ({ t, sectionId }) => {
  const {
    language,
    pending,
    error,
    accountSaving,
    accountError,
    storageError,
    changeLanguage,
  } = useSiteLanguage();
  const status = pending
    ? t('正在加载语言…')
    : error
      ? t('语言加载失败，请重试')
      : accountSaving
        ? t('正在保存账户语言偏好…')
        : [
            accountError && t('语言已在本机切换，但账户偏好保存失败。'),
            storageError &&
              t('语言已切换，但浏览器无法保存偏好，刷新后可能恢复原语言。'),
          ]
            .filter(Boolean)
            .join(' ');
  const hasError = Boolean(error || accountError || storageError);

  return (
    <section id={sectionId} className='personal-panel personal-section'>
      <header className='personal-section-head'>
        <h2 className='personal-heading'>
          <Languages size={18} />
          {t('偏好设置')}
        </h2>
      </header>
      <div className='personal-preference'>
        <div>
          <Typography.Title heading={6} className='mb-1'>
            {t('语言偏好')}
          </Typography.Title>
          <Typography.Text type='tertiary' className='text-sm'>
            {t('选择界面语言；加载完成后在本站生效，登录后会保存到账户。')}
          </Typography.Text>
        </div>
        <Select
          aria-label={t('语言偏好')}
          value={language}
          onChange={changeLanguage}
          style={{ width: 180 }}
          loading={Boolean(pending || accountSaving)}
          optionList={languageOptions}
        />
      </div>
      {status && (
        <div className='mt-4 text-xs' role={hasError ? 'alert' : 'status'}>
          <Typography.Text type={hasError ? 'danger' : 'tertiary'}>
            {status}
          </Typography.Text>
          {(accountError || storageError) &&
            !pending &&
            !accountSaving &&
            !error && (
              <Button
                type='tertiary'
                theme='borderless'
                size='small'
                onClick={() => changeLanguage(language)}
              >
                {t('重试')}
              </Button>
            )}
        </div>
      )}
    </section>
  );
};

export default PreferencesSettings;
