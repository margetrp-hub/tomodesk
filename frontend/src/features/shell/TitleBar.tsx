import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
  ArrowUpCircle,
  BarChart3,
  Blocks,
  Brain,
  Copy,
  Layers,
  Minus,
  Settings,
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
import type { TopTabId } from '@/shared/types';
import { NotificationCenter } from './NotificationCenter';

interface NavTabDef {
  id: TopTabId;
  label: string;
  shortLabel: string;
  shortcut: string;
  Icon: React.ComponentType<{ size?: number; strokeWidth?: number }>;
}

const NAV_TABS: NavTabDef[] = [
  { id: 'main', label: '我的工具', shortLabel: '工具', shortcut: 'Ctrl+1', Icon: Layers },
  { id: 'usage', label: '额度与用量', shortLabel: '额度', shortcut: 'Ctrl+2', Icon: BarChart3 },
  { id: 'memory', label: '记忆与图谱', shortLabel: '记忆', shortcut: 'Ctrl+4', Icon: Brain },
  { id: 'enhance', label: '桌宠与外观', shortLabel: '桌宠', shortcut: 'Ctrl+5', Icon: Sparkles },
  { id: 'plugins', label: '插件与工坊', shortLabel: '工坊', shortcut: 'Ctrl+3', Icon: Blocks },
];

const RESIZE_EDGES: ResizeEdge[] = ['n', 's', 'w', 'e', 'nw', 'ne', 'sw', 'se'];

export function TitleBar() {
  const {
    state,
    activeTab,
    setActiveTab,
    openDiyItem,
    settingsModal,
    openSettingsModal,
    updateInfo,
    setUpdatePromptOpen,
  } = useApp();

  const [maximized, setMaximized] = useState(false);

  const tablistRef = useRef<HTMLDivElement | null>(null);
  const tabRefs = useRef<Record<string, HTMLButtonElement | null>>({});
  const [indicator, setIndicator] = useState<{ left: number; width: number; ready: boolean }>({
    left: 0,
    width: 0,
    ready: false,
  });

  const syncIndicator = () => {
    const btn = tabRefs.current[activeTab];
    if (!btn) return;
    setIndicator({ left: btn.offsetLeft, width: btn.offsetWidth, ready: true });
  };

  useLayoutEffect(() => {
    syncIndicator();
  }, [activeTab]);

  useEffect(() => {
    const onResize = () => syncIndicator();
    window.addEventListener('resize', onResize);
    let ro: ResizeObserver | null = null;
    if (typeof ResizeObserver !== 'undefined' && tablistRef.current) {
      ro = new ResizeObserver(() => syncIndicator());
      ro.observe(tablistRef.current);
    }
    return () => {
      window.removeEventListener('resize', onResize);
      ro?.disconnect();
    };
  }, [activeTab]);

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

        <nav
          ref={tablistRef}
          className="ohlao-nav-tabs"
          role="tablist"
          aria-label="主工作区切换"
        >
          <span
            className={`ohlao-nav-ind${indicator.ready ? ' visible' : ''}`}
            style={{ width: indicator.width, transform: `translateX(${indicator.left}px)` }}
            aria-hidden="true"
          />
          {NAV_TABS.map(({ id, label, shortLabel, shortcut, Icon }) => {
            const active = activeTab === id;
            return (
              <button
                key={id}
                ref={(el) => {
                  tabRefs.current[id] = el;
                }}
                type="button"
                role="tab"
                aria-selected={active}
                data-nav={id}
                className={`ohlao-nav-tab${active ? ' active' : ''}`}
                title={`${label} (${shortcut})`}
                onClick={() => {
                  if (id === 'enhance') {
                    openDiyItem('pet');
                  } else {
                    setActiveTab(id);
                  }
                }}
              >
                <Icon size={14} strokeWidth={1.9} />
                <span className="ohlao-tab-full">{label}</span>
                <span className="ohlao-tab-short" aria-hidden="true">{shortLabel}</span>
              </button>
            );
          })}
        </nav>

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

          <NotificationCenter />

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
