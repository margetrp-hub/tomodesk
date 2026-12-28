import React, { useMemo, useState } from 'react';
import { CheckCircle2, ChevronDown, ChevronUp, Copy, RefreshCw, X } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { useApp } from '@/store/AppContext';
import { type SkinReceiptItem, setLastReceiptGlobal } from './diyStore';

export function SkinApplyReceiptBar({ items }: { items: SkinReceiptItem[] }) {
  const { pushToast } = useApp();
  const [expanded, setExpanded] = useState(false);

  const summary = useMemo(() => {
    if (!items || items.length === 0) return null;
    const instant = items.filter((i) => i.status === 'instant').length;
    const restart = items.filter((i) => i.status === 'restart').length;
    const manual = items.find((i) => i.status === 'manual_preset' && i.presetLabel);
    const activeCount = instant + restart + (manual ? 1 : 0);
    const parts: string[] = [];
    if (instant > 0) parts.push(`${instant} 端即刻生效`);
    if (restart > 0) parts.push(`${restart} 端重开生效`);
    if (manual) parts.push(`${manual.name} 待选预设`);
    return { activeCount, text: parts.join(' · '), manual };
  }, [items]);

  if (!items || items.length === 0 || !summary) return null;

  const handleCopyPreset = async (label: string) => {
    try {
      await navigator.clipboard.writeText(label);
      pushToast({ text: `已复制预设名「${label}」`, tone: 'ok' });
    } catch {
      pushToast({ text: '复制失败', tone: 'warn' });
    }
  };

  return (
    <div className="app-receipt-bar is-compact" role="status" aria-label="多端生效回执">
      <div className="app-receipt-hd">
        <div className="app-receipt-summary-left">
          <CheckCircle2 size={13} strokeWidth={2.1} className="app-receipt-ok-ico" />
          <span className="app-receipt-title">已同步 {summary.activeCount} 端</span>
          {summary.text && <span className="app-receipt-sub">{summary.text}</span>}
          {summary.manual?.presetLabel && (
            <UiButton
              variant="outline"
              size="sm"
              style={{ height: 22, padding: '0 8px', fontSize: 11.5 }}
              onClick={() => void handleCopyPreset(summary.manual!.presetLabel!)}
            >
              <Copy size={11} />
              <span>复制 AG 预设名</span>
            </UiButton>
          )}
        </div>
        <div className="app-receipt-summary-right">
          <button
            type="button"
            className="app-receipt-toggle"
            aria-expanded={expanded}
            onClick={() => setExpanded((v) => !v)}
          >
            <span>{expanded ? '收起明细' : `明细 (${items.length})`}</span>
            {expanded ? <ChevronUp size={13} /> : <ChevronDown size={13} />}
          </button>
          <button
            type="button"
            className="ohlao-icon-btn"
            style={{ width: 22, height: 22 }}
            aria-label="关闭回执"
            onClick={() => setLastReceiptGlobal([])}
          >
            <X size={13} />
          </button>
        </div>
      </div>

      {expanded && (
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
      )}
    </div>
  );
}
