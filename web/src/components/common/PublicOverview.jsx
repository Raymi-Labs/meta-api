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
import { Download } from 'lucide-react';
import clientIcon from '../../pages/Home/yuanheng-client.png';
import mcodeIcon from '../../pages/Home/mcode.png';

export function publicMetrics(stats, language, t) {
  const {
    served_users_min: users,
    operating_years: years,
    model_count: models,
  } = stats || {};
  const isCount = (value) => Number.isSafeInteger(value) && value > 0;
  const modelCount = isCount(models) ? models.toLocaleString(language) : null;
  const metrics = [];
  if (isCount(users)) {
    const amount = new Intl.NumberFormat(language, {
      notation: 'compact',
      roundingMode: 'trunc',
      maximumFractionDigits: 1,
    }).format(users);
    metrics.push([t('累计服务用户'), amount + '+']);
  }
  if (isCount(years)) {
    const duration = new Intl.NumberFormat(language, {
      style: 'unit',
      unit: 'year',
      unitDisplay: 'long',
    }).format(years);
    metrics.push([t('稳定运营'), duration + '+']);
  }
  if (modelCount) {
    metrics.push([
      t('模型广场收录'),
      t('{{count}} 款').replace('{{count}}', modelCount),
    ]);
  }
  return { metrics, modelCount };
}

export function ClientDownloads({
  className,
  t,
  newTab = false,
  clientDescription,
  mcodeDescription,
}) {
  const linkProps = newTab
    ? { target: '_blank', rel: 'noopener noreferrer' }
    : {};
  return (
    <div className={className}>
      <div>
        <img src={clientIcon} width='48' height='48' alt='' />
        <div>
          <h2>
            <Link
              {...linkProps}
              to='/download'
              aria-label={t('下载元衡客户端')}
            >
              {t('元衡客户端')}
              <Download size={18} aria-hidden='true' />
            </Link>
          </h2>
          <p>
            {clientDescription ??
              t(
                '桌面版可为 Claude Code、Codex 等工具自动配置 API 地址、认证信息和默认模型。',
              )}
          </p>
        </div>
      </div>
      <div>
        <img src={mcodeIcon} width='48' height='48' alt='' />
        <div>
          <h2>
            <Link
              {...linkProps}
              to='/download?product=mcode'
              aria-label={t('下载 Mcode')}
            >
              Mcode <Download size={18} aria-hidden='true' />
            </Link>
          </h2>
          <p>
            {mcodeDescription ??
              t(
                '在 Git 项目中，把同一任务发给多个模型，分别查看各自的代码改动。',
              )}
          </p>
        </div>
      </div>
    </div>
  );
}
