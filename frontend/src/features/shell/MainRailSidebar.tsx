import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  BarChart3,
  BookMarked,
  BookOpen,
  ChevronDown,
  ChevronRight,
  GripVertical,
  KeyRound,
  LayoutGrid,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  RefreshCw,
  RotateCcw,
  Server,
  Settings,
  ShieldCheck,
  Sparkles,
  Wrench,
} from 'lucide-react';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet } from '@/lib/api';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import { useApp } from '@/store/AppContext';
import type { PlatformInfo } from '@/shared/types';
import './MainRailSidebar.css';

const RAIL_WIDTH_KEY = 'ohlao_rail_width';
const RAIL_DEFAULT_WIDTH = 192;
const RAIL_MIN_WIDTH = 160;
const RAIL_MAX_WIDTH = 280;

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

export function MainRailSidebar() {
  const {
    state,
    activeTab,
    selectedPlatform,
    openClientZone,
    pluginSection,
    openPluginSection,
    memorySection,
    openMemorySection,
    openUsageTab,
    openCloudAccountModal,
    openDiyItem,
    settingsModal,
    openSettingsModal,
    updateInfo,
    platformOrder,
    reorderPlatforms,
    resetPlatformOrder,
    sidebarCollapsed,
    toggleSidebarCollapsed,
    refreshState,
    setInstallAppsOpen,
    pushToast,
  } = useApp();

  const [uninstalledOpen, setUninstalledOpen] = useState(false);
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dropTarget, setDropTarget] = useState<{ id: string; pos: 'before' | 'after' } | null>(null);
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

  const hasNewVer = Boolean(updateInfo?.updateAvailable || updateInfo?.hasUpdate);
  const todayCostLabel = formatTodayCost(todayCostUsd);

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

  const sorted = useMemo(
    () => sortPlatformsByTier(state?.platforms ?? [], platformOrder),
    [state?.platforms, platformOrder],
  );

  const installedCount = useMemo(
    () => (state?.platforms ?? []).filter((p) => p.installed || p.configured).length,
    [state?.platforms],
  );

  const handleDragStart = (e: React.DragEvent<HTMLDivElement>, id: string) => {
    setDraggingId(id);
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('text/plain', id);
  };

  const handleDragOver = (e: React.DragEvent<HTMLDivElement>, targetId: string) => {
    if (!draggingId || draggingId === targetId) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    const rect = e.currentTarget.getBoundingClientRect();
    const pos: 'before' | 'after' = e.clientY < rect.top + rect.height / 2 ? 'before' : 'after';
    setDropTarget((prev) => (prev?.id === targetId && prev.pos === pos ? prev : { id: targetId, pos }));
  };

  const handleDrop = (e: React.DragEvent<HTMLDivElement>, targetId: string) => {
    e.preventDefault();
    const srcId = draggingId || e.dataTransfer.getData('text/plain');
    const pos = dropTarget?.id === targetId ? dropTarget.pos : 'before';
    setDraggingId(null);
    setDropTarget(null);
    if (!srcId || srcId === targetId) return;

    const baseIds = sorted.primary.map((p) => p.id);
    const filtered = baseIds.filter((id) => id !== srcId);
    let insertIdx = filtered.indexOf(targetId);
    if (insertIdx < 0) {
      filtered.push(srcId);
    } else {
      if (pos === 'after') insertIdx += 1;
      filtered.splice(insertIdx, 0, srcId);
    }
    reorderPlatforms(filtered);
    const movedPlat = (state?.platforms ?? []).find((p) => p.id === srcId);
    if (movedPlat) {
      pushToast({
        text: `已调整「${movedPlat.name}」排序`,
        tone: 'default',
        durationMs: 2200,
      });
    }
  };

  const handleDragEnd = () => {
    setDraggingId(null);
    setDropTarget(null);
  };

  const renderToolRow = (p: PlatformInfo, isUninstalledRow = false) => {
    const active = activeTab === 'main' && selectedPlatform === p.id;
    const isOff = p.mode === 'official';
    const isConn = Boolean(p.configured && !isOff);
    const sub = isUninstalledRow
      ? '未安装'
      : isOff
        ? '官方模式'
        : isConn
          ? p.defaultModel || '已配置'
          : '未配置';
    const dotTone = isUninstalledRow ? '' : isConn ? 'ok' : isOff ? 'info' : '';
    const isDragOverBefore = dropTarget?.id === p.id && dropTarget.pos === 'before';
    const isDragOverAfter = dropTarget?.id === p.id && dropTarget.pos === 'after';

    return (
      <div
        key={p.id}
        className={`rail-tool-wrap${draggingId === p.id ? ' is-dragging' : ''}${isDragOverBefore ? ' drop-before' : ''}${isDragOverAfter ? ' drop-after' : ''}`}
        draggable={!sidebarCollapsed}
        onDragStart={(e) => handleDragStart(e, p.id)}
        onDragOver={(e) => handleDragOver(e, p.id)}
        onDrop={(e) => handleDrop(e, p.id)}
        onDragEnd={handleDragEnd}
      >
        <button
          type="button"
          role="option"
          aria-selected={active}
          className={`ohlao-side-item rail-tool-item${active ? ' active' : ''}${isUninstalledRow ? ' is-uninstalled' : ''}`}
          title={sidebarCollapsed ? `${p.name} · ${sub}` : `${p.name} · ${sub}（支持上下拖拽排序）`}
          onClick={() => openClientZone(p.id)}
        >
          {!sidebarCollapsed && (
            <span className="rail-drag-grip" aria-hidden="true">
              <GripVertical size={12} strokeWidth={1.8} />
            </span>
          )}
          <span className="ohlao-side-ico">
            <PlatformLogo id={p.id} size={24} />
          </span>
          {!sidebarCollapsed && (
            <span className="ohlao-side-meta">
              <span className="ohlao-side-name">{p.name}</span>
              <span className="ohlao-side-sub">{sub}</span>
            </span>
          )}
          {!sidebarCollapsed && dotTone !== undefined && (
            <span className={`ohlao-dot ohlao-side-dot${dotTone ? ` ${dotTone}` : ''}`} />
          )}
        </button>
      </div>
    );
  };

  return (
    <aside
      className={`ohlao-sidebar rail-shell${sidebarCollapsed ? ' is-collapsed' : ''}${resizing ? ' is-resizing' : ''}`}
      style={sidebarCollapsed ? undefined : { width: railWidth }}
      aria-label="我的 AI 工具导航"
    >
      <div className="ohlao-side-head rail-side-head">
        {!sidebarCollapsed && (
          <div className="ohlao-side-title-wrap rail-title-wrap">
            <span className="rail-title-text">AI 工具</span>
            <span className="ohlao-side-count rail-count-badge">{installedCount}</span>
          </div>
        )}
        <div className="rail-head-acts">
          {!sidebarCollapsed && platformOrder.length > 0 && (
            <button
              type="button"
              className="ohlao-icon-btn"
              style={{ width: 24, height: 24 }}
              title="恢复默认排序（已安装优先）"
              aria-label="恢复默认排序"
              onClick={() => {
                resetPlatformOrder();
                pushToast({ text: '已恢复默认工具排序', tone: 'default', durationMs: 2200 });
              }}
            >
              <RotateCcw size={12} strokeWidth={1.9} />
            </button>
          )}
          {!sidebarCollapsed && (
            <button
              type="button"
              className="ohlao-icon-btn"
              style={{ width: 24, height: 24 }}
              title="重新扫描已安装工具 (Alt+R)"
              aria-label="重新扫描"
              onClick={() => void refreshState()}
            >
              <RefreshCw size={12} strokeWidth={1.9} />
            </button>
          )}
          <button
            type="button"
            className="ohlao-icon-btn"
            style={{ width: 24, height: 24 }}
            title={sidebarCollapsed ? '展开侧栏 (Ctrl+B)' : '收起侧栏 (Ctrl+B)'}
            aria-label={sidebarCollapsed ? '展开侧栏' : '收起侧栏'}
            aria-expanded={!sidebarCollapsed}
            data-testid="sidebar-collapse-toggle"
            onClick={toggleSidebarCollapsed}
          >
            {sidebarCollapsed ? (
              <PanelLeftOpen size={14} strokeWidth={1.9} />
            ) : (
              <PanelLeftClose size={14} strokeWidth={1.9} />
            )}
          </button>
        </div>
      </div>

      {/* Full-height draggable AI Tool Zones (Dragged >> Installed >> Uninstalled) */}
      <div className="ohlao-side-list rail-tools-scroll" role="listbox" aria-label="AI 工具专区列表">
        {sorted.primary.map((p) => renderToolRow(p, false))}

        {sorted.uninstalled.length > 0 && !sidebarCollapsed && (
          <div className="rail-uninstalled-box">
            <button
              type="button"
              className="rail-uninstalled-toggle"
              aria-expanded={uninstalledOpen}
              onClick={() => setUninstalledOpen((v) => !v)}
            >
              {uninstalledOpen ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
              <span>未安装 ({sorted.uninstalled.length})</span>
            </button>
            {uninstalledOpen && (
              <div className="rail-uninstalled-list">
                {sorted.uninstalled.map((p) => renderToolRow(p, true))}
              </div>
            )}
          </div>
        )}
      </div>

      {/* Tool-axis IA: tools above are the spine; below are cross-tool groups.
          管好 = 授权/用量/诊断, 进阶 = MCP/Skills/记忆/图谱/护栏, 好玩 = 外观/桌宠 (diff layer, not mainline). */}
      <nav className="rail-hub-section" aria-label="功能导航">
        <div className="rail-hub-list">
          {!sidebarCollapsed && <div className="rail-group-label">管好</div>}
          <button
            type="button"
            className="rail-nav-row"
            title="授权中心：订阅账号切换与额度"
            onClick={() => openCloudAccountModal('cloud')}
          >
            <KeyRound size={15} strokeWidth={1.85} className="rail-nav-ico" />
            {!sidebarCollapsed && <span className="rail-nav-label">授权中心</span>}
          </button>
          <button
            type="button"
            className={`rail-nav-row${activeTab === 'usage' ? ' active' : ''}`}
            title={todayCostLabel ? `用量统计 · ${todayCostLabel}` : '用量统计与实扣核验'}
            onClick={() => openUsageTab('insights')}
          >
            <BarChart3 size={15} strokeWidth={1.85} className="rail-nav-ico" />
            {!sidebarCollapsed && (
              <>
                <span className="rail-nav-label">用量统计</span>
                {todayCostLabel && <span className="rail-nav-metric">{todayCostLabel}</span>}
              </>
            )}
          </button>
          <button
            type="button"
            className="rail-nav-row"
            title="诊断修复：环境体检与一键自愈"
            onClick={() => openSettingsModal('env')}
          >
            <Wrench size={15} strokeWidth={1.85} className="rail-nav-ico" />
            {!sidebarCollapsed && <span className="rail-nav-label">诊断修复</span>}
          </button>

          {!sidebarCollapsed && <div className="rail-group-label">进阶</div>}
          <button
            type="button"
            className={`rail-nav-row${activeTab === 'plugins' && pluginSection !== 'skills' ? ' active' : ''}`}
            title="MCP 服务器"
            onClick={() => openPluginSection('mcp')}
          >
            <Server size={15} strokeWidth={1.85} className="rail-nav-ico" />
            {!sidebarCollapsed && <span className="rail-nav-label">MCP</span>}
          </button>
          <button
            type="button"
            className={`rail-nav-row${activeTab === 'plugins' && pluginSection === 'skills' ? ' active' : ''}`}
            title="Skills 技能"
            onClick={() => openPluginSection('skills')}
          >
            <BookOpen size={15} strokeWidth={1.85} className="rail-nav-ico" />
            {!sidebarCollapsed && <span className="rail-nav-label">Skills</span>}
          </button>
          <button
            type="button"
            className={`rail-nav-row${activeTab === 'memory' && memorySection === 'vault' ? ' active' : ''}`}
            title="持久记忆库"
            onClick={() => openMemorySection('vault')}
          >
            <BookMarked size={15} strokeWidth={1.85} className="rail-nav-ico" />
            {!sidebarCollapsed && <span className="rail-nav-label">记忆库</span>}
          </button>
          <button
            type="button"
            className={`rail-nav-row${activeTab === 'memory' && memorySection === 'graph' ? ' active' : ''}`}
            title="知识图谱"
            onClick={() => openMemorySection('graph')}
          >
            <Network size={15} strokeWidth={1.85} className="rail-nav-ico" />
            {!sidebarCollapsed && <span className="rail-nav-label">知识图谱</span>}
          </button>
          <button
            type="button"
            className={`rail-nav-row${activeTab === 'memory' && (memorySection === 'rules' || memorySection === 'guard') ? ' active' : ''}`}
            title="规则与安全护栏"
            onClick={() => openMemorySection('rules')}
          >
            <ShieldCheck size={15} strokeWidth={1.85} className="rail-nav-ico" />
            {!sidebarCollapsed && <span className="rail-nav-label">规则护栏</span>}
          </button>

          {!sidebarCollapsed && <div className="rail-group-label">好玩</div>}
          <button
            type="button"
            className={`rail-nav-row${activeTab === 'enhance' ? ' active' : ''}`}
            title="外观与桌宠"
            data-testid="sidebar-appearance-btn"
            onClick={() => openDiyItem('themes')}
          >
            <Sparkles size={15} strokeWidth={1.85} className="rail-nav-ico" />
            {!sidebarCollapsed && <span className="rail-nav-label">外观与桌宠</span>}
          </button>
        </div>
      </nav>

      {/* Pinned Compact Footer Row: 应用 | 设置 */}
      <div className="ohlao-side-foot rail-foot-bar">
        <button
          type="button"
          className="rail-foot-btn"
          title="安装与管理 AI 客户端"
          onClick={() => setInstallAppsOpen(true)}
        >
          <LayoutGrid size={14} strokeWidth={1.85} />
          {!sidebarCollapsed && <span>应用</span>}
        </button>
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
