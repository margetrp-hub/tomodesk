import React, { useCallback, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  Activity,
  Cloud,
  KeyRound,
  Plus,
  RefreshCw,
  Server,
} from 'lucide-react';
import { UiButton, UiEmptyState, UiSkeleton } from '@ai-design-system/react/core';
import { apiGet, cleanHost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  AccountCloudKey,
  AccountGroup,
  AccountState,
  BillingResponse,
} from '@/shared/types';
import './RelayUsagePanel.css';

interface RelayKeyUsageItem {
  id: string;
  label: string;
  mask: string;
  siteHost: string;
  groupName?: string;
  groupPlatform?: string;
  model?: string;
  protocol?: string;
  nominalMultiplier?: number;
  isCurrent?: boolean;
  billing: BillingResponse;
}

interface RelayUsageResponse {
  ok: boolean;
  fetchedAt?: number;
  edition?: string;
  brandName?: string;
  keys?: RelayKeyUsageItem[];
  activeKeys?: number;
  totalKeys?: number;
  summary?: {
    hasRemaining: boolean;
    remainingUsd: number;
    todayCostUsd: number;
    totalCostUsd: number;
    todayRequests: number;
    totalRequests: number;
    todayTokens: number;
    totalTokens: number;
    hasCacheStat: boolean;
    cacheHitRate: number;
    activeKeyCount: number;
    totalKeyCount: number;
  };
}

function fmtUsd(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '--';
  if (v >= 1000) return `$${v.toFixed(2)}`;
  if (v >= 10) return `$${v.toFixed(2)}`;
  if (v >= 0.01 || v === 0) return `$${v.toFixed(2)}`;
  return `$${v.toFixed(4)}`;
}

function fmtCompactTok(n?: number): string {
  const v = Number(n ?? 0);
  if (!v || v <= 0) return '0';
  if (v >= 1e9) return `${(v / 1e9).toFixed(2)}B`;
  if (v >= 1e6) return `${(v / 1e6).toFixed(2)}M`;
  if (v >= 1e3) return `${(v / 1e3).toFixed(1)}k`;
  return String(Math.round(v));
}

function fmtPlanLabel(b: BillingResponse): string {
  if (b.planName && b.planName.trim()) return b.planName.trim();
  if (b.mode === 'quota_limited') return '额度卡';
  if (b.mode === 'subscription') return '订阅套餐';
  if (b.unlimited) return '无限额度';
  return '按量余额';
}

export function RelayUsagePanel({ headerSlot = null }: { headerSlot?: HTMLDivElement | null } = {}) {
  const { state, openCloudAccountModal, openCcsKeyModal, openCostAuditModal } = useApp();
  const [loading, setLoading] = useState(true);
  const [relayData, setRelayData] = useState<RelayUsageResponse | null>(null);
  const [cloudState, setCloudState] = useState<AccountState | null>(null);
  const [cloudGroups, setCloudGroups] = useState<AccountGroup[]>([]);
  const [cloudKeys, setCloudKeys] = useState<AccountCloudKey[]>([]);
  const [errMsg, setErrMsg] = useState('');

  const isOhlao = Boolean(state?.brand?.edition === 'ohlao' || state?.brand?.lockOfficialSite);

  const loadAll = useCallback(async () => {
    setLoading(true);
    setErrMsg('');
    try {
      const [relayRes, acctRes] = await Promise.allSettled([
        apiGet<RelayUsageResponse>('/api/usage/relay'),
        apiGet<AccountState>('/api/account/state'),
      ]);
      if (relayRes.status === 'fulfilled' && relayRes.value) {
        setRelayData(relayRes.value);
      } else if (relayRes.status === 'rejected') {
        setErrMsg(relayRes.reason instanceof Error ? relayRes.reason.message : String(relayRes.reason));
      }
      if (acctRes.status === 'fulfilled' && acctRes.value) {
        setCloudState(acctRes.value);
        if (acctRes.value.loggedIn) {
          const [gRes, kRes] = await Promise.allSettled([
            apiGet<{ groups?: AccountGroup[] }>('/api/account/groups'),
            apiGet<{ keys?: AccountCloudKey[] }>('/api/account/keys'),
          ]);
          if (gRes.status === 'fulfilled' && Array.isArray(gRes.value?.groups)) {
            setCloudGroups(gRes.value.groups);
          }
          if (kRes.status === 'fulfilled' && Array.isArray(kRes.value?.keys)) {
            setCloudKeys(kRes.value.keys);
          }
        } else {
          setCloudGroups([]);
          setCloudKeys([]);
        }
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll, state?.keys?.length]);

  const summary = relayData?.summary;
  const items = relayData?.keys ?? [];
  const effectiveBalance =
    typeof cloudState?.balance === 'number' && cloudState.loggedIn
      ? cloudState.balance
      : summary?.hasRemaining
        ? summary.remainingUsd
        : null;

  const headerActions = (
    <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
      <UiButton variant="outline" size="sm" onClick={() => openCloudAccountModal('cloud')}>
        <Cloud size={13} />
        <span>{cloudState?.loggedIn ? '云端账号' : isOhlao ? '登录 OHLAO 账号' : '云端账号'}</span>
      </UiButton>
      <UiButton variant="outline" size="sm" onClick={() => openCcsKeyModal({ mode: 'add' })}>
        <Plus size={13} />
        <span>添加 KEY</span>
      </UiButton>
      <UiButton variant="outline" size="sm" loading={loading} onClick={() => void loadAll()}>
        {!loading && <RefreshCw size={13} />}
        <span>刷新</span>
      </UiButton>
    </div>
  );

  return (
    <div className="ru-page">
      {headerSlot ? createPortal(headerActions, headerSlot) : null}

      {/* 6-Metric Relay KPI Strip */}
      <div className="ru-kpi-strip" aria-label="中转使用总览">
        <div className="ru-kpi-cell">
          <span className="ru-kpi-lbl">中转可用余额</span>
          <span className={`ru-kpi-val${effectiveBalance !== null && effectiveBalance <= 0 ? ' warn' : ' ok'}`}>
            {loading && !relayData ? '—' : effectiveBalance !== null ? fmtUsd(effectiveBalance) : '--'}
          </span>
          <span className="ru-kpi-sub">
            {cloudState?.loggedIn
              ? `${cleanHost(cloudState.siteUrl)} 钱包`
              : summary?.hasRemaining
                ? '按站点余额 / 额度汇总'
                : '待绑定有效 KEY'}
          </span>
        </div>

        <div className="ru-kpi-cell">
          <span className="ru-kpi-lbl">今日中转消耗</span>
          <span className="ru-kpi-val">
            {loading && !relayData ? '—' : fmtUsd(summary?.todayCostUsd ?? 0)}
          </span>
          <span className="ru-kpi-sub">
            {summary?.todayRequests ? `${summary.todayRequests} 次请求` : '实时中转实扣'}
          </span>
        </div>

        <div className="ru-kpi-cell">
          <span className="ru-kpi-lbl">累计中转消耗</span>
          <span className="ru-kpi-val">
            {loading && !relayData ? '—' : fmtUsd(summary?.totalCostUsd ?? 0)}
          </span>
          <span className="ru-kpi-sub">
            {summary?.totalRequests ? `共 ${summary.totalRequests} 次请求` : '已查询凭证累计'}
          </span>
        </div>

        <div className="ru-kpi-cell">
          <span className="ru-kpi-lbl">中转 Token 用量</span>
          <span className="ru-kpi-val">
            {loading && !relayData ? '—' : fmtCompactTok(summary?.todayTokens || summary?.totalTokens || 0)}
          </span>
          <span className="ru-kpi-sub">
            {summary?.totalTokens
              ? `今日 ${fmtCompactTok(summary.todayTokens)} · 累计 ${fmtCompactTok(summary.totalTokens)}`
              : '实时上游统计'}
          </span>
        </div>

        <div className="ru-kpi-cell">
          <span className="ru-kpi-lbl">中转缓存命中</span>
          <span className="ru-kpi-val">
            {loading && !relayData
              ? '—'
              : summary?.hasCacheStat
                ? `${summary.cacheHitRate.toFixed(1)}%`
                : '--'}
          </span>
          <span className="ru-kpi-sub">上游 Prompt Cache 实测</span>
        </div>

        <div className="ru-kpi-cell">
          <span className="ru-kpi-lbl">在线中转凭证</span>
          <span className="ru-kpi-val">
            {loading && !relayData ? '—' : `${summary?.activeKeyCount ?? 0} / ${summary?.totalKeyCount ?? items.length}`}
          </span>
          <span className="ru-kpi-sub">
            {cloudState?.loggedIn ? `云端已同步 ${cloudKeys.length} 个 KEY` : '本地已存 API KEY'}
          </span>
        </div>
      </div>

      {/* OHLAO / Cloud Account & Group Multipliers Banner */}
      <div className="ru-cloud-bar">
        <div className="ru-cloud-left">
          <Cloud size={15} style={{ color: cloudState?.loggedIn ? 'var(--ui-success)' : 'var(--ui-muted)' }} />
          {cloudState?.loggedIn ? (
            <>
              <span className="ru-cloud-title">
                {cloudState.email || cloudState.username || '已登录云端账号'}
              </span>
              <span className="ru-pill ok">{cleanHost(cloudState.siteUrl)}</span>
              {typeof cloudState.balance === 'number' && (
                <span className="ru-pill accent">云端余额 {fmtUsd(cloudState.balance)}</span>
              )}
              {cloudGroups.length > 0 && (
                <div className="ru-group-chips">
                  {cloudGroups.slice(0, 6).map((g) => (
                    <span key={String(g.id)} className="ru-pill">
                      {g.name} {typeof g.rateMultiplier === 'number' ? `${g.rateMultiplier}x` : ''}
                    </span>
                  ))}
                </div>
              )}
            </>
          ) : (
            <>
              <span className="ru-cloud-title">
                {isOhlao ? 'OHLAO 云端账户未登录' : '未连接中转站云端账户'}
              </span>
              <span className="ru-cloud-sub">
                登录可查看账户钱包、全部分组倍率与云端 KEY 消耗明细
              </span>
            </>
          )}
        </div>
        <UiButton variant={cloudState?.loggedIn ? 'outline' : 'primary'} size="sm" onClick={() => openCloudAccountModal('cloud')}>
          {cloudState?.loggedIn ? '管理云端 KEY' : '立即登录'}
        </UiButton>
      </div>

      {errMsg && (
        <div className="ru-card-err" role="alert">
          中转用量拉取失败：{errMsg}
        </div>
      )}

      {/* Per-KEY Live Relay Usage Grid */}
      <div className="ru-sec-head">
        <span className="ru-sec-title">
          <KeyRound size={14} />
          <span>本地中转 KEY 使用明细 ({items.length})</span>
        </span>
        {!headerSlot && headerActions}
      </div>

      {loading && !relayData ? (
        <UiSkeleton lines={4} />
      ) : items.length === 0 ? (
        <div className="ru-empty">
          <UiEmptyState title="尚未添加中转 API KEY">
            <div style={{ display: 'inline-flex', gap: 8 }}>
              <UiButton variant="outline" size="sm" onClick={() => openCloudAccountModal('cloud')}>
                登录云端导入
              </UiButton>
              <UiButton variant="primary" size="sm" onClick={() => openCcsKeyModal({ mode: 'add' })}>
                添加 API KEY
              </UiButton>
            </div>
          </UiEmptyState>
        </div>
      ) : (
        <div className="ru-grid">
          {items.map((it) => {
            const b = it.billing;
            const curSym = b.currency === 'CNY' ? '¥' : '$';
            const hasLimit =
              b.ok && !b.unlimited && typeof b.limitUsd === 'number' && b.limitUsd > 0 && typeof b.remainingUsd === 'number';
            const pct = hasLimit
              ? Math.max(0, Math.min(100, Math.round(((b.remainingUsd ?? 0) / (b.limitUsd ?? 1)) * 100)))
              : null;
            const tone = b.needsTopup ? 'err' : pct !== null && pct < 20 ? 'warn' : '';
            const subWins = [
              b.dailyLimitUsd ? { lbl: '今日', used: b.dailyUsageUsd ?? 0, lim: b.dailyLimitUsd } : null,
              b.weeklyLimitUsd ? { lbl: '本周', used: b.weeklyUsageUsd ?? 0, lim: b.weeklyLimitUsd } : null,
              b.monthlyLimitUsd ? { lbl: '本月', used: b.monthlyUsageUsd ?? 0, lim: b.monthlyLimitUsd } : null,
            ].filter(Boolean) as Array<{ lbl: string; used: number; lim: number }>;

            return (
              <article key={it.id} className={`ru-card${it.isCurrent ? ' is-current' : ''}`}>
                <div className="ru-card-head">
                  <div className="ru-card-id">
                    <span className={`ohlao-dot${b.ok ? ' ok' : ' warn'}`} />
                    <span className="ru-card-title" title={it.label || it.mask}>
                      {it.label || it.groupName || it.siteHost || '未命名凭证'}
                    </span>
                  </div>
                  <div className="ru-card-badges">
                    {it.isCurrent && <span className="ru-pill ok">当前</span>}
                    {b.ok && <span className="ru-pill accent">{fmtPlanLabel(b)}</span>}
                    {it.groupName && <span className="ru-pill">{it.groupName}</span>}
                    {typeof b.daysUntilExpiry === 'number' && (
                      <span className={`ru-pill${b.daysUntilExpiry <= 3 ? ' warn' : ''}`}>
                        {b.daysUntilExpiry > 0 ? `剩 ${b.daysUntilExpiry} 天` : '已到期'}
                      </span>
                    )}
                    <UiButton
                      variant="ghost"
                      size="sm"
                      title="实扣核验与防掺水体检"
                      onClick={() => openCostAuditModal({ keyId: it.id })}
                    >
                      <Activity size={12} />
                      <span>验真</span>
                    </UiButton>
                  </div>
                </div>

                <div className="ru-card-meta">
                  <span>{it.siteHost || '默认节点'}</span>
                  <span>{it.mask}</span>
                </div>

                {b.ok ? (
                  <>
                    <div className="ru-bal-hero">
                      <span className={`ru-bal-main${tone ? ` ${tone}` : ''}`}>
                        {b.unlimited
                          ? '无限额度'
                          : typeof b.remainingUsd === 'number'
                            ? `${curSym}${b.remainingUsd.toFixed(2)}`
                            : b.primary || '可用'}
                      </span>
                      <span className="ru-sec-meta">
                        {hasLimit && pct !== null
                          ? `限额 ${curSym}${b.limitUsd!.toFixed(2)} (${pct}%)`
                          : b.detail || ''}
                      </span>
                    </div>

                    {hasLimit && pct !== null && (
                      <div className="ru-track" aria-hidden="true">
                        <span className={`ru-fill${tone ? ` ${tone}` : ''}`} style={{ width: `${pct}%` }} />
                      </div>
                    )}

                    {subWins.length > 0 && (
                      <div className="ru-sub-windows">
                        {subWins.map((w) => {
                          const wPct = Math.max(0, Math.min(100, Math.round((w.used / Math.max(0.0001, w.lim)) * 100)));
                          return (
                            <div key={w.lbl} className="ru-sub-win">
                              <div className="ru-sub-win-hd">
                                <span>{w.lbl}</span>
                                <span>
                                  {curSym}{w.used.toFixed(2)} / {curSym}{w.lim.toFixed(2)}
                                </span>
                              </div>
                              <div className="ru-track" aria-hidden="true">
                                <span
                                  className={`ru-fill${wPct >= 90 ? ' err' : wPct >= 70 ? ' warn' : ''}`}
                                  style={{ width: `${wPct}%` }}
                                />
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    )}

                    <div className="ru-stats-row">
                      <div className="ru-stat-mini">
                        <span className="ru-stat-mini-lbl">今日消耗</span>
                        <span className="ru-stat-mini-val">{fmtUsd(b.todayCost ?? 0)}</span>
                      </div>
                      <div className="ru-stat-mini">
                        <span className="ru-stat-mini-lbl">累计消耗</span>
                        <span className="ru-stat-mini-val">
                          {fmtUsd(b.totalCost || b.usedUsd || b.quotaUsedUsd || 0)}
                        </span>
                      </div>
                      <div className="ru-stat-mini">
                        <span className="ru-stat-mini-lbl">今日 Token</span>
                        <span className="ru-stat-mini-val">
                          {fmtCompactTok(b.todayTokens || b.totalTokens || 0)}
                        </span>
                      </div>
                      <div className="ru-stat-mini">
                        <span className="ru-stat-mini-lbl">缓存命中</span>
                        <span className="ru-stat-mini-val">
                          {b.hasCacheStat && typeof b.cacheHitRate === 'number'
                            ? `${b.cacheHitRate.toFixed(1)}%`
                            : '--'}
                        </span>
                      </div>
                    </div>
                  </>
                ) : (
                  <div className="ru-card-err">{b.error || '该站点暂不支持接口查询余额'}</div>
                )}
              </article>
            );
          })}
        </div>
      )}

      {/* Cloud Keys Usage Ledger when logged in */}
      {cloudState?.loggedIn && cloudKeys.length > 0 && (
        <>
          <div className="ru-sec-head" style={{ marginTop: 4 }}>
            <span className="ru-sec-title">
              <Server size={14} />
              <span>云端账户全部 KEY 消耗 ({cloudKeys.length})</span>
            </span>
          </div>
          <div className="ohlao-hairline-list">
            {cloudKeys.map((ck) => {
              const hasQuota = typeof ck.quota === 'number' && ck.quota > 0;
              const used = Number(ck.quotaUsed ?? 0);
              return (
                <div key={String(ck.id)} className="ohlao-hairline-row">
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 3, minWidth: 0, flex: 1 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <span className={`ohlao-dot${ck.status === 'active' ? ' ok' : ''}`} />
                      <strong style={{ fontSize: 13 }}>{ck.name}</strong>
                      {ck.keyMask && <span className="ru-pill">{ck.keyMask}</span>}
                      {typeof ck.rateMultiplier === 'number' && ck.rateMultiplier > 0 && (
                        <span className="ru-pill accent">{ck.rateMultiplier}x</span>
                      )}
                      {ck.inLocalVault && <span className="ru-pill ok">已在本机</span>}
                    </div>
                  </div>
                  <div className="ru-sec-meta">
                    已用 {fmtUsd(used)}
                    {hasQuota ? ` / 限额 ${fmtUsd(ck.quota)}` : ' · 跟随钱包'}
                  </div>
                </div>
              );
            })}
          </div>
        </>
      )}
    </div>
  );
}
