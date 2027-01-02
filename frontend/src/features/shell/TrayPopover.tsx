import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Check,
  ChevronLeft,
  ExternalLink,
  Feather,
  FolderOpen,
  MoreHorizontal,
  MousePointerClick,
  Pin,
  Play,
  Plus,
  Power,
  RefreshCw,
  Rocket,
  Settings,
  Sparkles,
} from 'lucide-react';
import { UiSwitch } from '@ai-design-system/react/core';
import { formatCompactTierLabel, resolveOfficialTierInfo } from '@/shared/ui/AccountCards';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, apiPost, cleanHost } from '@/lib/api';
import { readJsonPref, writeJsonPref } from '@/lib/uiPrefsSync';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import { resolveSidebarApps, useSidebarAppsPrefs } from '@/lib/sidebarApps';
import { useApp } from '@/store/AppContext';
import type {
  InsightsDailyPoint,
  InsightsPayload,
  KeyEntry,
  OfficialAccount,
  PlatformInfo,
} from '@/shared/types';
import './TrayPopover.css';

interface TrayShellState {
  petVisible: boolean;
  petClickThrough: boolean;
  lightweightMode?: boolean;
  alwaysOnTop: boolean;
  autostart: boolean;
}

declare global {
  interface Window {
    ohlaoTrayHide?: () => Promise<unknown>;
    ohlaoTraySetExpanded?: (expanded: boolean) => Promise<unknown>;
    ohlaoTrayOpenMain?: (route?: {
      tab?: string;
      platformId?: string;
      openSettings?: boolean;
    }) => Promise<unknown>;
    ohlaoTrayGetState?: () => Promise<TrayShellState>;
    ohlaoTraySetPet?: (visible: boolean) => Promise<unknown>;
    ohlaoTraySetLightweight?: (enabled: boolean) => Promise<boolean>;
    ohlaoTraySetClickThrough?: (enabled: boolean) => Promise<unknown>;
    ohlaoTrayToggleTop?: () => Promise<boolean>;
    ohlaoTraySetAutostart?: (enabled: boolean) => Promise<unknown>;
    ohlaoTrayRestartCore?: () => Promise<unknown>;
    ohlaoTrayOpenLogs?: () => Promise<unknown>;
    ohlaoTraySyncMain?: () => Promise<unknown>;
    ohlaoTrayQuit?: () => Promise<unknown>;
  }
}

type PopoverTab = 'config' | 'usage';
type RangeKey = 'today' | '7d' | '30d' | 'all';
type TrendMetric = 'tokens' | 'calls' | 'cost';

const OFFICIAL_PLATFORMS = new Set(['antigravity', 'codex', 'claude', 'gemini']);

const RANGE_LABELS: Array<{ id: RangeKey; label: string }> = [
  { id: 'today', label: '当天' },
  { id: '7d', label: '近 7 天' },
  { id: '30d', label: '近 30 天' },
  { id: 'all', label: '全部' },
];

function fmtCompactTok(n?: number): string {
  const v = Number(n) || 0;
  if (v >= 1_000_000_000) return `${(v / 1_000_000_000).toFixed(2).replace(/\.00$/, '')}B`;
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(v >= 100_000_000 ? 0 : 2).replace(/\.00$/, '')}M`;
  if (v >= 1_000) return `${(v / 1_000).toFixed(1).replace(/\.0$/, '')}K`;
  return String(Math.round(v));
}

function fmtAxisVal(val: number, metric: TrendMetric): string {
  if (val <= 0) return '0';
  if (metric === 'cost') {
    if (val >= 100) return `$${Math.round(val)}`;
    if (val >= 10) return `$${val.toFixed(1)}`;
    return `$${val.toFixed(2)}`;
  }
  if (metric === 'calls') {
    if (val >= 10_000) return `${(val / 1000).toFixed(1)}k`;
    return String(Math.round(val));
  }
  if (val >= 100_000_000) return `${(val / 100_000_000).toFixed(1).replace(/\.0$/, '')}亿`;
  if (val >= 10_000) return `${Math.round(val / 10_000)}万`;
  if (val >= 1_000) return `${(val / 1_000).toFixed(1).replace(/\.0$/, '')}k`;
  return String(Math.round(val));
}

function fmtUsd(v?: number): string {
  const n = Number(v) || 0;
  if (n >= 1000) return `$${n.toFixed(0)}`;
  return `$${n.toFixed(2)}`;
}

function normGroup(v?: string): string {
  return String(v ?? '').trim().toLowerCase();
}

function formatXLabel(raw: string, isHourly: boolean): string {
  if (isHourly) return raw;
  const parts = raw.split('-');
  if (parts.length === 3) return `${parts[1]}/${parts[2]}`;
  return raw;
}

interface ToolChoice {
  id: string;
  kind: 'official' | 'key';
  title: string;
  sub: string;
  active: boolean;
  recommended?: boolean;
  official?: OfficialAccount;
  key?: KeyEntry;
  tierLabel?: string;
  tierTone?: 'ultra' | 'max' | 'pro' | 'team' | 'free' | 'unknown';
  quotaPct?: number | null;
  quotaBadge?: string;
}

export function TrayPopover() {
  const { state, platformOrder, refreshState } = useApp();
  const { prefs: sidebarAppPrefs } = useSidebarAppsPrefs();

  const [tab, setTab] = useState<PopoverTab>(() => {
    const saved = readJsonPref<{ tab?: string }>('ohlao_tray_prefs_v1', {});
    return saved.tab === 'usage' ? 'usage' : 'config';
  });
  const [flyoutPlatId, setFlyoutPlatId] = useState<string>('');
  const [busyKey, setBusyKey] = useState<string>('');
  const [statusNotice, setStatusNotice] = useState<string>('');
  const [moreMenuOpen, setMoreMenuOpen] = useState<boolean>(false);
  const [shellState, setShellState] = useState<TrayShellState>({
    petVisible: true,
    petClickThrough: true,
    lightweightMode: true,
    alwaysOnTop: false,
    autostart: false,
  });

  // Usage tab state
  const [range, setRange] = useState<RangeKey>(() => {
    const saved = readJsonPref<{ range?: string }>('ohlao_tray_prefs_v1', {});
    return saved.range === 'today' || saved.range === '7d' || saved.range === '30d' || saved.range === 'all'
      ? saved.range
      : 'today';
  });
  const [metric, setMetric] = useState<TrendMetric>(() => {
    const saved = readJsonPref<{ metric?: string }>('ohlao_tray_prefs_v1', {});
    return saved.metric === 'calls' || saved.metric === 'cost' ? saved.metric : 'tokens';
  });

  useEffect(() => {
    writeJsonPref('ohlao_tray_prefs_v1', { tab, range, metric });
  }, [tab, range, metric]);
  const [usageData, setUsageData] = useState<InsightsPayload | null>(null);
  const [usageLoading, setUsageLoading] = useState<boolean>(false);
  const [hoveredIdx, setHoveredIdx] = useState<number>(-1);

  const moreMenuRef = useRef<HTMLDivElement | null>(null);
  const noticeTimerRef = useRef<number | null>(null);
  const showNotice = useCallback((msg: string) => {
    setStatusNotice(msg);
    if (noticeTimerRef.current) window.clearTimeout(noticeTimerRef.current);
    noticeTimerRef.current = window.setTimeout(() => setStatusNotice(''), 2200);
  }, []);

  const syncShellState = useCallback(() => {
    if (typeof window.ohlaoTrayGetState === 'function') {
      void window.ohlaoTrayGetState()
        .then((st) => {
          if (st) setShellState(st);
        })
        .catch(() => {});
    }
  }, []);

  useEffect(() => {
    if (!moreMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (moreMenuRef.current && !moreMenuRef.current.contains(e.target as Node)) {
        setMoreMenuOpen(false);
      }
    };
    document.addEventListener('mousedown', onDown);
    return () => document.removeEventListener('mousedown', onDown);
  }, [moreMenuOpen]);

  const loadUsage = useCallback(async (r: RangeKey) => {
    setUsageLoading(true);
    try {
      const res = await apiGet<InsightsPayload>(`/api/insights?client=all&range=${r}&archived=1&sortBy=recent`);
      if (res?.ok) setUsageData(res);
    } catch {
      // non-blocking
    } finally {
      setUsageLoading(false);
    }
  }, []);

  const lastShowRefreshRef = useRef<number>(0);

  // Listen to Rust popover show/hide/refresh lifecycle events
  useEffect(() => {
    syncShellState();
    const onShow = () => {
      const now = Date.now();
      syncShellState();
      if (now - lastShowRefreshRef.current > 2000) {
        lastShowRefreshRef.current = now;
        void refreshState();
      }
      if (tab === 'usage') void loadUsage(range);
    };
    const onRefresh = () => {
      void refreshState();
      syncShellState();
    };
    const onHide = () => {
      setFlyoutPlatId('');
      setMoreMenuOpen(false);
      setHoveredIdx(-1);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (moreMenuOpen) {
          setMoreMenuOpen(false);
        } else if (flyoutPlatId) {
          setFlyoutPlatId('');
        } else {
          void window.ohlaoTrayHide?.();
        }
      }
    };
    window.addEventListener('ohlao:tray-popover-show', onShow);
    window.addEventListener('ohlao:tray-popover-hide', onHide);
    window.addEventListener('ohlao:tray-refresh', onRefresh);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('ohlao:tray-popover-show', onShow);
      window.removeEventListener('ohlao:tray-popover-hide', onHide);
      window.removeEventListener('ohlao:tray-refresh', onRefresh);
      window.removeEventListener('keydown', onKey);
    };
  }, [refreshState, syncShellState, tab, range, loadUsage, flyoutPlatId, moreMenuOpen]);

  useEffect(() => {
    if (tab === 'usage') {
      setFlyoutPlatId('');
      void loadUsage(range);
    }
  }, [tab, range, loadUsage]);

  // Dynamically expand/collapse native Tauri window width when flyout opens/closes
  const isExpanded = tab === 'config' && Boolean(flyoutPlatId);
  useEffect(() => {
    void window.ohlaoTraySetExpanded?.(isExpanded);
  }, [isExpanded]);

  const sortedPlats = useMemo(
    () => sortPlatformsByTier(state?.platforms ?? [], platformOrder),
    [state?.platforms, platformOrder],
  );

  const visiblePlats = useMemo(() => {
    const resolved = resolveSidebarApps(sortedPlats, sidebarAppPrefs);
    if (resolved.visible.length > 0) return resolved.visible;
    const installed = sortedPlats.primary.filter((p) => p.installed || p.configured);
    if (installed.length > 0) return installed;
    return sortedPlats.all.slice(0, 8);
  }, [sortedPlats, sidebarAppPrefs]);

  const choicesForPlatform = useCallback(
    (plat: PlatformInfo): ToolChoice[] => {
      const out: ToolChoice[] = [];
      const activeOffId =
        state?.activeOfficialAccounts?.[plat.id] || plat.activeOfficialAccountId || '';
      const isOffMode = plat.mode === 'official';

      if (OFFICIAL_PLATFORMS.has(plat.id)) {
        const accs = (state?.officialAccounts ?? []).filter((a) => a.platform === plat.id);
        let activeMinPct: number | null = null;
        for (const acc of accs) {
          const active = isOffMode && (activeOffId ? activeOffId === acc.id : Boolean(acc.active));
          const buckets = acc.quota?.buckets ?? [];
          let minPct: number | null = null;
          for (const b of buckets) {
            if (typeof b.remainingPct === 'number' && b.remainingPct >= 0) {
              minPct = minPct == null ? b.remainingPct : Math.min(minPct, b.remainingPct);
            }
          }
          if (active) activeMinPct = minPct;
          const { tier, tone } = resolveOfficialTierInfo(acc);
          out.push({
            id: `off:${acc.id}`,
            kind: 'official',
            title: acc.email || acc.label || '官方账号',
            sub: tier ? formatCompactTierLabel(tier) : '官方订阅',
            active,
            official: acc,
            tierLabel: tier ? formatCompactTierLabel(tier) : undefined,
            tierTone: tier ? tone : undefined,
            quotaPct: minPct != null ? Math.round(minPct) : null,
            quotaBadge: minPct != null ? `${Math.round(minPct)}%` : undefined,
          });
        }
        if (activeMinPct !== null && activeMinPct < 35) {
          let bestIdx = -1;
          let bestPct = 49;
          out.forEach((c, idx) => {
            if (c.kind === 'official' && !c.active && typeof c.quotaPct === 'number' && c.quotaPct > bestPct) {
              bestPct = c.quotaPct;
              bestIdx = idx;
            }
          });
          if (bestIdx >= 0) out[bestIdx].recommended = true;
        }
      }

      const req = normGroup(plat.requiredGroup);
      const activeKeyId = plat.keyId || '';
      const keys = (state?.keys ?? []).filter((k) => {
        const kg = normGroup(k.groupPlatform);
        if (!req || req === 'multi' || !kg) return true;
        return kg === req;
      });
      for (const k of keys) {
        const active = !isOffMode && Boolean(plat.configured) && activeKeyId === k.id;
        out.push({
          id: `key:${k.id}`,
          kind: 'key',
          title: k.label || k.groupName || cleanHost(k.baseUrl) || 'API Key',
          sub: cleanHost(k.baseUrl || state?.endpoint) || k.mask || 'API Key',
          active,
          key: k,
        });
      }
      return out;
    },
    [state?.activeOfficialAccounts, state?.officialAccounts, state?.keys, state?.endpoint],
  );

  const flyoutPlat = useMemo(
    () => visiblePlats.find((p) => p.id === flyoutPlatId) ?? null,
    [visiblePlats, flyoutPlatId],
  );
  const flyoutChoices = useMemo(
    () => (flyoutPlat ? choicesForPlatform(flyoutPlat) : []),
    [flyoutPlat, choicesForPlatform],
  );

  const handleSelectChoice = async (plat: PlatformInfo, choice: ToolChoice) => {
    if (busyKey) return;
    setBusyKey(choice.id);
    try {
      if (choice.kind === 'official' && choice.official) {
        await apiPost('/api/official-accounts/switch', {
          id: choice.official.id,
          platform: plat.id,
        });
      } else if (choice.kind === 'key' && choice.key) {
        await apiPost('/api/apply', {
          platform: plat.id,
          keyId: choice.key.id,
          includeKey: true,
        });
      }
      await refreshState();
      void window.ohlaoTraySyncMain?.();
      showNotice(`已切至 ${choice.title}`);
    } catch (err) {
      showNotice(err instanceof Error ? err.message : '切换失败');
    } finally {
      setBusyKey('');
    }
  };

  const handleLaunch = async (plat: PlatformInfo) => {
    setBusyKey(`launch:${plat.id}`);
    try {
      if (plat.id === 'antigravity') {
        await apiPost('/api/go', {});
      } else {
        await apiPost('/api/platform/relaunch', { platform: plat.id });
      }
      showNotice(`正在启动 ${plat.name}`);
      void window.ohlaoTrayHide?.();
    } catch (err) {
      showNotice(err instanceof Error ? err.message : '启动失败');
    } finally {
      setBusyKey('');
    }
  };

  const handleTogglePet = (next: boolean) => {
    setShellState((prev) => ({ ...prev, petVisible: next }));
    void window.ohlaoTraySetPet?.(next);
  };

  const handleToggleLightweight = (next: boolean) => {
    setShellState((prev) => ({ ...prev, lightweightMode: next }));
    void window.ohlaoTraySetLightweight?.(next);
    showNotice(next ? '已开启轻量驻留（关窗回收内存）' : '已关闭轻量驻留（窗口常驻秒开）');
  };

  const handleToggleClickThrough = () => {
    const next = !shellState.petClickThrough;
    setShellState((prev) => ({ ...prev, petClickThrough: next }));
    void window.ohlaoTraySetClickThrough?.(next);
    showNotice(next ? '桌宠已开启穿透' : '桌宠已关闭穿透');
  };

  const handleToggleTop = () => {
    void window.ohlaoTrayToggleTop?.().then((next) => {
      setShellState((prev) => ({ ...prev, alwaysOnTop: Boolean(next) }));
      showNotice(next ? '主窗口已置顶' : '已取消置顶');
    });
  };

  const handleToggleAutostart = () => {
    const next = !shellState.autostart;
    setShellState((prev) => ({ ...prev, autostart: next }));
    void window.ohlaoTraySetAutostart?.(next).then(() => {
      showNotice(next ? '已开启开机自启' : '已关闭开机自启');
    });
  };

  // Usage chart series
  const isHourly = range === 'today' && Array.isArray(usageData?.hourlySeries) && usageData.hourlySeries.length > 0;
  const chartPoints: InsightsDailyPoint[] = useMemo(() => {
    if (isHourly && usageData?.hourlySeries) return usageData.hourlySeries;
    const raw = usageData?.rangeSeries ?? [];
    if (raw.length > 18) return raw.slice(raw.length - 18);
    return raw;
  }, [isHourly, usageData?.hourlySeries, usageData?.rangeSeries]);

  const pointValues = useMemo(
    () =>
      chartPoints.map((pt) => {
        if (metric === 'cost') return Number(pt.costUsd) || 0;
        if (metric === 'calls') return Number(pt.calls ?? pt.sessions) || 0;
        return Number(pt.tokens) || 0;
      }),
    [chartPoints, metric],
  );
  const maxChartVal = useMemo(() => Math.max(0, ...pointValues), [pointValues]);

  const kpi = usageData?.kpi;
  const brandName = state?.brand?.displayName || state?.brand?.appName || 'OHLAO 助手';
  useEffect(() => {
    document.title = `${brandName} · 快捷面板`;
  }, [brandName]);
  const totalRequests = kpi?.totalModelCalls || kpi?.totalTurns || kpi?.totalSessions || 0;
  const activeRangeLabel = RANGE_LABELS.find((r) => r.id === range)?.label || '当天';

  return (
    <div className={`tp-stage${isExpanded ? ' is-expanded' : ''}`}>
      {/* Left Flyout Submenu Card (appears leftward without shifting right panel) */}
      {isExpanded && flyoutPlat && (
        <aside className="tp-flyout" aria-label={`${flyoutPlat.name} 账号列表`}>
          <div className="tp-flyout-head">
            <div className="tp-flyout-title">{flyoutPlat.name}</div>
            <div className="tp-flyout-mode">
              {flyoutPlat.mode === 'official'
                ? '官方订阅'
                : flyoutPlat.configured
                  ? '中转 / API Key'
                  : '未配置'}
            </div>
          </div>

          <div className="tp-flyout-list">
            {flyoutChoices.length === 0 ? (
              <div className="tp-flyout-empty">暂无可用账号或 API Key</div>
            ) : (
              flyoutChoices.map((ch) => (
                <button
                  key={ch.id}
                  type="button"
                  className={`tp-choice-row${ch.active ? ' is-active' : ''}`}
                  disabled={busyKey === ch.id}
                  onClick={() => void handleSelectChoice(flyoutPlat, ch)}
                >
                  <span className="tp-choice-ico">
                    {ch.active ? (
                      <Check size={14} strokeWidth={2.3} className="tp-check-ico" />
                    ) : (
                      <PlatformLogo id={flyoutPlat.id} size={15} />
                    )}
                  </span>
                  <span className="tp-choice-meta">
                    <span className="tp-choice-head">
                      <span className="tp-choice-title">{ch.title}</span>
                      {ch.tierLabel && ch.tierTone && (
                        <span className={`ac-badge-tier is-${ch.tierTone} tp-mini-tier`}>
                          {ch.tierLabel}
                        </span>
                      )}
                      {ch.recommended && <span className="tp-rec-tag">★ 推荐</span>}
                    </span>
                    {typeof ch.quotaPct === 'number' ? (
                      <span className="tp-qbar-wrap" aria-hidden="true">
                        <span className="tp-qbar-track">
                          <span
                            className={`tp-qbar-fill ${
                              ch.quotaPct >= 50 ? 'ok' : ch.quotaPct >= 20 ? 'warn' : 'err'
                            }`}
                            style={{ width: `${Math.max(4, Math.min(100, ch.quotaPct))}%` }}
                          />
                        </span>
                      </span>
                    ) : (
                      ch.sub && ch.sub !== ch.title && <span className="tp-choice-sub">{ch.sub}</span>
                    )}
                  </span>
                  {ch.active ? (
                    <span className="tp-choice-using">使用中</span>
                  ) : ch.quotaBadge ? (
                    <span className="tp-choice-quota">{ch.quotaBadge}</span>
                  ) : null}
                </button>
              ))
            )}
          </div>

          <div className="tp-flyout-foot">
            {(flyoutPlat.id === 'antigravity' || Boolean(flyoutPlat.executablePath)) && (
              <button
                type="button"
                className="tp-flyout-action"
                disabled={busyKey === `launch:${flyoutPlat.id}`}
                onClick={() => void handleLaunch(flyoutPlat)}
              >
                <Play size={13} strokeWidth={1.9} />
                <span>启动 {flyoutPlat.name}</span>
              </button>
            )}
            <button
              type="button"
              className="tp-flyout-action"
              onClick={() =>
                void window.ohlaoTrayOpenMain?.({ tab: 'main', platformId: flyoutPlat.id })
              }
            >
              <ExternalLink size={13} strokeWidth={1.9} />
              <span>打开 {flyoutPlat.name} 页面</span>
            </button>
          </div>
        </aside>
      )}

      {/* Right Main Panel (Always anchored above taskbar tray icon) */}
      <section className="tp-main" aria-label="托盘快捷面板">
        <header className="tp-header">
          <span className="tp-brand">{brandName}</span>
          <div className="tp-header-right">
            {statusNotice && <span className="tp-notice">{statusNotice}</span>}
            <div className="tp-more-wrap" ref={moreMenuRef}>
              <button
                type="button"
                className={`tp-gear-btn${moreMenuOpen ? ' active' : ''}`}
                title="维护与窗口选项"
                aria-label="更多选项"
                aria-expanded={moreMenuOpen}
                onClick={() => setMoreMenuOpen((v) => !v)}
              >
                <MoreHorizontal size={15} strokeWidth={1.85} />
              </button>
              {moreMenuOpen && (
                <div className="tp-more-menu" role="menu">
                  <button
                    type="button"
                    role="menuitemcheckbox"
                    aria-checked={shellState.petClickThrough}
                    className="tp-more-item"
                    onClick={handleToggleClickThrough}
                  >
                    <MousePointerClick size={13} strokeWidth={1.85} />
                    <span>桌宠穿透</span>
                    {shellState.petClickThrough && <Check size={13} className="tp-more-chk" />}
                  </button>
                  <button
                    type="button"
                    role="menuitemcheckbox"
                    aria-checked={shellState.alwaysOnTop}
                    className="tp-more-item"
                    onClick={handleToggleTop}
                  >
                    <Pin size={13} strokeWidth={1.85} />
                    <span>窗口置顶</span>
                    {shellState.alwaysOnTop && <Check size={13} className="tp-more-chk" />}
                  </button>
                  <button
                    type="button"
                    role="menuitemcheckbox"
                    aria-checked={shellState.autostart}
                    className="tp-more-item"
                    onClick={handleToggleAutostart}
                  >
                    <Rocket size={13} strokeWidth={1.85} />
                    <span>开机自启</span>
                    {shellState.autostart && <Check size={13} className="tp-more-chk" />}
                  </button>
                  <div className="tp-more-sep" />
                  <button
                    type="button"
                    role="menuitem"
                    className="tp-more-item"
                    onClick={() => {
                      setMoreMenuOpen(false);
                      void window.ohlaoTrayRestartCore?.();
                    }}
                  >
                    <RefreshCw size={13} strokeWidth={1.85} />
                    <span>重启服务</span>
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    className="tp-more-item"
                    onClick={() => {
                      setMoreMenuOpen(false);
                      void window.ohlaoTrayOpenLogs?.();
                    }}
                  >
                    <FolderOpen size={13} strokeWidth={1.85} />
                    <span>日志目录</span>
                  </button>
                </div>
              )}
            </div>
            <button
              type="button"
              className="tp-gear-btn"
              title="设置"
              aria-label="打开设置"
              onClick={() => void window.ohlaoTrayOpenMain?.({ openSettings: true })}
            >
              <Settings size={15} strokeWidth={1.85} />
            </button>
          </div>
        </header>

        {/* Primary 2-Tab Segment Control */}
        <div className="tp-seg-wrap">
          <div className="tp-seg" role="tablist" aria-label="快捷面板切换">
            <button
              type="button"
              role="tab"
              aria-selected={tab === 'config'}
              className={`tp-seg-btn${tab === 'config' ? ' active' : ''}`}
              onClick={() => setTab('config')}
            >
              配置
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === 'usage'}
              className={`tp-seg-btn${tab === 'usage' ? ' active' : ''}`}
              onClick={() => setTab('usage')}
            >
              用量
            </button>
          </div>
        </div>

        {/* Body */}
        <div className="tp-body">
          {tab === 'config' ? (
            <div className="tp-tool-list" role="list">
              {visiblePlats.map((p) => {
                const choices = choicesForPlatform(p);
                const activeChoice = choices.find((c) => c.active);
                const isSelected = flyoutPlatId === p.id;
                const isOff = p.mode === 'official';
                const isConn = Boolean(p.configured && !isOff);
                const hasAnyChoice = choices.length > 0;
                const summaryName = activeChoice?.title || (isConn ? '已配置' : '');
                const modeTag = isOff ? '官方' : isConn ? '中转' : '';

                return (
                  <button
                    key={p.id}
                    type="button"
                    role="listitem"
                    className={`tp-tool-row${isSelected ? ' is-selected' : ''}`}
                    onClick={() => {
                      if (hasAnyChoice || p.configured || isOff) {
                        setFlyoutPlatId((cur) => (cur === p.id ? '' : p.id));
                      } else {
                        void window.ohlaoTrayOpenMain?.({ tab: 'main', platformId: p.id });
                      }
                    }}
                  >
                    <span className="tp-tool-ico">
                      <PlatformLogo id={p.id} size={24} />
                    </span>
                    <span className="tp-tool-meta">
                      <span className="tp-tool-name">{p.name}</span>
                      <span className="tp-tool-sub">
                        {summaryName ? (
                          <>
                            <span className="tp-tool-sub-txt">{summaryName}</span>
                            {modeTag && (
                              <>
                                <span className="tp-sub-dot">·</span>
                                <span className={`tp-mode-tag${isOff ? ' is-off' : ' is-relay'}`}>
                                  {modeTag}
                                </span>
                              </>
                            )}
                          </>
                        ) : hasAnyChoice ? (
                          <span className="tp-mode-tag is-off">可选 {choices.length} 个账号</span>
                        ) : (
                          <span className="tp-tool-sub-empty">添加供应商…</span>
                        )}
                      </span>
                    </span>
                    <span className="tp-tool-chev" aria-hidden="true">
                      {hasAnyChoice || p.configured || isOff ? (
                        <ChevronLeft size={14} strokeWidth={1.9} />
                      ) : (
                        <Plus size={14} strokeWidth={1.9} />
                      )}
                    </span>
                  </button>
                );
              })}
            </div>
          ) : (
            <div className="tp-usage">
              {/* Range Pills */}
              <div className="tp-range-seg" role="tablist" aria-label="统计时间范围">
                {RANGE_LABELS.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    role="tab"
                    aria-selected={range === r.id}
                    className={`tp-range-btn${range === r.id ? ' active' : ''}`}
                    onClick={() => setRange(r.id)}
                  >
                    {r.label}
                  </button>
                ))}
              </div>

              {/* 2x2 KPI Grid */}
              <div className="tp-kpi-grid">
                <div className="tp-kpi-card">
                  <div className="tp-kpi-lbl">总成本</div>
                  <div className="tp-kpi-val">
                    {usageLoading && !usageData ? '—' : fmtUsd(kpi?.estimatedCostUsd)}
                  </div>
                </div>
                <div className="tp-kpi-card">
                  <div className="tp-kpi-lbl">总请求数</div>
                  <div className="tp-kpi-val">
                    {usageLoading && !usageData ? '—' : totalRequests.toLocaleString()}
                  </div>
                </div>
                <div className="tp-kpi-card">
                  <div className="tp-kpi-lbl">真实消耗 Tokens</div>
                  <div className="tp-kpi-val">
                    {usageLoading && !usageData ? '—' : fmtCompactTok(kpi?.totalTokens)}
                  </div>
                  <div className="tp-kpi-sub">
                    输入 {fmtCompactTok(kpi?.inputTokens)} · 输出 {fmtCompactTok(kpi?.outputTokens)}
                  </div>
                </div>
                <div className="tp-kpi-card">
                  <div className="tp-kpi-lbl">缓存命中率</div>
                  <div className="tp-kpi-val">
                    {usageLoading && !usageData ? '—' : `${(Number(kpi?.cacheHitRate) || 0).toFixed(1)}%`}
                  </div>
                  <div className="tp-kpi-sub">
                    创建 {fmtCompactTok(kpi?.cacheWriteTokens)} · 命中 {fmtCompactTok(kpi?.cacheReadTokens)}
                  </div>
                </div>
              </div>

              {/* Trend Bar Chart Card */}
              <div className="tp-trend-card">
                <div className="tp-trend-head">
                  <span className="tp-trend-title">
                    {hoveredIdx >= 0 && chartPoints[hoveredIdx]
                      ? `${formatXLabel(chartPoints[hoveredIdx].date, isHourly)} · ${fmtAxisVal(pointValues[hoveredIdx], metric)}`
                      : `使用趋势 · ${activeRangeLabel}`}
                  </span>
                  <div className="tp-metric-seg" role="tablist" aria-label="趋势指标">
                    {(
                      [
                        { id: 'tokens', label: 'Tokens' },
                        { id: 'calls', label: '请求' },
                        { id: 'cost', label: '成本' },
                      ] as const
                    ).map((m) => (
                      <button
                        key={m.id}
                        type="button"
                        role="tab"
                        aria-selected={metric === m.id}
                        className={`tp-metric-btn${metric === m.id ? ' active' : ''}`}
                        onClick={() => setMetric(m.id)}
                      >
                        {m.label}
                      </button>
                    ))}
                  </div>
                </div>

                <div className="tp-chart-wrap">
                  <div className="tp-y-axis" aria-hidden="true">
                    <span>{fmtAxisVal(maxChartVal, metric)}</span>
                    <span>{fmtAxisVal(maxChartVal / 2, metric)}</span>
                    <span>0</span>
                  </div>
                  <div className="tp-bars-area">
                    {chartPoints.length === 0 || maxChartVal <= 0 ? (
                      <div className="tp-chart-empty">
                        {usageLoading ? '正在统计…' : '暂无使用记录'}
                      </div>
                    ) : (
                      <div className="tp-bars-row">
                        {chartPoints.map((pt, i) => {
                          const v = pointValues[i] || 0;
                          const pct = maxChartVal > 0 ? Math.max(v > 0 ? 4 : 0, Math.round((v / maxChartVal) * 100)) : 0;
                          return (
                            <div
                              key={`${pt.date}-${i}`}
                              className={`tp-bar-slot${hoveredIdx === i ? ' is-hover' : ''}`}
                              onMouseEnter={() => setHoveredIdx(i)}
                              onMouseLeave={() => setHoveredIdx(-1)}
                            >
                              <div className="tp-bar-fill" style={{ height: `${pct}%` }} />
                            </div>
                          );
                        })}
                      </div>
                    )}
                    {chartPoints.length > 0 && (
                      <div className="tp-x-axis">
                        <span>{formatXLabel(chartPoints[0].date, isHourly)}</span>
                        {chartPoints.length >= 3 && (
                          <span>
                            {formatXLabel(chartPoints[Math.floor(chartPoints.length / 2)].date, isHourly)}
                          </span>
                        )}
                        {chartPoints.length >= 2 && (
                          <span>{formatXLabel(chartPoints[chartPoints.length - 1].date, isHourly)}</span>
                        )}
                      </div>
                    )}
                  </div>
                </div>
              </div>
            </div>
          )}
        </div>

        {/* Sticky Quiet Footer */}
        <footer className="tp-footer">
          <div className="tp-foot-toggle-row" title="关闭主窗口时彻底回收 WebView2 进程，托盘常驻仅 ~40 MB">
            <span className="tp-foot-lbl">
              <Feather size={14} strokeWidth={1.85} />
              <span>轻量模式</span>
            </span>
            <UiSwitch
              label="轻量模式"
              hideLabel
              checked={shellState.lightweightMode ?? true}
              onCheckedChange={handleToggleLightweight}
            />
          </div>
          <div className="tp-foot-toggle-row">
            <span className="tp-foot-lbl">
              <Sparkles size={14} strokeWidth={1.85} />
              <span>显示桌宠</span>
            </span>
            <UiSwitch
              label="显示桌宠"
              hideLabel
              checked={shellState.petVisible}
              onCheckedChange={handleTogglePet}
            />
          </div>
          <div className="tp-foot-acts">
            <button
              type="button"
              className="tp-foot-btn"
              onClick={() => void window.ohlaoTrayOpenMain?.()}
            >
              <ExternalLink size={14} strokeWidth={1.85} />
              <span>打开主窗口</span>
            </button>
            <button
              type="button"
              className="tp-foot-btn danger"
              onClick={() => void window.ohlaoTrayQuit?.()}
            >
              <Power size={14} strokeWidth={1.85} />
              <span>退出</span>
            </button>
          </div>
        </footer>
      </section>
    </div>
  );
}
