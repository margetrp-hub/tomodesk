import React from 'react';
import {
  Activity,
  Check,
  Clock,
  Copy,
  KeyRound,
  Pencil,
  Play,
  RefreshCw,
  Tag,
  Trash2,
  X,
} from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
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
  needsTopup?: boolean;
  text: string;
  checkedAt?: string;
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
  layout?: 'grid' | 'list';
  showPlatformBadge?: boolean;
  isEditing: boolean;
  editingLabel: string;
  switching?: boolean;
  refreshing?: boolean;
  onEditingLabelChange: (val: string) => void;
  onStartEdit: () => void;
  onSaveEdit: () => void;
  onCancelEdit: () => void;
  onSwitch: () => void;
  onRefresh: () => void;
  onReauth: () => void;
  onDelete: () => void;
}

export function OfficialAccountCard({
  account,
  active,
  layout = 'grid',
  showPlatformBadge = false,
  isEditing,
  editingLabel,
  switching = false,
  refreshing = false,
  onEditingLabelChange,
  onStartEdit,
  onSaveEdit,
  onCancelEdit,
  onSwitch,
  onRefresh,
  onReauth,
  onDelete,
}: OfficialAccountCardProps) {
  const title = account.email || account.label || '官方账号';
  const noteLabel = account.label && account.email && account.label !== account.email ? account.label : '';
  const planTxt = (account.plan || account.quota?.tier || '').trim();
  const q = account.quota;
  const families = q?.status === 'ok' && q.buckets?.length ? groupBucketsIntoFamilies(account.platform, q.buckets) : [];
  const timeStamp = formatDateSlash(account.lastUsedAt || q?.fetchedAt || account.capturedAt);

  return (
    <article
      className={`ac-card${layout === 'list' ? ' is-list' : ''}${active ? ' is-active' : ''}`}
      data-official-card={account.id}
    >
      {/* Header Row: Email + Current + Tier Badge */}
      <div className="ac-card-head">
        <div className="ac-card-id">
          {showPlatformBadge && (
            <PlatformLogo id={account.platform} size={22} title={formatPlatformName(account.platform)} />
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
          {planTxt && <span className="ac-badge-tier">{planTxt.toUpperCase()}</span>}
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
        {active ? (
          <span className="ac-active-btn">
            <Check size={13} />
            <span>使用中</span>
          </span>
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
            className="ac-ico-btn"
            title="编辑备注"
            aria-label="编辑备注"
            onClick={onStartEdit}
          >
            <Pencil size={13} />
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
  return k.groupName || 'API 凭证';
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
  checkingBalance?: boolean;
  showActivate?: boolean;
  onActivate?: () => void;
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
  checkingBalance = false,
  showActivate = true,
  onActivate,
  onCheckBalance,
  onOpenAudit,
  onEdit,
  onDelete,
  onCopyEndpoint,
}: ProviderKeyCardProps) {
  const title = entry.label || entry.groupName || cleanHost(entry.baseUrl) || '未命名凭证';
  const urlDisplay = (entry.baseUrl || fallbackEndpoint || '').trim();
  const protoLabel = resolveProtocolLabel(entry);
  const modelTxt = entry.model || defaultModel || '';

  return (
    <article
      className={`ac-card ac-provider-card${layout === 'list' ? ' is-list' : ''}${active ? ' is-active' : ''}`}
      data-key-id={entry.id}
    >
      {/* Header Row: Provider Name + Protocol Pill */}
      <div className="ac-card-head">
        <div className="ac-card-id">
          <span className={`ohlao-dot${active ? ' ok' : mismatch ? ' warn' : ''}`} />
          <span className="ac-card-title" title={title}>
            {title}
          </span>
        </div>
        <span className="ac-proto-pill">{protoLabel}</span>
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
                className="ac-copy-mini"
                title="复制接口地址"
                aria-label="复制接口地址"
                onClick={() => onCopyEndpoint(urlDisplay)}
              >
                <Copy size={11} />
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
                className={`ac-mini-tag ${audit.healthStatus === 'healthy' ? 'ok' : 'warn'}`}
                title={audit.verdictTitle}
              >
                实扣 {audit.realMultiplier.toFixed(2)}x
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

      {/* Usage & Quota Section */}
      <div className="ac-usage-box">
        <div className="ac-usage-hd">
          <span className="ac-usage-title">用量统计</span>
          <span className="ac-usage-time">{balance?.checkedAt || (entry.note ? entry.note : '未查询')}</span>
        </div>
        {balance ? (
          <div className={`ac-usage-val${balance.ok && !balance.needsTopup ? ' ok' : ' warn'}`}>
            {balance.text}
          </div>
        ) : (
          <div className="ac-usage-empty">点击下方刷新按钮查询实时额度</div>
        )}
      </div>

      {/* Footer Action Bar */}
      <div className="ac-card-foot">
        {showActivate ? (
          active ? (
            <span className="ac-active-btn">
              <Check size={13} />
              <span>当前启用</span>
            </span>
          ) : (
            <button
              type="button"
              className="ac-switch-btn"
              disabled={applying}
              onClick={onActivate}
            >
              <Play size={12} />
              <span>{applying ? '启用中…' : '启用'}</span>
            </button>
          )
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
              title="删除凭证"
              aria-label="删除凭证"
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
