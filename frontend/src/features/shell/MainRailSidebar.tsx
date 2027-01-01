import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  BarChart3,
  BookMarked,
  BookOpen,
  ChevronDown,
  ChevronRight,
  Download,
  EyeOff,
  FileCode2,
  GripVertical,
  HeartPulse,
  KeyRound,
  LayoutGrid,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Pin,
  PinOff,
  RotateCcw,
  Server,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Terminal,
} from 'lucide-react';
import { UiButton, UiDialog, UiSwitch } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, cleanHost, windowDrag, windowMaximize } from '@/lib/api';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import {
  isAppVisibleInSidebar,
  resolveSidebarApps,
  useSidebarAppsPrefs,
} from '@/lib/sidebarApps';
import { useApp } from '@/store/AppContext';
import type { PlatformInfo } from '@/shared/types';
import './MainRailSidebar.css';

const RAIL_WIDTH_KEY = 'ohlao_rail_width_v2';
const RAIL_MORE_OPEN_KEY = 'ohlao_rail_more_open_v1';
const RAIL_APPS_OPEN_KEY = 'ohlao_rail_apps_open_v1';
const RAIL_DEFAULT_WIDTH = 204;
const RAIL_MIN_WIDTH = 176;
const RAIL_MAX_WIDTH = 264;

function formatTodayCost(usd: number | null): string {
  if (usd == null || !Number.isFinite(usd) || usd <= 0) return '';
  if (usd >= 100) return `今日 $${Math.round(usd)}`;
  if (usd >= 10) return `今日 $${usd.toFixed(1)}`;
  return `今日 $${usd.toFixed(2)}`;
}

function readSavedRailWidth(): number {
  try {
    const n = Number(window.localStorage.getItem(RAIL_WIDTH_KEY));
    if (Number.isFinite(n) && n >= RAIL_MIN_WIDTH && n <= RAIL_MAX_WIDTH) {
      return Math.round(n);
    }
  } catch {
    // ignore
  }
  return RAIL_DEFAULT_WIDTH;
}

function readSavedFlag(key: string, fallback: boolean): boolean {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === '1') return true;
    if (raw === '0') return false;
  } catch {
    // ignore
  }
  return fallback;
}

export function MainRailSidebar() {
  const {
    state,
    platformOrder,
    reorderPlatforms,
    resetPlatformOrder,
    activeTab,
    setActiveTab,
    agentView,
    openAgentHome,
    selectedPlatform,
    openClientZone,
    pluginSection,
    openPluginSection,
    memorySection,
    openMemorySection,
    openUsageTab,
    openDiyItem,
    settingsModal,
    openSettingsModal,
    setInstallAppsOpen,
    setLocalProxyDrawerOpen,
    updateInfo,
    logs,
    logDrawerOpen,
    setLogDrawerOpen,
    sidebarCollapsed,
    toggleSidebarCollapsed,
    pushToast,
  } = useApp();

  const { prefs, togglePin, setAppVisible, resetPrefs } = useSidebarAppsPrefs();

  const [moreOpen, setMoreOpen] = useState<boolean>(() => readSavedFlag(RAIL_MORE_OPEN_KEY, false));
  const [appsExpanded, setAppsExpanded] = useState<boolean>(() => readSavedFlag(RAIL_APPS_OPEN_KEY, true));
  const [configOpen, setConfigOpen] = useState<boolean>(false);
  const [railWidth, setRailWidth] = useState<number>(readSavedRailWidth);
  const [resizing, setResizing] = useState(false);
  const [todayCostUsd, setTodayCostUsd] = useState<number | null>(null);
  const resizeStartRef = useRef<{ x: number; w: number } | null>(null);

  useEffect(() => {
    const onOpenConfig = () => setConfigOpen(true);
    window.addEventListener('ohlao:open-sidebar-apps-config', onOpenConfig);
    return () => window.removeEventListener('ohlao:open-sidebar-apps-config', onOpenConfig);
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
    // Defer initial cost fetch slightly so cold start stays snappy and avoids spawning insights worker eagerly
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

  useEffect(() => {
    if (!resizing) return;
    const onMove = (e: PointerEvent) => {
      const st = resizeStartRef.current;
      if (!st) return;
      const next = Math.max(RAIL_MIN_WIDTH, Math.min(RAIL_MAX_WIDTH, Math.round(st.w + (e.clientX - st.x))));
      setRailWidth(next);
    };
    const onUp = () => {
      setResizing(false);
      resizeStartRef.current = null;
      try {
        window.localStorage.setItem(RAIL_WIDTH_KEY, String(railWidth));
      } catch {
        // ignore
      }
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onUp);
    return () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      window.removeEventListener('pointercancel', onUp);
    };
  }, [resizing, railWidth]);

  useEffect(() => {
    if (resizing) return;
    try {
      window.localStorage.setItem(RAIL_WIDTH_KEY, String(railWidth));
    } catch {
      // ignore
    }
  }, [railWidth, resizing]);

  const toggleMore = () => {
    setMoreOpen((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem(RAIL_MORE_OPEN_KEY, next ? '1' : '0');
      } catch {
        // ignore
      }
      return next;
    });
  };

  const toggleAppsExpanded = () => {
    setAppsExpanded((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem(RAIL_APPS_OPEN_KEY, next ? '1' : '0');
      } catch {
        // ignore
      }
      return next;
    });
  };

  const hasNewVer = Boolean(updateInfo?.updateAvailable || updateInfo?.hasUpdate);
  const localProxyEnabled = Boolean(state?.brand?.localProxyEnabled);
  const todayCostLabel = formatTodayCost(todayCostUsd);
  const brandName = state?.brand?.displayName || state?.brand?.appName || 'OHLAO 助手';
  const appVer = state?.version || '';
  const epHost = cleanHost(state?.endpoint);
  const latestLog = logs[logs.length - 1];
  const logDotTone =
    latestLog?.level === 'err' ? 'err' : latestLog?.level === 'warn' ? 'warn' : epHost ? 'ok' : '';

  const sortedPlatforms = useMemo(
    () => sortPlatformsByTier(state?.platforms ?? [], platformOrder),
    [state?.platforms, platformOrder],
  );

  const sidebarApps = useMemo(
    () => resolveSidebarApps(sortedPlatforms, prefs),
    [sortedPlatforms, prefs],
  );

  const installedCount = sortedPlatforms.primary.length;

  const providerCount = useMemo(
    () => (state?.officialAccounts?.length ?? 0) + (state?.keys?.length ?? 0),
    [state?.officialAccounts?.length, state?.keys?.length],
  );

  const moreCount = localProxyEnabled ? 4 : 3;
  const isMoreActive =
    activeTab === 'enhance' || (activeTab === 'memory' && memorySection === 'guard');

  const moveAppInOrder = (list: PlatformInfo[], index: number, delta: -1 | 1) => {
    const target = index + delta;
    if (target < 0 || target >= list.length) return;
    const ids = list.map((p) => p.id);
    const [moved] = ids.splice(index, 1);
    ids.splice(target, 0, moved);
    const rest = sortedPlatforms.all
      .map((p) => p.id)
      .filter((id) => !ids.includes(id));
    reorderPlatforms([...ids, ...rest]);
  };

  const [dragPlatId, setDragPlatId] = useState<string>('');
  const [dragOverPlatId, setDragOverPlatId] = useState<string>('');

  const handleDropPlatform = (list: PlatformInfo[], targetId: string) => {
    if (!dragPlatId || dragPlatId === targetId) {
      setDragPlatId('');
      setDragOverPlatId('');
      return;
    }
    const ids = list.map((p) => p.id);
    const fromIdx = ids.indexOf(dragPlatId);
    const toIdx = ids.indexOf(targetId);
    if (fromIdx >= 0 && toIdx >= 0) {
      const [moved] = ids.splice(fromIdx, 1);
      ids.splice(toIdx, 0, moved);
      const rest = sortedPlatforms.all.map((p) => p.id).filter((id) => !ids.includes(id));
      reorderPlatforms([...ids, ...rest]);
    }
    setDragPlatId('');
    setDragOverPlatId('');
  };

  const handleQuickHide = (e: React.MouseEvent, plat: PlatformInfo) => {
    e.stopPropagation();
    const isInstalled = Boolean(plat.installed || plat.configured);
    setAppVisible(plat.id, false, isInstalled);
    pushToast({
      text: `已从左侧隐藏 ${plat.name}`,
      tone: 'default',
      durationMs: 5000,
      undoLabel: '撤销',
      onUndo: () => {
        setAppVisible(plat.id, true, isInstalled);
        pushToast({ text: `已恢复显示 ${plat.name}`, tone: 'ok', durationMs: 1800 });
      },
    });
  };

  const handleQuickPin = (e: React.MouseEvent, plat: PlatformInfo) => {
    e.stopPropagation();
    const wasPinned = sidebarApps.pinnedIds.has(plat.id.toLowerCase());
    togglePin(plat.id);
    pushToast({
      text: wasPinned ? `已取消固定 ${plat.name}` : `已固定 ${plat.name} 到顶部`,
      tone: 'ok',
      durationMs: 1800,
    });
  };

  const handleResetSidebarApps = () => {
    resetPrefs();
    resetPlatformOrder();
    pushToast({ text: '已恢复左侧应用默认显示与排序', tone: 'ok', durationMs: 2000 });
  };

  return (
    <>
      <aside
        className={`ohlao-sidebar rail-shell${sidebarCollapsed ? ' is-collapsed' : ''}${resizing ? ' is-resizing' : ''}`}
        style={sidebarCollapsed ? undefined : { width: railWidth }}
        aria-label="主导航"
      >
        {/* Top Integrated Draggable Desktop Brand Header (sidebar runs y=0 to bottom) */}
        <div
          className="rail-brand-drag ui-window-drag"
          onMouseDown={(e) => {
            if (e.detail >= 2) return;
            if ((e.target as HTMLElement | null)?.closest('button')) return;
            windowDrag();
          }}
          onDoubleClick={() => void windowMaximize()}
        >
          <div className="rail-brand-logo" aria-hidden="true">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeLinecap="round">
              <circle cx="12" cy="12" r="6.6" strokeWidth="2.1" />
              <path d="M12 3.4v2.4M12 18.2v2.4M3.4 12h2.4M18.2 12h2.4" strokeWidth="1.8" opacity="0.9" />
              <circle cx="16.7" cy="7.5" r="1.8" fill="currentColor" stroke="none" />
            </svg>
          </div>
          {!sidebarCollapsed && (
            <div className="rail-brand-meta">
              <span className="rail-brand-name">{brandName}</span>
              {appVer && (
                <span className="rail-brand-ver" title={epHost ? `节点 ${epHost}` : `版本 v${appVer}`}>
                  v{appVer}
                </span>
              )}
            </div>
          )}
        </div>

        <div className="rail-scroll">
          {/* Top Section: 我的应用（直达各客户端，支持固定 / 隐藏 / 配置） */}
          <div className="rail-apps-block">
            <div className={`rail-apps-head${activeTab === 'main' && agentView === 'home' ? ' is-active' : ''}`}>
              <button
                type="button"
                className="rail-apps-main-btn"
                title={sidebarCollapsed ? `全部应用 (${installedCount})` : '查看全部应用与快速上手'}
                onClick={openAgentHome}
              >
                <LayoutGrid size={14.5} strokeWidth={1.9} className="rail-nav-ico" />
                {!sidebarCollapsed && (
                  <>
                    <span className="rail-apps-title">全部应用</span>
                    {installedCount > 0 && <span className="rail-apps-count">{installedCount}</span>}
                  </>
                )}
              </button>
              {!sidebarCollapsed && (
                <div className="rail-apps-actions">
                  <button
                    type="button"
                    className="rail-mini-btn"
                    title="配置左侧应用（固定 / 隐藏 / 排序）"
                    aria-label="配置左侧应用"
                    data-testid="sidebar-apps-config-btn"
                    onClick={() => setConfigOpen(true)}
                  >
                    <SlidersHorizontal size={12.5} strokeWidth={1.85} />
                  </button>
                  <button
                    type="button"
                    className="rail-mini-btn"
                    aria-expanded={appsExpanded}
                    aria-label={appsExpanded ? '收起应用列表' : '展开应用列表'}
                    onClick={toggleAppsExpanded}
                  >
                    {appsExpanded ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                  </button>
                </div>
              )}
            </div>

            {(appsExpanded || sidebarCollapsed) && sidebarApps.visible.length > 0 && (
              <div className="rail-apps-list" role="list" aria-label="客户端应用列表">
                {(sidebarCollapsed ? sidebarApps.visible.slice(0, 6) : sidebarApps.visible).map((plat) => {
                  const isActive =
                    activeTab === 'main' && agentView === 'detail' && selectedPlatform === plat.id;
                  const isPinned = sidebarApps.pinnedIds.has(plat.id.toLowerCase());
                  const dotTone =
                    plat.mode === 'official' ? 'info' : plat.configured ? 'ok' : '';
                  const activeOffId = state?.activeOfficialAccounts?.[plat.id] || plat.activeOfficialAccountId || '';
                  const activeOff =
                    plat.mode === 'official'
                      ? (state?.officialAccounts ?? []).find(
                          (a) => a.platform === plat.id && (activeOffId ? a.id === activeOffId : Boolean(a.active)),
                        )
                      : undefined;
                  const boundKey =
                    plat.mode !== 'official' && plat.configured
                      ? (state?.keys ?? []).find((k) => k.id === plat.keyId)
                      : undefined;
                  let minPct: number | null = null;
                  for (const b of activeOff?.quota?.buckets ?? []) {
                    if (typeof b.remainingPct === 'number') {
                      minPct = minPct == null ? b.remainingPct : Math.min(minPct, b.remainingPct);
                    }
                  }
                  const statusTip =
                    plat.mode === 'official'
                      ? `官方模式${activeOff ? ` · ${activeOff.label || activeOff.email || ''}` : ''}${minPct !== null ? ` · 最低 ${Math.round(minPct)}%` : ''}`
                      : plat.configured
                        ? `中转${boundKey?.label ? ` · ${boundKey.label}` : ''}${plat.defaultModel ? ` · ${plat.defaultModel}` : ''}`
                        : '未配置';
                  const fullTip = `${plat.name}${isPinned ? '（已固定）' : ''} · ${statusTip}`;
                  return (
                    <div
                      key={plat.id}
                      role="listitem"
                      className={`rail-app-item${isActive ? ' active' : ''}${isPinned ? ' is-pinned' : ''}`}
                    >
                      <button
                        type="button"
                        className="rail-app-btn"
                        title={fullTip}
                        onClick={() => openClientZone(plat.id)}
                      >
                        <PlatformLogo id={plat.id} size={15} />
                        {!sidebarCollapsed && (
                          <>
                            <span className="rail-nav-label">{plat.name}</span>
                            <span className="rail-app-tail" aria-hidden="true">
                              {isPinned && <Pin size={10.5} strokeWidth={2} className="rail-pin-mark" />}
                              {dotTone && <span className={`ohlao-dot ${dotTone}`} />}
                            </span>
                          </>
                        )}
                      </button>

                      {!sidebarCollapsed && (
                        <div className="rail-app-acts">
                          <button
                            type="button"
                            className={`rail-app-act-btn${isPinned ? ' is-on' : ''}`}
                            title={isPinned ? '取消固定' : '固定到顶部'}
                            aria-label={isPinned ? `取消固定 ${plat.name}` : `固定 ${plat.name}`}
                            onClick={(e) => handleQuickPin(e, plat)}
                          >
                            {isPinned ? <PinOff size={11.5} /> : <Pin size={11.5} />}
                          </button>
                          <button
                            type="button"
                            className="rail-app-act-btn"
                            title="从左侧隐藏"
                            aria-label={`从左侧隐藏 ${plat.name}`}
                            onClick={(e) => handleQuickHide(e, plat)}
                          >
                            <EyeOff size={11.5} />
                          </button>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}

            {!sidebarCollapsed && appsExpanded && sidebarApps.hiddenInstalledCount > 0 && (
              <button
                type="button"
                className="rail-hidden-hint"
                onClick={() => setConfigOpen(true)}
              >
                <span>已隐藏 {sidebarApps.hiddenInstalledCount} 个应用 · 配置</span>
              </button>
            )}
          </div>

          {/* 1. 我的数据 */}
          <nav className="rail-group" aria-label="我的数据">
            {!sidebarCollapsed && <div className="rail-group-label">我的数据</div>}
            <button
              type="button"
              className={`rail-nav-row${activeTab === 'memory' && memorySection === 'vault' ? ' active' : ''}`}
              title="记忆库"
              onClick={() => openMemorySection('vault')}
            >
              <BookMarked size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
              {!sidebarCollapsed && <span className="rail-nav-label">记忆库</span>}
            </button>
            <button
              type="button"
              className={`rail-nav-row${activeTab === 'memory' && memorySection === 'graph' ? ' active' : ''}`}
              title="知识图谱"
              onClick={() => openMemorySection('graph')}
            >
              <Network size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
              {!sidebarCollapsed && <span className="rail-nav-label">知识图谱</span>}
            </button>
            <button
              type="button"
              className={`rail-nav-row${activeTab === 'memory' && memorySection === 'rules' ? ' active' : ''}`}
              title="规则"
              onClick={() => openMemorySection('rules')}
            >
              <FileCode2 size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
              {!sidebarCollapsed && <span className="rail-nav-label">规则</span>}
            </button>
          </nav>

          {/* 2. 模型与观测 */}
          <nav className="rail-group" aria-label="模型与观测">
            {!sidebarCollapsed && <div className="rail-group-label">模型与观测</div>}
            <button
              type="button"
              className={`rail-nav-row${activeTab === 'providers' ? ' active' : ''}`}
              title="供应商与账号"
              onClick={() => setActiveTab('providers')}
            >
              <KeyRound size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
              {!sidebarCollapsed && (
                <>
                  <span className="rail-nav-label">供应商</span>
                  {providerCount > 0 && <span className="rail-nav-metric">{providerCount}</span>}
                </>
              )}
            </button>
            <button
              type="button"
              className={`rail-nav-row${activeTab === 'usage' ? ' active' : ''}`}
              title={todayCostLabel ? `用量 · ${todayCostLabel}` : '用量'}
              onClick={() => openUsageTab('insights')}
            >
              <BarChart3 size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
              {!sidebarCollapsed && (
                <>
                  <span className="rail-nav-label">用量</span>
                  {todayCostLabel && <span className="rail-nav-metric">{todayCostLabel}</span>}
                </>
              )}
            </button>
          </nav>

          {/* 4. 扩展 */}
          <nav className="rail-group" aria-label="扩展">
            {!sidebarCollapsed && <div className="rail-group-label">扩展</div>}
            <button
              type="button"
              className={`rail-nav-row${activeTab === 'plugins' && pluginSection !== 'skills' ? ' active' : ''}`}
              title="MCP"
              onClick={() => openPluginSection('mcp')}
            >
              <Server size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
              {!sidebarCollapsed && <span className="rail-nav-label">MCP</span>}
            </button>
            <button
              type="button"
              className={`rail-nav-row${activeTab === 'plugins' && pluginSection === 'skills' ? ' active' : ''}`}
              title="Skills"
              onClick={() => openPluginSection('skills')}
            >
              <BookOpen size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
              {!sidebarCollapsed && <span className="rail-nav-label">Skills</span>}
            </button>
          </nav>

          {/* 5. 更多功能（默认折叠，不打扰主流程） */}
          <nav className="rail-group rail-more-group" aria-label="更多功能">
            {!sidebarCollapsed ? (
              <button
                type="button"
                className={`rail-more-toggle${isMoreActive ? ' has-active' : ''}`}
                aria-expanded={moreOpen}
                onClick={toggleMore}
              >
                <span>更多功能 {moreCount}</span>
                {moreOpen ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
              </button>
            ) : (
              <div className="rail-collapsed-sep" aria-hidden="true" />
            )}

            {(moreOpen || sidebarCollapsed || isMoreActive) && (
              <div className="rail-more-list">
                <button
                  type="button"
                  className={`rail-nav-row${activeTab === 'memory' && memorySection === 'guard' ? ' active' : ''}`}
                  title="安全护栏"
                  onClick={() => openMemorySection('guard')}
                >
                  <ShieldCheck size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
                  {!sidebarCollapsed && <span className="rail-nav-label">护栏</span>}
                </button>
                <button
                  type="button"
                  className={`rail-nav-row${activeTab === 'enhance' ? ' active' : ''}`}
                  title="外观与桌宠"
                  data-testid="sidebar-appearance-btn"
                  onClick={() => openDiyItem('themes')}
                >
                  <Sparkles size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
                  {!sidebarCollapsed && <span className="rail-nav-label">外观与桌宠</span>}
                </button>
                {localProxyEnabled && (
                  <button
                    type="button"
                    className="rail-nav-row"
                    title="本地网关"
                    onClick={() => setLocalProxyDrawerOpen(true)}
                  >
                    <Network size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
                    {!sidebarCollapsed && <span className="rail-nav-label">本地网关</span>}
                  </button>
                )}
                <button
                  type="button"
                  className="rail-nav-row"
                  title="环境体检"
                  onClick={() => openSettingsModal('env')}
                >
                  <HeartPulse size={14.5} strokeWidth={1.8} className="rail-nav-ico" />
                  {!sidebarCollapsed && <span className="rail-nav-label">环境体检</span>}
                </button>
              </div>
            )}
          </nav>
        </div>

        {/* Pinned Quiet Footer: 设置 + 日志 + 收起侧栏 */}
        <div className="rail-foot-bar">
          <button
            type="button"
            className={`rail-foot-btn${settingsModal.open ? ' active' : ''}`}
            data-testid="sidebar-settings-btn"
            title="设置"
            onClick={() => openSettingsModal('general')}
          >
            <span className="rail-foot-ico-wrap">
              <Settings size={14} strokeWidth={1.85} />
              {hasNewVer && <span className="rail-foot-dot" aria-hidden="true" />}
            </span>
            {!sidebarCollapsed && <span>设置</span>}
          </button>
          <button
            type="button"
            className={`rail-collapse-btn${logDrawerOpen ? ' active' : ''}`}
            title={latestLog ? `运行日志：${latestLog.text}` : '运行日志'}
            aria-label="运行日志"
            aria-expanded={logDrawerOpen}
            onClick={() => setLogDrawerOpen(!logDrawerOpen)}
          >
            <span className="rail-foot-ico-wrap">
              <Terminal size={13.5} strokeWidth={1.85} />
              {logDotTone && <span className={`rail-log-dot ${logDotTone}`} aria-hidden="true" />}
            </span>
          </button>
          <button
            type="button"
            className="rail-collapse-btn"
            title={sidebarCollapsed ? '展开侧栏 (Ctrl+B)' : '收起侧栏 (Ctrl+B)'}
            aria-label={sidebarCollapsed ? '展开侧栏' : '收起侧栏'}
            aria-expanded={!sidebarCollapsed}
            data-testid="sidebar-collapse-toggle"
            onClick={toggleSidebarCollapsed}
          >
            {sidebarCollapsed ? <PanelLeftOpen size={14} strokeWidth={1.85} /> : <PanelLeftClose size={14} strokeWidth={1.85} />}
          </button>
        </div>

        {!sidebarCollapsed && (
          <div
            className={`rail-resizer${resizing ? ' active' : ''}`}
            role="separator"
            aria-orientation="vertical"
            aria-label="拖拽调整侧栏宽度（双击恢复默认）"
            title="拖拽调整宽度，双击恢复默认"
            onPointerDown={(e) => {
              e.preventDefault();
              resizeStartRef.current = { x: e.clientX, w: railWidth };
              setResizing(true);
            }}
            onDoubleClick={() => setRailWidth(RAIL_DEFAULT_WIDTH)}
          />
        )}
      </aside>

      {/* Sidebar & Tray Apps Config Modal: 固定置顶 / 显示隐藏 / 调整顺序 */}
      <UiDialog
        open={configOpen}
        onOpenChange={setConfigOpen}
        title="配置左侧应用"
        description="控制左侧栏与托盘快捷面板展示的应用，支持固定置顶、隐藏与排序"
        footer={
          <div className="rail-cfg-footer">
            <UiButton variant="ghost" size="sm" onClick={handleResetSidebarApps}>
              <RotateCcw size={13} />
              <span>恢复默认</span>
            </UiButton>
            <div className="rail-cfg-footer-right">
              <UiButton
                variant="outline"
                size="sm"
                onClick={() => {
                  setConfigOpen(false);
                  setInstallAppsOpen(true);
                }}
              >
                <Download size={13} />
                <span>安装更多</span>
              </UiButton>
              <UiButton variant="primary" size="sm" onClick={() => setConfigOpen(false)}>
                完成
              </UiButton>
            </div>
          </div>
        }
      >
        <div className="rail-cfg-body">
          {sortedPlatforms.primary.length > 0 && (
            <section className="rail-cfg-sec">
              <div className="rail-cfg-sec-head">
                <span>已安装应用</span>
                <span className="rail-cfg-sec-cnt">{sortedPlatforms.primary.length}</span>
              </div>
              <div className="rail-cfg-list">
                {sortedPlatforms.primary.map((plat, idx) => {
                  const isPinned = sidebarApps.pinnedIds.has(plat.id.toLowerCase());
                  const isVisible = isAppVisibleInSidebar(plat, prefs);
                  return (
                    <div
                      key={plat.id}
                      className={`rail-cfg-row${!isVisible ? ' is-hidden' : ''}${dragOverPlatId === plat.id && dragPlatId !== plat.id ? ' is-drag-over' : ''}`}
                      draggable
                      onDragStart={(e) => {
                        setDragPlatId(plat.id);
                        e.dataTransfer.effectAllowed = 'move';
                      }}
                      onDragOver={(e) => {
                        if (!dragPlatId) return;
                        e.preventDefault();
                        if (dragOverPlatId !== plat.id) setDragOverPlatId(plat.id);
                      }}
                      onDragLeave={() => {
                        if (dragOverPlatId === plat.id) setDragOverPlatId('');
                      }}
                      onDrop={(e) => {
                        e.preventDefault();
                        handleDropPlatform(sortedPlatforms.primary, plat.id);
                      }}
                      onDragEnd={() => {
                        setDragPlatId('');
                        setDragOverPlatId('');
                      }}
                    >
                      <span className="rail-cfg-grip" title="按住拖拽排序" aria-hidden="true">
                        <GripVertical size={13} />
                      </span>
                      <PlatformLogo id={plat.id} size={18} />
                      <div className="rail-cfg-meta">
                        <span className="rail-cfg-name">{plat.name}</span>
                        <span className="rail-cfg-sub">
                          {isPinned
                            ? '已固定置顶'
                            : plat.mode === 'official'
                              ? '官方模式'
                              : plat.configured
                                ? '已配置'
                                : '已安装'}
                        </span>
                      </div>
                      <div className="rail-cfg-controls">
                        <button
                          type="button"
                          className="rail-cfg-icon-btn"
                          title="上移"
                          aria-label={`上移 ${plat.name}`}
                          disabled={idx === 0}
                          onClick={() => moveAppInOrder(sortedPlatforms.primary, idx, -1)}
                        >
                          <ArrowUp size={12.5} />
                        </button>
                        <button
                          type="button"
                          className="rail-cfg-icon-btn"
                          title="下移"
                          aria-label={`下移 ${plat.name}`}
                          disabled={idx === sortedPlatforms.primary.length - 1}
                          onClick={() => moveAppInOrder(sortedPlatforms.primary, idx, 1)}
                        >
                          <ArrowDown size={12.5} />
                        </button>
                        <button
                          type="button"
                          className={`rail-cfg-icon-btn${isPinned ? ' is-pinned' : ''}`}
                          title={isPinned ? '取消固定' : '固定到顶部'}
                          aria-label={isPinned ? `取消固定 ${plat.name}` : `固定 ${plat.name}`}
                          aria-pressed={isPinned}
                          onClick={() => togglePin(plat.id)}
                        >
                          <Pin size={12.5} />
                        </button>
                        <UiSwitch
                          size="sm"
                          label={`在左侧显示 ${plat.name}`}
                          hideLabel
                          checked={isVisible}
                          onCheckedChange={(checked) => setAppVisible(plat.id, checked, true)}
                        />
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          )}

          {sortedPlatforms.uninstalled.length > 0 && (
            <section className="rail-cfg-sec">
              <div className="rail-cfg-sec-head">
                <span>未安装应用（可手动固定到左侧）</span>
                <span className="rail-cfg-sec-cnt">{sortedPlatforms.uninstalled.length}</span>
              </div>
              <div className="rail-cfg-list">
                {sortedPlatforms.uninstalled.map((plat) => {
                  const isPinned = sidebarApps.pinnedIds.has(plat.id.toLowerCase());
                  const isVisible = isAppVisibleInSidebar(plat, prefs);
                  return (
                    <div key={plat.id} className={`rail-cfg-row${!isVisible ? ' is-hidden' : ''}`}>
                      <PlatformLogo id={plat.id} size={18} />
                      <div className="rail-cfg-meta">
                        <span className="rail-cfg-name">{plat.name}</span>
                        <span className="rail-cfg-sub">{isPinned ? '已固定置顶' : '未安装'}</span>
                      </div>
                      <div className="rail-cfg-controls">
                        <button
                          type="button"
                          className={`rail-cfg-icon-btn${isPinned ? ' is-pinned' : ''}`}
                          title={isPinned ? '取消固定' : '固定到顶部'}
                          aria-label={isPinned ? `取消固定 ${plat.name}` : `固定 ${plat.name}`}
                          aria-pressed={isPinned}
                          onClick={() => togglePin(plat.id)}
                        >
                          <Pin size={12.5} />
                        </button>
                        <UiSwitch
                          size="sm"
                          label={`在左侧显示 ${plat.name}`}
                          hideLabel
                          checked={isVisible}
                          onCheckedChange={(checked) => setAppVisible(plat.id, checked, false)}
                        />
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          )}
        </div>
      </UiDialog>
    </>
  );
}
