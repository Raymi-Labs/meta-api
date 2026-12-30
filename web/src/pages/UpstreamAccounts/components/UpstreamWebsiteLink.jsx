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
import { ExternalLink } from 'lucide-react';
import { getUpstreamAccountWebsiteUrl } from '../utils';

const stopCardEvent = (event) => event.stopPropagation();

export default function UpstreamWebsiteLink({
  url,
  children,
  className = 'text-semi-color-text-0',
  kind = 'account',
  t,
}) {
  const href = getUpstreamAccountWebsiteUrl(url);
  if (!href) return children;
  return (
    <a
      href={href}
      target='_blank'
      rel='noopener noreferrer'
      onClick={stopCardEvent}
      onKeyDown={stopCardEvent}
      title={t('打开网站 {{url}}', { url: href })}
      data-upstream-account-link={href}
      data-site-kind={kind}
      className={`group inline-flex max-w-full min-w-0 items-center gap-1 no-underline transition-colors hover:text-semi-color-primary hover:underline ${className}`}
    >
      {children}
      <ExternalLink
        size={13}
        className='shrink-0 opacity-50 transition-opacity group-hover:opacity-100'
        aria-hidden='true'
      />
    </a>
  );
}

export function MonitoredSiteName({ site, kind, t }) {
  const url =
    site.scheme && site.host ? `${site.scheme}://${site.host}` : site.host;
  return (
    <UpstreamWebsiteLink url={url} kind={kind} t={t}>
      <span className='truncate text-sm font-semibold'>
        {site.name || site.host}
      </span>
    </UpstreamWebsiteLink>
  );
}
