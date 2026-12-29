import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  Cloud,
  Download,
  ExternalLink,
  FolderOpen,
  LayoutGrid,
  List,
  Play,
  Plus,
  RefreshCw,
  Search,
  Wrench,
  Zap,
} from 'lucide-react';
import { UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import {
  formatTimeShort,
  ProviderKeyCard,
  resolveProtocolLabel,
  type ProviderBalanceEntry,
} from '@/shared/ui/AccountCards';
import { QuotaBoardPage } from '@/features/usage';
import {
  ClientZoneCustomizePanel,
  ClientZoneMcpPanel,
  ClientZoneRulesPanel,
} from './zone/ClientZonePanels';
import { apiGet, apiPost, cleanHost, openExternalUrl } from '@/lib/api';
import { getClientCapabilities, sortPlatformsByTier } from '@/lib/platformOrder';
import { useApp } from '@/store/AppContext';
import type {
  AuditReport,
  BillingResponse,
  CostAuditStateResponse,
  IQMonitorEntry,
  KeyEntry,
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

interface BillingCacheEntry {
  ok: boolean;
  needsTopup?: boolean;
  text: string;
}

export function WorkbenchPage() {
  const {
    state,
    selectedPlatform,
    platformOrder,
    refreshState,
    openCcsKeyModal,
    openCostAuditModal,
    costAuditModal,
    openCloudAccountModal,
    setInstallAppsOpen,
    openUsageTab,
    pushToast,
    appendLog,
  } = useApp();

  const [searchQuery, setSearchQuery] = useState('');
  const [zoneTab, setZoneTab] = useState<'official' | 'keys' | 'mcp' | 'rules' | 'customize'>('keys');
  const [providerLayout, setProviderLayout] = useState<'grid' | 'list'>('grid');
  const [protoFilter, setProtoFilter] = useState<string>('all');
  const [showAllGroups, setShowAllGroups] = useState(false);
  const [busyId, setBusyId] = useState<string>('');
  const [testing, setTesting] = useState(false);
  const [syncingAll, setSyncingAll] = useState(false);
  const [batchCheckingBal, setBatchCheckingBal] = useState(false);
  const [billingMap, setBillingMap] = useState<Record<string, ProviderBalanceEntry>>({});
  const [auditMap, setAuditMap] = useState<Record<string, AuditReport>>({});
  const [monitorMap, setMonitorMap] = useState<Record<string, IQMonitorEntry>>({});
  const [hiddenKeyIds, setHiddenKeyIds] = useState<Set<string>>(() => new Set());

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

  const officialCountForPlat = useMemo(() => {
    if (!activePlat || !OFFICIAL_MULTI_PLATFORMS.has(activePlat.id)) return 0;
    return (state?.officialAccounts ?? []).filter((a) => a.platform === activePlat.id).length;
  }, [activePlat, state?.officialAccounts]);

  const zoneTabItems = useMemo(() => {
    const pid = activePlat?.id ?? '';
    const hasOfficialTab = OFFICIAL_MULTI_PLATFORMS.has(pid);
    const tabs: Array<{ id: 'official' | 'keys' | 'mcp' | 'rules' | 'customize'; label: string }> = [];
    if (hasOfficialTab) {
      tabs.push({
        id: 'official',
        label: officialCountForPlat > 0 ? `官方账号 (${officialCountForPlat})` : '官方账号',
      });
    }
    tabs.push({ id: 'keys', label: hasOfficialTab ? '模型供应商' : '账号与凭证' });
    if (activeCaps.hasPluginsTab) tabs.push({ id: 'mcp', label: 'MCP 扩展' });
    if (activeCaps.hasMemoryTab) tabs.push({ id: 'rules', label: '规则与护栏' });
    if (activeCaps.hasCustomizeTab) tabs.push({ id: 'customize', label: '装扮与宠物' });
    return tabs;
  }, [activePlat?.id, activeCaps, officialCountForPlat]);

  const lastPlatIdRef = useRef<string>('');
  useEffect(() => {
    const pid = activePlat?.id ?? '';
    if (pid && pid !== lastPlatIdRef.current) {
      lastPlatIdRef.current = pid;
      setProtoFilter('all');
      if (OFFICIAL_MULTI_PLATFORMS.has(pid) && activePlat?.mode === 'official') {
        setZoneTab('official');
      } else {
        setZoneTab('keys');
      }
      return;
    }
    if (!zoneTabItems.some((t) => t.id === zoneTab)) {
      setZoneTab('keys');
    }
  }, [activePlat?.id, activePlat?.mode, zoneTabItems, zoneTab]);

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

  const handleActivateOfficial = async (p: PlatformInfo) => {
    setBusyId('official');
    try {
      if (p.id === 'antigravity') {
        await apiPost('/api/mode', { mode: 'official' });
        await refreshState();
        pushToast({ text: 'Antigravity 已切回官方模式，点下方打开生效', tone: 'ok' });
      } else {
        await apiPost('/api/platform/restore', { platform: p.id });
        await refreshState();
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
        pushToast({ text: `已绑定「${k.label || k.mask}」，点下方打开生效`, tone: 'ok' });
      } else {
        const payload: Record<string, unknown> = { platform: p.id, keyId: k.id };
        if (p.id === 'magpie') {
          payload.magpieMode = 'deeplink';
          payload.includeKey = true;
        }
        await apiPost('/api/platform/apply', payload);
        await refreshState();
        pushToast({ text: `已为 ${p.name} 启用「${k.label || k.mask}」`, tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: `启用失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleCheckBalance = async (k: KeyEntry) => {
    setBusyId(`bal:${k.id}`);
    try {
      const b = await apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`);
      if (b.ok) {
        const txt = `${b.primary || '可用'}${b.detail ? ` · ${b.detail}` : ''}`;
        setBillingMap((prev) => ({
          ...prev,
          [k.id]: { ok: true, needsTopup: b.needsTopup, text: txt, checkedAt: formatTimeShort() },
        }));
      } else {
        setBillingMap((prev) => ({
          ...prev,
          [k.id]: { ok: false, text: b.error || '查询失败', checkedAt: formatTimeShort() },
        }));
      }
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

  const handleBatchCheckBalances = async (list: Array<{ k: KeyEntry }>) => {
    if (batchCheckingBal || list.length === 0) return;
    setBatchCheckingBal(true);
    try {
      await Promise.all(
        list.slice(0, 12).map(async ({ k }) => {
          try {
            const b = await apiGet<BillingResponse>(`/api/billing?keyId=${encodeURIComponent(k.id)}`);
            const txt = b.ok ? `${b.primary || '可用'}${b.detail ? ` · ${b.detail}` : ''}` : b.error || '查询失败';
            setBillingMap((prev) => ({
              ...prev,
              [k.id]: { ok: Boolean(b.ok), needsTopup: b.needsTopup, text: txt, checkedAt: formatTimeShort() },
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
          }
        }),
      );
      pushToast({ text: `已刷新 ${Math.min(list.length, 12)} 个供应商实时余额`, tone: 'ok' });
    } finally {
      setBatchCheckingBal(false);
    }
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

  // Human-friendly platform status pill (zero raw jargon like model_provider=ohlao)
  const platStatus = useMemo(() => {
    if (!activePlat) return { text: '加载中', tone: '' };
    const grp = formatGroupBadge(activePlat);
    const suffix = grp ? ` · ${grp}` : '';
    if (activePlat.id === 'antigravity' && !activePlat.installed) {
      return { text: '未检测到安装目录', tone: 'err' };
    }
    if (activePlat.mode === 'official') {
      return { text: `官方模式${suffix}`, tone: '' };
    }
    if (activePlat.configured) {
      return { text: `已接入${suffix}`, tone: 'ok' };
    }
    return { text: `未配置${suffix}`, tone: 'warn' };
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
    if (protoFilter === 'all') return visibleKeys;
    return visibleKeys.filter(({ k }) => resolveProtocolLabel(k, activePlat?.requiredGroup) === protoFilter);
  }, [visibleKeys, protoFilter, activePlat?.requiredGroup]);

  const isOfficialActive = activePlat?.mode === 'official';
  const isAG = activePlat?.id === 'antigravity';
  const hasLegacyTheme = Boolean(state?.theme || state?.themeDone);

  return (
    <main className="ohlao-inset-pane" aria-label={activePlat ? `${activePlat.name} 专区` : '工具专区'}>
        {!activePlat ? (
          <UiEmptyState title="未检测到已安装客户端">
            <UiButton variant="primary" size="sm" onClick={() => setInstallAppsOpen(true)}>
              安装 AI 软件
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
              </div>
              <div className="wb-plat-actions">
                {!activePlat.installed ? (
                  <UiButton variant="primary" size="sm" onClick={() => setInstallAppsOpen(true)}>
                    <Download size={13} />
                    <span>一键安装</span>
                  </UiButton>
                ) : (
                  activePlat.id !== 'antigravity' && Boolean(activePlat.executablePath) && (
                    <UiButton variant="outline" size="sm" onClick={() => void handleLaunchClient(activePlat)}>
                      <ExternalLink size={13} />
                      <span>打开软件</span>
                    </UiButton>
                  )
                )}
                <UiButton
                  variant="outline"
                  size="sm"
                  disabled={!activePlat.configPath}
                  onClick={() => void handleOpenConfigDir(activePlat)}
                >
                  <FolderOpen size={13} />
                  <span>打开目录</span>
                </UiButton>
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
                    <span>本机尚未安装 {activePlat.name}</span>
                  </div>
                  <div className="cz-card-bar-sub">
                    {activePlat.installHint || activePlat.shortDesc || '可通过引导向导一键安装，或提前在此预设凭证与规则。'}
                  </div>
                </div>
                <div className="cz-btn-row">
                  <UiButton variant="primary" size="sm" onClick={() => setInstallAppsOpen(true)}>
                    <Download size={13} />
                    <span>打开安装向导</span>
                  </UiButton>
                  {activePlat.officialUrl && (
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() => openExternalUrl(activePlat.officialUrl!)}
                    >
                      <ExternalLink size={13} />
                      <span>访问官网</span>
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

            {zoneTab === 'official' && OFFICIAL_MULTI_PLATFORMS.has(activePlat.id) && (
              <>
                <QuotaBoardPage embedded fixedPlatform={activePlat.id} />
                {isAG && (
                  <div className="wb-ag-section" style={{ marginTop: 12 }}>
                    <UiButton
                      variant="primary"
                      block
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
                      <Play size={14} />
                      <span>以当前官方账号打开 Antigravity</span>
                    </UiButton>
                  </div>
                )}
              </>
            )}

            {zoneTab === 'mcp' && <ClientZoneMcpPanel platform={activePlat} />}
            {zoneTab === 'rules' && <ClientZoneRulesPanel platform={activePlat} />}
            {zoneTab === 'customize' && <ClientZoneCustomizePanel platform={activePlat} caps={activeCaps} />}

            {/* Model Providers / API KEY Cards View */}
            {zoneTab === 'keys' && (
              <>
                {/* Row 1 Toolbar: Search + Card/List Switch + Cloud/Add */}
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
                        placeholder="搜索供应商、地址、模型或掩码…"
                        aria-label="搜索供应商凭证"
                      />
                      {!searchQuery && (
                        <span className="wb-search-kbd" aria-hidden="true">
                          /
                        </span>
                      )}
                    </div>

                    <div className="qt-filter-tabs" role="group" aria-label="视图切换">
                      <button
                        type="button"
                        className={`qt-filter-tab${providerLayout === 'grid' ? ' active' : ''}`}
                        title="3列卡片网格"
                        onClick={() => setProviderLayout('grid')}
                      >
                        <LayoutGrid size={13} />
                      </button>
                      <button
                        type="button"
                        className={`qt-filter-tab${providerLayout === 'list' ? ' active' : ''}`}
                        title="紧凑列表"
                        onClick={() => setProviderLayout('list')}
                      >
                        <List size={13} />
                      </button>
                    </div>
                  </div>

                  <div className="wb-toolbar-right">
                    <button
                      type="button"
                      className="wb-link-btn"
                      onClick={() => openCloudAccountModal('cloud')}
                    >
                      <Cloud size={13} />
                      <span>云端建 KEY</span>
                    </button>
                    <UiButton
                      variant="primary"
                      size="sm"
                      onClick={() => openCcsKeyModal({ mode: 'add', platformId: activePlat.id })}
                    >
                      <Plus size={13} />
                      <span>添加 KEY</span>
                    </UiButton>
                  </div>
                </div>

                {/* Row 2 Filter & Quick Action Strip (Cockpit-style protocol pills + batch test) */}
                <div className="wb-filter-strip">
                  <div className="wb-proto-pills" role="tablist" aria-label="按协议筛选供应商">
                    <button
                      type="button"
                      role="tab"
                      aria-selected={protoFilter === 'all'}
                      className={`wb-proto-chip${protoFilter === 'all' ? ' active' : ''}`}
                      onClick={() => setProtoFilter('all')}
                    >
                      <span>全部</span>
                      <span className="wb-proto-cnt">{visibleKeys.length}</span>
                    </button>
                    {protocolCounts.map(([lbl, cnt]) => (
                      <button
                        key={lbl}
                        type="button"
                        role="tab"
                        aria-selected={protoFilter === lbl}
                        className={`wb-proto-chip${protoFilter === lbl ? ' active' : ''}`}
                        onClick={() => setProtoFilter(lbl)}
                      >
                        <span>{lbl}</span>
                        <span className="wb-proto-cnt">{cnt}</span>
                      </button>
                    ))}
                    {otherGroupCount > 0 && (
                      <button
                        type="button"
                        className={`wb-proto-chip${showAllGroups ? ' active' : ''}`}
                        aria-pressed={showAllGroups}
                        onClick={() => setShowAllGroups((v) => !v)}
                      >
                        {showAllGroups ? `仅看 ${formatGroupBadge(activePlat)}` : `全部组 (+${otherGroupCount})`}
                      </button>
                    )}
                  </div>

                  <div className="wb-strip-acts">
                    <button
                      type="button"
                      className="wb-link-btn"
                      disabled={batchCheckingBal || filteredProviderKeys.length === 0}
                      onClick={() => void handleBatchCheckBalances(filteredProviderKeys)}
                    >
                      <RefreshCw size={12} />
                      <span>{batchCheckingBal ? '查询中…' : '批量查余额'}</span>
                    </button>
                    <button
                      type="button"
                      className="wb-link-btn"
                      onClick={() =>
                        openCostAuditModal({
                          keyId: filteredProviderKeys[0]?.k.id,
                          platformId: activePlat.id,
                        })
                      }
                    >
                      <Activity size={12} />
                      <span>实扣与测智</span>
                    </button>
                    <button
                      type="button"
                      className="wb-link-btn"
                      disabled={syncingAll}
                      title="按分组隔离一键同步所有已安装工具"
                      onClick={() => void handleSyncInstalled()}
                    >
                      <Zap size={12} />
                      <span>{matchedSyncCount > 0 ? `同步多端 (${matchedSyncCount})` : '同步多端'}</span>
                    </button>
                  </div>
                </div>

                {/* Compact Official Native Restore Banner (always reachable without taking a full card slot) */}
                <div className={`wb-official-strip${isOfficialActive ? ' is-active' : ''}`}>
                  <div className="wb-official-strip-left">
                    <span className={`ohlao-dot${isOfficialActive ? ' ok' : ''}`} />
                    <span className="wb-row-title">官方原生模式</span>
                    <span className="wb-official-strip-sub">
                      {activeOfficialSummary
                        ? `当前账号：${activeOfficialSummary}`
                        : '无损还原官方原生配置，保留全部本地 KEY'}
                    </span>
                  </div>
                  <div className="wb-row-acts">
                    {OFFICIAL_MULTI_PLATFORMS.has(activePlat.id) && (
                      <UiButton variant="ghost" size="sm" onClick={() => setZoneTab('official')}>
                        查看官方额度
                      </UiButton>
                    )}
                    {isOfficialActive ? (
                      <span className="wb-inline-pill ok">当前使用中</span>
                    ) : (
                      <UiButton
                        variant="outline"
                        size="sm"
                        loading={busyId === 'official'}
                        onClick={() => void handleActivateOfficial(activePlat)}
                      >
                        切回官方
                      </UiButton>
                    )}
                  </div>
                </div>

                {/* 3-Column Provider Card Grid / Compact List */}
                {filteredProviderKeys.length === 0 ? (
                  <div className="wb-empty-card">
                    <UiEmptyState
                      title={
                        searchQuery
                          ? `未找到包含「${searchQuery}」的供应商凭证`
                          : `暂无适用于 ${formatGroupBadge(activePlat) || activePlat.name} 的供应商 KEY`
                      }
                    >
                      <div style={{ display: 'inline-flex', gap: 8 }}>
                        {searchQuery ? (
                          <UiButton variant="outline" size="sm" onClick={() => setSearchQuery('')}>
                            清空搜索
                          </UiButton>
                        ) : (
                          <>
                            <UiButton
                              variant="primary"
                              size="sm"
                              onClick={() => openCcsKeyModal({ mode: 'add', platformId: activePlat.id })}
                            >
                              添加 KEY
                            </UiButton>
                            <UiButton variant="outline" size="sm" onClick={() => openCloudAccountModal('cloud')}>
                              云端导入
                            </UiButton>
                          </>
                        )}
                      </div>
                    </UiEmptyState>
                  </div>
                ) : (
                  <div className={providerLayout === 'grid' ? 'ac-card-grid' : 'ac-card-list'}>
                    {filteredProviderKeys.map(({ k, mismatch, active }) => (
                      <ProviderKeyCard
                        key={k.id}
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
                        checkingBalance={busyId === `bal:${k.id}`}
                        showActivate
                        onActivate={() => void handleApplyKey(activePlat, k)}
                        onCheckBalance={() => void handleCheckBalance(k)}
                        onOpenAudit={() => openCostAuditModal({ keyId: k.id, platformId: activePlat.id })}
                        onEdit={() => openCcsKeyModal({ mode: 'edit', keyId: k.id, platformId: activePlat.id })}
                        onDelete={() => handleSoftDeleteKey(k)}
                        onCopyEndpoint={(u) => void handleCopyPath(u)}
                      />
                    ))}
                  </div>
                )}

            {/* Config path footer with Auto-Rescan & Manual Directory Picker */}
            <div className="wb-quiet-foot" style={{ flexWrap: 'wrap', gap: 8 }}>
              <span style={{ flexShrink: 0 }}>配置</span>
              <button
                type="button"
                className="wb-path-copy"
                title={activePlat.configPath ? `点击复制：${activePlat.configPath}` : ''}
                onClick={() => void handleCopyPath(activePlat.configPath ?? '')}
              >
                {activePlat.configPath || `尚未检测到 ${activePlat.name} 目录`}
              </button>
              <span className="wb-meta-sep">·</span>
              <button
                type="button"
                className="wb-path-copy"
                style={{ color: 'var(--ui-accent)', fontWeight: 500 }}
                disabled={busyId.startsWith(`cfgdir:${activePlat.id}`)}
                onClick={() => void handleConfigDirAction(activePlat, 'reset')}
              >
                自动重扫
              </button>
              <span className="wb-meta-sep">·</span>
              <button
                type="button"
                className="wb-path-copy"
                style={{ color: 'var(--ui-accent)', fontWeight: 500 }}
                disabled={busyId.startsWith(`cfgdir:${activePlat.id}`)}
                onClick={() => void handleConfigDirAction(activePlat, 'pick')}
              >
                手动选择目录
              </button>
            </div>

            {/* Antigravity dedicated launch + collapsed maintenance disclosure */}
            {isAG && (
              <div className="wb-ag-section">
                <div style={{ display: 'flex', gap: 8 }}>
                  <UiButton
                    variant="primary"
                    block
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
                    <Play size={14} />
                    <span>{isOfficialActive ? '以官方账号打开 Antigravity' : '打开 Antigravity'}</span>
                  </UiButton>
                </div>

                {hasLegacyTheme && (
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

                <details className="wb-disclosure">
                  <summary>
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 7 }}>
                      <Wrench size={14} />
                      <span>Antigravity 专属维护</span>
                      {state?.agNativeChinese !== false && (
                        <span className="wb-inline-pill ok">
                          原生简体中文{state?.agVersion ? ` (${state.agVersion})` : ''}
                        </span>
                      )}
                    </span>
                    <span style={{ fontSize: 12, color: 'var(--ui-muted)', fontWeight: 400 }}>
                      启动路径 · agy-fast · 垫片修复
                    </span>
                  </summary>
                  <div className="wb-disclosure-body">
                    <div className="wb-maint-row">
                      <div className="wb-maint-info">
                        <span className="wb-maint-title">启动路径</span>
                        <span className="wb-maint-desc wb-mono">{state?.installDir || '未检测到 Antigravity'}</span>
                      </div>
                      <div style={{ display: 'inline-flex', gap: 6, flexShrink: 0 }}>
                        <UiButton
                          variant="outline"
                          size="sm"
                          onClick={async () => {
                            await apiPost('/api/redetect', {});
                            await refreshState();
                            pushToast({ text: '已重新检测 Antigravity 路径', tone: 'ok' });
                          }}
                        >
                          重新检测
                        </UiButton>
                        <UiButton
                          variant="outline"
                          size="sm"
                          onClick={async () => {
                            await apiPost('/api/pick-dir', {});
                            await refreshState();
                          }}
                        >
                          选择目录
                        </UiButton>
                      </div>
                    </div>

                    <div className="wb-maint-row">
                      <div className="wb-maint-info">
                        <span className="wb-maint-title">极速省流插件 (agy-fast)</span>
                        <span className="wb-maint-desc">
                          {state?.agyFast
                            ? `已安装${state.agyFastVersion ? ` v${state.agyFastVersion}` : ''}`
                            : '未安装 · 批处理提速省 Token'}
                        </span>
                      </div>
                      <div style={{ display: 'inline-flex', gap: 6, flexShrink: 0 }}>
                        <UiButton
                          variant="outline"
                          size="sm"
                          onClick={async () => {
                            await apiPost('/api/agy-fast', {});
                            await refreshState();
                          }}
                        >
                          {state?.agyFast ? '重装' : '安装'}
                        </UiButton>
                        {state?.agyFast && (
                          <UiButton
                            variant="ghost"
                            size="sm"
                            style={{ color: 'var(--ui-danger)' }}
                            onClick={async () => {
                              await apiPost('/api/agy-fast-uninstall', {});
                              await refreshState();
                            }}
                          >
                            卸载
                          </UiButton>
                        )}
                      </div>
                    </div>

                    <div className="wb-maint-row">
                      <div className="wb-maint-info">
                        <span className="wb-maint-title">通道垫片与防更新锁</span>
                        <span className="wb-maint-desc">重写加密网关垫片并恢复健康状态</span>
                      </div>
                      <UiButton
                        variant="outline"
                        size="sm"
                        onClick={async () => {
                          await apiPost('/api/repair', {});
                          await refreshState();
                          pushToast({ text: '已执行通道垫片修复', tone: 'ok' });
                        }}
                      >
                        修复
                      </UiButton>
                    </div>
                  </div>
                </details>
              </div>
            )}
              </>
            )}
          </>
        )}
    </main>
  );
}
