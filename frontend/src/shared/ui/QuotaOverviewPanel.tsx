import React, { useMemo, useState } from 'react';
import { ChevronDown, ChevronUp } from 'lucide-react';
import { UiSplitArcChart, type SplitArcItem } from '@ai-design-system/react/charts';
import {
  UiCalendarMonth,
  type CalendarDayMark,
  type CalendarLegendItem,
  type CalendarMarkTone,
} from '@ai-design-system/react/domain';
import { formatPlatformName } from '@/shared/ui/AccountCards';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import type { OfficialAccount, OfficialQuotaBucket } from '@/shared/types';
import './QuotaOverviewPanel.css';

const STORAGE_KEY = 'tomodesk.quotaOverviewCollapsed.v1';

const PLATFORM_TONE: Record<string, CalendarMarkTone> = {
  codex: 'success',
  antigravity: 'accent',
  claude: 'warning',
  gemini: 'info',
};

function readCollapsed(): boolean {
  try {
    return window.localStorage.getItem(STORAGE_KEY) === '1';
  } catch {
    return false;
  }
}

function saveCollapsed(collapsed: boolean) {
  try {
    window.localStorage.setItem(STORAGE_KEY, collapsed ? '1' : '0');
  } catch {
    // ignore storage errors
  }
}

function toLocalIsoDate(d: Date): string {
  const yyyy = d.getFullYear();
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  return `${yyyy}-${mm}-${dd}`;
}

export function formatResetShort(unixSec?: number, fallback?: string): string {
  if (unixSec && unixSec > 0) {
    const diffSec = Math.max(0, unixSec - Math.floor(Date.now() / 1000));
    if (diffSec <= 60) return '即将重置';
    const days = Math.floor(diffSec / 86400);
    const hours = Math.floor((diffSec % 86400) / 3600);
    const mins = Math.floor((diffSec % 3600) / 60);
    if (days > 0) return `${days}d ${hours}h`;
    if (hours > 0) return `${hours}h ${mins}m`;
    return `${mins}m`;
  }
  return fallback || '';
}

function formatResetClock(unixSec: number): string {
  const d = new Date(unixSec * 1000);
  if (Number.isNaN(d.getTime())) return '';
  const m = d.getMonth() + 1;
  const day = d.getDate();
  const hh = String(d.getHours()).padStart(2, '0');
  const mi = String(d.getMinutes()).padStart(2, '0');
  return `${m}/${day} ${hh}:${mi}`;
}

export function pickPrimaryPair(
  platform: string,
  buckets: OfficialQuotaBucket[],
  family?: 'gemini' | 'claude',
): Array<{ label: string; bucket: OfficialQuotaBucket }> {
  if (!buckets.length) return [];
  const byKey = new Map<string, OfficialQuotaBucket>();
  for (const b of buckets) byKey.set((b.key || '').toLowerCase(), b);

  if (platform === 'antigravity') {
    const g5 = byKey.get('gemini-5h') ?? buckets.find((b) => /gemini.*5h/i.test(b.label));
    const gw = byKey.get('gemini-weekly') ?? buckets.find((b) => /gemini.*(周|week|7d)/i.test(b.label));
    const c5 = byKey.get('3p-5h') ?? buckets.find((b) => /(claude|3p).*5h/i.test(b.label));
    const cw = byKey.get('3p-weekly') ?? buckets.find((b) => /(claude|3p).*(周|week|7d)/i.test(b.label));
    if (family === 'claude' && (c5 || cw)) {
      return [
        ...(c5 ? [{ label: '5h', bucket: c5 }] : []),
        ...(cw ? [{ label: '7d', bucket: cw }] : []),
      ];
    }
    if (g5 || gw) {
      return [
        ...(g5 ? [{ label: '5h', bucket: g5 }] : []),
        ...(gw ? [{ label: '7d', bucket: gw }] : []),
      ];
    }
    if (c5 || cw) {
      return [
        ...(c5 ? [{ label: '5h', bucket: c5 }] : []),
        ...(cw ? [{ label: '7d', bucket: cw }] : []),
      ];
    }
    const gp = byKey.get('gemini_pro');
    const gf = byKey.get('gemini_flash');
    if (gp || gf) {
      return [
        ...(gp ? [{ label: 'Pro', bucket: gp }] : []),
        ...(gf ? [{ label: 'Flash', bucket: gf }] : []),
      ];
    }
  }

  if (platform === 'codex') {
    const p = byKey.get('primary') ?? buckets[0];
    const s = byKey.get('secondary') ?? buckets[1];
    return [
      ...(p ? [{ label: p.label?.includes('5h') ? '5h' : p.label || '5h', bucket: p }] : []),
      ...(s ? [{ label: s.label?.includes('7d') ? '7d' : s.label || '7d', bucket: s }] : []),
    ];
  }

  if (platform === 'claude') {
    const fh = byKey.get('five_hour') ?? buckets[0];
    const sd = byKey.get('seven_day') ?? buckets[1];
    return [
      ...(fh ? [{ label: '5h', bucket: fh }] : []),
      ...(sd ? [{ label: '7d', bucket: sd }] : []),
    ];
  }

  if (platform === 'gemini') {
    const gp = byKey.get('gemini_pro') ?? buckets[0];
    const gf = byKey.get('gemini_flash') ?? buckets[1];
    return [
      ...(gp ? [{ label: 'Pro', bucket: gp }] : []),
      ...(gf ? [{ label: 'Flash', bucket: gf }] : []),
    ];
  }

  return buckets.slice(0, 2).map((b) => ({ label: b.label || b.key, bucket: b }));
}

export function resolveSplitArcTone(
  platform: string,
  value: number,
  idx: number,
): SplitArcItem['tone'] {
  if (value < 20) return 'danger';
  if (value < 50) return 'warning';
  if (platform === 'antigravity') return idx === 0 ? 'violet' : 'blue';
  return 'success';
}

export function buildOfficialSplitArcs(
  accountId: string,
  platform: string,
  buckets: OfficialQuotaBucket[],
  family?: 'gemini' | 'claude',
): SplitArcItem[] {
  const pair = pickPrimaryPair(platform, buckets, family);
  return pair.map(({ label, bucket }, idx) => {
    const val = Math.max(0, Math.min(100, Math.round(Number(bucket.remainingPct ?? 0))));
    return {
      id: `${accountId}-${family || 'primary'}-${bucket.key || idx}`,
      label,
      value: val,
      meta: formatResetShort(bucket.resetAt, bucket.resetLabel) || '有效',
      tone: resolveSplitArcTone(platform, val, idx),
    };
  });
}

function isLongWindowBucket(b: OfficialQuotaBucket): boolean {
  const s = `${b.key || ''} ${b.label || ''}`.toLowerCase();
  return /week|weekly|7d|seven_day|secondary/.test(s);
}

export interface QuotaOverviewPanelProps {
  accounts: readonly OfficialAccount[];
  activeIds?: ReadonlySet<string>;
  onSelectAccount?: (accountId: string) => void;
}

export function QuotaOverviewPanel({ accounts, activeIds, onSelectAccount }: QuotaOverviewPanelProps) {
  const [collapsed, setCollapsed] = useState<boolean>(readCollapsed);
  const [activeSeries, setActiveSeries] = useState<string | null>(null);

  const syncedAccounts = useMemo(
    () => accounts.filter((a) => a.quota?.status === 'ok' && (a.quota.buckets?.length ?? 0) > 0),
    [accounts],
  );

  // Pick up to 4 representative split-arc cards (1 per platform when multi-platform, or up to 4 accounts when single-platform)
  const arcCards = useMemo(() => {
    if (!syncedAccounts.length) return [];
    const platforms = Array.from(new Set(syncedAccounts.map((a) => a.platform)));
    const multiPlatform = platforms.length > 1;
    const chosen: OfficialAccount[] = [];

    if (multiPlatform) {
      for (const plat of platforms.slice(0, 4)) {
        const list = syncedAccounts.filter((a) => a.platform === plat);
        const preferred = list.find((a) => activeIds?.has(a.id) || a.active) ?? list[0];
        if (preferred) chosen.push(preferred);
      }
    } else {
      const sorted = [...syncedAccounts].sort((a, b) => {
        const aa = activeIds?.has(a.id) || Boolean(a.active) ? 1 : 0;
        const ba = activeIds?.has(b.id) || Boolean(b.active) ? 1 : 0;
        return ba - aa;
      });
      chosen.push(...sorted.slice(0, 4));
    }

    return chosen
      .map((acc) => {
        const arcs = buildOfficialSplitArcs(acc.id, acc.platform, acc.quota?.buckets ?? []);
        if (!arcs.length) return null;
        const seriesKey = multiPlatform ? acc.platform : acc.id;
        return {
          account: acc,
          seriesKey,
          title: multiPlatform ? formatPlatformName(acc.platform) : acc.label || acc.email || formatPlatformName(acc.platform),
          subtitle: multiPlatform ? acc.label || acc.email || '' : formatPlatformName(acc.platform),
          arcs,
        };
      })
      .filter((x): x is NonNullable<typeof x> => x !== null);
  }, [syncedAccounts, activeIds]);

  const { marks, legend, initialYear, initialMonth } = useMemo(() => {
    const now = new Date();
    const platforms = new Set(syncedAccounts.map((a) => a.platform));
    const multiPlatform = platforms.size > 1;
    const rawMarks: Array<CalendarDayMark & { resetAt: number }> = [];

    for (const acc of syncedAccounts) {
      const buckets = (acc.quota?.buckets ?? []).filter((b) => typeof b.resetAt === 'number' && b.resetAt > 0);
      if (!buckets.length) continue;
      const longBuckets = buckets.filter(isLongWindowBucket);
      const picked = longBuckets.length > 0 ? longBuckets : buckets.slice(0, 1);
      const seriesKey = multiPlatform ? acc.platform : acc.id;
      const tone: CalendarMarkTone = PLATFORM_TONE[acc.platform] ?? 'accent';
      const label = multiPlatform ? formatPlatformName(acc.platform) : acc.label || acc.email || formatPlatformName(acc.platform);

      for (const b of picked) {
        const ts = b.resetAt!;
        const dt = new Date(ts * 1000);
        if (Number.isNaN(dt.getTime())) continue;
        rawMarks.push({
          date: toLocalIsoDate(dt),
          label,
          tone,
          series: seriesKey,
          meta: formatResetClock(ts),
          resetAt: ts,
        });
      }
    }

    rawMarks.sort((a, b) => a.resetAt - b.resetAt);

    // Deduplicate marks on the same (date, series)
    const dedupMarks: CalendarDayMark[] = [];
    const seenMark = new Set<string>();
    const legendBySeries = new Map<string, CalendarLegendItem>();

    for (const m of rawMarks) {
      const key = `${m.date}::${m.series ?? ''}`;
      if (!seenMark.has(key)) {
        seenMark.add(key);
        dedupMarks.push({
          date: m.date,
          label: m.label,
          tone: m.tone,
          series: m.series,
          meta: m.meta,
        });
      }
      if (m.series && !legendBySeries.has(m.series)) {
        legendBySeries.set(m.series, {
          id: m.series,
          label: m.label ?? m.series,
          meta: m.meta,
          tone: m.tone,
          date: m.date,
          series: m.series,
        });
      }
    }

    const earliest = rawMarks[0]?.resetAt ? new Date(rawMarks[0].resetAt * 1000) : now;
    return {
      marks: dedupMarks,
      legend: Array.from(legendBySeries.values()).slice(0, 6),
      initialYear: earliest.getFullYear(),
      initialMonth: earliest.getMonth() + 1,
    };
  }, [syncedAccounts]);

  const [viewYm, setViewYm] = useState<{ year: number; month: number }>(() => ({
    year: initialYear,
    month: initialMonth,
  }));

  const todayIso = useMemo(() => toLocalIsoDate(new Date()), []);

  if (!arcCards.length) return null;

  const toggleCollapse = () => {
    setCollapsed((prev) => {
      const next = !prev;
      saveCollapsed(next);
      return next;
    });
  };

  return (
    <section className="qo-panel" aria-label="实时配额与重置日历">
      <div className="qo-head">
        <div className="qo-head-left">
          <span className="qo-title">实时配额全景</span>
          {activeSeries && (
            <button
              type="button"
              className="qo-clear-btn"
              onClick={() => setActiveSeries(null)}
            >
              取消高亮
            </button>
          )}
        </div>
        <button
          type="button"
          className="qo-toggle-btn"
          aria-expanded={!collapsed}
          onClick={toggleCollapse}
        >
          <span>{collapsed ? '展开全景' : '收起全景'}</span>
          {collapsed ? <ChevronDown size={13} /> : <ChevronUp size={13} />}
        </button>
      </div>

      {!collapsed && (
        <div className="qo-grid">
          <div className={`qo-arcs qo-arcs-${Math.min(arcCards.length, 4)}`}>
            {arcCards.map((card) => (
              <UiSplitArcChart
                key={card.account.id}
                title={card.title}
                subtitle={card.subtitle || undefined}
                arcs={card.arcs}
                size={112}
                strokeWidth={9}
                thresholdMode="remaining"
                interactive
                active={activeSeries === card.seriesKey}
                center={<PlatformLogo id={card.account.platform} size={24} title={card.title} />}
                onSelect={() => {
                  setActiveSeries((prev) => (prev === card.seriesKey ? null : card.seriesKey));
                  onSelectAccount?.(card.account.id);
                }}
              />
            ))}
          </div>

          {marks.length > 0 && (
            <div className="qo-calendar">
              <UiCalendarMonth
                variant="schedule"
                year={viewYm.year}
                month={viewYm.month}
                today={todayIso}
                locale="zh"
                subtitle="周期重置"
                showNavigation
                marks={marks}
                legend={legend}
                activeSeries={activeSeries}
                onActiveSeriesChange={setActiveSeries}
                onChangeMonth={setViewYm}
              />
            </div>
          )}
        </div>
      )}
    </section>
  );
}
