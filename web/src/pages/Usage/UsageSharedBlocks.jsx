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

import React, { useEffect, useRef, useState } from 'react';
import { Progress, Tag } from '@douyinfe/semi-ui';
import { renderQuota } from '../../helpers';
import {
  formatConcurrencyLabel,
  formatWindowLimitShort,
} from '../../helpers/render';
import { getSiteLanguageSnapshot } from '../../helpers/siteLanguage';

function formatNumber(value) {
  const num = Number(value || 0);
  if (!Number.isFinite(num)) return '0';
  if (num >= 1e9) return `${(num / 1e9).toFixed(1)}B`;
  if (num >= 1e6) return `${(num / 1e6).toFixed(1)}M`;
  if (num >= 1e3) return `${(num / 1e3).toFixed(1)}K`;
  return String(num);
}

function formatTimestamp(ts) {
  if (!ts || ts === 0) return null;
  return new Date(ts * 1000).toLocaleString(getSiteLanguageSnapshot().language);
}

function formatExactNumber(value) {
  const num = Number(value || 0);
  if (!Number.isFinite(num)) return '0';
  return num.toLocaleString(getSiteLanguageSnapshot().language);
}

function getCacheSummaryText(record, t) {
  const cacheReadTokens = Number(record?.cache_read_tokens || 0);
  const cacheWriteTokens = Number(record?.cache_write_tokens || 0);

  if (cacheReadTokens > 0 && cacheWriteTokens > 0) {
    return `${t('缓存读')} ${formatExactNumber(cacheReadTokens)} · ${t(
      '写',
    )} ${formatExactNumber(cacheWriteTokens)}`;
  }
  if (cacheReadTokens > 0) {
    return `${t('缓存读')} ${formatExactNumber(cacheReadTokens)}`;
  }
  if (cacheWriteTokens > 0) {
    return `${t('缓存写')} ${formatExactNumber(cacheWriteTokens)}`;
  }
  return '';
}

function getRuntimeLimitText(source, t) {
  const maxConcurrency = Number(source?.max_concurrency || 0);
  const windowRequestLimit = Number(source?.window_request_limit || 0);
  const windowSeconds = Number(source?.window_seconds || 0);
  const parts = [];

  if (maxConcurrency > 0) {
    parts.push(formatConcurrencyLabel(maxConcurrency, t));
  }
  if (windowRequestLimit > 0 && windowSeconds > 0) {
    parts.push(formatWindowLimitShort(windowSeconds, windowRequestLimit, t));
  }

  return parts.length ? parts.join(' · ') : t('无限制');
}

function getRuntimeProgressColor(pct) {
  if (pct > 90) return 'var(--semi-color-danger)';
  if (pct >= 70) return 'var(--semi-color-warning)';
  return 'var(--semi-color-primary)';
}

function formatCountdown(remainMs) {
  if (remainMs <= 0) return null;
  const totalSec = Math.ceil(remainMs / 1000);
  const min = Math.floor(totalSec / 60);
  const sec = totalSec % 60;
  return `${String(min).padStart(2, '0')}:${String(sec).padStart(2, '0')}`;
}

function RuntimeLimitPanel({ data, t }) {
  const maxConcurrency = Number(data?.max_concurrency || 0);
  const windowRequestLimit = Number(data?.window_request_limit || 0);
  const windowSeconds = Number(data?.window_seconds || 0);
  const rs = data?.runtime_status || {};

  const currentConcurrency = Number(rs.current_concurrency || 0);
  const windowUsed = Number(rs.window_used || 0);
  const windowEndMs = Number(rs.window_end_ms || 0);
  const serverNowMs = Number(rs.server_now_ms || 0);

  const hasConcurrency = maxConcurrency > 0;
  const hasWindow = windowRequestLimit > 0 && windowSeconds > 0;

  const [countdown, setCountdown] = useState('');
  const offsetRef = useRef(0);

  useEffect(() => {
    if (!hasWindow || !windowEndMs || !serverNowMs) {
      setCountdown('');
      return;
    }
    offsetRef.current = Date.now() - serverNowMs;
    const tick = () => {
      const adjusted = Date.now() - offsetRef.current;
      const remain = windowEndMs - adjusted;
      if (remain <= 0) {
        setCountdown(t('窗口已重置'));
      } else {
        setCountdown(formatCountdown(remain) + ' ' + t('后重置'));
      }
    };
    tick();
    const id = setInterval(tick, 1000);
    return () => clearInterval(id);
  }, [hasWindow, windowEndMs, serverNowMs, t]);

  if (!hasConcurrency && !hasWindow) {
    return (
      <div className='usage-meta-item' style={{ gridColumn: 'span 1' }}>
        <span className='usage-meta-item__label'>{t('运行限制')}</span>
        <span className='usage-meta-item__value'>
          <Tag color='green'>{t('无限制')}</Tag>
        </span>
      </div>
    );
  }

  const concurrencyPct = hasConcurrency
    ? Math.min((currentConcurrency / maxConcurrency) * 100, 100)
    : 0;
  const windowPct = hasWindow
    ? Math.min((windowUsed / windowRequestLimit) * 100, 100)
    : 0;

  return (
    <div className='usage-meta-item usage-meta-item--runtime'>
      <span className='usage-meta-item__label'>{t('运行限制')}</span>
      <div className='usage-runtime-panel'>
        {hasConcurrency && (
          <div className='usage-runtime-item'>
            <div className='usage-runtime-item__header'>
              <span>{t('当前并发')}</span>
              <span className='usage-runtime-item__value'>
                {currentConcurrency}/{maxConcurrency}
              </span>
            </div>
            <Progress
              percent={concurrencyPct}
              size='small'
              stroke={getRuntimeProgressColor(concurrencyPct)}
              showInfo={false}
              style={{ height: 6 }}
            />
          </div>
        )}
        {hasWindow && (
          <div className='usage-runtime-item'>
            <div className='usage-runtime-item__header'>
              <span>{t('窗口请求')}</span>
              <span className='usage-runtime-item__value'>
                {windowUsed}/{windowRequestLimit}
              </span>
            </div>
            <Progress
              percent={windowPct}
              size='small'
              stroke={getRuntimeProgressColor(windowPct)}
              showInfo={false}
              style={{ height: 6 }}
            />
            {countdown && (
              <span className='usage-runtime-countdown'>{countdown}</span>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

function OverviewCard({ label, value, sub }) {
  return (
    <div className='usage-overview-card'>
      <div className='usage-overview-card__label'>{label}</div>
      <div className='usage-overview-card__value'>{value}</div>
      {sub ? <div className='usage-overview-card__sub'>{sub}</div> : null}
    </div>
  );
}

function ProgressBlock({ label, value, percent, helper, tone = 'blue' }) {
  return (
    <div className={`usage-progress usage-progress--${tone}`}>
      <div className='usage-progress__top'>
        <span>{label}</span>
        <strong>{value}</strong>
      </div>
      <div className='usage-progress__track'>
        <div
          className='usage-progress__fill'
          style={{ width: `${percent}%` }}
        />
      </div>
      {helper ? <div className='usage-progress__helper'>{helper}</div> : null}
    </div>
  );
}

function ShareBreakdown({ items, emptyText }) {
  const validItems = items.filter(
    (item) =>
      item.alwaysVisible ||
      item.unavailable ||
      Number(item.rawValue || 0) > 0 ||
      Number(item.percent || 0) > 0,
  );

  if (!validItems.length) {
    return <div className='usage-placeholder'>{emptyText}</div>;
  }

  return (
    <div className='usage-share-breakdown'>
      <div className='usage-share-breakdown__list'>
        {validItems.map((item) => (
          <div
            className={`usage-share-breakdown__row ${item.unavailable ? 'is-unavailable' : ''}`}
            key={item.key}
          >
            <div className='usage-share-breakdown__top'>
              <div className='usage-share-breakdown__label'>
                <span
                  className={`usage-share-breakdown__dot usage-share-breakdown__dot--${item.tone || 'blue'} ${item.unavailable ? 'is-unavailable' : ''}`}
                />
                <div className='usage-share-breakdown__label-text'>
                  <strong>{item.label}</strong>
                  {item.meta ? <span>{item.meta}</span> : null}
                </div>
              </div>
              <div className='usage-share-breakdown__value'>
                <strong>{item.value}</strong>
                {!item.unavailable ? (
                  <span>{item.percent.toFixed(1)}%</span>
                ) : null}
              </div>
            </div>
            {!item.unavailable ? (
              <div className='usage-share-breakdown__track'>
                <div
                  className={`usage-share-breakdown__fill usage-share-breakdown__fill--${item.tone || 'blue'}`}
                  style={{ width: `${item.percent}%` }}
                />
              </div>
            ) : null}
          </div>
        ))}
      </div>
    </div>
  );
}

function MetaItem({ label, value }) {
  return (
    <div className='usage-meta-item'>
      <span className='usage-meta-item__label'>{label}</span>
      <strong className='usage-meta-item__value'>{value}</strong>
    </div>
  );
}

function formatUsageQuota(value) {
  return renderQuota(value, 2, { groupThousands: true });
}
export {
  formatUsageQuota,
  formatNumber,
  formatTimestamp,
  formatExactNumber,
  getCacheSummaryText,
  getRuntimeLimitText,
  RuntimeLimitPanel,
  OverviewCard,
  ProgressBlock,
  ShareBreakdown,
  MetaItem,
};
