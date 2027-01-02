import React, { useEffect, useMemo, useState } from 'react';
import {
  ArrowUpCircle,
  BarChart3,
  BookMarked,
  ChevronDown,
  Copy,
  KeyRound,
  Minus,
  PictureInPicture2,
  Search,
  Server,
  Sparkles,
  Square,
  X,
} from 'lucide-react';
import { UiDropdownMenu, type UiMenuItem } from '@ai-design-system/react/primitives';
import {
  apiGet,
  windowDrag,
  windowHideTray,
  windowMaximize,
  windowMinimize,
  windowResize,
  windowToggleMini,
  type ResizeEdge,
} from '@/lib/api';
import { useApp } from '@/store/AppContext';
import { NotificationCenter } from './NotificationCenter';

const RESIZE_EDGES: ResizeEdge[] = ['n', 's', 'w', 'e', 'nw', 'ne', 'sw', 'se'];

function formatTodayCostCompact(usd: number | null): string {
  if (usd == null || !Number.isFinite(usd) || usd <= 0) return '';
  if (usd >= 100) return `$${Math.round(usd)}`;
  if (usd >= 10) return `$${usd.toFixed(1)}`;
  return `$${usd.toFixed(2)}`;
}

export function TitleBar() {
  const {
    state,
    activeTab,
    setActiveTab,
    memorySection,
    openMemorySection,
    pluginSection,
    openPluginSection,
    openUsageTab,
    openDiyItem,
    openSettingsModal,
    setLocalProxyDrawerOpen,
    updateInfo,
    setUpdatePromptOpen,
    setCommandPaletteOpen,
  } = useApp();

  const [maximized, setMaximized] = useState<boolean>(() =>
    Boolean((window as unknown as { __OHLAO_WIN_MAXIMIZED__?: boolean }).__OHLAO_WIN_MAXIMIZED__),
  );
  const [miniMode, setMiniMode] = useState<boolean>(() =>
    Boolean((window as unknown as { __OHLAO_WIN_MINI__?: boolean }).__OHLAO_WIN_MINI__),
  );
  const [todayCostUsd, setTodayCostUsd] = useState<number | null>(null);
  const [spotlight, setSpotlight] = useState<{ rect: DOMRect; tip: string } | null>(null);

  useEffect(() => {
    document.documentElement.classList.toggle('ohlao-mini-mode', miniMode);
    return () => {
      document.documentElement.classList.remove('ohlao-mini-mode');
    };
  }, [miniMode]);

  useEffect(() => {
    const onWinMax = (ev: Event) => {
      const detail = (ev as CustomEvent<{ maximized?: boolean }>).detail;
      if (typeof detail?.maximized === 'boolean') {
        setMaximized(detail.maximized);
      }
    };
    const onWinMini = (ev: Event) => {
      const detail = (ev as CustomEvent<{ mini?: boolean }>).detail;
      if (typeof detail?.mini === 'boolean') {
        setMiniMode(detail.mini);
      }
    };
    window.addEventListener('ohlao:win-maximized', onWinMax);
    window.addEventListener('ohlao:win-mini', onWinMini);
    return () => {
      window.removeEventListener('ohlao:win-maximized', onWinMax);
      window.removeEventListener('ohlao:win-mini', onWinMini);
    };
  }, []);

  useEffect(() => {
    let timer: number | null = null;
    const clearSpot = () => {
      if (timer !== null) {
        window.clearTimeout(timer);
        timer = null;
      }
      setSpotlight(null);
    };
    const onSpotlight = (ev: Event) => {
      const detail = (ev as CustomEvent<{ target?: string; tip?: string }>).detail;
      if (!detail?.target) return;
      window.setTimeout(() => {
        const el = document.querySelector<HTMLElement>(`[data-guide-target="${detail.target}"]`);
        if (!el) return;
        const rect = el.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) return;
        setSpotlight({ rect, tip: detail.tip || '点击这里开始操作' });
        if (timer !== null) window.clearTimeout(timer);
        timer = window.setTimeout(clearSpot, 4200);
      }, 90);
    };
    const onDismiss = () => clearSpot();
    window.addEventListener('ohlao:guide-spotlight', onSpotlight);
    window.addEventListener('pointerdown', onDismiss, { capture: true });
    window.addEventListener('keydown', onDismiss);
    return () => {
      clearSpot();
      window.removeEventListener('ohlao:guide-spotlight', onSpotlight);
      window.removeEventListener('pointerdown', onDismiss, { capture: true });
      window.removeEventListener('keydown', onDismiss);
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    let lastFetch = 0;
    const loadDailyCost = (force = false) => {
      if (!force && document.visibilityState === 'hidden') return;
      const now = Date.now();
      if (!force && now - lastFetch < 600_000) return;
      lastFetch = now;
      void apiGet<{
        totals?: { localTodayCostUsd?: number; todayCostUsd?: number };
      }>('/api/usage/summary')
        .then((res) => {
          if (cancelled || !res?.totals) return;
          const localVal = typeof res.totals.localTodayCostUsd === 'number' ? res.totals.localTodayCostUsd : 0;
          const gwVal = typeof res.totals.todayCostUsd === 'number' ? res.totals.todayCostUsd : 0;
          const best = Math.max(localVal, gwVal);
          setTodayCostUsd(best > 0 ? best : null);
        })
        .catch(() => {});
    };
    const onRefresh = () => loadDailyCost(true);
    const onVisible = () => {
      if (document.visibilityState === 'visible') loadDailyCost(false);
    };
    const initTimer = window.setTimeout(() => loadDailyCost(true), 2500);
    window.addEventListener('ohlao:usage-refresh', onRefresh);
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      cancelled = true;
      window.clearTimeout(initTimer);
      window.removeEventListener('ohlao:usage-refresh', onRefresh);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, []);

  const handleMouseDown = (e: React.MouseEvent<HTMLElement>) => {
    if (e.detail >= 2) return;
    const target = e.target as HTMLElement | null;
    if (target?.closest('button, a, [role="menu"], [role="menuitem"], .ohlao-top-nav, .ohlao-winbtns, .ohlao-caption-cmd')) return;
    windowDrag();
  };

  const handleDoubleClick = async (e: React.MouseEvent<HTMLElement>) => {
    const target = e.target as HTMLElement | null;
    if (target?.closest('button, a, [role="menu"], [role="menuitem"], .ohlao-top-nav, .ohlao-winbtns, .ohlao-caption-cmd')) return;
    const res = await windowMaximize();
    if (typeof res.maximized === 'boolean') setMaximized(res.maximized);
  };

  const handleToggleMax = async () => {
    const res = await windowMaximize();
    if (typeof res.maximized === 'boolean') setMaximized(res.maximized);
    if (miniMode) setMiniMode(false);
  };

  const handleToggleMini = async () => {
    const res = await windowToggleMini();
    if (typeof res.mini === 'boolean') {
      setMiniMode(res.mini);
      if (res.mini) setMaximized(false);
    } else {
      // Browser preview fallback: toggle responsive mini-screen shell layout
      setMiniMode((prev) => !prev);
    }
  };

  const brandName = state?.brand?.displayName || state?.brand?.appName || 'TomoDesk';
  const hasNewVer = Boolean(updateInfo?.updateAvailable || updateInfo?.hasUpdate);
  const localProxyEnabled = Boolean(state?.brand?.localProxyEnabled);
  const providerCount = useMemo(
    () => (state?.officialAccounts?.length ?? 0) + (state?.keys?.length ?? 0),
    [state?.officialAccounts?.length, state?.keys?.length],
  );
  const todayCostBadge = formatTodayCostCompact(todayCostUsd);
  const isMemoryActive = activeTab === 'memory' && memorySection !== 'guard';
  const isMoreActive = activeTab === 'enhance' || (activeTab === 'memory' && memorySection === 'guard');

  const moreMenuItems = useMemo<UiMenuItem[]>(() => {
    return [
      { id: 'guard', label: '安全护栏' },
      { id: 'appearance', label: '外观与桌宠' },
      { id: 'doctor', label: '环境体检' },
    ];
  }, []);

  const handleSelectMore = (id: string) => {
    if (id === 'guard') openMemorySection('guard');
    else if (id === 'appearance') openDiyItem('themes');
    else if (id === 'doctor') openSettingsModal('env');
  };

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
        className="ohlao-titlebar ohlao-desk-captionbar ui-window-drag"
        onMouseDown={handleMouseDown}
        onDoubleClick={handleDoubleClick}
      >
        <div className="ohlao-caption-left">
          <nav className="ohlao-top-nav" aria-label="全局功能导航">
            <button
              type="button"
              className={`ohlao-top-nav-btn${activeTab === 'providers' ? ' is-active' : ''}`}
              data-guide-target="top-providers"
              title="供应商与账号 (Ctrl+2)"
              onClick={() => setActiveTab('providers')}
            >
              <KeyRound size={13.5} strokeWidth={1.85} />
              <span>供应商</span>
              {providerCount > 0 && <span className="ohlao-top-nav-badge">{providerCount}</span>}
            </button>

            <button
              type="button"
              className={`ohlao-top-nav-btn${activeTab === 'usage' ? ' is-active' : ''}`}
              title={todayCostBadge ? `用量 · 今日 ${todayCostBadge} (Ctrl+3)` : '用量与观测 (Ctrl+3)'}
              onClick={() => openUsageTab('insights')}
            >
              <BarChart3 size={13.5} strokeWidth={1.85} />
              <span>用量</span>
              {todayCostBadge && <span className="ohlao-top-nav-badge">{todayCostBadge}</span>}
            </button>

            <button
              type="button"
              className={`ohlao-top-nav-btn${isMemoryActive ? ' is-active' : ''}`}
              data-guide-target="top-memory"
              title="记忆库 · 知识图谱 · 规则 (Ctrl+5)"
              onClick={() => openMemorySection(memorySection === 'guard' ? 'vault' : memorySection)}
            >
              <BookMarked size={13.5} strokeWidth={1.85} />
              <span>记忆与规则</span>
            </button>

            <button
              type="button"
              className={`ohlao-top-nav-btn${activeTab === 'plugins' ? ' is-active' : ''}`}
              data-guide-target="top-plugins"
              title="MCP 服务器与 Skills 技能 (Ctrl+4)"
              onClick={() => openPluginSection(pluginSection)}
            >
              <Server size={13.5} strokeWidth={1.85} />
              <span>扩展</span>
            </button>

            <UiDropdownMenu
              label="更多功能"
              items={moreMenuItems}
              onSelect={handleSelectMore}
              trigger={
                <button
                  type="button"
                  className={`ohlao-top-nav-btn${isMoreActive ? ' is-active' : ''}`}
                  data-testid="topbar-more-btn"
                  title="外观与桌宠 · 安全护栏 · 环境体检"
                >
                  <Sparkles size={13.5} strokeWidth={1.85} />
                  <span>更多</span>
                  <ChevronDown size={11.5} strokeWidth={1.9} />
                </button>
              }
            />
          </nav>
        </div>

        <div className="ohlao-winbtns">
          <button
            type="button"
            className="ohlao-caption-cmd"
            title="快速搜索与命令 (Ctrl+K)"
            onClick={() => setCommandPaletteOpen(true)}
          >
            <Search size={12.5} strokeWidth={1.9} />
            <span className="ohlao-caption-cmd-label">快速跳转…</span>
            <kbd className="ohlao-kbd">Ctrl K</kbd>
          </button>

          {hasNewVer && (
            <button
              type="button"
              className="ohlao-update-pill"
              title={`发现新版本 v${updateInfo?.latestVersion ?? ''}`}
              onClick={() => setUpdatePromptOpen(true)}
            >
              <ArrowUpCircle size={12.5} strokeWidth={2} />
              <span>升级 v{updateInfo?.latestVersion ?? ''}</span>
            </button>
          )}

          <NotificationCenter />

          <div className="ohlao-vsep" aria-hidden="true" />

          <button
            type="button"
            className={`ohlao-winbtn${miniMode ? ' is-active' : ''}`}
            data-testid="topbar-mini-btn"
            title={miniMode ? '退出略缩屏模式' : '略缩屏模式（置顶迷你浮窗）'}
            aria-label={miniMode ? '退出略缩屏模式' : '切换略缩屏模式'}
            aria-pressed={miniMode}
            onClick={() => void handleToggleMini()}
          >
            <PictureInPicture2 size={13} strokeWidth={1.75} />
          </button>

          <button
            type="button"
            className="ohlao-winbtn"
            title="最小化"
            aria-label="最小化"
            onClick={windowMinimize}
          >
            <Minus size={13.5} strokeWidth={1.7} />
          </button>

          <button
            type="button"
            className="ohlao-winbtn"
            title={maximized ? '还原' : '最大化'}
            aria-label={maximized ? '还原' : '最大化'}
            onClick={handleToggleMax}
          >
            {maximized ? <Copy size={11.5} strokeWidth={1.7} /> : <Square size={11.5} strokeWidth={1.7} />}
          </button>

          <button
            type="button"
            className="ohlao-winbtn close"
            title="关闭主窗（托盘轻量常驻）"
            aria-label="关闭主窗至托盘"
            onClick={() => windowHideTray(state?.os)}
          >
            <X size={14} strokeWidth={1.75} />
          </button>
        </div>
      </header>
      {spotlight && (
        <div
          className="ohlao-guide-spotlight"
          aria-live="polite"
          style={{
            left: Math.max(4, spotlight.rect.left - 4),
            top: Math.max(4, spotlight.rect.top - 4),
            width: spotlight.rect.width + 8,
            height: spotlight.rect.height + 8,
          }}
        >
          <span className="ohlao-guide-spotlight-tip">{spotlight.tip}</span>
        </div>
      )}
    </>
  );
}
