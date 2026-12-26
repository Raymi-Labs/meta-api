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

import HeaderBar from './headerbar';
import { Layout } from '@douyinfe/semi-ui';
import App from '../../App';
import ErrorBoundary from '../common/ErrorBoundary';
import React, {
  lazy,
  Suspense,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useState,
} from 'react';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import { useNotifications } from '../../hooks/common/useNotifications';
import { useTranslation } from 'react-i18next';
import { API } from '../../helpers/apiCore';
import { setStatusData, setUserData } from '../../helpers/data';
import {
  applyFreshSiteStatus,
  captureSiteStatusSnapshot,
  readCurrentSiteStatus,
} from '../../helpers/siteStatusRequest';
import { getLogo, getSystemName } from '../../helpers/storage';
import { showError } from '../../helpers/toast';
import { UserContext } from '../../context/User';
import { StatusContext } from '../../context/Status';
import { useLocation } from 'react-router-dom';
import { isModelDetailPath } from '../../helpers/modelDetailNavigation';
import GlobalTopProgress from '../common/ui/GlobalTopProgress';
import UserOnboarding from '../onboarding/UserOnboarding';
import RetirementNotices from './RetirementNotices';
import ContentSafetyNotice from '../content-safety/ContentSafetyNotice';
const { Sider, Content, Header } = Layout;
const SiderBar = lazy(() => import('./SiderBar'));

const PageLayout = () => {
  const [userState, userDispatch] = useContext(UserContext);
  const [statusState, statusDispatch] = useContext(StatusContext);
  const isMobile = useIsMobile();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const { i18n } = useTranslation();
  const location = useLocation();

  const isPersonalSettings = /^\/console\/personal\/?$/i.test(
    location.pathname,
  );
  const isConsoleRoute = /^\/console(?:\/|$)/i.test(location.pathname);
  const isDocsRoute = /^\/docs(?:\/|$)/i.test(location.pathname);

  const shouldInnerPadding =
    location.pathname.includes('/console') &&
    !location.pathname.startsWith('/console/chat');

  const isStandalonePage =
    /^\/(usage|appeal)\/?$/.test(location.pathname) ||
    /^\/enterprise\/console(?:\/|$)/i.test(location.pathname);
  const showSider = isConsoleRoute && (!isMobile || drawerOpen);
  const mobileDrawerOpen = isMobile && showSider;

  useLayoutEffect(() => {
    // 桌面端滚动右侧容器，手机端滚动窗口；切页都从顶部开始。
    document.querySelector('.app-workspace')?.scrollTo(0, 0);
    window.scrollTo(0, 0);
  }, [location.pathname]);

  // 首页若设置了自定义 home_page_content，自定义 HTML 自带顶部导航，
  // 全局 Header 与之并排会出现"双顶栏"。此时隐藏全局 Header，
  // 让自定义 landing 独立接管视觉。其他路径行为完全不变。
  const hideHeaderForCustomLanding = useMemo(() => {
    if (location.pathname !== '/') return false;
    try {
      return Boolean(localStorage.getItem('home_page_content'));
    } catch {
      return false;
    }
  }, [location.pathname]);

  // 顶栏跳转、浏览器后退和横竖屏切换也可能绕过侧栏链接。
  useLayoutEffect(() => {
    setDrawerOpen(false);
  }, [location.key, isMobile]);

  useEffect(() => {
    if (!mobileDrawerOpen) return;
    const dismiss = (event) => {
      if (event.key === 'Escape') setDrawerOpen(false);
    };
    document.addEventListener('keydown', dismiss);
    return () => document.removeEventListener('keydown', dismiss);
  }, [mobileDrawerOpen]);

  const notifications = useNotifications(
    statusState,
    isStandalonePage || hideHeaderForCustomLanding ? null : userState,
  );

  const loadUser = async () => {
    const storedUser = localStorage.getItem('user');
    if (!storedUser) {
      return;
    }

    try {
      const data = JSON.parse(storedUser);
      userDispatch({ type: 'login', payload: data });
    } catch (error) {
      // Ignore broken local cache and try refreshing from the server below.
    }

    try {
      const res = await API.get('/api/user/self');
      const { success, data } = res.data || {};
      if (success && data) {
        userDispatch({ type: 'login', payload: data });
        setUserData(data);
      }
    } catch (error) {
      // Keep the current local cache to avoid blocking the page on refresh failure.
    }
  };

  const loadStatus = async () => {
    const snapshot = await captureSiteStatusSnapshot();
    try {
      const res = await readCurrentSiteStatus(() =>
        API.get('/api/status', { disableDuplicate: true }),
      );
      if (!res) {
        await applyFreshSiteStatus(null, snapshot, statusDispatch, {
          persistStatusData: setStatusData,
        });
        return;
      }
      const { success, data } = res.data || {};
      if (success) {
        await applyFreshSiteStatus(data, snapshot, statusDispatch, {
          persistStatusData: setStatusData,
        });
      } else {
        showError('Unable to connect to server');
      }
    } catch (error) {
      showError('Failed to load status');
    }
  };

  useEffect(() => {
    loadUser().catch(console.error);
    loadStatus().catch(console.error);
    let systemName = getSystemName();
    if (systemName) {
      document.title = systemName;
    }
    let logo = getLogo();
    if (logo) {
      let linkElement = document.querySelector("link[rel~='icon']");
      if (linkElement) {
        linkElement.href = logo;
      }
    }
  }, [i18n]);

  if (isStandalonePage) {
    return (
      <>
        <GlobalTopProgress />
        <ContentSafetyNotice />
        <ErrorBoundary>
          <App />
        </ErrorBoundary>
      </>
    );
  }

  return (
    <Layout
      className='app-layout'
      style={{
        display: 'flex',
        flexDirection: 'column',
        overflow: isMobile ? 'visible' : 'hidden',
      }}
    >
      <GlobalTopProgress />
      {!hideHeaderForCustomLanding && (
        <Header
          style={{
            padding: 0,
            height: 'auto',
            lineHeight: 'normal',
            position: 'fixed',
            width: '100%',
            top: 0,
            zIndex: 100,
          }}
        >
          <HeaderBar
            notifications={notifications}
            onMobileMenuToggle={() => setDrawerOpen((prev) => !prev)}
            drawerOpen={mobileDrawerOpen}
          />
        </Header>
      )}
      <Layout
        style={{
          overflow: isMobile ? 'visible' : 'auto',
          display: 'flex',
          flexDirection: isMobile ? 'column' : 'row',
          paddingTop: hideHeaderForCustomLanding ? '0' : '64px',
          flex: '1 1 auto',
          minHeight: 0,
        }}
      >
        {mobileDrawerOpen && (
          <div
            className='app-sider-backdrop'
            aria-hidden='true'
            onClick={() => setDrawerOpen(false)}
          />
        )}
        {showSider && (
          <Sider
            className='app-sider'
            style={{
              position: isMobile ? 'fixed' : 'sticky',
              left: isMobile ? 0 : 'auto',
              top: isMobile ? '64px' : 0,
              zIndex: isMobile ? 99 : 'auto',
              border: 'none',
              paddingRight: '0',
              width: 'var(--sidebar-current-width)',
              minWidth: 'var(--sidebar-current-width)',
              maxWidth: 'var(--sidebar-current-width)',
              flex: '0 0 var(--sidebar-current-width)',
            }}
          >
            <Suspense fallback={null}>
              <SiderBar
                isMobile={isMobile}
                hasPendingStaffTickets={notifications.hasPendingStaffTickets}
                onNavigate={() => {
                  if (isMobile) setDrawerOpen(false);
                }}
              />
            </Suspense>
          </Sider>
        )}
        <Layout
          className='app-workspace'
          inert={mobileDrawerOpen ? '' : undefined}
          style={{
            flex: '1 1 auto',
            display: 'flex',
            flexDirection: 'column',
            minWidth: 0,
            minHeight: 0,
            overflowX: isMobile ? 'visible' : 'hidden',
            overflowY: isMobile ? 'visible' : 'auto',
          }}
        >
          <ContentSafetyNotice />
          {isConsoleRoute && userState?.user?.id && (
            <RetirementNotices
              key={userState.user.id}
              userId={userState.user.id}
            />
          )}
          <Content
            className={
              isPersonalSettings ? 'console-workspace-content' : undefined
            }
            style={{
              flex: '1 0 auto',
              overflowY:
                isMobile ||
                isDocsRoute ||
                isModelDetailPath(location.pathname) ||
                location.pathname === '/compare' ||
                isPersonalSettings
                  ? 'visible'
                  : 'hidden',
              WebkitOverflowScrolling: 'touch',
              padding: shouldInnerPadding ? (isMobile ? '5px' : '24px') : '0',
              position: 'relative',
            }}
          >
            <ErrorBoundary>
              <App />
            </ErrorBoundary>
            <UserOnboarding />
          </Content>
        </Layout>
      </Layout>
    </Layout>
  );
};

export default PageLayout;
