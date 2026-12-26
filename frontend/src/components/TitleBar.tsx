import React, { useEffect, useState } from 'react';
import {
  ArrowUpCircle,
  Copy,
  Minus,
  Search,
  Settings,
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

const RESIZE_EDGES: ResizeEdge[] = ['n', 's', 'w', 'e', 'nw', 'ne', 'sw', 'se'];

export function TitleBar() {
  const {
    state,
    settingsModal,
    openSettingsModal,
    setCommandPaletteOpen,
    updateInfo,
    setUpdatePromptOpen,
  } = useApp();

  const [maximized, setMaximized] = useState(false);

  const handleMouseDown = (e: React.MouseEvent<HTMLElement>) => {
    if (e.detail >= 2) return;
    const target = e.target as HTMLElement | null;
    if (target?.closest('button, .ohlao-cmd-trigger, .ohlao-winbtns')) return;
    windowDrag();
  };

  const handleDoubleClick = async (e: React.MouseEvent<HTMLElement>) => {
    const target = e.target as HTMLElement | null;
    if (target?.closest('button, .ohlao-cmd-trigger, .ohlao-winbtns')) return;
    const res = await windowMaximize();
    if (typeof res.maximized === 'boolean') setMaximized(res.maximized);
  };

  const handleToggleMax = async () => {
    const res = await windowMaximize();
    if (typeof res.maximized === 'boolean') setMaximized(res.maximized);
  };

  const epHost = cleanHost(state?.endpoint);
  const appVer = state?.version || '3.6.0';
  const brandName = state?.brand?.displayName || state?.brand?.appName || 'TomoDesk · 伴桌';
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
              <span>{hasNewVer && updateInfo?.latestVersion ? `v${appVer} / v${updateInfo.latestVersion}` : `v${appVer}`}</span>
            </span>
          </div>
        </div>

        <button
          type="button"
          className="ohlao-cmd-trigger"
          title="全局命令面板 (Ctrl+K)"
          onClick={() => setCommandPaletteOpen(true)}
        >
          <Search size={14} strokeWidth={1.9} />
          <span className="ohlao-cmd-placeholder">搜索 AI 工具专区、KEY、MCP、记忆或主题…</span>
          <kbd className="ohlao-kbd">Ctrl+K</kbd>
        </button>

        <div className="ohlao-winbtns">
          {hasNewVer && (
            <button
              type="button"
              className="ohlao-update-pill"
              title={`发现新版本 v${updateInfo?.latestVersion ?? ''}，点击查看更新内容并确认升级`}
              onClick={() => setUpdatePromptOpen(true)}
            >
              <ArrowUpCircle size={13} strokeWidth={2} />
              <span>升级 v{updateInfo?.latestVersion ?? ''}</span>
            </button>
          )}

          <button
            type="button"
            className={`ohlao-icon-btn${settingsModal.open ? ' active' : ''}`}
            title="设置、云端账号与环境快照"
            aria-label="设置"
            data-testid="topbar-settings-btn"
            onClick={() => openSettingsModal('general')}
          >
            <Settings size={15} strokeWidth={1.85} />
          </button>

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
