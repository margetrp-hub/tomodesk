import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronDown,
  Cloud,
  LayoutGrid,
  List,
  Plus,
  RefreshCw,
  Rows3,
  Search,
} from 'lucide-react';
import { UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { UiDropdownMenu, UiTabs, type UiMenuItem } from '@ai-design-system/react/primitives';
import {
  formatPlatformName,
  formatTimeShort,
  OfficialAccountCard,
  ProviderKeyCard,
  type AccountCardLayout,
  type ProviderBalanceEntry,
} from '@/shared/ui/AccountCards';
import { LocalTokenStrip } from '@/shared/ui/LocalTokenStrip';
import { QuotaOverviewPanel } from '@/shared/ui/QuotaOverviewPanel';
import { apiGet, apiPost, cleanHost } from '@/lib/api';
import { readJsonPref, writeJsonPref } from '@/lib/uiPrefsSync';
import { useApp } from '@/store/AppContext';
import type {
  AccountState,
  AuditReport,
  BillingResponse,
  CostAuditStateResponse,
  IQMonitorEntry,
  KeyEntry,
  OfficialAccount,
} from '@/shared/types';
import './ProvidersPage.css';

interface ExternalToolsScanResp {
  ok?: boolean;
  totalNew?: number;
  sources?: Array<{ id: string; name: string; newCount: number }>;
}

function billingRespToEntry(b: BillingResponse): ProviderBalanceEntry {
  if (!b.ok) {
    return { ok: false, text: b.error || '查询失败', checkedAt: formatTimeShort() };
  }
  return {
    ok: true,
    needsTopup: b.needsTopup,
    text: `${b.primary || '可用'}${b.detail ? ` · ${b.detail}` : ''}`,
    planName: b.planName || b.plan,
    mode: b.mode,
    primary: b.primary,
    detail: b.detail,
    remainingUsd: typeof b.remainingUsd === 'number' ? b.remainingUsd : undefined,
    limitUsd: typeof b.limitUsd === 'number' ? b.limitUsd : undefined,
    usedUsd: typeof b.usedUsd === 'number' ? b.usedUsd : undefined,
    todayCost: typeof b.todayCost === 'number' ? b.todayCost : undefined,
    todayRequests: typeof b.todayRequests === 'number' ? b.todayRequests : undefined,
    totalCost: typeof b.totalCost === 'number' ? b.totalCost : undefined,
    cacheHitRate: typeof b.cacheHitRate === 'number' ? b.cacheHitRate : undefined,
    hasCacheStat: Boolean(b.hasCacheStat),
    unlimited: Boolean(b.unlimited),
    currency: b.currency || 'USD',
    checkedAt: formatTimeShort(),
  };
}

export function ProvidersPage() {
  const {
    state,
    setActiveTab,
    refreshState,
    openCcsKeyModal,
    openOfficialModal,
    openCloudAccountModal,
    openCostAuditModal,
    costAuditModal,
    pushToast,
  } = useApp();

  const [filter, setFilter] = useState<'all' | 'official' | 'keys'>(() => {
    const saved = readJsonPref<{ filter?: string }>('ohlao_pv_view_prefs_v1', {});
    return saved.filter === 'official' || saved.filter === 'keys' ? saved.filter : 'all';
  });
  const [cardLayout, setCardLayout] = useState<AccountCardLayout>(() => {
    const saved = readJsonPref<{ layout?: string }>('ohlao_pv_view_prefs_v1', {});
    if (saved.layout === 'compact' || saved.layout === 'list') return saved.layout;
    return 'grid';
  });
  const [search, setSearch] = useState('');
  const [busyId, setBusyId] = useState('');
  const [refreshingAll, setRefreshingAll] = useState(false);
  const [cloudAcct, setCloudAcct] = useState<AccountState | null>(null);
  const [extScan, setExtScan] = useState<ExternalToolsScanResp | null>(null);
  const [importingExt, setImportingExt] = useState(false);
  const [billingMap, setBillingMap] = useState<Record<string, ProviderBalanceEntry>>({});
  const [auditMap, setAuditMap] = useState<Record<string, AuditReport>>({});
  const [monitorMap, setMonitorMap] = useState<Record<string, IQMonitorEntry>>({});
  const [hiddenOfficialIds, setHiddenOfficialIds] = useState<Set<string>>(() => new Set());
  const [hiddenKeyIds, setHiddenKeyIds] = useState<Set<string>>(() => new Set());
  const [editingOfficialId, setEditingOfficialId] = useState('');
  const [editingOfficialLabel, setEditingOfficialLabel] = useState('');

  const searchRef = useRef<HTMLInputElement | null>(null);
  const autoFetchedRef = useRef<Set<string>>(new Set());
  const pendingDeletesRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map());

  useEffect(() => {
    writeJsonPref('ohlao_pv_view_prefs_v1', { filter, layout: cardLayout });
  }, [filter, cardLayout]);

  // 0ms billing cache hydration before silent background refresh
  useEffect(() => {
    let cancelled = false;
    void apiGet<{
      ok?: boolean;
      items?: Record<string, { cachedAt?: number; billing?: BillingResponse }>;
    }>('/api/billing/cache')
      .then((res) => {
        if (cancelled || !res?.ok || !res.items) return;
        setBillingMap((prev) => {
          const next = { ...prev };
          let changed = false;
          for (const [kid, item] of Object.entries(res.items ?? {})) {
            if (!item?.billing?.ok || next[kid]?.ok) continue;
            const entry = billingRespToEntry(item.billing);
            if (item.cachedAt) {
              entry.checkedAt = formatTimeShort(new Date(item.cachedAt * 1000));
            }
            next[kid] = entry;
            changed = true;
          }
          return changed ? next : prev;
        });
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey || e.key !== '/') return;
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName?.toUpperCase() ?? '';
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target?.isContentEditable) return;
      if (searchRef.current) {
        e.preventDefault();
        searchRef.current.focus();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  useEffect(() => {
    let cancelled = false;
    void apiGet<AccountState>('/api/account/state')
      .then((res) => {
        if (!cancelled) setCloudAcct(res);
      })
      .catch(() => {});
    void apiGet<ExternalToolsScanResp>('/api/accounts/external-tools')
      .then((res) => {
        if (!cancelled && res?.ok) setExtScan(res);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [state?.officialAccounts?.length, state?.keys?.length]);

  useEffect(() => {
    if (costAuditModal.open) return;
    let cancelled = false;
    void apiGet<CostAuditStateResponse>('/api/cost-audit/state')
      .then((res) => {
        if (cancelled) return;
        const aMap: Record<string, AuditReport> = {};
        for (const r of res.reports ?? []) {
          if (r.keyId && !aMap[r.keyId]) aMap[r.keyId] = r;
        }
        const mMap: Record<string, IQMonitorEntry> = {};
        for (const m of res.monitors ?? []) {
          if (m.keyId) mMap[m.keyId] = m;
        }
        setAuditMap(aMap);
        setMonitorMap(mMap);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [costAuditModal.open, state?.keys?.length]);

  useEffect(() => {
    const timers = pendingDeletesRef.current;
    return () => {
      timers.forEach((timer, key) => {
        clearTimeout(timer);
        const [kind, id] = key.split(':');
        const url = kind === 'off' ? '/api/official-accounts/delete' : '/api/key/delete';
        void apiPost(url, { id }, { keepalive: true }).catch(() => {});
      });
      timers.clear();
    };
  }, []);

  const officialAccounts = useMemo(() => {
    const q = search.trim().toLowerCase();
    const activeMap = state?.activeOfficialAccounts ?? {};
    return (state?.officialAccounts ?? [])
      .filter((a) => !hiddenOfficialIds.has(a.id))
      .filter((a) => {
        if (!q) return true;
        return `${a.email ?? ''} ${a.label ?? ''} ${a.plan ?? ''} ${a.platform}`.toLowerCase().includes(q);
      })
      .sort((a, b) => {
        const aAct = activeMap[a.platform] === a.id || Boolean(a.active);
        const bAct = activeMap[b.platform] === b.id || Boolean(b.active);
        if (aAct !== bAct) return aAct ? -1 : 1;
        return a.platform.localeCompare(b.platform);
      });
  }, [state?.officialAccounts, state?.activeOfficialAccounts, hiddenOfficialIds, search]);

  const apiKeys = useMemo(() => {
    const q = search.trim().toLowerCase();
    return (state?.keys ?? [])
      .filter((k) => !hiddenKeyIds.has(k.id))
      .filter((k) => {
        if (!q) return true;
        return `${k.label ?? ''} ${k.mask ?? ''} ${k.baseUrl ?? ''} ${k.groupName ?? ''} ${k.model ?? ''}`
          .toLowerCase()
          .includes(q);
      });
  }, [state?.keys, hiddenKeyIds, search]);

  // Auto-load balances for visible keys once
  useEffect(() => {
    const toFetch = apiKeys.filter((k) => !autoFetchedRef.current.has(k.id)).slice(0, 8);
    if (toFetch.length === 0) return;
    let cancelled = false;
    for (const k of toFetch) {
      autoFetchedRef.current.add(k.id);
      setBillingMap((prev) => ({
        ...prev,
        [k.id]: { ...(prev[k.id] ?? { ok: false, text: '' }), loading: true },
      }));
      void apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`)
        .then((res) => {
          if (cancelled) return;
          setBillingMap((prev) => ({ ...prev, [k.id]: billingRespToEntry(res) }));
        })
        .catch(() => {
          if (cancelled) return;
          setBillingMap((prev) => ({
            ...prev,
            [k.id]: { ok: false, text: '读取失败', checkedAt: formatTimeShort() },
          }));
        });
    }
    return () => {
      cancelled = true;
    };
  }, [apiKeys]);

  const isOfficialActive = (acc: OfficialAccount): boolean => {
    const activeId = state?.activeOfficialAccounts?.[acc.platform] || '';
    return activeId ? activeId === acc.id : Boolean(acc.active);
  };

  const handleRefreshAll = async () => {
    if (refreshingAll) return;
    setRefreshingAll(true);
    try {
      const tasks: Promise<unknown>[] = [];
      if (officialAccounts.length > 0) {
        tasks.push(apiPost('/api/official-accounts/quota', {}).catch(() => {}));
      }
      for (const k of apiKeys.slice(0, 8)) {
        tasks.push(
          apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`)
            .then((res) => {
              setBillingMap((prev) => ({ ...prev, [k.id]: billingRespToEntry(res) }));
            })
            .catch(() => {}),
        );
      }
      await Promise.allSettled(tasks);
      await refreshState();
      pushToast({ text: '已刷新全部额度与余额', tone: 'ok' });
    } finally {
      setRefreshingAll(false);
    }
  };

  const handleImportExternal = async () => {
    if (importingExt) return;
    setImportingExt(true);
    try {
      const res = await apiPost<{
        ok?: boolean;
        importedOfficial?: number;
        importedKeys?: number;
        totalNew?: number;
        error?: string;
      }>('/api/accounts/external-tools/import', {});
      if (!res?.ok) throw new Error(res?.error || '导入失败');
      await refreshState();
      setExtScan((prev) => (prev ? { ...prev, totalNew: res.totalNew ?? 0 } : prev));
      const parts: string[] = [];
      if (res.importedOfficial) parts.push(`${res.importedOfficial} 个官方账号`);
      if (res.importedKeys) parts.push(`${res.importedKeys} 个 API Key`);
      pushToast({
        text: parts.length > 0 ? `已导入 ${parts.join('、')}` : '无新增可导入账号',
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '导入失败', tone: 'err' });
    } finally {
      setImportingExt(false);
    }
  };

  const handleDismissExternal = async () => {
    if (importingExt) return;
    setImportingExt(true);
    try {
      const res = await apiPost<ExternalToolsScanResp>('/api/accounts/external-tools/dismiss', {});
      if (res?.ok) {
        setExtScan(res);
      } else {
        setExtScan((prev) => (prev ? { ...prev, totalNew: 0 } : prev));
      }
      pushToast({ text: '已忽略当前旧工具导入提醒', tone: 'default', durationMs: 2200 });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '操作失败', tone: 'err' });
    } finally {
      setImportingExt(false);
    }
  };

  const handleSwitchOfficial = async (acc: OfficialAccount) => {
    setBusyId(`sw:${acc.id}`);
    try {
      await apiPost('/api/official-accounts/switch', { id: acc.id, platform: acc.platform });
      await refreshState();
      pushToast({
        text: `已将 ${formatPlatformName(acc.platform)} 切至 ${acc.email || acc.label || '官方账号'}`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '切换失败', tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleLaunchOfficial = async (acc: OfficialAccount) => {
    setBusyId(`relaunch:${acc.id}`);
    try {
      if (acc.platform === 'antigravity') {
        await apiPost('/api/go', {});
        pushToast({ text: '正在启动 Antigravity', tone: 'ok' });
      } else {
        const res = await apiPost<{ message?: string; appName?: string }>('/api/platform/relaunch', {
          platform: acc.platform,
          preferDesktop: true,
        });
        pushToast({
          text: res?.message || `正在启动 ${res?.appName || formatPlatformName(acc.platform)}`,
          tone: 'ok',
        });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '启动失败', tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleRefreshOfficial = async (acc: OfficialAccount) => {
    setBusyId(`ref:${acc.id}`);
    try {
      await apiPost('/api/official-accounts/quota', { id: acc.id, platform: acc.platform });
      await refreshState();
      pushToast({ text: '已刷新账号额度', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '刷新失败', tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleSaveOfficialEdit = async (acc: OfficialAccount) => {
    try {
      await apiPost('/api/official-accounts/update', {
        id: acc.id,
        label: editingOfficialLabel.trim(),
      });
      setEditingOfficialId('');
      await refreshState();
      pushToast({ text: '已更新备注', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '保存失败', tone: 'err' });
    }
  };

  const handleUpdateOfficialPlan = async (acc: OfficialAccount, plan: string) => {
    try {
      await apiPost('/api/official-accounts/update', { id: acc.id, plan });
      await refreshState();
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '更新订阅等级失败', tone: 'err' });
    }
  };

  const handleDeleteOfficial = (acc: OfficialAccount) => {
    const key = `off:${acc.id}`;
    setHiddenOfficialIds((prev) => new Set(prev).add(acc.id));
    const timer = setTimeout(() => {
      pendingDeletesRef.current.delete(key);
      void apiPost('/api/official-accounts/delete', { id: acc.id })
        .then(() => refreshState())
        .catch(() => {
          setHiddenOfficialIds((prev) => {
            const next = new Set(prev);
            next.delete(acc.id);
            return next;
          });
        });
    }, 5000);
    pendingDeletesRef.current.set(key, timer);
    const wasActive = isOfficialActive(acc);
    pushToast({
      text: wasActive
        ? `已移出 ${acc.email || acc.label || '官方账号'}（仅移出管理库，不破坏客户端当前会话）`
        : `已移出 ${acc.email || acc.label || '官方账号'}`,
      tone: 'default',
      undoLabel: '撤销',
      onUndo: () => {
        clearTimeout(timer);
        pendingDeletesRef.current.delete(key);
        setHiddenOfficialIds((prev) => {
          const next = new Set(prev);
          next.delete(acc.id);
          return next;
        });
      },
    });
  };

  const handleCheckKeyBalance = async (k: KeyEntry) => {
    setBillingMap((prev) => ({
      ...prev,
      [k.id]: { ...(prev[k.id] ?? { ok: false, text: '' }), loading: true },
    }));
    try {
      const res = await apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`);
      setBillingMap((prev) => ({ ...prev, [k.id]: billingRespToEntry(res) }));
    } catch {
      setBillingMap((prev) => ({
        ...prev,
        [k.id]: { ok: false, text: '查询失败', checkedAt: formatTimeShort() },
      }));
    }
  };

  const handleDeleteKey = (k: KeyEntry) => {
    const key = `key:${k.id}`;
    setHiddenKeyIds((prev) => new Set(prev).add(k.id));
    const timer = setTimeout(() => {
      pendingDeletesRef.current.delete(key);
      void apiPost('/api/key/delete', { id: k.id })
        .then(() => refreshState())
        .catch(() => {
          setHiddenKeyIds((prev) => {
            const next = new Set(prev);
            next.delete(k.id);
            return next;
          });
        });
    }, 5000);
    pendingDeletesRef.current.set(key, timer);
    pushToast({
      text: `已删除 ${k.label || k.mask || 'API Key'}`,
      tone: 'default',
      undoLabel: '撤销',
      onUndo: () => {
        clearTimeout(timer);
        pendingDeletesRef.current.delete(key);
        setHiddenKeyIds((prev) => {
          const next = new Set(prev);
          next.delete(k.id);
          return next;
        });
      },
    });
  };

  const handleCopyEndpoint = () => {
    pushToast({ text: '已复制接口地址', tone: 'ok', durationMs: 1800 });
  };

  const installedClients = useMemo(
    () => (state?.platforms ?? []).filter((p) => p.installed || p.configured),
    [state?.platforms],
  );

  const handleAssignKeyToClient = async (k: KeyEntry, clientId: string) => {
    setBusyId(`assign:${k.id}`);
    try {
      if (!k.ownerPlatform) {
        await apiPost('/api/key/update', { id: k.id, ownerPlatform: clientId });
      }
      await apiPost('/api/platform/apply', { platform: clientId, keyId: k.id });
      await refreshState();
      const targetName =
        installedClients.find((p) => p.id === clientId)?.name || formatPlatformName(clientId);
      pushToast({
        text: `已将「${k.label || k.mask || 'API Key'}」应用到 ${targetName}`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '应用失败', tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleFocusOfficialCard = (accountId: string) => {
    const el = document.querySelector<HTMLElement>(`[data-official-card="${CSS.escape(accountId)}"]`);
    if (!el) return;
    el.scrollIntoView({ behavior: 'smooth', block: 'center' });
    el.classList.remove('is-highlight');
    void el.offsetWidth;
    el.classList.add('is-highlight');
    window.setTimeout(() => el.classList.remove('is-highlight'), 1150);
  };

  const recommendedOfficialIds = useMemo(() => {
    const out = new Set<string>();
    const byPlat = new Map<string, OfficialAccount[]>();
    for (const a of officialAccounts) {
      const list = byPlat.get(a.platform) ?? [];
      list.push(a);
      byPlat.set(a.platform, list);
    }
    const minPctOf = (acc: OfficialAccount): number | null => {
      const bs = acc.quota?.buckets ?? [];
      if (!bs.length) return null;
      let m: number | null = null;
      for (const b of bs) {
        if (typeof b.remainingPct === 'number') m = m == null ? b.remainingPct : Math.min(m, b.remainingPct);
      }
      return m;
    };
    byPlat.forEach((list) => {
      if (list.length < 2) return;
      const cur = list.find((a) => {
        const aid = state?.activeOfficialAccounts?.[a.platform] || '';
        return aid ? aid === a.id : Boolean(a.active);
      });
      if (!cur) return;
      const curMin = minPctOf(cur);
      if (curMin !== null && curMin >= 35) return;
      let best: { id: string; pct: number } | null = null;
      for (const cand of list) {
        if (cand.id === cur.id || cand.quota?.status === 'expired') continue;
        const p = minPctOf(cand);
        if (p !== null && p >= 50 && (!best || p > best.pct)) {
          best = { id: cand.id, pct: p };
        }
      }
      if (best) out.add(best.id);
    });
    return out;
  }, [officialAccounts, state?.activeOfficialAccounts]);

  const showOfficial = filter === 'all' || filter === 'official';
  const showKeys = filter === 'all' || filter === 'keys';
  const totalVisible = (showOfficial ? officialAccounts.length : 0) + (showKeys ? apiKeys.length : 0);

  const cardContainerClass =
    cardLayout === 'grid'
      ? 'ac-card-grid'
      : cardLayout === 'compact'
        ? 'ac-card-compact-grid'
        : 'ac-card-list';

  return (
    <main className="ohlao-inset-pane pv-pane" aria-label="供应商与账号">
      <div className="pv-container">
        <LocalTokenStrip client="all" onOpenDetail={() => setActiveTab('usage')} />

        {/* Porcelain Elevated Action Toolbar */}
        <header className="pv-header">
          <div className="pv-header-left">
            <h2 className="pv-title">供应商</h2>
            <UiTabs
              variant="segment"
              size="sm"
              hidePanels
              label="筛选账号类型"
              value={filter}
              onValueChange={(v) => setFilter(v as typeof filter)}
              items={[
                { value: 'all', label: '全部', badge: officialAccounts.length + apiKeys.length },
                { value: 'official', label: '官方订阅', badge: officialAccounts.length },
                { value: 'keys', label: 'API Key', badge: apiKeys.length },
              ]}
            />
          </div>

          <div className="pv-header-right">
            <div className="pv-search-wrap">
              <Search size={13.5} className="pv-search-ico" />
              <input
                ref={searchRef}
                type="search"
                className="pv-search-inp"
                placeholder="搜索账号或地址…"
                aria-label="搜索供应商或账号"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>

            <div className="pv-view-switch" role="group" aria-label="视图切换">
              <button
                type="button"
                className={`pv-view-btn${cardLayout === 'grid' ? ' active' : ''}`}
                title="详细卡片视图"
                aria-label="详细卡片视图"
                aria-pressed={cardLayout === 'grid'}
                onClick={() => setCardLayout('grid')}
              >
                <LayoutGrid size={14} />
              </button>
              <button
                type="button"
                className={`pv-view-btn${cardLayout === 'compact' ? ' active' : ''}`}
                title="紧凑多列视图"
                aria-label="紧凑多列视图"
                aria-pressed={cardLayout === 'compact'}
                onClick={() => setCardLayout('compact')}
              >
                <Rows3 size={14} />
              </button>
              <button
                type="button"
                className={`pv-view-btn${cardLayout === 'list' ? ' active' : ''}`}
                title="宽行列表视图"
                aria-label="宽行列表视图"
                aria-pressed={cardLayout === 'list'}
                onClick={() => setCardLayout('list')}
              >
                <List size={14} />
              </button>
            </div>

            <button
              type="button"
              className={`pv-cloud-pill${cloudAcct?.loggedIn ? ' is-on' : ''}`}
              title={
                cloudAcct?.loggedIn
                  ? `${cloudAcct.email || cloudAcct.username || '已登录云端'} (${cleanHost(cloudAcct.siteUrl)}) · 管理云端 Key`
                  : '登录云端账号管理 Key 与余额'
              }
              onClick={() => openCloudAccountModal('cloud')}
            >
              <Cloud size={13} />
              <span>
                {cloudAcct?.loggedIn
                  ? typeof cloudAcct.balance === 'number'
                    ? `$${cloudAcct.balance.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
                    : '云端已连'
                  : '云端登录'}
              </span>
            </button>
            <UiButton
              variant="outline"
              size="sm"
              loading={refreshingAll}
              onClick={() => void handleRefreshAll()}
            >
              {!refreshingAll && <RefreshCw size={13} />}
              <span>刷新</span>
            </UiButton>
            <UiDropdownMenu
              label="添加供应商或账号"
              items={
                [
                  { id: 'official', label: '添加官方订阅账号' },
                  { id: 'key', label: '添加 API Key' },
                  { id: 'cloud', label: '云端账号 / 建 Key' },
                  {
                    id: 'import',
                    label: `导入外部账号${(extScan?.totalNew ?? 0) > 0 ? ` (${extScan?.totalNew})` : ''}`,
                    disabled: importingExt,
                    separator: true,
                  },
                ] satisfies UiMenuItem[]
              }
              onSelect={(id) => {
                if (id === 'official') openOfficialModal('antigravity');
                else if (id === 'key') openCcsKeyModal({ mode: 'add' });
                else if (id === 'cloud') openCloudAccountModal('cloud');
                else if (id === 'import') void handleImportExternal();
              }}
              trigger={
                <UiButton variant="primary" size="sm">
                  <Plus size={13.5} />
                  <span>添加账号</span>
                  <ChevronDown size={12} />
                </UiButton>
              }
            />
          </div>
        </header>

        {/* External Tool Import Banner (only when unimported & non-dismissed items exist) */}
        {(extScan?.totalNew ?? 0) > 0 && (
          <div className="pv-banner">
            <span className="pv-banner-text">
              检测到 Cockpit / CC-Switch 中有 {extScan?.totalNew} 个可导入账号
            </span>
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
              <UiButton
                variant="ghost"
                size="sm"
                disabled={importingExt}
                onClick={() => void handleDismissExternal()}
              >
                不再提醒
              </UiButton>
              <UiButton
                variant="outline"
                size="sm"
                loading={importingExt}
                onClick={() => void handleImportExternal()}
              >
                一键导入
              </UiButton>
            </div>
          </div>
        )}

        {/* Empty State */}
        {totalVisible === 0 && (
          <UiEmptyState title={search ? `未找到包含「${search}」的账号` : '还没有添加供应商或账号'}>
            <div style={{ display: 'inline-flex', gap: 8 }}>
              <UiButton variant="primary" size="sm" onClick={() => openOfficialModal('antigravity')}>
                添加官方账号
              </UiButton>
              <UiButton variant="outline" size="sm" onClick={() => openCcsKeyModal({ mode: 'add' })}>
                添加 API Key
              </UiButton>
            </div>
          </UiEmptyState>
        )}

        {/* Official Subscription Accounts */}
        {showOfficial && officialAccounts.length > 0 && (
          <section className="pv-section" aria-label="官方订阅">
            <div className="pv-sec-head">
              <span className="pv-sec-title">官方订阅</span>
              <span className="pv-sec-count">{officialAccounts.length}</span>
            </div>
            <QuotaOverviewPanel
              accounts={officialAccounts}
              activeIds={new Set(officialAccounts.filter((acc) => isOfficialActive(acc)).map((acc) => acc.id))}
              onSelectAccount={handleFocusOfficialCard}
            />
            <div className={cardContainerClass}>
              {officialAccounts.map((acc) => (
                <OfficialAccountCard
                  key={acc.id}
                  account={acc}
                  active={isOfficialActive(acc)}
                  recommended={recommendedOfficialIds.has(acc.id)}
                  layout={cardLayout}
                  showPlatformBadge
                  isEditing={editingOfficialId === acc.id}
                  editingLabel={editingOfficialLabel}
                  switching={busyId === `sw:${acc.id}`}
                  refreshing={busyId === `ref:${acc.id}`}
                  relaunching={busyId === `relaunch:${acc.id}`}
                  onEditingLabelChange={setEditingOfficialLabel}
                  onStartEdit={() => {
                    setEditingOfficialId(acc.id);
                    setEditingOfficialLabel(acc.label || '');
                  }}
                  onSaveEdit={() => void handleSaveOfficialEdit(acc)}
                  onCancelEdit={() => setEditingOfficialId('')}
                  onSwitch={() => void handleSwitchOfficial(acc)}
                  onRelaunch={() => void handleLaunchOfficial(acc)}
                  onUpdatePlan={(plan) => void handleUpdateOfficialPlan(acc, plan)}
                  onRefresh={() => void handleRefreshOfficial(acc)}
                  onReauth={() =>
                    openOfficialModal(acc.platform, { accountId: acc.id, email: acc.email })
                  }
                  onDelete={() => handleDeleteOfficial(acc)}
                />
              ))}
            </div>
          </section>
        )}

        {/* API Keys */}
        {showKeys && apiKeys.length > 0 && (
          <section className="pv-section" aria-label="API Key">
            <div className="pv-sec-head">
              <span className="pv-sec-title">API Key</span>
              <span className="pv-sec-count">{apiKeys.length}</span>
            </div>
            <div className={cardContainerClass}>
              {apiKeys.map((k) => (
                <ProviderKeyCard
                  key={k.id}
                  entry={k}
                  active={false}
                  layout={cardLayout}
                  showPlatformBadge
                  showActivate={false}
                  assignClients={installedClients.map((p) => ({ id: p.id, name: p.name }))}
                  applying={busyId === `assign:${k.id}`}
                  onAssignToClient={(clientId) => void handleAssignKeyToClient(k, clientId)}
                  fallbackEndpoint={state?.endpoint}
                  balance={billingMap[k.id]}
                  audit={auditMap[k.id]}
                  iqMonitor={monitorMap[k.id]}
                  checkingBalance={Boolean(billingMap[k.id]?.loading)}
                  onCheckBalance={() => void handleCheckKeyBalance(k)}
                  onOpenAudit={() => openCostAuditModal({ keyId: k.id })}
                  onEdit={() => openCcsKeyModal({ mode: 'edit', keyId: k.id })}
                  onDelete={() => handleDeleteKey(k)}
                  onCopyEndpoint={() => handleCopyEndpoint()}
                />
              ))}
            </div>
          </section>
        )}
      </div>
    </main>
  );
}
