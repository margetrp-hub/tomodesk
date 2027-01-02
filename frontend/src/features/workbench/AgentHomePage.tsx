import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Compass,
  ExternalLink,
  KeyRound,
  ListFilter,
  Loader2,
  MapPin,
  Network,
  Plus,
  ShieldCheck,
  X,
} from 'lucide-react';
import { UiButton, UiCopyButton, UiDialog } from '@ai-design-system/react/core';
import { UiSplitArcChart, type SplitArcItem } from '@ai-design-system/react/charts';
import { UiStepper, type StepperItem } from '@ai-design-system/react/domain';
import { formatCompactTierLabel, formatPlatformName, resolveOfficialTierInfo } from '@/shared/ui/AccountCards';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { buildOfficialSplitArcs } from '@/shared/ui/QuotaOverviewPanel';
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
    openCloudAccountModal,
    openSettingsModal,
    setInstallAppsOpen,
    setLocalProxyDrawerOpen,
    refreshState,
    pushToast,
  } = useApp();

  const [dismissed, setDismissed] = useState<boolean>(readQuickstartDismissed);
  const [guideOpen, setGuideOpen] = useState<boolean>(false);
  const [pickedStep, setPickedStep] = useState<string>('');
  const autoOpenedGuideRef = useRef<boolean>(false);
  const [installMoreOpen, setInstallMoreOpen] = useState<boolean>(false);
  const [proxyBrief, setProxyBrief] = useState<LocalProxyBrief | null>(null);
  const [extNewCount, setExtNewCount] = useState<number>(0);
  const [importingExt, setImportingExt] = useState<boolean>(false);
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
  const quickTools = installedTools.slice(0, 6);
  const hiddenInstalledCount = Math.max(0, installedTools.length - quickTools.length);

  const totalAccounts = (state?.officialAccounts?.length ?? 0) + (state?.keys?.length ?? 0);
  const connectedToolsCount = installedTools.filter((p) => p.configured || p.mode === 'official').length;

  const step1Done = totalAccounts > 0;
  const step2Done = connectedToolsCount > 0;
  const step3Done = totalAccounts >= 2;
  const step4Done = extNewCount === 0 && totalAccounts > 0;
  const completedCount = [step1Done, step2Done, step3Done, step4Done].filter(Boolean).length;
  const defaultStepId = !step1Done ? 'provider' : !step2Done ? 'connect' : !step3Done ? 'multi' : 'migrate';
  const activeStepId = pickedStep || defaultStepId;

  const onboardingSteps: StepperItem[] = [
    {
      id: 'provider',
      title: '添加供应商',
      metric: totalAccounts > 0 ? `${totalAccounts} 个` : '0 个',
      status: step1Done ? 'done' : activeStepId === 'provider' ? 'current' : 'pending',
    },
    {
      id: 'connect',
      title: '接入工具',
      metric: installedTools.length > 0 ? `${connectedToolsCount}/${installedTools.length}` : '0/0',
      status: step2Done ? 'done' : activeStepId === 'connect' ? 'current' : 'pending',
    },
    {
      id: 'multi',
      title: '多账号切换',
      metric: step3Done ? '已启用' : '待加号',
      status: step3Done ? 'done' : activeStepId === 'multi' ? 'current' : 'pending',
    },
    {
      id: 'migrate',
      title: '迁移资料',
      metric: extNewCount > 0 ? `+${extNewCount}` : step4Done ? '已同步' : '可选',
      status: step4Done ? 'done' : activeStepId === 'migrate' ? 'current' : 'pending',
    },
  ];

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

  const guideToTarget = (target: string, tip: string, action?: () => void) => {
    setGuideOpen(false);
    action?.();
    window.dispatchEvent(new CustomEvent('ohlao:guide-spotlight', { detail: { target, tip } }));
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
      setExtNewCount(Number(res.totalNew ?? 0));
      const parts: string[] = [];
      if (res.importedOfficial) parts.push(`${res.importedOfficial} 个官方账号`);
      if (res.importedKeys) parts.push(`${res.importedKeys} 个 API Key`);
      pushToast({
        text: parts.length > 0 ? `已导入 ${parts.join('、')}` : '本机旧工具账号已全部同步',
        tone: 'ok',
      });
    } catch (err) {
      pushToast({
        text: `导入失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setImportingExt(false);
    }
  };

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

  const gatewayEndpoint = proxyBrief?.endpoint || `http://127.0.0.1:${proxyBrief?.port || defaultPort}/v1`;
  const gatewayKey = proxyBrief?.clientKey || '';
  const maskedGatewayKey =
    gatewayKey.length > 12 ? `${gatewayKey.slice(0, 8)}••••${gatewayKey.slice(-4)}` : gatewayKey || '点击打开查看';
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

        {/* Interactive 4-Step Walkthrough Dialog with Spotlight Guidance */}
        <UiDialog
          open={guideOpen}
          onOpenChange={setGuideOpen}
          title={`快速上手指引 (${completedCount}/4)`}
          footer={
            <div className="ah-guide-modal-foot">
              <button
                type="button"
                className="ah-text-link muted"
                onClick={() => setDismissQuickstart(true)}
              >
                不再自动提示
              </button>
              <div className="ah-guide-nav">
                {activeStepId !== 'provider' && (
                  <UiButton
                    variant="outline"
                    size="sm"
                    onClick={() =>
                      setPickedStep(
                        activeStepId === 'connect'
                          ? 'provider'
                          : activeStepId === 'multi'
                            ? 'connect'
                            : 'multi',
                      )
                    }
                  >
                    上一步
                  </UiButton>
                )}
                {activeStepId !== 'migrate' ? (
                  <UiButton
                    variant="primary"
                    size="sm"
                    onClick={() =>
                      setPickedStep(
                        activeStepId === 'provider'
                          ? 'connect'
                          : activeStepId === 'connect'
                            ? 'multi'
                            : 'migrate',
                      )
                    }
                  >
                    下一步
                  </UiButton>
                ) : (
                  <UiButton variant="primary" size="sm" onClick={() => setDismissQuickstart(true)}>
                    完成引导
                  </UiButton>
                )}
              </div>
            </div>
          }
        >
          <div className="ah-guide-modal-body">
            <UiStepper
              className="ah-stepper"
              variant="dots"
              clickable
              label="快速上手步骤"
              steps={onboardingSteps}
              current={activeStepId}
              onCurrentChange={setPickedStep}
            />

            <div className="ah-step-stage">
              {activeStepId === 'provider' && (
                <div className="ah-guide-body">
                  <div className="ah-guide-head">
                    <span className="ah-guide-badge">第 1/4 步</span>
                    <h4 className="ah-guide-title">添加官方订阅或 API Key</h4>
                  </div>
                  <div className="ah-guide-loc">
                    <MapPin size={12.5} />
                    <span>入口位置：顶部导航「供应商」→ 右上角「+ 添加」</span>
                  </div>
                  <ol className="ah-guide-list">
                    <li>官方订阅支持捕获本机登录会话或浏览器 OAuth，自动同步 5h / 周限配额。</li>
                    <li>API Key 填入站点地址与密钥后，自动探测余额并按协议分组。</li>
                  </ol>
                  <div className="ah-step-actions">
                    <UiButton
                      variant="primary"
                      size="sm"
                      onClick={() =>
                        guideToTarget('top-providers', '点此进入供应商，右上角添加账号或 Key', () =>
                          setActiveTab('providers'),
                        )
                      }
                    >
                      带我前往供应商
                    </UiButton>
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        setGuideOpen(false);
                        openOfficialModal('antigravity');
                      }}
                    >
                      登录官方账号
                    </UiButton>
                  </div>
                </div>
              )}

              {activeStepId === 'connect' && (
                <div className="ah-guide-body">
                  <div className="ah-guide-head">
                    <span className="ah-guide-badge">第 2/4 步</span>
                    <h4 className="ah-guide-title">一键写入本机 AI 客户端配置</h4>
                  </div>
                  <div className="ah-guide-loc">
                    <MapPin size={12.5} />
                    <span>入口位置：左侧应用栏或首页「已安装应用」卡片</span>
                  </div>
                  <ol className="ah-guide-list">
                    <li>点选任意已装工具进入专区，选定官方账号或 API Key 一键应用（自动留 `.bak` 备份）。</li>
                    <li>切换完成后点「启动」立即生效，也可直接复制下方地址供任意 SDK 接入。</li>
                  </ol>
                  {quickTools.length > 0 ? (
                    <div className="ah-tool-pills">
                      {quickTools.map((p) => {
                        const isConn = Boolean(p.configured || p.mode === 'official');
                        return (
                          <button
                            key={p.id}
                            type="button"
                            className="ah-tool-pill"
                            onClick={() => {
                              setGuideOpen(false);
                              openClientZone(p.id);
                            }}
                          >
                            <PlatformLogo id={p.id} size={16} />
                            <span>{p.name}</span>
                            {isConn && <span className="ohlao-dot ok" aria-hidden="true" />}
                          </button>
                        );
                      })}
                      {hiddenInstalledCount > 0 && (
                        <span className="ah-text-link muted">+{hiddenInstalledCount} 个</span>
                      )}
                    </div>
                  ) : (
                    <div className="ah-step-actions">
                      <UiButton
                        variant="primary"
                        size="sm"
                        onClick={() => {
                          setGuideOpen(false);
                          setInstallAppsOpen(true);
                        }}
                      >
                        安装本机工具
                      </UiButton>
                    </div>
                  )}

                  {localProxyEnabled ? (
                    <div className="ah-endpoint-strip">
                      <span className="ah-ep-pair">
                        <span className="ah-ep-lbl">本地网关</span>
                        <code className="ah-ep-val">{gatewayEndpoint}</code>
                        <UiCopyButton
                          className="ohlao-copy-compact"
                          text={gatewayEndpoint}
                          label="复制"
                          onCopied={() => pushToast({ text: '已复制 API 地址', tone: 'ok', durationMs: 1800 })}
                          onError={() => pushToast({ text: '复制失败', tone: 'warn' })}
                        />
                      </span>
                      <span className="ah-ep-divider" aria-hidden="true" />
                      <span className="ah-ep-pair">
                        <span className="ah-ep-lbl">密钥</span>
                        <code className="ah-ep-val">{maskedGatewayKey}</code>
                        {gatewayKey && (
                          <UiCopyButton
                            className="ohlao-copy-compact"
                            text={gatewayKey}
                            label="复制"
                            onCopied={() => pushToast({ text: '已复制 API 密钥', tone: 'ok', durationMs: 1800 })}
                            onError={() => pushToast({ text: '复制失败', tone: 'warn' })}
                          />
                        )}
                      </span>
                      <button
                        type="button"
                        className="ah-text-link"
                        onClick={() => {
                          setGuideOpen(false);
                          setLocalProxyDrawerOpen(true);
                        }}
                      >
                        网关设置
                      </button>
                    </div>
                  ) : relayEndpoint ? (
                    <div className="ah-endpoint-strip">
                      <span className="ah-ep-pair">
                        <span className="ah-ep-lbl">当前中转站点</span>
                        <code className="ah-ep-val">{relayEndpoint}</code>
                        <UiCopyButton
                          className="ohlao-copy-compact"
                          text={relayEndpoint}
                          label="复制"
                          onCopied={() => pushToast({ text: '已复制站点地址', tone: 'ok', durationMs: 1800 })}
                          onError={() => pushToast({ text: '复制失败', tone: 'warn' })}
                        />
                      </span>
                      <button
                        type="button"
                        className="ah-text-link"
                        onClick={() => {
                          setGuideOpen(false);
                          openCloudAccountModal('cloud');
                        }}
                      >
                        云端账号
                      </button>
                    </div>
                  ) : null}

                  <div className="ah-step-actions">
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        guideToTarget('home-apps', '点击这里任意客户端卡片即可绑定账号并启动')
                      }
                    >
                      在页面高亮应用区
                    </UiButton>
                  </div>
                </div>
              )}

              {activeStepId === 'multi' && (
                <div className="ah-guide-body">
                  <div className="ah-guide-head">
                    <span className="ah-guide-badge">第 3/4 步</span>
                    <h4 className="ah-guide-title">多号接力与托盘秒切</h4>
                  </div>
                  <div className="ah-guide-loc">
                    <MapPin size={12.5} />
                    <span>日常用法：关窗轻量常驻 → 点击系统托盘图标或按 Ctrl+K 快速切号</span>
                  </div>
                  <ol className="ah-guide-list">
                    <li>关闭主窗口自动回收 WebView2，仅留原生托盘与 3D 桌宠（约 24 MB）。</li>
                    <li>在托盘面板点选客户端即可展开备用账号一键接力，双击桌宠可随时唤回主窗。</li>
                  </ol>
                  <div className="ah-step-actions">
                    <UiButton
                      variant="primary"
                      size="sm"
                      onClick={() => {
                        setGuideOpen(false);
                        openOfficialModal('antigravity');
                      }}
                    >
                      再加一个官方账号
                    </UiButton>
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        guideToTarget('top-providers', '在供应商页查看全部多号配额与推荐接力', () =>
                          setActiveTab('providers'),
                        )
                      }
                    >
                      查看全部配额
                    </UiButton>
                  </div>
                </div>
              )}

              {activeStepId === 'migrate' && (
                <div className="ah-guide-body">
                  <div className="ah-guide-head">
                    <span className="ah-guide-badge">第 4/4 步</span>
                    <h4 className="ah-guide-title">迁移旧账号、跨端记忆与 MCP 矩阵</h4>
                  </div>
                  <div className="ah-guide-loc">
                    <MapPin size={12.5} />
                    <span>入口位置：顶部导航「记忆与规则」与「扩展」</span>
                  </div>
                  <ol className="ah-guide-list">
                    <li>支持无损导入 Cockpit / CC-Switch 历史账号，不覆盖原工具数据。</li>
                    <li>在顶部「记忆与规则」同步全局指令与开启护栏，在「扩展」一次勾选下发 MCP。</li>
                  </ol>
                  <div className="ah-step-actions">
                    {extNewCount > 0 && (
                      <UiButton
                        variant="primary"
                        size="sm"
                        loading={importingExt}
                        onClick={() => void handleImportExternal()}
                      >
                        一键导入 {extNewCount} 个旧账号
                      </UiButton>
                    )}
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        guideToTarget('top-memory', '点此管理跨端记忆库、知识图谱、规则与护栏', () =>
                          openMemorySection('vault'),
                        )
                      }
                    >
                      前往记忆与规则
                    </UiButton>
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        guideToTarget('top-plugins', '点此通过矩阵一次向多端同步 MCP 与 Skills', () =>
                          openPluginSection('mcp'),
                        )
                      }
                    >
                      前往扩展中心
                    </UiButton>
                  </div>
                </div>
              )}
            </div>
          </div>
        </UiDialog>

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
                <Compass size={13} strokeWidth={1.85} />
                <span>快速上手</span>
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
