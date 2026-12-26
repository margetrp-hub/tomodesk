import React, { useMemo, useState } from 'react';
import {
  BarChart3,
  Blocks,
  Brain,
  ChevronDown,
  ChevronRight,
  GripVertical,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  RefreshCw,
  RotateCcw,
  Sparkles,
} from 'lucide-react';
import { PlatformLogo } from '@/components/PlatformLogo';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import { useApp } from '@/store/AppContext';
import type { PlatformInfo, TopTabId } from '@/types/ohlao';
import './MainRailSidebar.css';

interface GlobalHubDef {
  id: Exclude<TopTabId, 'main'>;
  label: string;
  sub: string;
  shortcut: string;
  Icon: React.ComponentType<{ size?: number; strokeWidth?: number }>;
}

const GLOBAL_HUBS: GlobalHubDef[] = [
  { id: 'usage', label: '额度与用量', sub: '四端额度与缓存诊断', shortcut: 'Ctrl+2', Icon: BarChart3 },
  { id: 'memory', label: '跨端记忆与图谱', sub: '规则群发与知识网络', shortcut: 'Ctrl+4', Icon: Brain },
  { id: 'enhance', label: '全桌面桌宠 & 外观', sub: '全屏桌宠与全局皮肤', shortcut: 'Ctrl+5', Icon: Sparkles },
  { id: 'plugins', label: '插件库 & 开放工坊', sub: '跨端 MCP 与 Skills', shortcut: 'Ctrl+3', Icon: Blocks },
];

export function MainRailSidebar() {
  const {
    state,
    activeTab,
    setActiveTab,
    selectedPlatform,
    openClientZone,
    platformOrder,
    reorderPlatforms,
    resetPlatformOrder,
    sidebarCollapsed,
    toggleSidebarCollapsed,
    refreshState,
    setInstallAppsOpen,
    openDiyItem,
    pushToast,
  } = useApp();

  const [uninstalledOpen, setUninstalledOpen] = useState(false);
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dropTarget, setDropTarget] = useState<{ id: string; pos: 'before' | 'after' } | null>(null);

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

    // Build ordered ID list of primary zone (plus srcId if dragged up from uninstalled)
    const baseIds = sorted.primary.map((p) => p.id);
    const filtered = baseIds.filter((id) => id !== srcId);
    let insertIdx = filtered.indexOf(targetId);
    if (insertIdx < 0) {
      // Dropped onto an uninstalled item — place at end of primary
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
      className={`ohlao-sidebar rail-shell${sidebarCollapsed ? ' is-collapsed' : ''}`}
      aria-label="主导航侧栏"
    >
      {/* Top Header: My AI Tools */}
      <div className="ohlao-side-head">
        {!sidebarCollapsed && (
          <div className="ohlao-side-title-wrap">
            <span>我的 AI 工具</span>
            <span className="ohlao-side-count">{installedCount} 款</span>
          </div>
        )}
        <div className="rail-head-acts">
          {!sidebarCollapsed && platformOrder.length > 0 && (
            <button
              type="button"
              className="ohlao-icon-btn"
              style={{ width: 26, height: 26 }}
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
              style={{ width: 26, height: 26 }}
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
            style={{ width: 26, height: 26 }}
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

      {/* Section 1: Draggable AI Tool Zones (Dragged >> Installed >> Uninstalled) */}
      <div className="ohlao-side-list rail-tools-scroll" role="listbox" aria-label="AI 工具专区列表">
        {sorted.primary.map((p) => renderToolRow(p, false))}

        {/* Folded Uninstalled Tools Section */}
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

        {!sidebarCollapsed && (
          <button
            type="button"
            className="rail-install-more-btn"
            onClick={() => setInstallAppsOpen(true)}
          >
            <Plus size={13} strokeWidth={2} />
            <span>一键安装更多工具</span>
          </button>
        )}
      </div>

      {/* Section 2: Global Cross-Client Hub */}
      <div className="rail-hub-section" aria-label="全局跨端中枢">
        {!sidebarCollapsed ? (
          <div className="ohlao-side-group-label rail-hub-label">全局跨端中枢</div>
        ) : (
          <div className="ohlao-side-group-sep" aria-hidden="true" />
        )}
        <div className="rail-hub-list">
          {GLOBAL_HUBS.map(({ id, label, sub, shortcut, Icon }) => {
            const active = activeTab === id;
            return (
              <button
                key={id}
                type="button"
                data-nav={id}
                className={`ohlao-side-item rail-hub-item${active ? ' active' : ''}`}
                title={`${label} (${shortcut})`}
                onClick={() => {
                  if (id === 'enhance') {
                    openDiyItem('pet');
                  } else {
                    setActiveTab(id);
                  }
                }}
              >
                <span className="ohlao-side-ico rail-hub-ico">
                  <Icon size={14} strokeWidth={1.9} />
                </span>
                {!sidebarCollapsed && (
                  <span className="ohlao-side-meta">
                    <span className="ohlao-side-name">{label}</span>
                    <span className="ohlao-side-sub">{sub}</span>
                  </span>
                )}
              </button>
            );
          })}
        </div>
      </div>
    </aside>
  );
}
