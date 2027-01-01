import React, { useEffect, useMemo, useState } from 'react';
import {
  Activity,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Copy,
  ExternalLink,
  KeyRound,
  ListFilter,
  Network,
  Plus,
  ShieldCheck,
  X,
} from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { UiStepper, type StepperItem } from '@ai-design-system/react/domain';
import { formatCompactTierLabel, resolveOfficialTierInfo } from '@/shared/ui/AccountCards';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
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
  const [pickedStep, setPickedStep] = useState<string>('');
  const [installMoreOpen, setInstallMoreOpen] = useState<boolean>(false);
  const [copiedField, setCopiedField] = useState<string>('');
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
    try {
      window.localStorage.setItem(QUICKSTART_DISMISSED_KEY, next ? '1' : '0');
    } catch {
      // ignore
    }
  };

  const copyText = async (field: string, value: string, label: string) => {
    if (!value) return;
    try {
      await navigator.clipboard.writeText(value);
      setCopiedField(field);
      window.setTimeout(() => setCopiedField(''), 1600);
      pushToast({ text: `已复制${label}`, tone: 'ok', durationMs: 1800 });
    } catch {
      pushToast({ text: '复制失败', tone: 'warn' });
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

  return (
    <main className="ohlao-inset-pane ah-pane" aria-label="应用总览">
      <div className="ah-container">
        {/* 0. Live Pulse Status Strip (real-time telemetry at a glance, all clickable) */}
        <section className="ah-pulse-strip" aria-label="实时运行态势">
          <button
            type="button"
            className="ah-pulse-chip"
            onClick={() => setActiveTab('providers')}
            title="前往供应商与账号配额页"
          >
            <KeyRound size={13} className="ah-pulse-ico" />
            <span className="ah-pulse-lbl">账号池</span>
            <strong className="ah-pulse-val">{totalAccounts}</strong>
            {lowestQuotaPct !== null && (
              <span
                className={`ah-pulse-tag ${
                  lowestQuotaPct < 20 ? 'err' : lowestQuotaPct < 50 ? 'warn' : 'ok'
                }`}
              >
                最低 {lowestQuotaPct}%
              </span>
            )}
          </button>

          <button
            type="button"
            className="ah-pulse-chip"
            onClick={() => openUsageTab('insights')}
            title="查看今日会话用量与缓存省钱"
          >
            <Activity size={13} className="ah-pulse-ico" />
            <span className="ah-pulse-lbl">今日</span>
            <strong className="ah-pulse-val">
              {todayPulse ? `$${todayPulse.costUsd.toFixed(2)}` : '—'}
            </strong>
            {todayPulse && todayPulse.cacheHitRate > 0 && (
              <span className={`ah-pulse-tag ${todayPulse.cacheHitRate >= 65 ? 'ok' : ''}`}>
                缓存 {Math.round(todayPulse.cacheHitRate)}%
              </span>
            )}
          </button>

          <button
            type="button"
            className="ah-pulse-chip"
            onClick={() =>
              localProxyEnabled ? setLocalProxyDrawerOpen(true) : openSettingsModal('ext')
            }
            title={localProxyEnabled ? '打开本地网关' : '查看中转站点与线路测速'}
          >
            <Network size={13} className="ah-pulse-ico" />
            <span className="ah-pulse-lbl">{localProxyEnabled ? '本地网关' : '中转线路'}</span>
            <span
              className={`ohlao-dot ${
                localProxyEnabled ? (proxyBrief?.running ? 'ok' : '') : relayEndpoint ? 'ok' : ''
              }`}
            />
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
            <ShieldCheck size={13} className="ah-pulse-ico" />
            <span className="ah-pulse-lbl">安全护栏</span>
            <span className={`ohlao-dot${guardPulse && guardPulse.enabled > 0 ? ' ok' : ''}`} />
            <strong className="ah-pulse-val">
              {guardPulse ? `${guardPulse.enabled}/${guardPulse.total} 端` : '—'}
            </strong>
          </button>
        </section>

        {/* 1. Dismissible 4-Step Quick Start Card */}
        {!dismissed && (
          <section className="ah-card" aria-label="快速上手">
            <div className="ah-card-head">
              <div className="ah-card-title-row">
                <span className="ah-card-title">快速上手引导</span>
                <span className="ah-progress">已完成 {completedCount}/4 · 点击步骤查看教程</span>
              </div>
              <button
                type="button"
                className="ah-close-btn"
                title="收起快速上手"
                aria-label="收起快速上手"
                onClick={() => setDismissQuickstart(true)}
              >
                <X size={14} strokeWidth={1.85} />
              </button>
            </div>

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
                    <h4 className="ah-guide-title">添加官方订阅或 API Key（两者可同时纳管）</h4>
                  </div>
                  <p className="ah-guide-desc">
                    先准备至少一个模型来源：官方订阅适合直接使用 Claude / Codex / Antigravity / Gemini 套餐额度，API Key 适合接入中转站或自定义 OpenAI / Anthropic 接口。
                  </p>
                  <ol className="ah-guide-list">
                    <li>打开「供应商」页，点击右上角「+ 添加」选择「官方订阅账号」或「API Key」。</li>
                    <li>官方账号支持直接抓包本机已登录会话或浏览器 OAuth 授权，自动同步 5h / 周限配额。</li>
                    <li>API Key 填入站点地址与密钥后，会自动探测余额并按协议分组。</li>
                  </ol>
                  <div className="ah-guide-foot">
                    <div className="ah-step-actions">
                      <UiButton variant="primary" size="sm" onClick={() => setActiveTab('providers')}>
                        前往供应商页
                      </UiButton>
                      <UiButton variant="outline" size="sm" onClick={() => openOfficialModal('antigravity')}>
                        登录官方账号
                      </UiButton>
                      {totalAccounts > 0 && (
                        <span className="ah-step-meta">当前已纳管 {totalAccounts} 个账号</span>
                      )}
                    </div>
                    <div className="ah-guide-nav">
                      <button type="button" className="ah-text-link accent" onClick={() => setPickedStep('connect')}>
                        下一步：接入工具 →
                      </button>
                    </div>
                  </div>
                </div>
              )}

              {activeStepId === 'connect' && (
                <div className="ah-guide-body">
                  <div className="ah-guide-head">
                    <span className="ah-guide-badge">第 2/4 步</span>
                    <h4 className="ah-guide-title">一键写入本机 AI 客户端配置</h4>
                  </div>
                  <p className="ah-guide-desc">
                    无需手改 JSON / TOML 配置文件。点选下方任意已装工具进入详情页，选择要绑定的官方账号或 API Key，助手会自动备份原配置并一键生效。
                  </p>
                  <ol className="ah-guide-list">
                    <li>点击下方工具胶囊进入对应专区，选择「官方模式」或某条「API Key」点击应用。</li>
                    <li>切换完成后点击「启动」即可自动拉起或重启该工具使配置立即生效。</li>
                    <li>其他未列出的 SDK / 客户端可直接复制下方的接口地址与密钥接入。</li>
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
                            onClick={() => openClientZone(p.id)}
                          >
                            <PlatformLogo id={p.id} size={16} />
                            <span>{p.name}</span>
                            {isConn && <span className="ohlao-dot ok" aria-hidden="true" />}
                          </button>
                        );
                      })}
                      {hiddenInstalledCount > 0 && (
                        <span className="ah-text-link muted">+{hiddenInstalledCount} 个见下方</span>
                      )}
                    </div>
                  ) : (
                    <div className="ah-step-actions">
                      <UiButton variant="primary" size="sm" onClick={() => setInstallAppsOpen(true)}>
                        安装本机工具
                      </UiButton>
                    </div>
                  )}

                  {localProxyEnabled ? (
                    <div className="ah-endpoint-strip">
                      <span className="ah-ep-pair">
                        <span className="ah-ep-lbl">本地网关</span>
                        <code className="ah-ep-val">{gatewayEndpoint}</code>
                        <button
                          type="button"
                          className="ah-copy-ico"
                          title="复制地址"
                          aria-label="复制 API 地址"
                          onClick={() => void copyText('ep', gatewayEndpoint, 'API 地址')}
                        >
                          {copiedField === 'ep' ? <Check size={12} /> : <Copy size={12} />}
                        </button>
                      </span>
                      <span className="ah-ep-divider" aria-hidden="true" />
                      <span className="ah-ep-pair">
                        <span className="ah-ep-lbl">密钥</span>
                        <code className="ah-ep-val">{maskedGatewayKey}</code>
                        {gatewayKey && (
                          <button
                            type="button"
                            className="ah-copy-ico"
                            title="复制密钥"
                            aria-label="复制 API 密钥"
                            onClick={() => void copyText('key', gatewayKey, 'API 密钥')}
                          >
                            {copiedField === 'key' ? <Check size={12} /> : <Copy size={12} />}
                          </button>
                        )}
                      </span>
                      <button
                        type="button"
                        className="ah-text-link"
                        onClick={() => setLocalProxyDrawerOpen(true)}
                      >
                        网关设置
                      </button>
                    </div>
                  ) : relayEndpoint ? (
                    <div className="ah-endpoint-strip">
                      <span className="ah-ep-pair">
                        <span className="ah-ep-lbl">当前中转站点</span>
                        <code className="ah-ep-val">{relayEndpoint}</code>
                        <button
                          type="button"
                          className="ah-copy-ico"
                          title="复制站点地址"
                          aria-label="复制站点地址"
                          onClick={() => void copyText('relay', relayEndpoint, '站点地址')}
                        >
                          {copiedField === 'relay' ? <Check size={12} /> : <Copy size={12} />}
                        </button>
                      </span>
                      <button
                        type="button"
                        className="ah-text-link"
                        onClick={() => openCloudAccountModal('cloud')}
                      >
                        云端账号
                      </button>
                    </div>
                  ) : null}

                  <div className="ah-guide-foot">
                    <button type="button" className="ah-text-link muted" onClick={() => setPickedStep('provider')}>
                      ← 上一步
                    </button>
                    <button type="button" className="ah-text-link accent" onClick={() => setPickedStep('multi')}>
                      下一步：多账号切换 →
                    </button>
                  </div>
                </div>
              )}

              {activeStepId === 'multi' && (
                <div className="ah-guide-body">
                  <div className="ah-guide-head">
                    <span className="ah-guide-badge">第 3/4 步</span>
                    <h4 className="ah-guide-title">多号轮换与右下角托盘秒切</h4>
                  </div>
                  <p className="ah-guide-desc">
                    为常用客户端添加多个备用号或中转 Key 后，单一账号触发 5h / 周限配额时可秒级无缝接力，无需退出登录或手改环境变量。
                  </p>
                  <ol className="ah-guide-list">
                    <li>平时直接关闭主窗口即可进入「轻量驻留模式」（仅占 ~37 MB），随时点击右下角托盘图标弹出快捷面板。</li>
                    <li>在快捷面板中点选客户端即可展开全部账号，一键切换并即时查看今日用量与成本。</li>
                    <li>按全局热键 <code>Ctrl + Alt + O</code> 或双击桌面陪伴桌宠可随时唤回主窗口。</li>
                  </ol>
                  <div className="ah-guide-foot">
                    <div className="ah-step-actions">
                      <UiButton variant="primary" size="sm" onClick={() => openOfficialModal('antigravity')}>
                        再加一个官方账号
                      </UiButton>
                      <button
                        type="button"
                        className="ah-text-link"
                        onClick={() => setActiveTab('providers')}
                      >
                        查看全部配额与 Key
                      </button>
                    </div>
                    <div className="ah-guide-nav">
                      <button type="button" className="ah-text-link muted" onClick={() => setPickedStep('connect')}>
                        ← 上一步
                      </button>
                      <button type="button" className="ah-text-link accent" onClick={() => setPickedStep('migrate')}>
                        下一步：迁移资料 →
                      </button>
                    </div>
                  </div>
                </div>
              )}

              {activeStepId === 'migrate' && (
                <div className="ah-guide-body">
                  <div className="ah-guide-head">
                    <span className="ah-guide-badge">第 4/4 步</span>
                    <h4 className="ah-guide-title">把旧工具账号、记忆规则与 MCP 一次带进来</h4>
                  </div>
                  <p className="ah-guide-desc">
                    自动发现本机 Cockpit / CC-Switch 等工具里的历史配置，同时把全局记忆、系统指令与 MCP 服务统一同步到 Claude、Codex、Antigravity、OpenCode 等多端。
                  </p>
                  <ol className="ah-guide-list">
                    <li>有未导入的旧账号时，点击下方「一键导入」无损迁移，不覆盖原工具文件。</li>
                    <li>在「我的数据」统一维护跨端记忆库与规则（高危命令拦截可在「更多功能 → 护栏」独立开启）。</li>
                    <li>在「扩展 · MCP」通过复选矩阵一次勾选，即可把同一套 MCP 服务同步下发给全部客户端。</li>
                  </ol>
                  <div className="ah-guide-foot">
                    <div className="ah-step-actions">
                      {extNewCount > 0 ? (
                        <UiButton
                          variant="primary"
                          size="sm"
                          loading={importingExt}
                          onClick={() => void handleImportExternal()}
                        >
                          一键导入 {extNewCount} 个旧账号
                        </UiButton>
                      ) : (
                        <UiButton variant="primary" size="sm" onClick={() => setDismissQuickstart(true)}>
                          完成引导
                        </UiButton>
                      )}
                      <button
                        type="button"
                        className="ah-text-link"
                        onClick={() => openMemorySection('vault')}
                      >
                        打开记忆库
                      </button>
                      <button
                        type="button"
                        className="ah-text-link"
                        onClick={() => openPluginSection('mcp')}
                      >
                        管理 MCP 矩阵
                      </button>
                    </div>
                    <div className="ah-guide-nav">
                      <button type="button" className="ah-text-link muted" onClick={() => setPickedStep('multi')}>
                        ← 上一步
                      </button>
                    </div>
                  </div>
                </div>
              )}
            </div>
          </section>
        )}

        {/* 2. Installed Tools Section (clean left-aligned header, always visible) */}
        <section className="ah-all-section" aria-label="本机已安装工具">
          <div className="ah-sec-head">
            <div className="ah-sec-head-left">
              <h2 className="ah-sec-title">已安装应用</h2>
              <span className="ah-sec-cnt">{installedTools.length}</span>
            </div>
            <div className="ah-sec-head-acts">
              {dismissed && (
                <button
                  type="button"
                  className="ah-bar-manage"
                  onClick={() => setDismissQuickstart(false)}
                >
                  <span>显示上手引导</span>
                </button>
              )}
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
                    ? boundKey?.label || p.defaultModel || '已配置中转'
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
                            {offTier.tone === 'ultra' ? '✦ ' : ''}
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
                        {isConn && p.defaultModel && boundKey?.label && (
                          <span className="ah-mini-model" title={p.defaultModel}>
                            {p.defaultModel}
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
                          <ExternalLink size={12.5} />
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
