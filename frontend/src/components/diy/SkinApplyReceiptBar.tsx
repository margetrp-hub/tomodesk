import React from 'react';
import { CheckCircle2, Copy, RefreshCw, Sparkles, X } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { useApp } from '@/store/AppContext';
import { type SkinReceiptItem, setLastReceiptGlobal } from './diyStore';

export function SkinApplyReceiptBar({ items }: { items: SkinReceiptItem[] }) {
  const { pushToast } = useApp();
  if (!items || items.length === 0) return null;

  const handleCopyPreset = async (label: string) => {
    try {
      await navigator.clipboard.writeText(label);
      pushToast({ text: `已复制预设名「${label}」`, tone: 'ok' });
    } catch {
      pushToast({ text: '复制失败', tone: 'warn' });
    }
  };

  return (
    <div className="app-receipt-bar" role="status" aria-label="多端生效回执">
      <div className="app-receipt-hd">
        <span className="app-receipt-title">
          <Sparkles size={13} strokeWidth={2} />
          <span>本次下发各端生效情况</span>
        </span>
        <button
          type="button"
          className="ohlao-icon-btn"
          style={{ width: 22, height: 22 }}
          aria-label="收起回执"
          onClick={() => setLastReceiptGlobal([])}
        >
          <X size={13} />
        </button>
      </div>
      <div className="app-receipt-pills">
        {items.map((it) => {
          const isInstant = it.status === 'instant';
          const isRestart = it.status === 'restart';
          const isManual = it.status === 'manual_preset';
          return (
            <span
              key={`${it.id}:${it.status}`}
              className={`app-receipt-pill is-${it.status}`}
              title={it.detail}
            >
              {isInstant && <CheckCircle2 size={12} strokeWidth={2.1} />}
              {isRestart && <RefreshCw size={11} strokeWidth={2.1} />}
              <strong>{it.name}</strong>
              <span className="app-receipt-status">
                {isInstant
                  ? '已生效'
                  : isRestart
                    ? '重开终端生效'
                    : isManual
                      ? it.presetLabel
                        ? `选预设「${it.presetLabel}」`
                        : '设置里选预设'
                      : '已跳过'}
              </span>
              {isManual && it.presetLabel && (
                <UiButton
                  variant="ghost"
                  size="sm"
                  style={{ height: 20, padding: '0 6px', fontSize: 11.5 }}
                  onClick={() => void handleCopyPreset(it.presetLabel!)}
                >
                  <Copy size={11} />
                  <span>复制</span>
                </UiButton>
              )}
            </span>
          );
        })}
      </div>
    </div>
  );
}
