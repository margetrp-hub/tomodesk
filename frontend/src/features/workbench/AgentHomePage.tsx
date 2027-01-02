import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  BookOpen,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Compass,
  ExternalLink,
  KeyRound,
  ListFilter,
  Loader2,
  Network,
  Plus,
  ShieldCheck,
  X,
} from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { UiSplitArcChart, type SplitArcItem } from '@ai-design-system/react/charts';
import { formatCompactTierLabel, formatPlatformName, resolveOfficialTierInfo } from '@/shared/ui/AccountCards';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { buildOfficialSplitArcs } from '@/shared/ui/QuotaOverviewPanel';
import { FeatureManualModal } from './FeatureManualModal';
import { apiGet, apiPost, cleanHost } from '@/lib/api';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import { useApp } from '@/store/AppContext';
import type { GuardStateResponse, InsightsPayload, PlatformInfo } from '@/shared/types';
import './AgentHomePage.css';

const QUICKSTART_DISMISSED_KEY = 'ohlao_quickstart_dismissed_v1';

interface LocalProxyBrief {
  running?: boolean;
  endpoint?: string;
  port?: number;
  clientKey?: string;
}

interface ExternalScanBrief {
  ok?: boolean;
  totalNew?: number;
}

function readQuickstartDismissed(): boolean {
  try {
    return window.localStorage.getItem(QUICKSTART_DISMISSED_KEY) === '1';
  } catch {
    return false;
  }
}

export function AgentHomePage() {
  const {
    state,
    platformOrder,
    openClientZone,
    setActiveTab,
    openUsageTab,
    openMemorySection,
    openPluginSection,
    openOfficialModal,
    openSettingsModal,
    setInstallAppsOpen,
    setLocalProxyDrawerOpen,
    pushToast,
  } = useApp();

  const [dismissed, setDismissed] = useState<boolean>(readQuickstartDismissed);
  const [guideOpen, setGuideOpen] = useState<boolean>(false);
  const autoOpenedGuideRef = useRef<boolean>(false);
  const [installMoreOpen, setInstallMoreOpen] = useState<boolean>(false);
  const [proxyBrief, setProxyBrief] = useState<LocalProxyBrief | null>(null);
  const [extNewCount, setExtNewCount] = useState<number>(0);
  const [launchingId, setLaunchingId] = useState<string>('');
  const [todayPulse, setTodayPulse] = useState<{
    costUsd: number;
    cacheHitRate: number;
    cacheSavedUsd: number;
  } | null>(null);
  const [guardPulse, setGuardPulse] = useState<{ enabled: number; total: number } | null>(null);

  const localProxyEnabled = Boolean(state?.brand?.localProxyEnabled);
  const defaultPort = state?.brand?.localProxyDefaultPort || 8317;

  useEffect(() => {
    let cancelled = false;
    void apiGet<ExternalScanBrief>('/api/accounts/external-tools')
      .then((res) => {
        if (!cancelled && res?.ok) {
          setExtNewCount(Number(res.totalNew ?? 0));
        }
      })
      .catch(() => {});

    if (localProxyEnabled) {
      void apiGet<LocalProxyBrief>('/api/local-proxy/status')
        .then((res) => {
          if (!cancelled && res) setProxyBrief(res);
        })
        .catch(() => {});
    }

    void apiGet<InsightsPayload>('/api/insights?client=all&range=today&archived=1')
      .then((res) => {
        if (!cancelled && res?.ok && res.kpi) {
          setTodayPulse({
            costUsd: Number(res.kpi.estimatedCostUsd ?? 0),
            cacheHitRate: Number(res.kpi.cacheHitRate ?? 0),
            cacheSavedUsd: Number(res.kpi.cacheSavedUsd ?? 0),
          });
        }
      })
      .catch(() => {});

    void apiGet<GuardStateResponse>('/api/guard/state')
      .then((res) => {
        if (!cancelled && res?.clients) {
          const vals = Object.values(res.clients);
          const enabled = vals.filter((v) => (typeof v === 'boolean' ? v : Boolean(v?.enabled))).length;
          setGuardPulse({ enabled, total: Math.max(vals.length, 6) });
        }
      })
      .catch(() => {});

    return () => {
      cancelled = true;
    };
  }, [localProxyEnabled, state?.officialAccounts?.length, state?.keys?.length]);

  const sorted = useMemo(
    () => sortPlatformsByTier(state?.platforms ?? [], platformOrder),
    [state?.platforms, platformOrder],
  );

  const installedTools = useMemo(
    () => sorted.primary.filter((p) => p.installed || p.configured),
    [sorted.primary],
  );
  const uninstalledTools = sorted.uninstalled;

  const totalAccounts = (state?.officialAccounts?.length ?? 0) + (state?.keys?.length ?? 0);
  const connectedToolsCount = installedTools.filter((p) => p.configured || p.mode === 'official').length;

  const step1Done = totalAccounts > 0;
  const step2Done = connectedToolsCount > 0;
  const step3Done = totalAccounts >= 2;
  const step4Done = extNewCount === 0 && totalAccounts > 0;
  const completedCount = [step1Done, step2Done, step3Done, step4Done].filter(Boolean).length;

  const setDismissQuickstart = (next: boolean) => {
    setDismissed(next);
    if (next) setGuideOpen(false);
    try {
      window.localStorage.setItem(QUICKSTART_DISMISSED_KEY, next ? '1' : '0');
    } catch {
      // ignore
    }
  };

  // Auto-open interactive walkthrough once for genuinely fresh users (0 accounts & not dismissed)
  useEffect(() => {
    if (!state || autoOpenedGuideRef.current) return;
    autoOpenedGuideRef.current = true;
    if (!dismissed && totalAccounts === 0) {
      setGuideOpen(true);
    }
  }, [state, dismissed, totalAccounts]);

  const handleLaunch = async (e: React.MouseEvent, plat: PlatformInfo) => {
    e.stopPropagation();
    setLaunchingId(plat.id);
    try {
      if (plat.id === 'antigravity') {
        await apiPost('/api/go', {});
      } else {
        await apiPost('/api/platform/relaunch', { platform: plat.id });
      }
      pushToast({ text: `正在启动 ${plat.name}`, tone: 'ok' });
    } catch (err) {
      pushToast({
        text: `启动失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setLaunchingId('');
    }
  };

  const relayEndpoint = state?.endpoint || '';

  const lowestQuotaPct = useMemo(() => {
    let min: number | null = null;
    for (const acc of state?.officialAccounts ?? []) {
      const aid = state?.activeOfficialAccounts?.[acc.platform] || '';
      const isAct = aid ? aid === acc.id : Boolean(acc.active);
      if (!isAct) continue;
      for (const b of acc.quota?.buckets ?? []) {
        if (typeof b.remainingPct === 'number') {
          min = min == null ? b.remainingPct : Math.min(min, b.remainingPct);
        }
      }
    }
    return min !== null ? Math.round(min) : null;
  }, [state?.officialAccounts, state?.activeOfficialAccounts]);

  // Iconic dual-arc glowing quota ring cards for primary synced official platforms
  const quotaRingCards = useMemo(() => {
    const synced = (state?.officialAccounts ?? []).filter(
      (a) => a.quota?.status === 'ok' && (a.quota.buckets?.length ?? 0) > 0,
    );
    if (!synced.length) return [];
    const priority = ['codex', 'antigravity', 'claude', 'gemini'];
    const discovered = Array.from(new Set(synced.map((a) => a.platform)));
    const orderedPlats = [
      ...priority.filter((p) => discovered.includes(p)),
      ...discovered.filter((p) => !priority.includes(p)),
    ];

    return orderedPlats
      .map((plat) => {
        const list = synced.filter((a) => a.platform === plat);
        const activeId = state?.activeOfficialAccounts?.[plat] || '';
        const chosen =
          list.find((a) => (activeId ? a.id === activeId : Boolean(a.active))) ?? list[0];
        if (!chosen) return null;
        const arcs: SplitArcItem[] = buildOfficialSplitArcs(
          chosen.id,
          chosen.platform,
          chosen.quota?.buckets ?? [],
        );
        if (!arcs.length) return null;
        return {
          account: chosen,
          title: formatPlatformName(chosen.platform),
          subtitle: chosen.email || chosen.label || undefined,
          arcs,
        };
      })
      .filter((x): x is NonNullable<typeof x> => x !== null);
  }, [state?.officialAccounts, state?.activeOfficialAccounts]);

  return (
    <main className="ohlao-inset-pane ah-pane" aria-label="应用总览">
      <div className="ah-container">
        {/* 0. Structured 2-Tier Telemetry Pulse Strip (Kicker above Hero Value) */}
        <section className="ah-pulse-strip" aria-label="实时运行态势">
          <button
            type="button"
            className="ah-pulse-chip"
            onClick={() => setActiveTab('providers')}
            title="前往供应商与账号配额页"
          >
            <div className="ah-pulse-top">
              <span className="ah-pulse-kicker">
                <KeyRound size={12.5} className="ah-pulse-ico" />
                <span className="ah-pulse-lbl">账号池</span>
              </span>
              {lowestQuotaPct !== null && (
                <span
                  className={`ah-pulse-tag ${
                    lowestQuotaPct < 20 ? 'err' : lowestQuotaPct < 50 ? 'warn' : 'ok'
                  }`}
                >
                  最低 {lowestQuotaPct}%
                </span>
              )}
            </div>
            <strong className="ah-pulse-val">{totalAccounts} 个账号</strong>
          </button>

          <button
            type="button"
            className="ah-pulse-chip"
            onClick={() => openUsageTab('insights')}
            title="查看今日会话用量与缓存省钱"
          >
            <div className="ah-pulse-top">
              <span className="ah-pulse-kicker">
                <Activity size={12.5} className="ah-pulse-ico" />
                <span className="ah-pulse-lbl">今日预估</span>
              </span>
              {todayPulse && todayPulse.cacheHitRate > 0 && (
                <span className={`ah-pulse-tag ${todayPulse.cacheHitRate >= 65 ? 'ok' : ''}`}>
                  缓存 {Math.round(todayPulse.cacheHitRate)}%
                </span>
              )}
            </div>
            <strong className="ah-pulse-val">
              {todayPulse
                ? `$${todayPulse.costUsd.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
                : '—'}
            </strong>
          </button>

          <button
            type="button"
            className="ah-pulse-chip"
            onClick={() =>
              localProxyEnabled ? setLocalProxyDrawerOpen(true) : openSettingsModal('ext')
            }
            title={localProxyEnabled ? '打开本地网关' : '查看中转站点与线路测速'}
          >
            <div className="ah-pulse-top">
              <span className="ah-pulse-kicker">
                <Network size={12.5} className="ah-pulse-ico" />
                <span className="ah-pulse-lbl">{localProxyEnabled ? '本地网关' : '中转线路'}</span>
              </span>
              <span
                className={`ohlao-dot ${
                  localProxyEnabled ? (proxyBrief?.running ? 'ok' : '') : relayEndpoint ? 'ok' : ''
                }`}
              />
            </div>
            <strong className="ah-pulse-val mono">
              {localProxyEnabled
                ? proxyBrief?.running
                  ? `:${proxyBrief.port || defaultPort}`
                  : '未启动'
                : cleanHost(relayEndpoint) || '默认'}
            </strong>
          </button>

          <button
            type="button"
            className="ah-pulse-chip"
            onClick={() => openMemorySection('guard')}
            title="管理跨端高危命令安全护栏"
          >
            <div className="ah-pulse-top">
              <span className="ah-pulse-kicker">
                <ShieldCheck size={12.5} className="ah-pulse-ico" />
                <span className="ah-pulse-lbl">安全护栏</span>
              </span>
              <span className={`ohlao-dot${guardPulse && guardPulse.enabled > 0 ? ' ok' : ''}`} />
            </div>
            <strong className="ah-pulse-val">
              {guardPulse ? `${guardPulse.enabled}/${guardPulse.total} 端已开启` : '—'}
            </strong>
          </button>
        </section>

        {/* 0.5 Iconic Dual-Arc Glowing Quota Rings (CraftUI UiSplitArcChart) */}
        {quotaRingCards.length > 0 && (
          <section className="ah-quota-section" aria-label="实时配额环">
            <div className="ah-sec-head">
              <div className="ah-sec-head-left">
                <h2 className="ah-sec-title">实时配额</h2>
                <span className="ah-sec-cnt">{quotaRingCards.length}</span>
              </div>
              <div className="ah-sec-head-acts">
                <button
                  type="button"
                  className="ah-bar-manage"
                  onClick={() => openUsageTab('quota')}
                >
                  <span>配额全景与重置日历</span>
                  <ChevronRight size={13} strokeWidth={1.85} />
                </button>
              </div>
            </div>
            <div className="ah-quota-rings-grid">
              {quotaRingCards.map((card) => (
                <UiSplitArcChart
                  key={card.account.id}
                  className="ah-quota-ring-card"
                  title={card.title}
                  subtitle={card.subtitle}
                  arcs={card.arcs}
                  size={116}
                  strokeWidth={9}
                  thresholdMode="remaining"
                  interactive
                  center={<PlatformLogo id={card.account.platform} size={26} plain title={card.title} />}
                  onSelect={() => openClientZone(card.account.platform)}
                />
              ))}
            </div>
          </section>
        )}

        {/* 1. Quiet 1-Line Quickstart Strip (recedes visually once >=3/4 completed so App Grid stays focal) */}
        {!dismissed && completedCount < 4 && (
          <div className={`ah-guide-strip${completedCount >= 3 ? ' is-quiet' : ''}`} aria-label="快速上手入口">
            <div className="ah-guide-strip-left">
              <Compass size={14} className="ah-guide-strip-ico" />
              <span className="ah-guide-strip-title">新手指引</span>
              <span className="ah-progress">已完成 {completedCount}/4</span>
            </div>
            <div className="ah-guide-strip-acts">
              <UiButton variant="outline" size="sm" onClick={() => setGuideOpen(true)}>
                {completedCount > 0 ? '继续指引' : '开始引导'}
              </UiButton>
              <button
                type="button"
                className="ah-close-btn"
                title="不再显示此条提示"
                aria-label="隐藏快速上手提示"
                onClick={() => setDismissQuickstart(true)}
              >
                <X size={13.5} strokeWidth={1.85} />
              </button>
            </div>
          </div>
        )}

        {/* Searchable Feature Manual & Per-Platform Onboarding Matrix */}
        <FeatureManualModal
          open={guideOpen}
          onOpenChange={setGuideOpen}
          platforms={state?.platforms ?? []}
          onStartPlatformGuide={(platformId) => {
            openClientZone(platformId);
            window.dispatchEvent(
              new CustomEvent('ohlao:guide-spotlight', {
                detail: {
                  target: 'wb-add-btn',
                  tip: `在这里添加 ${formatPlatformName(platformId)} 官方账号或 API Key，再点「切换」即可启动客户端`,
                },
              }),
            );
          }}
          onNavigateHome={() => setActiveTab('main')}
          onNavigateProviders={() => setActiveTab('providers')}
          onNavigateQuota={() => openUsageTab('quota')}
          onNavigateMcp={() => openPluginSection('mcp')}
          onNavigateSkills={() => openPluginSection('skills')}
          onNavigateGuard={() => openMemorySection('guard')}
          onNavigateAppearance={() => setActiveTab('enhance')}
          onOpenOfficialModal={(pid) => openOfficialModal(pid)}
          onOpenSettings={() => openSettingsModal('general')}
          onDismissBanner={() => setDismissQuickstart(true)}
        />

        {/* 2. Installed Tools Section (clean left-aligned header, always visible) */}
        <section className="ah-all-section" data-guide-target="home-apps" aria-label="本机已安装工具">
          <div className="ah-sec-head">
            <div className="ah-sec-head-left">
              <h2 className="ah-sec-title">已安装应用</h2>
              <span className="ah-sec-cnt">{installedTools.length}</span>
            </div>
            <div className="ah-sec-head-acts">
              <button
                type="button"
                className="ah-bar-manage"
                onClick={() => setGuideOpen(true)}
              >
                <BookOpen size={13} strokeWidth={1.85} />
                <span>使用手册</span>
              </button>
              <button
                type="button"
                className="ah-bar-manage"
                onClick={() => setInstallAppsOpen(true)}
              >
                <Plus size={13} strokeWidth={1.9} />
                <span>安装更多</span>
              </button>
              <button
                type="button"
                className="ah-bar-manage"
                onClick={() => window.dispatchEvent(new CustomEvent('ohlao:open-sidebar-apps-config'))}
              >
                <ListFilter size={13} strokeWidth={1.85} />
                <span>配置侧栏</span>
              </button>
            </div>
          </div>

          <div className="ah-tool-grid">
            {installedTools.length === 0 ? (
              <div className="ah-empty-row">
                <span>暂未检测到已安装工具</span>
                <button
                  type="button"
                  className="ah-text-link accent"
                  onClick={() => setInstallAppsOpen(true)}
                >
                  去安装
                </button>
              </div>
            ) : (
              installedTools.map((p) => {
                const isOff = p.mode === 'official';
                const isConn = Boolean(p.configured && !isOff);
                const activeOffId = state?.activeOfficialAccounts?.[p.id] || p.activeOfficialAccountId || '';
                const activeOffAcc = isOff
                  ? (state?.officialAccounts ?? []).find(
                      (a) => a.platform === p.id && (activeOffId ? a.id === activeOffId : Boolean(a.active)),
                    )
                  : undefined;
                const offTier = activeOffAcc ? resolveOfficialTierInfo(activeOffAcc) : null;
                let offMinPct: number | null = null;
                if (activeOffAcc?.quota?.buckets?.length) {
                  for (const b of activeOffAcc.quota.buckets) {
                    if (typeof b.remainingPct === 'number') {
                      offMinPct = offMinPct == null ? b.remainingPct : Math.min(offMinPct, b.remainingPct);
                    }
                  }
                }
                const boundKey = isConn
                  ? (state?.keys ?? []).find((k) => k.id === p.keyId)
                  : undefined;
                const sub = isOff
                  ? activeOffAcc?.label || activeOffAcc?.email || '官方模式'
                  : isConn
                    ? boundKey?.label || '已配置中转'
                    : '未配置';
                const dotTone = isConn ? 'ok' : isOff ? 'info' : '';
                const canLaunch = p.id === 'antigravity' || Boolean(p.executablePath);
                return (
                  <div
                    key={p.id}
                    className={`ah-tool-row${isConn || isOff ? ' is-ready' : ''}`}
                    role="button"
                    tabIndex={0}
                    onClick={() => openClientZone(p.id)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        openClientZone(p.id);
                      }
                    }}
                  >
                    <PlatformLogo id={p.id} size={22} />
                    <div className="ah-tool-row-meta">
                      <div className="ah-tool-row-top">
                        <span className="ah-tool-row-name">{p.name}</span>
                        {offTier?.tier && (
                          <span className={`ac-badge-tier is-${offTier.tone} ah-mini-tier`}>
                            {formatCompactTierLabel(offTier.tier)}
                          </span>
                        )}
                        {offMinPct !== null && (
                          <span
                            className={`ah-mini-pct ${
                              offMinPct < 20 ? 'err' : offMinPct < 50 ? 'warn' : 'ok'
                            }`}
                          >
                            {Math.round(offMinPct)}%
                          </span>
                        )}
                      </div>
                      <span className="ah-tool-row-sub" title={sub}>
                        <span className={`ohlao-dot${dotTone ? ` ${dotTone}` : ''}`} />
                        <span className="ah-tool-row-sub-txt">{sub}</span>
                      </span>
                    </div>
                    <div className="ah-tool-row-acts">
                      {canLaunch && (
                        <button
                          type="button"
                          className="ah-row-launch"
                          disabled={launchingId === p.id}
                          title={`启动 ${p.name}`}
                          onClick={(e) => void handleLaunch(e, p)}
                        >
                          {launchingId === p.id ? <Loader2 size={12.5} className="ah-spin" /> : <ExternalLink size={12.5} />}
                          <span>{launchingId === p.id ? '启动中…' : '启动'}</span>
                        </button>
                      )}
                      <ChevronRight size={14} className="ah-row-chev" />
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </section>

        {/* 3. Collapsible Install Other Tools */}
        {uninstalledTools.length > 0 && (
          <section className="ah-fold-section" aria-label="安装其他工具">
            <button
              type="button"
              className="ah-fold-toggle"
              aria-expanded={installMoreOpen}
              onClick={() => setInstallMoreOpen((v) => !v)}
            >
              <span>安装其他工具 ({uninstalledTools.length})</span>
              {installMoreOpen ? <ChevronUp size={13} /> : <ChevronDown size={13} />}
            </button>
            {installMoreOpen && (
              <div className="ah-uninstalled-pills">
                {uninstalledTools.map((p) => (
                  <button
                    key={p.id}
                    type="button"
                    className="ah-tool-pill is-dim"
                    onClick={() => setInstallAppsOpen(true)}
                  >
                    <PlatformLogo id={p.id} size={15} />
                    <span>{p.name}</span>
                  </button>
                ))}
              </div>
            )}
          </section>
        )}
      </div>
    </main>
  );
}
