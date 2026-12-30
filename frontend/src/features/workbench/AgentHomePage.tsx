import React, { useEffect, useMemo, useState } from 'react';
import {
  Check,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Copy,
  ExternalLink,
  ListFilter,
  Plus,
  X,
} from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, apiPost } from '@/lib/api';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import { useApp } from '@/store/AppContext';
import type { PlatformInfo } from '@/shared/types';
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
    openMemorySection,
    openPluginSection,
    openDiyItem,
    openOfficialModal,
    openCloudAccountModal,
    setInstallAppsOpen,
    setLocalProxyDrawerOpen,
    refreshState,
    pushToast,
  } = useApp();

  const [dismissed, setDismissed] = useState<boolean>(readQuickstartDismissed);
  const [allToolsOpen, setAllToolsOpen] = useState<boolean>(() => readQuickstartDismissed());
  const [installMoreOpen, setInstallMoreOpen] = useState<boolean>(false);
  const [copiedField, setCopiedField] = useState<string>('');
  const [proxyBrief, setProxyBrief] = useState<LocalProxyBrief | null>(null);
  const [extNewCount, setExtNewCount] = useState<number>(0);
  const [importingExt, setImportingExt] = useState<boolean>(false);
  const [launchingId, setLaunchingId] = useState<string>('');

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

  const setDismissQuickstart = (next: boolean) => {
    setDismissed(next);
    if (next) setAllToolsOpen(true);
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

  return (
    <main className="ohlao-inset-pane ah-pane" aria-label="Agent 总览">
      <div className="ah-container">
        {/* 1. Dismissible 4-Step Quick Start Card */}
        {!dismissed && (
          <section className="ah-card" aria-label="快速上手">
            <div className="ah-card-head">
              <div className="ah-card-title-row">
                <span className="ah-card-title">快速上手</span>
                <span className="ah-progress">已完成 {completedCount}/4</span>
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

            <ol className="ah-steps">
              {/* Step 1: Single Primary CTA on entire canvas */}
              <li className="ah-step">
                <span className={`ah-step-num${step1Done ? ' is-done' : ''}`}>
                  {step1Done ? <Check size={12} strokeWidth={2.4} /> : '1'}
                </span>
                <div className="ah-step-body">
                  <div className="ah-step-title">登录已付费订阅或添加供应商</div>
                  <div className="ah-step-sub">配置后，账号和模型在所有工具里都能直接切换使用</div>
                  <div className="ah-step-actions">
                    <UiButton variant="primary" size="sm" onClick={() => setActiveTab('providers')}>
                      添加供应商
                    </UiButton>
                    {totalAccounts > 0 && (
                      <span className="ah-step-meta">已配置 {totalAccounts} 个账号</span>
                    )}
                  </div>
                </div>
              </li>

              {/* Step 2: 1-Click Tool Pills + Inline Gateway/Endpoint Row */}
              <li className="ah-step">
                <span className={`ah-step-num${step2Done ? ' is-done' : ''}`}>
                  {step2Done ? <Check size={12} strokeWidth={2.4} /> : '2'}
                </span>
                <div className="ah-step-body">
                  <div className="ah-step-title">接入一个 AI 工具</div>
                  <div className="ah-step-sub">
                    {installedTools.length > 0
                      ? `在这台电脑找到了 ${installedTools.length} 个工具，点一下即可配置：`
                      : '尚未检测到已安装工具，点击下方「管理」即可安装：'}
                  </div>

                  {quickTools.length > 0 && (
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
                        <button
                          type="button"
                          className="ah-text-link muted"
                          onClick={() => setAllToolsOpen(true)}
                        >
                          下方还有 {hiddenInstalledCount} 个
                        </button>
                      )}
                    </div>
                  )}

                  {localProxyEnabled ? (
                    <div className="ah-endpoint-block">
                      <div className="ah-endpoint-hint">或将任意应用与 SDK 接入本地网关：</div>
                      <div className="ah-endpoint-strip">
                        <span className="ah-ep-pair">
                          <span className="ah-ep-lbl">API 地址</span>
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
                          <span className="ah-ep-lbl">API 密钥</span>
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
                      </div>
                      <div>
                        <button
                          type="button"
                          className="ah-text-link"
                          onClick={() => setLocalProxyDrawerOpen(true)}
                        >
                          打开网关
                        </button>
                      </div>
                    </div>
                  ) : relayEndpoint ? (
                    <div className="ah-endpoint-block">
                      <div className="ah-endpoint-strip">
                        <span className="ah-ep-pair">
                          <span className="ah-ep-lbl">当前线路</span>
                          <code className="ah-ep-val">{relayEndpoint}</code>
                          <button
                            type="button"
                            className="ah-copy-ico"
                            title="复制线路地址"
                            aria-label="复制线路地址"
                            onClick={() => void copyText('relay', relayEndpoint, '线路地址')}
                          >
                            {copiedField === 'relay' ? <Check size={12} /> : <Copy size={12} />}
                          </button>
                        </span>
                      </div>
                      <div>
                        <button
                          type="button"
                          className="ah-text-link"
                          onClick={() => openCloudAccountModal('cloud')}
                        >
                          管理云端账号
                        </button>
                      </div>
                    </div>
                  ) : null}
                </div>
              </li>

              {/* Step 3 */}
              <li className="ah-step">
                <span className={`ah-step-num${step3Done ? ' is-done' : ''}`}>
                  {step3Done ? <Check size={12} strokeWidth={2.4} /> : '3'}
                </span>
                <div className="ah-step-body">
                  <div className="ah-step-title">再加一个账号</div>
                  <div className="ah-step-sub">一个额度用完，随时一键切换下一个</div>
                  <div className="ah-step-actions">
                    <button
                      type="button"
                      className="ah-text-link"
                      onClick={() => openOfficialModal('antigravity')}
                    >
                      打开
                    </button>
                  </div>
                </div>
              </li>

              {/* Step 4 */}
              <li className="ah-step">
                <span className={`ah-step-num${step4Done ? ' is-done' : ''}`}>
                  {step4Done ? <Check size={12} strokeWidth={2.4} /> : '4'}
                </span>
                <div className="ah-step-body">
                  <div className="ah-step-title">把已有的资料带进来</div>
                  <div className="ah-step-sub">各个工具里的旧账号、记忆、规则、MCP 和 Skills</div>
                  <div className="ah-step-actions">
                    {extNewCount > 0 && (
                      <button
                        type="button"
                        className="ah-text-link accent"
                        disabled={importingExt}
                        onClick={() => void handleImportExternal()}
                      >
                        {importingExt ? '导入中…' : `一键导入 ${extNewCount} 个旧工具账号`}
                      </button>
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
                      管理 MCP
                    </button>
                  </div>
                </div>
              </li>
            </ol>
          </section>
        )}

        {/* 2. Collapsible All Installed Tools Bar */}
        <section className="ah-all-section" aria-label="本机已安装工具">
          <div className="ah-bar">
            <span className="ah-bar-spacer" aria-hidden="true" />
            <button
              type="button"
              className="ah-bar-toggle"
              aria-expanded={allToolsOpen}
              onClick={() => setAllToolsOpen((v) => !v)}
            >
              <span>
                {allToolsOpen ? '收起全部' : '显示全部'} {installedTools.length} 个工具
              </span>
              {allToolsOpen ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
            </button>
            <button
              type="button"
              className="ah-bar-manage"
              onClick={() => setInstallAppsOpen(true)}
            >
              <ListFilter size={13} strokeWidth={1.85} />
              <span>管理</span>
            </button>
          </div>

          {allToolsOpen && (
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
                  const sub = isOff ? '官方模式' : isConn ? p.defaultModel || '已配置' : '未配置';
                  const dotTone = isConn ? 'ok' : isOff ? 'info' : '';
                  const canLaunch = p.id === 'antigravity' || Boolean(p.executablePath);
                  return (
                    <div
                      key={p.id}
                      className="ah-tool-row"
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
                        <span className="ah-tool-row-name">{p.name}</span>
                        <span className="ah-tool-row-sub">
                          <span className={`ohlao-dot${dotTone ? ` ${dotTone}` : ''}`} />
                          <span>{sub}</span>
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
                            <span>启动</span>
                          </button>
                        )}
                        <ChevronRight size={14} className="ah-row-chev" />
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          )}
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

        {/* 4. Quiet Footer Strip */}
        <footer className="ah-foot-row">
          <div className="ah-foot-left">
            <span className="ah-foot-label">外观与桌宠</span>
            <span className="ah-foot-hint">多端配色、壁纸与桌面精灵</span>
            {dismissed && (
              <button
                type="button"
                className="ah-text-link muted"
                onClick={() => setDismissQuickstart(false)}
              >
                显示快速上手
              </button>
            )}
          </div>
          <button
            type="button"
            className="ah-text-link"
            onClick={() => openDiyItem('themes')}
          >
            <Plus size={12.5} />
            <span>去装扮</span>
          </button>
        </footer>
      </div>
    </main>
  );
}
