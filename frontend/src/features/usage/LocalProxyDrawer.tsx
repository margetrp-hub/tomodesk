import React, { useCallback, useEffect, useState } from 'react';
import { Check, Copy, Eye, EyeOff, Network, Play, RefreshCw, RotateCcw, Square, X } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import './LocalProxyDrawer.css';

interface PoolPlatformCount {
  platform: string;
  ready: number;
  cooling: number;
}

interface LocalProxyStats {
  totalRequests: number;
  successRequests: number;
  failovers: number;
  avgTtftMs: number;
  promptTokens: number;
  cachedTokens: number;
  cacheHitPct: number;
}

interface LocalProxyStatus {
  ok?: boolean;
  enabled?: boolean;
  running: boolean;
  listen: string;
  endpoint: string;
  port: number;
  strategy: 'smart-quota' | 'round-robin' | 'sticky' | string;
  pinnedId?: string;
  clientKey?: string;
  pools?: PoolPlatformCount[];
  stats?: LocalProxyStats;
  error?: string;
}

const STRATEGY_OPTS: Array<{ id: 'smart-quota' | 'round-robin' | 'sticky'; label: string }> = [
  { id: 'smart-quota', label: '余量优先' },
  { id: 'round-robin', label: '轮询' },
  { id: 'sticky', label: '固定主力号' },
];

const PLAT_LABELS: Record<string, string> = {
  claude: 'Claude Code',
  codex: 'Codex',
  antigravity: 'Antigravity',
  gemini: 'Gemini CLI',
};

export function LocalProxyDrawer() {
  const { state, localProxyDrawerOpen, setLocalProxyDrawerOpen, pushToast } = useApp();
  const enabled = Boolean(state?.brand?.localProxyEnabled);
  const defaultPort = state?.brand?.localProxyDefaultPort || 8317;

  const [status, setStatus] = useState<LocalProxyStatus | null>(null);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState<'none' | 'toggle' | 'save' | 'regen'>('none');
  const [portDraft, setPortDraft] = useState<string>(String(defaultPort));
  const [strategyDraft, setStrategyDraft] = useState<'smart-quota' | 'round-robin' | 'sticky'>('smart-quota');
  const [showKey, setShowKey] = useState(false);
  const [copiedField, setCopiedField] = useState('');

  const loadStatus = useCallback(async () => {
    if (!enabled) return;
    setLoading(true);
    try {
      const res = await apiGet<LocalProxyStatus>('/api/local-proxy/status');
      setStatus(res);
      setPortDraft(String(res.port || defaultPort));
      const st = res.strategy === 'round-robin' || res.strategy === 'sticky' ? res.strategy : 'smart-quota';
      setStrategyDraft(st);
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, [enabled]);

  useEffect(() => {
    if (!localProxyDrawerOpen || !enabled) return;
    void loadStatus();
  }, [localProxyDrawerOpen, enabled, loadStatus]);

  if (!enabled || !localProxyDrawerOpen) return null;

  const copyText = async (field: string, text: string, label: string) => {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      setCopiedField(field);
      setTimeout(() => setCopiedField(''), 1600);
      pushToast({ text: `已复制${label}`, tone: 'ok', durationMs: 2000 });
    } catch {
      pushToast({ text: '复制失败', tone: 'warn' });
    }
  };

  const handleToggleRun = async () => {
    if (busy !== 'none') return;
    setBusy('toggle');
    try {
      const nextStop = Boolean(status?.running);
      const res = await apiPost<LocalProxyStatus>(nextStop ? '/api/local-proxy/stop' : '/api/local-proxy/start', {});
      if (res.ok === false) throw new Error(res.error || '操作失败');
      setStatus(res);
      pushToast({
        text: res.running ? `本地网关已启动：${res.endpoint}` : '本地网关已停止',
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy('none');
    }
  };

  const handleSaveConfig = async () => {
    if (busy !== 'none') return;
    const p = Number.parseInt(portDraft, 10);
    if (!Number.isFinite(p) || p < 1024 || p > 65535) {
      pushToast({ text: '端口范围须在 1024–65535 之间', tone: 'warn' });
      return;
    }
    setBusy('save');
    try {
      const res = await apiPost<LocalProxyStatus>('/api/local-proxy/config', {
        port: p,
        strategy: strategyDraft,
      });
      if (res.ok === false) throw new Error(res.error || '保存失败');
      setStatus(res);
      pushToast({ text: '已更新本地网关配置', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy('none');
    }
  };

  const handleRegenKey = async () => {
    if (busy !== 'none') return;
    setBusy('regen');
    try {
      const res = await apiPost<LocalProxyStatus>('/api/local-proxy/regenerate-key', {});
      if (res.ok === false) throw new Error(res.error || '重置密钥失败');
      setStatus(res);
      pushToast({ text: '已重新生成本地网关密钥', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy('none');
    }
  };

  const endpoint = status?.endpoint || `http://127.0.0.1:${portDraft || String(defaultPort)}/v1`;
  const rawKey = status?.clientKey || '';
  const maskedKey = rawKey.length > 18 ? `${rawKey.slice(0, 14)}••••${rawKey.slice(-4)}` : rawKey;
  const pools = status?.pools ?? [];
  const stats = status?.stats;
  const envSnippet = `OPENAI_BASE_URL=${endpoint}\nOPENAI_API_KEY=${rawKey}\nANTHROPIC_BASE_URL=${endpoint.replace(/\/v1$/, '')}\nANTHROPIC_AUTH_TOKEN=${rawKey}`;

  return (
    <div
      className="lp-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="本地网关"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) setLocalProxyDrawerOpen(false);
      }}
    >
      <aside className="lp-drawer">
        <div className="lp-head">
          <div className="lp-title">
            <Network size={15} strokeWidth={1.9} />
            <span>本地网关</span>
            <span className={`lp-state-pill${status?.running ? ' on' : ''}`}>
              <span className={`ohlao-dot${status?.running ? ' ok' : ''}`} />
              <span>{status?.running ? '运行中' : '已停止'}</span>
            </span>
          </div>
          <div className="lp-head-acts">
            <UiButton variant="ghost" size="sm" loading={loading} aria-label="刷新状态" onClick={() => void loadStatus()}>
              {!loading && <RefreshCw size={13} />}
            </UiButton>
            <button
              type="button"
              className="ohlao-icon-btn"
              aria-label="关闭"
              onClick={() => setLocalProxyDrawerOpen(false)}
            >
              <X size={15} />
            </button>
          </div>
        </div>

        <div className="lp-body">
          {/* Primary Power Bar */}
          <div className="lp-power-card">
            <div className="lp-power-meta">
              <div className="lp-mono-val">{endpoint}</div>
              <div className="lp-sub-meta">仅监听 127.0.0.1 · 订阅聚合池 · OpenAI / Anthropic 双协议</div>
            </div>
            <UiButton
              variant={status?.running ? 'outline' : 'primary'}
              size="sm"
              loading={busy === 'toggle'}
              onClick={() => void handleToggleRun()}
            >
              {status?.running ? <Square size={12} /> : <Play size={12} />}
              <span>{status?.running ? '停止网关' : '启动网关'}</span>
            </UiButton>
          </div>

          {/* Connection Credentials */}
          <section className="lp-sec">
            <div className="lp-sec-title">本地接入凭证</div>
            <div className="lp-kv-row">
              <span className="lp-kv-label">Base URL</span>
              <code className="lp-kv-code">{endpoint}</code>
              <UiButton
                variant="ghost"
                size="sm"
                onClick={() => void copyText('ep', endpoint, '网关地址')}
              >
                {copiedField === 'ep' ? <Check size={13} /> : <Copy size={13} />}
                <span>复制</span>
              </UiButton>
            </div>
            <div className="lp-kv-row">
              <span className="lp-kv-label">本地密钥</span>
              <code className="lp-kv-code">{showKey ? rawKey : maskedKey}</code>
              <button
                type="button"
                className="ohlao-icon-btn"
                aria-label={showKey ? '隐藏密钥' : '显示密钥'}
                onClick={() => setShowKey((v) => !v)}
              >
                {showKey ? <EyeOff size={13} /> : <Eye size={13} />}
              </button>
              <UiButton
                variant="ghost"
                size="sm"
                onClick={() => void copyText('key', rawKey, '本地网关密钥')}
              >
                {copiedField === 'key' ? <Check size={13} /> : <Copy size={13} />}
                <span>复制</span>
              </UiButton>
              <UiButton
                variant="ghost"
                size="sm"
                loading={busy === 'regen'}
                title="重新生成随机密钥"
                onClick={() => void handleRegenKey()}
              >
                <RotateCcw size={12} />
              </UiButton>
            </div>
            <UiButton
              variant="outline"
              size="sm"
              block
              onClick={() => void copyText('env', envSnippet, '环境变量配置')}
            >
              <Copy size={13} />
              <span>复制客户端环境变量（OpenAI + Anthropic）</span>
            </UiButton>
          </section>

          {/* Routing Strategy & Port */}
          <section className="lp-sec">
            <div className="lp-sec-title">调度策略与端口</div>
            <div className="lp-config-row">
              <div className="lp-seg-group" role="radiogroup" aria-label="选号调度策略">
                {STRATEGY_OPTS.map((opt) => (
                  <button
                    key={opt.id}
                    type="button"
                    role="radio"
                    aria-checked={strategyDraft === opt.id}
                    className={`lp-seg-btn${strategyDraft === opt.id ? ' active' : ''}`}
                    onClick={() => setStrategyDraft(opt.id)}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
              <div className="lp-port-box">
                <input
                  type="number"
                  min={1024}
                  max={65535}
                  className="lp-port-inp"
                  value={portDraft}
                  onChange={(e) => setPortDraft(e.target.value)}
                  aria-label="代理端口"
                />
                <UiButton variant="outline" size="sm" loading={busy === 'save'} onClick={() => void handleSaveConfig()}>
                  应用
                </UiButton>
              </div>
            </div>
          </section>

          {/* Pool Readiness */}
          <section className="lp-sec">
            <div className="lp-sec-title">四端号池就绪度</div>
            <div className="lp-pool-grid">
              {pools.map((p) => (
                <div key={p.platform} className="lp-pool-card">
                  <div className="lp-pool-hd">
                    <PlatformLogo id={p.platform} size={18} />
                    <span>{PLAT_LABELS[p.platform] || p.platform}</span>
                  </div>
                  <div className="lp-pool-meta">
                    <span className={p.ready > 0 ? 'lp-ok' : ''}>就绪 {p.ready}</span>
                    {p.cooling > 0 && <span className="lp-warn">· 冷却 {p.cooling}</span>}
                  </div>
                </div>
              ))}
            </div>
          </section>

          {/* Live Metrics */}
          <section className="lp-sec">
            <div className="lp-sec-title">实时代理指标</div>
            <div className="lp-metrics-grid">
              <div className="lp-metric">
                <span className="lp-metric-val">{stats?.totalRequests ?? 0}</span>
                <span className="lp-metric-lbl">总请求</span>
              </div>
              <div className="lp-metric">
                <span className="lp-metric-val">{stats?.failovers ?? 0}</span>
                <span className="lp-metric-lbl">自动切号</span>
              </div>
              <div className="lp-metric">
                <span className="lp-metric-val">{stats?.avgTtftMs ? `${stats.avgTtftMs}ms` : '—'}</span>
                <span className="lp-metric-lbl">平均首字</span>
              </div>
              <div className="lp-metric">
                <span className="lp-metric-val">{stats?.promptTokens ? `${stats.cacheHitPct}%` : '—'}</span>
                <span className="lp-metric-lbl">缓存命中</span>
              </div>
            </div>
          </section>
        </div>
      </aside>
    </div>
  );
}
