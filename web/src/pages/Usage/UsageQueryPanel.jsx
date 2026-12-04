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
import { Banner, Button, Input, Typography } from '@douyinfe/semi-ui';
import { IconSearch } from '@douyinfe/semi-icons';
import { Shield } from 'lucide-react';

import { QUERY_MODES } from './usageResultHelpers';

export default function UsageQueryPanel({
  t,
  queryModeConfig,
  queryMode,
  setQueryMode,
  resetDetailLogs,
  queryValue,
  setQueryValue,
  runQuery,
  loading,
  invalidKeys,
}) {
  const { Text } = Typography;
  return (
    <div className='usage-query-panel'>
      <div className='usage-query-panel__head'>
        <Text className='usage-query-panel__eyebrow'>{t('查询模式')}</Text>
        <div className='usage-query-panel__title'>
          {t(queryModeConfig.title)}
        </div>
      </div>
      <div className='usage-mode-switch'>
        {QUERY_MODES.map((mode) => (
          <button
            key={mode.key}
            type='button'
            className={`usage-mode-switch__button ${queryMode === mode.key ? 'is-active' : ''}`}
            onClick={() => {
              setQueryMode(mode.key);
              resetDetailLogs();
            }}
          >
            <span>{t(mode.label)}</span>
            <small>{t(mode.note)}</small>
          </button>
        ))}
      </div>
      <div className='usage-query-field'>
        <Text className='usage-query-label'>{t('API Key')}</Text>
        <div className='usage-query-row'>
          <Input
            className='usage-query-input'
            placeholder={t(queryModeConfig.placeholder)}
            value={queryValue}
            onChange={setQueryValue}
            onEnterPress={() => runQuery(queryMode)}
            mode={queryMode === 'single' ? 'password' : undefined}
            size='large'
          />
          <Button
            className='usage-query-button'
            theme='solid'
            icon={<IconSearch />}
            loading={loading}
            onClick={() => runQuery(queryMode)}
            size='large'
          >
            {t('查询')}
          </Button>
        </div>
      </div>
      <div className='usage-inline-note'>
        <Shield size={14} />
        <Text type='tertiary' size='small'>
          {queryMode === 'single'
            ? t('您的 Key 仅用于查询，不会被存储或记录')
            : t('聚合模式请用英文逗号分隔多个 Key，系统会自动去重并汇总')}
        </Text>
      </div>
      {invalidKeys.length ? (
        <Banner
          className='usage-alert'
          type='warning'
          description={t('以下 Key 未查询到：{{keys}}', {
            keys: invalidKeys.join(', '),
          })}
        />
      ) : null}
    </div>
  );
}
