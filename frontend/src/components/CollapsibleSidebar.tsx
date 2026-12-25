import React from 'react';
import { PanelLeftClose, PanelLeftOpen } from 'lucide-react';

export interface SidebarNavItem {
  id: string;
  label: string;
  sub?: string;
  group?: string;
  badgeText?: string;
  icon?: React.ReactNode;
  dotTone?: 'ok' | 'warn' | 'err' | 'info' | '';
  title?: string;
}

export interface CollapsibleSidebarProps {
  title: string;
  countLabel?: string;
  collapsed: boolean;
  onToggleCollapse: () => void;
  items: SidebarNavItem[];
  activeId: string;
  onSelect: (id: string) => void;
  headerActions?: React.ReactNode;
  footer?: React.ReactNode;
  emptyState?: React.ReactNode;
  ariaLabel: string;
}

export function CollapsibleSidebar({
  title,
  countLabel,
  collapsed,
  onToggleCollapse,
  items,
  activeId,
  onSelect,
  headerActions,
  footer,
  emptyState,
  ariaLabel,
}: CollapsibleSidebarProps) {
  return (
    <aside
      className={`ohlao-sidebar${collapsed ? ' is-collapsed' : ''}`}
      aria-label={ariaLabel}
    >
      <div className="ohlao-side-head">
        {!collapsed && (
          <div className="ohlao-side-title-wrap">
            <span>{title}</span>
            {countLabel && <span className="ohlao-side-count">{countLabel}</span>}
          </div>
        )}
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 2 }}>
          {!collapsed && headerActions}
          <button
            type="button"
            className="ohlao-icon-btn"
            style={{ width: 28, height: 28 }}
            title={collapsed ? '展开侧栏 (Ctrl+B)' : '收起侧栏 (Ctrl+B)'}
            aria-label={collapsed ? '展开侧栏' : '收起侧栏'}
            aria-expanded={!collapsed}
            data-testid="sidebar-collapse-toggle"
            onClick={onToggleCollapse}
          >
            {collapsed ? (
              <PanelLeftOpen size={14} strokeWidth={1.9} />
            ) : (
              <PanelLeftClose size={14} strokeWidth={1.9} />
            )}
          </button>
        </div>
      </div>

      <div className="ohlao-side-list" role="listbox" aria-label={ariaLabel}>
        {items.length === 0 && !collapsed ? (
          emptyState
        ) : (
          items.map((item, idx) => {
            const active = item.id === activeId;
            const prevGroup = idx > 0 ? items[idx - 1].group : undefined;
            const showGroupHead = Boolean(item.group && item.group !== prevGroup);
            return (
              <React.Fragment key={item.id}>
                {showGroupHead && (
                  collapsed ? (
                    idx > 0 ? <div className="ohlao-side-group-sep" aria-hidden="true" /> : null
                  ) : (
                    <div className="ohlao-side-group-label">{item.group}</div>
                  )
                )}
                <button
                  type="button"
                  role="option"
                  aria-selected={active}
                  className={`ohlao-side-item${active ? ' active' : ''}`}
                  title={item.title ?? (item.sub ? `${item.label} · ${item.sub}` : item.label)}
                  onClick={() => onSelect(item.id)}
                >
                  <span className="ohlao-side-ico">
                    {item.icon ?? item.badgeText ?? item.label.slice(0, 2).toUpperCase()}
                  </span>
                  {!collapsed && (
                    <span className="ohlao-side-meta">
                      <span className="ohlao-side-name">{item.label}</span>
                      {item.sub && <span className="ohlao-side-sub">{item.sub}</span>}
                    </span>
                  )}
                  {item.dotTone !== undefined && (
                    <span className={`ohlao-dot ohlao-side-dot${item.dotTone ? ` ${item.dotTone}` : ''}`} />
                  )}
                </button>
              </React.Fragment>
            );
          })
        )}
      </div>

      {footer && <div className="ohlao-side-foot">{footer}</div>}
    </aside>
  );
}
