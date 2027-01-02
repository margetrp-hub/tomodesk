import React, { useState } from 'react';
import {
  Activity,
  Check,
  ChevronDown,
  Clock,
  Copy,
  FileText,
  GripVertical,
  KeyRound,
  Loader2,
  MoreHorizontal,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Send,
  SlidersHorizontal,
  X,
} from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { UiDropdownMenu, type UiMenuItem } from '@ai-design-system/react/primitives';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { cleanHost } from '@/lib/api';
import type {
  AuditReport,
  IQMonitorEntry,
  KeyEntry,
  OfficialAccount,
  OfficialQuotaBucket,
} from '@/shared/types';
import './AccountCards.css';

// Shared pointer-spotlight lifecycle for brushed-titanium cards & rows.
// Tracks pointer coordinates on hover and guarantees cleanup on leave, cancel, or window blur
// so specular glow never remains frozen at card corners after the cursor moves away.
let titaniumSpotlightBlurBound = false;

function clearAllTitaniumSpotlights() {
  if (typeof document === 'undefined') return;
  document.querySelectorAll<HTMLElement>('[data-ti-hover="1"]').forEach((el) => {
    delete el.dataset.tiHover;
  });
}

function ensureTitaniumSpotlightWindowGuards() {
  if (titaniumSpotlightBlurBound || typeof window === 'undefined' || typeof document === 'undefined') {
    return;
  }
  titaniumSpotlightBlurBound = true;
  window.addEventListener('blur', clearAllTitaniumSpotlights, { passive: true });
  document.documentElement.addEventListener('pointerleave', clearAllTitaniumSpotlights, { passive: true });
}

export function updateTitaniumSpotlight(e: React.PointerEvent<HTMLElement>) {
  if (e.pointerType === 'touch') return;
  ensureTitaniumSpotlightWindowGuards();
  const el = e.currentTarget;
  const rect = el.getBoundingClientRect();
  el.style.setProperty('--ti-mx', `${(e.clientX - rect.left).toFixed(1)}px`);
  el.style.setProperty('--ti-my', `${(e.clientY - rect.top).toFixed(1)}px`);
  el.dataset.tiHover = '1';
}

export function clearTitaniumSpotlight(e: React.PointerEvent<HTMLElement>) {
  delete e.currentTarget.dataset.tiHover;
}

const TITANIUM_SPOTLIGHT_PROPS = {
  onPointerEnter: updateTitaniumSpotlight,
  onPointerMove: updateTitaniumSpotlight,
  onPointerLeave: clearTitaniumSpotlight,
  onPointerCancel: clearTitaniumSpotlight,
} as const;

export type AccountCardLayout = 'grid' | 'compact' | 'list';

export interface ProviderBalanceEntry {
  ok: boolean;
  loading?: boolean;
  needsTopup?: boolean;
  text: string;
  planName?: string;
  mode?: string;
  primary?: string;
  detail?: string;
  remainingUsd?: number;
  limitUsd?: number;
  usedUsd?: number;
  todayCost?: number;
  todayRequests?: number;
  totalCost?: number;
  cacheHitRate?: number;
  hasCacheStat?: boolean;
  unlimited?: boolean;
  currency?: string;
  checkedAt?: string;
}

const GENERIC_PROVIDER_PLANS = new Set([
  'google',
  'chatgpt',
  'openai',
  'claude',
  'anthropic',
  'gemini',
  'antigravity',
]);

const PLATFORM_PROVIDER_LABEL: Record<string, string> = {
  antigravity: 'Google',
  gemini: 'Google',
  codex: 'OpenAI',
  claude: 'Anthropic',
};

const PLATFORM_TIER_PRESETS: Record<string, string[]> = {
  antigravity: ['Free', 'Pro', 'Ultra'],
  gemini: ['Free', 'Pro', 'Ultra'],
  codex: ['Free', 'Plus', 'Pro 5x', 'Pro 20x', 'Team', 'Enterprise'],
  claude: ['Free', 'Pro', 'Max 5x', 'Max 20x', 'Team', 'Enterprise'],
};

export function formatCompactTierLabel(raw: string): string {
  const s = raw.trim();
  if (!s) return '';
  const up = s.toUpperCase();
  if (up.includes('GOOGLE ONE AI ULTRA')) return 'AI ULTRA';
  if (up.includes('GOOGLE ONE AI PRO')) return 'AI PRO';
  if (up.includes('GEMINI CODE ASSIST')) {
    if (up.includes('ENTERPRISE')) return 'ENTERPRISE';
    if (up.includes('STANDARD')) return 'STANDARD';
    if (up.includes('ULTRA')) return 'AI ULTRA';
    if (up.includes('PRO')) return 'AI PRO';
    return 'CODE ASSIST';
  }
  if (up.length > 16) return `${up.slice(0, 15)}…`;
  return up;
}

export function resolveOfficialTierInfo(account: OfficialAccount): {
  tier: string;
  tone: 'ultra' | 'max' | 'pro' | 'team' | 'free' | 'unknown';
  provider: string;
} {
  const provider = PLATFORM_PROVIDER_LABEL[account.platform] ?? formatPlatformName(account.platform);
  const candidates = [account.quota?.tier, account.plan];
  let tier = '';
  for (const raw of candidates) {
    const s = String(raw ?? '').trim();
    if (!s) continue;
    if (GENERIC_PROVIDER_PLANS.has(s.toLowerCase())) continue;
    tier = s;
    break;
  }
  const low = tier.toLowerCase();
  let tone: 'ultra' | 'max' | 'pro' | 'team' | 'free' | 'unknown' = 'unknown';
  if (!tier) {
    tone = 'unknown';
  } else if (low.includes('ultra') || low.includes('20x')) {
    tone = 'ultra';
  } else if (low.includes('max') || low.includes('5x')) {
    tone = 'max';
  } else if (low.includes('pro') || low.includes('plus')) {
    tone = 'pro';
  } else if (low.includes('team') || low.includes('business') || low.includes('enterprise')) {
    tone = 'team';
  } else if (low.includes('free')) {
    tone = 'free';
  } else {
    tone = 'pro';
  }
  return { tier, tone, provider };
}

export interface QuotaWindowCell {
  label: string;
  pct: number | null;
  subLabel: string;
  level: 'ok' | 'warn' | 'err' | 'muted';
}

export interface QuotaFamilyRow {
  id: string;
  logoId: string;
  name: string;
  dotTone: 'claude' | 'gemini' | 'codex';
  windows: QuotaWindowCell[];
}

const PLATFORM_NAMES: Record<string, string> = {
  antigravity: 'Antigravity',
  codex: 'Codex',
  claude: 'Claude Code',
  gemini: 'Gemini CLI',
  opencode: 'OpenCode',
  cursor: 'Cursor',
  windsurf: 'Windsurf',
  trae: 'Trae',
  kiro: 'Kiro',
  dsh: 'DSH NEXT',
  'grok-build': 'Grok Build',
  magpie: 'Magpie',
  cherry: 'Cherry Studio',
  vscode: 'VS Code',
  zed: 'Zed',
  openclaw: 'OpenClaw',
  goose: 'Goose',
};

export function formatPlatformName(id: string): string {
  return PLATFORM_NAMES[id] ?? id;
}

function formatDateTimeSlash(unixSec?: number): string {
  const ts = Number(unixSec ?? 0);
  if (!ts || !Number.isFinite(ts)) return '';
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return '';
  const now = new Date();
  const hh = String(d.getHours()).padStart(2, '0');
  const mi = String(d.getMinutes()).padStart(2, '0');
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  if (sameDay) return `${hh}:${mi}`;
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  return `${mm}-${dd} ${hh}:${mi}`;
}

function formatSyncVerb(raw?: string): string {
  const s = String(raw ?? '').trim();
  if (!s) return '';
  if (s.endsWith('同步') || s.endsWith('更新')) return s;
  const now = new Date();
  const todayPrefix = `${now.getMonth() + 1}月${now.getDate()}日 `;
  if (s.startsWith(todayPrefix)) {
    return `${s.slice(todayPrefix.length)} 同步`;
  }
  return `${s} 同步`;
}

export function formatTimeShort(date = new Date()): string {
  const mm = date.getMonth() + 1;
  const dd = date.getDate();
  const hh = String(date.getHours()).padStart(2, '0');
  const mi = String(date.getMinutes()).padStart(2, '0');
  return `${mm}月${dd}日 ${hh}:${mi}`;
}

function formatCompactReset(b?: OfficialQuotaBucket): string {
  if (!b) return '';
  if (b.resetAt && b.resetAt > 0) {
    const diffSec = Math.max(0, b.resetAt - Math.floor(Date.now() / 1000));
    if (diffSec <= 60) return '即将重置';
    const days = Math.floor(diffSec / 86400);
    const hours = Math.floor((diffSec % 86400) / 3600);
    const mins = Math.floor((diffSec % 3600) / 60);
    if (days > 0) return `${days}d ${hours}h ${mins}m`;
    if (hours > 0) return `${hours}h ${mins}m`;
    return `${mins}m`;
  }
  return b.resetLabel || '';
}

function pctLevel(pct: number): 'ok' | 'warn' | 'err' {
  if (pct >= 50) return 'ok';
  if (pct >= 20) return 'warn';
  return 'err';
}

function makeWindowCell(
  winLabel: string,
  b: OfficialQuotaBucket | undefined,
  blockedByWeekly = false,
): QuotaWindowCell {
  if (!b) {
    return { label: winLabel, pct: null, subLabel: '—', level: 'muted' };
  }
  const pct = Math.max(0, Math.min(100, Math.round(Number(b.remainingPct ?? 0))));
  if (blockedByWeekly && pct === 0) {
    return {
      label: winLabel,
      pct: null,
      subLabel: '周额度已用尽',
      level: 'muted',
    };
  }
  return {
    label: winLabel,
    pct,
    subLabel: formatCompactReset(b) || '有效',
    level: pctLevel(pct),
  };
}

export function groupBucketsIntoFamilies(platform: string, buckets: OfficialQuotaBucket[]): QuotaFamilyRow[] {
  if (!buckets.length) return [];
  const byKey = new Map<string, OfficialQuotaBucket>();
  for (const b of buckets) {
    byKey.set((b.key || '').toLowerCase(), b);
  }

  if (platform === 'antigravity') {
    const g5 = byKey.get('gemini-5h') ?? buckets.find((b) => /gemini.*5h/i.test(b.label));
    const gw = byKey.get('gemini-weekly') ?? buckets.find((b) => /gemini.*(周|week|7d)/i.test(b.label));
    const c5 = byKey.get('3p-5h') ?? buckets.find((b) => /(claude|3p).*5h/i.test(b.label));
    const cw = byKey.get('3p-weekly') ?? buckets.find((b) => /(claude|3p).*(周|week|7d)/i.test(b.label));

    const rows: QuotaFamilyRow[] = [];
    if (g5 || gw) {
      const gWeeklyZero = Boolean(gw && Math.round(gw.remainingPct) === 0);
      rows.push({
        id: 'gemini',
        logoId: 'gemini',
        name: 'Gemini',
        dotTone: 'gemini',
        windows: [makeWindowCell('5小时', g5, gWeeklyZero), makeWindowCell('周限', gw, false)],
      });
    }
    if (c5 || cw) {
      const cWeeklyZero = Boolean(cw && Math.round(cw.remainingPct) === 0);
      rows.push({
        id: 'claude',
        logoId: 'claude',
        name: 'Claude',
        dotTone: 'claude',
        windows: [makeWindowCell('5小时', c5, cWeeklyZero), makeWindowCell('周限', cw, false)],
      });
    }
    if (rows.length > 0) return rows;

    const gp = byKey.get('gemini_pro');
    const gf = byKey.get('gemini_flash');
    const c3 = byKey.get('claude_3p');
    if (gp || gf) {
      rows.push({
        id: 'gemini-fb',
        logoId: 'gemini',
        name: 'Gemini',
        dotTone: 'gemini',
        windows: [makeWindowCell('Pro', gp, false), makeWindowCell('Flash', gf, false)],
      });
    }
    if (c3) {
      rows.push({
        id: 'claude-fb',
        logoId: 'claude',
        name: 'Claude',
        dotTone: 'claude',
        windows: [makeWindowCell('配额', c3, false)],
      });
    }
    if (rows.length > 0) return rows;
  }

  if (platform === 'codex') {
    const p = byKey.get('primary') ?? buckets[0];
    const s = byKey.get('secondary') ?? buckets[1];
    const sZero = Boolean(s && Math.round(s.remainingPct) === 0);
    return [
      {
        id: 'codex',
        logoId: 'codex',
        name: 'Codex',
        dotTone: 'codex',
        windows: [
          makeWindowCell(p?.label?.includes('5h') ? '5小时' : p?.label || '5小时', p, sZero),
          ...(s ? [makeWindowCell(s.label?.includes('7d') ? '周限' : s.label || '周限', s, false)] : []),
        ],
      },
    ];
  }

  if (platform === 'claude') {
    const fh = byKey.get('five_hour') ?? buckets[0];
    const sd = byKey.get('seven_day') ?? buckets[1];
    const son = byKey.get('seven_day_sonnet');
    const opu = byKey.get('seven_day_opus');
    const sdZero = Boolean(sd && Math.round(sd.remainingPct) === 0);
    const rows: QuotaFamilyRow[] = [
      {
        id: 'claude-main',
        logoId: 'claude',
        name: 'Claude',
        dotTone: 'claude',
        windows: [
          makeWindowCell('5小时', fh, sdZero),
          ...(sd ? [makeWindowCell('周限', sd, false)] : []),
        ],
      },
    ];
    if (son || opu) {
      rows.push({
        id: 'claude-models',
        logoId: 'claude',
        name: '模型配额',
        dotTone: 'claude',
        windows: [
          ...(son ? [makeWindowCell('Sonnet 周限', son, false)] : []),
          ...(opu ? [makeWindowCell('Opus 周限', opu, false)] : []),
        ],
      });
    }
    return rows;
  }

  if (platform === 'gemini') {
    const gp = byKey.get('gemini_pro') ?? buckets[0];
    const gf = byKey.get('gemini_flash') ?? buckets[1];
    return [
      {
        id: 'gemini-cli',
        logoId: 'gemini',
        name: 'Gemini',
        dotTone: 'gemini',
        windows: [
          makeWindowCell(gp?.label || 'Pro', gp, false),
          ...(gf ? [makeWindowCell(gf.label || 'Flash', gf, false)] : []),
        ],
      },
    ];
  }

  const genericRows: QuotaFamilyRow[] = [];
  for (let i = 0; i < buckets.length; i += 2) {
    const pair = buckets.slice(i, i + 2);
    genericRows.push({
      id: `gen-${i}`,
      logoId: platform,
      name: formatPlatformName(platform),
      dotTone: 'codex',
      windows: pair.map((b) => makeWindowCell(b.label || b.key, b, false)),
    });
  }
  return genericRows;
}

function GhostCopyIcon({
  text,
  title = '复制地址',
  onCopied,
}: {
  text: string;
  title?: string;
  onCopied?: (v: string) => void;
}) {
  const [copied, setCopied] = useState(false);

  const handleCopy = (e: React.MouseEvent<HTMLButtonElement>) => {
    e.stopPropagation();
    void navigator.clipboard?.writeText(text).catch(() => {});
    setCopied(true);
    onCopied?.(text);
    window.setTimeout(() => setCopied(false), 1600);
  };

  return (
    <button
      type="button"
      className={`ac-ghost-copy${copied ? ' is-copied' : ''}`}
      title={copied ? '已复制' : title}
      aria-label={copied ? '已复制' : title}
      onClick={handleCopy}
    >
      {copied ? <Check size={13} /> : <Copy size={13} />}
    </button>
  );
}

export interface OfficialAccountCardProps {
  account: OfficialAccount;
  active: boolean;
  recommended?: boolean;
  layout?: AccountCardLayout;
  showPlatformBadge?: boolean;
  isEditing: boolean;
  editingLabel: string;
  switching?: boolean;
  refreshing?: boolean;
  relaunching?: boolean;
  onEditingLabelChange: (val: string) => void;
  onStartEdit: () => void;
  onSaveEdit: () => void;
  onCancelEdit: () => void;
  onSwitch: () => void;
  onRelaunch?: () => void;
  onUpdatePlan?: (plan: string) => void;
  onRefresh: () => void;
  onReauth: () => void;
  onDelete: () => void;
}

export function OfficialAccountCard({
  account,
  active,
  recommended = false,
  layout = 'grid',
  showPlatformBadge = false,
  isEditing,
  editingLabel,
  switching = false,
  refreshing = false,
  relaunching = false,
  onEditingLabelChange,
  onStartEdit,
  onSaveEdit,
  onCancelEdit,
  onSwitch,
  onRelaunch,
  onUpdatePlan,
  onRefresh,
  onReauth,
  onDelete,
}: OfficialAccountCardProps) {
  const title = account.email || account.label || '官方账号';
  const noteLabel = account.label && account.email && account.label !== account.email ? account.label : '';
  const { tier: tierTxt, tone: tierTone } = resolveOfficialTierInfo(account);
  const tierPresets = PLATFORM_TIER_PRESETS[account.platform] ?? ['Free', 'Plus', 'Pro', 'Ultra', 'Team'];
  const tierCompact = tierTxt ? formatCompactTierLabel(tierTxt) : '';
  const q = account.quota;
  const families = q?.status === 'ok' && q.buckets?.length ? groupBucketsIntoFamilies(account.platform, q.buckets) : [];
  const timeStamp = formatDateTimeSlash(account.lastUsedAt || q?.fetchedAt || account.capturedAt);

  const moreMenuItems: UiMenuItem[] = [
    { id: 'note', label: noteLabel ? '编辑账号备注' : '添加账号备注' },
    { id: 'refresh', label: '刷新实时配额', disabled: refreshing },
    { id: 'reauth', label: '重新登录授权' },
    ...(onUpdatePlan
      ? tierPresets.slice(0, 4).map((preset, idx): UiMenuItem => ({
          id: `plan:${preset}`,
          label: `标记套餐：${formatCompactTierLabel(preset)}${tierTxt.toLowerCase() === preset.toLowerCase() ? ' ✓' : ''}`,
          separator: idx === 0,
        }))
      : []),
    {
      id: 'delete',
      label: active ? '移出账号库' : '移入回收 / 删除',
      danger: true,
      separator: true,
    },
  ];

  const handleMoreSelect = (id: string) => {
    if (id === 'note') {
      onStartEdit();
    } else if (id === 'refresh') {
      onRefresh();
    } else if (id === 'reauth') {
      onReauth();
    } else if (id.startsWith('plan:') && onUpdatePlan) {
      onUpdatePlan(id.slice(5));
    } else if (id === 'delete') {
      onDelete();
    }
  };

  // Compute lowest remaining % & nearest reset label for List view telemetry
  let lowestPct: number | null = null;
  let lowestLevel: 'ok' | 'warn' | 'err' | 'muted' = 'ok';
  let nearestReset = '';
  const flatWindows: Array<{ famName: string; dotTone: string; label: string; pct: number | null; level: 'ok' | 'warn' | 'err' | 'muted' }> = [];
  for (const fam of families) {
    for (const win of fam.windows) {
      flatWindows.push({
        famName: fam.name,
        dotTone: fam.dotTone,
        label: win.label,
        pct: win.pct,
        level: win.level,
      });
      if (win.pct !== null && (lowestPct === null || win.pct < lowestPct)) {
        lowestPct = win.pct;
        lowestLevel = win.level;
        if (win.subLabel) nearestReset = win.subLabel;
      }
    }
  }

  // ── 1. Pixel-Locked Horizontal List Row (Unified Brushed Titanium 5-Column Grid) ──
  if (layout === 'list') {
    return (
      <article
        className={`ac-ti-row ac-ti-official-row${active ? ' is-active' : ''}${recommended ? ' is-recommended' : ''}`}
        data-official-card={account.id}
        {...TITANIUM_SPOTLIGHT_PROPS}
      >
        {/* Col 1: Pinhole LED + Identity + Note/Platform */}
        <div className="ac-ti-row-id">
          <span
            className={`ac-ti-led${active ? ' is-active' : q?.status === 'expired' ? ' is-err' : ''}`}
            aria-hidden="true"
          />
          {showPlatformBadge && (
            <PlatformLogo id={account.platform} size={18} plain title={formatPlatformName(account.platform)} />
          )}
          <div className="ac-ti-row-id-txt">
            {isEditing ? (
              <div className="ac-rename-row">
                <input
                  type="text"
                  className="ac-rename-inp"
                  value={editingLabel}
                  autoFocus
                  placeholder="输入账号备注…"
                  onChange={(e) => onEditingLabelChange(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') onSaveEdit();
                    if (e.key === 'Escape') onCancelEdit();
                  }}
                />
                <button type="button" className="ac-ti-ico-btn" aria-label="保存备注" onClick={onSaveEdit}>
                  <Check size={12} />
                </button>
                <button type="button" className="ac-ti-ico-btn" aria-label="取消" onClick={onCancelEdit}>
                  <X size={12} />
                </button>
              </div>
            ) : (
              <div className="ac-ti-row-title-line">
                <span className="ac-ti-row-title" title={title}>
                  {title}
                </span>
              </div>
            )}
            <div className="ac-ti-row-sub">
              {noteLabel && <span className="ac-ti-sub-mono">{noteLabel}</span>}
              {!noteLabel && showPlatformBadge && (
                <span className="ac-ti-sub-mono">{formatPlatformName(account.platform)}</span>
              )}
              {!noteLabel && !showPlatformBadge && (
                <span className="ac-ti-sub-mono">{timeStamp ? `${timeStamp} 同步` : '官方订阅账号'}</span>
              )}
            </div>
          </div>
        </div>

        {/* Col 2: Tier Jewel + Status / Credits */}
        <div className="ac-ti-row-spec">
          <div className="ac-ti-row-spec-top">
            {tierCompact ? (
              <span className={`ac-badge-tier is-${tierTone}`} title={tierTxt}>
                {tierCompact}
              </span>
            ) : (
              <span className="ac-ti-etched">官方订阅</span>
            )}
            {!active && recommended && (
              <span className="ac-badge-rec" title="当前同端账号余量偏低，此备用号额度最充裕">
                推荐接力
              </span>
            )}
          </div>
          <div className="ac-ti-row-spec-sub">
            {q?.extraText || (timeStamp ? `${timeStamp} 同步` : '待同步配额')}
          </div>
        </div>

        {/* Col 3: Inline Quota Window Pills */}
        <div className="ac-ti-row-key ac-ti-off-list-quota">
          {flatWindows.length > 0 ? (
            <div className="ac-ti-off-chips">
              {flatWindows.slice(0, 2).map((w, idx) => (
                <span key={idx} className="ac-ti-off-chip" title={`${w.famName} ${w.label}`}>
                  <span className={`ac-fam-dot is-${w.dotTone}`} aria-hidden="true" />
                  <span className="ac-ti-off-chip-lbl">{w.label}</span>
                  <span className={`ac-ti-off-chip-pct is-${w.level}`}>
                    {w.pct === null ? '—' : `${w.pct}%`}
                  </span>
                </span>
              ))}
            </div>
          ) : q?.status === 'expired' ? (
            <button type="button" className="ac-ti-retry-link" onClick={onReauth}>
              令牌已过期，重新授权
            </button>
          ) : (
            <span className="ac-ti-key-mono">待同步配额</span>
          )}
        </div>

        {/* Col 4: Lowest Remaining % + Reset Countdown */}
        <div className="ac-ti-row-bal">
          {lowestPct !== null ? (
            <>
              <div className={`ac-ti-row-money is-pct-${lowestLevel}`}>
                <span className="ac-ti-whole">{lowestPct}%</span>
              </div>
              <div className="ac-ti-row-bal-sub">{nearestReset || '最低窗口余量'}</div>
            </>
          ) : q?.status === 'expired' ? (
            <span className="ac-ti-row-err">需重新授权</span>
          ) : (
            <>
              <span className="ac-ti-row-muted">未同步</span>
              <span className="ac-ti-row-bal-sub">官方配额</span>
            </>
          )}
        </div>

        {/* Col 5: Controls + Fixed-Width 78px CTA */}
        <div className="ac-ti-row-acts">
          <div className="ac-ti-tool-strip ac-ti-hover-fade">
            {active && onRelaunch && (
              <button
                type="button"
                className="ac-ti-ico-btn"
                disabled={relaunching}
                title="启动客户端"
                aria-label="启动客户端"
                onClick={onRelaunch}
              >
                {relaunching ? <Loader2 size={13.5} className="ac-spin" /> : <Play size={13.5} />}
              </button>
            )}
            <button
              type="button"
              className={`ac-ti-ico-btn${refreshing ? ' is-spin' : ''}`}
              disabled={refreshing}
              title="刷新实时额度"
              aria-label="刷新实时额度"
              onClick={onRefresh}
            >
              <RefreshCw size={13.5} />
            </button>
            <UiDropdownMenu
              label="账号更多操作"
              items={moreMenuItems}
              onSelect={handleMoreSelect}
              trigger={
                <button type="button" className="ac-ti-ico-btn" title="更多操作" aria-label="更多操作">
                  <MoreHorizontal size={14} />
                </button>
              }
            />
          </div>

          {active ? (
            <span className="ac-ti-active-pill is-row">
              <Check size={12} strokeWidth={2.4} />
              <span>使用中</span>
            </span>
          ) : (
            <button
              type="button"
              className="ac-ti-switch-btn is-row"
              disabled={switching}
              onClick={onSwitch}
            >
              {switching ? <Loader2 size={12} className="ac-spin" /> : null}
              <span>{switching ? '切换中…' : '切换'}</span>
            </button>
          )}
        </div>
      </article>
    );
  }

  // ── 2. Compact Overview Card (Unified Brushed Titanium) ──
  if (layout === 'compact') {
    return (
      <article
        className={`ac-ti-card is-compact ac-ti-official${active ? ' is-active' : ''}${recommended ? ' is-recommended' : ''}`}
        data-official-card={account.id}
        {...TITANIUM_SPOTLIGHT_PROPS}
      >
        <div className="ac-ti-head">
          <div className="ac-ti-ident">
            <div className="ac-ti-name-row">
              <span
                className={`ac-ti-led${active ? ' is-active' : q?.status === 'expired' ? ' is-err' : ''}`}
                aria-hidden="true"
              />
              {showPlatformBadge && (
                <PlatformLogo id={account.platform} size={17} plain title={formatPlatformName(account.platform)} />
              )}
              {isEditing ? (
                <div className="ac-rename-row">
                  <input
                    type="text"
                    className="ac-rename-inp"
                    value={editingLabel}
                    autoFocus
                    placeholder="输入账号备注…"
                    onChange={(e) => onEditingLabelChange(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') onSaveEdit();
                      if (e.key === 'Escape') onCancelEdit();
                    }}
                  />
                  <button type="button" className="ac-ti-ico-btn" aria-label="保存备注" onClick={onSaveEdit}>
                    <Check size={12} />
                  </button>
                  <button type="button" className="ac-ti-ico-btn" aria-label="取消" onClick={onCancelEdit}>
                    <X size={12} />
                  </button>
                </div>
              ) : (
                <span className="ac-ti-title" title={title}>
                  {title}
                </span>
              )}
            </div>
          </div>

          <div className="ac-ti-head-right">
            {!active && recommended && <span className="ac-badge-rec">推荐</span>}
            {tierCompact ? (
              <span className={`ac-badge-tier is-${tierTone}`} title={tierTxt}>
                {tierCompact}
              </span>
            ) : null}
          </div>
        </div>

        {/* Inline Dot Quota Summary Lines */}
        <div className="ac-ti-compact-lines">
          {families.length > 0 ? (
            families.map((fam) => (
              <div key={fam.id} className="ac-compact-line">
                {fam.windows.map((win, idx) => (
                  <span key={`${fam.id}-${idx}`} className="ac-compact-item">
                    <span className={`ac-fam-dot is-${fam.dotTone}`} aria-hidden="true" />
                    <span className="ac-compact-name">
                      {fam.name} {win.label}
                    </span>
                    <span className={`ac-compact-pct is-${win.level}`}>
                      {win.pct === null ? '—' : `${win.pct}%`}
                    </span>
                  </span>
                ))}
              </div>
            ))
          ) : q?.status === 'expired' ? (
            <div className="ac-compact-status">
              <span className="ac-warn-pill sm">令牌已过期</span>
              <button type="button" className="ac-ti-retry-link" onClick={onReauth}>
                重新授权
              </button>
            </div>
          ) : (
            <div className="ac-ti-meta-line">待同步配额</div>
          )}
          {q?.extraText && <div className="ac-ti-credits-line">{q.extraText}</div>}
        </div>

        {/* Bottom Machined Groove */}
        <div className="ac-ti-foot">
          <div className="ac-ti-spec" onClick={onStartEdit} title="设置或修改备注">
            <span className="ac-ti-key-sub ac-ti-note-trigger">
              <FileText size={11} />
              <span>{noteLabel || (timeStamp ? `${timeStamp} 同步` : '加备注')}</span>
            </span>
          </div>
          <div className="ac-ti-foot-right">
            <div className="ac-ti-tool-strip ac-ti-hover-fade">
              <button
                type="button"
                className={`ac-ti-ico-btn${refreshing ? ' is-spin' : ''}`}
                disabled={refreshing}
                title="刷新实时额度"
                aria-label="刷新实时额度"
                onClick={onRefresh}
              >
                <RefreshCw size={13} />
              </button>
              <UiDropdownMenu
                label="账号更多操作"
                items={moreMenuItems}
                onSelect={handleMoreSelect}
                trigger={
                  <button type="button" className="ac-ti-ico-btn" title="更多操作" aria-label="更多操作">
                    <MoreHorizontal size={13.5} />
                  </button>
                }
              />
            </div>
            {active ? (
              <span className="ac-ti-active-pill">
                <Check size={12} strokeWidth={2.4} />
                <span>使用中</span>
              </span>
            ) : (
              <button
                type="button"
                className="ac-ti-switch-btn"
                disabled={switching}
                onClick={onSwitch}
              >
                {switching ? <Loader2 size={12} className="ac-spin" /> : null}
                <span>{switching ? '切换中…' : '切换'}</span>
              </button>
            )}
          </div>
        </div>
      </article>
    );
  }

  // ── 3. Detailed Card (`grid`) — Apple Space Black Brushed Titanium (Active) & Bead-Blasted Silver (Standby) ──
  return (
    <article
      className={`ac-ti-card ac-ti-official${active ? ' is-active' : ''}${recommended ? ' is-recommended' : ''}`}
      data-official-card={account.id}
      {...TITANIUM_SPOTLIGHT_PROPS}
    >
      {/* Top Bar: Pinhole LED + Email + Jewel Tier / Etched Status */}
      <div className="ac-ti-head">
        <div className="ac-ti-ident">
          <div className="ac-ti-name-row">
            <span
              className={`ac-ti-led${active ? ' is-active' : q?.status === 'expired' ? ' is-err' : ''}`}
              aria-hidden="true"
            />
            {showPlatformBadge && (
              <PlatformLogo id={account.platform} size={18} plain title={formatPlatformName(account.platform)} />
            )}
            {isEditing ? (
              <div className="ac-rename-row">
                <input
                  type="text"
                  className="ac-rename-inp"
                  value={editingLabel}
                  autoFocus
                  placeholder="输入账号备注…"
                  onChange={(e) => onEditingLabelChange(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') onSaveEdit();
                    if (e.key === 'Escape') onCancelEdit();
                  }}
                />
                <button type="button" className="ac-ti-ico-btn" aria-label="保存备注" onClick={onSaveEdit}>
                  <Check size={12} />
                </button>
                <button type="button" className="ac-ti-ico-btn" aria-label="取消" onClick={onCancelEdit}>
                  <X size={12} />
                </button>
              </div>
            ) : (
              <span className="ac-ti-title" title={title}>
                {title}
              </span>
            )}
          </div>
          <div className="ac-ti-host-row ac-ti-off-meta">
            <span className="ac-ti-meta-clock">
              <Clock size={11.5} />
              <span>{timeStamp ? `${timeStamp} 同步` : '尚未同步'}</span>
            </span>
            <button type="button" className="ac-ti-note-btn" onClick={onStartEdit} title="设置或修改备注">
              <FileText size={11} />
              <span>{noteLabel || '加备注'}</span>
            </button>
            {showPlatformBadge && (
              <span className="ac-ti-plat-chip">{formatPlatformName(account.platform)}</span>
            )}
          </div>
        </div>

        <div className="ac-ti-head-right">
          {!active && recommended && (
            <span className="ac-badge-rec" title="当前同端账号余量偏低，此备用号额度最充裕">
              推荐接力
            </span>
          )}
          {tierCompact ? (
            <span className={`ac-badge-tier is-${tierTone}`} title={tierTxt}>
              {tierCompact}
            </span>
          ) : (
            <span className="ac-ti-etched">官方订阅</span>
          )}
        </div>
      </div>

      {/* Center Multi-Family Quota Matrix (High-Contrast Machined Meters) */}
      <div className="ac-ti-quota-body">
        {families.length > 0 ? (
          <div className="ac-quota-matrix">
            {families.map((fam) => (
              <div key={fam.id} className="ac-qfam-row">
                <div className="ac-qfam-brand">
                  <PlatformLogo id={fam.logoId} size={24} plain title={fam.name} />
                  <span className="ac-qfam-name">{fam.name}</span>
                </div>
                <div className={`ac-qfam-bars${fam.windows.length === 1 ? ' is-single' : ''}`}>
                  {fam.windows.map((win, idx) => (
                    <div key={`${fam.id}-${idx}`} className="ac-qwin">
                      <div className="ac-qwin-hd">
                        <span className="ac-qwin-lbl">{win.label}</span>
                        <span className={`ac-qwin-pct is-${win.level}`}>
                          {win.pct === null ? '—' : `${win.pct}%`}
                        </span>
                      </div>
                      <div className="ac-qwin-track" aria-hidden="true">
                        <span
                          className={`ac-qwin-fill is-${win.level}`}
                          style={{ width: `${win.pct ?? 0}%` }}
                        />
                      </div>
                      <span className="ac-qwin-sub" title={win.subLabel}>
                        {win.subLabel}
                      </span>
                    </div>
                  ))}
                </div>
              </div>
            ))}
          </div>
        ) : q?.status === 'expired' ? (
          <div className="ac-ti-status-box">
            <span className="ac-warn-pill" title={q.error || '令牌已过期'}>
              令牌已过期
            </span>
            <button type="button" className="ac-ti-retry-link" onClick={onReauth}>
              重新登录授权
            </button>
          </div>
        ) : q?.status === 'rate_limited' || q?.status === 'error' ? (
          <div className="ac-ti-status-box">
            <span className="ac-warn-pill" title={q.error || ''}>
              同步受限
            </span>
            <span className="ac-ti-meta-line">{q.error || '稍后重试刷新'}</span>
          </div>
        ) : (
          <div className="ac-ti-status-box">
            <span className="ac-ti-meta-line">尚未拉取配额</span>
            <button type="button" className="ac-ti-retry-link" onClick={onRefresh}>
              立即同步
            </button>
          </div>
        )}

        {q?.extraText && <div className="ac-ti-credits-line">{q.extraText}</div>}
      </div>

      {/* Bottom Machined Groove: Concise Quota Telemetry + Hover Controls + Fixed CTA */}
      <div className="ac-ti-foot">
        <div className="ac-ti-spec" onClick={onRefresh} title="刷新实时配额">
          <span className="ac-ti-key-primary">
            {lowestPct !== null ? `最低窗口 ${lowestPct}%` : '官方订阅'}
          </span>
          {nearestReset && <span className="ac-ti-key-sub">重置 {nearestReset}</span>}
        </div>

        <div className="ac-ti-foot-right">
          <div className="ac-ti-tool-strip ac-ti-hover-fade">
            {active && onRelaunch && (
              <button
                type="button"
                className="ac-ti-ico-btn"
                disabled={relaunching}
                title="启动并刷新客户端窗口"
                aria-label="启动并刷新客户端窗口"
                onClick={onRelaunch}
              >
                {relaunching ? <Loader2 size={13.5} className="ac-spin" /> : <Play size={13.5} />}
              </button>
            )}
            <button
              type="button"
              className={`ac-ti-ico-btn${refreshing ? ' is-spin' : ''}`}
              disabled={refreshing}
              title="刷新实时额度"
              aria-label="刷新实时额度"
              onClick={onRefresh}
            >
              <RefreshCw size={13.5} />
            </button>
            <UiDropdownMenu
              label="账号更多操作"
              items={moreMenuItems}
              onSelect={handleMoreSelect}
              trigger={
                <button type="button" className="ac-ti-ico-btn" title="更多操作" aria-label="更多操作">
                  <MoreHorizontal size={14} />
                </button>
              }
            />
          </div>

          {active ? (
            <span className="ac-ti-active-pill">
              <Check size={12} strokeWidth={2.4} />
              <span>使用中</span>
            </span>
          ) : (
            <button
              type="button"
              className="ac-ti-switch-btn"
              disabled={switching}
              onClick={onSwitch}
            >
              {switching ? <Loader2 size={12} className="ac-spin" /> : null}
              <span>{switching ? '切换中…' : '切换'}</span>
            </button>
          )}
        </div>
      </div>
    </article>
  );
}

/* ============================================================================
 * OfficialNativeCard — Unified Brushed Titanium Native Official Account Card
 * Matches ProviderKeyCard & OfficialAccountCard seamlessly across Grid/Compact/List
 * ============================================================================ */

export interface OfficialNativeCardProps {
  platformId: string;
  platformName: string;
  active: boolean;
  layout?: AccountCardLayout;
  summary?: string;
  supportsMulti?: boolean;
  switching?: boolean;
  onActivate: () => void;
  onAddOfficial?: () => void;
}

export function OfficialNativeCard({
  platformId,
  platformName,
  active,
  layout = 'grid',
  summary = '',
  supportsMulti = false,
  switching = false,
  onActivate,
  onAddOfficial,
}: OfficialNativeCardProps) {
  const subtitle = summary
    ? `当前：${summary}`
    : `无损还原 ${platformName} 原生配置`;

  if (layout === 'list') {
    return (
      <article
        className={`ac-ti-row ac-ti-native-row${active ? ' is-active' : ''}`}
        data-row-kind="official"
        {...TITANIUM_SPOTLIGHT_PROPS}
      >
        {/* Col 1: Pinhole LED + Logo + Title + Subtitle */}
        <div className="ac-ti-row-id">
          <span className={`ac-ti-led${active ? ' is-active' : ''}`} aria-hidden="true" />
          <PlatformLogo id={platformId} size={18} title={platformName} />
          <div className="ac-ti-row-id-txt">
            <div className="ac-ti-row-title-line">
              <span className="ac-ti-row-title">官方原生账号</span>
            </div>
            <div className="ac-ti-row-sub">
              <span className="ac-ti-sub-mono" title={subtitle}>
                {subtitle}
              </span>
            </div>
          </div>
        </div>

        {/* Col 2: Etched Official Tag + Capability */}
        <div className="ac-ti-row-spec">
          <div className="ac-ti-row-spec-top">
            <span className="ac-ti-etched">官方通道</span>
          </div>
          <div className="ac-ti-row-spec-sub">
            {supportsMulti ? '支持多号与 5小时/周限追踪' : '保留本地 API Key'}
          </div>
        </div>

        {/* Col 3: Channel Label */}
        <div className="ac-ti-row-key">
          <span className="ac-ti-key-mono">原生直连</span>
        </div>

        {/* Col 4: Status Readout */}
        <div className="ac-ti-row-bal">
          <span className="ac-ti-row-native-tag">官方直连</span>
          <span className="ac-ti-row-bal-sub">{supportsMulti ? '支持多号' : '无损还原'}</span>
        </div>

        {/* Col 5: Controls + Fixed-Width 78px CTA */}
        <div className="ac-ti-row-acts">
          {supportsMulti && onAddOfficial && (
            <div className="ac-ti-tool-strip ac-ti-hover-fade">
              <button
                type="button"
                className="ac-ti-ico-btn"
                title="添加官方账号"
                aria-label="添加官方账号"
                onClick={onAddOfficial}
              >
                <Plus size={14} />
              </button>
            </div>
          )}
          {active ? (
            <span className="ac-ti-active-pill is-row">
              <Check size={12} strokeWidth={2.4} />
              <span>使用中</span>
            </span>
          ) : (
            <button
              type="button"
              className="ac-ti-switch-btn is-row"
              disabled={switching}
              onClick={onActivate}
            >
              {switching ? <Loader2 size={12} className="ac-spin" /> : null}
              <span>{switching ? '切换中…' : '切换'}</span>
            </button>
          )}
        </div>
      </article>
    );
  }

  return (
    <article
      className={`ac-ti-card ac-ti-native${layout === 'compact' ? ' is-compact' : ''}${active ? ' is-active' : ''}`}
      data-row-kind="official"
      {...TITANIUM_SPOTLIGHT_PROPS}
    >
      {/* Top Bar */}
      <div className="ac-ti-head">
        <div className="ac-ti-ident">
          <div className="ac-ti-name-row">
            <span className={`ac-ti-led${active ? ' is-active' : ''}`} aria-hidden="true" />
            <PlatformLogo id={platformId} size={18} title={platformName} />
            <span className="ac-ti-title">官方原生账号</span>
          </div>
          <div className="ac-ti-host-row">
            <span className="ac-ti-host" title={subtitle}>
              {subtitle}
            </span>
          </div>
        </div>

        <div className="ac-ti-head-right">
          <span className="ac-ti-etched">官方通道</span>
        </div>
      </div>

      {/* Center Display Block (Kicker-Bound Focal Rhythm) */}
      <div className="ac-ti-center">
        <div className="ac-ti-kicker-row">
          <span className="ac-ti-kicker">接入模式</span>
        </div>
        <div className="ac-ti-balance ac-ti-native-headline">
          <span className="ac-ti-whole ac-ti-native-word">官方直连</span>
        </div>
        <div className="ac-ti-kpi-row">
          <span className="ac-ti-kpi-pill">保留本地 Key</span>
          {supportsMulti && <span className="ac-ti-kpi-pill">支持多号切号</span>}
        </div>
      </div>

      {/* Bottom Machined Groove */}
      <div className="ac-ti-foot">
        <div
          className="ac-ti-spec"
          onClick={supportsMulti && onAddOfficial ? onAddOfficial : undefined}
          title={supportsMulti ? '入库官方账号查看多窗口额度' : undefined}
        >
          <span className="ac-ti-key-primary">原生配置</span>
          {supportsMulti && <span className="ac-ti-key-sub">支持 5小时 / 周限追踪</span>}
        </div>

        <div className="ac-ti-foot-right">
          {supportsMulti && onAddOfficial && (
            <div className="ac-ti-tool-strip ac-ti-hover-fade">
              <button
                type="button"
                className="ac-ti-ico-btn"
                title="添加官方账号"
                aria-label="添加官方账号"
                onClick={onAddOfficial}
              >
                <Plus size={14} />
              </button>
            </div>
          )}
          {active ? (
            <span className="ac-ti-active-pill">
              <Check size={12} strokeWidth={2.4} />
              <span>使用中</span>
            </span>
          ) : (
            <button
              type="button"
              className="ac-ti-switch-btn"
              disabled={switching}
              onClick={onActivate}
            >
              {switching ? <Loader2 size={12} className="ac-spin" /> : null}
              <span>{switching ? '切换中…' : '切换'}</span>
            </button>
          )}
        </div>
      </div>
    </article>
  );
}

export function resolveProtocolLabel(k: KeyEntry, fallbackGroup?: string): string {
  const p = String(k.protocol || '').trim().toLowerCase();
  if (p === 'responses' || p === 'openai-responses') return 'Responses 原生';
  if (p === 'chat' || p === 'chat_completions' || p === 'openai') return 'Chat Completions';
  if (p === 'anthropic' || p === 'claude') return 'Anthropic 原生';
  if (p === 'gemini' || p === 'google') return 'Gemini 原生';
  const g = String(k.groupPlatform || fallbackGroup || '').trim().toLowerCase();
  if (g === 'codex' || g === 'openai') return 'Responses 原生';
  if (g === 'claude' || g === 'anthropic') return 'Anthropic 协议';
  if (g === 'gemini') return 'Gemini 协议';
  return k.groupName || 'API Key';
}

export interface ProviderKeyCardProps {
  entry: KeyEntry;
  active: boolean;
  mismatch?: boolean;
  layout?: AccountCardLayout;
  showPlatformBadge?: boolean;
  fallbackEndpoint?: string;
  balance?: ProviderBalanceEntry;
  audit?: AuditReport;
  iqMonitor?: IQMonitorEntry;
  applying?: boolean;
  relaunching?: boolean;
  checkingBalance?: boolean;
  showActivate?: boolean;
  draggableHandle?: boolean;
  assignClients?: Array<{ id: string; name: string }>;
  onAssignToClient?: (clientId: string) => void;
  onActivate?: () => void;
  onRelaunch?: () => void;
  onLaunchPreview?: () => void;
  onCheckBalance: () => void;
  onOpenAudit?: () => void;
  onEdit: () => void;
  onDelete?: () => void;
  onCopyEndpoint?: (url: string) => void;
}

function formatSplitMoney(amount: number, sym: string): { whole: string; frac: string } {
  const fixed = Math.max(0, amount).toFixed(2);
  const [intRaw, decRaw] = fixed.split('.');
  const intFmt = Number(intRaw).toLocaleString('en-US');
  return { whole: `${sym}${intFmt}`, frac: `.${decRaw}` };
}

function compactProtocolTag(protoLabel: string): string {
  const s = protoLabel.trim();
  if (!s || s === 'API Key') return '';
  if (s.startsWith('Responses')) return 'RESPONSES';
  if (s.startsWith('Chat')) return 'CHAT';
  if (s.startsWith('Anthropic')) return 'ANTHROPIC';
  if (s.startsWith('Gemini')) return 'GEMINI';
  return s.toUpperCase();
}

export function ProviderKeyCard({
  entry,
  active,
  mismatch = false,
  layout = 'grid',
  showPlatformBadge = false,
  fallbackEndpoint,
  balance,
  audit,
  iqMonitor,
  applying = false,
  relaunching = false,
  checkingBalance = false,
  showActivate = true,
  draggableHandle = false,
  assignClients,
  onAssignToClient,
  onActivate,
  onRelaunch,
  onLaunchPreview,
  onCheckBalance,
  onOpenAudit,
  onEdit,
  onDelete,
  onCopyEndpoint,
}: ProviderKeyCardProps) {
  const urlDisplay = (entry.baseUrl || fallbackEndpoint || '').trim();
  const hostDisplay = cleanHost(urlDisplay);
  const rawLabel = (entry.label || '').trim();
  const isGenericLabel = !rawLabel || rawLabel === '未命名 API Key';
  const title = (!isGenericLabel ? rawLabel : '') || entry.groupName || hostDisplay || '未命名 API Key';
  const ownerPlatformId = (entry.ownerPlatform || entry.groupPlatform || '').trim().toLowerCase();
  const ownerPlatformName = ownerPlatformId ? formatPlatformName(ownerPlatformId) : '';
  const protoLabel = resolveProtocolLabel(entry);
  const protoTag = compactProtocolTag(protoLabel);
  const isHostSameAsTitle = Boolean(hostDisplay && hostDisplay.toLowerCase() === title.toLowerCase());
  const subHostText = isHostSameAsTitle
    ? protoLabel
    : hostDisplay || urlDisplay || '默认接口';
  const curSym = balance?.currency === 'CNY' ? '¥' : '$';
  const hasLimitBar =
    Boolean(balance?.ok) &&
    !balance?.unlimited &&
    typeof balance?.limitUsd === 'number' &&
    balance.limitUsd > 0 &&
    typeof balance?.remainingUsd === 'number';
  const balPct = hasLimitBar
    ? Math.max(0, Math.min(100, Math.round(((balance?.remainingUsd ?? 0) / (balance?.limitUsd ?? 1)) * 100)))
    : null;
  const balLevel: 'ok' | 'warn' | 'err' =
    balance?.needsTopup ? 'err' : balPct !== null ? pctLevel(balPct) : 'ok';
  const isBalLoading = Boolean(checkingBalance || balance?.loading);
  const billingCaption =
    balance?.planName ||
    (balance?.unlimited ? '无限配额' : balance?.mode === 'subscription' ? '套餐配额' : '可用余额');
  const syncTimeLabel = balance?.checkedAt ? formatSyncVerb(balance.checkedAt) : '';

  const hasNumericBal =
    Boolean(balance?.ok) &&
    !balance?.unlimited &&
    typeof balance?.remainingUsd === 'number' &&
    balance.remainingUsd >= 0;
  const splitBal = hasNumericBal ? formatSplitMoney(balance!.remainingUsd!, curSym) : null;

  const keyMoreItems: UiMenuItem[] = [
    ...(onLaunchPreview ? [{ id: 'launch-preview', label: '启动预览与高级配置' }] : []),
    { id: 'edit', label: '编辑供应商配置' },
    { id: 'check', label: '查询实时余额', disabled: checkingBalance },
    ...(onOpenAudit ? [{ id: 'audit', label: '实扣核验 / 智商巡检' }] : []),
    ...(urlDisplay && onCopyEndpoint ? [{ id: 'copy-url', label: '复制接口地址' }] : []),
    ...(onDelete
      ? [
          {
            id: 'delete',
            label: active ? '移出 API Key' : '删除 API Key',
            danger: true,
            separator: true,
          },
        ]
      : []),
  ];

  const handleKeyMoreSelect = (id: string) => {
    if (id === 'launch-preview' && onLaunchPreview) {
      onLaunchPreview();
    } else if (id === 'edit') {
      onEdit();
    } else if (id === 'check') {
      onCheckBalance();
    } else if (id === 'audit' && onOpenAudit) {
      onOpenAudit();
    } else if (id === 'copy-url' && urlDisplay && onCopyEndpoint) {
      void navigator.clipboard?.writeText(urlDisplay).catch(() => {});
      onCopyEndpoint(urlDisplay);
    } else if (id === 'delete' && onDelete) {
      onDelete();
    }
  };

  const renderTitaniumCta = (fixedList = false) => {
    const cls = fixedList ? ' is-fixed' : '';
    if (showActivate) {
      if (active) {
        return (
          <div className="ac-ti-cta-group">
            <span className={`ac-ti-active-pill${cls}`}>
              <Check size={12} strokeWidth={2.4} />
              <span>使用中</span>
            </span>
            {!fixedList && onRelaunch && (
              <button
                type="button"
                className="ac-ti-btn-ghost"
                disabled={relaunching}
                title="重启并打开对应客户端应用"
                onClick={onRelaunch}
              >
                {relaunching ? <Loader2 size={12} className="ac-spin" /> : <Play size={11.5} />}
                <span>{relaunching ? '启动中' : '启动'}</span>
              </button>
            )}
          </div>
        );
      }
      return (
        <button
          type="button"
          className={`ac-ti-switch-btn${cls}`}
          disabled={applying}
          onClick={onActivate}
        >
          {applying ? <Loader2 size={12} className="ac-spin" /> : null}
          <span>{applying ? '切换中…' : '切换'}</span>
        </button>
      );
    }
    if (assignClients && assignClients.length > 0 && onAssignToClient) {
      return (
        <UiDropdownMenu
          label="将此 API Key 应用到客户端"
          items={assignClients.map((c): UiMenuItem => ({ id: c.id, label: `应用到 ${c.name}` }))}
          onSelect={(clientId) => onAssignToClient(clientId)}
          trigger={
            <button type="button" className={`ac-ti-switch-btn${cls}`} disabled={applying}>
              <Send size={11.5} />
              <span>{applying ? '应用中' : '应用到'}</span>
              <ChevronDown size={11} />
            </button>
          }
        />
      );
    }
    return (
      <button
        type="button"
        className={`ac-ti-switch-btn${cls}`}
        disabled={checkingBalance}
        onClick={onCheckBalance}
      >
        <span>{checkingBalance ? '查询中' : '查余额'}</span>
      </button>
    );
  };

  // L2 Independent Secondary KPIs (Zero Middot Soup)
  const kpiBadges: Array<{ key: string; label: string; value?: string; tone?: 'ok' | 'warn' | 'err' | 'neutral' }> = [];
  if (balance?.ok) {
    if (hasLimitBar && balPct !== null) {
      kpiBadges.push({
        key: 'limit',
        label: '总额度',
        value: `${curSym}${Math.round(balance.limitUsd!).toLocaleString('en-US')} (${balPct}%)`,
        tone: balLevel,
      });
    }
    if (balance.hasCacheStat && typeof balance.cacheHitRate === 'number') {
      const rate = Math.round(balance.cacheHitRate);
      kpiBadges.push({
        key: 'cache',
        label: '缓存命中',
        value: `${rate}%`,
        tone: rate >= 65 ? 'ok' : 'neutral',
      });
    }
    if (typeof balance.todayCost === 'number' && balance.todayCost > 0) {
      kpiBadges.push({
        key: 'today',
        label: '今日',
        value: `${curSym}${balance.todayCost.toFixed(2)}`,
        tone: 'neutral',
      });
    }
  }
  if (audit?.realMultiplier != null) {
    kpiBadges.push({
      key: 'audit',
      label: '实扣',
      value: `${audit.realMultiplier.toFixed(2)}×`,
      tone: audit.realMultiplier > 1.15 ? 'warn' : 'ok',
    });
  } else if (audit?.cacheTested && !balance?.hasCacheStat) {
    const rate = Math.round(audit.cacheHitRatePct);
    kpiBadges.push({
      key: 'audit-cache',
      label: '缓存命中',
      value: `${rate}%`,
      tone: rate >= 65 ? 'ok' : 'neutral',
    });
  }
  if (balance?.needsTopup) {
    kpiBadges.push({ key: 'topup', label: '余额不足', tone: 'err' });
  }
  if (iqMonitor?.enabled) {
    kpiBadges.push({
      key: 'iq',
      label: iqMonitor.lastPassed === false ? '智商预警' : `${iqMonitor.intervalMinutes}m 巡检`,
      tone: iqMonitor.lastPassed === false ? 'err' : 'neutral',
    });
  }

  // Filter out generic migration provenance strings from user note display
  const rawNote = (entry.note || '').trim();
  const cleanUserNote =
    rawNote && !/^(?:Cockpit Tools|CC-Switch|Antigravity Tools)\s*导入$/i.test(rawNote)
      ? rawNote
      : '';

  // Pixel-Locked 5-Column Horizontal Titanium List Row (Zero Empty Desert & Zero Column Drift)
  if (layout === 'list') {
    const listSubLine =
      balance?.needsTopup
        ? '余额不足'
        : balance?.hasCacheStat && typeof balance.cacheHitRate === 'number'
          ? `缓存命中 ${Math.round(balance.cacheHitRate)}%`
          : hasLimitBar && balPct !== null
            ? `剩余 ${balPct}%`
            : balance?.ok
              ? billingCaption
              : syncTimeLabel || '待同步';

    return (
      <article
        className={`ac-ti-row${active ? ' is-active' : ''}`}
        data-key-id={entry.id}
        {...TITANIUM_SPOTLIGHT_PROPS}
      >
        {/* Col 1 (fluid): Status Pinhole + Optional Owner Logo + Name + Non-Echo Endpoint */}
        <div className="ac-ti-row-id">
          {draggableHandle && (
            <span className="ac-drag-grip" title="按住拖拽调整顺序" aria-hidden="true">
              <GripVertical size={13} />
            </span>
          )}
          <span
            className={`ac-ti-led${active ? ' is-active' : balance?.needsTopup ? ' is-err' : mismatch ? ' is-warn' : ''}`}
            aria-hidden="true"
          />
          {showPlatformBadge && ownerPlatformId && (
            <PlatformLogo id={ownerPlatformId} size={17} plain title={ownerPlatformName} />
          )}
          <div className="ac-ti-row-titles">
            <div className="ac-ti-row-name-line">
              <span className="ac-ti-title" title={title}>
                {title}
              </span>
              {mismatch && <span className="ac-ti-flag-warn">跨组</span>}
            </div>
            <div className="ac-ti-row-sub">
              <span className="ac-ti-sub-mono" title={urlDisplay || subHostText}>
                {subHostText}
              </span>
              {urlDisplay && onCopyEndpoint && (
                <GhostCopyIcon text={urlDisplay} title="复制接口地址" onCopied={onCopyEndpoint} />
              )}
            </div>
          </div>
        </div>

        {/* Col 2 (middle telemetry): Owner/Protocol + Independent Sync/Audit Readout */}
        <div className="ac-ti-row-spec">
          <div className="ac-ti-row-spec-top">
            {showPlatformBadge && ownerPlatformName ? (
              <span className="ac-ti-owner-chip">
                <span>{ownerPlatformName}</span>
              </span>
            ) : (
              <span className="ac-ti-etched">{protoTag || 'API'}</span>
            )}
            {typeof balance?.todayCost === 'number' && balance.todayCost > 0 && (
              <span className="ac-ti-row-badge">今日 {curSym}{balance.todayCost.toFixed(2)}</span>
            )}
            {iqMonitor?.enabled && (
              <span className={`ac-ti-row-badge${iqMonitor.lastPassed === false ? ' is-err' : ''}`}>
                {iqMonitor.lastPassed === false ? '智商预警' : `${iqMonitor.intervalMinutes}m 巡检`}
              </span>
            )}
          </div>
          <div className="ac-ti-row-spec-sub">
            {syncTimeLabel || cleanUserNote || (balance?.ok ? billingCaption : '待同步余额')}
          </div>
        </div>

        {/* Col 3 (fixed 148px): Masked Key */}
        <div className="ac-ti-row-key" title={entry.mask || '未配置'}>
          <span className="ac-ti-key-mono">{entry.mask || '未配置 Key'}</span>
        </div>

        {/* Col 4 (fixed 136px, right-aligned tabular): Balance + Cache/Status */}
        <div className="ac-ti-row-bal">
          {isBalLoading && !balance?.ok ? (
            <span className="ac-ti-row-muted">读取中…</span>
          ) : splitBal ? (
            <div className={`ac-ti-row-amt${balLevel === 'err' ? ' is-err' : ''}`}>
              <span className="ac-ti-row-whole">{splitBal.whole}</span>
              <span className="ac-ti-row-frac">{splitBal.frac}</span>
            </div>
          ) : balance?.ok ? (
            <div className="ac-ti-row-amt">
              <span className="ac-ti-row-whole">{balance.unlimited ? '无限额度' : balance.primary || balance.text}</span>
            </div>
          ) : balance ? (
            <button type="button" className="ac-ti-retry-link" onClick={onCheckBalance} title={balance.text}>
              重试查询
            </button>
          ) : (
            <span className="ac-ti-row-muted">—</span>
          )}
          <span className={`ac-ti-row-cap${balance?.needsTopup ? ' is-err' : ''}`}>{listSubLine}</span>
        </div>

        {/* Col 5 (fixed 186px): Pixel-Locked Tools + Fixed-Width 78px Primary CTA */}
        <div className="ac-ti-row-acts">
          <div className="ac-ti-tool-strip">
            <button
              type="button"
              className={`ac-ti-ico-btn${checkingBalance ? ' is-spin' : ''}`}
              disabled={checkingBalance}
              title="查询实时余额"
              aria-label="查询实时余额"
              onClick={onCheckBalance}
            >
              <RefreshCw size={13.5} />
            </button>
            {onLaunchPreview && (
              <button
                type="button"
                className="ac-ti-ico-btn"
                title="启动预览与高级配置"
                aria-label="启动预览与高级配置"
                onClick={onLaunchPreview}
              >
                <SlidersHorizontal size={13.5} />
              </button>
            )}
            {onOpenAudit ? (
              <button
                type="button"
                className="ac-ti-ico-btn"
                title="实扣核验 / 智商巡检"
                aria-label="实扣核验与智商巡检"
                onClick={onOpenAudit}
              >
                <Activity size={13.5} />
              </button>
            ) : (
              <span className="ac-ti-ico-spacer" aria-hidden="true" />
            )}
            <UiDropdownMenu
              label="API Key 更多操作"
              items={keyMoreItems}
              onSelect={handleKeyMoreSelect}
              trigger={
                <button type="button" className="ac-ti-ico-btn" title="更多操作" aria-label="更多操作">
                  <MoreHorizontal size={14} />
                </button>
              }
            />
          </div>
          {renderTitaniumCta(true)}
        </div>
      </article>
    );
  }

  // Apple Space Black Brushed Titanium (Active) + Natural Brushed Silver Titanium (Standby) Grid & Compact Card
  return (
    <article
      className={`ac-ti-card${layout === 'compact' ? ' is-compact' : ''}${active ? ' is-active' : ''}`}
      data-key-id={entry.id}
      {...TITANIUM_SPOTLIGHT_PROPS}
    >
      {/* Top Row: Unified Pinhole LED + Identity + Single Classification Stamp (Zero CN/EN Echo) */}
      <div className="ac-ti-head">
        <div className="ac-ti-head-left">
          {draggableHandle && (
            <span className="ac-drag-grip" title="按住拖拽调整卡片顺序" aria-hidden="true">
              <GripVertical size={13} />
            </span>
          )}
          <div className="ac-ti-ident">
            <div className="ac-ti-name-row">
              <span
                className={`ac-ti-led${active ? ' is-active' : balance?.needsTopup ? ' is-err' : mismatch ? ' is-warn' : ''}`}
                aria-hidden="true"
              />
              <span className="ac-ti-title" title={title}>
                {title}
              </span>
              {mismatch && <span className="ac-ti-flag-warn">跨组</span>}
            </div>
            <div className="ac-ti-host-row">
              <span className="ac-ti-host" title={urlDisplay || subHostText}>
                {subHostText}
              </span>
              {urlDisplay && onCopyEndpoint && (
                <GhostCopyIcon text={urlDisplay} title="复制接口地址" onCopied={onCopyEndpoint} />
              )}
            </div>
          </div>
        </div>

        <div className="ac-ti-head-right">
          {showPlatformBadge && ownerPlatformId ? (
            <span className="ac-ti-owner-chip" title={`归属客户端：${ownerPlatformName}`}>
              <PlatformLogo id={ownerPlatformId} size={13} plain />
              <span>{ownerPlatformName}</span>
            </span>
          ) : protoTag ? (
            <span className="ac-ti-etched">{protoTag}</span>
          ) : null}
        </div>
      </div>

      {/* Center Stage: L1 Kicker-Bound Hero Figure + L4 Verb-Anchored Sync Time + L2 Independent KPI Pills */}
      <div className="ac-ti-center">
        <div className="ac-ti-kicker-row">
          <span className="ac-ti-kicker">
            {isBalLoading && !balance?.ok ? '余额同步中' : balance && !balance.ok ? '余额状态' : billingCaption}
          </span>
          {syncTimeLabel && (
            <span className="ac-ti-sync-time" title={`最近同步：${balance?.checkedAt}`}>
              {syncTimeLabel}
            </span>
          )}
        </div>

        {isBalLoading && !balance?.ok ? (
          <div className="ac-ti-loading">
            <span className="ac-shimmer-bar" aria-hidden="true" />
            <span>正在读取…</span>
          </div>
        ) : splitBal ? (
          <div className={`ac-ti-balance${balLevel === 'err' ? ' is-err' : ''}`}>
            <span className="ac-ti-whole">{splitBal.whole}</span>
            <span className="ac-ti-frac">{splitBal.frac}</span>
          </div>
        ) : balance?.ok ? (
          <div className="ac-ti-balance">
            <span className="ac-ti-whole is-text">
              {balance.unlimited ? '无限额度' : balance.primary || balance.text}
            </span>
          </div>
        ) : balance ? (
          <div className="ac-ti-err-block">
            <span className="ac-ti-err-text" title={balance.text}>
              {balance.text}
            </span>
            <button type="button" className="ac-ti-retry-link" onClick={onCheckBalance}>
              重试
            </button>
          </div>
        ) : (
          <div className="ac-ti-balance">
            <span className="ac-ti-whole is-muted">待读取</span>
          </div>
        )}

        {hasLimitBar && balPct !== null && (
          <div className="ac-ti-meter" aria-hidden="true">
            <span className={`ac-ti-meter-fill is-${balLevel}`} style={{ width: `${balPct}%` }} />
          </div>
        )}

        {kpiBadges.length > 0 && (
          <div className="ac-ti-kpi-row">
            {kpiBadges.map((b) => (
              <span key={b.key} className={`ac-ti-kpi-pill${b.tone && b.tone !== 'neutral' ? ` is-${b.tone}` : ''}`}>
                <span className="ac-ti-kpi-lbl">{b.label}</span>
                {b.value && <strong className="ac-ti-kpi-val">{b.value}</strong>}
              </span>
            ))}
          </div>
        )}
      </div>

      {/* Bottom Machined Groove: Clean Entity Mask + Optional User Note (Zero Filler Copy) + Controls */}
      <div className="ac-ti-foot">
        <div className="ac-ti-spec" onClick={onEdit} role="button" tabIndex={0} onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            onEdit();
          }
        }} title="编辑供应商凭据与配置">
          <span className="ac-ti-key-primary">{entry.mask || '未配置 API Key'}</span>
          {cleanUserNote && <span className="ac-ti-key-sub">{cleanUserNote}</span>}
        </div>

        <div className="ac-ti-foot-right">
          <div className="ac-ti-tool-strip ac-ti-hover-fade">
            <button
              type="button"
              className={`ac-ti-ico-btn${checkingBalance ? ' is-spin' : ''}`}
              disabled={checkingBalance}
              title="查询实时余额"
              aria-label="查询实时余额"
              onClick={onCheckBalance}
            >
              <RefreshCw size={13.5} />
            </button>
            {onLaunchPreview && (
              <button
                type="button"
                className="ac-ti-ico-btn"
                title="启动预览与高级配置"
                aria-label="启动预览与高级配置"
                onClick={onLaunchPreview}
              >
                <SlidersHorizontal size={13.5} />
              </button>
            )}
            {onOpenAudit && (
              <button
                type="button"
                className="ac-ti-ico-btn"
                title="实扣核验 / 智商巡检"
                aria-label="实扣核验与智商巡检"
                onClick={onOpenAudit}
              >
                <Activity size={13.5} />
              </button>
            )}
            <UiDropdownMenu
              label="API Key 更多操作"
              items={keyMoreItems}
              onSelect={handleKeyMoreSelect}
              trigger={
                <button
                  type="button"
                  className="ac-ti-ico-btn"
                  title="更多操作"
                  aria-label="更多操作"
                >
                  <MoreHorizontal size={14} />
                </button>
              }
            />
          </div>
          {renderTitaniumCta(false)}
        </div>
      </div>
    </article>
  );
}
