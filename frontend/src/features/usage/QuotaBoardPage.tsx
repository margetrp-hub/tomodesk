import React, { useMemo, useRef, useState } from 'react';
import { Check, KeyRound, LayoutGrid, List, Plus, RefreshCw, X } from 'lucide-react';
import { UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, apiPost, cleanHost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type { BillingResponse, KeyEntry, OfficialAccount, OfficialLiveStatus } from '@/shared/types';
import './QuotaBoardPage.css';

type FilterPlat = 'all' | 'antigravity' | 'codex' | 'claude' | 'gemini' | 'keys';
type QuotaLayoutMode = 'list' | 'grid';

const PLAT_META: Array<{ id: Exclude<FilterPlat, 'all'>; name: string; abbr: string }> = [
  { id: 'antigravity', name: 'Antigravity', abbr: 'AG' },
  { id: 'codex', name: 'Codex', abbr: 'CX' },
  { id: 'claude', name: 'Claude Code', abbr: 'CC' },
  { id: 'gemini', name: 'Gemini CLI', abbr: 'GM' },
];

function platName(id: string): string {
  return PLAT_META.find((x) => x.id === id)?.name ?? id;
}

function formatSyncAge(unixSec?: number): string {
  const ts = Number(unixSec ?? 0);
  if (!ts) return '未同步';
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - ts);
  if (diff < 60) return '刚刚同步';
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`;
  return `${Math.floor(diff / 86400)} 天前`;
}

export function QuotaBoardPage({ embedded = false }: { embedded?: boolean }) {
  const { state, refreshState, openOfficialModal, openCcsKeyModal, pushToast } = useApp();

  const [filterPlat, setFilterPlat] = useState<FilterPlat>('all');
  const [layoutMode, setLayoutMode] = useState<QuotaLayoutMode>('list');
  const [syncingAll, setSyncingAll] = useState(false);
  const [busyId, setBusyId] = useState<string>('');
  const [editingId, setEditingId] = useState<string>('');
  const [editingLabel, setEditingLabel] = useState<string>('');
  const [hiddenIds, setHiddenIds] = useState<Set<string>>(() => new Set());
  const [keyBalances, setKeyBalances] = useState<Record<string, { ok: boolean; text: string; needsTopup?: boolean }>>({});

  const relayKeys = useMemo<KeyEntry[]>(() => state?.keys ?? [], [state?.keys]);

  const handleCheckKeyBalance = async (k: KeyEntry) => {
    setBusyId(`kbal:${k.id}`);
    try {
      const res = await apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`);
      const text = res.ok
        ? [res.primary, res.detail].filter(Boolean).join(' · ') || res.planName || '正常'
        : res.error || '查询失败';
      setKeyBalances((prev) => ({
        ...prev,
        [k.id]: { ok: Boolean(res.ok), text, needsTopup: res.needsTopup },
      }));
    } catch (err) {
      setKeyBalances((prev) => ({
        ...prev,
        [k.id]: { ok: false, text: err instanceof Error ? err.message : '查询失败' },
      }));
    } finally {
      setBusyId('');
    }
  };

  const pendingDeletesRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map());

  const allAccounts = useMemo(
    () => (state?.officialAccounts ?? []).filter((a) => !hiddenIds.has(a.id)),
    [state?.officialAccounts, hiddenIds],
  );

  const countByPlat = useMemo(() => {
    const map: Record<string, number> = { all: allAccounts.length };
    for (const m of PLAT_META) {
      map[m.id] = allAccounts.filter((a) => a.platform === m.id).length;
    }
    return map;
  }, [allAccounts]);

  const visibleAccounts = useMemo(() => {
    if (filterPlat === 'keys') return [];
    const list = filterPlat === 'all' ? allAccounts : allAccounts.filter((a) => a.platform === filterPlat);
    const activeMap = state?.activeOfficialAccounts ?? {};
    return [...list].sort((a, b) => {
      const aAct = activeMap[a.platform] === a.id || Boolean(a.active);
      const bAct = activeMap[b.platform] === b.id || Boolean(b.active);
      if (aAct !== bAct) return aAct ? -1 : 1;
      return a.platform.localeCompare(b.platform);
    });
  }, [allAccounts, filterPlat, state?.activeOfficialAccounts]);

  // Cross-platform uncaptured live logins
  const uncapturedLive = useMemo(() => {
    const liveMap = state?.officialLive ?? {};
    const rows: Array<{ platform: Exclude<FilterPlat, 'all'>; live: OfficialLiveStatus }> = [];
    for (const meta of PLAT_META) {
      if (filterPlat !== 'all' && filterPlat !== meta.id) continue;
      const lv = liveMap[meta.id];
      if (!lv || !(lv.loggedIn || lv.email || lv.accountUid)) continue;
      const alreadySaved =
        Boolean(lv.captured) ||
        allAccounts.some(
          (a) =>
            a.platform === meta.id &&
            ((lv.accountUid && a.accountUid && a.accountUid === lv.accountUid) ||
              (lv.email && a.email && a.email.toLowerCase() === lv.email.toLowerCase())),
        );
      if (!alreadySaved) rows.push({ platform: meta.id, live: lv });
    }
    return rows;
  }, [state?.officialLive, filterPlat, allAccounts]);

  // Quiet summary statistics
  const stats = useMemo(() => {
    let healthy = 0;
    let low = 0;
    let expired = 0;
    for (const a of visibleAccounts) {
      const st = a.quota?.status;
      if (st === 'expired') {
        expired += 1;
      } else if (st === 'ok' && a.quota?.buckets?.length) {
        const minPct = Math.min(...a.quota.buckets.map((b) => Number(b.remainingPct ?? 100)));
        if (minPct < 20) low += 1;
        else healthy += 1;
      }
    }
    return { total: visibleAccounts.length, healthy, low, expired };
  }, [visibleAccounts]);

  const handleSyncAllQuota = async () => {
    if (syncingAll) return;
    setSyncingAll(true);
    try {
      const payload = filterPlat === 'all' ? {} : { platform: filterPlat };
      const res = await apiPost<{ ok?: boolean; synced?: number; failed?: number; error?: string }>(
        '/api/official-accounts/quota',
        payload,
      );
      await refreshState();
      const synced = res.synced ?? 0;
      const failed = res.failed ?? 0;
      pushToast({
        text:
          failed > 0
            ? `已刷新 ${synced} 个官方账号额度（${failed} 个失败或已过期）`
            : `已刷新 ${synced} 个官方账号实时额度`,
        tone: failed > 0 ? 'warn' : 'ok',
      });
    } catch (err) {
      pushToast({ text: `刷新失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setSyncingAll(false);
    }
  };

  const handleCaptureLive = async (platform: string) => {
    setBusyId(`cap:${platform}`);
    try {
      const res = await apiPost<{ ok?: boolean; id?: string; account?: { id?: string } }>(
        '/api/official-accounts/capture',
        { platform, label: '' },
      );
      const newId = res.id || res.account?.id || '';
      await refreshState();
      pushToast({ text: `已入库 ${platName(platform)} 官方账号，正在同步额度`, tone: 'ok' });
      if (newId) {
        void apiPost('/api/official-accounts/quota', { id: newId })
          .then(() => refreshState())
          .catch(() => {});
      }
    } catch (err) {
      pushToast({ text: `入库失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleSwitchAccount = async (acc: OfficialAccount) => {
    setBusyId(`sw:${acc.id}`);
    try {
      const res = await apiPost<{ ok?: boolean; message?: string }>('/api/official-accounts/switch', {
        platform: acc.platform,
        id: acc.id,
      });
      await refreshState();
      pushToast({
        text: res.message || `已为 ${platName(acc.platform)} 切换至「${acc.label || acc.email}」`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: `切号失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleRefreshOne = async (acc: OfficialAccount) => {
    setBusyId(`q:${acc.id}`);
    try {
      const res = await apiPost<{ ok?: boolean; failed?: number; error?: string }>(
        '/api/official-accounts/quota',
        { id: acc.id },
      );
      await refreshState();
      if (res.failed) {
        pushToast({ text: res.error || '额度刷新受限或令牌已过期', tone: 'warn' });
      } else {
        pushToast({ text: `已同步「${acc.label || acc.email}」实时额度`, tone: 'ok', durationMs: 2200 });
      }
    } catch (err) {
      pushToast({ text: `刷新失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleSaveRename = async (acc: OfficialAccount) => {
    const nextLbl = editingLabel.trim();
    setEditingId('');
    if (!nextLbl || nextLbl === (acc.label || acc.email)) return;
    try {
      await apiPost('/api/official-accounts/update', { id: acc.id, label: nextLbl });
      await refreshState();
      pushToast({ text: '已更新账号备注', tone: 'ok', durationMs: 2200 });
    } catch (err) {
      pushToast({ text: `更新失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleSoftDelete = (acc: OfficialAccount) => {
    if (pendingDeletesRef.current.has(acc.id)) return;
    setHiddenIds((prev) => {
      const next = new Set(prev);
      next.add(acc.id);
      return next;
    });

    const timer = setTimeout(() => {
      pendingDeletesRef.current.delete(acc.id);
      void apiPost('/api/official-accounts/delete', { id: acc.id })
        .then(() => refreshState())
        .finally(() => {
          setHiddenIds((prev) => {
            const next = new Set(prev);
            next.delete(acc.id);
            return next;
          });
        });
    }, 5000);

    pendingDeletesRef.current.set(acc.id, timer);

    pushToast({
      text: `已移出官方账号「${acc.label || acc.email}」`,
      durationMs: 5000,
      undoLabel: '撤销',
      onUndo: () => {
        const t = pendingDeletesRef.current.get(acc.id);
        if (t) {
          clearTimeout(t);
          pendingDeletesRef.current.delete(acc.id);
        }
        setHiddenIds((prev) => {
          const next = new Set(prev);
          next.delete(acc.id);
          return next;
        });
        pushToast({ text: `已恢复「${acc.label || acc.email}」`, tone: 'ok', durationMs: 2200 });
      },
    });
  };

  const isAccountActive = (acc: OfficialAccount): boolean => {
    const plat = (state?.platforms ?? []).find((p) => p.id === acc.platform);
    if (!plat || plat.mode !== 'official') return false;
    const activeId = state?.activeOfficialAccounts?.[acc.platform] || plat.activeOfficialAccountId || '';
    return activeId ? activeId === acc.id : Boolean(acc.active);
  };

  return (
    <div className="ohlao-page-shell">
      <div className="qt-topbar">
        <div className="qt-top-left">
          {!embedded && <h2 className="qt-title">额度看板</h2>}
          <div className="qt-filter-tabs" role="tablist" aria-label="按客户端筛选官方账号">
            <button
              type="button"
              role="tab"
              aria-selected={filterPlat === 'all'}
              className={`qt-filter-tab${filterPlat === 'all' ? ' active' : ''}`}
              onClick={() => setFilterPlat('all')}
            >
              <span>全部</span>
              <span className="qt-tab-cnt">{countByPlat.all ?? 0}</span>
            </button>
            {PLAT_META.map((m) => (
              <button
                key={m.id}
                type="button"
                role="tab"
                aria-selected={filterPlat === m.id}
                className={`qt-filter-tab${filterPlat === m.id ? ' active' : ''}`}
                onClick={() => setFilterPlat(m.id)}
              >
                <span>{m.name}</span>
                <span className="qt-tab-cnt">{countByPlat[m.id] ?? 0}</span>
              </button>
            ))}
            <button
              type="button"
              role="tab"
              aria-selected={filterPlat === 'keys'}
              className={`qt-filter-tab${filterPlat === 'keys' ? ' active' : ''}`}
              onClick={() => setFilterPlat('keys')}
            >
              <span>API KEY</span>
              <span className="qt-tab-cnt">{relayKeys.length}</span>
            </button>
          </div>
        </div>

        <div className="qt-top-right">
          <div className="qt-filter-tabs" role="group" aria-label="视图切换">
            <button
              type="button"
              className={`qt-filter-tab${layoutMode === 'list' ? ' active' : ''}`}
              title="逐行清晰列表"
              onClick={() => setLayoutMode('list')}
            >
              <List size={13} />
              <span>逐行</span>
            </button>
            <button
              type="button"
              className={`qt-filter-tab${layoutMode === 'grid' ? ' active' : ''}`}
              title="卡片网格"
              onClick={() => setLayoutMode('grid')}
            >
              <LayoutGrid size={13} />
              <span>卡片</span>
            </button>
          </div>
          <UiButton
            variant="outline"
            size="sm"
            loading={syncingAll}
            disabled={visibleAccounts.length === 0}
            onClick={() => void handleSyncAllQuota()}
          >
            {!syncingAll && <RefreshCw size={13} />}
            <span>刷新全部额度</span>
          </UiButton>
          <UiButton
            variant="primary"
            size="sm"
            onClick={() =>
              filterPlat === 'keys'
                ? openCcsKeyModal({ mode: 'add' })
                : openOfficialModal(filterPlat === 'all' ? 'antigravity' : filterPlat)
            }
          >
            <Plus size={13} />
            <span>{filterPlat === 'keys' ? '添加 API KEY' : '添加官方账号'}</span>
          </UiButton>
        </div>
      </div>

      <div className="ohlao-page-scroll">
        <div className="qt-summary-line">
          <span>共 {stats.total} 个官方账号</span>
          {stats.healthy > 0 && <span>· 正常 {stats.healthy}</span>}
          {stats.low > 0 && <span style={{ color: 'var(--ui-danger)' }}>· 偏低 {stats.low}</span>}
          {stats.expired > 0 && <span style={{ color: 'var(--ui-warning)' }}>· 令牌过期 {stats.expired}</span>}
        </div>

        {/* Cross-client live uncaptured official login banners */}
        {uncapturedLive.length > 0 && (
          <div className="qt-live-stack">
            {uncapturedLive.map(({ platform, live }) => (
              <div key={platform} className="qt-live-banner" data-live-platform={platform}>
                <div className="qt-live-info">
                  <span className="ohlao-dot ok" />
                  <span style={{ fontWeight: 600 }}>检测到本机 {platName(platform)} 官方登录</span>
                  <span>·</span>
                  <span>{live.email || live.label || '已登录官方账号'}</span>
                  {live.plan && <span className="qt-plan-pill">{live.plan}</span>}
                </div>
                <UiButton
                  variant="primary"
                  size="sm"
                  loading={busyId === `cap:${platform}`}
                  onClick={() => void handleCaptureLive(platform)}
                >
                  一键入库并同步额度
                </UiButton>
              </div>
            ))}
          </div>
        )}

        {/* Official Account One-by-One List / Grid */}
        {filterPlat !== 'keys' && (
          visibleAccounts.length === 0 ? (
            <UiEmptyState title="暂无已入库官方账号">
              <UiButton
                variant="primary"
                size="sm"
                onClick={() => openOfficialModal(filterPlat === 'all' ? 'antigravity' : filterPlat)}
              >
                添加官方账号
              </UiButton>
            </UiEmptyState>
          ) : (
            <div className={layoutMode === 'list' ? 'qt-account-list' : 'qt-card-grid'}>
              {visibleAccounts.map((acc, idx) => {
                const active = isAccountActive(acc);
                const title = acc.label || acc.email || '官方账号';
                const planTxt = acc.plan || acc.quota?.tier || '';
                const q = acc.quota;
                const isEditing = editingId === acc.id;

                return (
                  <article
                    key={acc.id}
                    className={`qt-card${layoutMode === 'list' ? ' is-row' : ''}${active ? ' is-active' : ''}`}
                    data-official-card={acc.id}
                  >
                    <div className="qt-card-hd">
                      <div className="qt-card-id">
                        <span className="qt-seq-num">#{idx + 1}</span>
                        <PlatformLogo id={acc.platform} size={28} title={platName(acc.platform)} />
                        {isEditing ? (
                          <div className="qt-rename-row">
                            <input
                              type="text"
                              className="qt-rename-inp"
                              value={editingLabel}
                              autoFocus
                              onChange={(e) => setEditingLabel(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter') void handleSaveRename(acc);
                                if (e.key === 'Escape') setEditingId('');
                              }}
                            />
                            <button
                              type="button"
                              className="ohlao-icon-btn"
                              style={{ width: 26, height: 26 }}
                              aria-label="保存备注"
                              onClick={() => void handleSaveRename(acc)}
                            >
                              <Check size={13} />
                            </button>
                            <button
                              type="button"
                              className="ohlao-icon-btn"
                              style={{ width: 26, height: 26 }}
                              aria-label="取消"
                              onClick={() => setEditingId('')}
                            >
                              <X size={13} />
                            </button>
                          </div>
                        ) : (
                          <>
                            <span className="qt-card-name" title={title}>
                              {title}
                            </span>
                            <span className="qt-plan-pill">{platName(acc.platform)}</span>
                            {planTxt && <span className="qt-plan-pill">{planTxt}</span>}
                          </>
                        )}
                      </div>

                      {active ? (
                        <span className="qt-active-pill">使用中</span>
                      ) : (
                        <UiButton
                          variant="outline"
                          size="sm"
                          loading={busyId === `sw:${acc.id}`}
                          onClick={() => void handleSwitchAccount(acc)}
                        >
                          切到此号
                        </UiButton>
                      )}
                    </div>

                    {/* Multi-bucket live quota bars (5h & Weekly windows) */}
                    <div className="qt-buckets">
                      {q?.status === 'ok' && q.buckets && q.buckets.length > 0 ? (
                        <>
                          {q.buckets.slice(0, 4).map((b) => {
                            const pct = Math.max(0, Math.min(100, Math.round(Number(b.remainingPct ?? 0))));
                            const lv = pct >= 50 ? 'ok' : pct >= 20 ? 'warn' : 'err';
                            return (
                              <div key={b.key || b.label} className="qt-bucket-row">
                                <span className="qt-bucket-lbl" title={b.label}>
                                  {b.label || b.key}
                                </span>
                                <div className="qt-bucket-track" aria-hidden="true">
                                  <span className={`qt-bucket-fill ${lv}`} style={{ width: `${pct}%` }} />
                                </div>
                                <span className={`qt-bucket-pct${lv !== 'ok' ? ` ${lv}` : ''}`}>{pct}%</span>
                                <span className="qt-bucket-reset">{b.resetLabel || ''}</span>
                              </div>
                            );
                          })}
                          {q.extraText && <div className="qt-extra-line">{q.extraText}</div>}
                        </>
                      ) : q?.status === 'expired' ? (
                        <div className="qt-status-msg">
                          <span className="qt-warn-pill" title={q.error || '令牌已过期'}>
                            令牌已过期
                          </span>
                          <UiButton
                            variant="outline"
                            size="sm"
                            onClick={() =>
                              openOfficialModal(acc.platform, {
                                accountId: acc.id,
                                email: acc.email || acc.label,
                              })
                            }
                          >
                            重新授权
                          </UiButton>
                        </div>
                      ) : q?.status === 'rate_limited' || q?.status === 'error' ? (
                        <div className="qt-status-msg">
                          <span className="qt-warn-pill" title={q.error || ''}>
                            额度同步失败
                          </span>
                          <span>{q.error || '请稍后重试'}</span>
                        </div>
                      ) : (
                        <div className="qt-status-msg">点击右下角「刷新」同步官方剩余配额</div>
                      )}
                    </div>

                    <div className="qt-card-ft">
                      <span className="qt-ft-meta" title={acc.email || ''}>
                        {[acc.email, formatSyncAge(q?.fetchedAt)].filter(Boolean).join(' · ')}
                      </span>
                      <div className="qt-ft-acts">
                        <UiButton
                          variant="ghost"
                          size="sm"
                          loading={busyId === `q:${acc.id}`}
                          onClick={() => void handleRefreshOne(acc)}
                        >
                          刷新
                        </UiButton>
                        <UiButton
                          variant="ghost"
                          size="sm"
                          onClick={() => {
                            setEditingId(acc.id);
                            setEditingLabel(acc.label || acc.email || '');
                          }}
                        >
                          编辑
                        </UiButton>
                        <UiButton
                          variant="ghost"
                          size="sm"
                          style={{ color: 'var(--ui-danger)' }}
                          onClick={() => handleSoftDelete(acc)}
                        >
                          删除
                        </UiButton>
                      </div>
                    </div>
                  </article>
                );
              })}
            </div>
          )
        )}

        {/* Relay API KEY Account Balances (shown in 'all' and 'keys') */}
        {(filterPlat === 'all' || filterPlat === 'keys') && relayKeys.length > 0 && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10, marginTop: filterPlat === 'all' ? 14 : 0 }}>
            <div className="qt-summary-line" style={{ fontWeight: 600, color: 'var(--ui-text)' }}>
              <KeyRound size={14} />
              <span>中转 / API KEY 凭证余额（共 {relayKeys.length} 个）</span>
            </div>
            <div className="qt-account-list">
              {relayKeys.map((k, idx) => {
                const bal = keyBalances[k.id];
                const hostTxt = cleanHost(k.baseUrl) || cleanHost(state?.endpoint);
                return (
                  <article key={k.id} className="qt-card is-row">
                    <div className="qt-card-hd">
                      <div className="qt-card-id">
                        <span className="qt-seq-num">K{idx + 1}</span>
                        <span className="qt-card-name">{k.label || k.groupName || '未命名凭证'}</span>
                        <span className="qt-plan-pill">{k.mask}</span>
                        {hostTxt && <span className="qt-plan-pill">{hostTxt}</span>}
                        {bal && (
                          <span className={bal.ok && !bal.needsTopup ? 'qt-active-pill' : 'qt-warn-pill'}>
                            {bal.text}
                          </span>
                        )}
                      </div>
                      <div className="qt-ft-acts">
                        <UiButton
                          variant="outline"
                          size="sm"
                          loading={busyId === `kbal:${k.id}`}
                          onClick={() => void handleCheckKeyBalance(k)}
                        >
                          查余额
                        </UiButton>
                        <UiButton
                          variant="ghost"
                          size="sm"
                          onClick={() => openCcsKeyModal({ mode: 'edit', keyId: k.id })}
                        >
                          编辑
                        </UiButton>
                      </div>
                    </div>
                  </article>
                );
              })}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
