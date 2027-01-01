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

import React, { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { ArrowUpRight, Check, Gift } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { API } from '../../helpers/apiCore';
import { INVITE_PROMOTION } from '../../helpers/invitePromotion';
import { publicMetrics } from '../common/PublicOverview';
import WorldMapArt from '../common/WorldMapArt';
import './InviteBenefits.css';

export default function InviteBenefits() {
  const { t, i18n } = useTranslation();
  const [overview, setOverview] = useState(null);
  useEffect(() => {
    let active = true;
    API.get('/api/home_page_content?invite=1', {
      skipGlobalLoading: true,
      skipErrorHandler: true,
    })
      .then(({ data }) => {
        if (active && data?.success && !data.data) setOverview(data);
      })
      .catch(() => {
        // Optional public data must never block the registration form.
      });
    return () => {
      active = false;
    };
  }, []);

  const { metrics } = publicMetrics(overview?.stats, i18n.language, t);
  const rate = overview?.invite_rate;
  const points = [
    t('一个 Key 调用 Claude、GPT、Gemini'),
    t('兼容 OpenAI 与 Claude 接口，Claude Code、Cursor 直接接入'),
    t('每次调用的用量与花费都可查'),
  ];
  return (
    <section className='invite-benefits' aria-label={t('元衡优势')}>
      <WorldMapArt />
      <div className='invite-benefits__content'>
        {Number.isFinite(rate) && rate > 0 && rate <= 1 && (
          <p className='invite-benefits__reward'>
            <Gift size={16} aria-hidden='true' />
            <span>{t('邀请好友，充值返佣')}</span>
            <strong>
              {rate.toLocaleString(i18n.language, {
                style: 'percent',
                maximumFractionDigits: 4,
              })}
            </strong>
            <span>{t('可提现')}</span>
          </p>
        )}
        <h1>
          {t(INVITE_PROMOTION.title)}
          <span>{t(INVITE_PROMOTION.subtitle)}</span>
        </h1>
        <ul className='invite-benefits__points'>
          {points.map((point) => (
            <li key={point}>
              <Check size={18} aria-hidden='true' />
              {point}
            </li>
          ))}
        </ul>
        <div className='invite-benefits__actions'>
          <Link to='/pricing' target='_blank' rel='noopener noreferrer'>
            {t('先看模型与价格')} <ArrowUpRight size={15} aria-hidden='true' />
          </Link>
        </div>
        {metrics.length >= 2 && (
          <dl className='invite-benefits__stats'>
            {metrics.map(([label, value]) => (
              <div key={label}>
                <dt>{label}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
        )}
      </div>
      <div className='invite-benefits__character' aria-hidden='true'>
        {['upper', 'lower'].map((part) => (
          <img
            key={part}
            className={`invite-benefits__figure-${part}`}
            src='/images/yuanheng-invite-character-front.webp'
            alt=''
            width='480'
            height='1024'
            decoding='async'
            fetchpriority='high'
            draggable='false'
          />
        ))}
      </div>
    </section>
  );
}
