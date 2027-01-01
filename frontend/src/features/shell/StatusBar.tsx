import React, { useEffect, useRef } from 'react';
import { Trash2, X } from 'lucide-react';
import { useApp } from '@/store/AppContext';

/**
 * On-demand floating desktop log sheet (zero permanent bottom bar clutter).
 * Toggled from the sidebar footer log button whenever diagnostics are needed.
 */
export function StatusBar() {
  const { logs, logDrawerOpen, setLogDrawerOpen, clearLogs } = useApp();
  const drawerRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (logDrawerOpen && drawerRef.current) {
      drawerRef.current.scrollTop = drawerRef.current.scrollHeight;
    }
  }, [logs, logDrawerOpen]);

  if (!logDrawerOpen) return null;

  return (
    <aside className="ohlao-log-sheet" aria-label="运行日志">
      <div className="ohlao-log-sheet-head">
        <span className="ohlao-log-sheet-title">运行日志 ({logs.length})</span>
        <div className="ohlao-log-sheet-acts">
          {logs.length > 0 && (
            <button
              type="button"
              className="ohlao-icon-btn"
              style={{ width: 24, height: 24 }}
              title="清空日志"
              aria-label="清空日志"
              onClick={clearLogs}
            >
              <Trash2 size={12.5} strokeWidth={1.8} />
            </button>
          )}
          <button
            type="button"
            className="ohlao-icon-btn"
            style={{ width: 24, height: 24 }}
            title="关闭日志"
            aria-label="关闭日志"
            onClick={() => setLogDrawerOpen(false)}
          >
            <X size={13} strokeWidth={1.9} />
          </button>
        </div>
      </div>
      <div ref={drawerRef} className="ohlao-log-drawer ohlao-selectable" aria-live="polite">
        {logs.length === 0 ? (
          <div className="ohlao-log-line dim">暂无运行日志</div>
        ) : (
          logs.map((line) => (
            <div key={line.id} className={`ohlao-log-line ${line.level}`}>
              <span style={{ opacity: 0.6, flexShrink: 0 }}>{line.ts}</span>
              <span>{line.text}</span>
            </div>
          ))
        )}
      </div>
    </aside>
  );
}
