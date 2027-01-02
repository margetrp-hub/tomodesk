import React, { useCallback, useEffect, useState } from 'react';
import { BarChart2, RefreshCw } from 'lucide-react';
import { UiSelect, type UiOption } from '@ai-design-system/react/primitives';
import { apiGet } from '@/lib/api';
import './LocalTokenStrip.css';

interface InsightsKpi {
  inputTokens?: number;
  outputTokens?: number;
  cacheReadTokens?: number;
  cacheWriteTokens?: number;
  cacheHitRate?: number;
  totalTokens?: number;
  totalTurns?: number;
  totalSessions?: number;
}

interface InsightsSummaryResp {
  ok?: boolean;
  kpi?: InsightsKpi;
}

type RangePreset = 'today' | '7d' | '30d' | 'all';

const RANGE_OPTIONS: UiOption[] = [
  { value: 'today', label: '今日' },
  { value: '7d', label: '近 7 天' },
  { value: '30d', label: '近 30 天' },
  { value: 'all', label: '全部' },
];

const SUPPORTED_INSIGHTS_CLIENTS = new Set([
  'all',
  'claude',
  'codex',
  'gemini',
  'antigravity',
  'opencode',
  'cursor',
  'nisoo',
  'dsh',
  'windsurf',
  'cline',
  'roo-code',
  'qwen',
  'openclaw',
]);

function formatCnTokenCount(raw?: number): string {
  const n = Number(raw ?? 0);
  if (!Number.isFinite(n) || n <= 0) return '0';
  if (n >= 1e8) return `${(n / 1e8).toFixed(2)} 亿`;
  if (n >= 1e4) {
    const w = n / 1e4;
    return `${w >= 100 ? w.toFixed(1) : w.toFixed(1)} 万`;
  }
  return Math.round(n).toLocaleString('en-US');
}

function formatTurns(raw?: number): string {
  const n = Number(raw ?? 0);
  if (!Number.isFinite(n) || n <= 0) return '0';
  return Math.round(n).toLocaleString('en-US');
}

export interface LocalTokenStripProps {
  /** Client filter id (e.g. "codex", "claude", "all") */
  client?: string;
  onOpenDetail?: () => void;
}

export function LocalTokenStrip({ client = 'all', onOpenDetail }: LocalTokenStripProps) {
  const normalizedClient = SUPPORTED_INSIGHTS_CLIENTS.has(client) ? client : 'all';
  const [range, setRange] = useState<RangePreset>('7d');
  const [kpi, setKpi] = useState<InsightsKpi | null>(null);
  const [loading, setLoading] = useState(false);

  const load = useCallback(
    async (force = false) => {
      setLoading(true);
      try {
        const qs = new URLSearchParams({
          client: normalizedClient,
          range,
          ...(force ? { force: '1' } : {}),
        });
        const res = await apiGet<InsightsSummaryResp>(`/api/insights?${qs.toString()}`);
        if (res?.ok && res.kpi) {
          setKpi(res.kpi);
        }
      } catch {
        // non-blocking telemetry bar
      } finally {
        setLoading(false);
      }
    },
    [normalizedClient, range],
  );

  useEffect(() => {
    void load(false);
  }, [load]);

  const cacheTotal = (kpi?.cacheReadTokens ?? 0) + (kpi?.cacheWriteTokens ?? 0);
  const hitRate = Number(kpi?.cacheHitRate ?? 0);

  return (
    <div className="lts-wrap">
    <section className="lts-bar" aria-label="本地 Token 用量摘要">
      <div className="lts-left">
        <span className="lts-brand">
          <BarChart2 size={14} className="lts-brand-ico" />
          <span>本地 Token</span>
        </span>
        <div className="lts-range-wrap">
          <UiSelect
            label="统计周期"
            hideLabel
            portal
            className="lts-range-select"
            value={range}
            options={RANGE_OPTIONS}
            onValueChange={(v) => setRange(v as RangePreset)}
          />
        </div>
      </div>

      <div className="lts-metrics">
        <div className="lts-metric">
          <span className="lts-lbl">输入</span>
          <span className="lts-val">{formatCnTokenCount(kpi?.inputTokens)}</span>
        </div>
        <div className="lts-metric">
          <span className="lts-lbl">输出</span>
          <span className="lts-val">{formatCnTokenCount(kpi?.outputTokens)}</span>
        </div>
        <div className="lts-metric">
          <span className="lts-lbl">缓存</span>
          <span className="lts-val">{formatCnTokenCount(cacheTotal)}</span>
        </div>
        <div className="lts-metric">
          <span className="lts-lbl">缓存命中率</span>
          <span className="lts-val">{hitRate > 0 ? `${hitRate.toFixed(1)}%` : '0%'}</span>
        </div>
        <div className="lts-metric">
          <span className="lts-lbl">合计</span>
          <span className="lts-val is-accent">{formatCnTokenCount(kpi?.totalTokens)}</span>
        </div>
        <div className="lts-metric">
          <span className="lts-lbl">轮次</span>
          <span className="lts-val">{formatTurns(kpi?.totalTurns)}</span>
        </div>
      </div>

      <div className="lts-actions">
        <button
          type="button"
          className={`lts-ico-btn${loading ? ' is-spin' : ''}`}
          disabled={loading}
          title="刷新本地 Token 统计"
          aria-label="刷新本地 Token 统计"
          onClick={() => void load(true)}
        >
          <RefreshCw size={13.5} />
        </button>
        {onOpenDetail && (
          <button type="button" className="lts-detail-btn" onClick={onOpenDetail}>
            <BarChart2 size={13} />
            <span>详情</span>
          </button>
        )}
      </div>
    </section>
    </div>
  );
}
