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
import { useTranslation } from 'react-i18next';
import {
  Banner,
  Button,
  Empty,
  Pagination,
  Spin,
  Tag,
} from '@douyinfe/semi-ui';
import {
  IllustrationNoContent,
  IllustrationNoContentDark,
} from '@douyinfe/semi-illustrations';
import {
  PARTNER_CONTACT_TYPES,
  PARTNER_PLATFORMS,
  formatPartnerRatio,
  formatPartnerTime,
  partnerOptionLabel,
  partnerStatus,
  safePartnerHref,
} from './partnerApplyShared';

export function PartnerStatusTag({ status }) {
  const { t } = useTranslation();
  const item = partnerStatus(status);
  return (
    <Tag color={item.color} size='small'>
      {t(item.label)}
    </Tag>
  );
}

export function PartnerSiteLink({ url }) {
  const href = safePartnerHref(url);
  if (!url) return <span>-</span>;
  if (!href) return <span>{url}</span>;
  return (
    <a
      className='partner-apply-link'
      href={href}
      target='_blank'
      rel='noopener noreferrer'
    >
      {url}
    </a>
  );
}

function PartnerRecord({ item }) {
  const { t, i18n } = useTranslation();
  const [expanded, setExpanded] = useState(false);
  const groups = Array.isArray(item.groups) ? item.groups : [];
  const detailsId = `partner-record-${item.id}-groups`;
  return (
    <article className='partner-apply-record'>
      <div className='partner-apply-record-head'>
        <span className='partner-apply-record-id'>#{item.id}</span>
        <span className='partner-apply-record-title'>{item.site_name}</span>
        <PartnerStatusTag status={item.status} />
        <time
          className='partner-apply-record-time'
          dateTime={
            Number(item.created_at) > 0
              ? new Date(Number(item.created_at) * 1000).toISOString()
              : undefined
          }
        >
          {formatPartnerTime(
            item.created_at,
            i18n.resolvedLanguage || i18n.language,
          )}
        </time>
      </div>
      <div className='partner-apply-meta'>
        <span>
          <b>{t('站点地址')}</b>
          <PartnerSiteLink url={item.site_url} />
        </span>
        <span>
          <b>
            {partnerOptionLabel(PARTNER_CONTACT_TYPES, item.contact_type, t)}
          </b>
          {item.contact}
        </span>
      </div>
      {item.note && <p className='partner-apply-note'>{item.note}</p>}
      <div className='partner-apply-chips'>
        {groups.map((group, index) => (
          <span className='partner-apply-chip' key={index}>
            <strong>{group.name}</strong>
            {partnerOptionLabel(PARTNER_PLATFORMS, group.platform, t)}
            <span>{formatPartnerRatio(group.ratio)}</span>
          </span>
        ))}
        {groups.length > 0 && (
          <Button
            size='small'
            theme='borderless'
            aria-expanded={expanded}
            aria-controls={detailsId}
            onClick={() => setExpanded((value) => !value)}
          >
            {expanded
              ? t('收起分组明细')
              : t('查看 {{count}} 个分组明细', { count: groups.length })}
          </Button>
        )}
      </div>
      {expanded && (
        <div className='partner-apply-group-details' id={detailsId}>
          {groups.map((group, index) => (
            <div className='partner-apply-group-detail' key={index}>
              <div className='partner-apply-group-detail-head'>
                <strong>{group.name}</strong>
                <Tag size='small' color='blue'>
                  {partnerOptionLabel(PARTNER_PLATFORMS, group.platform, t)}
                </Tag>
                <span>
                  {t('倍率')} {formatPartnerRatio(group.ratio)}
                </span>
              </div>
              {Array.isArray(group.models) && group.models.length > 0 && (
                <div className='partner-apply-chips'>
                  {group.models.map((model) => (
                    <Tag key={model} size='small'>
                      {model}
                    </Tag>
                  ))}
                </div>
              )}
              {group.description && (
                <p className='partner-apply-note'>{group.description}</p>
              )}
            </div>
          ))}
        </div>
      )}
    </article>
  );
}

export default function PartnerSubmissions({
  items,
  total,
  page,
  pageSize,
  loading,
  error,
  onRetry,
  onPageChange,
}) {
  const { t } = useTranslation();
  return (
    <section className='partner-apply-section' aria-labelledby='partner-mine'>
      <div className='partner-apply-history-head'>
        <h2 id='partner-mine'>{t('我的提交')}</h2>
        <span className='partner-apply-history-hint'>
          {t('提交后不能修改，如需更正请重新提交。')}
        </span>
      </div>
      <div
        className='partner-apply-card partner-apply-history'
        aria-busy={loading}
      >
        {error ? (
          <div className='partner-apply-history-state'>
            <Banner
              type='danger'
              closeIcon={null}
              description={error}
              style={{ width: '100%' }}
            />
            <Button onClick={onRetry} loading={loading}>
              {t('重试')}
            </Button>
          </div>
        ) : loading && items.length === 0 ? (
          <div className='partner-apply-history-state'>
            <Spin tip={t('加载中')} />
          </div>
        ) : items.length === 0 ? (
          <div className='partner-apply-history-state'>
            <Empty
              image={
                <IllustrationNoContent style={{ width: 120, height: 120 }} />
              }
              darkModeImage={
                <IllustrationNoContentDark
                  style={{ width: 120, height: 120 }}
                />
              }
              description={t('暂无提交')}
            />
          </div>
        ) : (
          <Spin spinning={loading}>
            {items.map((item) => (
              <PartnerRecord key={item.id} item={item} />
            ))}
            {total > pageSize && (
              <div className='partner-apply-pagination'>
                <Pagination
                  size='small'
                  currentPage={page}
                  pageSize={pageSize}
                  total={total}
                  onPageChange={onPageChange}
                />
              </div>
            )}
          </Spin>
        )}
      </div>
    </section>
  );
}
