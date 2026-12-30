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
  Play,
  Plus,
  RefreshCw,
  Search,
  UserCheck,
  Wrench,
  Zap,
} from 'lucide-react';
import { UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import {
  formatPlatformName,
  formatTimeShort,
  OfficialAccountCard,
  ProviderKeyCard,
  resolveProtocolLabel,
  type ProviderBalanceEntry,
} from '@/shared/ui/AccountCards';
import {
  ClientZoneMcpPanel,
  ClientZoneRulesPanel,
} from './zone/ClientZonePanels';
import { apiGet, apiPost, cleanHost, openExternalUrl } from '@/lib/api';
import { loadSavedOrder, moveIdBefore, saveOrder } from '@/lib/mcpFriendly';
import { getClientCapabilities, sortPlatformsByTier } from '@/lib/platformOrder';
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
  const [credTypeFilter, setCredTypeFilter] = useState<'all' | 'official' | 'keys' | 'all_groups'>('all');
  const [providerLayout, setProviderLayout] = useState<'grid' | 'list'>('grid');
  const [protoFilter, setProtoFilter] = useState<string>('all');
  const [credSort, setCredSort] = useState<CredSortMode>(() =>
    loadSavedOrder(KEY_ORDER_STORAGE).length > 0 ? 'custom' : 'active',
  );
  const [keyOrder, setKeyOrder] = useState<string[]>(() => loadSavedOrder(KEY_ORDER_STORAGE));
  const [dragKeyId, setDragKeyId] = useState<string>('');
  const [dragOverKeyId, setDragOverKeyId] = useState<string>('');
  const [addMenuOpen, setAddMenuOpen] = useState(false);
  const [dirMenuOpen, setDirMenuOpen] = useState(false);
  const [busyId, setBusyId] = useState<string>('');
  const [testing, setTesting] = useState(false);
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
  const addMenuRef = useRef<HTMLDivElement | null>(null);
  const dirMenuRef = useRef<HTMLDivElement | null>(null);
  const autoFetchedKeysRef = useRef<Set<string>>(new Set());
  const pendingOfficialDeletesRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map());

  useEffect(() => {
    if (!addMenuOpen && !dirMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (addMenuOpen && addMenuRef.current && !addMenuRef.current.contains(target)) {
        setAddMenuOpen(false);
      }
      if (dirMenuOpen && dirMenuRef.current && !dirMenuRef.current.contains(target)) {
        setDirMenuOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setAddMenuOpen(false);
        setDirMenuOpen(false);
      }
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [addMenuOpen, dirMenuOpen]);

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
    () => (state?.platforms ?? []).filter((p) => p.installed || p.configured),
    [state?.platforms],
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

  const showAllGroups = credTypeFilter === 'all_groups';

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
    if (!lv || !(lv.loggedIn || lv.email || lv.accountUid)) return null;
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
    try {
      if (p.id === 'antigravity') {
        await apiPost('/api/mode', { mode: 'official' });
        await refreshState();
      } else {
        await apiPost('/api/platform/restore', { platform: p.id, sync: true });
        await refreshState();
      }
      if (p.installed || p.id === 'antigravity') {
        const relaunchMsg = await handleRelaunchClient(p, true);
        pushToast({
          text: relaunchMsg
            ? `${p.name} 已切回官方账号 · ${relaunchMsg}`
            : `${p.name} 已无损切回官方账号`,
          tone: 'ok',
        });
      } else {
        pushToast({ text: `${p.name} 已无损切回官方账号`, tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: `切换失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleApplyKey = async (p: PlatformInfo, k: KeyEntry) => {
    setBusyId(k.id);
    try {
      if (p.id === 'antigravity') {
        await apiPost('/api/mode', { mode: 'gateway' });
        await apiPost('/api/platform/bind-key', { platform: 'antigravity', keyId: k.id });
        await refreshState();
      } else {
        const payload: Record<string, unknown> = { platform: p.id, keyId: k.id, sync: true };
        if (p.id === 'magpie') {
          payload.magpieMode = 'deeplink';
          payload.includeKey = true;
        }
        await apiPost('/api/platform/apply', payload);
        await refreshState();
      }
      const keyName = k.label || k.mask;
      if (p.installed || p.id === 'antigravity') {
        const relaunchMsg = await handleRelaunchClient(p, true);
        pushToast({
          text: relaunchMsg
            ? `已为 ${p.name} 切换「${keyName}」 · ${relaunchMsg}`
            : `已为 ${p.name} 切换「${keyName}」`,
          tone: 'ok',
        });
      } else {
        pushToast({ text: `已为 ${p.name} 切换「${keyName}」`, tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: `启用失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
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

  const handleSwitchOfficialAcc = async (acc: OfficialAccount) => {
    setBusyId(`sw:${acc.id}`);
    try {
      const wantRelaunch = Boolean(activePlat?.installed || acc.platform === 'antigravity');
      const res = await apiPost<{ ok?: boolean; message?: string }>('/api/official-accounts/switch', {
        platform: acc.platform,
        id: acc.id,
        relaunch: acc.platform === 'antigravity' && wantRelaunch,
      });
      await refreshState();
      if (wantRelaunch && acc.platform !== 'antigravity' && activePlat) {
        const relaunchMsg = await handleRelaunchClient(activePlat, true);
        pushToast({
          text: relaunchMsg
            ? `已切至「${acc.label || acc.email}」 · ${relaunchMsg}`
            : res.message || `已切至官方账号「${acc.label || acc.email}」`,
          tone: 'ok',
        });
      } else {
        pushToast({
          text: res.message || `已切至官方账号「${acc.label || acc.email}」`,
          tone: 'ok',
        });
      }
    } catch (err) {
      pushToast({ text: `切号失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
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
    pushToast({
      text: `已移出官方账号「${acc.label || acc.email}」`,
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

  const handleTestConnectivity = async (p: PlatformInfo) => {
    if (testing) return;
    setTesting(true);
    try {
      const res = await apiPost<{ ok?: boolean; ms?: number; modelsCount?: number; error?: string }>(
        '/api/platform/test',
        { platform: p.id },
      );
      if (res.ok) {
        const detail = `${res.ms ? `${res.ms}ms` : '连通正常'}${res.modelsCount ? ` · ${res.modelsCount} 个模型` : ''}`;
        pushToast({ text: `${p.name} 连通正常（${detail}）`, tone: 'ok' });
        appendLog(`[连通测试] ${p.name} OK (${detail})`, 'ok');
      } else {
        pushToast({ text: `${p.name} 测试失败：${res.error || '请检查凭证'}`, tone: 'err' });
      }
    } catch (err) {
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

  // Compute filtered & sorted CCS KEY rows for active platform
  const { visibleKeys, otherGroupCount } = useMemo(() => {
    if (!activePlat) return { visibleKeys: [] as Array<{ k: KeyEntry; mismatch: boolean; active: boolean }>, otherGroupCount: 0 };
    const reqGrp = normGroup(activePlat.requiredGroup);
    const q = searchQuery.trim().toLowerCase();
    const activeKeyId = activePlat.keyId || activePlat.effectiveKeyId || '';
    const isOff = activePlat.mode === 'official';

    let others = 0;
    const matched: Array<{ k: KeyEntry; mismatch: boolean; active: boolean }> = [];
    const mismatched: Array<{ k: KeyEntry; mismatch: boolean; active: boolean }> = [];

    for (const k of keys) {
      const kg = normGroup(k.groupPlatform);
      const isMismatch = Boolean(reqGrp && reqGrp !== 'multi' && kg && kg !== reqGrp);
      if (isMismatch) others += 1;

      if (q) {
        const siteHost = cleanHost(k.baseUrl);
        const hay = [k.label, k.mask, k.groupName, k.groupPlatform, k.baseUrl, siteHost, k.model, k.note]
          .filter(Boolean)
          .join(' ')
          .toLowerCase();
        if (!hay.includes(q)) continue;
      }

      const isActive =
        (!isOff && Boolean(activePlat.configured) && activeKeyId === k.id) ||
        (!isOff && activePlat.id === 'antigravity' && activeKeyId === k.id);

      if (!isMismatch || isActive) matched.push({ k, mismatch: isMismatch, active: isActive });
      else mismatched.push({ k, mismatch: true, active: false });
    }

    const combined = matched.concat(showAllGroups || Boolean(q) ? mismatched : []);
    combined.sort((a, b) => {
      if (a.active !== b.active) return a.active ? -1 : 1;
      if (a.mismatch !== b.mismatch) return a.mismatch ? 1 : -1;
      return 0;
    });
    return { visibleKeys: combined, otherGroupCount: others };
  }, [activePlat, keys, searchQuery, showAllGroups]);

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
        {/* Clean Back-to-Agent Breadcrumb + 1-Click Installed Tool Switcher */}
        <div className="wb-breadcrumb-bar" aria-label="返回与快速切端">
          <button type="button" className="wb-back-btn" onClick={openAgentHome}>
            <ArrowLeft size={13.5} strokeWidth={1.9} />
            <span>Agent</span>
          </button>
          {installedPlats.length > 1 && (
            <div className="wb-switcher-pills" role="tablist" aria-label="切换已安装工具">
              {installedPlats.map((p) => {
                const isCur = activePlat?.id === p.id;
                return (
                  <button
                    key={p.id}
                    type="button"
                    role="tab"
                    aria-selected={isCur}
                    className={`wb-switcher-pill${isCur ? ' active' : ''}`}
                    onClick={() => openClientZone(p.id)}
                  >
                    <PlatformLogo id={p.id} size={14} />
                    <span>{p.name}</span>
                  </button>
                );
              })}
            </div>
          )}
        </div>
        {!activePlat ? (
          <UiEmptyState title="未检测到已安装工具">
            <UiButton variant="primary" size="sm" onClick={() => setInstallAppsOpen(true)}>
              安装工具
            </UiButton>
          </UiEmptyState>
        ) : (
          <>
            {/* Single-line clean Client Zone header */}
            <div className="wb-plat-head">
              <div className="wb-plat-title-group">
                <PlatformLogo id={activePlat.id} size={30} />
                <h2 className="wb-plat-title">{activePlat.name}</h2>
                <span className={`wb-plat-status${platStatus.tone ? ` ${platStatus.tone}` : ''}`}>
                  <span className={`ohlao-dot${platStatus.tone ? ` ${platStatus.tone}` : ''}`} />
                  <span>{!activePlat.installed && !activePlat.configured ? '未安装' : platStatus.text}</span>
                </span>
                {activePlat.defaultModel && activePlat.mode !== 'official' && (
                  <span className="wb-head-chip mono" title={`当前默认模型：${activePlat.defaultModel}`}>
                    {activePlat.defaultModel}
                  </span>
                )}
              </div>
              <div className="wb-plat-actions">
                {!activePlat.installed ? (
                  <UiButton variant="primary" size="sm" onClick={() => setInstallAppsOpen(true)}>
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
                <div className="wb-add-menu-wrap" ref={dirMenuRef}>
                  <UiButton
                    variant="outline"
                    size="sm"
                    aria-expanded={dirMenuOpen}
                    aria-haspopup="menu"
                    title={activePlat.configPath || '管理配置目录'}
                    onClick={() => setDirMenuOpen((v) => !v)}
                  >
                    <FolderOpen size={13} />
                    <span>目录</span>
                    <ChevronDown size={12} />
                  </UiButton>
                  {dirMenuOpen && (
                    <div className="wb-add-menu wb-dir-menu" role="menu">
                      <button
                        type="button"
                        role="menuitem"
                        className="wb-dir-path-item"
                        title={activePlat.configPath ? `点击复制：${activePlat.configPath}` : '尚未检测到配置文件'}
                        disabled={!activePlat.configPath}
                        onClick={() => {
                          setDirMenuOpen(false);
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
                          setDirMenuOpen(false);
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
                          setDirMenuOpen(false);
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
                          setDirMenuOpen(false);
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
                      {isAG && (
                        <>
                          <div className="wb-add-menu-sep" />
                          <button
                            type="button"
                            role="menuitem"
                            className="wb-add-menu-item"
                            onClick={async () => {
                              setDirMenuOpen(false);
                              await apiPost('/api/agy-fast', {});
                              await refreshState();
                              pushToast({ text: '已安装/更新 agy-fast 插件', tone: 'ok' });
                            }}
                          >
                            <Zap size={13} />
                            <span>
                              {state?.agyFast
                                ? `重装 agy-fast (${state.agyFastVersion || '已装'})`
                                : '安装 agy-fast'}
                            </span>
                          </button>
                          <button
                            type="button"
                            role="menuitem"
                            className="wb-add-menu-item"
                            onClick={async () => {
                              setDirMenuOpen(false);
                              await apiPost('/api/repair', {});
                              await refreshState();
                              pushToast({ text: '已执行 Antigravity 代理通道修复', tone: 'ok' });
                            }}
                          >
                            <Wrench size={13} />
                            <span>修复通道</span>
                          </button>
                        </>
                      )}
                    </div>
                  )}
                </div>
                <UiButton
                  variant="outline"
                  size="sm"
                  loading={testing}
                  onClick={() => void handleTestConnectivity(activePlat)}
                >
                  <span>测试连通</span>
                </UiButton>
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
              <div className="uq-tabs" role="tablist" aria-label={`${activePlat.name} 专区功能`} style={{ marginBottom: 10 }}>
                {zoneTabItems.map((tab) => (
                  <button
                    key={tab.id}
                    type="button"
                    role="tab"
                    aria-selected={zoneTab === tab.id}
                    className={`uq-tab${zoneTab === tab.id ? ' active' : ''}`}
                    onClick={() => setZoneTab(tab.id)}
                  >
                    <span>{tab.label}</span>
                  </button>
                ))}
              </div>
            )}

            {zoneTab === 'mcp' && <ClientZoneMcpPanel platform={activePlat} />}
            {zoneTab === 'rules' && <ClientZoneRulesPanel platform={activePlat} />}

            {/* Unified Credentials View: Official Accounts + API KEYs in ONE 3-column grid with Dropdown Filters */}
            {zoneTab === 'keys' && (
              <>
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
                        placeholder="搜索账号、供应商、地址或模型…"
                        aria-label="搜索凭证"
                      />
                      {!searchQuery && (
                        <span className="wb-search-kbd" aria-hidden="true">
                          /
                        </span>
                      )}
                    </div>

                    {/* Unified Type / Group Category Dropdown */}
                    <select
                      className="wb-cat-select"
                      aria-label="筛选账号类型"
                      value={credTypeFilter}
                      onChange={(e) => setCredTypeFilter(e.target.value as 'all' | 'official' | 'keys' | 'all_groups')}
                    >
                      <option value="all">
                        全部账号 ({Math.max(1, officialAccountsForPlat.length) + visibleKeys.length})
                      </option>
                      <option value="official">
                        官方账号 ({Math.max(1, officialAccountsForPlat.length)})
                      </option>
                      <option value="keys">API Key ({visibleKeys.length})</option>
                      {otherGroupCount > 0 && (
                        <option value="all_groups">含跨协议 Key (+{otherGroupCount})</option>
                      )}
                    </select>

                    {/* Sort Dropdown for Credentials */}
                    {credTypeFilter !== 'official' && visibleKeys.length > 1 && (
                      <select
                        className="wb-cat-select"
                        aria-label="账号排序方式"
                        value={credSort}
                        onChange={(e) => setCredSort(e.target.value as CredSortMode)}
                      >
                        <option value="active">当前优先</option>
                        <option value="balance">余额最高</option>
                        <option value="name">名称 A–Z</option>
                        <option value="custom">手动拖拽</option>
                      </select>
                    )}

                    {/* Protocol Dropdown when multiple protocols exist */}
                    {credTypeFilter !== 'official' && protocolCounts.length > 1 && (
                      <select
                        className="wb-cat-select"
                        aria-label="按协议筛选"
                        value={protoFilter}
                        onChange={(e) => setProtoFilter(e.target.value)}
                      >
                        <option value="all">全部协议</option>
                        {protocolCounts.map(([lbl, cnt]) => (
                          <option key={lbl} value={lbl}>
                            {lbl} ({cnt})
                          </option>
                        ))}
                      </select>
                    )}

                    <div className="qt-filter-tabs" role="group" aria-label="视图切换">
                      <button
                        type="button"
                        className={`qt-filter-tab${providerLayout === 'grid' ? ' active' : ''}`}
                        title="3列卡片视图"
                        onClick={() => setProviderLayout('grid')}
                      >
                        <LayoutGrid size={13} />
                      </button>
                      <button
                        type="button"
                        className={`qt-filter-tab${providerLayout === 'list' ? ' active' : ''}`}
                        title="列表视图"
                        onClick={() => setProviderLayout('list')}
                      >
                        <List size={13} />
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

                    {/* Consolidated "+ 添加" Dropdown Menu */}
                    <div className="wb-add-menu-wrap" ref={addMenuRef}>
                      <UiButton
                        variant="primary"
                        size="sm"
                        aria-expanded={addMenuOpen}
                        aria-haspopup="menu"
                        onClick={() => setAddMenuOpen((v) => !v)}
                      >
                        <Plus size={13} />
                        <span>添加</span>
                        <ChevronDown size={12} />
                      </UiButton>
                      {addMenuOpen && (
                        <div className="wb-add-menu" role="menu">
                          <button
                            type="button"
                            role="menuitem"
                            className="wb-add-menu-item"
                            onClick={() => {
                              setAddMenuOpen(false);
                              openCcsKeyModal({ mode: 'add', platformId: activePlat.id });
                            }}
                          >
                            <KeyRound size={13} />
                            <span>添加 API Key</span>
                          </button>
                          {OFFICIAL_MULTI_PLATFORMS.has(activePlat.id) && (
                            <button
                              type="button"
                              role="menuitem"
                              className="wb-add-menu-item"
                              onClick={() => {
                                setAddMenuOpen(false);
                                openOfficialModal(activePlat.id);
                              }}
                            >
                              <UserCheck size={13} />
                              <span>添加 {activePlat.name} 官方账号</span>
                            </button>
                          )}
                          <button
                            type="button"
                            role="menuitem"
                            className="wb-add-menu-item"
                            onClick={() => {
                              setAddMenuOpen(false);
                              openCloudAccountModal('cloud');
                            }}
                          >
                            <Cloud size={13} />
                            <span>云端创建 Key</span>
                          </button>
                          <button
                            type="button"
                            role="menuitem"
                            className="wb-add-menu-item"
                            disabled={importingExternal !== 'none'}
                            onClick={() => {
                              setAddMenuOpen(false);
                              void handleImportExternalTools();
                            }}
                          >
                            <Download size={13} />
                            <span>
                              导入外部账号
                              {(externalTools?.totalNew ?? 0) > 0 ? ` (${externalTools?.totalNew})` : ''}
                            </span>
                          </button>
                          <div className="wb-add-menu-sep" />
                          <button
                            type="button"
                            role="menuitem"
                            className="wb-add-menu-item"
                            disabled={syncingAll}
                            onClick={() => {
                              setAddMenuOpen(false);
                              void handleSyncInstalled();
                            }}
                          >
                            <Zap size={13} />
                            <span>{matchedSyncCount > 0 ? `一键同步多端 (${matchedSyncCount})` : '一键同步多端'}</span>
                          </button>
                        </div>
                      )}
                    </div>
                  </div>
                </div>

                {/* External Tools Auto-Discovery Bar (Cockpit Tools / Antigravity Tools / CC-Switch) */}
                {(externalTools?.totalNew ?? 0) > 0 && (() => {
                  const srcs = (externalTools?.sources ?? []).filter((s) => s.newCount > 0);
                  const platNewCount = srcs.reduce(
                    (acc, s) =>
                      acc +
                      (s.items ?? []).filter(
                        (it) => !it.alreadyImported && it.platform === activePlat.id,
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

                {/* Unified 3-Column Card Grid: Official Accounts + API KEYs seamlessly together */}
                <div className={providerLayout === 'grid' ? 'ac-card-grid' : 'ac-card-list'}>
                  {/* 1. Official Accounts (or single clean Official Native card if 0 captured) */}
                  {credTypeFilter !== 'keys' &&
                    (officialAccountsForPlat.length > 0 ? (
                      officialAccountsForPlat.map((acc) => (
                        <OfficialAccountCard
                          key={acc.id}
                          account={acc}
                          active={isOfficialAccActive(acc)}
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
                          onSwitch={() => void handleSwitchOfficialAcc(acc)}
                          onUpdatePlan={(plan) => void handleUpdateOfficialPlan(acc, plan)}
                          onRelaunch={
                            activePlat.installed || isAG
                              ? () => void handleRelaunchClient(activePlat)
                              : undefined
                          }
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
                      <article className={`ac-card${isOfficialActive ? ' is-active' : ''}`} data-row-kind="official">
                        <div className="ac-card-head">
                          <div className="ac-card-id">
                            <PlatformLogo id={activePlat.id} size={22} />
                            <span className="ac-card-title">官方原生账号</span>
                          </div>
                          <div className="ac-head-badges">
                            {isOfficialActive && <span className="ac-badge-cur">当前</span>}
                            <span className="ac-proto-pill">官方</span>
                          </div>
                        </div>
                        <div className="ac-url-row">
                          <span className="ac-url-text">
                            {activeOfficialSummary
                              ? `当前：${activeOfficialSummary}`
                              : `无损还原 ${activePlat.name} 官方原生配置，保留全部本地 KEY`}
                          </span>
                        </div>
                        <div className="ac-usage-box">
                          <div className="ac-usage-hd">
                            <span className="ac-usage-title">多号与额度</span>
                            <span className="ac-usage-time">
                              {OFFICIAL_MULTI_PLATFORMS.has(activePlat.id) ? '支持多号切号' : '原生直连'}
                            </span>
                          </div>
                          <div className="ac-usage-empty">
                            {OFFICIAL_MULTI_PLATFORMS.has(activePlat.id)
                              ? '可点击右下角「+」入库多个官方账号查看 5h / 周限额度'
                              : '切换后自动恢复官方默认配置'}
                          </div>
                        </div>
                        <div className="ac-card-foot">
                          <div className="ac-foot-primary">
                            {isOfficialActive ? (
                              <>
                                <span className="ac-active-btn">
                                  <Check size={13} />
                                  <span>使用中</span>
                                </span>
                                {(activePlat.installed || isAG) && (
                                  <button
                                    type="button"
                                    className="ac-relaunch-btn"
                                    disabled={busyId === `relaunch:${activePlat.id}`}
                                    title="重启并打开对应客户端应用"
                                    onClick={() => void handleRelaunchClient(activePlat)}
                                  >
                                    <Play size={12} />
                                    <span>{busyId === `relaunch:${activePlat.id}` ? '启动中…' : '启动'}</span>
                                  </button>
                                )}
                              </>
                            ) : (
                              <button
                                type="button"
                                className="ac-switch-btn"
                                disabled={busyId === 'official'}
                                onClick={() => void handleActivateOfficial(activePlat)}
                              >
                                <Play size={12} />
                                <span>{busyId === 'official' ? '切换中…' : '切换'}</span>
                              </button>
                            )}
                          </div>
                          {OFFICIAL_MULTI_PLATFORMS.has(activePlat.id) && (
                            <div className="ac-foot-icons">
                              <button
                                type="button"
                                className="ac-ico-btn"
                                title="添加官方账号"
                                aria-label="添加官方账号"
                                onClick={() => openOfficialModal(activePlat.id)}
                              >
                                <Plus size={13} />
                              </button>
                            </div>
                          )}
                        </div>
                      </article>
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
                            defaultModel={active ? activePlat.defaultModel : undefined}
                            balance={billingMap[k.id]}
                            audit={auditMap[k.id]}
                            iqMonitor={monitorMap[k.id]}
                            applying={busyId === k.id}
                            relaunching={busyId === `relaunch:${activePlat.id}`}
                            checkingBalance={busyId === `bal:${k.id}`}
                            showActivate
                            onActivate={() => void handleApplyKey(activePlat, k)}
                            onRelaunch={
                              activePlat.installed || isAG
                                ? () => void handleRelaunchClient(activePlat)
                                : undefined
                            }
                            onCheckBalance={() => void handleCheckBalance(k)}
                            onOpenAudit={() => openCostAuditModal({ keyId: k.id, platformId: activePlat.id })}
                            onEdit={() => openCcsKeyModal({ mode: 'edit', keyId: k.id, platformId: activePlat.id })}
                            onDelete={() => handleSoftDeleteKey(k)}
                            onCopyEndpoint={(u) => void handleCopyPath(u)}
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
    </main>
  );
}
