import React, { useEffect, useState } from 'react';
import {
  ArrowUpCircle,
  Copy,
  Minus,
  Sparkles,
  Square,
  X,
} from 'lucide-react';
import {
  cleanHost,
  windowDrag,
  windowHideTray,
  windowMaximize,
  windowMinimize,
  windowResize,
  type ResizeEdge,
} from '@/lib/api';
import { useApp } from '@/store/AppContext';
import { NotificationCenter } from './NotificationCenter';

const RESIZE_EDGES: ResizeEdge[] = ['n', 's', 'w', 'e', 'nw', 'ne', 'sw', 'se'];

export function TitleBar() {
  const {
    state,
    activeTab,
    openDiyItem,
    updateInfo,
    setUpdatePromptOpen,
  } = useApp();

  const [maximized, setMaximized] = useState(false);

  const handleMouseDown = (e: React.MouseEvent<HTMLElement>) => {
    if (e.detail >= 2) return;
    const target = e.target as HTMLElement | null;
    if (target?.closest('button, .ohlao-nav-tabs, .ohlao-winbtns')) return;
    windowDrag();
  };

  const handleDoubleClick = async (e: React.MouseEvent<HTMLElement>) => {
    const target = e.target as HTMLElement | null;
    if (target?.closest('button, .ohlao-nav-tabs, .ohlao-winbtns')) return;
    const res = await windowMaximize();
    if (typeof res.maximized === 'boolean') setMaximized(res.maximized);
  };

  const handleToggleMax = async () => {
    const res = await windowMaximize();
    if (typeof res.maximized === 'boolean') setMaximized(res.maximized);
  };

  const epHost = cleanHost(state?.endpoint);
  const appVer = state?.version || '';
  const brandName = state?.brand?.displayName || state?.brand?.appName || 'TomoDesk';
  const hasNewVer = Boolean(updateInfo?.updateAvailable || updateInfo?.hasUpdate);

  useEffect(() => {
    if (brandName) {
      document.title = brandName;
    }
  }, [brandName]);

  return (
    <>
      {RESIZE_EDGES.map((edge) => (
        <div
          key={edge}
          className={`ohlao-rz ohlao-rz-${edge}`}
          onMouseDown={() => windowResize(edge)}
          aria-hidden="true"
        />
      ))}

      <header
        className="ohlao-titlebar ui-window-drag"
        onMouseDown={handleMouseDown}
        onDoubleClick={handleDoubleClick}
      >
        <div className="ohlao-brand">
          <div className="ohlao-logo" aria-hidden="true">
            <svg width="21" height="21" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeLinecap="round">
              <circle cx="12" cy="12" r="6.6" strokeWidth="2.05" />
              <path d="M12 3.4v2.4M12 18.2v2.4M3.4 12h2.4M18.2 12h2.4" strokeWidth="1.75" opacity="0.88" />
              <circle cx="16.7" cy="7.5" r="1.8" fill="currentColor" stroke="none" />
            </svg>
          </div>
          <div className="ohlao-brand-meta">
            <span className="ohlao-brand-name">{brandName}</span>
            <span
              className="ohlao-brand-node"
              title={`当前版本 v${appVer}${epHost ? ` · 节点 ${epHost}` : ''}${state?.pinnedEndpoint ? '（已锁定）' : ''}`}
            >
              <span className={`ohlao-dot ${epHost ? 'ok' : 'warn'}`} />
              <span>{hasNewVer && updateInfo?.latestVersion ? `v${appVer} / v${updateInfo.latestVersion}` : appVer ? `v${appVer}` : ''}</span>
            </span>
          </div>
        </div>

        <div className="ohlao-winbtns">
          {hasNewVer && (
            <button
              type="button"
              className="ohlao-update-pill"
              title={`发现新版本 v${updateInfo?.latestVersion ?? ''}`}
              onClick={() => setUpdatePromptOpen(true)}
            >
              <ArrowUpCircle size={13} strokeWidth={2} />
              <span>升级 v{updateInfo?.latestVersion ?? ''}</span>
            </button>
          )}

          <button
            type="button"
            className={`ohlao-toolbox-btn${activeTab === 'enhance' ? ' active' : ''}`}
            data-testid="topbar-appearance-btn"
            title="端外观工坊"
            onClick={() => openDiyItem('themes')}
          >
            <Sparkles size={13} strokeWidth={1.9} />
            <span>外观工坊</span>
          </button>

          <NotificationCenter />

          <div className="ohlao-vsep" aria-hidden="true" />

          <button
            type="button"
            className="ohlao-icon-btn"
            title="最小化"
            aria-label="最小化"
            onClick={windowMinimize}
          >
            <Minus size={14} strokeWidth={1.8} />
          </button>

          <button
            type="button"
            className="ohlao-icon-btn"
            title={maximized ? '还原窗口' : '最大化窗口'}
            aria-label={maximized ? '还原窗口' : '最大化窗口'}
            onClick={handleToggleMax}
          >
            {maximized ? <Copy size={12} strokeWidth={1.8} /> : <Square size={12} strokeWidth={1.8} />}
          </button>

          <button
            type="button"
            className="ohlao-icon-btn danger"
            title="收起至系统托盘（右键托盘可彻底退出）"
            aria-label="收起至托盘"
            onClick={() => windowHideTray(state?.os)}
          >
            <X size={14} strokeWidth={1.8} />
          </button>
        </div>
      </header>
    </>
  );
}
