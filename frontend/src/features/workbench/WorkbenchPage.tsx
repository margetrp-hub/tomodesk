import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  ArrowLeft,
  Check,
  ChevronDown,
  Cloud,
  Copy,
  Download,
  ExternalLink,
  FolderOpen,
  KeyRound,
  LayoutGrid,
  List,
  Loader2,
  MoreHorizontal,
  Play,
  Plus,
  RefreshCw,
  Rows3,
  Search,
  UserCheck,
  Wrench,
  Zap,
} from 'lucide-react';
import { UiButton, UiEmptyState } from '@ai-design-system/react/core';
import {
  UiDropdownMenu,
  UiPopover,
  UiSelect,
  UiTabs,
  type UiMenuItem,
  type UiOption,
} from '@ai-design-system/react/primitives';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import {
  formatPlatformName,
  formatTimeShort,
  OfficialAccountCard,
  OfficialNativeCard,
  ProviderKeyCard,
  resolveProtocolLabel,
  type AccountCardLayout,
  type ProviderBalanceEntry,
} from '@/shared/ui/AccountCards';
import { LocalTokenStrip } from '@/shared/ui/LocalTokenStrip';
import {
  ClientZoneMcpPanel,
  ClientZoneRulesPanel,
} from './zone/ClientZonePanels';
import { SwitchClientModal } from './SwitchClientModal';
import { LaunchPreviewModal } from './LaunchPreviewModal';
import { apiGet, apiPost, cleanHost, openExternalUrl } from '@/lib/api';
import { loadSavedOrder, moveIdBefore, saveOrder } from '@/lib/mcpFriendly';
import { getClientCapabilities, sortPlatformsByTier } from '@/lib/platformOrder';
import { readJsonPref, writeJsonPref } from '@/lib/uiPrefsSync';
import { useApp } from '@/store/AppContext';
import type {
  AuditReport,
  BillingResponse,
  CostAuditStateResponse,
  IQMonitorEntry,
  KeyEntry,
  OfficialAccount,
  PlatformInfo,
} from '@/shared/types';
import './zone/ClientZone.css';
import './WorkbenchPage.css';

const OFFICIAL_MULTI_PLATFORMS = new Set(['antigravity', 'codex', 'claude', 'gemini']);

function normGroup(v?: string): string {
  return String(v ?? '').trim().toLowerCase();
}

function formatGroupBadge(p: PlatformInfo): string {
  const g = normGroup(p.requiredGroup);
  if (g === 'multi') return '多协议';
  const lbl = String(p.requiredGroupLabel ?? '').trim();
  if (lbl) return lbl.replace(/分组$/, '组');
  if (!g) return '';
  return `${g.charAt(0).toUpperCase()}${g.slice(1)} 组`;
}

function isOfficialSiteUrl(
  baseUrl: string | undefined,
  officialSites?: string[],
  endpoints?: string[],
  customSites?: string[],
): boolean {
  const norm = (s: string) => s.trim().replace(/\/+$/, '').toLowerCase();
  const nu = norm(baseUrl ?? '');
  if (!nu) return true;
  const customSet = new Set((customSites ?? []).map(norm));
  if (customSet.has(nu)) return false;
  return (officialSites ?? []).some((x) => norm(x) === nu) || (endpoints ?? []).some((x) => norm(x) === nu);
}

function matchKeyForPlat(p: PlatformInfo, keys: KeyEntry[]): { key: KeyEntry | null; conflict: boolean } {
  const req = normGroup(p.requiredGroup);
  if (p.keyId) {
    const exp = keys.find((k) => k.id === p.keyId);
    if (exp) {
      const kg = normGroup(exp.groupPlatform);
      const conflict = Boolean(kg && req && req !== 'multi' && kg !== req);
      return { key: exp, conflict };
    }
  }
  if (req && req !== 'multi') {
    const auto = keys.find((k) => normGroup(k.groupPlatform) === req);
    if (auto) return { key: auto, conflict: false };
  }
  return { key: null, conflict: false };
}

function billingRespToEntry(b: BillingResponse): ProviderBalanceEntry {
  if (!b.ok) {
    return {
      ok: false,
      text: b.error || '查询失败',
      checkedAt: formatTimeShort(),
    };
  }
  const txt = `${b.primary || '可用'}${b.detail ? ` · ${b.detail}` : ''}`;
  return {
    ok: true,
    needsTopup: b.needsTopup,
    text: txt,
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

const KEY_ORDER_STORAGE = 'ohlao_key_custom_order';
const WB_VIEW_PREFS_STORAGE = 'ohlao_wb_view_prefs_v1';
type CredSortMode = 'active' | 'balance' | 'name' | 'custom';

interface ExternalToolSourceSummary {
  id: string;
  name: string;
  dir: string;
  officialCount: number;
  keyCount: number;
  newCount: number;
  platforms?: Record<string, number>;
  items?: Array<{
    kind: string;
    source: string;
    platform: string;
    label: string;
    email?: string;
    plan?: string;
    siteHost?: string;
    alreadyImported?: boolean;
    dismissed?: boolean;
  }>;
}

interface ExternalToolsScanResponse {
  ok?: boolean;
  sources?: ExternalToolSourceSummary[];
  totalFound?: number;
  totalNew?: number;
}

export function WorkbenchPage() {
  const {
    state,
    selectedPlatform,
    platformOrder,
    openAgentHome,
    openClientZone,
    setActiveTab,
    refreshState,
    openCcsKeyModal,
    openOfficialModal,
    openCostAuditModal,
    costAuditModal,
    openCloudAccountModal,
    setInstallAppsOpen,
    pushToast,
    appendLog,
  } = useApp();

  const [searchQuery, setSearchQuery] = useState('');
  const [zoneTab, setZoneTab] = useState<'keys' | 'mcp' | 'rules'>('keys');
  const [credTypeFilter, setCredTypeFilter] = useState<'all' | 'official' | 'keys'>('all');
  const [providerLayout, setProviderLayout] = useState<AccountCardLayout>(() => {
    const saved = readJsonPref<{ layout?: string }>(WB_VIEW_PREFS_STORAGE, {});
    if (saved.layout === 'list' || saved.layout === 'compact') return saved.layout;
    return 'grid';
  });
  const [protoFilter, setProtoFilter] = useState<string>('all');
  const [credSort, setCredSort] = useState<CredSortMode>(() => {
    const saved = readJsonPref<{ sort?: string }>(WB_VIEW_PREFS_STORAGE, {});
    if (saved.sort === 'active' || saved.sort === 'balance' || saved.sort === 'name' || saved.sort === 'custom') {
      return saved.sort;
    }
    return loadSavedOrder(KEY_ORDER_STORAGE).length > 0 ? 'custom' : 'active';
  });
  const [keyOrder, setKeyOrder] = useState<string[]>(() => loadSavedOrder(KEY_ORDER_STORAGE));
  const [dragKeyId, setDragKeyId] = useState<string>('');
  const [dragOverKeyId, setDragOverKeyId] = useState<string>('');
  const [busyId, setBusyId] = useState<string>('');
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<{ platId: string; ok: boolean; ms?: number } | null>(null);
  const [syncingAll, setSyncingAll] = useState(false);
  const [batchCheckingBal, setBatchCheckingBal] = useState(false);
  const [billingMap, setBillingMap] = useState<Record<string, ProviderBalanceEntry>>({});
  const [auditMap, setAuditMap] = useState<Record<string, AuditReport>>({});
  const [monitorMap, setMonitorMap] = useState<Record<string, IQMonitorEntry>>({});
  const [hiddenKeyIds, setHiddenKeyIds] = useState<Set<string>>(() => new Set());
  const [hiddenOfficialIds, setHiddenOfficialIds] = useState<Set<string>>(() => new Set());
  const [editingOfficialId, setEditingOfficialId] = useState<string>('');
  const [editingOfficialLabel, setEditingOfficialLabel] = useState<string>('');
  const [externalTools, setExternalTools] = useState<ExternalToolsScanResponse | null>(null);
  const [importingExternal, setImportingExternal] = useState<'none' | 'all' | 'plat'>('none');
  const [switchModalAcc, setSwitchModalAcc] = useState<OfficialAccount | null>(null);
  const [launchPreviewKey, setLaunchPreviewKey] = useState<KeyEntry | null>(null);
  const [switchProgress, setSwitchProgress] = useState<{
    title: string;
    step: string;
    pct: number;
    status: 'running' | 'done' | 'err';
  } | null>(null);
  const switchTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const autoFetchedKeysRef = useRef<Set<string>>(new Set());
  const pendingOfficialDeletesRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map());

  const beginSwitchProgress = (title: string, step: string, pct = 24) => {
    if (switchTimerRef.current) {
      clearTimeout(switchTimerRef.current);
      switchTimerRef.current = null;
    }
    setSwitchProgress({ title, step, pct, status: 'running' });
  };

  const finishSwitchProgress = (title: string, step: string, status: 'done' | 'err') => {
    setSwitchProgress({ title, step, pct: 100, status });
    if (switchTimerRef.current) clearTimeout(switchTimerRef.current);
    switchTimerRef.current = setTimeout(
      () => {
        setSwitchProgress(null);
        switchTimerRef.current = null;
      },
      status === 'done' ? 1100 : 2400,
    );
  };

  useEffect(() => {
    writeJsonPref(WB_VIEW_PREFS_STORAGE, { layout: providerLayout, sort: credSort });
  }, [providerLayout, credSort]);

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

  const loadExternalTools = async () => {
    try {
      const res = await apiGet<ExternalToolsScanResponse>('/api/accounts/external-tools');
      if (res?.ok) setExternalTools(res);
    } catch {
      // non-blocking
    }
  };

  useEffect(() => {
    void loadExternalTools();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [state?.officialAccounts?.length, state?.keys?.length]);

  const handleImportExternalTools = async (platformOnly?: string) => {
    const mode = platformOnly ? 'plat' : 'all';
    setImportingExternal(mode);
    try {
      const res = await apiPost<{
        ok?: boolean;
        importedOfficial?: number;
        importedKeys?: number;
        skipped?: number;
        sources?: ExternalToolSourceSummary[];
        totalNew?: number;
        error?: string;
      }>('/api/accounts/external-tools/import', platformOnly ? { platform: platformOnly } : {});
      if (!res?.ok) throw new Error(res?.error || '导入失败');
      await refreshState();
      setExternalTools({
        ok: true,
        sources: res.sources ?? [],
        totalNew: res.totalNew ?? 0,
      });
      const total = (res.importedOfficial ?? 0) + (res.importedKeys ?? 0);
      if (total > 0) {
        const parts: string[] = [];
        if (res.importedOfficial) parts.push(`${res.importedOfficial} 个官方账号`);
        if (res.importedKeys) parts.push(`${res.importedKeys} 个 API Key`);
        pushToast({ text: `已迁移导入 ${parts.join('、')}`, tone: 'ok' });
        if ((res.importedOfficial ?? 0) > 0) {
          void apiPost('/api/official-accounts/quota', platformOnly ? { platform: platformOnly } : {})
            .then(() => refreshState())
            .catch(() => {});
        }
      } else {
        pushToast({ text: '本机旧工具配置已全部同步，无新增项', tone: 'ok' });
      }
    } catch (err) {
      pushToast({
        text: `导入旧工具配置失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setImportingExternal('none');
    }
  };

  const handleDismissExternalTools = async () => {
    setImportingExternal('all');
    try {
      const res = await apiPost<ExternalToolsScanResponse>('/api/accounts/external-tools/dismiss', {});
      if (res?.ok) {
        setExternalTools(res);
      } else {
        setExternalTools((prev) => (prev ? { ...prev, totalNew: 0 } : prev));
      }
      pushToast({ text: '已忽略旧工具导入提醒（随时可在设置→备份还原中恢复扫描）', tone: 'default' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '忽略失败', tone: 'err' });
    } finally {
      setImportingExternal('none');
    }
  };

  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const pendingDeletesRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map());

  // `/` shortcut focuses search bar when on Workbench
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey || e.key !== '/') return;
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName?.toUpperCase() ?? '';
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target?.isContentEditable) return;
      if (searchInputRef.current) {
        e.preventDefault();
        searchInputRef.current.focus();
        searchInputRef.current.select();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  // Flush any pending soft deletes on unmount
  useEffect(() => {
    const timers = pendingDeletesRef.current;
    return () => {
      timers.forEach((timer, id) => {
        clearTimeout(timer);
        void apiPost('/api/key/delete', { id }, { keepalive: true }).catch(() => {});
      });
      timers.clear();
    };
  }, []);

  const keys = useMemo(
    () => (state?.keys ?? []).filter((k) => !hiddenKeyIds.has(k.id)),
    [state?.keys, hiddenKeyIds],
  );

  const sortedPlatforms = useMemo(
    () => sortPlatformsByTier(state?.platforms ?? [], platformOrder),
    [state?.platforms, platformOrder],
  );

  const installedPlats = useMemo(
    () => sortedPlatforms.primary.filter((p) => p.installed || p.configured),
    [sortedPlatforms.primary],
  );

  const activePlat = useMemo(
    () =>
      sortedPlatforms.all.find((p) => p.id === selectedPlatform) ??
      sortedPlatforms.primary[0] ??
      sortedPlatforms.all[0] ??
      null,
    [sortedPlatforms, selectedPlatform],
  );

  const activeCaps = useMemo(
    () => getClientCapabilities(activePlat?.id ?? ''),
    [activePlat?.id],
  );

  const officialAccountsForPlat = useMemo(() => {
    if (!activePlat || !OFFICIAL_MULTI_PLATFORMS.has(activePlat.id)) return [] as OfficialAccount[];
    const q = searchQuery.trim().toLowerCase();
    const activeMap = state?.activeOfficialAccounts ?? {};
    return (state?.officialAccounts ?? [])
      .filter((a) => a.platform === activePlat.id && !hiddenOfficialIds.has(a.id))
      .filter((a) => {
        if (!q) return true;
        return `${a.email ?? ''} ${a.label ?? ''} ${a.plan ?? ''}`.toLowerCase().includes(q);
      })
      .sort((a, b) => {
        const aAct = activeMap[a.platform] === a.id || Boolean(a.active);
        const bAct = activeMap[b.platform] === b.id || Boolean(b.active);
        return aAct === bAct ? 0 : aAct ? -1 : 1;
      });
  }, [activePlat, state?.officialAccounts, state?.activeOfficialAccounts, hiddenOfficialIds, searchQuery]);

  const uncapturedLiveForPlat = useMemo(() => {
    if (!activePlat || !OFFICIAL_MULTI_PLATFORMS.has(activePlat.id)) return null;
    const lv = state?.officialLive?.[activePlat.id];
    if (!lv || lv.dismissed || !(lv.loggedIn || lv.email || lv.accountUid)) return null;
    const saved =
      Boolean(lv.captured) ||
      (state?.officialAccounts ?? []).some(
        (a) =>
          a.platform === activePlat.id &&
          ((lv.accountUid && a.accountUid && a.accountUid === lv.accountUid) ||
            (lv.email && a.email && a.email.toLowerCase() === lv.email.toLowerCase())),
      );
    return saved ? null : lv;
  }, [activePlat, state?.officialLive, state?.officialAccounts]);

  const isOfficialAccActive = (acc: OfficialAccount): boolean => {
    if (!activePlat || activePlat.mode !== 'official') return false;
    const activeId = state?.activeOfficialAccounts?.[acc.platform] || activePlat.activeOfficialAccountId || '';
    return activeId ? activeId === acc.id : Boolean(acc.active);
  };

  const recommendedOfficialId = useMemo(() => {
    if (officialAccountsForPlat.length < 2) return '';
    const minPctOf = (acc: OfficialAccount): number | null => {
      const bs = acc.quota?.buckets ?? [];
      if (!bs.length) return null;
      let m: number | null = null;
      for (const b of bs) {
        if (typeof b.remainingPct === 'number') m = m == null ? b.remainingPct : Math.min(m, b.remainingPct);
      }
      return m;
    };
    const cur = officialAccountsForPlat.find((a) => isOfficialAccActive(a));
    if (!cur) return '';
    const curMin = minPctOf(cur);
    if (curMin !== null && curMin >= 35) return '';
    let best: { id: string; pct: number } | null = null;
    for (const cand of officialAccountsForPlat) {
      if (cand.id === cur.id || cand.quota?.status === 'expired') continue;
      const p = minPctOf(cand);
      if (p !== null && p >= 50 && (!best || p > best.pct)) {
        best = { id: cand.id, pct: p };
      }
    }
    return best?.id ?? '';
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [officialAccountsForPlat, activePlat?.id, activePlat?.mode, state?.activeOfficialAccounts]);

  const zoneTabItems = useMemo(() => [{ id: 'keys' as const, label: '账号' }], []);

  const lastPlatIdRef = useRef<string>('');
  useEffect(() => {
    const pid = activePlat?.id ?? '';
    if (pid && pid !== lastPlatIdRef.current) {
      lastPlatIdRef.current = pid;
      setProtoFilter('all');
      setCredTypeFilter('all');
      setZoneTab('keys');
      return;
    }
    if (!zoneTabItems.some((t) => t.id === zoneTab)) {
      setZoneTab('keys');
    }
  }, [activePlat?.id, zoneTabItems, zoneTab]);

  const handleConfigDirAction = async (plat: PlatformInfo, action: 'pick' | 'reset') => {
    setBusyId(`cfgdir:${plat.id}:${action}`);
    try {
      const res = await apiPost<{ ok?: boolean; cancelled?: boolean; dir?: string; error?: string }>(
        '/api/platform/config-dir',
        { platform: plat.id, action },
      );
      if (res.cancelled) return;
      await refreshState();
      pushToast({
        text:
          action === 'reset'
            ? `已恢复 ${plat.name} 自动扫描路径并重新识别`
            : `已将 ${plat.name} 配置目录设为 ${res.dir || ''} 并重新扫描`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: `路径更新失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const matchedSyncCount = useMemo(() => {
    let count = 0;
    for (const p of installedPlats) {
      if (p.mode === 'official') continue;
      const m = matchKeyForPlat(p, keys);
      if (m.key && !m.conflict) count += 1;
    }
    return count;
  }, [installedPlats, keys]);

  const handleSyncInstalled = async () => {
    if (syncingAll) return;
    if (keys.length === 0) {
      openCcsKeyModal({ mode: 'add', platformId: activePlat?.id });
      return;
    }
    setSyncingAll(true);
    try {
      const res = await apiPost<{
        ok?: boolean;
        applied?: string[];
        missingGroup?: Array<{ name?: string; platform?: string }>;
        failed?: string[];
        error?: string;
      }>('/api/platform/apply-installed', {});
      const applied = res.applied?.length ?? 0;
      const failed = res.failed?.length ?? 0;
      const summary =
        applied > 0
          ? `已按分组同步 ${applied} 端${failed > 0 ? `，失败 ${failed} 项` : ''}`
          : res.error || '已检查全部已安装软件';
      appendLog(`[一键同步] ${summary}`, failed > 0 ? 'err' : 'ok');
      pushToast({ text: summary, tone: failed > 0 ? 'warn' : 'ok' });
      await refreshState();
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      pushToast({ text: `同步失败：${msg}`, tone: 'err' });
    } finally {
      setSyncingAll(false);
    }
  };

  const handleRelaunchClient = async (p: PlatformInfo, quiet = false): Promise<string> => {
    setBusyId(`relaunch:${p.id}`);
    try {
      const res = await apiPost<{ ok?: boolean; message?: string; appName?: string; error?: string }>(
        '/api/platform/relaunch',
        { platform: p.id, preferDesktop: true },
      );
      const msg = res.message || `已重开 ${res.appName || p.name}`;
      if (!quiet) {
        pushToast({ text: msg, tone: 'ok', durationMs: 2600 });
      }
      return msg;
    } catch (err) {
      const errMsg = err instanceof Error ? err.message : String(err);
      if (!quiet) {
        pushToast({ text: `重开失败：${errMsg}`, tone: 'warn' });
      }
      return '';
    } finally {
      setBusyId('');
    }
  };

  const handleActivateOfficial = async (p: PlatformInfo) => {
    setBusyId('official');
    const progTitle = `${p.name} · 切回官方账号`;
    beginSwitchProgress(progTitle, '正在恢复官方原生配置…', 32);
    try {
      if (p.id === 'antigravity') {
        await apiPost('/api/mode', { mode: 'official' });
      } else {
        await apiPost('/api/platform/restore', { platform: p.id, sync: true });
      }
      setSwitchProgress({ title: progTitle, step: '正在同步应用状态…', pct: 68, status: 'running' });
      await refreshState();
      if (p.installed || p.id === 'antigravity') {
        setSwitchProgress({ title: progTitle, step: `正在平滑重载 ${p.name}…`, pct: 88, status: 'running' });
        const relaunchMsg = await handleRelaunchClient(p, true);
        finishSwitchProgress(
          progTitle,
          relaunchMsg || `${p.name} 已无损切回官方账号`,
          'done',
        );
      } else {
        finishSwitchProgress(progTitle, `${p.name} 已无损切回官方账号`, 'done');
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      finishSwitchProgress(progTitle, `切换失败：${msg}`, 'err');
    } finally {
      setBusyId('');
    }
  };

  const handleApplyKey = async (p: PlatformInfo, k: KeyEntry, opts?: { relaunch?: boolean }) => {
    setBusyId(k.id);
    const keyName =
      (k.label && k.label !== '未命名 API Key' ? k.label : '') ||
      cleanHost(k.baseUrl) ||
      k.mask;
    const progTitle = `${p.name} → ${keyName}`;
    beginSwitchProgress(progTitle, '正在写入线路配置…', 30);
    try {
      if (p.id === 'antigravity') {
        await apiPost('/api/mode', { mode: 'gateway' });
        await apiPost('/api/platform/bind-key', { platform: 'antigravity', keyId: k.id });
      } else {
        const payload: Record<string, unknown> = { platform: p.id, keyId: k.id, sync: true };
        if (p.id === 'magpie') {
          payload.magpieMode = 'deeplink';
          payload.includeKey = true;
        }
        await apiPost('/api/platform/apply', payload);
      }
      setSwitchProgress({ title: progTitle, step: '正在刷新卡片状态…', pct: 68, status: 'running' });
      await refreshState();
      const wantRelaunch =
        opts?.relaunch !== undefined ? opts.relaunch : Boolean(p.installed || p.id === 'antigravity');
      if (wantRelaunch) {
        setSwitchProgress({ title: progTitle, step: `正在平滑重载 ${p.name}…`, pct: 88, status: 'running' });
        const relaunchMsg = await handleRelaunchClient(p, true);
        finishSwitchProgress(
          progTitle,
          relaunchMsg || `已切换至「${keyName}」`,
          'done',
        );
      } else {
        finishSwitchProgress(progTitle, `已切换至「${keyName}」`, 'done');
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      finishSwitchProgress(progTitle, `启用失败：${msg}`, 'err');
    } finally {
      setBusyId('');
    }
  };

  const handleCheckBalance = async (k: KeyEntry) => {
    setBusyId(`bal:${k.id}`);
    setBillingMap((prev) => ({
      ...prev,
      [k.id]: { ...(prev[k.id] ?? { ok: false, text: '' }), loading: true },
    }));
    try {
      const b = await apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`);
      setBillingMap((prev) => ({
        ...prev,
        [k.id]: billingRespToEntry(b),
      }));
    } catch (err) {
      setBillingMap((prev) => ({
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

  const handleBatchRefreshAll = async (plat: PlatformInfo, list: Array<{ k: KeyEntry }>) => {
    if (batchCheckingBal) return;
    setBatchCheckingBal(true);
    try {
      const tasks: Promise<unknown>[] = [];
      if (OFFICIAL_MULTI_PLATFORMS.has(plat.id) && officialAccountsForPlat.length > 0) {
        tasks.push(
          apiPost('/api/official-accounts/quota', { platform: plat.id })
            .then(() => refreshState())
            .catch(() => {}),
        );
      }
      for (const { k } of list.slice(0, 12)) {
        autoFetchedKeysRef.current.add(k.id);
        setBillingMap((prev) => ({
          ...prev,
          [k.id]: { ...(prev[k.id] ?? { ok: false, text: '' }), loading: true },
        }));
        tasks.push(
          apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`)
            .then((b) => {
              setBillingMap((prev) => ({
                ...prev,
                [k.id]: billingRespToEntry(b),
              }));
            })
            .catch((err) => {
              setBillingMap((prev) => ({
                ...prev,
                [k.id]: {
                  ok: false,
                  text: err instanceof Error ? err.message : '查询失败',
                  checkedAt: formatTimeShort(),
                },
              }));
            }),
        );
      }
      await Promise.all(tasks);
      pushToast({ text: `已刷新 ${plat.name} 账号额度与余额`, tone: 'ok' });
    } finally {
      setBatchCheckingBal(false);
    }
  };

  const handleCaptureLiveOfficial = async (platformId: string) => {
    setBusyId(`cap:${platformId}`);
    try {
      const res = await apiPost<{ ok?: boolean; id?: string; account?: { id?: string } }>(
        '/api/official-accounts/capture',
        { platform: platformId, label: '' },
      );
      const newId = res.id || res.account?.id || '';
      await refreshState();
      pushToast({ text: `已入库 ${formatPlatformName(platformId)} 官方账号`, tone: 'ok' });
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

  const handleSwitchOfficialAcc = async (
    acc: OfficialAccount,
    opts?: { relaunch?: boolean; targetPlatform?: string },
  ) => {
    setBusyId(`sw:${acc.id}`);
    const accName = acc.label || acc.email || formatPlatformName(acc.platform);
    const progTitle = `${formatPlatformName(acc.platform)} → ${accName}`;
    beginSwitchProgress(progTitle, '正在切换官方账号凭据…', 30);
    try {
      const wantRelaunch =
        opts?.relaunch !== undefined
          ? opts.relaunch
          : Boolean(activePlat?.installed || acc.platform === 'antigravity');
      const res = await apiPost<{ ok?: boolean; message?: string }>('/api/official-accounts/switch', {
        platform: acc.platform,
        id: acc.id,
        relaunch: acc.platform === 'antigravity' && wantRelaunch,
      });
      setSwitchProgress({ title: progTitle, step: '正在同步应用状态…', pct: 68, status: 'running' });
      await refreshState();
      if (wantRelaunch && acc.platform !== 'antigravity' && activePlat) {
        setSwitchProgress({ title: progTitle, step: `正在平滑重载 ${activePlat.name}…`, pct: 88, status: 'running' });
        const relaunchMsg = await handleRelaunchClient(activePlat, true);
        finishSwitchProgress(progTitle, relaunchMsg || res.message || `已切至「${accName}」`, 'done');
      } else {
        finishSwitchProgress(progTitle, res.message || `已切至官方账号「${accName}」`, 'done');
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      finishSwitchProgress(progTitle, `切号失败：${msg}`, 'err');
    } finally {
      setBusyId('');
    }
  };

  const handleRefreshOneOfficial = async (acc: OfficialAccount) => {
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

  const handleSaveOfficialRename = async (acc: OfficialAccount) => {
    const nextLbl = editingOfficialLabel.trim();
    setEditingOfficialId('');
    if (!nextLbl || nextLbl === (acc.label || acc.email)) return;
    try {
      await apiPost('/api/official-accounts/update', { id: acc.id, label: nextLbl });
      await refreshState();
      pushToast({ text: '已更新账号备注', tone: 'ok', durationMs: 2200 });
    } catch (err) {
      pushToast({ text: `更新失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleUpdateOfficialPlan = async (acc: OfficialAccount, plan: string) => {
    try {
      await apiPost('/api/official-accounts/update', { id: acc.id, plan });
      await refreshState();
      pushToast({
        text: plan ? `已标注「${acc.email || acc.label}」为 ${plan.toUpperCase()} 套餐` : '已清空手动套餐标注',
        tone: 'ok',
        durationMs: 2200,
      });
    } catch (err) {
      pushToast({ text: `更新套餐失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleSoftDeleteOfficial = (acc: OfficialAccount) => {
    if (pendingOfficialDeletesRef.current.has(acc.id)) return;
    setHiddenOfficialIds((prev) => {
      const next = new Set(prev);
      next.add(acc.id);
      return next;
    });
    const timer = setTimeout(() => {
      pendingOfficialDeletesRef.current.delete(acc.id);
      void apiPost('/api/official-accounts/delete', { id: acc.id })
        .then(() => refreshState())
        .finally(() => {
          setHiddenOfficialIds((prev) => {
            const next = new Set(prev);
            next.delete(acc.id);
            return next;
          });
        });
    }, 5000);
    pendingOfficialDeletesRef.current.set(acc.id, timer);
    const wasActive = isOfficialAccActive(acc);
    pushToast({
      text: wasActive
        ? `已移出「${acc.label || acc.email}」（仅移出管理库，不破坏客户端当前会话）`
        : `已移出官方账号「${acc.label || acc.email}」`,
      durationMs: 5000,
      undoLabel: '撤销',
      onUndo: () => {
        const t = pendingOfficialDeletesRef.current.get(acc.id);
        if (t) {
          clearTimeout(t);
          pendingOfficialDeletesRef.current.delete(acc.id);
        }
        setHiddenOfficialIds((prev) => {
          const next = new Set(prev);
          next.delete(acc.id);
          return next;
        });
        pushToast({ text: `已恢复「${acc.label || acc.email}」`, tone: 'ok', durationMs: 2200 });
      },
    });
  };

  const handleSoftDeleteKey = (k: KeyEntry) => {
    if (pendingDeletesRef.current.has(k.id)) return;
    setHiddenKeyIds((prev) => {
      const next = new Set(prev);
      next.add(k.id);
      return next;
    });

    const timer = setTimeout(() => {
      pendingDeletesRef.current.delete(k.id);
      void apiPost('/api/key/delete', { id: k.id })
        .then(() => refreshState())
        .finally(() => {
          setHiddenKeyIds((prev) => {
            const next = new Set(prev);
            next.delete(k.id);
            return next;
          });
        });
    }, 5000);

    pendingDeletesRef.current.set(k.id, timer);

    pushToast({
      text: `已删除凭证「${k.label || k.mask}」`,
      durationMs: 5000,
      undoLabel: '撤销',
      onUndo: () => {
        const t = pendingDeletesRef.current.get(k.id);
        if (t) {
          clearTimeout(t);
          pendingDeletesRef.current.delete(k.id);
        }
        setHiddenKeyIds((prev) => {
          const next = new Set(prev);
          next.delete(k.id);
          return next;
        });
        pushToast({ text: `已恢复凭证「${k.label || k.mask}」`, tone: 'ok', durationMs: 2200 });
      },
    });
  };

  const handleOpenConfigDir = async (p: PlatformInfo) => {
    try {
      await apiPost('/api/platform/open-config', { platform: p.id });
    } catch (err) {
      pushToast({ text: `打开目录失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleLaunchClient = async (p: PlatformInfo) => {
    try {
      await apiPost('/api/bootstrap/launch', { appId: p.id });
      pushToast({ text: `正在启动 ${p.name}`, tone: 'ok', durationMs: 2200 });
    } catch (err) {
      pushToast({ text: `启动失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleTestConnectivity = async (p: PlatformInfo, keyOverride?: KeyEntry) => {
    if (testing) return;
    setTesting(true);
    const effectiveKeyId = keyOverride?.id || p.keyId;
    try {
      const res = await apiPost<{
        ok?: boolean;
        latencyMs?: number;
        ms?: number;
        modelCount?: number;
        modelsCount?: number;
        message?: string;
        error?: string;
      }>('/api/platform/test', {
        platform: p.id,
        ...(effectiveKeyId ? { keyId: effectiveKeyId } : {}),
      });
      const latency = res.latencyMs ?? res.ms;
      const count = res.modelCount ?? res.modelsCount;
      if (res.ok) {
        setTestResult({ platId: p.id, ok: true, ms: latency });
        const detail = `${latency ? `${latency}ms` : '连通正常'}${count ? ` · ${count} 个模型` : ''}`;
        pushToast({ text: `${p.name} 连通正常（${detail}）`, tone: 'ok' });
        appendLog(`[连通测试] ${p.name} OK (${detail})`, 'ok');
      } else {
        setTestResult({ platId: p.id, ok: false });
        pushToast({ text: `${p.name} 测试失败：${res.message || res.error || '请检查凭证'}`, tone: 'err' });
      }
    } catch (err) {
      setTestResult({ platId: p.id, ok: false });
      pushToast({ text: `测试失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setTesting(false);
    }
  };

  const handleCopyPath = async (cfgPath: string) => {
    if (!cfgPath) return;
    try {
      await navigator.clipboard.writeText(cfgPath);
      pushToast({ text: '已复制配置路径', tone: 'ok', durationMs: 2000 });
    } catch {
      // ignore
    }
  };

  // Compute filtered & sorted CCS KEY rows strictly scoped to the active client (never cross-mixed!)
  const visibleKeys = useMemo(() => {
    if (!activePlat) return [] as Array<{ k: KeyEntry; mismatch: boolean; active: boolean }>;
    const platId = activePlat.id.toLowerCase();
    const q = searchQuery.trim().toLowerCase();
    const activeKeyId = activePlat.keyId || activePlat.effectiveKeyId || '';
    const isOff = activePlat.mode === 'official';

    const matched: Array<{ k: KeyEntry; mismatch: boolean; active: boolean }> = [];

    for (const k of keys) {
      const isActive =
        (!isOff && Boolean(activePlat.configured) && activeKeyId === k.id) ||
        (!isOff && activePlat.id === 'antigravity' && activeKeyId === k.id);

      const ownerPlat = (k.ownerPlatform || '').trim().toLowerCase();
      // Strict per-client isolation: each client only shows API keys belonging to THIS client (or active on it).
      if (ownerPlat !== platId && !isActive) continue;

      if (q) {
        const siteHost = cleanHost(k.baseUrl);
        const hay = [k.label, k.mask, k.groupName, k.groupPlatform, k.baseUrl, siteHost, k.note]
          .filter(Boolean)
          .join(' ')
          .toLowerCase();
        if (!hay.includes(q)) continue;
      }

      matched.push({ k, mismatch: false, active: isActive });
    }

    matched.sort((a, b) => {
      if (a.active !== b.active) return a.active ? -1 : 1;
      return 0;
    });
    return matched;
  }, [activePlat, keys, searchQuery]);

  // Resolve active official account summary for Row 1 calm hint
  const activeOfficialSummary = useMemo(() => {
    if (!activePlat || !OFFICIAL_MULTI_PLATFORMS.has(activePlat.id)) return '';
    const list = (state?.officialAccounts ?? []).filter((a) => a.platform === activePlat.id);
    if (!list.length) return '';
    const actId = state?.activeOfficialAccounts?.[activePlat.id] || activePlat.activeOfficialAccountId || '';
    const found = list.find((a) => a.id === actId) ?? list.find((a) => a.active) ?? list[0];
    return found?.email || found?.label || '';
  }, [activePlat, state?.officialAccounts, state?.activeOfficialAccounts]);

  // Plain platform status pill (zero internal group jargon)
  const platStatus = useMemo(() => {
    if (!activePlat) return { text: '加载中', tone: '' };
    if (activePlat.id === 'antigravity' && !activePlat.installed) {
      return { text: '未检测到安装目录', tone: 'err' };
    }
    if (activePlat.mode === 'official') {
      return { text: '官方模式', tone: '' };
    }
    if (activePlat.configured) {
      return { text: '已接入', tone: 'ok' };
    }
    return { text: '未配置', tone: 'warn' };
  }, [activePlat]);

  const protocolCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const { k } of visibleKeys) {
      const lbl = resolveProtocolLabel(k, activePlat?.requiredGroup);
      counts.set(lbl, (counts.get(lbl) ?? 0) + 1);
    }
    return Array.from(counts.entries());
  }, [visibleKeys, activePlat?.requiredGroup]);

  const filteredProviderKeys = useMemo(() => {
    const base =
      protoFilter === 'all'
        ? visibleKeys
        : visibleKeys.filter(({ k }) => resolveProtocolLabel(k, activePlat?.requiredGroup) === protoFilter);
    const orderIdx = new Map(keyOrder.map((id, i) => [id, i]));
    return [...base].sort((a, b) => {
      if (credSort === 'custom') {
        const ai = orderIdx.has(a.k.id) ? orderIdx.get(a.k.id)! : 9999;
        const bi = orderIdx.has(b.k.id) ? orderIdx.get(b.k.id)! : 9999;
        if (ai !== bi) return ai - bi;
      } else if (credSort === 'balance') {
        const balScore = (id: string) => {
          const entry = billingMap[id];
          if (!entry?.ok) return -1;
          if (entry.unlimited) return 1e9;
          return typeof entry.remainingUsd === 'number' ? entry.remainingUsd : 0;
        };
        const diff = balScore(b.k.id) - balScore(a.k.id);
        if (diff !== 0) return diff;
      } else if (credSort === 'name') {
        const an = (a.k.label || a.k.groupName || a.k.mask || '').toLowerCase();
        const bn = (b.k.label || b.k.groupName || b.k.mask || '').toLowerCase();
        return an.localeCompare(bn, 'zh-CN');
      }
      if (a.active !== b.active) return a.active ? -1 : 1;
      if (a.mismatch !== b.mismatch) return a.mismatch ? 1 : -1;
      return 0;
    });
  }, [visibleKeys, protoFilter, activePlat?.requiredGroup, credSort, keyOrder, billingMap]);

  const handleDropKeyCard = (targetId: string) => {
    if (!dragKeyId || dragKeyId === targetId) {
      setDragKeyId('');
      setDragOverKeyId('');
      return;
    }
    const baseIds = filteredProviderKeys.map(({ k }) => k.id);
    const nextOrder = moveIdBefore(baseIds, dragKeyId, targetId);
    setKeyOrder(nextOrder);
    saveOrder(KEY_ORDER_STORAGE, nextOrder);
    setCredSort('custom');
    setDragKeyId('');
    setDragOverKeyId('');
  };

  // Auto-fetch balances for visible KEY cards once per key when viewing Credentials tab
  useEffect(() => {
    if (zoneTab !== 'keys' || !activePlat) return;
    const toFetch = filteredProviderKeys
      .map(({ k }) => k)
      .filter((k) => !autoFetchedKeysRef.current.has(k.id))
      .slice(0, 8);
    if (toFetch.length === 0) return;

    let cancelled = false;
    for (const k of toFetch) {
      autoFetchedKeysRef.current.add(k.id);
      setBillingMap((prev) => ({
        ...prev,
        [k.id]: { ...(prev[k.id] ?? { ok: false, text: '' }), loading: true },
      }));
      void apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`)
        .then((b) => {
          if (cancelled) return;
          setBillingMap((prev) => ({
            ...prev,
            [k.id]: billingRespToEntry(b),
          }));
        })
        .catch((err) => {
          if (cancelled) return;
          setBillingMap((prev) => ({
            ...prev,
            [k.id]: {
              ok: false,
              text: err instanceof Error ? err.message : '读取失败',
              checkedAt: formatTimeShort(),
            },
          }));
        });
    }
    return () => {
      cancelled = true;
    };
  }, [zoneTab, activePlat?.id, filteredProviderKeys]);

  const isOfficialActive = activePlat?.mode === 'official';
  const isAG = activePlat?.id === 'antigravity';
  const hasLegacyTheme = Boolean(state?.theme || state?.themeDone);

  return (
    <main className="ohlao-inset-pane wb-pane" aria-label={activePlat ? `${activePlat.name} 专区` : '工具专区'}>
      <div className="wb-container">
        {!activePlat ? (
          <UiEmptyState title="未检测到已安装工具">
            <UiButton variant="primary" size="sm" onClick={() => setInstallAppsOpen(true)}>
              安装工具
            </UiButton>
          </UiEmptyState>
        ) : (
          <>
            {/* Single-line clean Client Zone header with integrated App Switcher Dropdown */}
            <div className="wb-plat-head">
              <div className="wb-plat-title-group">
                <button
                  type="button"
                  className="wb-head-back-btn"
                  title="返回全部应用"
                  aria-label="返回全部应用"
                  onClick={openAgentHome}
                >
                  <ArrowLeft size={14} strokeWidth={2} />
                </button>
                <UiPopover
                  label="切换客户端"
                  side="bottom"
                  align="start"
                  className="wb-client-popover"
                  trigger={
                    <button
                      type="button"
                      className="wb-client-trigger"
                      title="点击快速切换客户端"
                      aria-label={`当前客户端 ${activePlat.name}，点击切换`}
                    >
                      <PlatformLogo id={activePlat.id} size={26} />
                      <h2 className="wb-plat-title">{activePlat.name}</h2>
                      <ChevronDown size={14} className="wb-client-chev" />
                    </button>
                  }
                >
                  {({ close }) => (
                    <div className="wb-client-menu" role="menu" aria-label="切换客户端">
                      {installedPlats.map((p) => {
                        const isCur = p.id === activePlat.id;
                        const dotTone = p.mode === 'official' ? 'info' : p.configured ? 'ok' : '';
                        return (
                          <button
                            key={p.id}
                            type="button"
                            role="menuitemradio"
                            aria-checked={isCur}
                            className={`wb-client-menu-item${isCur ? ' active' : ''}`}
                            onClick={() => {
                              close();
                              openClientZone(p.id);
                            }}
                          >
                            <PlatformLogo id={p.id} size={17} plain />
                            <span className="wb-client-menu-name">{p.name}</span>
                            {dotTone && <span className={`ohlao-dot ${dotTone}`} aria-hidden="true" />}
                            {isCur && <Check size={13} strokeWidth={2.4} className="wb-client-menu-chk" />}
                          </button>
                        );
                      })}
                      <div className="wb-add-menu-sep" />
                      <button
                        type="button"
                        role="menuitem"
                        className="wb-client-menu-item is-util"
                        onClick={() => {
                          close();
                          openAgentHome();
                        }}
                      >
                        <ArrowLeft size={13.5} />
                        <span className="wb-client-menu-name">全部应用总览</span>
                      </button>
                      <button
                        type="button"
                        role="menuitem"
                        className="wb-client-menu-item is-util"
                        onClick={() => {
                          close();
                          setInstallAppsOpen(true);
                        }}
                      >
                        <Plus size={13.5} />
                        <span className="wb-client-menu-name">安装更多应用</span>
                      </button>
                    </div>
                  )}
                </UiPopover>
                <span className={`wb-plat-status${platStatus.tone ? ` ${platStatus.tone}` : ''}`}>
                  <span className={`ohlao-dot${platStatus.tone ? ` ${platStatus.tone}` : ''}`} />
                  <span>{!activePlat.installed && !activePlat.configured ? '未安装' : platStatus.text}</span>
                </span>
                {testResult && testResult.platId === activePlat.id && (
                  <span
                    className={`wb-latency-pill ${
                      !testResult.ok
                        ? 'err'
                        : (testResult.ms ?? 0) >= 800
                          ? 'err'
                          : (testResult.ms ?? 0) >= 300
                            ? 'warn'
                            : 'ok'
                    }`}
                  >
                    {testResult.ok ? (testResult.ms ? `${testResult.ms} ms` : '连通正常') : '不可达'}
                  </span>
                )}
              </div>
              <div className="wb-plat-actions">
                {!activePlat.installed ? (
                  <UiButton variant="outline" size="sm" onClick={() => setInstallAppsOpen(true)}>
                    <Download size={13} />
                    <span>一键安装</span>
                  </UiButton>
                ) : isAG ? (
                  <UiButton
                    variant="outline"
                    size="sm"
                    loading={busyId === 'ag-go'}
                    onClick={async () => {
                      setBusyId('ag-go');
                      try {
                        await apiPost('/api/go', {});
                        pushToast({ text: '正在启动 Antigravity', tone: 'ok' });
                      } catch (err) {
                        pushToast({
                          text: `启动失败：${err instanceof Error ? err.message : String(err)}`,
                          tone: 'err',
                        });
                      } finally {
                        setBusyId('');
                      }
                    }}
                  >
                    {busyId !== 'ag-go' && <ExternalLink size={13} />}
                    <span>启动</span>
                  </UiButton>
                ) : (
                  Boolean(activePlat.executablePath) && (
                    <UiButton variant="outline" size="sm" onClick={() => void handleLaunchClient(activePlat)}>
                      <ExternalLink size={13} />
                      <span>启动</span>
                    </UiButton>
                  )
                )}
                <UiPopover
                  label="管理配置目录"
                  side="bottom"
                  align="end"
                  className="wb-dir-popover"
                  trigger={
                    <UiButton
                      variant="outline"
                      size="sm"
                      title={activePlat.configPath || '管理配置目录'}
                    >
                      <FolderOpen size={13} />
                      <span>目录</span>
                      <ChevronDown size={12} />
                    </UiButton>
                  }
                >
                  {({ close }) => (
                    <div className="wb-popover-menu" role="menu">
                      <button
                        type="button"
                        role="menuitem"
                        className="wb-dir-path-item"
                        title={activePlat.configPath ? `点击复制：${activePlat.configPath}` : '尚未检测到配置文件'}
                        disabled={!activePlat.configPath}
                        onClick={() => {
                          close();
                          void handleCopyPath(activePlat.configPath ?? '');
                        }}
                      >
                        <span className="wb-dir-path-val">
                          {activePlat.configPath || `尚未检测到 ${activePlat.name} 目录`}
                        </span>
                        {activePlat.configPath && <Copy size={11} style={{ flexShrink: 0 }} />}
                      </button>
                      <div className="wb-add-menu-sep" />
                      <button
                        type="button"
                        role="menuitem"
                        className="wb-add-menu-item"
                        disabled={!activePlat.configPath}
                        onClick={() => {
                          close();
                          void handleOpenConfigDir(activePlat);
                        }}
                      >
                        <FolderOpen size={13} />
                        <span>打开目录</span>
                      </button>
                      <button
                        type="button"
                        role="menuitem"
                        className="wb-add-menu-item"
                        disabled={busyId.startsWith(`cfgdir:${activePlat.id}`)}
                        onClick={() => {
                          close();
                          if (isAG) {
                            void apiPost('/api/pick-dir', {}).then(() => refreshState());
                          } else {
                            void handleConfigDirAction(activePlat, 'pick');
                          }
                        }}
                      >
                        <Wrench size={13} />
                        <span>{isAG ? '选择安装目录…' : '手动选择目录…'}</span>
                      </button>
                      <button
                        type="button"
                        role="menuitem"
                        className="wb-add-menu-item"
                        disabled={busyId.startsWith(`cfgdir:${activePlat.id}`)}
                        onClick={() => {
                          close();
                          if (isAG) {
                            void apiPost('/api/redetect', {}).then(() => {
                              void refreshState();
                              pushToast({ text: '已重新检测 Antigravity 路径', tone: 'ok' });
                            });
                          } else {
                            void handleConfigDirAction(activePlat, 'reset');
                          }
                        }}
                      >
                        <RefreshCw size={13} />
                        <span>自动重新扫描</span>
                      </button>
                    </div>
                  )}
                </UiPopover>
                <UiButton
                  variant="outline"
                  size="sm"
                  loading={testing}
                  onClick={() => void handleTestConnectivity(activePlat)}
                >
                  <span>测试连通</span>
                </UiButton>
                <UiDropdownMenu
                  label="更多操作与维护"
                  items={
                    [
                      {
                        id: 'sync-all',
                        label:
                          matchedSyncCount > 0
                            ? `一键同步多端 (${matchedSyncCount})`
                            : '一键同步多端',
                        disabled: syncingAll,
                      },
                      ...(isAG
                        ? [
                            {
                              id: 'agy-fast',
                              label: state?.agyFast
                                ? `重装 agy-fast (${state.agyFastVersion || '已装'})`
                                : '安装 agy-fast',
                              separator: true,
                            },
                            { id: 'repair-ag', label: '修复代理通道' },
                          ]
                        : []),
                    ] satisfies UiMenuItem[]
                  }
                  onSelect={(id) => {
                    if (id === 'sync-all') {
                      void handleSyncInstalled();
                    } else if (id === 'agy-fast') {
                      void apiPost('/api/agy-fast', {})
                        .then(() => refreshState())
                        .then(() => pushToast({ text: '已安装/更新 agy-fast 插件', tone: 'ok' }))
                        .catch((err) =>
                          pushToast({ text: err instanceof Error ? err.message : '操作失败', tone: 'err' }),
                        );
                    } else if (id === 'repair-ag') {
                      void apiPost('/api/repair', {})
                        .then(() => refreshState())
                        .then(() => pushToast({ text: '已执行 Antigravity 代理通道修复', tone: 'ok' }))
                        .catch((err) =>
                          pushToast({ text: err instanceof Error ? err.message : '修复失败', tone: 'err' }),
                        );
                    }
                  }}
                  trigger={
                    <UiButton variant="ghost" size="sm" title="多端同步与维护" aria-label="更多操作与维护">
                      <MoreHorizontal size={14} />
                    </UiButton>
                  }
                />
              </div>
            </div>

            {/* Uninstalled quick setup banner when browsing an uninstalled tool */}
            {!activePlat.installed && !activePlat.configured && (
              <div className="cz-uninstalled-banner">
                <div className="cz-card-bar-meta">
                  <div className="cz-card-bar-title">
                    <span>未安装 {activePlat.name}</span>
                  </div>
                </div>
                <div className="cz-btn-row">
                  <UiButton variant="primary" size="sm" onClick={() => setInstallAppsOpen(true)}>
                    <Download size={13} />
                    <span>安装向导</span>
                  </UiButton>
                  {activePlat.officialUrl && (
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() => openExternalUrl(activePlat.officialUrl!)}
                    >
                      <ExternalLink size={13} />
                      <span>官网</span>
                    </UiButton>
                  )}
                </div>
              </div>
            )}

            {/* Dynamic Client-Centric Zone Tabs (only tabs supported by this tool) */}
            {zoneTabItems.length > 1 && (
              <div style={{ marginBottom: 10 }}>
                <UiTabs
                  variant="segment"
                  size="sm"
                  hidePanels
                  label={`${activePlat.name} 专区功能`}
                  value={zoneTab}
                  onValueChange={(v) => setZoneTab(v as typeof zoneTab)}
                  items={zoneTabItems.map((tab) => ({ value: tab.id, label: tab.label }))}
                />
              </div>
            )}

            {zoneTab === 'mcp' && <ClientZoneMcpPanel platform={activePlat} />}
            {zoneTab === 'rules' && <ClientZoneRulesPanel platform={activePlat} />}

            {/* Unified Credentials View: Local Token Strip + Floating Toolbar + 3-Mode Cards */}
            {zoneTab === 'keys' && (
              <>
                <LocalTokenStrip
                  client={activePlat.id}
                  onOpenDetail={() => setActiveTab('usage')}
                />

                <div className="wb-toolbar">
                  <div className="wb-toolbar-left">
                    <div className="wb-search-wrap">
                      <span className="wb-search-ico" aria-hidden="true">
                        <Search size={13} strokeWidth={2} />
                      </span>
                      <input
                        ref={searchInputRef}
                        type="search"
                        className="wb-search-inp"
                        value={searchQuery}
                        onChange={(e) => setSearchQuery(e.target.value)}
                        placeholder="搜索账号、供应商或地址…"
                        aria-label="搜索凭证"
                      />
                      {!searchQuery && (
                        <span className="wb-search-kbd" aria-hidden="true">
                          /
                        </span>
                      )}
                    </div>

                    {/* Unified Type / Group Category Dropdown */}
                    <div className="wb-cat-select-wrap">
                      <UiSelect
                        label="筛选账号类型"
                        hideLabel
                        portal
                        className="wb-cat-select"
                        value={credTypeFilter}
                        onValueChange={(v) => setCredTypeFilter(v as 'all' | 'official' | 'keys')}
                        options={[
                          {
                            value: 'all',
                            label: `全部账号 (${Math.max(1, officialAccountsForPlat.length) + visibleKeys.length})`,
                          },
                          {
                            value: 'official',
                            label: `官方账号 (${Math.max(1, officialAccountsForPlat.length)})`,
                          },
                          { value: 'keys', label: `API Key (${visibleKeys.length})` },
                        ] satisfies UiOption[]}
                      />
                    </div>

                    {/* Sort Dropdown for Credentials */}
                    {credTypeFilter !== 'official' && visibleKeys.length > 1 && (
                      <div className="wb-cat-select-wrap">
                        <UiSelect
                          label="账号排序方式"
                          hideLabel
                          portal
                          className="wb-cat-select"
                          value={credSort}
                          onValueChange={(v) => setCredSort(v as CredSortMode)}
                          options={[
                            { value: 'active', label: '当前优先' },
                            { value: 'balance', label: '余额最高' },
                            { value: 'name', label: '名称 A–Z' },
                            { value: 'custom', label: '手动拖拽' },
                          ]}
                        />
                      </div>
                    )}

                    {/* Protocol Dropdown when multiple protocols exist */}
                    {credTypeFilter !== 'official' && protocolCounts.length > 1 && (
                      <div className="wb-cat-select-wrap">
                        <UiSelect
                          label="按协议筛选"
                          hideLabel
                          portal
                          className="wb-cat-select"
                          value={protoFilter}
                          onValueChange={(v) => setProtoFilter(v)}
                          options={[
                            { value: 'all', label: '全部协议' },
                            ...protocolCounts.map(([lbl, cnt]) => ({ value: lbl, label: `${lbl} (${cnt})` })),
                          ]}
                        />
                      </div>
                    )}

                    <div className="wb-view-switch" role="group" aria-label="视图切换">
                      <button
                        type="button"
                        className={`wb-view-btn${providerLayout === 'grid' ? ' active' : ''}`}
                        title="详细卡片视图"
                        aria-label="详细卡片视图"
                        aria-pressed={providerLayout === 'grid'}
                        onClick={() => setProviderLayout('grid')}
                      >
                        <LayoutGrid size={14} />
                      </button>
                      <button
                        type="button"
                        className={`wb-view-btn${providerLayout === 'compact' ? ' active' : ''}`}
                        title="紧凑多列视图"
                        aria-label="紧凑多列视图"
                        aria-pressed={providerLayout === 'compact'}
                        onClick={() => setProviderLayout('compact')}
                      >
                        <Rows3 size={14} />
                      </button>
                      <button
                        type="button"
                        className={`wb-view-btn${providerLayout === 'list' ? ' active' : ''}`}
                        title="宽行列表视图"
                        aria-label="宽行列表视图"
                        aria-pressed={providerLayout === 'list'}
                        onClick={() => setProviderLayout('list')}
                      >
                        <List size={14} />
                      </button>
                    </div>
                  </div>

                  <div className="wb-toolbar-right">
                    <UiButton
                      variant="outline"
                      size="sm"
                      loading={batchCheckingBal}
                      onClick={() => void handleBatchRefreshAll(activePlat, filteredProviderKeys)}
                    >
                      {!batchCheckingBal && <RefreshCw size={13} />}
                      <span>刷新额度</span>
                    </UiButton>

                    {/* Consolidated "+ 添加" Dropdown Menu (strictly for adding/importing credentials) */}
                    <span data-guide-target="wb-add-btn" style={{ display: 'inline-flex' }}>
                    <UiDropdownMenu
                      label="添加凭证"
                      items={
                        [
                          { id: 'add-key', label: '添加 API Key' },
                          ...(OFFICIAL_MULTI_PLATFORMS.has(activePlat.id)
                            ? [{ id: 'add-official', label: `添加 ${activePlat.name} 官方账号` }]
                            : []),
                          { id: 'cloud-key', label: '云端创建 Key' },
                          {
                            id: 'import-ext',
                            label:
                              (externalTools?.totalNew ?? 0) > 0
                                ? `导入外部账号 (${externalTools?.totalNew})`
                                : '导入外部账号',
                            disabled: importingExternal !== 'none',
                            separator: true,
                          },
                        ] satisfies UiMenuItem[]
                      }
                      onSelect={(id) => {
                        if (id === 'add-key') {
                          openCcsKeyModal({ mode: 'add', platformId: activePlat.id });
                        } else if (id === 'add-official') {
                          openOfficialModal(activePlat.id, { lockPlatform: true });
                        } else if (id === 'cloud-key') {
                          openCloudAccountModal('cloud');
                        } else if (id === 'import-ext') {
                          void handleImportExternalTools();
                        }
                      }}
                      trigger={
                        <UiButton
                          variant={!activePlat.installed && !activePlat.configured ? 'outline' : 'primary'}
                          size="sm"
                        >
                          <Plus size={13} />
                          <span>添加</span>
                          <ChevronDown size={12} />
                        </UiButton>
                      }
                    />
                    </span>
                  </div>
                </div>

                {/* External Tools Auto-Discovery Bar (Cockpit Tools / Antigravity Tools / CC-Switch) */}
                {(externalTools?.totalNew ?? 0) > 0 && (() => {
                  const srcs = (externalTools?.sources ?? []).filter((s) => s.newCount > 0);
                  const platNewCount = srcs.reduce(
                    (acc, s) =>
                      acc +
                      (s.items ?? []).filter(
                        (it) => !it.alreadyImported && !it.dismissed && it.platform === activePlat.id,
                      ).length,
                    0,
                  );
                  return (
                    <div className="qt-live-banner">
                      <div className="qt-live-info">
                        <span className="ohlao-dot ok" />
                        <span style={{ fontWeight: 600 }}>发现旧工具配置</span>
                        {srcs.map((s) => (
                          <span key={s.id} className="qt-plan-pill">
                            {s.name} +{s.newCount}
                          </span>
                        ))}
                      </div>
                      <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
                        <UiButton
                          variant="ghost"
                          size="sm"
                          disabled={importingExternal !== 'none'}
                          onClick={() => void handleDismissExternalTools()}
                        >
                          不再提醒
                        </UiButton>
                        {platNewCount > 0 && platNewCount < (externalTools?.totalNew ?? 0) && (
                          <UiButton
                            variant="outline"
                            size="sm"
                            loading={importingExternal === 'plat'}
                            disabled={importingExternal !== 'none'}
                            onClick={() => void handleImportExternalTools(activePlat.id)}
                          >
                            仅导 {activePlat.name} ({platNewCount})
                          </UiButton>
                        )}
                        <UiButton
                          variant="primary"
                          size="sm"
                          loading={importingExternal === 'all'}
                          disabled={importingExternal !== 'none'}
                          onClick={() => void handleImportExternalTools()}
                        >
                          一键导入 ({externalTools?.totalNew})
                        </UiButton>
                      </div>
                    </div>
                  );
                })()}

                {/* Live uncaptured official login quick-capture bar (only shown when detected & not yet saved) */}
                {uncapturedLiveForPlat && credTypeFilter !== 'keys' && (
                  <div className="qt-live-banner">
                    <div className="qt-live-info">
                      <span className="ohlao-dot ok" />
                      <span style={{ fontWeight: 600 }}>检测到本机 {activePlat.name} 官方登录</span>
                      <span>·</span>
                      <span>{uncapturedLiveForPlat.email || uncapturedLiveForPlat.label || '已登录官方账号'}</span>
                      {uncapturedLiveForPlat.plan && <span className="qt-plan-pill">{uncapturedLiveForPlat.plan}</span>}
                    </div>
                    <UiButton
                      variant="primary"
                      size="sm"
                      loading={busyId === `cap:${activePlat.id}`}
                      onClick={() => void handleCaptureLiveOfficial(activePlat.id)}
                    >
                      一键入库并同步额度
                    </UiButton>
                  </div>
                )}

                {/* Unified 3-Mode Card Grid / Compact Grid / Wide 3-Column List */}
                <div
                  className={
                    providerLayout === 'grid'
                      ? 'ac-card-grid'
                      : providerLayout === 'compact'
                        ? 'ac-card-compact-grid'
                        : 'ac-card-list'
                  }
                >
                  {/* 1. Official Accounts (or single clean Official Native card if 0 captured) */}
                  {credTypeFilter !== 'keys' &&
                    (officialAccountsForPlat.length > 0 ? (
                      officialAccountsForPlat.map((acc) => (
                        <OfficialAccountCard
                          key={acc.id}
                          account={acc}
                          active={isOfficialAccActive(acc)}
                          recommended={recommendedOfficialId === acc.id}
                          layout={providerLayout}
                          isEditing={editingOfficialId === acc.id}
                          editingLabel={editingOfficialLabel}
                          switching={busyId === `sw:${acc.id}`}
                          refreshing={busyId === `q:${acc.id}`}
                          relaunching={busyId === `relaunch:${activePlat.id}`}
                          onEditingLabelChange={setEditingOfficialLabel}
                          onStartEdit={() => {
                            setEditingOfficialId(acc.id);
                            setEditingOfficialLabel(acc.label || acc.email || '');
                          }}
                          onSaveEdit={() => void handleSaveOfficialRename(acc)}
                          onCancelEdit={() => setEditingOfficialId('')}
                          onSwitch={() => setSwitchModalAcc(acc)}
                          onRelaunch={() => setSwitchModalAcc(acc)}
                          onUpdatePlan={(plan) => void handleUpdateOfficialPlan(acc, plan)}
                          onRefresh={() => void handleRefreshOneOfficial(acc)}
                          onReauth={() =>
                            openOfficialModal(acc.platform, {
                              accountId: acc.id,
                              email: acc.email || acc.label,
                            })
                          }
                          onDelete={() => handleSoftDeleteOfficial(acc)}
                        />
                      ))
                    ) : !searchQuery ? (
                      <OfficialNativeCard
                        platformId={activePlat.id}
                        platformName={activePlat.name}
                        active={isOfficialActive}
                        layout={providerLayout}
                        summary={activeOfficialSummary}
                        supportsMulti={OFFICIAL_MULTI_PLATFORMS.has(activePlat.id)}
                        switching={busyId === 'official'}
                        onActivate={() => void handleActivateOfficial(activePlat)}
                        onAddOfficial={() => openOfficialModal(activePlat.id, { lockPlatform: true })}
                      />
                    ) : null)}

                  {/* 2. API KEY / Model Provider Cards right beside Official Accounts (drag-to-reorder supported) */}
                  {credTypeFilter !== 'official' &&
                    filteredProviderKeys.map(({ k, mismatch, active }) => {
                      const isDragOver = dragOverKeyId === k.id && dragKeyId !== k.id;
                      return (
                        <div
                          key={k.id}
                          className={`ac-drag-slot${isDragOver ? ' is-drag-over' : ''}`}
                          draggable={filteredProviderKeys.length > 1}
                          onDragStart={(e) => {
                            setDragKeyId(k.id);
                            e.dataTransfer.effectAllowed = 'move';
                          }}
                          onDragOver={(e) => {
                            if (!dragKeyId) return;
                            e.preventDefault();
                            if (dragOverKeyId !== k.id) setDragOverKeyId(k.id);
                          }}
                          onDragLeave={() => {
                            if (dragOverKeyId === k.id) setDragOverKeyId('');
                          }}
                          onDrop={(e) => {
                            e.preventDefault();
                            handleDropKeyCard(k.id);
                          }}
                          onDragEnd={() => {
                            setDragKeyId('');
                            setDragOverKeyId('');
                          }}
                        >
                          <ProviderKeyCard
                            entry={k}
                            active={active}
                            mismatch={mismatch}
                            layout={providerLayout}
                            fallbackEndpoint={state?.endpoint}
                            balance={billingMap[k.id]}
                            audit={auditMap[k.id]}
                            iqMonitor={monitorMap[k.id]}
                            applying={busyId === k.id}
                            relaunching={busyId === `relaunch:${activePlat.id}`}
                            checkingBalance={busyId === `bal:${k.id}`}
                            showActivate
                            draggableHandle={filteredProviderKeys.length > 1}
                            onActivate={() => void handleApplyKey(activePlat, k)}
                            onRelaunch={() => setLaunchPreviewKey(k)}
                            onLaunchPreview={() => setLaunchPreviewKey(k)}
                            onCheckBalance={() => void handleCheckBalance(k)}
                            onOpenAudit={() => openCostAuditModal({ keyId: k.id, platformId: activePlat.id })}
                            onEdit={() => openCcsKeyModal({ mode: 'edit', keyId: k.id, platformId: activePlat.id })}
                            onDelete={() => handleSoftDeleteKey(k)}
                            onCopyEndpoint={() =>
                              pushToast({ text: '已复制接口地址', tone: 'ok', durationMs: 1800 })
                            }
                          />
                        </div>
                      );
                    })}
                </div>

                {credTypeFilter === 'keys' && filteredProviderKeys.length === 0 && (
                  <div className="wb-empty-card">
                    <UiEmptyState title={searchQuery ? `未找到包含「${searchQuery}」的账号` : '暂无匹配的 API Key'}>
                      <div style={{ display: 'inline-flex', gap: 8 }}>
                        {searchQuery ? (
                          <UiButton variant="outline" size="sm" onClick={() => setSearchQuery('')}>
                            清空搜索
                          </UiButton>
                        ) : (
                          <UiButton
                            variant="primary"
                            size="sm"
                            onClick={() => openCcsKeyModal({ mode: 'add', platformId: activePlat.id })}
                          >
                            添加 API Key
                          </UiButton>
                        )}
                      </div>
                    </UiEmptyState>
                  </div>
                )}

            {/* Show legacy Chinese-patch cleanup banner only if actually installed */}
            {isAG && hasLegacyTheme && (
              <div className="wb-legacy-alert">
                <span>检测到旧版汉化补丁，Antigravity 2.43+ 已原生内置简体中文，建议卸载旧补丁</span>
                <UiButton
                  variant="danger"
                  size="sm"
                  loading={busyId === 'legacy-theme'}
                  onClick={async () => {
                    setBusyId('legacy-theme');
                    try {
                      await apiPost('/api/theme-uninstall', {});
                      await refreshState();
                      pushToast({ text: '已卸载旧版汉化补丁', tone: 'ok' });
                    } catch (err) {
                      pushToast({
                        text: `卸载失败：${err instanceof Error ? err.message : String(err)}`,
                        tone: 'err',
                      });
                    } finally {
                      setBusyId('');
                    }
                  }}
                >
                  卸载旧补丁
                </UiButton>
              </div>
            )}
              </>
            )}
          </>
        )}
      </div>

      <SwitchClientModal
        open={Boolean(switchModalAcc)}
        account={switchModalAcc}
        platform={activePlat ?? null}
        onOpenChange={(next) => {
          if (!next) setSwitchModalAcc(null);
        }}
        onSwitchAccount={(acc, opts) => handleSwitchOfficialAcc(acc, opts)}
      />

      <LaunchPreviewModal
        open={Boolean(launchPreviewKey && activePlat)}
        platform={activePlat ?? null}
        entry={launchPreviewKey}
        fallbackEndpoint={state?.endpoint}
        linkedOfficial={
          officialAccountsForPlat.find((a) => isOfficialAccActive(a)) ??
          officialAccountsForPlat[0] ??
          null
        }
        onOpenChange={(next) => {
          if (!next) setLaunchPreviewKey(null);
        }}
        onBindOAuth={(pid) => openOfficialModal(pid, { lockPlatform: true })}
        onApplyKey={(p, k, opts) => handleApplyKey(p, k, opts)}
        onTestConnectivity={(p, k) => handleTestConnectivity(p, k)}
      />

      {switchProgress && (
        <div className="wb-switch-modal-backdrop" role="status" aria-live="polite">
          <div className={`wb-switch-modal is-${switchProgress.status}`}>
            <div className="wb-switch-modal-head">
              <span className={`wb-switch-modal-ico is-${switchProgress.status}`} aria-hidden="true">
                {switchProgress.status === 'running' ? (
                  <Loader2 size={15} className="wb-spin" />
                ) : switchProgress.status === 'done' ? (
                  <Check size={15} strokeWidth={2.5} />
                ) : (
                  <Activity size={15} />
                )}
              </span>
              <div className="wb-switch-modal-copy">
                <span className="wb-switch-modal-title">{switchProgress.title}</span>
                <span className="wb-switch-modal-step">{switchProgress.step}</span>
              </div>
              <span className="wb-switch-modal-pct">{switchProgress.pct}%</span>
            </div>
            <div className="wb-switch-track" aria-hidden="true">
              <span
                className={`wb-switch-fill is-${switchProgress.status}`}
                style={{ width: `${switchProgress.pct}%` }}
              />
            </div>
          </div>
        </div>
      )}
    </main>
  );
}
