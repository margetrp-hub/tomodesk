import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  GripVertical,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  RefreshCw,
  RotateCcw,
} from 'lucide-react';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import { useApp } from '@/store/AppContext';
import type { PlatformInfo } from '@/shared/types';
import './MainRailSidebar.css';

const RAIL_WIDTH_KEY = 'ohlao_rail_width';
const RAIL_DEFAULT_WIDTH = 184;
const RAIL_MIN_WIDTH = 152;
const RAIL_MAX_WIDTH = 280;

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
  const resizeStartRef = useRef<{ x: number; w: number } | null>(null);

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

      <div className="ohlao-side-foot">
        <button
          type="button"
          className="rail-install-more-btn"
          title="一键安装更多 AI 工具"
          onClick={() => setInstallAppsOpen(true)}
        >
          <Plus size={13} strokeWidth={2} />
          {!sidebarCollapsed && <span>安装更多工具</span>}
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
