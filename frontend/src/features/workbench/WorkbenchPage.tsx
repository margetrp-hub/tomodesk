import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Cloud,
  Download,
  ExternalLink,
  FolderOpen,
  Gauge,
  Play,
  Plus,
  Search,
  Wrench,
  Zap,
} from 'lucide-react';
import { UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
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
  const [zoneTab, setZoneTab] = useState<'keys' | 'mcp' | 'rules' | 'customize'>('keys');
  const [showAllGroups, setShowAllGroups] = useState(false);
  const [busyId, setBusyId] = useState<string>('');
  const [testing, setTesting] = useState(false);
  const [syncingAll, setSyncingAll] = useState(false);
  const [billingMap, setBillingMap] = useState<Record<string, BillingCacheEntry>>({});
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

  const zoneTabItems = useMemo(() => {
    const tabs: Array<{ id: 'keys' | 'mcp' | 'rules' | 'customize'; label: string }> = [
      { id: 'keys', label: '账号与凭证' },
    ];
    if (activeCaps.hasPluginsTab) tabs.push({ id: 'mcp', label: 'MCP 扩展' });
    if (activeCaps.hasMemoryTab) tabs.push({ id: 'rules', label: '规则与护栏' });
    if (activeCaps.hasCustomizeTab) tabs.push({ id: 'customize', label: '装扮与宠物' });
    return tabs;
  }, [activeCaps]);

  useEffect(() => {
    if (!zoneTabItems.some((t) => t.id === zoneTab)) {
      setZoneTab('keys');
    }
  }, [zoneTabItems, zoneTab]);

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
          [k.id]: { ok: true, needsTopup: b.needsTopup, text: txt },
        }));
      } else {
        setBillingMap((prev) => ({
          ...prev,
          [k.id]: { ok: false, text: b.error || '查询失败' },
        }));
      }
    } catch (err) {
      setBillingMap((prev) => ({
        ...prev,
        [k.id]: { ok: false, text: err instanceof Error ? err.message : '查询失败' },
      }));
    } finally {
      setBusyId('');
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

            {zoneTab === 'mcp' && <ClientZoneMcpPanel platform={activePlat} />}
            {zoneTab === 'rules' && <ClientZoneRulesPanel platform={activePlat} />}
            {zoneTab === 'customize' && <ClientZoneCustomizePanel platform={activePlat} caps={activeCaps} />}

            {/* Keys & Credentials primary view */}
            {zoneTab === 'keys' && (
              <>
            {/* Single-line minimal toolbar */}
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
                    placeholder="搜索配置名 / 站点 / 模型 / 掩码…"
                    aria-label="搜索凭证"
                  />
                  {!searchQuery && (
                    <span className="wb-search-kbd" aria-hidden="true">
                      /
                    </span>
                  )}
                </div>

                {otherGroupCount > 0 && (
                  <button
                    type="button"
                    className={`wb-link-btn${showAllGroups ? ' active' : ''}`}
                    aria-pressed={showAllGroups}
                    onClick={() => setShowAllGroups((v) => !v)}
                  >
                    {showAllGroups ? `仅看 ${formatGroupBadge(activePlat)}` : `显示全部组 (+${otherGroupCount})`}
                  </button>
                )}
              </div>

              <div className="wb-toolbar-right">
                <button
                  type="button"
                  className="wb-link-btn"
                  disabled={syncingAll}
                  title="按分组隔离一键同步所有已安装工具"
                  onClick={() => void handleSyncInstalled()}
                >
                  <Zap size={13} />
                  <span>{matchedSyncCount > 0 ? `同步多端 (${matchedSyncCount})` : '同步多端'}</span>
                </button>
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

            {/* Pure 1px Hairline List: Row 1 Calm Official Quick-Switch + CCS 2-Line KEY Rows */}
            <div className="ohlao-hairline-list" role="list" aria-label="凭证列表">
              {/* Row 1: Single calm Official Account quick-switch row */}
              <div
                className={`ohlao-hairline-row${isOfficialActive ? ' is-active' : ''}`}
                role="listitem"
                data-row-kind="official"
              >
                <div className="wb-row-main">
                  <div className="wb-row-top">
                    <span className={`ohlao-dot${isOfficialActive ? ' ok' : ''}`} />
                    <span className="wb-row-title">官方账号</span>
                    <span className="wb-inline-pill">官方</span>
                  </div>
                  <div className="wb-row-meta">
                    <span>
                      {activeOfficialSummary
                        ? `当前：${activeOfficialSummary}`
                        : '无损还原官方原生配置，保留全部本地 KEY'}
                    </span>
                    {OFFICIAL_MULTI_PLATFORMS.has(activePlat.id) && (
                      <>
                        <span className="wb-meta-sep">·</span>
                        <button
                          type="button"
                          className="wb-link-btn"
                          style={{ height: 22, padding: '0 6px', fontSize: 12 }}
                          onClick={() => openUsageTab('quota')}
                        >
                          <Gauge size={12} />
                          <span>官方额度切号</span>
                        </button>
                      </>
                    )}
                  </div>
                </div>
                <div className="wb-row-acts">
                  {isOfficialActive ? (
                    <span className="wb-inline-pill ok">使用中</span>
                  ) : (
                    <UiButton
                      variant="outline"
                      size="sm"
                      loading={busyId === 'official'}
                      onClick={() => void handleActivateOfficial(activePlat)}
                    >
                      启用
                    </UiButton>
                  )}
                </div>
              </div>

              {/* CCS 2-Line Key Rows */}
              {visibleKeys.length === 0 ? (
                <div className="wb-empty-row">
                  <span style={{ fontSize: 13, color: 'var(--ui-muted)' }}>
                    {searchQuery
                      ? `未找到包含「${searchQuery}」的凭证`
                      : `暂无适用于 ${formatGroupBadge(activePlat) || activePlat.name} 的本地 KEY`}
                  </span>
                  <div style={{ display: 'inline-flex', gap: 6 }}>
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
                </div>
              ) : (
                visibleKeys.map(({ k, mismatch, active }) => {
                  const isCustomSite = !isOfficialSiteUrl(
                    k.baseUrl,
                    state?.officialSites,
                    state?.endpoints,
                    state?.customSites,
                  );
                  const siteHost = cleanHost(k.baseUrl);
                  const modelTxt = k.model || (active ? activePlat.defaultModel : '') || '';
                  const grpTxt = k.groupName || (k.groupPlatform ? `${k.groupPlatform} 组` : '');
                  const bal = billingMap[k.id];
                  const latestAudit = auditMap[k.id];
                  const iqMon = monitorMap[k.id];

                  return (
                    <div
                      key={k.id}
                      className={`ohlao-hairline-row${active ? ' is-active' : ''}`}
                      role="listitem"
                      data-key-id={k.id}
                    >
                      <div className="wb-row-main">
                        <div className="wb-row-top">
                          <span className={`ohlao-dot${active ? ' ok' : mismatch ? ' warn' : ''}`} />
                          <span className="wb-row-title" title={k.label || k.mask}>
                            {k.label || k.groupName || '未命名凭证'}
                          </span>
                          {isCustomSite && siteHost && (
                            <span className="wb-inline-pill" title={k.baseUrl}>
                              {siteHost}
                            </span>
                          )}
                          {bal && (
                            <span className={`wb-inline-pill ${bal.ok ? (bal.needsTopup ? 'warn' : 'ok') : 'warn'}`}>
                              {bal.text}
                            </span>
                          )}
                          {latestAudit?.realMultiplier != null && (
                            <span
                              className={`wb-inline-pill ${
                                latestAudit.healthStatus === 'healthy' ? 'ok' : 'warn'
                              }`}
                              title={latestAudit.verdictTitle}
                            >
                              实扣 {latestAudit.realMultiplier.toFixed(2)}x
                            </span>
                          )}
                          {latestAudit?.cacheTested && (
                            <span
                              className={`wb-inline-pill ${
                                latestAudit.cacheStatus === 'discounted' ? 'ok' : 'warn'
                              }`}
                              title={latestAudit.cacheSummary}
                            >
                              缓存 {latestAudit.cacheHitRatePct.toFixed(0)}%
                            </span>
                          )}
                          {latestAudit?.stream?.fakeFirstTokenDetected && (
                            <span className="wb-inline-pill warn" title={latestAudit.stream.diagnosis}>
                              疑假首字
                            </span>
                          )}
                          {iqMon?.enabled && (
                            <span
                              className={`wb-inline-pill ${
                                iqMon.lastPassed === false ? 'warn' : 'ok'
                              }`}
                              title={iqMon.lastResult?.summary || `每 ${iqMon.intervalMinutes} 分钟智商巡检`}
                            >
                              {iqMon.lastPassed === false ? '智商预警' : `${iqMon.intervalMinutes}m 巡检`}
                            </span>
                          )}
                        </div>
                        <div className="wb-row-meta">
                          <span className="wb-mono">{k.mask}</span>
                          {modelTxt && (
                            <>
                              <span className="wb-meta-sep">·</span>
                              <span className="wb-mono">{modelTxt}</span>
                            </>
                          )}
                          {grpTxt && (
                            <>
                              <span className="wb-meta-sep">·</span>
                              <span className={mismatch ? 'wb-meta-warn' : undefined}>
                                {mismatch ? `跨组 ${grpTxt}` : grpTxt}
                              </span>
                            </>
                          )}
                          {k.note && (
                            <>
                              <span className="wb-meta-sep">·</span>
                              <span>{k.note}</span>
                            </>
                          )}
                        </div>
                      </div>

                      <div className="wb-row-acts">
                        {active ? (
                          <span className="wb-inline-pill ok">使用中</span>
                        ) : (
                          <UiButton
                            variant="outline"
                            size="sm"
                            loading={busyId === k.id}
                            onClick={() => void handleApplyKey(activePlat, k)}
                          >
                            启用
                          </UiButton>
                        )}
                        <UiButton
                          variant="ghost"
                          size="sm"
                          onClick={() =>
                            openCcsKeyModal({ mode: 'edit', keyId: k.id, platformId: activePlat.id })
                          }
                        >
                          编辑
                        </UiButton>
                        <UiButton
                          variant="ghost"
                          size="sm"
                          loading={busyId === `bal:${k.id}`}
                          onClick={() => void handleCheckBalance(k)}
                        >
                          查余额
                        </UiButton>
                        <UiButton
                          variant="ghost"
                          size="sm"
                          onClick={() => openCostAuditModal({ keyId: k.id, platformId: activePlat.id })}
                        >
                          实扣核验
                        </UiButton>
                        <UiButton
                          variant="ghost"
                          size="sm"
                          style={{ color: 'var(--ui-danger)' }}
                          onClick={() => handleSoftDeleteKey(k)}
                        >
                          删除
                        </UiButton>
                      </div>
                    </div>
                  );
                })
              )}
            </div>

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
