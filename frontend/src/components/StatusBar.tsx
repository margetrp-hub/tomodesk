import React, { useEffect, useRef } from 'react';
import { ChevronDown, ChevronUp, Trash2 } from 'lucide-react';
import { useApp } from '@/store/AppContext';

export function StatusBar() {
  const { state, logs, logDrawerOpen, setLogDrawerOpen, clearLogs } = useApp();
  const drawerRef = useRef<HTMLDivElement | null>(null);

  const latest = logs[logs.length - 1];

  useEffect(() => {
    if (logDrawerOpen && drawerRef.current) {
      drawerRef.current.scrollTop = drawerRef.current.scrollHeight;
    }
  }, [logs, logDrawerOpen]);

  const dotTone =
    latest?.level === 'err' ? 'err' : latest?.level === 'warn' ? 'warn' : 'ok';

  return (
    <footer className="ohlao-statusbar-wrap">
      <div
        className="ohlao-statusbar"
        role="button"
        tabIndex={0}
        aria-expanded={logDrawerOpen}
        title="点击展开或收起实时运行日志"
        onClick={() => setLogDrawerOpen(!logDrawerOpen)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            setLogDrawerOpen(!logDrawerOpen);
          }
        }}
      >
        <div className="ohlao-status-left">
          <span className={`ohlao-dot ${dotTone}`} />
          <span className="ohlao-status-preview">
            {latest ? `[${latest.ts}] ${latest.text}` : '就绪 · 等待操作'}
          </span>
        </div>

        <div className="ohlao-status-right">
          {state?.version && <span>v{state.version}</span>}
          {logDrawerOpen && logs.length > 0 && (
            <button
              type="button"
              className="ohlao-icon-btn"
              style={{ width: 22, height: 22 }}
              title="清空日志"
              aria-label="清空日志"
              onClick={(e) => {
                e.stopPropagation();
                clearLogs();
              }}
            >
              <Trash2 size={12} strokeWidth={1.8} />
            </button>
          )}
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
            <span>日志</span>
            {logDrawerOpen ? <ChevronDown size={13} /> : <ChevronUp size={13} />}
          </span>
        </div>
      </div>

      {logDrawerOpen && (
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
      )}
    </footer>
  );
}
