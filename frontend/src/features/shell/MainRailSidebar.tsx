import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  BarChart3,
  BookMarked,
  BookOpen,
  Bot,
  ChevronDown,
  ChevronRight,
  FileCode2,
  HeartPulse,
  KeyRound,
  Monitor,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Server,
  Settings,
  ShieldCheck,
  Sparkles,
  Terminal,
} from 'lucide-react';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, cleanHost, windowDrag, windowMaximize } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import './MainRailSidebar.css';

const RAIL_WIDTH_KEY = 'ohlao_rail_width_v2';
const RAIL_MORE_OPEN_KEY = 'ohlao_rail_more_open_v1';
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

function readSavedMoreOpen(): boolean {
  try {
    return window.localStorage.getItem(RAIL_MORE_OPEN_KEY) === '1';
  } catch {
    return false;
  }
}

export function MainRailSidebar() {
  const {
    state,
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
    setLocalProxyDrawerOpen,
    updateInfo,
    logs,
    logDrawerOpen,
    setLogDrawerOpen,
    sidebarCollapsed,
    toggleSidebarCollapsed,
  } = useApp();

  const [moreOpen, setMoreOpen] = useState<boolean>(readSavedMoreOpen);
  const [agentExpanded, setAgentExpanded] = useState<boolean>(true);
  const [railWidth, setRailWidth] = useState<number>(readSavedRailWidth);
  const [resizing, setResizing] = useState(false);
  const [todayCostUsd, setTodayCostUsd] = useState<number | null>(null);
  const resizeStartRef = useRef<{ x: number; w: number } | null>(null);

  useEffect(() => {
    let cancelled = false;
    const loadDailyCost = () => {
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
    loadDailyCost();
    const timer = window.setInterval(loadDailyCost, 120_000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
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

  const hasNewVer = Boolean(updateInfo?.updateAvailable || updateInfo?.hasUpdate);
  const localProxyEnabled = Boolean(state?.brand?.localProxyEnabled);
  const todayCostLabel = formatTodayCost(todayCostUsd);
  const brandName = state?.brand?.displayName || state?.brand?.appName || 'OHLAO 助手';
  const appVer = state?.version || '';
  const epHost = cleanHost(state?.endpoint);
  const latestLog = logs[logs.length - 1];
  const logDotTone =
    latestLog?.level === 'err' ? 'err' : latestLog?.level === 'warn' ? 'warn' : epHost ? 'ok' : '';

  const installedCount = useMemo(
    () => (state?.platforms ?? []).filter((p) => p.installed || p.configured).length,
    [state?.platforms],
  );

  const providerCount = useMemo(
    () => (state?.officialAccounts?.length ?? 0) + (state?.keys?.length ?? 0),
    [state?.officialAccounts?.length, state?.keys?.length],
  );

  const activeTool = useMemo(
    () => (state?.platforms ?? []).find((p) => p.id === selectedPlatform) ?? null,
    [state?.platforms, selectedPlatform],
  );

  const moreCount = localProxyEnabled ? 4 : 3;
  const isMoreActive =
    activeTab === 'enhance' || (activeTab === 'memory' && memorySection === 'guard');

  return (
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
        {/* Top Hero: Agent (本机 + active tool breadcrumb) */}
        <div className="rail-agent-block">
          <div className={`rail-agent-card${activeTab === 'main' ? ' is-active' : ''}`}>
            <button
              type="button"
              className="rail-agent-main-btn"
              title={sidebarCollapsed ? 'Agent · 本机' : '返回 Agent 总览'}
              onClick={openAgentHome}
            >
              <Bot size={15} strokeWidth={1.9} className="rail-nav-ico" />
              {!sidebarCollapsed && <span className="rail-agent-title">Agent</span>}
            </button>
            {!sidebarCollapsed && (
              <button
                type="button"
                className="rail-agent-chev"
                aria-expanded={agentExpanded}
                aria-label={agentExpanded ? '收起 Agent 子项' : '展开 Agent 子项'}
                onClick={() => setAgentExpanded((v) => !v)}
              >
                {agentExpanded ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
              </button>
            )}
          </div>

          {!sidebarCollapsed && agentExpanded && (
            <div className="rail-agent-children">
              <button
                type="button"
                className={`rail-sub-row${activeTab === 'main' && agentView === 'home' ? ' active' : ''}`}
                onClick={openAgentHome}
              >
                <Monitor size={13.5} strokeWidth={1.85} className="rail-nav-ico" />
                <span className="rail-nav-label">本机</span>
                {installedCount > 0 && <span className="rail-nav-metric">{installedCount}</span>}
              </button>
              {activeTab === 'main' && agentView === 'detail' && activeTool && (
                <button
                  type="button"
                  className="rail-sub-row active"
                  onClick={() => openClientZone(activeTool.id)}
                >
                  <PlatformLogo id={activeTool.id} size={14} />
                  <span className="rail-nav-label">{activeTool.name}</span>
                </button>
              )}
            </div>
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

        {/* 2. 我的模型 */}
        <nav className="rail-group" aria-label="我的模型">
          {!sidebarCollapsed && <div className="rail-group-label">我的模型</div>}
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
        </nav>

        {/* 3. 观测 */}
        <nav className="rail-group" aria-label="观测">
          {!sidebarCollapsed && <div className="rail-group-label">观测</div>}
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
  );
}
