import React, { useEffect, useState } from 'react';
import {
  ArrowUpCircle,
  Copy,
  Minus,
  Search,
  Square,
  X,
} from 'lucide-react';
import {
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
    updateInfo,
    setUpdatePromptOpen,
    setCommandPaletteOpen,
  } = useApp();

  const [maximized, setMaximized] = useState(false);

  const handleMouseDown = (e: React.MouseEvent<HTMLElement>) => {
    if (e.detail >= 2) return;
    const target = e.target as HTMLElement | null;
    if (target?.closest('button, .ohlao-winbtns, .ohlao-caption-cmd')) return;
    windowDrag();
  };

  const handleDoubleClick = async (e: React.MouseEvent<HTMLElement>) => {
    const target = e.target as HTMLElement | null;
    if (target?.closest('button, .ohlao-winbtns, .ohlao-caption-cmd')) return;
    const res = await windowMaximize();
    if (typeof res.maximized === 'boolean') setMaximized(res.maximized);
  };

  const handleToggleMax = async () => {
    const res = await windowMaximize();
    if (typeof res.maximized === 'boolean') setMaximized(res.maximized);
  };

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
        className="ohlao-titlebar ohlao-desk-captionbar ui-window-drag"
        onMouseDown={handleMouseDown}
        onDoubleClick={handleDoubleClick}
      >
        <div className="ohlao-caption-left">
          <button
            type="button"
            className="ohlao-caption-cmd"
            title="快速搜索与命令 (Ctrl+K)"
            onClick={() => setCommandPaletteOpen(true)}
          >
            <Search size={12.5} strokeWidth={1.9} />
            <span>快速跳转…</span>
            <kbd className="ohlao-kbd">Ctrl K</kbd>
          </button>
        </div>

        <div className="ohlao-winbtns">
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
    </>
  );
}
