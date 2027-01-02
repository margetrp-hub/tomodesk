import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  Activity,
  AlertTriangle,
  Clock,
  Copy,
  FileDown,
  FolderOpen,
  FolderPlus,
  History,
  Layers,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Terminal,
  Trash2,
  Wallet,
  Wrench,
  X,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState, UiSkeleton } from '@ai-design-system/react/core';
import { UiPopover, UiSelect, UiTabs } from '@ai-design-system/react/primitives';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, apiPost } from '@/lib/api';
import { readJsonPref, writeJsonPref } from '@/lib/uiPrefsSync';
import { useApp } from '@/store/AppContext';
import type { BillingResponse, InsightsDailyPoint, InsightsPayload, InsightsSession } from '@/shared/types';
import './InsightsPage.css';

interface InsightsSessionRow extends InsightsSession {
  cwd?: string;
  lastMessage?: string;
  peakContextTokens?: number;
  updatedAtMs?: number;
}

interface InsightsRankingsBlock {
  projects?: Array<{ name: string; sessions?: number; tokens?: number; costUsd?: number }>;
  skills?: { totalKinds?: number; totalLoads?: number; items?: Array<{ name: string; count?: number }> };
  tools?: { totalKinds?: number; totalCalls?: number; items?: Array<{ name: string; count?: number }> };
  commands?: { totalKinds?: number; totalRuns?: number; items?: Array<{ name: string; count?: number }> };
}

interface InsightsFullResponse extends InsightsPayload {
  error?: string;
  needNode?: boolean;
  totalMatchedSessions?: number;
  rankings?: InsightsRankingsBlock;
  sessions?: InsightsSessionRow[];
}

type RangeKey = 'today' | '7d' | '30d' | 'all';
type SortKey = 'recent' | 'tokens' | 'context';
type ArchMode = 'all' | 'active' | 'archived';
type HeatmapMetric = 'sessions' | 'tokens';

interface FilterSnapshot {
  client: string;
  range: RangeKey;
  date: string;
  project: string;
  skill: string;
  tool: string;
  search: string;
  archMode: ArchMode;
}

const CLIENT_BADGE_MAP: Record<string, string> = {
  antigravity: 'AG',
  claude: 'CC',
  codex: 'CX',
  opencode: 'OC',
  cursor: 'CR',
  gemini: 'GM',
  magpie: 'MP',
  pi: 'PI',
  openclaw: 'CW',
  droid: 'DR',
  qwen: 'QW',
  codebuddy: 'BD',
  kimi: 'KM',
  aider: 'AD',
  zed: 'ZD',
  'roo-code': 'RC',
  nisoo: 'NS',
  cherry: 'CS',
  chatbox: 'CB',
};

const CLIENT_DISPLAY_MAP: Record<string, string> = {
  antigravity: 'Antigravity',
  claude: 'Claude Code',
  codex: 'Codex',
  opencode: 'OpenCode',
  cursor: 'Cursor',
  gemini: 'Gemini CLI',
  magpie: 'Magpie',
  pi: 'Pi',
  openclaw: 'OpenClaw',
  droid: 'Droid',
  qwen: 'Qwen Code',
  codebuddy: 'CodeBuddy',
  kimi: 'Kimi CLI',
  aider: 'Aider',
  zed: 'Zed',
  'roo-code': 'Roo Code',
  nisoo: 'Nisoo',
  cherry: 'Cherry Studio',
  chatbox: 'Chatbox',
};

function resolveClientLabel(c: { id: string; label?: string; name?: string; short?: string }): string {
  return (
    CLIENT_DISPLAY_MAP[c.id] ||
    (c.label || '').trim() ||
    (c.name || '').trim() ||
    (c.short || '').trim() ||
    CLIENT_BADGE_MAP[c.id] ||
    c.id
  );
}

function fmtUsd(amount: number | undefined): string {
  const n = Number(amount ?? 0);
  if (!Number.isFinite(n)) return '$0.00';
  return `$${n.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

function formatMoneyInText(raw: string): string {
  return raw.replace(/([$¥])(\d{4,}(?:\.\d+)?)/g, (_m, sym: string, numStr: string) => {
    const [intPart, decPart] = numStr.split('.');
    const intFmt = Number(intPart).toLocaleString('en-US');
    return decPart !== undefined ? `${sym}${intFmt}.${decPart}` : `${sym}${intFmt}`;
  });
}

const RANGE_OPTIONS: Array<{ key: RangeKey; label: string }> = [
  { key: 'today', label: '今天' },
  { key: '7d', label: '近7天' },
  { key: '30d', label: '近30天' },
  { key: 'all', label: '全部' },
];

const SORT_OPTIONS: Array<{ key: SortKey; label: string }> = [
  { key: 'recent', label: '最近更新' },
  { key: 'tokens', label: 'Token 总用量' },
  { key: 'context', label: '当前上下文' },
];

function fmtCompactTok(n: number | undefined): string {
  const v = Number(n) || 0;
  if (v >= 1_000_000_000) return `${(v / 1_000_000_000).toFixed(2)}B`;
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(2)}M`;
  if (v >= 1_000) return `${(v / 1_000).toFixed(1)}k`;
  return String(Math.round(v));
}

function fmtCountK(n: number | undefined): string {
  const v = Number(n) || 0;
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(1)}M`;
  if (v >= 10_000) return `${(v / 1_000).toFixed(1)}k`;
  return String(Math.round(v));
}

function fmtDurMs(ms: number | undefined): string {
  const v = Math.max(0, Number(ms) || 0);
  if (v < 1000) return `${Math.round(v)}ms`;
  const sec = Math.floor(v / 1000);
  if (sec < 60) return `${sec}s`;
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min}m ${sec % 60}s`;
  const hr = Math.floor(min / 60);
  return `${hr}h ${min % 60}m`;
}

function fmtRelTime(ms: number | undefined, iso?: string): string {
  let ts = Number(ms) || 0;
  if (!ts && iso) {
    const parsed = Date.parse(iso);
    if (Number.isFinite(parsed)) ts = parsed;
  }
  if (!ts) return '-';
  const diff = Math.max(0, Date.now() - ts);
  const mins = Math.floor(diff / 60_000);
  if (mins < 1) return '刚刚';
  if (mins < 60) return `${mins}分钟前`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs}小时前`;
  const days = Math.floor(hrs / 24);
  if (days < 30) return `${days}天前`;
  return `${Math.floor(days / 30)}月前`;
}

function stripEmoji(s: string | undefined): string {
  return String(s ?? '')
    .replace(/[\u{1F300}-\u{1FAFF}]/gu, '')
    .replace(/\s+/g, ' ')
    .trim();
}

function monotoneCubicPath(points: Array<{ x: number; y: number }>): string {
  const n = points.length;
  if (n === 0) return '';
  if (n === 1) return `M ${points[0].x.toFixed(2)} ${points[0].y.toFixed(2)}`;
  const dx: number[] = [];
  const m: number[] = [];
  for (let i = 0; i < n - 1; i++) {
    const dxi = points[i + 1].x - points[i].x;
    const dyi = points[i + 1].y - points[i].y;
    dx.push(dxi);
    m.push(Math.abs(dxi) < 1e-6 ? 0 : dyi / dxi);
  }
  const tangents: number[] = [m[0]];
  for (let i = 1; i < n - 1; i++) {
    if (m[i - 1] * m[i] <= 0) {
      tangents.push(0);
    } else {
      const w1 = dx[i - 1] + 2 * dx[i];
      const w2 = 2 * dx[i - 1] + dx[i];
      const denom = w1 / m[i - 1] + w2 / m[i];
      tangents.push(Math.abs(denom) < 1e-9 ? 0 : (w1 + w2) / denom);
    }
  }
  tangents.push(m[n - 2]);
  let path = `M ${points[0].x.toFixed(2)} ${points[0].y.toFixed(2)}`;
  for (let i = 0; i < n - 1; i++) {
    const h = dx[i] / 3;
    const cp1x = points[i].x + h;
    const cp1y = points[i].y + tangents[i] * h;
    const cp2x = points[i + 1].x - h;
    const cp2y = points[i + 1].y - tangents[i + 1] * h;
    path += ` C ${cp1x.toFixed(2)} ${cp1y.toFixed(2)}, ${cp2x.toFixed(2)} ${cp2y.toFixed(2)}, ${points[i + 1].x.toFixed(2)} ${points[i + 1].y.toFixed(2)}`;
  }
  return path;
}

async function copyTextSafe(txt: string): Promise<void> {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(txt);
      return;
    } catch {
      // fallback
    }
  }
  const ta = document.createElement('textarea');
  ta.value = txt;
  ta.style.position = 'fixed';
  ta.style.left = '-9999px';
  ta.style.top = '0';
  ta.style.opacity = '0';
  document.body.appendChild(ta);
  ta.select();
  document.execCommand('copy');
  ta.remove();
}

interface RingSegment {
  key: string;
  label: string;
  color: string;
  val: number;
  pctStr: string;
  valCompact: string;
  subStr: string;
}

function DonutRingCard({
  title,
  meta,
  segments,
  centerTop,
  centerSub,
  emptyHint,
}: {
  title: string;
  meta?: string;
  segments: RingSegment[];
  centerTop: string;
  centerSub: string;
  emptyHint?: string;
}) {
  const [hotIdx, setHotIdx] = useState<number | null>(null);
  const cx = 59;
  const cy = 59;
  const r = 45;
  const circ = 2 * Math.PI * r;
  const visibleSegments = segments.filter((s) => (Number(s.val) || 0) > 0);
  const total = visibleSegments.reduce((acc, s) => acc + (Number(s.val) || 0), 0);
  const nonZeroCount = visibleSegments.length;
  const gap = nonZeroCount > 1 ? 3.8 : 0;

  if (total <= 0) {
    return (
      <div className="ins-card ins-ring-card-empty">
        <div className="ins-card-head">
          <span className="ins-card-title">{title}</span>
          {meta && <span className="ins-card-meta">{meta}</span>}
        </div>
        <div className="ins-ring-empty">
          <span>{emptyHint || '当前日志源暂未包含细粒度分项记录'}</span>
        </div>
      </div>
    );
  }

  let offset = 0;
  const arcs = visibleSegments.map((s, idx) => {
    const v = Number(s.val) || 0;
    const rawLen = (v / total) * circ;
    const dashLen = Math.max(2, rawLen - gap);
    const dashGap = Math.max(0, circ - dashLen);
    const curOffset = offset;
    offset += rawLen;
    return { idx, s, dashLen, dashGap, curOffset };
  });

  const activeSeg = hotIdx !== null ? visibleSegments[hotIdx] : null;
  const dispTop = activeSeg ? activeSeg.pctStr : centerTop;
  const dispSub = activeSeg ? `${activeSeg.label} ${activeSeg.valCompact}` : centerSub;

  return (
    <div className="ins-card">
      <div className="ins-card-head">
        <span className="ins-card-title">{title}</span>
        {meta && <span className="ins-card-meta">{meta}</span>}
      </div>
      <div className="ins-ring-body">
        <div className="ins-ring-visual">
          <svg width="118" height="118" viewBox="0 0 118 118" style={{ overflow: 'visible' }}>
            <circle
              cx={cx}
              cy={cy}
              r={r}
              fill="none"
              stroke="color-mix(in srgb, var(--ui-border) 72%, transparent)"
              strokeWidth="10"
            />
            {arcs.map((a) => {
              const isHot = hotIdx === a.idx;
              const isDim = hotIdx !== null && !isHot;
              return (
                <circle
                  key={a.s.key}
                  cx={cx}
                  cy={cy}
                  r={r}
                  fill="none"
                  stroke={a.s.color}
                  strokeWidth={isHot ? 13 : 10}
                  strokeLinecap="butt"
                  strokeDasharray={`${a.dashLen.toFixed(2)} ${a.dashGap.toFixed(2)}`}
                  strokeDashoffset={(-a.curOffset).toFixed(2)}
                  transform={`rotate(-90 ${cx} ${cy})`}
                  style={{
                    opacity: isDim ? 0.36 : 1,
                    cursor: 'pointer',
                    transition: 'stroke-width 150ms ease, opacity 150ms ease',
                  }}
                  onPointerEnter={() => setHotIdx(a.idx)}
                  onPointerLeave={() => setHotIdx(null)}
                >
                  <title>{`${a.s.label}: ${a.s.pctStr}`}</title>
                </circle>
              );
            })}
          </svg>
          <div className="ins-ring-center">
            <strong>{dispTop}</strong>
            <span>{dispSub}</span>
          </div>
        </div>
        <div className="ins-ring-legend">
          {visibleSegments.map((s, idx) => {
            const isHot = hotIdx === idx;
            const isDim = hotIdx !== null && !isHot;
            return (
              <div
                key={s.key}
                className={`ins-lg-row${isHot ? ' hot' : ''}${isDim ? ' dim' : ''}`}
                onPointerEnter={() => setHotIdx(idx)}
                onPointerLeave={() => setHotIdx(null)}
              >
                <div className="ins-lg-top">
                  <span className="ins-lg-name">
                    <i className="ins-legend-dot" style={{ background: s.color }} />
                    <span>{s.label}</span>
                  </span>
                  <span className="ins-lg-pct">{s.pctStr}</span>
                </div>
                <div className="ins-lg-sub">{s.subStr}</div>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}

function RangeLineChart({
  series,
  defaultMeta,
  selectedDate,
  loading = false,
  onSelectDate,
}: {
  series: InsightsDailyPoint[];
  defaultMeta: string;
  selectedDate: string;
  loading?: boolean;
  onSelectDate: (dt: string) => void;
}) {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const [chartWidth, setChartWidth] = useState<number>(680);
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;
    const measure = () => {
      const w = Math.floor(el.clientWidth || 0);
      if (w >= 160) setChartWidth(w);
    };
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    let rafId = 0;
    const obs = new ResizeObserver((entries) => {
      const w = Math.floor(entries[0]?.contentRect?.width ?? el.clientWidth ?? 0);
      if (w < 160) return;
      if (rafId) cancelAnimationFrame(rafId);
      rafId = requestAnimationFrame(() => {
        rafId = 0;
        setChartWidth((prev) => (Math.abs(prev - w) >= 4 ? w : prev));
      });
    });
    obs.observe(el);
    return () => {
      if (rafId) cancelAnimationFrame(rafId);
      obs.disconnect();
    };
  }, []);

  const H = 184;
  const padL = 56;
  const padR = 58;
  const padT = 18;
  const padB = 30;
  const W = Math.max(320, chartWidth);
  const plotW = Math.max(120, W - padL - padR);
  const plotH = H - padT - padB;
  const baseY = padT + plotH;

  const buckets = useMemo(() => {
    if (!series.length) return [];
    const maxBuckets = Math.max(12, Math.min(31, Math.floor(plotW / 26)));
    const step = Math.max(1, Math.ceil(series.length / maxBuckets));
    const out: Array<{
      label: string;
      fullDate: string;
      singleDate: string;
      tokens: number;
      costUsd: number;
    }> = [];
    for (let i = 0; i < series.length; i += step) {
      const slice = series.slice(i, i + step);
      const firstDate = slice[0]?.date ?? '';
      const lastDate = slice[slice.length - 1]?.date ?? firstDate;
      out.push({
        label: firstDate.slice(5),
        fullDate: slice.length === 1 ? firstDate : `${firstDate} ~ ${lastDate}`,
        singleDate: slice.length === 1 ? firstDate : '',
        tokens: slice.reduce((a, x) => a + (Number(x.tokens) || 0), 0),
        costUsd: slice.reduce((a, x) => a + (Number(x.costUsd) || 0), 0),
      });
    }
    return out;
  }, [series, plotW]);

  const maxTok = Math.max(1, ...buckets.map((b) => b.tokens)) * 1.12;
  const maxCost = Math.max(0.01, ...buckets.map((b) => b.costUsd)) * 1.12;

  const sx = (idx: number) =>
    buckets.length <= 1 ? padL + plotW / 2 : padL + (idx / (buckets.length - 1)) * plotW;
  const syTok = (v: number) => padT + plotH - Math.max(0, Math.min(1, v / maxTok)) * plotH;
  const syCost = (v: number) => padT + plotH - Math.max(0, Math.min(1, v / maxCost)) * plotH;

  const tokPts = buckets.map((b, i) => ({ x: sx(i), y: syTok(b.tokens) }));
  const costPts = buckets.map((b, i) => ({ x: sx(i), y: syCost(b.costUsd) }));
  const tokPath = monotoneCubicPath(tokPts);
  const costPath = monotoneCubicPath(costPts);
  const areaPath =
    tokPts.length > 1
      ? `${tokPath} L ${tokPts[tokPts.length - 1].x.toFixed(2)} ${baseY.toFixed(2)} L ${tokPts[0].x.toFixed(2)} ${baseY.toFixed(2)} Z`
      : '';

  const maxTicks = Math.max(4, Math.min(9, Math.floor(plotW / 80)));
  const lblStep = Math.max(1, Math.ceil(buckets.length / maxTicks));
  const hoverBucket = hoverIdx !== null ? buckets[hoverIdx] : null;
  const activeMeta = hoverBucket
    ? `${hoverBucket.fullDate} · Token ${fmtCompactTok(hoverBucket.tokens)} · 费用 $${hoverBucket.costUsd.toFixed(2)}`
    : defaultMeta;

  const resolveNearestIdx = (clientX: number, rect: DOMRect): number => {
    if (!buckets.length || rect.width <= 0) return 0;
    const svgX = ((clientX - rect.left) / rect.width) * W;
    const clampedX = Math.max(padL, Math.min(W - padR, svgX));
    const u = buckets.length <= 1 ? 0 : ((clampedX - padL) / plotW) * (buckets.length - 1);
    return Math.max(0, Math.min(buckets.length - 1, Math.round(u)));
  };

  return (
    <div className="ins-card">
      <div className="ins-card-head">
        <span className="ins-card-title">
          <Activity size={14} />
          <span>范围用量趋势</span>
        </span>
        <div className="ins-card-meta">
          <span className="ins-legend-item">
            <i className="ins-legend-dot" style={{ background: 'var(--ui-accent)' }} />
            <span>Token 用量</span>
          </span>
          <span className="ins-legend-item">
            <i className="ins-legend-dot" style={{ background: 'var(--ui-success)' }} />
            <span>预估费用 (USD)</span>
          </span>
          <span>{activeMeta}</span>
        </div>
      </div>

      <div ref={hostRef} className="ins-chart-host">
        {!buckets.length ? (
          <div
            style={{
              height: H,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              color: 'var(--ui-muted)',
              fontSize: 13,
            }}
          >
            {loading ? '正在扫描全端本地会话并建立索引…' : '所选时间范围内暂无会话记录'}
          </div>
        ) : (
          <svg
            className="ins-chart-svg"
            viewBox={`0 0 ${W} ${H}`}
            preserveAspectRatio="none"
            style={{ cursor: hoverBucket?.singleDate ? 'pointer' : 'crosshair' }}
            onPointerMove={(e) => {
              const rect = e.currentTarget.getBoundingClientRect();
              setHoverIdx(resolveNearestIdx(e.clientX, rect));
            }}
            onPointerLeave={() => setHoverIdx(null)}
            onClick={(e) => {
              const rect = e.currentTarget.getBoundingClientRect();
              const idx = resolveNearestIdx(e.clientX, rect);
              const dt = buckets[idx]?.singleDate;
              if (dt) onSelectDate(dt);
            }}
          >
            <defs>
              <linearGradient id="insTokAreaGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="var(--ui-accent)" stopOpacity="0.20" />
                <stop offset="100%" stopColor="var(--ui-accent)" stopOpacity="0.01" />
              </linearGradient>
            </defs>

            {[0, 1, 2, 3].map((i) => {
              const ratio = i / 3;
              const y = padT + plotH * (1 - ratio);
              const tokLbl = i === 0 ? '0' : fmtCompactTok(maxTok * ratio);
              const costLbl = i === 0 ? '0' : `$${(maxCost * ratio).toFixed(maxCost >= 10 ? 0 : 2)}`;
              return (
                <g key={i}>
                  <line
                    x1={padL}
                    y1={y}
                    x2={W - padR}
                    y2={y}
                    stroke="color-mix(in srgb, var(--ui-border) 82%, transparent)"
                    strokeDasharray={i === 0 ? undefined : '3 3'}
                    strokeWidth="1"
                  />
                  <text
                    x={padL - 8}
                    y={y + 4}
                    textAnchor="end"
                    fontSize="12"
                    fill="var(--ui-muted)"
                    style={{ fontVariantNumeric: 'tabular-nums' }}
                  >
                    {tokLbl}
                  </text>
                  <text
                    x={W - padR + 8}
                    y={y + 4}
                    textAnchor="start"
                    fontSize="12"
                    fill="var(--ui-muted)"
                    style={{ fontVariantNumeric: 'tabular-nums' }}
                  >
                    {costLbl}
                  </text>
                </g>
              );
            })}

            {areaPath && <path d={areaPath} fill="url(#insTokAreaGrad)" />}
            {costPts.length > 1 && (
              <path
                d={costPath}
                fill="none"
                stroke="var(--ui-success)"
                strokeWidth="1.75"
                strokeDasharray="4 3"
                strokeLinecap="round"
              />
            )}
            {tokPts.length > 1 && (
              <path
                d={tokPath}
                fill="none"
                stroke="var(--ui-accent)"
                strokeWidth="2.2"
                strokeLinecap="round"
              />
            )}

            {tokPts.length === 1 && (
              <circle
                cx={tokPts[0].x}
                cy={tokPts[0].y}
                r="4"
                fill="var(--ui-accent)"
                stroke="var(--ui-surface)"
                strokeWidth="1.5"
              />
            )}

            {buckets.map((b, idx) => {
              const showTick = idx % lblStep === 0 || idx === buckets.length - 1;
              if (!showTick) return null;
              const isSelected = Boolean(selectedDate && b.singleDate === selectedDate);
              return (
                <text
                  key={`${b.fullDate}-${idx}`}
                  x={sx(idx)}
                  y={H - 8}
                  textAnchor="middle"
                  fontSize="12"
                  fontWeight={isSelected ? 600 : 400}
                  fill={isSelected ? 'var(--ui-text)' : 'var(--ui-muted)'}
                  style={{ fontVariantNumeric: 'tabular-nums' }}
                >
                  {b.label}
                </text>
              );
            })}

            {hoverIdx !== null && tokPts[hoverIdx] && costPts[hoverIdx] && (
              <g style={{ pointerEvents: 'none' }}>
                <line
                  x1={tokPts[hoverIdx].x}
                  y1={padT}
                  x2={tokPts[hoverIdx].x}
                  y2={baseY}
                  stroke="color-mix(in srgb, var(--ui-text) 35%, transparent)"
                  strokeWidth="1"
                  strokeDasharray="2 2"
                />
                <circle
                  cx={costPts[hoverIdx].x}
                  cy={costPts[hoverIdx].y}
                  r="3.5"
                  fill="var(--ui-success)"
                  stroke="var(--ui-surface)"
                  strokeWidth="1.4"
                />
                <circle
                  cx={tokPts[hoverIdx].x}
                  cy={tokPts[hoverIdx].y}
                  r="4.2"
                  fill="var(--ui-accent)"
                  stroke="var(--ui-surface)"
                  strokeWidth="1.5"
                />
              </g>
            )}
          </svg>
        )}
      </div>
    </div>
  );
}

interface RankRowItem {
  name: string;
  metric: number;
  rightText: string;
}

function RankListCard({
  title,
  meta,
  icon,
  items,
  selectedValue,
  onSelect,
}: {
  title: string;
  meta: string;
  icon: React.ReactNode;
  items: RankRowItem[];
  selectedValue?: string;
  onSelect?: (name: string) => void;
}) {
  const maxVal = Math.max(1, ...items.map((x) => x.metric));
  return (
    <div className="ins-card">
      <div className="ins-card-head">
        <span className="ins-card-title">
          {icon}
          <span>{title}</span>
        </span>
        <span className="ins-card-meta">{meta}</span>
      </div>
      {!items.length ? (
        <div style={{ fontSize: 12.5, color: 'var(--ui-muted)', padding: '6px 2px' }}>暂无统计数据</div>
      ) : (
        <div className="ins-rank-list">
          {items.slice(0, 8).map((it, idx) => {
            const pct = Math.max(4, Math.round((it.metric / maxVal) * 100));
            const color =
              idx === 0
                ? 'var(--ui-accent)'
                : idx === 1
                  ? 'color-mix(in srgb, var(--ui-accent) 72%, var(--ui-muted))'
                  : idx === 2
                    ? 'color-mix(in srgb, var(--ui-accent) 48%, var(--ui-muted))'
                    : 'color-mix(in srgb, var(--ui-text) 30%, var(--ui-soft))';
            const isSel = Boolean(selectedValue && selectedValue === it.name);
            return (
              <div
                key={it.name}
                className={`ins-rank-item${onSelect ? ' clickable' : ''}${isSel ? ' selected' : ''}`}
                onClick={onSelect ? () => onSelect(it.name) : undefined}
              >
                <div className="ins-rank-top">
                  <span className="ins-rank-name" title={it.name}>
                    <span className="ins-rank-idx">{String(idx + 1).padStart(2, '0')}</span>
                    <span>{it.name}</span>
                  </span>
                  <span className="ins-rank-val">{it.rightText}</span>
                </div>
                <div className="ins-rank-track">
                  <div className="ins-rank-fill" style={{ width: `${pct}%`, background: color }} />
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function InsightsPage({ headerSlot = null }: { headerSlot?: HTMLDivElement | null } = {}) {
  const { openSessionReplayModal, openCloudAccountModal, pushToast } = useApp();

  const [client, setClient] = useState<string>('all');
  const [range, setRange] = useState<RangeKey>(() => {
    const saved = readJsonPref<{ range?: string }>('ohlao_ins_prefs_v1', {});
    return saved.range === 'today' || saved.range === '7d' || saved.range === '30d' || saved.range === 'all'
      ? saved.range
      : '30d';
  });
  const [date, setDate] = useState<string>('');
  const [project, setProject] = useState<string>('');
  const [skill, setSkill] = useState<string>('');
  const [tool, setTool] = useState<string>('');
  const [search, setSearch] = useState<string>('');
  const [sortBy, setSortBy] = useState<SortKey>(() => {
    const saved = readJsonPref<{ sortBy?: string }>('ohlao_ins_prefs_v1', {});
    return saved.sortBy === 'recent' || saved.sortBy === 'tokens' || saved.sortBy === 'context'
      ? saved.sortBy
      : 'recent';
  });

  useEffect(() => {
    writeJsonPref('ohlao_ins_prefs_v1', { range, sortBy });
  }, [range, sortBy]);
  const [archMode, setArchMode] = useState<ArchMode>('all');
  const [hmMetric, setHmMetric] = useState<HeatmapMetric>('sessions');
  const [anomalyDismissed, setAnomalyDismissed] = useState<boolean>(false);

  const [loading, setLoading] = useState<boolean>(true);
  const [data, setData] = useState<InsightsFullResponse | null>(null);
  const [billing, setBilling] = useState<BillingResponse | null>(null);
  const [errMsg, setErrMsg] = useState<string>('');
  const [needNode, setNeedNode] = useState<boolean>(false);
  const [installingNode, setInstallingNode] = useState<boolean>(false);
  const [copyingId, setCopyingId] = useState<string>('');
  const [exportingMdId, setExportingMdId] = useState<string>('');
  const [sourcesOpen, setSourcesOpen] = useState<boolean>(false);
  const [extraDirs, setExtraDirs] = useState<string[]>([]);
  const [newSourceDir, setNewSourceDir] = useState<string>('');
  const [sourceBusy, setSourceBusy] = useState<boolean>(false);

  const reqSeqRef = useRef<number>(0);
  const sessSectionRef = useRef<HTMLDivElement | null>(null);
  const hmHostRef = useRef<HTMLDivElement | null>(null);
  const [hmWeeks, setHmWeeks] = useState<number>(15);

  useEffect(() => {
    const el = hmHostRef.current;
    if (!el) return;
    const calcWeeks = (w: number) => {
      if (w <= 0) return;
      const next = Math.max(13, Math.min(36, Math.floor((w - 22) / 16)));
      setHmWeeks((prev) => (prev !== next ? next : prev));
    };
    calcWeeks(el.clientWidth);
    if (typeof ResizeObserver === 'undefined') return;
    let rafId = 0;
    const obs = new ResizeObserver((entries) => {
      const w = Math.floor(entries[0]?.contentRect?.width ?? el.clientWidth ?? 0);
      if (w < 120) return;
      if (rafId) cancelAnimationFrame(rafId);
      rafId = requestAnimationFrame(() => {
        rafId = 0;
        calcWeeks(w);
      });
    });
    obs.observe(el);
    return () => {
      if (rafId) cancelAnimationFrame(rafId);
      obs.disconnect();
    };
  }, []);

  const fetchBilling = useCallback(async () => {
    try {
      const b = await apiGet<BillingResponse>('/api/billing');
      setBilling(b);
    } catch {
      // fallback to gatewayAccount inside /api/insights
    }
  }, []);

  const loadInsights = useCallback(
    async (force: boolean) => {
      const seq = ++reqSeqRef.current;
      setLoading(true);
      setErrMsg('');
      setNeedNode(false);

      const archParam = archMode === 'active' ? '0' : archMode === 'archived' ? 'only' : '1';
      const qs = new URLSearchParams({
        client,
        range,
        archived: archParam,
        archiveMode: archMode,
        sortBy,
      });
      if (search.trim()) qs.set('q', search.trim());
      if (date) qs.set('date', date);
      if (project) qs.set('project', project);
      if (skill) qs.set('skill', skill);
      if (tool) qs.set('tool', tool);
      if (force) qs.set('force', '1');

      try {
        const res = await apiGet<InsightsFullResponse>(`/api/insights?${qs.toString()}`);
        if (seq !== reqSeqRef.current) return;
        if (!res || !res.ok) {
          if (res?.needNode) {
            setNeedNode(true);
            setErrMsg(res.error || '需要 Node.js 22+ 运行时解析本地会话记录');
          } else {
            setErrMsg(res?.error || '本地用量统计加载失败');
          }
          return;
        }
        setData(res);
        if (Array.isArray(res.extraDirs)) {
          setExtraDirs(res.extraDirs);
        }
      } catch (e) {
        if (seq !== reqSeqRef.current) return;
        setErrMsg(e instanceof Error ? e.message : String(e));
      } finally {
        if (seq === reqSeqRef.current) {
          setLoading(false);
        }
      }
    },
    [client, range, archMode, sortBy, search, date, project, skill, tool],
  );

  const loadSources = useCallback(async () => {
    try {
      const res = await apiGet<{ ok?: boolean; extraDirs?: string[] }>('/api/insights/sources');
      if (Array.isArray(res?.extraDirs)) setExtraDirs(res.extraDirs);
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    void fetchBilling();
    void loadSources();
  }, [fetchBilling, loadSources]);

  useEffect(() => {
    const timer = setTimeout(() => {
      void loadInsights(false);
    }, search ? 180 : 0);
    return () => clearTimeout(timer);
  }, [loadInsights, search]);

  const activeClients = useMemo(() => {
    const raw = (data?.clients ?? []).filter((c) => c);
    const visible = raw.filter((c) => c.detected || (Number(c.sessionCount) || 0) > 0 || client === c.id);
    return visible.length > 0 ? visible : raw.slice(0, 6);
  }, [data?.clients, client]);

  const discoveredSources = useMemo(
    () => (Array.isArray(data?.discoveredSources) ? data.discoveredSources : []),
    [data?.discoveredSources],
  );

  const handleAddSourceDir = async (e: React.FormEvent) => {
    e.preventDefault();
    const p = newSourceDir.trim();
    if (!p) return;
    setSourceBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; extraDirs?: string[]; error?: string }>('/api/insights/sources', {
        action: 'add',
        path: p,
      });
      if (res && res.ok === false) throw new Error(res.error || '添加扫描目录失败');
      if (Array.isArray(res?.extraDirs)) setExtraDirs(res.extraDirs);
      setNewSourceDir('');
      pushToast({ text: `已添加会话扫描目录`, tone: 'ok' });
      void loadInsights(true);
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setSourceBusy(false);
    }
  };

  const handleRemoveSourceDir = async (p: string) => {
    setSourceBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; extraDirs?: string[]; error?: string }>('/api/insights/sources', {
        action: 'remove',
        path: p,
      });
      if (res && res.ok === false) throw new Error(res.error || '移除扫描目录失败');
      if (Array.isArray(res?.extraDirs)) setExtraDirs(res.extraDirs);
      pushToast({
        text: `已移除扫描目录`,
        tone: 'warn',
        undoLabel: '撤销',
        onUndo: async () => {
          const u = await apiPost<{ extraDirs?: string[] }>('/api/insights/sources', { action: 'add', path: p });
          if (Array.isArray(u?.extraDirs)) setExtraDirs(u.extraDirs);
          void loadInsights(true);
        },
      });
      void loadInsights(true);
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setSourceBusy(false);
    }
  };

  const totalAllSessions = useMemo(
    () => activeClients.reduce((sum, c) => sum + (Number(c.sessionCount) || 0), 0),
    [activeClients],
  );

  const hasActiveFilters = Boolean(
    client !== 'all' || date || project || skill || tool || search.trim() || archMode !== 'all',
  );

  const clearAllFiltersWithUndo = useCallback(() => {
    const snap: FilterSnapshot = { client, range, date, project, skill, tool, search, archMode };
    setClient('all');
    setRange('30d');
    setDate('');
    setProject('');
    setSkill('');
    setTool('');
    setSearch('');
    setArchMode('all');
    pushToast({
      text: '已重置全部统计筛选条件',
      undoLabel: '撤销',
      onUndo: () => {
        setClient(snap.client);
        setRange(snap.range);
        setDate(snap.date);
        setProject(snap.project);
        setSkill(snap.skill);
        setTool(snap.tool);
        setSearch(snap.search);
        setArchMode(snap.archMode);
      },
    });
  }, [client, range, date, project, skill, tool, search, archMode, pushToast]);

  const removeSingleFilterWithUndo = useCallback(
    (key: 'date' | 'project' | 'skill' | 'tool', label: string) => {
      const prev = key === 'date' ? date : key === 'project' ? project : key === 'skill' ? skill : tool;
      if (key === 'date') setDate('');
      else if (key === 'project') setProject('');
      else if (key === 'skill') setSkill('');
      else setTool('');
      pushToast({
        text: `已移除筛选「${label}」`,
        undoLabel: '撤销',
        onUndo: () => {
          if (key === 'date') setDate(prev);
          else if (key === 'project') setProject(prev);
          else if (key === 'skill') setSkill(prev);
          else setTool(prev);
        },
      });
    },
    [date, project, skill, tool, pushToast],
  );

  // Billing pill summary (merges /api/billing + gatewayAccount) with consistent thousands commas
  const billingDisplay = useMemo(() => {
    const ga = data?.gatewayAccount;
    if (billing?.ok) {
      const primary = formatMoneyInText(billing.primary || '可用');
      const todayTxt = billing.todayCost && billing.todayCost > 0 ? ` · 今日 ${fmtUsd(billing.todayCost)}` : '';
      return {
        text: `${primary}${todayTxt}`,
        tone: billing.needsTopup ? 'err' : 'ok',
      };
    }
    if (ga) {
      if (!ga.configured) return { text: '未绑定 Key', tone: 'warn' };
      if (ga.ok) {
        const primary = formatMoneyInText(ga.primary || '可用');
        const todayTxt = ga.todayCost && ga.todayCost > 0 ? ` · 今日 ${fmtUsd(Number(ga.todayCost))}` : '';
        return { text: `${primary}${todayTxt}`, tone: ga.needsTopup ? 'err' : 'ok' };
      }
      return { text: ga.error || '余额查询失败', tone: 'warn' };
    }
    if (billing && !billing.ok && billing.error) {
      return { text: billing.error, tone: 'warn' };
    }
    return { text: '查询余额', tone: 'warn' };
  }, [billing, data?.gatewayAccount]);

  const kpi = data?.kpi ?? {};

  // Responsive activity heatmap calendar grid (auto-fills 15 cols @ 318px or up to 36 cols when stacked)
  const heatmapData = useMemo(() => {
    const byDate = new Map<string, InsightsDailyPoint>();
    (data?.activityHeatmap ?? []).forEach((c) => byDate.set(c.date, c));
    const weeks = hmWeeks;
    const today = new Date();
    today.setHours(0, 0, 0, 0);
    const dow = (today.getDay() + 6) % 7;
    const endSun = new Date(today);
    endSun.setDate(today.getDate() + (6 - dow));
    const startMon = new Date(endSun);
    startMon.setDate(endSun.getDate() - (weeks * 7 - 1));

    let maxVal = 0;
    const monthLabels: string[] = [];
    const cols: Array<
      Array<{ dk: string; val: number; sessions: number; tokens: number; future: boolean }>
    > = [];
    let lastMonth = -1;
    let lastLabelCol = -10;

    for (let w = 0; w < weeks; w++) {
      const col: Array<{ dk: string; val: number; sessions: number; tokens: number; future: boolean }> = [];
      let mLabel = '';
      for (let d = 0; d < 7; d++) {
        const cur = new Date(startMon);
        cur.setDate(startMon.getDate() + w * 7 + d);
        const y = cur.getFullYear();
        const m = String(cur.getMonth() + 1).padStart(2, '0');
        const day = String(cur.getDate()).padStart(2, '0');
        const dk = `${y}-${m}-${day}`;
        if (d === 0 && cur.getMonth() !== lastMonth) {
          if (lastLabelCol >= 0 && w - lastLabelCol < 2) {
            monthLabels[lastLabelCol] = '';
          }
          mLabel = `${cur.getMonth() + 1}月`;
          lastMonth = cur.getMonth();
          lastLabelCol = w;
        }
        const item = byDate.get(dk);
        const sessions = Number(item?.sessions) || 0;
        const tokens = Number(item?.tokens) || 0;
        const val = hmMetric === 'sessions' ? sessions : tokens;
        if (val > maxVal) maxVal = val;
        col.push({ dk, val, sessions, tokens, future: cur > today });
      }
      monthLabels.push(mLabel);
      cols.push(col);
    }
    return { cols, monthLabels, maxVal };
  }, [data?.activityHeatmap, hmMetric, hmWeeks]);

  // Token & Timing ring segments (CraftUI categorical palette tokens with clean fallbacks)
  const tokenSegments = useMemo<RingSegment[]>(() => {
    const tb = data?.tokenBreakdown ?? {};
    const defs = [
      { key: 'systemPrompt', label: '系统提示词', color: 'var(--ui-category-1, var(--ui-category-blue-solid, var(--ui-accent)))' },
      { key: 'toolDefs', label: '工具定义', color: 'var(--ui-category-2, var(--ui-category-violet-solid, var(--ui-info)))' },
      { key: 'userMsg', label: '用户消息', color: 'var(--ui-category-3, var(--ui-category-teal-solid, var(--ui-success)))' },
      { key: 'injectedContext', label: '注入内容', color: 'var(--ui-category-4, var(--ui-category-amber-solid, var(--ui-warning)))' },
      { key: 'skillInject', label: '技能注入', color: 'var(--ui-category-5, var(--ui-category-rose-solid, var(--ui-danger)))' },
      { key: 'toolCall', label: '工具调用', color: 'var(--ui-category-6, var(--ui-category-lime-solid, var(--ui-success)))' },
      { key: 'thinking', label: '模型思考', color: 'var(--ui-category-7, color-mix(in srgb, var(--ui-category-violet-solid, var(--ui-info)) 65%, var(--ui-category-blue-solid, var(--ui-accent))))' },
      { key: 'response', label: '模型回复', color: 'var(--ui-category-8, color-mix(in srgb, var(--ui-category-teal-solid, var(--ui-success)) 62%, var(--ui-category-blue-solid, var(--ui-accent))))' },
      { key: 'unattributed', label: '未归属', color: 'var(--ui-category-9, color-mix(in srgb, var(--ui-muted) 68%, transparent))' },
    ];
    const sum = Math.max(1, defs.reduce((a, d) => a + (Number(tb[d.key]) || 0), 0));
    return defs.map((d) => {
      const val = Number(tb[d.key]) || 0;
      const pct = (val * 100) / sum;
      const pctStr = val === 0 ? '0%' : pct < 0.1 ? '<0.1%' : `${pct.toFixed(1)}%`;
      return {
        ...d,
        val,
        pctStr,
        valCompact: `≈${fmtCompactTok(val)}`,
        subStr: `≈${fmtCompactTok(val)}`,
      };
    });
  }, [data?.tokenBreakdown]);

  const timingSegments = useMemo<RingSegment[]>(() => {
    const tm = data?.timingBreakdown ?? {};
    const defs = [
      { key: 'waitMs', label: '模型等待', color: 'var(--ui-category-1, var(--ui-category-blue-solid, var(--ui-accent)))', extra: `${fmtCountK(kpi.totalModelCalls)} 次` },
      { key: 'thinkMs', label: '模型思考', color: 'var(--ui-category-2, var(--ui-category-violet-solid, var(--ui-info)))', extra: '推理流' },
      { key: 'replyMs', label: '模型回复', color: 'var(--ui-category-3, var(--ui-category-teal-solid, var(--ui-success)))', extra: '输出流' },
      { key: 'toolArgMs', label: '工具参数', color: 'var(--ui-category-4, var(--ui-category-amber-solid, var(--ui-warning)))', extra: `${fmtCountK(kpi.totalToolCalls)} 块` },
      { key: 'toolExecMs', label: '工具执行', color: 'var(--ui-category-6, var(--ui-category-lime-solid, var(--ui-success)))', extra: `${fmtCountK(kpi.totalToolCalls)} 次` },
      { key: 'overheadMs', label: '其他开销', color: 'var(--ui-category-9, color-mix(in srgb, var(--ui-muted) 68%, transparent))', extra: '调度' },
    ];
    const sum = Math.max(1, defs.reduce((a, d) => a + (Number(tm[d.key]) || 0), 0));
    return defs.map((d) => {
      const val = Number(tm[d.key]) || 0;
      const pct = (val * 100) / sum;
      const pctStr = val === 0 ? '0%' : pct < 0.1 ? '<0.1%' : `${pct.toFixed(1)}%`;
      return {
        ...d,
        val,
        pctStr,
        valCompact: fmtDurMs(val),
        subStr: `${fmtDurMs(val)} · ${d.extra}`,
      };
    });
  }, [data?.timingBreakdown, kpi.totalModelCalls, kpi.totalToolCalls]);

  // Rankings (supports both nested `rankings.*` and flat `topProjects/topSkills/topTools/topCommands`)
  const rankings = useMemo(() => {
    const rk = data?.rankings;
    const rawProjs = rk?.projects ?? data?.topProjects ?? [];
    const projItems: RankRowItem[] = rawProjs.map((p) => {
      const tok = Number(p.tokens) || 0;
      const sess = Number(p.sessions ?? ('count' in p ? p.count : 0)) || 0;
      return { name: p.name, metric: tok || sess, rightText: `×${sess} · ${fmtCompactTok(tok)}` };
    });

    const rawSkills = rk?.skills?.items ?? data?.topSkills ?? [];
    const skillItems: RankRowItem[] = rawSkills.map((s) => {
      const cnt = Number(s.count) || 0;
      return { name: s.name, metric: cnt, rightText: `×${fmtCountK(cnt)}` };
    });

    const rawTools = rk?.tools?.items ?? data?.topTools ?? [];
    const toolItems: RankRowItem[] = rawTools.map((t) => {
      const cnt = Number(t.count) || 0;
      return { name: t.name, metric: cnt, rightText: `×${fmtCountK(cnt)}` };
    });

    const rawCmds = rk?.commands?.items ?? data?.topCommands ?? [];
    const cmdItems: RankRowItem[] = rawCmds.map((c) => {
      const cnt = Number(c.count) || 0;
      return { name: c.name, metric: cnt, rightText: `×${fmtCountK(cnt)}` };
    });

    return {
      projItems,
      projMeta: `${projItems.length} 个项目 · ${fmtCompactTok(kpi.totalTokens)}`,
      skillItems,
      skillMeta: `${rk?.skills?.totalKinds ?? skillItems.length} 个技能 · ${fmtCountK(rk?.skills?.totalLoads ?? skillItems.reduce((a, x) => a + x.metric, 0))} 次加载`,
      toolItems,
      toolMeta: `${rk?.tools?.totalKinds ?? toolItems.length} 个工具 · ${fmtCountK(rk?.tools?.totalCalls ?? toolItems.reduce((a, x) => a + x.metric, 0))} 次调用`,
      cmdItems,
      cmdMeta: `${rk?.commands?.totalKinds ?? cmdItems.length} 个程序 · ${fmtCountK(rk?.commands?.totalRuns ?? cmdItems.reduce((a, x) => a + x.metric, 0))} 次执行`,
    };
  }, [data?.rankings, data?.topProjects, data?.topSkills, data?.topTools, data?.topCommands, kpi.totalTokens]);

  // Filtered & sorted session rows
  const filteredSessions = useMemo(() => {
    const q = search.trim().toLowerCase();
    let rows = (data?.sessions ?? []).slice();
    if (archMode === 'active') rows = rows.filter((r) => !r.archived);
    else if (archMode === 'archived') rows = rows.filter((r) => r.archived);
    if (q) {
      rows = rows.filter(
        (r) =>
          (r.title ?? '').toLowerCase().includes(q) ||
          (r.project ?? '').toLowerCase().includes(q) ||
          (r.cwd ?? '').toLowerCase().includes(q) ||
          (r.model ?? '').toLowerCase().includes(q) ||
          (r.lastMessage ?? '').toLowerCase().includes(q),
      );
    }
    if (sortBy === 'tokens') {
      rows.sort((a, b) => (Number(b.totalTokens) || 0) - (Number(a.totalTokens) || 0));
    } else if (sortBy === 'context') {
      rows.sort((a, b) => (Number(b.peakContextTokens) || 0) - (Number(a.peakContextTokens) || 0));
    } else {
      rows.sort((a, b) => (Number(b.updatedAtMs) || 0) - (Number(a.updatedAtMs) || 0));
    }
    return rows;
  }, [data?.sessions, archMode, search, sortBy]);

  const totalMatchedCount =
    typeof data?.totalMatchedSessions === 'number' && !search.trim()
      ? Math.max(filteredSessions.length, data.totalMatchedSessions)
      : filteredSessions.length;

  const replayQueue = useMemo(
    () =>
      filteredSessions.slice(0, 80).map((r) => ({
        sessionId: r.id,
        client: r.client || r.source || '',
      })),
    [filteredSessions],
  );

  const anomalies = useMemo(() => (Array.isArray(data?.cacheAnomalies) ? data.cacheAnomalies : []), [data?.cacheAnomalies]);
  const topAnomaly = anomalies[0] ?? null;

  const handleCopyHandoff = async (sess: InsightsSessionRow) => {
    setCopyingId(sess.id);
    try {
      const qs = new URLSearchParams({ client: sess.client || sess.source || '', id: sess.id });
      const res = await apiGet<{ ok?: boolean; markdown?: string; error?: string; stats?: { approxTokens?: number } }>(
        `/api/insights/handoff?${qs.toString()}`,
      );
      if (!res?.ok || !res.markdown) {
        pushToast({ text: `提取接力包失败：${res?.error || '未找到原始会话记录'}`, tone: 'err' });
        return;
      }
      await copyTextSafe(res.markdown);
      const tokStr = res.stats?.approxTokens ? ` · 源会话 ${fmtCompactTok(res.stats.approxTokens)}` : '';
      pushToast({ text: `已复制脱敏接力包${tokStr}`, tone: 'ok' });
    } catch (e) {
      pushToast({ text: `提取接力包失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setCopyingId('');
    }
  };

  const handleExportMd = async (sess: InsightsSessionRow) => {
    setExportingMdId(sess.id);
    try {
      const qs = new URLSearchParams({ source: sess.client || sess.source || '', id: sess.id });
      const res = await apiGet<{ ok?: boolean; filename?: string; markdown?: string; error?: string }>(
        `/api/insights/export-md?${qs.toString()}`,
      );
      if (!res?.ok || !res.markdown) {
        pushToast({ text: `导出 Markdown 失败：${res?.error || '未找到原始会话记录'}`, tone: 'err' });
        return;
      }
      const fname = res.filename || `session-${sess.id.slice(0, 12)}.md`;
      const blob = new Blob([res.markdown], { type: 'text/markdown;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = fname;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      await copyTextSafe(res.markdown).catch(() => {});
      pushToast({ text: `已导出 Markdown：${fname}`, tone: 'ok' });
    } catch (e) {
      pushToast({ text: `导出 Markdown 失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setExportingMdId('');
    }
  };

  const handleOpenCwd = async (cwd: string) => {
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/insights/open-cwd', { cwd });
      if (res && res.ok === false && res.error) {
        pushToast({ text: res.error, tone: 'warn' });
      }
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    }
  };

  const handleInstallNode = async () => {
    setInstallingNode(true);
    try {
      await apiPost('/api/install-node', {});
      pushToast({ text: '已触发内置 Node 22 安装任务，请留意底部日志', tone: 'ok' });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    } finally {
      setInstallingNode(false);
    }
  };

  const defaultChartMeta =
    data?.range?.startDate && data?.range?.endDate
      ? `${data.range.startDate} 至 ${data.range.endDate}`
      : '';

  const filterTags: Array<{ key: 'date' | 'project' | 'skill' | 'tool'; label: string }> = [];
  if (date) filterTags.push({ key: 'date', label: `日期 ${date}` });
  if (project) filterTags.push({ key: 'project', label: `项目 ${project}` });
  if (skill) filterTags.push({ key: 'skill', label: `技能 ${skill}` });
  if (tool) filterTags.push({ key: 'tool', label: `工具 ${tool}` });

  const rightToolbarControls = (
    <div className="ins-topbar-right">
      <button
        type="button"
        className="ins-billing-pill"
        title="云端账户余额"
        onClick={() => openCloudAccountModal('cloud')}
      >
        <Wallet size={13} style={{ color: 'var(--ui-muted)' }} />
        <span className={`ins-billing-val ${billingDisplay.tone}`}>{billingDisplay.text}</span>
      </button>

      <UiTabs
        variant="segment"
        size="sm"
        hidePanels
        label="时间范围"
        value={range}
        onValueChange={(v) => {
          setRange(v as RangeKey);
          setDate('');
        }}
        items={RANGE_OPTIONS.map((opt) => ({ value: opt.key, label: opt.label }))}
      />

      <UiPopover
        label="本地会话扫描数据源"
        side="bottom"
        align="end"
        open={sourcesOpen}
        onOpenChange={setSourcesOpen}
        className="ins-sources-popover"
        trigger={
          <UiButton variant={sourcesOpen ? 'secondary' : 'outline'} size="sm">
            <FolderPlus size={13} />
            <span>数据源 ({discoveredSources.length + extraDirs.length})</span>
          </UiButton>
        }
      >
        {({ close }) => (
          <div className="ins-sources-panel">
            <div className="ins-sources-head">
              <span className="ins-sources-title">本地会话扫描源</span>
              <UiBadge variant="quiet" tone="neutral">
                自动 {discoveredSources.length} / 自定义 {extraDirs.length}
              </UiBadge>
              <button type="button" className="ohlao-icon-btn" aria-label="关闭数据源面板" onClick={close}>
                <X size={13} />
              </button>
            </div>

            <form className="ins-sources-form" onSubmit={handleAddSourceDir}>
              <input
                type="text"
                className="ins-sources-input"
                placeholder="添加额外本地会话/配置目录（如 G:\CodexHome、D:\Backup\.claude）"
                value={newSourceDir}
                onChange={(e) => setNewSourceDir(e.target.value)}
              />
              <UiButton type="submit" variant="primary" size="sm" loading={sourceBusy} disabled={!newSourceDir.trim()}>
                <Plus size={13} />
                <span>添加目录</span>
              </UiButton>
            </form>

            {extraDirs.length > 0 && (
              <div className="ins-sources-list">
                {extraDirs.map((dir) => (
                  <div key={dir} className="ins-source-row">
                    <UiBadge variant="quiet" tone="accent">自定义</UiBadge>
                    <span className="ins-source-path" title={dir}>
                      {dir}
                    </span>
                    <UiButton
                      variant="ghost"
                      size="sm"
                      disabled={sourceBusy}
                      onClick={() => void handleRemoveSourceDir(dir)}
                      aria-label={`移除 ${dir}`}
                    >
                      <Trash2 size={12} />
                    </UiButton>
                  </div>
                ))}
              </div>
            )}

            {discoveredSources.length > 0 && (
              <div className="ins-sources-tags">
                {discoveredSources.map((s) => (
                  <span key={`${s.client}:${s.path}`} className="ins-source-chip" title={s.path}>
                    <PlatformLogo id={s.client} size={16} />
                    <strong>{CLIENT_BADGE_MAP[s.client] || s.client}</strong>
                    <span>{s.path}</span>
                  </span>
                ))}
              </div>
            )}
          </div>
        )}
      </UiPopover>

      <UiButton
        variant="outline"
        size="sm"
        loading={loading}
        onClick={() => {
          void fetchBilling();
          void loadInsights(true);
        }}
      >
        {!loading && <RefreshCw size={13} />}
        <span>刷新</span>
      </UiButton>
    </div>
  );

  return (
    <div className="ins-shell">
      {headerSlot ? createPortal(rightToolbarControls, headerSlot) : null}

      {/* Compact Client Filter Row */}
      <div className="ins-topbar">
        <div className="ins-client-pills" role="group" aria-label="按客户端筛选">
          <button
            type="button"
            className={`ins-cpill${client === 'all' ? ' active' : ''}`}
            onClick={() => setClient('all')}
          >
            <span>全部</span>
            <span className="ins-cpill-cnt">{totalAllSessions}</span>
          </button>
          {activeClients.map((c) => {
            const cnt = Number(c.sessionCount) || 0;
            const isAct = client === c.id;
            const label = resolveClientLabel(c);
            return (
              <button
                key={c.id}
                type="button"
                className={`ins-cpill${isAct ? ' active' : ''}${!cnt && !isAct ? ' empty' : ''}`}
                onClick={() => setClient(c.id)}
              >
                <PlatformLogo id={c.id} size={14} plain />
                <span>{label}</span>
                <span className="ins-cpill-cnt">{cnt}</span>
              </button>
            );
          })}
        </div>

        {!headerSlot && rightToolbarControls}
      </div>

      {/* Active Filter Chips */}
      {filterTags.length > 0 && (
        <div className="ins-active-filters">
          {filterTags.map((t) => (
            <button
              key={t.key}
              type="button"
              className="ins-ftag"
              onClick={() => removeSingleFilterWithUndo(t.key, t.label)}
            >
              <span>{t.label}</span>
              <X size={12} />
            </button>
          ))}
          {filterTags.length > 1 && (
            <button type="button" className="ins-ftag" onClick={clearAllFiltersWithUndo}>
              <span>清空全部</span>
              <X size={12} />
            </button>
          )}
        </div>
      )}

      {/* Main Scroll Flow */}
      <div className="ins-scroll">
        {/* In-flow Low-Cache Anomaly Banner */}
        {topAnomaly && !anomalyDismissed && (
          <div className="ins-anomaly-banner">
            <div className="ins-anomaly-left">
              <AlertTriangle size={15} className="ins-anomaly-icon" />
              <span>
                检测到 {anomalies.length} 个低缓存高消耗会话 · 「
                {topAnomaly.title || topAnomaly.project || topAnomaly.client}」（
                {topAnomaly.reason ||
                  `${fmtCompactTok(topAnomaly.totalTokens)} · 缓存命中 ${Number(topAnomaly.cacheHitRate ?? 0).toFixed(1)}%`}
                ）— {stripEmoji(topAnomaly.suggestion || '可导出接力包开启新会话以节省额度')}
              </span>
            </div>
            <div className="ins-anomaly-actions">
              {(topAnomaly.id || topAnomaly.sessionId) && (
                <UiButton
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    const targetId = topAnomaly.id || topAnomaly.sessionId || '';
                    const targetClient = topAnomaly.client || topAnomaly.source || '';
                    const queue = replayQueue.some((it) => it.sessionId === targetId)
                      ? replayQueue
                      : [{ sessionId: targetId, client: targetClient }, ...replayQueue];
                    openSessionReplayModal(targetId, targetClient, queue);
                  }}
                >
                  回放归因
                </UiButton>
              )}
              <UiButton
                variant="outline"
                size="sm"
                onClick={() => {
                  setSortBy('tokens');
                  if (topAnomaly.title) setSearch(topAnomaly.title.slice(0, 24));
                  sessSectionRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
                }}
              >
                定位会话
              </UiButton>
              <button
                type="button"
                className="ohlao-icon-btn"
                aria-label="关闭提示"
                onClick={() => setAnomalyDismissed(true)}
              >
                <X size={14} />
              </button>
            </div>
          </div>
        )}

        {/* Initial Index Scan Banner */}
        {loading && !data && !errMsg && (
          <div className="ins-anomaly-banner" role="status">
            <div className="ins-anomaly-left">
              <Activity size={15} style={{ color: 'var(--ui-accent)', flexShrink: 0 }} />
              <span>正在建立会话索引…</span>
            </div>
          </div>
        )}

        {/* Error / Node Runtime Missing */}
        {errMsg && (
          <div className="ins-error-card">
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
              <AlertTriangle size={15} style={{ color: 'var(--ui-danger)', flexShrink: 0 }} />
              <span>{errMsg}</span>
            </div>
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
              {needNode ? (
                <UiButton variant="primary" size="sm" loading={installingNode} onClick={() => void handleInstallNode()}>
                  安装内置 Node 22
                </UiButton>
              ) : (
                <UiButton variant="outline" size="sm" onClick={() => void loadInsights(true)}>
                  重试
                </UiButton>
              )}
            </div>
          </div>
        )}

        {/* 6 Core KPI Cards (1px Hairline Ledger) */}
        <div className="ins-kpi-grid">
          <div className="ins-kpi-cell">
            <span className="ins-kpi-lbl">全部会话</span>
            <strong className="ins-kpi-val">
              {loading && !data ? <UiSkeleton lines={1} /> : fmtCountK(kpi.totalSessions)}
            </strong>
            <span className="ins-kpi-sub">已归档 {kpi.archivedSessions ?? 0} 个</span>
          </div>
          <div className="ins-kpi-cell">
            <span className="ins-kpi-lbl">Token 消耗</span>
            <strong className="ins-kpi-val">
              {loading && !data ? <UiSkeleton lines={1} /> : fmtCompactTok(kpi.totalTokens)}
            </strong>
            <span className="ins-kpi-sub">轮次 {fmtCountK(kpi.totalTurns)}</span>
          </div>
          <div className="ins-kpi-cell">
            <span className="ins-kpi-lbl">预估费用</span>
            <strong className="ins-kpi-val">
              {loading && !data ? <UiSkeleton lines={1} /> : fmtUsd(kpi.estimatedCostUsd)}
            </strong>
            {kpi.cacheSavedUsd && kpi.cacheSavedUsd > 0 ? (
              <span className="ins-cache-saved-pill" title="Prompt Cache 命中相比全量输入估算节省费用">
                缓存已省 ≈ {kpi.cacheSavedUsd >= 1000 ? `$${fmtCountK(kpi.cacheSavedUsd)}` : fmtUsd(kpi.cacheSavedUsd)}
              </span>
            ) : (
              <span className="ins-kpi-sub">
                已计价 {kpi.pricedSessions ?? 0}/{kpi.totalSessions ?? 0}
              </span>
            )}
          </div>
          <div className="ins-kpi-cell">
            <span className="ins-kpi-lbl">缓存命中</span>
            <strong
              className={`ins-kpi-val${
                !loading && Number(kpi.cacheHitRate ?? 0) >= 65 ? ' is-hot' : ''
              }`}
            >
              {loading && !data ? <UiSkeleton lines={1} /> : `${Number(kpi.cacheHitRate ?? 0).toFixed(2)}%`}
            </strong>
            <span className="ins-kpi-sub">命中 {kpi.cacheHitSessions ?? 0} 个会话</span>
          </div>
          <div className="ins-kpi-cell">
            <span className="ins-kpi-lbl">工具调用</span>
            <strong className="ins-kpi-val">
              {loading && !data ? <UiSkeleton lines={1} /> : fmtCountK(kpi.totalToolCalls)}
            </strong>
            <span className="ins-kpi-sub">
              {(kpi.toolExecMs ?? 0) > 0
                ? `执行 ${fmtDurMs(kpi.toolExecMs)}`
                : `模型调用 ${fmtCountK(kpi.totalModelCalls)} 次`}
            </span>
          </div>
          <div className="ins-kpi-cell">
            <span className="ins-kpi-lbl">活跃时长</span>
            <strong className="ins-kpi-val">
              {loading && !data ? (
                <UiSkeleton lines={1} />
              ) : (kpi.activeDurationMs ?? 0) > 0 ? (
                fmtDurMs(kpi.activeDurationMs)
              ) : (
                '—'
              )}
            </strong>
            <span className="ins-kpi-sub">
              {(kpi.activeDurationMs ?? 0) > 0
                ? `模型调用 ${fmtCountK(kpi.totalModelCalls)} 次`
                : '当前日志未记录耗时'}
            </span>
          </div>
        </div>

        {/* Side-by-Side Row: Range Trend Line Chart (1fr) + Activity Heatmap (318px) */}
        <div className="ins-trend-row">
          <RangeLineChart
            series={data?.rangeSeries ?? []}
            defaultMeta={defaultChartMeta}
            selectedDate={date}
            loading={loading && !data}
            onSelectDate={(dt) => setDate((prev) => (prev === dt ? '' : dt))}
          />

          <div className="ins-card ins-hm-card">
            <div className="ins-card-head">
              <span className="ins-card-title">
                <Clock size={14} />
                <span>活跃度热力图</span>
              </span>
              <UiTabs
                variant="segment"
                size="sm"
                hidePanels
                label="热力图指标"
                value={hmMetric}
                onValueChange={(v) => setHmMetric(v as HeatmapMetric)}
                items={[
                  { value: 'sessions', label: '会话' },
                  { value: 'tokens', label: 'Token' },
                ]}
              />
            </div>

            <div ref={hmHostRef} className="ins-hm-wrap">
              <div className="ins-hm-grid">
                <div className="ins-hm-days">
                  <span>一</span>
                  <span />
                  <span>三</span>
                  <span />
                  <span>五</span>
                  <span />
                  <span />
                </div>
                <div className="ins-hm-cols-wrap">
                  <div className="ins-hm-months">
                    {heatmapData.monthLabels.map((m, idx) => (
                      <span key={idx}>{m}</span>
                    ))}
                  </div>
                  <div className="ins-hm-cols">
                    {heatmapData.cols.map((col, wIdx) => (
                      <div key={wIdx} className="ins-hm-col">
                        {col.map((cell) => {
                          if (cell.future) {
                            return <span key={cell.dk} className="ins-hm-cell future" />;
                          }
                          let lv = '';
                          if (cell.val > 0 && heatmapData.maxVal > 0) {
                            const r = cell.val / heatmapData.maxVal;
                            lv = r > 0.72 ? ' lv4' : r > 0.42 ? ' lv3' : r > 0.16 ? ' lv2' : ' lv1';
                          }
                          const isSel = date === cell.dk;
                          return (
                            <button
                              key={cell.dk}
                              type="button"
                              className={`ins-hm-cell${lv}${isSel ? ' sel' : ''}`}
                              title={`${cell.dk} · 会话 ${cell.sessions} 个 · Token ${fmtCompactTok(cell.tokens)}`}
                              aria-label={`${cell.dk} 会话 ${cell.sessions} 个`}
                              onClick={() => setDate((prev) => (prev === cell.dk ? '' : cell.dk))}
                            />
                          );
                        })}
                      </div>
                    ))}
                  </div>
                </div>
              </div>
            </div>

            <div className="ins-hm-foot">
              <span style={{ fontSize: 12, color: 'var(--ui-muted)', fontVariantNumeric: 'tabular-nums' }}>
                近 {hmWeeks} 周
              </span>
              <div className="ins-hm-legend">
                <span>少</span>
                <i className="ins-hm-swatch" style={{ background: 'var(--ui-soft)' }} />
                <i className="ins-hm-swatch" style={{ background: 'color-mix(in srgb, var(--ui-accent) 24%, var(--ui-soft))' }} />
                <i className="ins-hm-swatch" style={{ background: 'color-mix(in srgb, var(--ui-accent) 48%, var(--ui-soft))' }} />
                <i className="ins-hm-swatch" style={{ background: 'color-mix(in srgb, var(--ui-accent) 74%, var(--ui-soft))' }} />
                <i className="ins-hm-swatch" style={{ background: 'var(--ui-accent)' }} />
                <span>多</span>
              </div>
            </div>
          </div>
        </div>

        {/* Dual Donut Rings: Token Breakdown & Timing Breakdown (auto-silences all-zero noise) */}
        <div className="ins-two-col">
          <DonutRingCard
            title="Token 构成"
            meta={`总计 ${fmtCompactTok(kpi.totalTokens)}`}
            segments={tokenSegments}
            centerTop={fmtCompactTok(kpi.totalTokens)}
            centerSub="Token 用量"
            emptyHint="当前日志仅含总量统计，暂无分项拆解"
          />
          <DonutRingCard
            title="耗时拆解"
            meta={(kpi.outputTokPerSec ?? 0) > 0 ? `输出速度 ${kpi.outputTokPerSec} tok/s` : undefined}
            segments={timingSegments}
            centerTop={fmtDurMs(kpi.activeDurationMs)}
            centerSub="活跃时长"
            emptyHint="当前日志未记录分段耗时明细"
          />
        </div>

        {/* Spacious 2-Column Rankings */}
        <div className="ins-two-col">
          <RankListCard
            title="项目分布"
            meta={rankings.projMeta}
            icon={<FolderOpen size={14} />}
            items={rankings.projItems}
            selectedValue={project}
            onSelect={(v) => setProject((prev) => (prev === v ? '' : v))}
          />
          <RankListCard
            title="技能加载"
            meta={rankings.skillMeta}
            icon={<Layers size={14} />}
            items={rankings.skillItems}
            selectedValue={skill}
            onSelect={(v) => setSkill((prev) => (prev === v ? '' : v))}
          />
          <RankListCard
            title="工具调用"
            meta={rankings.toolMeta}
            icon={<Wrench size={14} />}
            items={rankings.toolItems}
            selectedValue={tool}
            onSelect={(v) => setTool((prev) => (prev === v ? '' : v))}
          />
          <RankListCard
            title="命令执行"
            meta={rankings.cmdMeta}
            icon={<Terminal size={14} />}
            items={rankings.cmdItems}
          />
        </div>

        {/* Sessions Table */}
        <div ref={sessSectionRef} className="ins-card">
          <div className="ins-sess-toolbar">
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
              <span className="ins-card-title">
                <History size={14} />
                <span>会话明细</span>
              </span>
              <UiBadge variant="quiet" mono tone="neutral">{totalMatchedCount}</UiBadge>
            </div>

            <div className="ins-search-wrap">
              <Search size={13} className="ins-search-ico" />
              <input
                type="text"
                className="ins-search-input"
                placeholder="搜索标题、项目、目录或模型…"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
              {search && (
                <button
                  type="button"
                  className="ins-search-clear"
                  aria-label="清空搜索"
                  onClick={() => setSearch('')}
                >
                  <X size={12} />
                </button>
              )}
            </div>

            <div className="ins-sess-controls">
              <div className="ins-select-wrap">
                <UiSelect
                  label="归档筛选"
                  hideLabel
                  portal
                  className="ins-select"
                  value={archMode}
                  onValueChange={(v) => setArchMode(v as ArchMode)}
                  options={[
                    { value: 'all', label: '全部状态' },
                    { value: 'active', label: '仅活跃' },
                    { value: 'archived', label: '仅已归档' },
                  ]}
                />
              </div>

              <UiTabs
                variant="segment"
                size="sm"
                hidePanels
                label="排序方式"
                value={sortBy}
                onValueChange={(v) => setSortBy(v as SortKey)}
                items={SORT_OPTIONS.map((opt) => ({ value: opt.key, label: opt.label }))}
              />
            </div>
          </div>

          {!filteredSessions.length ? (
            <UiEmptyState
              title={
                loading && !data
                  ? '正在扫描本机全端会话记录…'
                  : hasActiveFilters
                    ? '当前筛选条件下暂无匹配会话'
                    : '尚未扫描到本地 AI 会话记录'
              }
            >
              {hasActiveFilters && (
                <UiButton variant="outline" size="sm" onClick={clearAllFiltersWithUndo}>
                  <RotateCcw size={13} />
                  <span>重置全部筛选</span>
                </UiButton>
              )}
            </UiEmptyState>
          ) : (
            <div className="ohlao-hairline-list">
              {filteredSessions.slice(0, 80).map((r) => {
                const badge = CLIENT_BADGE_MAP[r.client] || (r.client || 'AI').slice(0, 2).toUpperCase();
                const lowCache =
                  (Number(r.totalTokens) || 0) >= 50_000 &&
                  (Number(r.cacheHitRate) || 0) > 0 &&
                  (Number(r.cacheHitRate) || 0) < 65;
                const subParts: string[] = [];
                if (r.model) subParts.push(r.model);
                subParts.push(`轮次 ${r.turns ?? 1}`);
                if (r.cacheHitRate && r.cacheHitRate > 0) subParts.push(`缓存 ${r.cacheHitRate}%`);
                if (r.lastMessage && r.lastMessage !== r.title) subParts.push(r.lastMessage);

                return (
                  <div key={`${r.client}-${r.id}`} className="ins-sess-row">
                    <div>
                      <PlatformLogo id={r.client} size={24} title={`${r.client} (${badge})`} />
                    </div>
                    <div className="ins-sess-main">
                      <div className="ins-sess-title" title={r.title || r.id}>
                        <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{r.title || r.id}</span>
                        {r.archived && <UiBadge variant="quiet" tone="warning">归档</UiBadge>}
                        {lowCache && (
                          <UiBadge variant="compound" prefix="低缓存" mono tone="warning">
                            {r.cacheHitRate}%
                          </UiBadge>
                        )}
                      </div>
                      <div className="ins-sess-sub">{subParts.join(' · ')}</div>
                    </div>
                    <div className="ins-sess-sub ins-col-proj" title={r.cwd || r.project || ''}>
                      {r.project || '未分组'}
                    </div>
                    <div className="ins-mono-r" title="累计总 Token">
                      {fmtCompactTok(r.totalTokens)}
                    </div>
                    <div className="ins-mono-r ins-col-peak" title="峰值单轮上下文">
                      峰值 {fmtCompactTok(r.peakContextTokens)}
                    </div>
                    <div className="ins-mono-r" style={{ color: 'var(--ui-muted)' }}>
                      {fmtRelTime(r.updatedAtMs, r.updatedAt)}
                    </div>
                    <div className="ins-sess-actions">
                      <UiButton
                        variant="outline"
                        size="sm"
                        onClick={() => openSessionReplayModal(r.id, r.client || r.source || '', replayQueue)}
                      >
                        回放
                      </UiButton>
                      <UiButton
                        variant="outline"
                        size="sm"
                        loading={copyingId === r.id}
                        onClick={() => void handleCopyHandoff(r)}
                      >
                        {copyingId !== r.id && <Copy size={12} />}
                        <span>接力包</span>
                      </UiButton>
                      <UiButton
                        variant="outline"
                        size="sm"
                        loading={exportingMdId === r.id}
                        onClick={() => void handleExportMd(r)}
                      >
                        {exportingMdId !== r.id && <FileDown size={12} />}
                        <span>导出 MD</span>
                      </UiButton>
                      {r.cwd && (
                        <UiButton variant="ghost" size="sm" onClick={() => void handleOpenCwd(r.cwd!)}>
                          目录
                        </UiButton>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
