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

import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useIsMobile } from '../../../../hooks/common/useIsMobile';

const scrollBehavior = () =>
  window.matchMedia('(prefers-reduced-motion: reduce)').matches
    ? 'instant'
    : 'smooth';

const SettingsNavigation = ({ showSidebar, showCheckin }) => {
  const { t } = useTranslation();
  const mobile = useIsMobile();
  const navRef = useRef(null);
  const jumpTimer = useRef(null);
  const [active, setActive] = useState('binding');

  const sections = useMemo(() => {
    const items = [
      { key: 'binding', label: t('账户绑定') },
      { key: 'security', label: t('安全设置') },
      { key: 'preferences', label: t('偏好设置') },
      { key: 'notification', label: t('通知配置') },
      { key: 'pricing', label: t('价格设置') },
      { key: 'privacy', label: t('隐私设置') },
    ];
    if (showSidebar) items.push({ key: 'sidebar', label: t('边栏设置') });
    return items;
  }, [showSidebar, t]);

  // 只移动导航自身，避免将正文和全局页头一起滚动。
  useEffect(() => {
    const nav = navRef.current;
    const item = nav.querySelector('[aria-current]');
    if (!item) return;
    const reveal = () => {
      if (nav.scrollWidth <= nav.clientWidth) return;
      const bounds = nav.getBoundingClientRect();
      const button = item.getBoundingClientRect();
      nav.scrollBy({
        left: (button.left + button.right - bounds.left - bounds.right) / 2,
        behavior: scrollBehavior(),
      });
    };
    const observer = new ResizeObserver(reveal);
    observer.observe(nav);
    observer.observe(item);
    return () => observer.disconnect();
  }, [active, sections]);

  useEffect(() => {
    const nav = navRef.current;
    const root = mobile ? window : nav.closest('.app-workspace');
    if (!root) return;
    const scroller = mobile ? document.scrollingElement : root;
    const targets = sections.map(({ key }) =>
      document.getElementById(`personal-section-${key}`),
    );
    let frame;
    const update = () => {
      if (jumpTimer.current !== null) return;
      const bottom =
        scroller.scrollTop > 0 &&
        scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop <= 4;
      // 横栏下方留出分区标题的内边距，短分区在页尾也能高亮。
      const threshold = nav.getBoundingClientRect().bottom + 32;
      let index = sections.length - 1;
      if (!bottom) {
        while (
          index > 0 &&
          (!targets[index] ||
            targets[index].getBoundingClientRect().top > threshold)
        ) {
          index--;
        }
      }
      setActive(sections[index].key);
    };
    const unlock = () => {
      window.clearTimeout(jumpTimer.current);
      jumpTimer.current = null;
    };
    const schedule = () => {
      if (jumpTimer.current !== null) {
        // 支持没有 scrollend 的浏览器。跳转经过其他分区时保留点击项。
        window.clearTimeout(jumpTimer.current);
        jumpTimer.current = window.setTimeout(unlock, 160);
        return;
      }
      window.cancelAnimationFrame(frame);
      frame = window.requestAnimationFrame(update);
    };
    const onKey = (event) => {
      if (
        [
          'ArrowUp',
          'ArrowDown',
          'PageUp',
          'PageDown',
          'Home',
          'End',
          ' ',
        ].includes(event.key)
      ) {
        unlock();
      }
    };
    update();
    root.addEventListener('scroll', schedule, { passive: true });
    root.addEventListener('scrollend', unlock);
    root.addEventListener('touchstart', unlock, { passive: true });
    root.addEventListener('wheel', unlock, { passive: true });
    window.addEventListener('keydown', onKey);
    window.addEventListener('resize', schedule);
    return () => {
      unlock();
      window.cancelAnimationFrame(frame);
      root.removeEventListener('scroll', schedule);
      root.removeEventListener('scrollend', unlock);
      root.removeEventListener('touchstart', unlock);
      root.removeEventListener('wheel', unlock);
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('resize', schedule);
    };
  }, [mobile, sections]);

  const jump = (key) => {
    const section = document.getElementById(`personal-section-${key}`);
    if (!section) return;
    setActive(key);
    window.clearTimeout(jumpTimer.current);
    jumpTimer.current = window.setTimeout(() => {
      jumpTimer.current = null;
    }, 800);
    if (key === 'binding' && !showCheckin) {
      const root = mobile ? window : navRef.current.closest('.app-workspace');
      root?.scrollTo({ top: 0, behavior: scrollBehavior() });
    } else {
      section.scrollIntoView({ block: 'start', behavior: scrollBehavior() });
    }
  };

  return (
    <nav className='personal-settings-nav' aria-label={t('个人设置')}>
      <div className='personal-settings-nav-items' ref={navRef}>
        {sections.map(({ key, label }) => (
          <button
            key={key}
            type='button'
            className={`personal-settings-nav-item${active === key ? ' is-active' : ''}`}
            aria-current={active === key ? 'location' : undefined}
            aria-controls={`personal-section-${key}`}
            onClick={() => jump(key)}
          >
            {label}
          </button>
        ))}
      </div>
    </nav>
  );
};

export default SettingsNavigation;
