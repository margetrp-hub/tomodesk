import React, { useState } from 'react';
import {
  Activity,
  Check,
  ChevronDown,
  Clock,
  Copy,
  GripVertical,
  KeyRound,
  Pencil,
  Play,
  RefreshCw,
  Send,
  Tag,
  Trash2,
  X,
} from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { UiDropdownMenu, UiSelect, type UiMenuItem, type UiOption } from '@ai-design-system/react/primitives';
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

const GENERIC_PROVIDER_PLANS = new Set(['google', 'chatgpt', 'openai', 'claude', 'anthropic', 'gemini', 'antigravity']);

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

interface QuotaWindowCell {
  label: string;
  pct: number | null;
  subLabel: string;
  level: 'ok' | 'warn' | 'err' | 'muted';
}

interface QuotaFamilyRow {
  id: string;
  logoId: string;
  name: string;
  windows: QuotaWindowCell[];
}

const PLATFORM_NAMES: Record<string, string> = {
  antigravity: 'Antigravity',
  codex: 'Codex',
  claude: 'Claude Code',
  gemini: 'Gemini CLI',
};

export function formatPlatformName(id: string): string {
  return PLATFORM_NAMES[id] ?? id;
}

function formatDateSlash(unixSec?: number): string {
  const ts = Number(unixSec ?? 0);
  if (!ts || !Number.isFinite(ts)) return '';
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return '';
  const yyyy = d.getFullYear();
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  return `${yyyy}/${mm}/${dd}`;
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

function groupBucketsIntoFamilies(platform: string, buckets: OfficialQuotaBucket[]): QuotaFamilyRow[] {
  if (!buckets.length) return [];
  const byKey = new Map<string, OfficialQuotaBucket>();
  for (const b of buckets) {
    byKey.set((b.key || '').toLowerCase(), b);
  }

  // Antigravity canonical 4-bucket layout (Gemini 5h/Weekly + Claude 5h/Weekly)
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
        windows: [
          makeWindowCell('5h', g5, gWeeklyZero),
          makeWindowCell('Weekly', gw, false),
        ],
      });
    }
    if (c5 || cw) {
      const cWeeklyZero = Boolean(cw && Math.round(cw.remainingPct) === 0);
      rows.push({
        id: 'claude',
        logoId: 'claude',
        name: 'Claude',
        windows: [
          makeWindowCell('5h', c5, cWeeklyZero),
          makeWindowCell('Weekly', cw, false),
        ],
      });
    }
    if (rows.length > 0) return rows;

    // Fallback when fetchAvailableModels returns gemini_pro / gemini_flash / claude_3p
    const gp = byKey.get('gemini_pro');
    const gf = byKey.get('gemini_flash');
    const c3 = byKey.get('claude_3p');
    if (gp || gf) {
      rows.push({
        id: 'gemini-fb',
        logoId: 'gemini',
        name: 'Gemini',
        windows: [
          makeWindowCell('Pro', gp, false),
          makeWindowCell('Flash', gf, false),
        ],
      });
    }
    if (c3) {
      rows.push({
        id: 'claude-fb',
        logoId: 'claude',
        name: 'Claude',
        windows: [makeWindowCell('配额', c3, false)],
      });
    }
    if (rows.length > 0) return rows;
  }

  // Codex / Claude Code / Gemini CLI canonical 2-column windows
  if (platform === 'codex') {
    const p = byKey.get('primary') ?? buckets[0];
    const s = byKey.get('secondary') ?? buckets[1];
    const sZero = Boolean(s && Math.round(s.remainingPct) === 0);
    return [
      {
        id: 'codex',
        logoId: 'codex',
        name: 'Codex',
        windows: [
          makeWindowCell(p?.label?.includes('5h') ? '5h' : p?.label || '5h', p, sZero),
          ...(s ? [makeWindowCell(s.label?.includes('7d') ? 'Weekly' : s.label || 'Weekly', s, false)] : []),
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
        windows: [
          makeWindowCell('5h', fh, sdZero),
          ...(sd ? [makeWindowCell('Weekly', sd, false)] : []),
        ],
      },
    ];
    if (son || opu) {
      rows.push({
        id: 'claude-models',
        logoId: 'claude',
        name: 'Models',
        windows: [
          ...(son ? [makeWindowCell('Sonnet 7d', son, false)] : []),
          ...(opu ? [makeWindowCell('Opus 7d', opu, false)] : []),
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
        windows: [
          makeWindowCell(gp?.label || 'Pro', gp, false),
          ...(gf ? [makeWindowCell(gf.label || 'Flash', gf, false)] : []),
        ],
      },
    ];
  }

  // Generic pairing (2 per row)
  const genericRows: QuotaFamilyRow[] = [];
  for (let i = 0; i < buckets.length; i += 2) {
    const pair = buckets.slice(i, i + 2);
    genericRows.push({
      id: `gen-${i}`,
      logoId: platform,
      name: formatPlatformName(platform),
      windows: pair.map((b) => makeWindowCell(b.label || b.key, b, false)),
    });
  }
  return genericRows;
}

export interface OfficialAccountCardProps {
  account: OfficialAccount;
  active: boolean;
  recommended?: boolean;
  layout?: 'grid' | 'list';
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
  const { tier: tierTxt, tone: tierTone, provider: providerTxt } = resolveOfficialTierInfo(account);
  const tierPresets = PLATFORM_TIER_PRESETS[account.platform] ?? ['Free', 'Plus', 'Pro', 'Ultra', 'Team'];
  const decorateTierLabel = (rawLabel: string) => {
    const compact = formatCompactTierLabel(rawLabel);
    const low = rawLabel.toLowerCase();
    if (low.includes('ultra') || low.includes('20x')) return `✦ ${compact}`;
    return compact;
  };
  const tierOptions: UiOption[] = [
    { value: '', label: '待识别套餐' },
    ...(!tierPresets.includes(tierTxt) && tierTxt
      ? [{ value: tierTxt, label: decorateTierLabel(tierTxt) }]
      : []),
    ...tierPresets.map((p) => ({ value: p, label: decorateTierLabel(p) })),
  ];
  const q = account.quota;
  const families = q?.status === 'ok' && q.buckets?.length ? groupBucketsIntoFamilies(account.platform, q.buckets) : [];
  const timeStamp = formatDateSlash(account.lastUsedAt || q?.fetchedAt || account.capturedAt);

  return (
    <article
      className={`ac-card${layout === 'list' ? ' is-list' : ''}${active ? ` is-active is-tier-${tierTone}` : ''}${recommended ? ' is-recommended' : ''}`}
      data-official-card={account.id}
    >
      {/* Header Row: Email + Subscription Tier + Provider */}
      <div className="ac-card-head">
        <div className="ac-card-id">
          <PlatformLogo id={account.platform} size={20} title={formatPlatformName(account.platform)} />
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
              <button type="button" className="ac-ico-btn sm" aria-label="保存备注" onClick={onSaveEdit}>
                <Check size={12} />
              </button>
              <button type="button" className="ac-ico-btn sm" aria-label="取消" onClick={onCancelEdit}>
                <X size={12} />
              </button>
            </div>
          ) : (
            <span className="ac-card-title" title={title}>
              {title}
            </span>
          )}
        </div>

        <div className="ac-head-badges">
          {active && <span className="ac-badge-cur">当前</span>}
          {!active && recommended && (
            <span className="ac-badge-rec" title="当前同端账号余量偏低，此备用号额度最充裕">
              ✦ 推荐接力
            </span>
          )}
          {onUpdatePlan ? (
            <div
              className="ac-tier-select-wrap"
              title={
                tierTxt
                  ? `订阅类型：${tierTxt}（刷新额度自动识别，也可手动标注）`
                  : '订阅类型（刷新额度自动识别，也可手动标注）'
              }
            >
              <UiSelect
                label="订阅套餐类型"
                hideLabel
                portal
                align="end"
                className={`ac-tier-select is-${tierTone}`}
                value={tierTxt}
                options={tierOptions}
                onValueChange={(v) => onUpdatePlan(v)}
              />
            </div>
          ) : tierTxt ? (
            <span className={`ac-badge-tier is-${tierTone}`} title={tierTxt}>
              {formatCompactTierLabel(tierTxt)}
            </span>
          ) : (
            <span className="ac-badge-tier is-unknown">待识别</span>
          )}
          <span className="ac-badge-provider">{providerTxt}</span>
        </div>
      </div>

      {/* Meta Row: Switch/Sync Time + Add Note + Platform Chip */}
      <div className="ac-meta-row">
        <span className="ac-meta-item">
          <Clock size={12} />
          <span>{timeStamp ? `同步: ${timeStamp}` : '尚未同步'}</span>
        </span>
        <button type="button" className="ac-meta-pill" onClick={onStartEdit} title="设置或修改备注">
          <Tag size={11} />
          <span>{noteLabel || '加备注'}</span>
        </button>
        {showPlatformBadge && (
          <span className="ac-meta-pill muted">{formatPlatformName(account.platform)}</span>
        )}
      </div>

      {/* Structured 2-Column Family Quota Matrix */}
      <div className="ac-quota-body">
        {families.length > 0 ? (
          <div className="ac-quota-matrix">
            {families.map((fam) => (
              <div key={fam.id} className="ac-qfam-row">
                <div className="ac-qfam-brand">
                  <PlatformLogo id={fam.logoId} size={20} title={fam.name} />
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
          <div className="ac-status-box">
            <span className="ac-warn-pill" title={q.error || '令牌已过期'}>
              令牌已过期
            </span>
            <UiButton variant="outline" size="sm" onClick={onReauth}>
              重新授权
            </UiButton>
          </div>
        ) : q?.status === 'rate_limited' || q?.status === 'error' ? (
          <div className="ac-status-box">
            <span className="ac-warn-pill" title={q.error || ''}>
              同步受限
            </span>
            <span className="ac-status-hint">{q.error || '请稍后点右下角刷新'}</span>
          </div>
        ) : (
          <div className="ac-status-box">
            <span className="ac-status-hint">点击右下角刷新按钮同步 5h 与周限配额</span>
          </div>
        )}

        {q?.extraText && <div className="ac-credits-line">{q.extraText}</div>}
      </div>

      {/* Footer Action Bar */}
      <div className="ac-card-foot">
        <div className="ac-foot-primary">
          {active ? (
            <>
              <span className="ac-active-btn">
                <Check size={13} />
                <span>使用中</span>
              </span>
              {onRelaunch && (
                <button
                  type="button"
                  className={`ac-relaunch-btn${relaunching ? ' is-spin' : ''}`}
                  disabled={relaunching}
                  title="重启并重新打开客户端应用以立即生效"
                  onClick={onRelaunch}
                >
                  <Play size={12} />
                  <span>{relaunching ? '启动中…' : '启动'}</span>
                </button>
              )}
            </>
          ) : (
            <button
              type="button"
              className="ac-switch-btn"
              disabled={switching}
              onClick={onSwitch}
            >
              <Play size={12} />
              <span>{switching ? '切换中…' : '切换'}</span>
            </button>
          )}
        </div>

        <div className="ac-foot-icons">
          <button
            type="button"
            className={`ac-ico-btn${refreshing ? ' is-spin' : ''}`}
            disabled={refreshing}
            title="刷新实时额度"
            aria-label="刷新实时额度"
            onClick={onRefresh}
          >
            <RefreshCw size={13} />
          </button>
          <button
            type="button"
            className="ac-ico-btn danger"
            title="移出账号"
            aria-label="移出账号"
            onClick={onDelete}
          >
            <Trash2 size={13} />
          </button>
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
  layout?: 'grid' | 'list';
  fallbackEndpoint?: string;
  defaultModel?: string;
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
  onCheckBalance: () => void;
  onOpenAudit?: () => void;
  onEdit: () => void;
  onDelete?: () => void;
  onCopyEndpoint?: (url: string) => void;
}

export function ProviderKeyCard({
  entry,
  active,
  mismatch = false,
  layout = 'grid',
  fallbackEndpoint,
  defaultModel,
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
  onCheckBalance,
  onOpenAudit,
  onEdit,
  onDelete,
  onCopyEndpoint,
}: ProviderKeyCardProps) {
  const [copiedUrl, setCopiedUrl] = useState(false);
  const title = entry.label || entry.groupName || cleanHost(entry.baseUrl) || '未命名 API Key';
  const urlDisplay = (entry.baseUrl || fallbackEndpoint || '').trim();
  const protoLabel = resolveProtocolLabel(entry);
  const modelTxt = entry.model || defaultModel || '';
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
    balance?.needsTopup ? 'err' : balPct !== null ? (balPct >= 40 ? 'ok' : balPct >= 15 ? 'warn' : 'err') : 'ok';
  const isBalLoading = Boolean(checkingBalance || balance?.loading);

  return (
    <article
      className={`ac-card ac-provider-card${layout === 'list' ? ' is-list' : ''}${active ? ' is-active' : ''}`}
      data-key-id={entry.id}
    >
      {/* Header Row: Provider Name + Billing/Plan Type + Protocol Pill */}
      <div className="ac-card-head">
        <div className="ac-card-id">
          {draggableHandle && (
            <span className="ac-drag-grip" title="按住拖拽调整卡片顺序" aria-hidden="true">
              <GripVertical size={13} />
            </span>
          )}
          <span className={`ohlao-dot${active ? ' ok' : mismatch ? ' warn' : ''}`} />
          <span className="ac-card-title" title={title}>
            {title}
          </span>
        </div>
        <div className="ac-head-badges">
          {balance?.ok && balance.planName && (
            <span
              className={`ac-badge-tier ${
                balance.unlimited
                  ? 'is-ultra'
                  : balance.mode === 'subscription'
                    ? 'is-max'
                    : 'is-team'
              }`}
              title="计费 / 套餐类型"
            >
              {balance.unlimited ? `✦ ${balance.planName}` : balance.planName}
            </span>
          )}
          <span className="ac-proto-pill">{protoLabel}</span>
        </div>
      </div>

      {/* Endpoint URL */}
      <div className="ac-url-row">
        <span className="ac-url-text" title={urlDisplay || '跟随站点默认接口'}>
          {urlDisplay || '跟随站点默认接口'}
        </span>
      </div>

      {/* Key Mask & Model Specs */}
      <div className="ac-kv-list">
        <div className="ac-kv-row">
          <div className="ac-kv-left">
            <KeyRound size={12} className="ac-kv-ico" />
            <span className="ac-kv-lbl">API Key:</span>
            <span className="ac-mono">{entry.mask || '未配置'}</span>
            {urlDisplay && onCopyEndpoint && (
              <button
                type="button"
                className={`ac-copy-mini${copiedUrl ? ' is-copied' : ''}`}
                title={copiedUrl ? '已复制接口地址' : '复制接口地址'}
                aria-label="复制接口地址"
                onClick={() => {
                  onCopyEndpoint(urlDisplay);
                  setCopiedUrl(true);
                  window.setTimeout(() => setCopiedUrl(false), 1500);
                }}
              >
                {copiedUrl ? <Check size={11} /> : <Copy size={11} />}
              </button>
            )}
          </div>
          {mismatch && <span className="ac-warn-pill sm">跨组</span>}
        </div>

        <div className="ac-kv-row">
          <div className="ac-kv-left">
            <span className={modelTxt ? 'ac-mono ac-model-name' : 'ac-kv-muted'} title={modelTxt}>
              {modelTxt || '未配置默认模型'}
            </span>
          </div>
          <button type="button" className="ac-text-link" onClick={onEdit}>
            详情
          </button>
        </div>

        {(audit?.realMultiplier != null ||
          audit?.cacheTested ||
          audit?.stream?.fakeFirstTokenDetected ||
          iqMonitor?.enabled) && (
          <div className="ac-audit-pills">
            {audit?.realMultiplier != null && (
              <span
                className={`ac-mini-tag ${audit.healthStatus === 'healthy' ? 'cache-hot' : 'warn'}`}
                title={audit.verdictTitle}
              >
                {audit.healthStatus === 'healthy' && audit.realMultiplier <= 1.15
                  ? `✓ 实扣 ${audit.realMultiplier.toFixed(2)}x`
                  : `实扣 ${audit.realMultiplier.toFixed(2)}x`}
              </span>
            )}
            {audit?.cacheTested && (
              <span
                className={`ac-mini-tag ${audit.cacheStatus === 'discounted' ? 'ok' : 'warn'}`}
                title={audit.cacheSummary}
              >
                缓存 {audit.cacheHitRatePct.toFixed(0)}%
              </span>
            )}
            {audit?.stream?.fakeFirstTokenDetected && (
              <span className="ac-mini-tag warn" title={audit.stream.diagnosis}>
                疑假首字
              </span>
            )}
            {iqMonitor?.enabled && (
              <span
                className={`ac-mini-tag ${iqMonitor.lastPassed === false ? 'warn' : 'ok'}`}
                title={iqMonitor.lastResult?.summary || `每 ${iqMonitor.intervalMinutes} 分钟巡检`}
              >
                {iqMonitor.lastPassed === false ? '智商预警' : `${iqMonitor.intervalMinutes}m 巡检`}
              </span>
            )}
          </div>
        )}
      </div>

      {/* Usage & Balance Section */}
      <div className="ac-usage-box">
        <div className="ac-usage-hd">
          <span className="ac-usage-title">余额与用量</span>
          <span className="ac-usage-time">
            {isBalLoading ? '读取中…' : balance?.checkedAt || (entry.note ? entry.note : '待读取')}
          </span>
        </div>

        {isBalLoading && !balance?.ok ? (
          <div className="ac-usage-loading">
            <span className="ac-shimmer-bar" aria-hidden="true" />
            <span>正在读取余额…</span>
          </div>
        ) : balance?.ok ? (
          <div className="ac-bal-block">
            <div className="ac-bal-main-row">
              <span className={`ac-usage-val ${balLevel === 'err' ? 'err' : balLevel === 'warn' ? 'warn' : 'ok'}`}>
                {balance.unlimited
                  ? '无限额度'
                  : typeof balance.remainingUsd === 'number' && balance.remainingUsd >= 0
                    ? `${curSym}${balance.remainingUsd.toFixed(2)}`
                    : balance.primary || balance.text}
              </span>
              {hasLimitBar ? (
                <span className="ac-bal-cap">
                  / {curSym}
                  {balance.limitUsd!.toFixed(2)} ({balPct}%)
                </span>
              ) : balance.detail ? (
                <span className="ac-bal-cap" title={balance.detail}>
                  {balance.detail}
                </span>
              ) : null}
            </div>

            {hasLimitBar && balPct !== null && (
              <div className="ac-qwin-track" aria-hidden="true">
                <span className={`ac-qwin-fill is-${balLevel}`} style={{ width: `${balPct}%` }} />
              </div>
            )}

            {(Boolean(balance.todayCost && balance.todayCost > 0) ||
              Boolean(balance.hasCacheStat) ||
              Boolean(balance.needsTopup)) && (
              <div className="ac-bal-chips">
                {balance.needsTopup && <span className="ac-mini-tag warn">余额不足</span>}
                {typeof balance.todayCost === 'number' && balance.todayCost > 0 && (
                  <span className="ac-mini-tag">今日 {curSym}{balance.todayCost.toFixed(2)}</span>
                )}
                {balance.hasCacheStat && typeof balance.cacheHitRate === 'number' && (
                  <span
                    className={`ac-mini-tag ${
                      balance.cacheHitRate >= 70
                        ? 'cache-hot'
                        : balance.cacheHitRate >= 50
                          ? 'ok'
                          : ''
                    }`}
                  >
                    {balance.cacheHitRate >= 70 ? '✦ ' : ''}缓存 {Math.round(balance.cacheHitRate)}%
                  </span>
                )}
              </div>
            )}
          </div>
        ) : balance ? (
          <div className="ac-bal-err-row">
            <span className="ac-usage-val warn" title={balance.text}>
              {balance.text}
            </span>
            <button type="button" className="ac-text-link" onClick={onCheckBalance}>
              重试
            </button>
          </div>
        ) : (
          <div className="ac-usage-empty">点击下方刷新按钮查询实时余额</div>
        )}
      </div>

      {/* Footer Action Bar */}
      <div className="ac-card-foot">
        <div className="ac-foot-primary">
          {showActivate ? (
            active ? (
              <>
                <span className="ac-active-btn">
                  <Check size={13} />
                  <span>使用中</span>
                </span>
                {onRelaunch && (
                  <button
                    type="button"
                    className={`ac-relaunch-btn${relaunching ? ' is-spin' : ''}`}
                    disabled={relaunching}
                    title="重启并打开对应客户端应用"
                    onClick={onRelaunch}
                  >
                    <Play size={12} />
                    <span>{relaunching ? '启动中…' : '启动'}</span>
                  </button>
                )}
              </>
            ) : (
              <button
                type="button"
                className="ac-switch-btn"
                disabled={applying}
                onClick={onActivate}
              >
                <Play size={12} />
                <span>{applying ? '切换中…' : '切换'}</span>
              </button>
            )
          ) : assignClients && assignClients.length > 0 && onAssignToClient ? (
            <UiDropdownMenu
              label="将此 API Key 应用到客户端"
              items={assignClients.map(
                (c): UiMenuItem => ({ id: c.id, label: `应用到 ${c.name}` }),
              )}
              onSelect={(clientId) => onAssignToClient(clientId)}
              trigger={
                <button type="button" className="ac-switch-btn" disabled={applying}>
                  <Send size={11.5} />
                  <span>{applying ? '应用中…' : '应用到'}</span>
                  <ChevronDown size={11} />
                </button>
              }
            />
          ) : (
            <button
              type="button"
              className="ac-switch-btn"
              disabled={checkingBalance}
              onClick={onCheckBalance}
            >
              <RefreshCw size={12} />
              <span>{checkingBalance ? '查询中…' : '查余额'}</span>
            </button>
          )}
        </div>

        <div className="ac-foot-icons">
          <button
            type="button"
            className={`ac-ico-btn${checkingBalance ? ' is-spin' : ''}`}
            disabled={checkingBalance}
            title="查询实时余额"
            aria-label="查询实时余额"
            onClick={onCheckBalance}
          >
            <RefreshCw size={13} />
          </button>
          {onOpenAudit && (
            <button
              type="button"
              className="ac-ico-btn"
              title="实扣核验 / 智商巡检"
              aria-label="实扣核验与智商巡检"
              onClick={onOpenAudit}
            >
              <Activity size={13} />
            </button>
          )}
          <button
            type="button"
            className="ac-ico-btn"
            title="编辑供应商配置"
            aria-label="编辑供应商配置"
            onClick={onEdit}
          >
            <Pencil size={13} />
          </button>
          {onDelete && (
            <button
              type="button"
              className="ac-ico-btn danger"
              title="删除 API Key"
              aria-label="删除 API Key"
              onClick={onDelete}
            >
              <Trash2 size={13} />
            </button>
          )}
        </div>
      </div>
    </article>
  );
}
