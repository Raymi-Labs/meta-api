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

import React, { useEffect, useMemo, useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router-dom';
import {
  Apple,
  ArrowLeft,
  ArrowDown,
  CheckCircle2,
  BookOpen,
  ChevronDown,
  Download,
  Laptop,
  RefreshCw,
  ShieldCheck,
} from 'lucide-react';
import { usePublicTranslation } from '../../helpers/publicLocale';
import {
  detectDesktopOS,
  formatDesktopDownloadSize,
  normalizeDesktopDownloadCatalog,
  normalizeMcodeDownloadCatalog,
  orderDesktopDownloadPackages,
} from './desktopDownload';
import clientIcon from '../Home/yuanheng-client.png';
import mcodeIcon from '../Home/mcode.png';
import './DesktopDownload.css';
import AndroidDownloadCard from './AndroidDownloadCard';

const packagePresentation = (item, t) => {
  if (item.id === 'macos-arm64') {
    return {
      Icon: Apple,
      title: t('macOS · Apple 芯片'),
      action: t('下载 DMG'),
    };
  }
  if (item.id === 'macos-x64') {
    return {
      Icon: Laptop,
      title: t('macOS · Intel 芯片'),
      action: t('下载 DMG'),
    };
  }
  return {
    Icon: Laptop,
    title: t('Windows · 64 位'),
    action: t('下载安装程序'),
  };
};

const formatReleaseDate = (value, language) => {
  if (!value) return '';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '';
  return new Intl.DateTimeFormat(language, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
  }).format(date);
};

function desktopInstructions(mcode, t) {
  return mcode
    ? [
        {
          title: t('登录 Mcode，准备编程工具'),
          body: t(
            '用元衡账号登录 Mcode，在设置中按需安装 Claude Code 或 Codex CLI。',
          ),
          tip: t('无需另装元衡客户端。等所选工具安装完成，再打开项目。'),
        },
        {
          title: t('在 Git 项目中新建会话'),
          body: t(
            '打开受 Git 管理的项目，确认基准分支（如 main）。要从同一起点比较多个模型，请新建会话。',
          ),
        },
        {
          title: t('按住 Shift 点击，追加模型'),
          body: t(
            '在输入框旁选好第一个模型。如果列表收起，重新打开后按住 Shift 点击第二个模型。看到两个模型名称后，再发送任务。',
          ),
          tip: t('普通点击会替换当前模型。按住 Shift 再点已选模型可取消选择。'),
          example: t(
            '为搜索框添加清空按钮。点击后清空文字，并让光标回到搜索框。',
          ),
        },
        {
          title: t('分别查看代码改动'),
          body: t(
            '发送一次任务，每个模型会在独立的 Git 工作树中运行。分别打开各个会话，查看代码改动。',
          ),
          tip: t(
            '按同一要求测试各个版本，再决定保留哪些改动。若只有部分任务启动，先检查已有会话再重试。',
          ),
        },
      ]
    : [
        {
          title: t('登录并同步模型'),
          body: t('登录元衡账号，同步可用模型和分组。'),
          tip: t(
            '按需安装桌面应用（Claude Desktop 或 Codex Desktop）或命令行工具（Claude Code 或 Codex CLI）。',
          ),
        },
        {
          title: t('在工作台配置工具'),
          body: t(
            '在工作台选择已安装的工具，点击「配置」，自动填好 API 地址和密钥。',
          ),
          tip: t('如果列表里没有该工具，点击「重新检测」，确认安装路径。'),
        },
        {
          title: t('重启工具，验证连接'),
          body: t('按提示重启工具。以后可在工作台直接切换模型。'),
          tip: t(
            '在刚配置的工具中新建对话，发送下面的问题。若没有收到回答，检查模型和分组是否可用。',
          ),
          example: t('请用一句话解释 Git 分支的作用。'),
        },
      ];
}

// Keep localized key names in the translated sentence and mark up only the key.
function GuideTitle({ title }) {
  return title
    .split(/(Shift|Umschalt|Maiusc|Mayús|Maj)/)
    .map((part, i) => (i % 2 ? <kbd key={i}>{part}</kbd> : part));
}

function DesktopGuide({ steps, t }) {
  const [initiallyOpen] = useState(
    () =>
      typeof window !== 'undefined' &&
      window.matchMedia('(min-width: 881px)').matches,
  );
  return (
    <div className='desktop-guide-column'>
      <details className='desktop-guide' open={initiallyOpen}>
        <summary>
          <BookOpen size={20} aria-hidden='true' />
          {t('快速开始')}
          <ChevronDown size={18} aria-hidden='true' />
        </summary>
        <ol>
          {steps.map(({ title }) => (
            <li key={title}>
              <strong>
                <GuideTitle title={title} />
              </strong>
            </li>
          ))}
        </ol>
      </details>
      <a className='desktop-guide-jump' href='#desktop-manual'>
        {t('详细使用说明')} <ArrowDown aria-hidden='true' size={16} />
      </a>
    </div>
  );
}

function DesktopManual({ steps, t, mcode }) {
  const { hash } = useLocation();
  useEffect(() => {
    if (hash === '#desktop-manual')
      document.getElementById('desktop-manual')?.scrollIntoView();
  }, [hash]);
  return (
    <section className='desktop-manual' aria-labelledby='desktop-manual'>
      <h2 id='desktop-manual' tabIndex={-1}>
        {mcode ? 'Mcode' : t('元衡客户端')} · {t('桌面版使用说明')}
      </h2>
      <ol>
        {steps.map(({ title, body, tip, example }) => (
          <li key={title}>
            <h3>
              <span>
                <GuideTitle title={title} />
              </span>
            </h3>
            <div>
              <p>{body}</p>
              {tip && <p>{tip}</p>}
              {example && <blockquote>{example}</blockquote>}
            </div>
          </li>
        ))}
      </ol>
    </section>
  );
}

const DownloadPanel = ({ mcode }) => {
  const { t, language } = usePublicTranslation();
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState({ status: 'loading', catalog: null });
  const detectedOS = useMemo(
    () => detectDesktopOS(typeof navigator === 'undefined' ? {} : navigator),
    [],
  );

  useEffect(() => {
    const controller = new AbortController();
    setState({ status: 'loading', catalog: null });
    const loadCatalog = async () => {
      try {
        const response = await fetch(
          mcode ? '/mcode/downloads.json' : '/desktop/update/downloads.json',
          {
            cache: 'no-cache',
            credentials: 'same-origin',
            headers: { Accept: 'application/json' },
            signal: controller.signal,
          },
        );
        if (!response.ok) {
          setState({
            status: !mcode && response.status === 404 ? 'unavailable' : 'error',
            catalog: null,
          });
          return;
        }
        const payload = await response.json();
        const catalog = mcode
          ? normalizeMcodeDownloadCatalog(payload)
          : normalizeDesktopDownloadCatalog(payload, window.location.origin);
        setState({ status: 'ready', catalog });
      } catch (error) {
        if (error?.name !== 'AbortError') {
          setState({ status: 'error', catalog: null });
        }
      }
    };
    loadCatalog();
    return () => controller.abort();
  }, [attempt, mcode]);

  const packages = useMemo(
    () =>
      state.catalog
        ? orderDesktopDownloadPackages(state.catalog.packages, detectedOS)
        : [],
    [detectedOS, state.catalog],
  );
  const releaseDate = formatReleaseDate(state.catalog?.pubDate, language);

  return (
    <section
      className='desktop-download-installers'
      aria-label={t('选择安装包')}
      aria-live='polite'
    >
      <div className='desktop-download-panel-heading'>
        {state.catalog && (
          <div
            className='desktop-download-release'
            aria-label={t('桌面版当前发布版本')}
          >
            <span>
              {mcode ? 'Mcode' : 'Desktop'} v{state.catalog.version}
            </span>
            {releaseDate && <small>{releaseDate}</small>}
            {!mcode && <em>{t('最新稳定版')}</em>}
          </div>
        )}

        {detectedOS === 'macos' && (
          <p>{t('检测到 macOS，请根据芯片类型选择。')}</p>
        )}
        {detectedOS === 'windows' && (
          <p>{t('检测到 Windows，已优先显示对应版本。')}</p>
        )}
      </div>

      {state.status === 'loading' && (
        <div
          className='desktop-download-grid'
          aria-label={t('正在获取最新版本')}
        >
          {[0, 1, 2].map((item) => (
            <div className='desktop-download-card is-loading' key={item}>
              <span />
              <strong />
              <i />
            </div>
          ))}
        </div>
      )}

      {state.status === 'ready' && (
        <div className='desktop-download-grid'>
          {packages.map((item) => {
            const presentation = packagePresentation(item, t);
            const Icon = presentation.Icon;
            const recommended =
              detectedOS === 'windows' && item.id === 'windows-x64';
            return (
              <article
                className={`desktop-download-card${recommended ? ' is-recommended' : ''}`}
                key={item.id}
              >
                <div className='desktop-download-card-top'>
                  <span className='desktop-download-platform-icon'>
                    <Icon size={24} />
                  </span>
                  {recommended && (
                    <span className='desktop-download-recommended'>
                      <CheckCircle2 size={14} />
                      {t('推荐版本')}
                    </span>
                  )}
                </div>
                <div className='desktop-download-file'>
                  <h2>{presentation.title}</h2>
                  <div className='desktop-download-file-meta'>
                    <span>{formatDesktopDownloadSize(item.size)}</span>
                    <span>{item.format.toUpperCase()}</span>
                  </div>
                  <code title={item.filename}>{item.filename}</code>
                </div>
                <div className='desktop-download-links'>
                  <a
                    className='desktop-download-action'
                    href={item.url}
                    download={item.filename}
                    aria-label={`${mcode ? 'Mcode · ' : ''}${presentation.title} · ${presentation.action}`}
                  >
                    <Download size={18} />
                    {presentation.action}
                  </a>
                  {item.backups.length > 0 && (
                    <div className='desktop-download-backups'>
                      <span>{t('备用线路')}</span>
                      {item.backups.map((source) => (
                        <a
                          key={source.label}
                          href={source.url}
                          download={item.filename}
                          aria-label={`${mcode ? 'Mcode · ' : ''}${presentation.title} · ${source.label}`}
                        >
                          {source.label}
                        </a>
                      ))}
                    </div>
                  )}
                </div>
                {item.sha256 && (
                  <details className='mcode-checksum'>
                    <summary>{t('查看安装包校验信息')}</summary>
                    <span>SHA-256</span>
                    <code>{item.sha256}</code>
                  </details>
                )}
              </article>
            );
          })}
        </div>
      )}

      {(state.status === 'unavailable' || state.status === 'error') && (
        <div className='desktop-download-empty'>
          <span className='desktop-download-empty-icon'>
            <RefreshCw size={25} />
          </span>
          <h3>
            {state.status === 'unavailable'
              ? t('客户端暂未开放下载')
              : t('暂时无法获取下载信息')}
          </h3>
          <p>
            {state.status === 'unavailable'
              ? t('当前还没有可公开下载的稳定版本，请稍后再来。')
              : t('网络或更新服务暂时不可用，请稍后重试。')}
          </p>
          <button
            type='button'
            onClick={() => setAttempt((value) => value + 1)}
          >
            <RefreshCw size={17} />
            {t('重新加载')}
          </button>
          {mcode && (
            <a className='mcode-fallback' href='https://meta-api.com/mcode/'>
              {t('下载 Mcode')} ↗
            </a>
          )}
        </div>
      )}
    </section>
  );
};

const DesktopDownload = () => {
  const { t } = usePublicTranslation();
  const [params] = useSearchParams();
  const mcode = params.get('product') === 'mcode';
  const steps = desktopInstructions(mcode, t);
  const productUrl = (showMcode) => {
    const query = new URLSearchParams(params);
    if (showMcode) query.set('product', 'mcode');
    else query.delete('product');
    return { pathname: '/download', search: query.toString() };
  };
  return (
    <main className='desktop-download-page'>
      <div className='desktop-download-glow desktop-download-glow-one' />
      <div className='desktop-download-glow desktop-download-glow-two' />
      <section
        className='desktop-download-shell'
        aria-labelledby='download-title'
      >
        <Link className='desktop-download-back' to='/'>
          <ArrowLeft size={17} />
          {t('返回首页')}
        </Link>

        <div className='desktop-download-hero'>
          <h1 id='download-title'>
            {mcode ? t('下载 Mcode') : t('下载元衡客户端')}
          </h1>
          <p className='desktop-download-shared'>
            {t('两款客户端可独立使用，共用元衡账号和余额。')}
          </p>
          <nav
            className='desktop-download-products'
            aria-label={t('下载客户端')}
          >
            <Link
              to={productUrl(false)}
              aria-current={!mcode ? 'page' : undefined}
            >
              <img src={clientIcon} alt='' width='28' height='28' />
              <span>
                <strong>{t('元衡客户端')}</strong>
                <small>{t('自动配置 Claude Code、Codex 等工具')}</small>
              </span>
              {!mcode && <CheckCircle2 size={18} aria-hidden='true' />}
            </Link>
            <Link
              to={productUrl(true)}
              aria-current={mcode ? 'page' : undefined}
            >
              <img src={mcodeIcon} alt='' width='24' height='24' />
              <span>
                <strong>Mcode</strong>
                <small>{t('多模型并行处理同一任务')}</small>
              </span>
              {mcode && <CheckCircle2 size={18} aria-hidden='true' />}
            </Link>
          </nav>
        </div>
        <div className='desktop-download-content'>
          <div className='desktop-download-panel desktop-download-setup'>
            <DesktopGuide steps={steps} t={t} />
            <DownloadPanel key={mcode ? 'mcode' : 'yuanheng'} mcode={mcode} />
          </div>
          <DesktopManual mcode={mcode} t={t} steps={steps} />
          {!mcode && <AndroidDownloadCard t={t} />}
        </div>
        {!mcode && (
          <div className='desktop-download-trust'>
            <span>
              <ShieldCheck size={19} />
              {t('安装包由元衡平台直接托管')}
            </span>
            <span>
              <CheckCircle2 size={19} />
              {t('桌面版支持应用内自动更新')}
            </span>
          </div>
        )}
      </section>
    </main>
  );
};

export default DesktopDownload;
