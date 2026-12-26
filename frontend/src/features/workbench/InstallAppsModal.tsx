import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Download,
  ExternalLink,
  Play,
  RefreshCw,
  Search,
  Smartphone,
  Square,
  X,
} from 'lucide-react';
import { UiBadge, UiButton, UiCopyButton, UiEmptyState, UiQrCode } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, apiPost, openExternalUrl } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import '@/shared/styles/ModalsCommon.css';

interface PrereqItem {
  id: string;
  name: string;
  installed: boolean;
  version?: string;
  canAutoInstall?: boolean;
}

interface CatalogAppItem {
  appId: string;
  name: string;
  group: 'chat' | 'desktop' | 'cli' | 'mobile' | string;
  categoryLabel?: string;
  beginnerBadge?: string;
  plainIntro?: string;
  installMethod?: string;
  needsNode?: boolean;
  canAutoInstall?: boolean;
  canDirectLaunch?: boolean;
  installed?: boolean;
  configured?: boolean;
  officialUrl?: string;
  desktopUrl?: string;
}

interface MobileAppItem {
  appId: string;
  name: string;
  platforms?: string[];
  badge?: string;
  plainIntro?: string;
  officialUrl?: string;
  downloadUrl?: string;
  qrUrl?: string;
  apkDownloadSupported?: boolean;
  downloadedPath?: string;
}

interface MobileConnectGuide {
  endpoint?: string;
  baseUrlOpenAI?: string;
  baseUrlAnthropic?: string;
  defaultModel?: string;
  hasConfiguredKey?: boolean;
  keyMask?: string;
  steps?: string[];
}

interface BootstrapJob {
  jobId: string;
  appId: string;
  appName: string;
  status: 'running' | 'succeeded' | 'failed' | 'cancelled' | string;
  progressPct: number;
  stageLabel: string;
  error?: string;
  guidedOnly?: boolean;
  canLaunch?: boolean;
}

type CategoryFilter = 'all' | 'chat' | 'desktop' | 'cli' | 'mobile';

export function InstallAppsModal() {
  const { installAppsOpen, setInstallAppsOpen, refreshState, pushToast } = useApp();

  const [loading, setLoading] = useState(false);
  const [prereqs, setPrereqs] = useState<PrereqItem[]>([]);
  const [items, setItems] = useState<CatalogAppItem[]>([]);
  const [mobileApps, setMobileApps] = useState<MobileAppItem[]>([]);
  const [mobileGuide, setMobileGuide] = useState<MobileConnectGuide | null>(null);
  const [jobs, setJobs] = useState<BootstrapJob[]>([]);

  const [category, setCategory] = useState<CategoryFilter>('all');
  const [query, setQuery] = useState('');
  const [prereqBusyId, setPrereqBusyId] = useState<string | null>(null);
  const [launchingId, setLaunchingId] = useState<string | null>(null);
  const prevRunningCountRef = useRef(0);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [preRes, catRes, jobRes] = await Promise.allSettled([
        apiGet<{ items?: PrereqItem[] }>('/api/bootstrap/prereqs'),
        apiGet<{
          items?: CatalogAppItem[];
          mobileApps?: MobileAppItem[];
          mobileConnectGuide?: MobileConnectGuide;
        }>('/api/bootstrap/catalog'),
        apiGet<{ jobs?: BootstrapJob[] }>('/api/bootstrap/jobs'),
      ]);
      if (preRes.status === 'fulfilled') setPrereqs(preRes.value.items ?? []);
      if (catRes.status === 'fulfilled') {
        setItems(catRes.value.items ?? []);
        setMobileApps(catRes.value.mobileApps ?? []);
        setMobileGuide(catRes.value.mobileConnectGuide ?? null);
      }
      if (jobRes.status === 'fulfilled') setJobs(jobRes.value.jobs ?? []);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!installAppsOpen) return;
    void loadAll();
  }, [installAppsOpen, loadAll]);

  const hasRunningJob = useMemo(() => jobs.some((j) => j.status === 'running'), [jobs]);

  useEffect(() => {
    if (!installAppsOpen) return;
    if (!hasRunningJob) {
      if (prevRunningCountRef.current > 0) {
        prevRunningCountRef.current = 0;
        void loadAll();
        void refreshState();
      }
      return;
    }
    prevRunningCountRef.current = 1;
    const timer = setInterval(() => {
      void apiGet<{ jobs?: BootstrapJob[] }>('/api/bootstrap/jobs')
        .then((res) => {
          const next = res.jobs ?? [];
          setJobs(next);
          if (!next.some((j) => j.status === 'running')) {
            void loadAll();
            void refreshState();
          }
        })
        .catch(() => {});
    }, 1000);
    return () => clearInterval(timer);
  }, [installAppsOpen, hasRunningJob, loadAll, refreshState]);

  const latestJobByApp = useMemo(() => {
    const map: Record<string, BootstrapJob> = {};
    for (const j of jobs) {
      if (!map[j.appId]) map[j.appId] = j;
    }
    return map;
  }, [jobs]);

  const filteredItems = useMemo(() => {
    if (category === 'mobile') return [];
    const q = query.trim().toLowerCase();
    return items.filter((it) => {
      if (category !== 'all' && it.group !== category) return false;
      if (!q) return true;
      return (
        it.name.toLowerCase().includes(q) ||
        it.appId.toLowerCase().includes(q) ||
        (it.plainIntro ?? '').toLowerCase().includes(q)
      );
    });
  }, [items, category, query]);

  if (!installAppsOpen) return null;

  const handleInstallPrereq = async (id: string, name: string) => {
    setPrereqBusyId(id);
    try {
      const res = await apiPost<{ ok?: boolean; job?: BootstrapJob; error?: string }>('/api/bootstrap/prereq', {
        id,
        async: true,
      });
      if (res.job) {
        setJobs((prev) => [res.job as BootstrapJob, ...prev]);
        pushToast({ text: `已开始配置 ${name}`, tone: 'default' });
      } else if (res.error) {
        pushToast({ text: res.error, tone: 'err' });
      }
    } catch (err) {
      pushToast({ text: `安装失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setPrereqBusyId(null);
    }
  };

  const handleInstallApp = async (appId: string, name: string) => {
    try {
      const res = await apiPost<{ ok?: boolean; job?: BootstrapJob; error?: string }>('/api/bootstrap/install', {
        appId,
        autoConfigure: true,
      });
      if (res.job) {
        setJobs((prev) => [res.job as BootstrapJob, ...prev.filter((x) => x.jobId !== res.job?.jobId)]);
        pushToast({ text: `正在处理 ${name}`, tone: 'default' });
      } else if (res.error) {
        pushToast({ text: res.error, tone: 'err' });
      }
    } catch (err) {
      pushToast({ text: `启动安装失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleCancelJob = async (jobId: string) => {
    try {
      await apiPost('/api/bootstrap/cancel', { jobId });
      const res = await apiGet<{ jobs?: BootstrapJob[] }>('/api/bootstrap/jobs');
      setJobs(res.jobs ?? []);
      pushToast({ text: '已取消安装任务', tone: 'warn' });
    } catch (err) {
      pushToast({ text: `取消失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleLaunchApp = async (appId: string, name: string) => {
    setLaunchingId(appId);
    try {
      await apiPost('/api/bootstrap/launch', { appId });
      pushToast({ text: `已启动 ${name}`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: `启动失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setLaunchingId(null);
    }
  };

  const visiblePrereqs = prereqs.filter((p) => p.id === 'nodejs' || p.id === 'git' || p.id === 'winget' || p.id === 'brew');

  return (
    <div
      className="ohlao-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="安装更多 AI 软件"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) setInstallAppsOpen(false);
      }}
    >
      <div className="ohlao-modal-card xl">
        <div className="ohlao-modal-head">
          <div className="ohlao-modal-title">安装更多 AI 软件</div>
          <div className="cm-row-actions">
            <UiButton variant="ghost" size="sm" loading={loading} onClick={() => void loadAll()}>
              <RefreshCw size={13} />
              刷新
            </UiButton>
            <button type="button" className="ohlao-icon-btn" aria-label="关闭" onClick={() => setInstallAppsOpen(false)}>
              <X size={15} />
            </button>
          </div>
        </div>

        <div className="ohlao-modal-body">
          {visiblePrereqs.length > 0 && (
            <div className="cm-prereq-strip">
              {visiblePrereqs.map((p) => {
                const running = jobs.find((j) => j.appId === `prereq-${p.id}` && j.status === 'running');
                return (
                  <div key={p.id} className="cm-prereq-pill">
                    <span className={`ohlao-dot ${p.installed ? 'ok' : 'warn'}`} />
                    <span>{p.name}</span>
                    {p.installed && p.version && (
                      <span className="cm-mono" style={{ color: 'var(--ui-muted)', fontSize: 12 }}>
                        {p.version}
                      </span>
                    )}
                    {!p.installed && p.canAutoInstall && (
                      <UiButton
                        variant="outline"
                        size="sm"
                        loading={prereqBusyId === p.id || Boolean(running)}
                        onClick={() => void handleInstallPrereq(p.id, p.name)}
                      >
                        安装
                      </UiButton>
                    )}
                  </div>
                );
              })}
            </div>
          )}

          <div className="cm-install-toolbar">
            <div className="cm-seg-row" role="tablist" aria-label="客户端分类">
              {(
                [
                  { id: 'all', label: `全部 (${items.length})` },
                  { id: 'chat', label: '桌面对话' },
                  { id: 'desktop', label: '图形编程' },
                  { id: 'cli', label: '终端工具' },
                  { id: 'mobile', label: '手机端' },
                ] as const
              ).map((tab) => (
                <button
                  key={tab.id}
                  type="button"
                  role="tab"
                  aria-selected={category === tab.id}
                  className={`cm-seg-btn${category === tab.id ? ' active' : ''}`}
                  onClick={() => setCategory(tab.id)}
                >
                  {tab.label}
                </button>
              ))}
            </div>

            {category !== 'mobile' && (
              <div style={{ position: 'relative', width: 220 }}>
                <Search
                  size={13}
                  style={{
                    position: 'absolute',
                    left: 10,
                    top: '50%',
                    transform: 'translateY(-50%)',
                    color: 'var(--ui-muted)',
                    pointerEvents: 'none',
                  }}
                />
                <input
                  type="text"
                  className="cm-input"
                  style={{ paddingLeft: 30, width: '100%' }}
                  placeholder="筛选软件名称..."
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </div>
            )}
          </div>

          {category === 'mobile' ? (
            <div className="cm-section">
              <div className="ohlao-hairline-list">
                {mobileApps.map((m) => (
                  <div key={m.appId} className="ohlao-hairline-row" style={{ alignItems: 'flex-start' }}>
                    <div className="cm-mobile-grid" style={{ width: '100%' }}>
                      <div style={{ display: 'flex', justifyContent: 'center' }}>
                        <UiQrCode value={m.qrUrl || m.downloadUrl || m.officialUrl || ''} size={136} label={m.name} />
                      </div>
                      <div className="cm-row-main" style={{ gap: 6 }}>
                        <div className="cm-row-title">
                          <Smartphone size={14} />
                          <span>{m.name}</span>
                          {m.badge && <UiBadge variant="quiet" tone="neutral">{m.badge}</UiBadge>}
                        </div>
                        {m.plainIntro && <span className="cm-row-sub">{m.plainIntro}</span>}
                        <div className="cm-row-actions" style={{ marginTop: 4 }}>
                          {m.apkDownloadSupported && (
                            <UiButton
                              variant="primary"
                              size="sm"
                              onClick={() => void handleInstallApp(m.appId, m.name)}
                            >
                              <Download size={13} />
                              下载 APK
                            </UiButton>
                          )}
                          {m.officialUrl && (
                            <UiButton
                              variant="outline"
                              size="sm"
                              onClick={() => openExternalUrl(m.officialUrl || '')}
                            >
                              <ExternalLink size={13} />
                              官方页面
                            </UiButton>
                          )}
                        </div>
                      </div>
                    </div>
                  </div>
                ))}
              </div>

              {mobileGuide && (
                <div className="ohlao-hairline-list">
                  <div className="ohlao-hairline-row">
                    <div className="cm-row-main">
                      <span className="cm-row-title">OpenAI 兼容 Base URL</span>
                      <span className="cm-row-sub cm-mono">{mobileGuide.baseUrlOpenAI || mobileGuide.endpoint}</span>
                    </div>
                    <UiCopyButton text={mobileGuide.baseUrlOpenAI || mobileGuide.endpoint || ''} label="复制" />
                  </div>
                  {mobileGuide.steps && mobileGuide.steps.length > 0 && (
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main" style={{ gap: 4 }}>
                        {mobileGuide.steps.map((step) => (
                          <span key={step} className="cm-row-sub">
                            {step}
                          </span>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>
          ) : filteredItems.length === 0 ? (
            <UiEmptyState compact title="未找到匹配的软件" />
          ) : (
            <div className="cm-app-grid">
              {filteredItems.map((app) => {
                const job = latestJobByApp[app.appId];
                const isRunning = job?.status === 'running';
                return (
                  <div key={app.appId} className={`cm-app-card${app.installed ? ' installed' : ''}`}>
                    <div className="cm-row-main" style={{ gap: 6 }}>
                      <div className="cm-app-top">
                        <div className="cm-row-title">
                          <PlatformLogo id={app.appId} size={22} />
                          <span>{app.name}</span>
                          {app.installed && (
                            <UiBadge variant="dot" tone="success">
                              已安装
                            </UiBadge>
                          )}
                        </div>
                        {app.categoryLabel && <UiBadge variant="quiet" tone="neutral">{app.categoryLabel}</UiBadge>}
                      </div>
                      {app.plainIntro && <span className="cm-row-sub">{app.plainIntro}</span>}

                      {job && (isRunning || job.status === 'failed') && (
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 4, marginTop: 4 }}>
                          <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                            <span style={{ color: job.status === 'failed' ? 'var(--ui-danger)' : 'var(--ui-muted)' }}>
                              {job.status === 'failed' ? job.error || '安装未完成' : job.stageLabel}
                            </span>
                            {isRunning && <span className="cm-mono">{job.progressPct}%</span>}
                          </div>
                          {isRunning && (
                            <div className="cm-job-bar">
                              <div className="cm-job-fill" style={{ width: `${Math.max(6, job.progressPct)}%` }} />
                            </div>
                          )}
                        </div>
                      )}
                    </div>

                    <div className="cm-app-foot">
                      <div>
                        {app.officialUrl && (
                          <UiButton
                            variant="ghost"
                            size="sm"
                            onClick={() => openExternalUrl(app.officialUrl || '')}
                          >
                            <ExternalLink size={12} />
                            官网
                          </UiButton>
                        )}
                      </div>
                      <div className="cm-row-actions">
                        {isRunning && job ? (
                          <UiButton variant="outline" size="sm" onClick={() => void handleCancelJob(job.jobId)}>
                            <Square size={12} />
                            取消
                          </UiButton>
                        ) : app.installed ? (
                          app.canDirectLaunch && (
                            <UiButton
                              variant="outline"
                              size="sm"
                              loading={launchingId === app.appId}
                              onClick={() => void handleLaunchApp(app.appId, app.name)}
                            >
                              <Play size={12} />
                              启动
                            </UiButton>
                          )
                        ) : (
                          <UiButton
                            variant="primary"
                            size="sm"
                            onClick={() => void handleInstallApp(app.appId, app.name)}
                          >
                            <Download size={12} />
                            安装
                          </UiButton>
                        )}
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        <div className="ohlao-modal-foot">
          <UiButton variant="ghost" size="sm" onClick={() => setInstallAppsOpen(false)}>
            关闭
          </UiButton>
        </div>
      </div>
    </div>
  );
}
