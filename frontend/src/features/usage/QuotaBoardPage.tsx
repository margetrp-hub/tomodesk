import React, { useMemo, useRef, useState } from 'react';
import { KeyRound, LayoutGrid, List, Plus, RefreshCw, Search } from 'lucide-react';
import { UiButton, UiEmptyState } from '@ai-design-system/react/core';
import {
  formatPlatformName,
  formatTimeShort,
  OfficialAccountCard,
  ProviderKeyCard,
  type ProviderBalanceEntry,
} from '@/shared/ui/AccountCards';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type { BillingResponse, KeyEntry, OfficialAccount, OfficialLiveStatus } from '@/shared/types';
import './QuotaBoardPage.css';

type FilterPlat = 'all' | 'antigravity' | 'codex' | 'claude' | 'gemini' | 'keys';
type QuotaLayoutMode = 'grid' | 'list';

const PLAT_META: Array<{ id: Exclude<FilterPlat, 'all' | 'keys'>; name: string; abbr: string }> = [
  { id: 'antigravity', name: 'Antigravity', abbr: 'AG' },
  { id: 'codex', name: 'Codex', abbr: 'CX' },
  { id: 'claude', name: 'Claude Code', abbr: 'CC' },
  { id: 'gemini', name: 'Gemini CLI', abbr: 'GM' },
];

export function QuotaBoardPage({
  embedded = false,
  fixedPlatform,
}: {
  embedded?: boolean;
  fixedPlatform?: string;
}) {
  const { state, refreshState, openOfficialModal, openCcsKeyModal, openCostAuditModal, pushToast } = useApp();

  const lockedPlat =
    fixedPlatform && PLAT_META.some((m) => m.id === fixedPlatform)
      ? (fixedPlatform as Exclude<FilterPlat, 'all' | 'keys'>)
      : null;

  const [filterPlatState, setFilterPlat] = useState<FilterPlat>(lockedPlat ?? 'all');
  const filterPlat: FilterPlat = lockedPlat ?? filterPlatState;

  const [searchQuery, setSearchQuery] = useState('');
  const [layoutMode, setLayoutMode] = useState<QuotaLayoutMode>('grid');
  const [syncingAll, setSyncingAll] = useState(false);
  const [checkingAllKeys, setCheckingAllKeys] = useState(false);
  const [busyId, setBusyId] = useState<string>('');
  const [editingId, setEditingId] = useState<string>('');
  const [editingLabel, setEditingLabel] = useState<string>('');
  const [hiddenIds, setHiddenIds] = useState<Set<string>>(() => new Set());
  const [keyBalances, setKeyBalances] = useState<Record<string, ProviderBalanceEntry>>({});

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
        [k.id]: {
          ok: Boolean(res.ok),
          text,
          needsTopup: res.needsTopup,
          checkedAt: formatTimeShort(),
        },
      }));
    } catch (err) {
      setKeyBalances((prev) => ({
        ...prev,
        [k.id]: {
          ok: false,
          text: err instanceof Error ? err.message : '查询失败',
          checkedAt: formatTimeShort(),
        },
      }));
    } finally {
      setBusyId('');
    }
  };

  const handleBatchCheckKeyBalances = async () => {
    if (checkingAllKeys || relayKeys.length === 0) return;
    setCheckingAllKeys(true);
    try {
      await Promise.all(
        relayKeys.slice(0, 12).map(async (k) => {
          try {
            const res = await apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`);
            const text = res.ok
              ? [res.primary, res.detail].filter(Boolean).join(' · ') || res.planName || '正常'
              : res.error || '查询失败';
            setKeyBalances((prev) => ({
              ...prev,
              [k.id]: {
                ok: Boolean(res.ok),
                text,
                needsTopup: res.needsTopup,
                checkedAt: formatTimeShort(),
              },
            }));
          } catch (err) {
            setKeyBalances((prev) => ({
              ...prev,
              [k.id]: {
                ok: false,
                text: err instanceof Error ? err.message : '查询失败',
                checkedAt: formatTimeShort(),
              },
            }));
          }
        }),
      );
      pushToast({ text: `已完成 ${Math.min(relayKeys.length, 12)} 个 API KEY 余额查询`, tone: 'ok' });
    } finally {
      setCheckingAllKeys(false);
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
    const q = searchQuery.trim().toLowerCase();
    const list = (filterPlat === 'all' ? allAccounts : allAccounts.filter((a) => a.platform === filterPlat)).filter(
      (a) => {
        if (!q) return true;
        return `${a.email ?? ''} ${a.label ?? ''} ${a.plan ?? ''} ${a.platform}`.toLowerCase().includes(q);
      },
    );
    const activeMap = state?.activeOfficialAccounts ?? {};
    return [...list].sort((a, b) => {
      const aAct = activeMap[a.platform] === a.id || Boolean(a.active);
      const bAct = activeMap[b.platform] === b.id || Boolean(b.active);
      if (aAct !== bAct) return aAct ? -1 : 1;
      return a.platform.localeCompare(b.platform);
    });
  }, [allAccounts, filterPlat, searchQuery, state?.activeOfficialAccounts]);

  const visibleKeys = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return relayKeys;
    return relayKeys.filter((k) =>
      `${k.label ?? ''} ${k.baseUrl ?? ''} ${k.mask ?? ''} ${k.model ?? ''} ${k.groupName ?? ''}`
        .toLowerCase()
        .includes(q),
    );
  }, [relayKeys, searchQuery]);

  // Cross-platform uncaptured live logins
  const uncapturedLive = useMemo(() => {
    const liveMap = state?.officialLive ?? {};
    const rows: Array<{ platform: Exclude<FilterPlat, 'all' | 'keys'>; live: OfficialLiveStatus }> = [];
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
      const payload = filterPlat === 'all' || filterPlat === 'keys' ? {} : { platform: filterPlat };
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
      pushToast({ text: `已入库 ${formatPlatformName(platform)} 官方账号，正在同步额度`, tone: 'ok' });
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
        text: res.message || `已为 ${formatPlatformName(acc.platform)} 切换至「${acc.label || acc.email}」`,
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

  const handleCopyEndpoint = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url);
      pushToast({ text: '已复制接口地址', tone: 'ok', durationMs: 1800 });
    } catch {
      // ignore
    }
  };

  const isAccountActive = (acc: OfficialAccount): boolean => {
    const plat = (state?.platforms ?? []).find((p) => p.id === acc.platform);
    if (!plat || plat.mode !== 'official') return false;
    const activeId = state?.activeOfficialAccounts?.[acc.platform] || plat.activeOfficialAccountId || '';
    return activeId ? activeId === acc.id : Boolean(acc.active);
  };

  const bodyContent = (
    <>
      <div className="qt-topbar">
        <div className="qt-top-left">
          {!embedded && <h2 className="qt-title">额度看板</h2>}
          {!lockedPlat ? (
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
          ) : (
            <div className="qt-search-wrap">
              <Search size={13} className="qt-search-ico" />
              <input
                type="search"
                className="qt-search-inp"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder={`搜索 ${formatPlatformName(lockedPlat)} 账号或备注…`}
                aria-label="搜索官方账号"
              />
            </div>
          )}
        </div>

        <div className="qt-top-right">
          {!lockedPlat && (
            <div className="qt-search-wrap compact">
              <Search size={13} className="qt-search-ico" />
              <input
                type="search"
                className="qt-search-inp"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="搜索账号、备注或站点…"
                aria-label="搜索账号"
              />
            </div>
          )}

          <div className="qt-filter-tabs" role="group" aria-label="视图切换">
            <button
              type="button"
              className={`qt-filter-tab${layoutMode === 'grid' ? ' active' : ''}`}
              title="3列卡片视图"
              onClick={() => setLayoutMode('grid')}
            >
              <LayoutGrid size={13} />
            </button>
            <button
              type="button"
              className={`qt-filter-tab${layoutMode === 'list' ? ' active' : ''}`}
              title="列表视图"
              onClick={() => setLayoutMode('list')}
            >
              <List size={13} />
            </button>
          </div>

          {filterPlat === 'keys' ? (
            <UiButton
              variant="outline"
              size="sm"
              loading={checkingAllKeys}
              disabled={relayKeys.length === 0}
              onClick={() => void handleBatchCheckKeyBalances()}
            >
              {!checkingAllKeys && <RefreshCw size={13} />}
              <span>批量查余额</span>
            </UiButton>
          ) : (
            <UiButton
              variant="outline"
              size="sm"
              loading={syncingAll}
              disabled={visibleAccounts.length === 0}
              onClick={() => void handleSyncAllQuota()}
            >
              {!syncingAll && <RefreshCw size={13} />}
              <span>刷新额度</span>
            </UiButton>
          )}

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
            <span>{filterPlat === 'keys' ? '添加 API KEY' : '添加账号'}</span>
          </UiButton>
        </div>
      </div>

      <div className={lockedPlat ? 'qt-zone-body' : 'ohlao-page-scroll'}>
        {filterPlat !== 'keys' && (
          <div className="qt-summary-line">
            <span>共 {stats.total} 个官方账号</span>
            {stats.healthy > 0 && <span>· 正常 {stats.healthy}</span>}
            {stats.low > 0 && <span style={{ color: 'var(--ui-danger)' }}>· 偏低 {stats.low}</span>}
            {stats.expired > 0 && <span style={{ color: 'var(--ui-warning)' }}>· 令牌过期 {stats.expired}</span>}
          </div>
        )}

        {/* Cross-client live uncaptured official login banners */}
        {uncapturedLive.length > 0 && (
          <div className="qt-live-stack">
            {uncapturedLive.map(({ platform, live }) => (
              <div key={platform} className="qt-live-banner" data-live-platform={platform}>
                <div className="qt-live-info">
                  <span className="ohlao-dot ok" />
                  <span style={{ fontWeight: 600 }}>检测到本机 {formatPlatformName(platform)} 官方登录</span>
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

        {/* Official Accounts 3-Column Card Grid / List */}
        {filterPlat !== 'keys' && (
          visibleAccounts.length === 0 ? (
            <UiEmptyState title={searchQuery ? `未找到匹配「${searchQuery}」的官方账号` : '暂无已入库官方账号'}>
              <div style={{ display: 'inline-flex', gap: 8 }}>
                {searchQuery && (
                  <UiButton variant="outline" size="sm" onClick={() => setSearchQuery('')}>
                    清空搜索
                  </UiButton>
                )}
                <UiButton
                  variant="primary"
                  size="sm"
                  onClick={() => openOfficialModal(filterPlat === 'all' ? 'antigravity' : filterPlat)}
                >
                  添加官方账号
                </UiButton>
              </div>
            </UiEmptyState>
          ) : (
            <div className={layoutMode === 'grid' ? 'ac-card-grid' : 'ac-card-list'}>
              {visibleAccounts.map((acc) => (
                <OfficialAccountCard
                  key={acc.id}
                  account={acc}
                  active={isAccountActive(acc)}
                  layout={layoutMode}
                  showPlatformBadge={!lockedPlat && filterPlat === 'all'}
                  isEditing={editingId === acc.id}
                  editingLabel={editingLabel}
                  switching={busyId === `sw:${acc.id}`}
                  refreshing={busyId === `q:${acc.id}`}
                  onEditingLabelChange={setEditingLabel}
                  onStartEdit={() => {
                    setEditingId(acc.id);
                    setEditingLabel(acc.label || acc.email || '');
                  }}
                  onSaveEdit={() => void handleSaveRename(acc)}
                  onCancelEdit={() => setEditingId('')}
                  onSwitch={() => void handleSwitchAccount(acc)}
                  onRefresh={() => void handleRefreshOne(acc)}
                  onReauth={() =>
                    openOfficialModal(acc.platform, {
                      accountId: acc.id,
                      email: acc.email || acc.label,
                    })
                  }
                  onDelete={() => handleSoftDelete(acc)}
                />
              ))}
            </div>
          )
        )}

        {/* Relay API KEY 3-Column Card Grid (shown in 'all' and 'keys' when not locked to a single official platform) */}
        {!lockedPlat && (filterPlat === 'all' || filterPlat === 'keys') && (
          visibleKeys.length > 0 ? (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10, marginTop: filterPlat === 'all' ? 14 : 0 }}>
              <div className="qt-section-bar">
                <div className="qt-summary-line" style={{ fontWeight: 600, color: 'var(--ui-text)' }}>
                  <KeyRound size={14} />
                  <span>模型供应商 / API KEY（共 {visibleKeys.length} 个）</span>
                </div>
                {filterPlat === 'all' && (
                  <UiButton
                    variant="ghost"
                    size="sm"
                    loading={checkingAllKeys}
                    onClick={() => void handleBatchCheckKeyBalances()}
                  >
                    {!checkingAllKeys && <RefreshCw size={12} />}
                    <span>批量查余额</span>
                  </UiButton>
                )}
              </div>
              <div className={layoutMode === 'grid' ? 'ac-card-grid' : 'ac-card-list'}>
                {visibleKeys.map((k) => (
                  <ProviderKeyCard
                    key={k.id}
                    entry={k}
                    active={false}
                    layout={layoutMode}
                    fallbackEndpoint={state?.endpoint}
                    balance={keyBalances[k.id]}
                    checkingBalance={busyId === `kbal:${k.id}`}
                    showActivate={false}
                    onCheckBalance={() => void handleCheckKeyBalance(k)}
                    onOpenAudit={() => openCostAuditModal({ keyId: k.id })}
                    onEdit={() => openCcsKeyModal({ mode: 'edit', keyId: k.id })}
                    onCopyEndpoint={(u) => void handleCopyEndpoint(u)}
                  />
                ))}
              </div>
            </div>
          ) : filterPlat === 'keys' ? (
            <UiEmptyState title="暂无已保存 API KEY 凭证">
              <UiButton variant="primary" size="sm" onClick={() => openCcsKeyModal({ mode: 'add' })}>
                添加 API KEY
              </UiButton>
            </UiEmptyState>
          ) : null
        )}
      </div>
    </>
  );

  if (lockedPlat) {
    return <div className="qt-embedded-zone">{bodyContent}</div>;
  }

  return <div className="ohlao-page-shell">{bodyContent}</div>;
}
