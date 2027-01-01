import React, { useEffect, useRef, useState } from 'react';
import { X } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { useApp, type ToastItem } from '@/store/AppContext';

function ToastCard({ item }: { item: ToastItem }) {
  const { dismissToast } = useApp();
  const [paused, setPaused] = useState(false);
  const [pct, setPct] = useState(100);
  const remRef = useRef(item.durationMs);
  const lastRef = useRef(Date.now());

  useEffect(() => {
    lastRef.current = Date.now();
    const timer = window.setInterval(() => {
      if (paused) {
        lastRef.current = Date.now();
        return;
      }
      const now = Date.now();
      remRef.current -= now - lastRef.current;
      lastRef.current = now;
      const nextPct = Math.max(0, (remRef.current / item.durationMs) * 100);
      setPct(nextPct);
      if (remRef.current <= 0) {
        window.clearInterval(timer);
        dismissToast(item.id);
      }
    }, 80);
    return () => window.clearInterval(timer);
  }, [paused, item.id, item.durationMs, dismissToast]);

  const dotTone =
    item.tone === 'err' ? 'err' : item.tone === 'warn' ? 'warn' : item.tone === 'ok' ? 'ok' : '';

  return (
    <div
      className="ohlao-toast-card"
      role="status"
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
    >
      {dotTone && <span className={`ohlao-dot ${dotTone}`} />}
      <span style={{ flex: 1, minWidth: 0 }}>{item.text}</span>
      {item.onUndo && (
        <UiButton
          variant="primary"
          size="sm"
          onClick={() => {
            const fn = item.onUndo;
            dismissToast(item.id);
            void fn?.();
          }}
        >
          {item.undoLabel ?? '撤销'} Ctrl+Z
        </UiButton>
      )}
      <button
        type="button"
        className="ohlao-icon-btn"
        style={{ width: 28, height: 28 }}
        aria-label="关闭提示"
        onClick={() => dismissToast(item.id)}
      >
        <X size={13.5} />
      </button>
      <div className="ohlao-toast-bar" style={{ width: `${pct}%` }} />
    </div>
  );
}

export function ToastHost() {
  const { toasts } = useApp();
  if (toasts.length === 0) return null;
  return (
    <div className="ohlao-toast-stack" aria-live="polite">
      {toasts.map((item) => (
        <ToastCard key={item.id} item={item} />
      ))}
    </div>
  );
}
