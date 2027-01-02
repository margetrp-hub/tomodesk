import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowUpRight,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Feather,
  Globe,
  Maximize2,
  Minus,
  Moon,
  MousePointerClick,
  Network,
  Pin,
  RefreshCw,
  Sparkles,
  X,
} from 'lucide-react';
import { UiSwitch } from '@ai-design-system/react/core';
import { UiSplitArcChart } from '@ai-design-system/react/charts';
import {
  apiGet,
  apiPost,
  cleanHost,
  windowDrag,
  windowHideTray,
  windowMinimize,
  windowResize,
  windowToggleMini,
  type ResizeEdge,
} from '@/lib/api';
import { isTauriShell, shellInvoke } from '@/lib/tauri';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import { resolveSidebarApps, useSidebarAppsPrefs } from '@/lib/sidebarApps';
import {
  formatCompactTierLabel,
  formatTimeShort,
  groupBucketsIntoFamilies,
  resolveOfficialTierInfo,
} from '@/shared/ui/AccountCards';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { buildOfficialSplitArcs } from '@/shared/ui/QuotaOverviewPanel';
import { useApp } from '@/store/AppContext';
import type { BillingResponse, KeyEntry, OfficialAccount, PlatformInfo } from '@/shared/types';
import './MiniCockpitView.css';

const RESIZE_EDGES: ResizeEdge[] = ['n', 's', 'w', 'e', 'nw', 'ne', 'sw', 'se'];
const OFFICIAL_PLATFORMS = new Set(['antigravity', 'codex', 'claude', 'gemini']);

const SUPPORTED_INSIGHTS_CLIENTS = new Set([
  'all',
  'claude',
  'codex',
  'gemini',
  'antigravity',
  'opencode',
  'cursor',
  'nisoo',
  'dsh',
  'windsurf',
  'cline',
  'roo-code',
  'qwen',
  'openclaw',
]);

type MiniTab = 'account' | 'gateway';
type RangePreset = 'today' | '7d' | '30d' | 'all';

const RANGE_TABS: Array<{ id: RangePreset; label: string }> = [
  { id: 'today', label: '今日' },
  { id: '7d', label: '7天' },
  { id: '30d', label: '30天' },
  { id: 'all', label: '全部' },
];

interface ShellSwitches {
  petVisible: boolean;
  petClickThrough: boolean;
  lightweightMode: boolean;
  alwaysOnTop: boolean;
  autostart: boolean;
}

interface InsightsSummary {
  totalTokens?: number;
  cacheHitRate?: number;
  totalTurns?: number;
  totalSessions?: number;
  estimatedCostUsd?: number;
}

interface LocalProxyPool {
  platform: string;
  ready: number;
  cooling: number;
}

interface LocalProxyStats {
  totalRequests: number;
  successRequests: number;
  failovers: number;
  cacheHitPct: number;
}

interface LocalProxyStatus {
  ok?: boolean;
  running: boolean;
  endpoint: string;
  port: number;
  strategy: string;
  clientKey?: string;
  pools?: LocalProxyPool[];
  stats?: LocalProxyStats;
  error?: string;
}

interface ProbeNodeResult {
  url: string;
  ok: boolean;
  ms: number;
  err?: string;
}

interface BillingCacheEntry {
  ok: boolean;
  amountWhole: string;
  amountFrac: string;
  fullText: string;
  planName?: string;
  cacheHitPct?: number;
  checkedAt?: string;
}

function splitMoneyParts(raw?: string, num?: number): { whole: string; frac: string; full: string } {
  if (typeof num === 'number' && Number.isFinite(num)) {
    const fixed = num.toFixed(2);
    const [intPart, decPart] = fixed.split('.');
    const grouped = Number(intPart).toLocaleString('en-US');
    return { whole: `$${grouped}`, frac: `.${decPart}`, full: `$${grouped}.${decPart}` };
  }
  const text = String(raw ?? '').trim();
  const m = text.match(/^([^0-9-]*-?[0-9,]+)(\.[0-9]+)?(.*)$/);
  if (m) {
    return {
      whole: m[1] || text,
      frac: m[2] || '',
      full: text,
    };
  }
  return { whole: text || '—', frac: '', full: text || '—' };
}

function toBillingEntry(b?: BillingResponse, cachedAt?: number): BillingCacheEntry | null {
  if (!b?.ok) return null;
  const numVal =
    typeof b.balanceUsd === 'number' && b.balanceUsd >= 0
      ? b.balanceUsd
      : typeof b.remainingUsd === 'number' && b.remainingUsd >= 0
        ? b.remainingUsd
        : undefined;
  const parts = splitMoneyParts(b.primary, numVal);
  return {
    ok: true,
    amountWhole: parts.whole,
    amountFrac: parts.frac,
    fullText: parts.full,
    planName: b.planName || b.plan || undefined,
    checkedAt: cachedAt ? formatTimeShort(new Date(cachedAt * 1000)) : formatTimeShort(),
  };
}

function formatCnTokens(raw?: number): string {
  const n = Number(raw ?? 0);
  if (!Number.isFinite(n) || n <= 0) return '0';
  if (n >= 1e8) return `${(n / 1e8).toFixed(2)} 亿`;
  if (n >= 1e4) return `${(n / 1e4).toFixed(1)} 万`;
  return Math.round(n).toLocaleString('en-US');
}

function formatUsdCompact(raw?: number): string {
  const n = Number(raw ?? 0);
  if (!Number.isFinite(n) || n <= 0) return '$0.00';
  if (n >= 1000) return `$${Math.round(n).toLocaleString('en-US')}`;
  return `$${n.toFixed(2)}`;
}

function officialMinPct(acc: OfficialAccount): number | null {
  let min: number | null = null;
  for (const b of acc.quota?.buckets ?? []) {
    if (typeof b.remainingPct === 'number' && b.remainingPct >= 0) {
      min = min == null ? b.remainingPct : Math.min(min, b.remainingPct);
    }
  }
  return min != null ? Math.round(min) : null;
}

export function MiniCockpitView() {
  const {
    state,
    platformOrder,
    selectedPlatform,
    selectPlatform,
    refreshState,
    pushToast,
    setMiniMode,
    openSettingsModal,
    setLocalProxyDrawerOpen,
    openOfficialModal,
    resolvedMode,
    setAppearance,
  } = useApp();
  const { prefs: sidebarAppPrefs } = useSidebarAppsPrefs();

  const localProxyEnabled = Boolean(state?.brand?.localProxyEnabled);
  const brandName = state?.brand?.displayName || state?.brand?.appName || 'TomoDesk';
  const inDesktop = isTauriShell();

  const [tab, setTab] = useState<MiniTab>('account');
  const [agRingFamily, setAgRingFamily] = useState<'gemini' | 'claude'>('gemini');
  const [switcherOpen, setSwitcherOpen] = useState(false);
  const [range, setRange] = useState<RangePreset>('7d');
  const [usageScope, setUsageScope] = useState<'platform' | 'all'>('platform');
  const [usageKpi, setUsageKpi] = useState<InsightsSummary | null>(null);
  const [usageLoading, setUsageLoading] = useState(false);
  const [billingMap, setBillingMap] = useState<Record<string, BillingCacheEntry>>({});
  const [busyId, setBusyId] = useState('');

  // Local proxy state (when localProxyEnabled)
  const [proxyStatus, setProxyStatus] = useState<LocalProxyStatus | null>(null);
  const [proxyBusy, setProxyBusy] = useState(false);

  // Relay probe state (when !localProxyEnabled)
  const [probeMap, setProbeMap] = useState<Record<string, ProbeNodeResult>>({});
  const [probing, setProbing] = useState(false);

  // Desktop shell switches
  const [switches, setSwitches] = useState<ShellSwitches>({
    petVisible: true,
    petClickThrough: true,
    lightweightMode: true,
    alwaysOnTop: true,
    autostart: false,
  });

  const sortedPlats = useMemo(
    () => sortPlatformsByTier(state?.platforms ?? [], platformOrder),
    [state?.platforms, platformOrder],
  );

  const visiblePlats = useMemo<PlatformInfo[]>(() => {
    const resolved = resolveSidebarApps(sortedPlats, sidebarAppPrefs);
    if (resolved.visible.length > 0) return resolved.visible;
    const installed = sortedPlats.primary.filter((p) => p.installed || p.configured);
    return installed.length > 0 ? installed : sortedPlats.all.slice(0, 8);
  }, [sortedPlats, sidebarAppPrefs]);

  const activePlat = useMemo<PlatformInfo | null>(() => {
    if (!visiblePlats.length) return null;
    return visiblePlats.find((p) => p.id === selectedPlatform) ?? visiblePlats[0];
  }, [visiblePlats, selectedPlatform]);

  // Sync shell switches when inside Tauri desktop shell
  const loadShellSwitches = useCallback(() => {
    if (!inDesktop) return;
    void shellInvoke<ShellSwitches>('tray_popover_get_state')
      .then((res) => {
        if (res) setSwitches(res);
      })
      .catch(() => {});
  }, [inDesktop]);

  useEffect(() => {
    loadShellSwitches();
  }, [loadShellSwitches]);

  // Hydrate key billing cache instantly on mount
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
          for (const [kid, item] of Object.entries(res.items ?? {})) {
            const parsed = toBillingEntry(item?.billing, item?.cachedAt);
            if (parsed) next[kid] = parsed;
          }
          return next;
        });
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);

  // Load local proxy status when enabled
  const loadProxyStatus = useCallback(async () => {
    if (!localProxyEnabled) return;
    try {
      const res = await apiGet<LocalProxyStatus>('/api/local-proxy/status');
      if (res) setProxyStatus(res);
    } catch {
      // non-blocking
    }
  }, [localProxyEnabled]);

  useEffect(() => {
    if (localProxyEnabled) void loadProxyStatus();
  }, [localProxyEnabled, loadProxyStatus, tab]);

  // Load usage total for current platform or all platforms
  const insightsClient = useMemo(() => {
    if (usageScope === 'all') return 'all';
    const pid = activePlat?.id || 'all';
    return SUPPORTED_INSIGHTS_CLIENTS.has(pid) ? pid : 'all';
  }, [usageScope, activePlat?.id]);

  const loadUsage = useCallback(
    async (force = false) => {
      setUsageLoading(true);
      try {
        const qs = new URLSearchParams({
          client: insightsClient,
          range,
          ...(force ? { force: '1' } : {}),
        });
        const res = await apiGet<{ ok?: boolean; kpi?: InsightsSummary }>(`/api/insights?${qs.toString()}`);
        if (res?.ok && res.kpi) {
          setUsageKpi(res.kpi);
        }
      } catch {
        // non-blocking
      } finally {
        setUsageLoading(false);
      }
    },
    [insightsClient, range],
  );

  useEffect(() => {
    void loadUsage(false);
  }, [loadUsage]);

  // Strict per-platform accounts & API keys
  const platOfficials = useMemo<OfficialAccount[]>(() => {
    if (!activePlat || !OFFICIAL_PLATFORMS.has(activePlat.id)) return [];
    return (state?.officialAccounts ?? []).filter((a) => a.platform === activePlat.id);
  }, [activePlat, state?.officialAccounts]);

  const platKeys = useMemo<KeyEntry[]>(() => {
    if (!activePlat) return [];
    const pid = activePlat.id.toLowerCase();
    const activeKeyId = activePlat.keyId || activePlat.effectiveKeyId || '';
    const isOff = activePlat.mode === 'official';
    return (state?.keys ?? []).filter((k) => {
      const isAct =
        (!isOff && Boolean(activePlat.configured) && activeKeyId === k.id) ||
        (!isOff && pid === 'antigravity' && activeKeyId === k.id);
      const owner = (k.ownerPlatform || '').trim().toLowerCase();
      return owner === pid || isAct;
    });
  }, [activePlat, state?.keys]);

  const activeOfficial = useMemo<OfficialAccount | null>(() => {
    if (!activePlat || activePlat.mode !== 'official') return null;
    const activeOffId =
      state?.activeOfficialAccounts?.[activePlat.id] || activePlat.activeOfficialAccountId || '';
    const matched = platOfficials.find((a) => (activeOffId ? a.id === activeOffId : Boolean(a.active)));
    if (matched) return matched;
    // Fallback: if platform is in official mode with synced accounts but active flag wasn't stamped, show the best synced official account
    return (
      platOfficials.find((a) => a.quota?.status === 'ok' && (a.quota.buckets?.length ?? 0) > 0) ??
      null
    );
  }, [activePlat, platOfficials, state?.activeOfficialAccounts]);

  const activeKey = useMemo<KeyEntry | null>(() => {
    if (!activePlat || activePlat.mode === 'official') return null;
    const kid = activePlat.keyId || activePlat.effectiveKeyId || '';
    if (!kid) return null;
    return platKeys.find((k) => k.id === kid) ?? null;
  }, [activePlat, platKeys]);

  // Refresh active key live balance if missing from cache
  useEffect(() => {
    if (!activeKey || billingMap[activeKey.id]?.ok) return;
    let cancelled = false;
    void apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(activeKey.id)}`)
      .then((res) => {
        if (cancelled) return;
        const parsed = toBillingEntry(res);
        if (parsed) {
          setBillingMap((prev) => ({ ...prev, [activeKey.id]: parsed }));
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [activeKey, billingMap]);

  const activeKeyTitle = useMemo(() => {
    if (!activeKey) return '';
    const lbl = (activeKey.label || '').trim();
    if (lbl && lbl !== '未命名 API Key' && lbl !== activeKey.mask) return lbl;
    return cleanHost(activeKey.baseUrl || state?.endpoint) || activeKey.mask || 'API Key';
  }, [activeKey, state?.endpoint]);

  const activeKeySub = useMemo(() => {
    if (!activeKey) return '';
    const host = cleanHost(activeKey.baseUrl || state?.endpoint);
    if (host && host !== activeKeyTitle) return host;
    return activeKey.mask || '';
  }, [activeKey, activeKeyTitle, state?.endpoint]);

  const totalChoices = platOfficials.length + platKeys.length + (activePlat ? 1 : 0);

  const handleExitMini = async () => {
    const res = await windowToggleMini();
    if (typeof res.mini === 'boolean') {
      setMiniMode(res.mini);
    } else {
      setMiniMode(false);
    }
  };

  const handleTopBarMouseDown = (e: React.MouseEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    const target = e.target as HTMLElement | null;
    if (target?.closest('button, a, input, [role="button"], [role="switch"]')) return;
    windowDrag();
  };

  const handleRefreshActive = async () => {
    if (!activePlat || busyId) return;
    setBusyId('refresh');
    try {
      if (activeOfficial) {
        await apiPost('/api/official-accounts/refresh', {
          id: activeOfficial.id,
          platform: activeOfficial.platform,
        });
        await refreshState();
      } else if (activeKey) {
        const res = await apiGet<BillingResponse>(
          `/api/billing?keyId=${encodeURIComponent(activeKey.id)}&force=1`,
        );
        const parsed = toBillingEntry(res);
        if (parsed) {
          setBillingMap((prev) => ({ ...prev, [activeKey.id]: parsed }));
        }
      } else {
        await refreshState();
      }
      void loadUsage(true);
      pushToast({ text: '已刷新实时额度与用量', tone: 'ok', durationMs: 1800 });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '刷新失败', tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleSwitchOfficial = async (acc: OfficialAccount) => {
    if (busyId) return;
    setBusyId(`off:${acc.id}`);
    try {
      await apiPost('/api/official-accounts/switch', {
        platform: acc.platform,
        id: acc.id,
      });
      await refreshState();
      setSwitcherOpen(false);
      pushToast({ text: `已切至 ${acc.email || acc.label || '官方账号'}`, tone: 'ok', durationMs: 2000 });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '切换失败', tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleSwitchKey = async (k: KeyEntry) => {
    if (!activePlat || busyId) return;
    setBusyId(`key:${k.id}`);
    try {
      if (activePlat.id === 'antigravity') {
        await apiPost('/api/mode', { mode: 'gateway' });
        await apiPost('/api/platform/bind-key', { platform: 'antigravity', keyId: k.id });
      } else {
        const payload: Record<string, unknown> = { platform: activePlat.id, keyId: k.id, sync: true };
        if (activePlat.id === 'magpie') {
          payload.magpieMode = 'deeplink';
          payload.includeKey = true;
        }
        await apiPost('/api/platform/apply', payload);
      }
      await refreshState();
      setSwitcherOpen(false);
      pushToast({
        text: `已切至 ${k.label || cleanHost(k.baseUrl) || k.mask}`,
        tone: 'ok',
        durationMs: 2000,
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '切换失败', tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleSwitchNative = async () => {
    if (!activePlat || busyId) return;
    setBusyId('native');
    try {
      if (activePlat.id === 'antigravity') {
        await apiPost('/api/mode', { mode: 'official' });
      } else {
        await apiPost('/api/platform/restore', { platform: activePlat.id, sync: true });
      }
      await refreshState();
      setSwitcherOpen(false);
      pushToast({ text: `${activePlat.name} 已切回官方直连`, tone: 'ok', durationMs: 2000 });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '恢复失败', tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  // Local proxy toggle (when localProxyEnabled)
  const handleToggleLocalProxy = async (nextOn: boolean) => {
    if (proxyBusy || !localProxyEnabled) return;
    setProxyBusy(true);
    try {
      const res = await apiPost<LocalProxyStatus>(
        nextOn ? '/api/local-proxy/start' : '/api/local-proxy/stop',
        {},
      );
      if (res.ok === false) throw new Error(res.error || '操作失败');
      setProxyStatus(res);
      pushToast({
        text: res.running ? `本地网关已启动：${res.endpoint}` : '本地网关已停止',
        tone: 'ok',
        durationMs: 2000,
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '网关操作失败', tone: 'err' });
    } finally {
      setProxyBusy(false);
    }
  };

  const handleChangeProxyStrategy = async (strategy: 'smart-quota' | 'round-robin' | 'sticky') => {
    if (proxyBusy || !localProxyEnabled) return;
    setProxyBusy(true);
    try {
      const res = await apiPost<LocalProxyStatus>('/api/local-proxy/config', {
        port: proxyStatus?.port || state?.brand?.localProxyDefaultPort || 8317,
        strategy,
      });
      if (res.ok === false) throw new Error(res.error || '更新失败');
      setProxyStatus(res);
      pushToast({ text: '已更新本地网关路由策略', tone: 'ok', durationMs: 1800 });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '更新失败', tone: 'err' });
    } finally {
      setProxyBusy(false);
    }
  };

  // Current selected platform mode (follows activePlat dynamically — NEVER hardcoded to Antigravity!)
  const activeIsGateway = Boolean(
    activePlat &&
      (activePlat.id === 'antigravity'
        ? activePlat.mode !== 'official'
        : activePlat.mode !== 'official' && Boolean(activeKey || activePlat.configured)),
  );

  const handleSetActivePlatMode = async (mode: 'official' | 'gateway') => {
    if (!activePlat || busyId) return;
    setBusyId(`platmode:${mode}`);
    try {
      if (activePlat.id === 'antigravity') {
        await apiPost('/api/mode', { mode });
        if (mode === 'gateway' && !activeKey && platKeys[0]) {
          await apiPost('/api/platform/bind-key', { platform: 'antigravity', keyId: platKeys[0].id });
        }
        await refreshState();
        pushToast({
          text: mode === 'gateway' ? 'Antigravity 已切换为网关模式' : 'Antigravity 已切换为官方模式',
          tone: 'ok',
          durationMs: 2000,
        });
      } else if (mode === 'official') {
        await apiPost('/api/platform/restore', { platform: activePlat.id, sync: true });
        await refreshState();
        pushToast({ text: `${activePlat.name} 已切换为官方直连`, tone: 'ok', durationMs: 2000 });
      } else {
        const targetKey = activeKey || platKeys[0];
        if (!targetKey) {
          pushToast({
            text: `${activePlat.name} 尚未配置专属 API Key，请展开主窗口添加`,
            tone: 'warn',
            durationMs: 2600,
          });
          return;
        }
        const payload: Record<string, unknown> = {
          platform: activePlat.id,
          keyId: targetKey.id,
          sync: true,
        };
        if (activePlat.id === 'magpie') {
          payload.magpieMode = 'deeplink';
          payload.includeKey = true;
        }
        await apiPost('/api/platform/apply', payload);
        await refreshState();
        pushToast({
          text: `${activePlat.name} 已切换为网关模式（${targetKey.label || cleanHost(targetKey.baseUrl) || targetKey.mask}）`,
          tone: 'ok',
          durationMs: 2000,
        });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '切换模式失败', tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleProbeNodes = async () => {
    if (probing) return;
    setProbing(true);
    try {
      const res = await apiPost<{ nodes?: ProbeNodeResult[] }>('/api/probe', {});
      const map: Record<string, ProbeNodeResult> = {};
      for (const n of res.nodes ?? []) map[n.url] = n;
      setProbeMap(map);
      await refreshState();
      pushToast({ text: '网关线路测速完成', tone: 'ok', durationMs: 1800 });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '测速失败', tone: 'err' });
    } finally {
      setProbing(false);
    }
  };

  const handlePinNode = async (url: string) => {
    try {
      await apiPost('/api/pin', { url, kind: 'endpoint' });
      await refreshState();
      pushToast({
        text: url ? `已固定线路 ${cleanHost(url)}` : '已恢复自动优选线路',
        tone: 'ok',
        durationMs: 1800,
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '操作失败', tone: 'err' });
    }
  };

  // Shell switch handlers
  const handleToggleTop = () => {
    if (!inDesktop) return;
    void shellInvoke<boolean>('tray_popover_toggle_top')
      .then((next) => {
        setSwitches((prev) => ({ ...prev, alwaysOnTop: Boolean(next) }));
        pushToast({ text: next ? '窗口已置顶' : '已取消置顶', tone: 'ok', durationMs: 1600 });
      })
      .catch(() => {});
  };

  const handleTogglePet = (next: boolean) => {
    setSwitches((prev) => ({ ...prev, petVisible: next }));
    if (inDesktop) {
      void shellInvoke(next ? 'pet_show' : 'pet_hide').catch(() => {});
    }
  };

  const handleToggleClickThrough = (next: boolean) => {
    setSwitches((prev) => ({ ...prev, petClickThrough: next }));
    if (inDesktop) {
      void shellInvoke('pet_set_click_through', { enabled: next }).catch(() => {});
    }
  };

  const handleToggleLightweight = (next: boolean) => {
    setSwitches((prev) => ({ ...prev, lightweightMode: next }));
    if (inDesktop) {
      void shellInvoke('tray_popover_set_lightweight', { enabled: next }).catch(() => {});
    }
  };

  const handleToggleDark = (nextDark: boolean) => {
    setAppearance({ mode: nextDark ? 'dark' : 'light' });
  };

  const handleCopyText = (text: string, label: string) => {
    if (!text) return;
    void navigator.clipboard?.writeText(text).then(
      () => pushToast({ text: `已复制${label}`, tone: 'ok', durationMs: 1600 }),
      () => pushToast({ text: '复制失败', tone: 'warn' }),
    );
  };

  const handleOpenFullGateway = async () => {
    await handleExitMini();
    if (localProxyEnabled) {
      setLocalProxyDrawerOpen(true);
    } else {
      openSettingsModal('ext');
    }
  };

  const activeQuotaRows = useMemo(() => {
    if (!activeOfficial || !activePlat) return [];
    return groupBucketsIntoFamilies(activePlat.id, activeOfficial.quota?.buckets ?? []);
  }, [activeOfficial, activePlat]);

  const hasAgDualFamilies = useMemo(() => {
    if (!activeOfficial || activePlat?.id !== 'antigravity') return false;
    const bs = activeOfficial.quota?.buckets ?? [];
    const hasG = bs.some((b) => /gemini/i.test(`${b.key} ${b.label}`));
    const hasC = bs.some((b) => /(claude|3p)/i.test(`${b.key} ${b.label}`));
    return hasG && hasC;
  }, [activeOfficial, activePlat]);

  const activeSplitArcs = useMemo(() => {
    if (!activeOfficial || !activePlat) return [];
    return buildOfficialSplitArcs(
      activeOfficial.id,
      activePlat.id,
      activeOfficial.quota?.buckets ?? [],
      hasAgDualFamilies ? agRingFamily : undefined,
    );
  }, [activeOfficial, activePlat, hasAgDualFamilies, agRingFamily]);

  const activeKeyBilling = activeKey ? billingMap[activeKey.id] : null;
  const activeKeyPlanBadge = useMemo(() => {
    const p = (activeKeyBilling?.planName || '').trim();
    if (!p || p === '钱包余额' || p === '余额') return '';
    return p;
  }, [activeKeyBilling?.planName]);
  const activeTier = activeOfficial ? resolveOfficialTierInfo(activeOfficial) : null;
  const isOfficialExpired = activeOfficial?.quota?.status === 'expired';

  const endpoints = useMemo<string[]>(() => {
    const set = new Set<string>();
    if (state?.endpoint) set.add(state.endpoint);
    for (const u of state?.endpoints ?? []) if (u) set.add(u);
    for (const u of state?.officialSites ?? []) if (u) set.add(u);
    for (const u of state?.customSites ?? []) if (u) set.add(u);
    return [...set];
  }, [state?.endpoint, state?.endpoints, state?.officialSites, state?.customSites]);

  const gatewayActiveDot = localProxyEnabled ? Boolean(proxyStatus?.running) : activeIsGateway;

  return (
    <div className="mc-shell" data-testid="mini-cockpit-shell">
      {RESIZE_EDGES.map((edge) => (
        <div
          key={edge}
          className={`ohlao-rz ohlao-rz-${edge}`}
          onMouseDown={() => windowResize(edge)}
          aria-hidden="true"
        />
      ))}

      {/* Slim draggable mini titlebar */}
      <header
        className="mc-topbar ui-window-drag"
        onMouseDown={handleTopBarMouseDown}
        onDoubleClick={() => void handleExitMini()}
      >
        <div className="mc-brand">
          <span className="mc-brand-dot" aria-hidden="true" />
          <span className="mc-brand-name">{brandName}</span>
          <span className="mc-brand-pill">略缩屏</span>
        </div>
        <div className="mc-top-acts">
          <button
            type="button"
            className="mc-winbtn is-expand"
            data-testid="mini-exit-btn"
            title="展开完整主窗口"
            aria-label="展开完整主窗口"
            onClick={() => void handleExitMini()}
          >
            <Maximize2 size={12.5} strokeWidth={1.85} />
          </button>
          <button
            type="button"
            className="mc-winbtn"
            title="最小化"
            aria-label="最小化"
            onClick={windowMinimize}
          >
            <Minus size={13} strokeWidth={1.8} />
          </button>
          <button
            type="button"
            className="mc-winbtn close"
            title="收起至托盘"
            aria-label="收起至托盘"
            onClick={() => windowHideTray(state?.os)}
          >
            <X size={13.5} strokeWidth={1.8} />
          </button>
        </div>
      </header>

      {/* Scrollable Horizontal Platform Switcher */}
      <nav className="mc-plat-strip" aria-label="切换平台">
        {visiblePlats.map((p) => {
          const isCur = activePlat?.id === p.id;
          const isOff = p.mode === 'official';
          const tone = isOff ? 'blue' : p.configured ? 'ok' : 'idle';
          return (
            <button
              key={p.id}
              type="button"
              className={`mc-plat-pill${isCur ? ' is-active' : ''}`}
              aria-pressed={isCur}
              onClick={() => {
                void selectPlatform(p.id);
                setSwitcherOpen(false);
              }}
            >
              <PlatformLogo id={p.id} size={15} plain title={p.name} />
              <span className="mc-plat-name">{p.name}</span>
              <span className={`mc-status-dot is-${tone}`} aria-hidden="true" />
            </button>
          );
        })}
      </nav>

      {/* 2-Mode Switcher: 账号额度 | 本地网关 / 网关模式 */}
      <div className="mc-mode-bar" role="tablist" aria-label="略缩屏模式">
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'account'}
          className={`mc-mode-tab${tab === 'account' ? ' is-active' : ''}`}
          data-testid="mini-tab-account"
          onClick={() => setTab('account')}
        >
          <span>账号额度</span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'gateway'}
          className={`mc-mode-tab${tab === 'gateway' ? ' is-active' : ''}`}
          data-testid="mini-tab-gateway"
          onClick={() => setTab('gateway')}
        >
          {localProxyEnabled ? (
            <Network size={13} strokeWidth={1.9} />
          ) : (
            <Globe size={13} strokeWidth={1.9} />
          )}
          <span>{localProxyEnabled ? '本地网关' : '网关模式'}</span>
          <span
            className={`mc-status-dot ${gatewayActiveDot ? 'is-ok' : 'is-idle'}`}
            aria-hidden="true"
          />
        </button>
      </div>

      {/* Main Compact Scroll Area */}
      <main className="mc-body">
        {tab === 'account' ? (
          <>
            {/* 1. Single Active Account Quota / Balance Hero Card */}
            <section className="mc-card mc-hero-card" aria-label="当前账号额度与余额">
              <div className="mc-hero-head">
                <div className="mc-hero-id">
                  {activePlat && <PlatformLogo id={activePlat.id} size={20} plain />}
                  <div className="mc-hero-titles">
                    <div className="mc-hero-name" title={activeOfficial?.email || activeKeyTitle || '官方直连'}>
                      {activeOfficial
                        ? activeOfficial.email || activeOfficial.label || '官方账号'
                        : activeKey
                          ? activeKeyTitle
                          : '官方原生直连'}
                    </div>
                    <div className="mc-hero-sub">
                      {activeOfficial ? (
                        <span className={`mc-tier-pill is-${activeTier?.tone || 'unknown'}`}>
                          {activeTier?.tier ? formatCompactTierLabel(activeTier.tier) : '官方订阅'}
                        </span>
                      ) : activeKey ? (
                        <span className="mc-host-tag">{activeKeySub || activeKey.mask}</span>
                      ) : (
                        <span className="mc-host-tag">
                          {platOfficials.length > 0
                            ? `官方模式 · ${platOfficials.length} 个账号可切换`
                            : '本地原生配置'}
                        </span>
                      )}
                    </div>
                  </div>
                </div>

                <div className="mc-hero-acts">
                  <button
                    type="button"
                    className={`mc-ico-btn${busyId === 'refresh' ? ' is-spin' : ''}`}
                    title="刷新额度与余额"
                    aria-label="刷新额度与余额"
                    disabled={Boolean(busyId)}
                    onClick={() => void handleRefreshActive()}
                  >
                    <RefreshCw size={13} strokeWidth={1.9} />
                  </button>
                  <button
                    type="button"
                    className={`mc-switch-trigger${switcherOpen ? ' is-open' : ''}`}
                    data-testid="mini-switch-account-btn"
                    onClick={() => setSwitcherOpen((v) => !v)}
                  >
                    <span>切换 ({totalChoices})</span>
                    {switcherOpen ? <ChevronUp size={12.5} /> : <ChevronDown size={12.5} />}
                  </button>
                </div>
              </div>

              {/* Hero Value Area: EITHER Official Quota Bars OR API Wallet Balance OR Native Status */}
              {activeOfficial ? (
                isOfficialExpired ? (
                  <div className="mc-expired-box">
                    <div className="mc-expired-msg">
                      <AlertTriangle size={14} />
                      <span>官方令牌已过期，需重新授权</span>
                    </div>
                    <button
                      type="button"
                      className="mc-reauth-btn"
                      onClick={() =>
                        openOfficialModal(activeOfficial.platform, {
                          accountId: activeOfficial.id,
                          email: activeOfficial.email || activeOfficial.label,
                        })
                      }
                    >
                      重新授权
                    </button>
                  </div>
                ) : activeSplitArcs.length > 0 ? (
                  <div className="mc-arc-hero">
                    {hasAgDualFamilies && (
                      <div className="mc-arc-fam-pills" role="tablist" aria-label="模型家族配额">
                        <button
                          type="button"
                          role="tab"
                          aria-selected={agRingFamily === 'gemini'}
                          className={`mc-arc-fam-pill${agRingFamily === 'gemini' ? ' is-active' : ''}`}
                          onClick={() => setAgRingFamily('gemini')}
                        >
                          <PlatformLogo id="gemini" size={12} plain />
                          <span>Gemini</span>
                        </button>
                        <button
                          type="button"
                          role="tab"
                          aria-selected={agRingFamily === 'claude'}
                          className={`mc-arc-fam-pill${agRingFamily === 'claude' ? ' is-active' : ''}`}
                          onClick={() => setAgRingFamily('claude')}
                        >
                          <PlatformLogo id="claude" size={12} plain />
                          <span>Claude</span>
                        </button>
                      </div>
                    )}
                    <UiSplitArcChart
                      className="mc-split-arc"
                      variant="bare"
                      arcs={activeSplitArcs}
                      size={108}
                      strokeWidth={9}
                      thresholdMode="remaining"
                      center={
                        <PlatformLogo
                          id={
                            hasAgDualFamilies && agRingFamily === 'claude'
                              ? 'claude'
                              : activePlat?.id || 'antigravity'
                          }
                          size={24}
                          plain
                        />
                      }
                    />
                  </div>
                ) : activeQuotaRows.length > 0 ? (
                  <div className="mc-quota-list">
                    {activeQuotaRows.map((row) => (
                      <div key={row.id} className="mc-qrow">
                        <div className="mc-qfam">
                          <PlatformLogo id={row.logoId} size={14} plain />
                          <span>{row.name}</span>
                        </div>
                        <div className="mc-qwins">
                          {row.windows.map((w, idx) => (
                            <div key={`${row.id}-${idx}`} className="mc-qwin">
                              <div className="mc-qwin-top">
                                <span className="mc-qwin-lbl">{w.label}</span>
                                <span className={`mc-qwin-pct is-${w.level}`}>
                                  {w.pct != null ? `${w.pct}%` : '—'}
                                </span>
                              </div>
                              <div className="mc-qbar-track">
                                <div
                                  className={`mc-qbar-fill is-${w.level}`}
                                  style={{ width: `${w.pct ?? 0}%` }}
                                />
                              </div>
                              <div className="mc-qwin-sub">{w.subLabel}</div>
                            </div>
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                ) : (
                  <div className="mc-direct-state">
                    <div className="mc-direct-title">已接入官方账号</div>
                    <div className="mc-direct-sub">点击右上角刷新同步实时额度</div>
                  </div>
                )
              ) : activeKey ? (
                <div className="mc-balance-box">
                  <div className="mc-balance-head">
                    <span className="mc-balance-kicker">钱包余额</span>
                    {activeKeyBilling?.checkedAt && (
                      <span className="mc-balance-time">{activeKeyBilling.checkedAt} 同步</span>
                    )}
                  </div>
                  <div className="mc-balance-num">
                    <span className="mc-balance-whole">
                      {activeKeyBilling?.ok ? activeKeyBilling.amountWhole : '读取中…'}
                    </span>
                    {activeKeyBilling?.amountFrac && (
                      <span className="mc-balance-frac">{activeKeyBilling.amountFrac}</span>
                    )}
                  </div>
                  {(activeKeyPlanBadge || (activeKey.mask && activeKey.mask !== activeKeySub && activeKey.mask !== activeKeyTitle)) && (
                    <div className="mc-balance-pills">
                      {activeKey.mask && activeKey.mask !== activeKeySub && activeKey.mask !== activeKeyTitle && (
                        <span className="mc-meta-pill is-mono">{activeKey.mask}</span>
                      )}
                      {activeKeyPlanBadge && (
                        <span className="mc-meta-pill is-ok">{activeKeyPlanBadge}</span>
                      )}
                    </div>
                  )}
                </div>
              ) : (
                <div className="mc-direct-state">
                  <div className="mc-direct-title">官方直连</div>
                  <div className="mc-direct-sub">
                    当前使用 {activePlat?.name || '客户端'} 本地原生配置
                  </div>
                </div>
              )}

              {/* Inline 1-Click Account / Key Switcher Sheet */}
              {switcherOpen && activePlat && (
                <div className="mc-switcher-list" role="listbox" aria-label="快速切换账号">
                  {platOfficials.map((acc) => {
                    const isAct = activeOfficial?.id === acc.id;
                    const minP = officialMinPct(acc);
                    const tInfo = resolveOfficialTierInfo(acc);
                    return (
                      <button
                        key={`off:${acc.id}`}
                        type="button"
                        role="option"
                        aria-selected={isAct}
                        className={`mc-sw-item${isAct ? ' is-active' : ''}`}
                        disabled={Boolean(busyId)}
                        onClick={() => void handleSwitchOfficial(acc)}
                      >
                        <span className="mc-status-dot is-blue" />
                        <span className="mc-sw-title">{acc.email || acc.label || '官方账号'}</span>
                        <span className="mc-sw-metric">
                          {tInfo.tier ? formatCompactTierLabel(tInfo.tier) : '官方'}
                          {minP != null ? ` ${minP}%` : ''}
                        </span>
                        {isAct && <Check size={13} className="mc-sw-chk" />}
                      </button>
                    );
                  })}

                  {platKeys.map((k) => {
                    const isAct = activeKey?.id === k.id;
                    const kb = billingMap[k.id];
                    return (
                      <button
                        key={`key:${k.id}`}
                        type="button"
                        role="option"
                        aria-selected={isAct}
                        className={`mc-sw-item${isAct ? ' is-active' : ''}`}
                        disabled={Boolean(busyId)}
                        onClick={() => void handleSwitchKey(k)}
                      >
                        <span className="mc-status-dot is-ok" />
                        <span className="mc-sw-title">
                          {k.label || cleanHost(k.baseUrl) || k.mask}
                        </span>
                        <span className="mc-sw-metric">
                          {kb?.ok ? kb.fullText : k.mask}
                        </span>
                        {isAct && <Check size={13} className="mc-sw-chk" />}
                      </button>
                    );
                  })}

                  <button
                    type="button"
                    role="option"
                    aria-selected={!activeOfficial && !activeKey}
                    className={`mc-sw-item${!activeOfficial && !activeKey ? ' is-active' : ''}`}
                    disabled={Boolean(busyId)}
                    onClick={() => void handleSwitchNative()}
                  >
                    <span className="mc-status-dot is-idle" />
                    <span className="mc-sw-title">官方原生直连</span>
                    <span className="mc-sw-metric">本地默认</span>
                    {!activeOfficial && !activeKey && <Check size={13} className="mc-sw-chk" />}
                  </button>
                </div>
              )}
            </section>

            {/* 2. Compact Usage Total Card with Range + Scope Switch */}
            <section className="mc-card mc-usage-card" aria-label="用量总量统计">
              <div className="mc-sec-head">
                <button
                  type="button"
                  className="mc-scope-pill"
                  title="点击切换当前平台 / 全部应用汇总"
                  onClick={() => setUsageScope((s) => (s === 'platform' ? 'all' : 'platform'))}
                >
                  <span>{usageScope === 'all' ? '全部应用' : activePlat?.name || '当前端'}</span>
                </button>
                <div className="mc-range-seg" role="tablist" aria-label="统计周期">
                  {RANGE_TABS.map((r) => (
                    <button
                      key={r.id}
                      type="button"
                      role="tab"
                      aria-selected={range === r.id}
                      className={`mc-range-btn${range === r.id ? ' is-active' : ''}`}
                      onClick={() => setRange(r.id)}
                    >
                      {r.label}
                    </button>
                  ))}
                </div>
              </div>

              <div className="mc-kpi-row">
                <div className="mc-kpi-cell">
                  <span className="mc-kpi-lbl">总 Token</span>
                  <span className="mc-kpi-val is-accent">
                    {usageLoading && !usageKpi ? '—' : formatCnTokens(usageKpi?.totalTokens)}
                  </span>
                </div>
                <div className="mc-kpi-cell">
                  <span className="mc-kpi-lbl">
                    {(usageKpi?.estimatedCostUsd ?? 0) > 0 ? '估算费用' : '缓存命中'}
                  </span>
                  <span className="mc-kpi-val">
                    {usageLoading && !usageKpi
                      ? '—'
                      : (usageKpi?.estimatedCostUsd ?? 0) > 0
                        ? formatUsdCompact(usageKpi?.estimatedCostUsd)
                        : `${Number(usageKpi?.cacheHitRate ?? 0).toFixed(1)}%`}
                  </span>
                </div>
                <div className="mc-kpi-cell">
                  <span className="mc-kpi-lbl">调用轮次</span>
                  <span className="mc-kpi-val">
                    {usageLoading && !usageKpi
                      ? '—'
                      : (usageKpi?.totalTurns ?? usageKpi?.totalSessions ?? 0).toLocaleString('en-US')}
                  </span>
                </div>
              </div>
            </section>

            {/* 3. Quick Switches Card */}
            <section className="mc-card mc-switches-card" aria-label="快捷开关">
              <div className="mc-switch-grid">
                {localProxyEnabled ? (
                  <div className="mc-sw-cell">
                    <span className="mc-sw-lbl">
                      <Network size={13.5} />
                      <span>本地网关</span>
                    </span>
                    <UiSwitch
                      label="本地网关"
                      hideLabel
                      checked={Boolean(proxyStatus?.running)}
                      onCheckedChange={(v) => void handleToggleLocalProxy(v)}
                    />
                  </div>
                ) : (
                  activePlat && (
                    <div className="mc-sw-cell">
                      <span className="mc-sw-lbl">
                        <Globe size={13.5} />
                        <span>网关模式</span>
                      </span>
                      <UiSwitch
                        label={`${activePlat.name} 网关模式`}
                        hideLabel
                        checked={activeIsGateway}
                        onCheckedChange={(v) => void handleSetActivePlatMode(v ? 'gateway' : 'official')}
                      />
                    </div>
                  )
                )}

                <div className="mc-sw-cell">
                  <span className="mc-sw-lbl">
                    <Moon size={13.5} />
                    <span>深色模式</span>
                  </span>
                  <UiSwitch
                    label="深色模式"
                    hideLabel
                    checked={resolvedMode === 'dark'}
                    onCheckedChange={handleToggleDark}
                  />
                </div>

                {inDesktop && (
                  <>
                    <div className="mc-sw-cell">
                      <span className="mc-sw-lbl">
                        <Pin size={13.5} />
                        <span>窗口置顶</span>
                      </span>
                      <UiSwitch
                        label="窗口置顶"
                        hideLabel
                        checked={switches.alwaysOnTop}
                        onCheckedChange={handleToggleTop}
                      />
                    </div>

                    <div className="mc-sw-cell">
                      <span className="mc-sw-lbl">
                        <Sparkles size={13.5} />
                        <span>桌面宠物</span>
                      </span>
                      <UiSwitch
                        label="桌面宠物"
                        hideLabel
                        checked={switches.petVisible}
                        onCheckedChange={handleTogglePet}
                      />
                    </div>

                    <div className="mc-sw-cell">
                      <span className="mc-sw-lbl">
                        <MousePointerClick size={13.5} />
                        <span>桌宠穿透</span>
                      </span>
                      <UiSwitch
                        label="桌宠穿透"
                        hideLabel
                        checked={switches.petClickThrough}
                        onCheckedChange={handleToggleClickThrough}
                      />
                    </div>

                    <div className="mc-sw-cell">
                      <span className="mc-sw-lbl">
                        <Feather size={13.5} />
                        <span>轻量驻留</span>
                      </span>
                      <UiSwitch
                        label="轻量驻留"
                        hideLabel
                        checked={switches.lightweightMode}
                        onCheckedChange={handleToggleLightweight}
                      />
                    </div>
                  </>
                )}
              </div>
            </section>
          </>
        ) : (
          /* Tab 2: Local Gateway / Relay Gateway Mode */
          <div className="mc-gw-stack">
            {localProxyEnabled ? (
              <>
                <section className="mc-card mc-gw-card">
                  <div className="mc-gw-head">
                    <div>
                      <div className="mc-gw-title">本地聚合网关</div>
                      <div className="mc-gw-mono">
                        {proxyStatus?.endpoint ||
                          `http://127.0.0.1:${state?.brand?.localProxyDefaultPort || 8317}/v1`}
                      </div>
                    </div>
                    <UiSwitch
                      label="启停本地网关"
                      hideLabel
                      checked={Boolean(proxyStatus?.running)}
                      onCheckedChange={(v) => void handleToggleLocalProxy(v)}
                    />
                  </div>

                  <div className="mc-gw-btn-row">
                    <button
                      type="button"
                      className="mc-mini-btn"
                      onClick={() =>
                        handleCopyText(
                          proxyStatus?.endpoint ||
                            `http://127.0.0.1:${state?.brand?.localProxyDefaultPort || 8317}/v1`,
                          '网关地址',
                        )
                      }
                    >
                      <Copy size={12} />
                      <span>复制地址</span>
                    </button>
                    {proxyStatus?.clientKey && (
                      <button
                        type="button"
                        className="mc-mini-btn"
                        onClick={() => handleCopyText(proxyStatus.clientKey || '', '本地密钥')}
                      >
                        <Copy size={12} />
                        <span>复制密钥</span>
                      </button>
                    )}
                  </div>
                </section>

                <section className="mc-card mc-gw-card">
                  <div className="mc-sec-title">调度策略</div>
                  <div className="mc-seg-3">
                    {(
                      [
                        { id: 'smart-quota', label: '余量优先' },
                        { id: 'round-robin', label: '轮询' },
                        { id: 'sticky', label: '固定主力号' },
                      ] as const
                    ).map((s) => (
                      <button
                        key={s.id}
                        type="button"
                        className={`mc-seg-btn${proxyStatus?.strategy === s.id ? ' is-active' : ''}`}
                        disabled={proxyBusy}
                        onClick={() => void handleChangeProxyStrategy(s.id)}
                      >
                        {s.label}
                      </button>
                    ))}
                  </div>

                  {proxyStatus?.stats && (
                    <div className="mc-kpi-row mc-gw-stats">
                      <div className="mc-kpi-cell">
                        <span className="mc-kpi-lbl">总请求</span>
                        <span className="mc-kpi-val">{proxyStatus.stats.totalRequests}</span>
                      </div>
                      <div className="mc-kpi-cell">
                        <span className="mc-kpi-lbl">自动容灾</span>
                        <span className="mc-kpi-val">{proxyStatus.stats.failovers}</span>
                      </div>
                      <div className="mc-kpi-cell">
                        <span className="mc-kpi-lbl">缓存命中</span>
                        <span className="mc-kpi-val">
                          {proxyStatus.stats.cacheHitPct.toFixed(0)}%
                        </span>
                      </div>
                    </div>
                  )}
                </section>
              </>
            ) : (
              <>
                {/* Dynamic per-platform Official vs Gateway switch + per-platform API keys + relay nodes */}
                {activePlat && (
                  <section className="mc-card mc-gw-card">
                    <div className="mc-gw-head">
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                        <PlatformLogo id={activePlat.id} size={18} plain />
                        <div style={{ minWidth: 0 }}>
                          <div className="mc-gw-title">{activePlat.name} 接入模式</div>
                          <div className="mc-gw-sub">
                            {activeIsGateway
                              ? `当前走网关线路${activeKeyTitle ? ` · ${activeKeyTitle}` : ''}`
                              : '当前走官方直连 / 官方订阅'}
                          </div>
                        </div>
                      </div>
                    </div>
                    <div className="mc-seg-2">
                      <button
                        type="button"
                        className={`mc-seg-btn${!activeIsGateway ? ' is-active' : ''}`}
                        disabled={Boolean(busyId)}
                        onClick={() => void handleSetActivePlatMode('official')}
                      >
                        官方模式
                      </button>
                      <button
                        type="button"
                        className={`mc-seg-btn${activeIsGateway ? ' is-active' : ''}`}
                        disabled={Boolean(busyId)}
                        onClick={() => void handleSetActivePlatMode('gateway')}
                      >
                        网关模式
                      </button>
                    </div>

                    {platKeys.length > 0 && (
                      <div className="mc-node-list" style={{ marginTop: 10 }}>
                        {platKeys.map((k) => {
                          const isAct = activeKey?.id === k.id && activeIsGateway;
                          const kb = billingMap[k.id];
                          const title =
                            (k.label && k.label !== '未命名 API Key' && k.label !== k.mask
                              ? k.label
                              : cleanHost(k.baseUrl)) || k.mask;
                          return (
                            <div key={k.id} className={`mc-node-row${isAct ? ' is-active' : ''}`}>
                              <span className={`mc-status-dot ${isAct ? 'is-ok' : 'is-idle'}`} />
                              <span className="mc-node-host" title={k.baseUrl || k.mask}>
                                {title}
                              </span>
                              {kb?.ok && <span className="mc-node-ms is-ok">{kb.fullText}</span>}
                              <button
                                type="button"
                                className={`mc-pin-btn${isAct ? ' is-pinned' : ''}`}
                                disabled={Boolean(busyId)}
                                onClick={() => void handleSwitchKey(k)}
                              >
                                {isAct ? '使用中' : '切换'}
                              </button>
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </section>
                )}

                <section className="mc-card mc-gw-card">
                  <div className="mc-sec-head">
                    <span className="mc-sec-title">全局中转节点优选</span>
                    <button
                      type="button"
                      className="mc-mini-btn"
                      disabled={probing}
                      onClick={() => void handleProbeNodes()}
                    >
                      <RefreshCw size={12} className={probing ? 'is-spin' : ''} />
                      <span>{probing ? '测速中…' : '测速'}</span>
                    </button>
                  </div>

                  <div className="mc-node-list">
                    {endpoints.slice(0, 6).map((ep) => {
                      const isCur = state?.endpoint === ep;
                      const isPinned = state?.pinnedEndpoint === ep;
                      const probe = probeMap[ep];
                      return (
                        <div key={ep} className={`mc-node-row${isCur ? ' is-active' : ''}`}>
                          <span className={`mc-status-dot ${isCur ? 'is-ok' : 'is-idle'}`} />
                          <span className="mc-node-host">{cleanHost(ep)}</span>
                          {probe && (
                            <span
                              className={`mc-node-ms ${
                                !probe.ok ? 'is-err' : probe.ms < 300 ? 'is-ok' : 'is-warn'
                              }`}
                            >
                              {probe.ok ? `${probe.ms}ms` : '不可达'}
                            </span>
                          )}
                          <button
                            type="button"
                            className={`mc-pin-btn${isPinned ? ' is-pinned' : ''}`}
                            onClick={() => void handlePinNode(isPinned ? '' : ep)}
                          >
                            {isPinned ? '已固定' : '固定'}
                          </button>
                        </div>
                      );
                    })}
                  </div>
                </section>
              </>
            )}

            <button
              type="button"
              className="mc-open-full-btn"
              onClick={() => void handleOpenFullGateway()}
            >
              <span>{localProxyEnabled ? '展开完整本地网关面板' : '展开完整线路与站点设置'}</span>
              <ArrowUpRight size={13.5} />
            </button>
          </div>
        )}
      </main>
    </div>
  );
}
