import React, { useEffect, useRef, useState } from 'react';
import { Check, Copy, Trash2, X } from 'lucide-react';
import { useApp } from '@/store/AppContext';

/**
 * On-demand floating desktop log sheet (zero permanent bottom bar clutter).
 * Toggled from the sidebar footer log button whenever diagnostics are needed.
 */
export function StatusBar() {
  const { logs, logDrawerOpen, setLogDrawerOpen, clearLogs, pushToast } = useApp();
  const drawerRef = useRef<HTMLDivElement | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (logDrawerOpen && drawerRef.current) {
      drawerRef.current.scrollTop = drawerRef.current.scrollHeight;
    }
  }, [logs, logDrawerOpen]);

  if (!logDrawerOpen) return null;

  const handleCopyAll = async () => {
    if (logs.length === 0) return;
    try {
      const txt = logs.map((l) => `[${l.ts}] [${l.level.toUpperCase()}] ${l.text}`).join('\n');
      await navigator.clipboard.writeText(txt);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
      pushToast({ text: `已复制 ${logs.length} 条运行日志`, tone: 'ok', durationMs: 1800 });
    } catch {
      pushToast({ text: '复制日志失败', tone: 'warn' });
    }
  };

  return (
    <aside className="ohlao-log-sheet" aria-label="运行日志">
      <div className="ohlao-log-sheet-head">
        <span className="ohlao-log-sheet-title">运行日志 ({logs.length})</span>
        <div className="ohlao-log-sheet-acts">
          {logs.length > 0 && (
            <>
              <button
                type="button"
                className="ohlao-icon-btn"
                style={{ width: 24, height: 24, color: copied ? 'var(--ui-success)' : undefined }}
                title={copied ? '已复制' : '复制全部日志'}
                aria-label="复制全部日志"
                onClick={() => void handleCopyAll()}
              >
                {copied ? <Check size={12.5} strokeWidth={2.2} /> : <Copy size={12.5} strokeWidth={1.8} />}
              </button>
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
            </>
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
