import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  Brain,
  CheckCircle2,
  Clock,
  Layers,
  Play,
  Radio,
  RefreshCw,
  ShieldCheck,
  X,
} from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { apiGet, apiPost, cleanHost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  AuditReport,
  CostAuditMonitorResponse,
  CostAuditRunResponse,
  CostAuditStateResponse,
  IQMonitorEntry,
  KeyEntry,
} from '@/shared/types';
import '@/shared/styles/CredentialModals.css';
import './CostAuditModal.css';

const DEFAULT_QUICK_MODELS = ['claude-sonnet-4-6', 'claude-opus-4-6', 'gpt-5.4', 'gpt-5.3-codex'];

const PROTO_CHOICES = [
  { value: '', label: '自动识别' },
  { value: 'anthropic', label: 'Anthropic (/v1/messages)' },
  { value: 'openai', label: 'OpenAI Chat' },
  { value: 'responses', label: 'OpenAI Responses' },
];

function fmtTime(ts?: number): string {
  if (!ts) return '未执行';
  return new Date(ts * 1000).toLocaleTimeString('zh-CN', { hour12: false });
}

function fmtUsd(v?: number | null, digits = 5): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '--';
  return `$${v.toFixed(digits)}`;
}

function cacheBadge(status: string): { label: string; tone: 'ok' | 'warn' | 'err' | '' } {
  switch (status) {
    case 'discounted':
      return { label: '缓存真省钱', tone: 'ok' };
    case 'hit_overbilled':
      return { label: '疑假缓存扣费', tone: 'err' };
    case 'no_hit':
      return { label: '未命中缓存', tone: 'warn' };
    case 'hit_unverified':
      return { label: '命中待实扣验证', tone: 'warn' };
    default:
      return { label: '未测缓存', tone: '' };
  }
}

function fakeTypeBadge(fakeType: string, detected: boolean): { label: string; tone: 'ok' | 'warn' | 'err' | '' } {
  if (!detected && fakeType === 'clean') return { label: '真实流式正常', tone: 'ok' };
  switch (fakeType) {
    case 'empty_padding':
      return { label: '空包假首字', tone: 'err' };
    case 'first_char_stall':
      return { label: '假首字卡顿', tone: 'err' };
    case 'buffered_dump':
      return { label: '伪流式整包回吐', tone: 'err' };
    default:
      return { label: '未解析可见字', tone: 'warn' };
  }
}

export function CostAuditModal() {
  const { state, costAuditModal, closeCostAuditModal, refreshState, pushToast } = useApp();

  const keyEntry: KeyEntry | null = useMemo(() => {
    const keys = state?.keys ?? [];
    if (costAuditModal.keyId) {
      return keys.find((k) => k.id === costAuditModal.keyId) ?? null;
    }
    if (state?.currentId) {
      return keys.find((k) => k.id === state.currentId) ?? keys[0] ?? null;
    }
    return keys[0] ?? null;
  }, [costAuditModal.keyId, state?.keys, state?.currentId]);

  const platform = useMemo(() => {
    if (!costAuditModal.platformId) return null;
    return (state?.platforms ?? []).find((p) => p.id === costAuditModal.platformId) ?? null;
  }, [costAuditModal.platformId, state?.platforms]);

  const [model, setModel] = useState('');
  const [protocol, setProtocol] = useState('');
  const [nominalMult, setNominalMult] = useState('1.0');
  const [quotaCnyRate, setQuotaCnyRate] = useState('');
  const [testCache, setTestCache] = useState(true);
  const [testIq, setTestIq] = useState(true);
  const [testFakeFirstToken, setTestFakeFirstToken] = useState(true);

  const [running, setRunning] = useState<'none' | 'full' | 'iq_only'>('none');
  const [monitorBusy, setMonitorBusy] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  const [reports, setReports] = useState<AuditReport[]>([]);
  const [activeReport, setActiveReport] = useState<AuditReport | null>(null);
  const [monitor, setMonitor] = useState<IQMonitorEntry | null>(null);
  const [monitorInterval, setMonitorInterval] = useState('10');
  const [monitorIncludeStream, setMonitorIncludeStream] = useState(false);

  // Real upstream model list fetched via POST /api/platform/models
  const [upstreamModels, setUpstreamModels] = useState<string[]>([]);
  const [upstreamLoading, setUpstreamLoading] = useState(false);
  const [upstreamError, setUpstreamError] = useState('');
  const [upstreamExpanded, setUpstreamExpanded] = useState(false);

  const fetchUpstreamModels = useCallback(async (kid: string, pid: string, showToast = false) => {
    setUpstreamLoading(true);
    setUpstreamError('');
    try {
      const res = await apiPost<{ ok?: boolean; models?: string[]; error?: string }>(
        '/api/platform/models',
        { keyId: kid, platform: pid || 'antigravity' },
      );
      const list = Array.isArray(res.models) ? res.models.filter((s) => typeof s === 'string' && s.trim()) : [];
      setUpstreamModels(list);
      if (res.ok && list.length > 0) {
        setModel((prev) => (prev.trim() ? prev : list[0]));
        if (showToast) {
          pushToast({ text: `已获取上游 ${list.length} 个可用模型`, tone: 'ok', durationMs: 2200 });
        }
      } else {
        const err = res.error || '上游未返回模型列表';
        setUpstreamError(err);
        if (showToast) {
          pushToast({ text: `获取上游模型失败：${err}`, tone: 'warn' });
        }
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setUpstreamError(msg);
      if (showToast) {
        pushToast({ text: `获取上游模型失败：${msg}`, tone: 'warn' });
      }
    } finally {
      setUpstreamLoading(false);
    }
  }, [pushToast]);

  const loadAuditState = useCallback(async (kid: string) => {
    try {
      const res = await apiGet<CostAuditStateResponse>(`/api/cost-audit/state?keyId=${encodeURIComponent(kid)}`);
      const list = Array.isArray(res.reports) ? res.reports : [];
      setReports(list);
      setActiveReport((prev) => (prev && prev.keyId === kid ? prev : list[0] ?? null));
      const mon = (res.monitors ?? []).find((m) => m.keyId === kid) ?? null;
      setMonitor(mon);
      if (mon) {
        setMonitorInterval(String(mon.intervalMinutes || 10));
        setMonitorIncludeStream(Boolean(mon.testFakeFirstToken));
      } else {
        setMonitorInterval(String(res.defaultIntervalMinutes || 10));
        setMonitorIncludeStream(false);
      }
    } catch {
      // keep silent on initial modal load
    }
  }, []);

  useEffect(() => {
    if (!costAuditModal.open || !keyEntry) return;
    setErrorMsg('');
    const initModel =
      keyEntry.model ||
      platform?.defaultModel ||
      (keyEntry.groupPlatform === 'anthropic' ? DEFAULT_QUICK_MODELS[0] : DEFAULT_QUICK_MODELS[2]);
    setModel(initModel);
    setProtocol(
      keyEntry.protocol && keyEntry.protocol !== 'all'
        ? keyEntry.protocol
        : keyEntry.groupPlatform === 'anthropic'
          ? 'anthropic'
          : '',
    );
    setNominalMult(keyEntry.nominalMultiplier ? String(keyEntry.nominalMultiplier) : '1.0');
    setQuotaCnyRate(keyEntry.quotaCnyRate ? String(keyEntry.quotaCnyRate) : '');
    setActiveReport(null);
    setUpstreamModels([]);
    setUpstreamError('');
    setUpstreamExpanded(false);
    void loadAuditState(keyEntry.id);
    void fetchUpstreamModels(keyEntry.id, platform?.id || '', false);
  }, [costAuditModal.open, keyEntry, platform, loadAuditState, fetchUpstreamModels]);

  if (!costAuditModal.open || !keyEntry) return null;

  const siteHost = cleanHost(keyEntry.baseUrl || state?.endpoint);

  const runAudit = async (skipCostProbe: boolean) => {
    setRunning(skipCostProbe ? 'iq_only' : 'full');
    setErrorMsg('');
    try {
      const nom = Number(nominalMult);
      const cny = Number(quotaCnyRate);
      const res = await apiPost<CostAuditRunResponse>('/api/cost-audit/run', {
        keyId: keyEntry.id,
        model: model.trim(),
        protocol,
        nominalMultiplier: Number.isFinite(nom) && nom > 0 ? nom : 1.0,
        quotaCnyRate: Number.isFinite(cny) && cny >= 0 ? cny : 0,
        testCache: !skipCostProbe && testCache,
        testIq: skipCostProbe ? true : testIq,
        testFakeFirstToken: skipCostProbe ? true : testFakeFirstToken,
        skipCostProbe,
        saveKeyMeta: true,
      });
      if (res.report) {
        setActiveReport(res.report);
        if (res.report.ok) {
          setReports((prev) => [res.report, ...prev.filter((r) => r.id !== res.report.id)].slice(0, 30));
          pushToast({
            text: res.report.verdictTitle || '核验完成',
            tone: res.report.healthStatus === 'abnormal' ? 'err' : res.report.healthStatus === 'fluctuating' ? 'warn' : 'ok',
          });
        } else {
          setErrorMsg(res.report.error || res.error || '核验请求失败');
        }
      } else if (!res.ok) {
        setErrorMsg(res.error || '核验请求失败');
      }
      await refreshState();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setRunning('none');
    }
  };

  const handleToggleMonitor = async (nextEnabled: boolean, runNow = false) => {
    setMonitorBusy(true);
    setErrorMsg('');
    try {
      const mins = Math.max(1, Math.min(1440, Math.round(Number(monitorInterval) || 10)));
      const res = await apiPost<CostAuditMonitorResponse>('/api/cost-audit/monitor', {
        action: 'upsert',
        keyId: keyEntry.id,
        model: model.trim(),
        protocol,
        enabled: nextEnabled,
        intervalMinutes: mins,
        testFakeFirstToken: monitorIncludeStream,
        runNow,
      });
      if (res.monitor) {
        setMonitor(res.monitor);
      }
      pushToast({
        text: nextEnabled
          ? `已开启每 ${mins} 分钟智商巡检（ciallo 与 叮咚鸡双题）`
          : '已暂停该 KEY 定时智商巡检',
        tone: 'ok',
      });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setMonitorBusy(false);
    }
  };

  const handleRunMonitorNow = async () => {
    setMonitorBusy(true);
    setErrorMsg('');
    try {
      if (!monitor) {
        await handleToggleMonitor(true, true);
        return;
      }
      const res = await apiPost<CostAuditMonitorResponse>('/api/cost-audit/monitor', {
        action: 'run_now',
        keyId: keyEntry.id,
      });
      if (res.monitor) {
        setMonitor(res.monitor);
        const passed = res.monitor.lastPassed;
        pushToast({
          text: res.monitor.lastResult?.summary || (passed ? '定时巡检通过' : '定时巡检未通过'),
          tone: passed ? 'ok' : 'err',
        });
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setMonitorBusy(false);
    }
  };

  const rep = activeReport;
  const cacheInfo = rep ? cacheBadge(rep.cacheStatus) : null;
  const streamInfo = rep?.stream ? fakeTypeBadge(rep.stream.fakeType, rep.stream.fakeFirstTokenDetected) : null;

  return (
    <div
      className="ohlao-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="API 实扣与防掺水体检"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) closeCostAuditModal();
      }}
    >
      <div className="ohlao-modal-card ca-modal-card">
        <div className="ohlao-modal-head">
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <ShieldCheck size={17} strokeWidth={1.9} />
            <span>API 实扣与防掺水体检</span>
            <span className="ca-pill">{keyEntry.label || keyEntry.mask}</span>
            {siteHost && <span className="ca-pill">{siteHost}</span>}
          </div>
          <button type="button" className="cm-eye-btn" style={{ position: 'static', transform: 'none' }} onClick={closeCostAuditModal} aria-label="关闭">
            <X size={16} />
          </button>
        </div>

        <div className="ohlao-modal-body ca-modal-body">
          {/* Configuration Grid */}
          <div className="ca-config-grid">
            <div className="cm-field">
              <div className="ca-label-row">
                <label className="cm-label" htmlFor="ca-model">核验模型</label>
                <button
                  type="button"
                  className={`ca-fetch-btn${upstreamLoading ? ' is-spin' : ''}`}
                  disabled={upstreamLoading}
                  title="拉取该 KEY 上游 /v1/models 真实模型列表"
                  onClick={() => void fetchUpstreamModels(keyEntry.id, platform?.id || '', true)}
                >
                  <RefreshCw size={11} />
                  <span>{upstreamLoading ? '拉取中…' : '获取上游'}</span>
                </button>
              </div>
              <input
                id="ca-model"
                className="cm-input mono"
                list="ca-upstream-model-datalist"
                value={model}
                onChange={(e) => setModel(e.target.value)}
                placeholder={upstreamModels[0] || DEFAULT_QUICK_MODELS[0]}
                spellCheck={false}
              />
              <datalist id="ca-upstream-model-datalist">
                {upstreamModels.map((m) => (
                  <option key={m} value={m} />
                ))}
              </datalist>
            </div>
            <div className="cm-field">
              <label className="cm-label" htmlFor="ca-proto">请求协议</label>
              <select
                id="ca-proto"
                className="cm-select"
                value={protocol}
                onChange={(e) => setProtocol(e.target.value)}
              >
                {PROTO_CHOICES.map((p) => (
                  <option key={p.value} value={p.value}>{p.label}</option>
                ))}
              </select>
            </div>
            <div className="cm-field">
              <label className="cm-label" htmlFor="ca-nominal">标称倍率</label>
              <input
                id="ca-nominal"
                type="number"
                step="0.05"
                min="0.05"
                className="cm-input mono"
                value={nominalMult}
                onChange={(e) => setNominalMult(e.target.value)}
                placeholder="1.0"
              />
            </div>
            <div className="cm-field">
              <label className="cm-label" htmlFor="ca-cny">购入汇率 (¥/$1)</label>
              <input
                id="ca-cny"
                type="number"
                step="0.05"
                min="0"
                className="cm-input mono"
                value={quotaCnyRate}
                onChange={(e) => setQuotaCnyRate(e.target.value)}
                placeholder="选填 如 1.5"
              />
            </div>
          </div>

          <div className="ca-quick-models">
            <span className="cm-hint">
              {upstreamModels.length > 0
                ? `上游模型 (${upstreamModels.length})`
                : upstreamLoading
                  ? '正在获取上游模型…'
                  : '常用模型'}
            </span>
            {upstreamModels.length > 0 && (
              <select
                className="ca-upstream-select"
                aria-label="选择上游模型"
                value={upstreamModels.includes(model) ? model : ''}
                onChange={(e) => {
                  if (e.target.value) setModel(e.target.value);
                }}
              >
                <option value="">全部上游模型 ({upstreamModels.length})…</option>
                {upstreamModels.map((m) => (
                  <option key={m} value={m}>
                    {m}
                  </option>
                ))}
              </select>
            )}
            {(() => {
              const sourceList =
                upstreamModels.length > 0
                  ? Array.from(
                      new Set([
                        ...(keyEntry.model && upstreamModels.includes(keyEntry.model) ? [keyEntry.model] : []),
                        ...(platform?.defaultModel && upstreamModels.includes(platform.defaultModel)
                          ? [platform.defaultModel]
                          : []),
                        ...upstreamModels,
                      ]),
                    )
                  : Array.from(
                      new Set([
                        ...(keyEntry.model ? [keyEntry.model] : []),
                        ...(platform?.defaultModel ? [platform.defaultModel] : []),
                        ...DEFAULT_QUICK_MODELS,
                      ]),
                    );
              const visible = upstreamExpanded ? sourceList.slice(0, 24) : sourceList.slice(0, 6);
              return (
                <>
                  {visible.map((m) => (
                    <button
                      key={m}
                      type="button"
                      className={`ca-chip-btn${model === m ? ' active' : ''}`}
                      onClick={() => setModel(m)}
                    >
                      {m}
                    </button>
                  ))}
                  {sourceList.length > 6 && (
                    <button
                      type="button"
                      className="ca-chip-btn"
                      onClick={() => setUpstreamExpanded((v) => !v)}
                    >
                      {upstreamExpanded ? '收起' : `+${sourceList.length - 6} 更多`}
                    </button>
                  )}
                </>
              );
            })()}
            {upstreamError && upstreamModels.length === 0 && !upstreamLoading && (
              <span className="ca-pill warn" title={upstreamError}>
                上游拉取失败，已回退默认列表
              </span>
            )}
          </div>

          {/* Check toggles + primary actions */}
          <div className="ca-check-row">
            <div className="ca-checks-group">
              <label className="ca-check-label">
                <input type="checkbox" checked={testCache} onChange={(e) => setTestCache(e.target.checked)} />
                <span>2 轮实扣 + Prompt Cache</span>
              </label>
              <label className="ca-check-label">
                <input type="checkbox" checked={testIq} onChange={(e) => setTestIq(e.target.checked)} />
                <span>智商双题 (ciallo / 叮咚鸡)</span>
              </label>
              <label className="ca-check-label">
                <input type="checkbox" checked={testFakeFirstToken} onChange={(e) => setTestFakeFirstToken(e.target.checked)} />
                <span>SSE 假首字照妖镜</span>
              </label>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <UiButton
                variant="outline"
                size="sm"
                loading={running === 'iq_only'}
                disabled={running !== 'none'}
                onClick={() => void runAudit(true)}
              >
                <Brain size={14} />
                <span>仅测智商与假首字</span>
              </UiButton>
              <UiButton
                variant="primary"
                size="sm"
                loading={running === 'full'}
                disabled={running !== 'none'}
                onClick={() => void runAudit(false)}
              >
                <Play size={14} />
                <span>开始全面核验</span>
              </UiButton>
            </div>
          </div>

          {/* Opt-in 10-minute periodic IQ monitor bar */}
          <div className="ca-monitor-bar">
            <div className="ca-monitor-top">
              <div className="ca-monitor-title">
                <Clock size={14} strokeWidth={1.9} />
                <span>定时智商巡检（ciallo 含 ω 且 叮咚鸡 含 大狗）</span>
                {monitor?.enabled ? (
                  <span className="ca-pill ok">巡检中</span>
                ) : (
                  <span className="ca-pill">未开启</span>
                )}
              </div>
              <div className="ca-monitor-controls">
                <span className="cm-hint">间隔</span>
                <input
                  type="number"
                  min={1}
                  max={1440}
                  className="ca-mini-num"
                  value={monitorInterval}
                  onChange={(e) => setMonitorInterval(e.target.value)}
                  aria-label="巡检间隔分钟"
                />
                <span className="cm-hint">分钟</span>
                <label className="ca-check-label" style={{ fontSize: 12 }}>
                  <input
                    type="checkbox"
                    checked={monitorIncludeStream}
                    onChange={(e) => setMonitorIncludeStream(e.target.checked)}
                  />
                  <span>附测假首字</span>
                </label>
                {monitor?.enabled ? (
                  <>
                    <UiButton variant="ghost" size="sm" loading={monitorBusy} onClick={() => void handleRunMonitorNow()}>
                      <RefreshCw size={13} />
                      <span>立即测一次</span>
                    </UiButton>
                    <UiButton variant="outline" size="sm" disabled={monitorBusy} onClick={() => void handleToggleMonitor(false)}>
                      暂停
                    </UiButton>
                  </>
                ) : (
                  <UiButton variant="outline" size="sm" loading={monitorBusy} onClick={() => void handleToggleMonitor(true, true)}>
                    开启每 {Math.max(1, Math.round(Number(monitorInterval) || 10))} 分钟巡检
                  </UiButton>
                )}
              </div>
            </div>

            {monitor && (
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
                <div className="cm-hint" style={{ fontVariantNumeric: 'tabular-nums' }}>
                  上次 {fmtTime(monitor.lastRunAt)} / 通过 {monitor.passRuns}/{monitor.totalRuns}
                  {monitor.nextRunAt ? ` / 下次 ${fmtTime(monitor.nextRunAt)}` : ''}
                </div>
                {monitor.history && monitor.history.length > 0 && (
                  <div className="ca-history-strip" aria-label="近期巡检记录">
                    {monitor.history.map((pt, idx) => (
                      <span
                        key={`${pt.checkedAt}-${idx}`}
                        className={`ca-hist-dot ${pt.passed ? 'ok' : 'err'}`}
                        title={`${fmtTime(pt.checkedAt)} ${pt.passed ? '通过' : '未通过'} (${pt.passCount}/${pt.totalCount})`}
                      />
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>

          {errorMsg && (
            <div className="cm-feedback err" role="alert">
              {errorMsg}
            </div>
          )}

          {/* Main Report */}
          {rep && (
            <>
              <div className={`ca-verdict-banner ${rep.healthStatus}`}>
                <div className="ca-verdict-title">
                  {rep.healthStatus === 'healthy' ? (
                    <CheckCircle2 size={16} />
                  ) : (
                    <AlertTriangle size={16} />
                  )}
                  <span>{rep.verdictTitle}</span>
                </div>
                <div className="ca-verdict-meta">
                  {rep.model} ({rep.priceRule}) {fmtTime(rep.auditedAt)}
                </div>
              </div>

              <div className="ca-cards-grid">
                {/* Card 1: Real Deduction Multiplier */}
                <div className="ca-card">
                  <div className="ca-card-head">
                    <span className="ca-card-title">
                      <Activity size={14} />
                      <span>实扣倍率核验</span>
                    </span>
                    <span className={`ca-pill ${rep.billingKind === 'per_unit' ? 'warn' : rep.realMultiplier != null ? 'ok' : ''}`}>
                      {rep.billingKind === 'per_unit' ? '疑按次计费' : rep.deductSignalLabel || rep.balanceSource || '仅探测'}
                    </span>
                  </div>
                  <div className="ca-metric-big">
                    {rep.realMultiplier != null ? `${rep.realMultiplier.toFixed(2)}x` : '--'}
                  </div>
                  <div className="ca-metric-sub">
                    标称 {rep.nominalMultiplier.toFixed(2)}x
                    {rep.ratioDriftPct != null ? ` / 偏差 ${rep.ratioDriftPct >= 0 ? '+' : ''}${rep.ratioDriftPct.toFixed(1)}%` : ''}
                  </div>
                  <div className="ca-metric-sub">
                    官方基准 {fmtUsd(rep.totalOfficialCostUsd)} / 站内实扣 {fmtUsd(rep.totalDeductedQuota)}
                  </div>
                  {rep.cnyPerOfficialUsd != null && (
                    <div className="ca-metric-sub">
                      折合实付 ¥{rep.cnyPerOfficialUsd.toFixed(2)} / 官方 $1
                      {rep.officialDiscountFold != null ? `（约 ${rep.officialDiscountFold.toFixed(1)} 折）` : ''}
                    </div>
                  )}
                </div>

                {/* Card 2: Prompt Cache Hit & Discount */}
                <div className="ca-card">
                  <div className="ca-card-head">
                    <span className="ca-card-title">
                      <Layers size={14} />
                      <span>Prompt Cache 缓存核验</span>
                    </span>
                    {cacheInfo && <span className={`ca-pill ${cacheInfo.tone}`}>{cacheInfo.label}</span>}
                  </div>
                  <div className="ca-metric-big">
                    {rep.cacheTested ? `${rep.cacheHitRatePct.toFixed(1)}%` : '--'}
                  </div>
                  <div className="ca-metric-sub">
                    {rep.cacheSummary || '未启用 2 轮缓存核验'}
                  </div>
                  {rep.turn2DeductionDropPct != null && (
                    <div className="ca-metric-sub">
                      第 2 轮单轮实扣降幅 {rep.turn2DeductionDropPct.toFixed(1)}%
                    </div>
                  )}
                  {rep.upstreamTodayCachePct != null && (
                    <div className="ca-metric-sub">
                      站内今日上游缓存率 {rep.upstreamTodayCachePct.toFixed(1)}%
                    </div>
                  )}
                </div>

                {/* Card 3: Dual-Question IQ Check */}
                <div className="ca-card">
                  <div className="ca-card-head">
                    <span className="ca-card-title">
                      <Brain size={14} />
                      <span>模型智商双题校验</span>
                    </span>
                    {rep.iq ? (
                      <span className={`ca-pill ${rep.iq.passed ? 'ok' : 'err'}`}>
                        {rep.iq.passed ? `双题通过 ${rep.iq.passCount}/${rep.iq.totalCount}` : `未通过 ${rep.iq.passCount}/${rep.iq.totalCount}`}
                      </span>
                    ) : (
                      <span className="ca-pill">未检测</span>
                    )}
                  </div>
                  {rep.iq ? (
                    <div className="ca-iq-list">
                      {rep.iq.questions.map((q) => (
                        <div key={q.id} className="ca-iq-row">
                          <div className="ca-iq-row-head">
                            <strong>
                              {q.prompt}（需含「{q.expectedKeyword}」）
                            </strong>
                            <span className={`ca-pill ${q.passed ? 'ok' : 'err'}`}>
                              {q.passed ? '通过' : '未过'} {q.latencyMs}ms
                            </span>
                          </div>
                          <div className="ca-iq-reply">
                            {q.error ? `错误：${q.error}` : q.reply || '空回复'}
                          </div>
                        </div>
                      ))}
                    </div>
                  ) : (
                    <div className="ca-metric-sub">勾选「智商双题」后将同时询问 ciallo 与 叮咚鸡 并联合判定。</div>
                  )}
                </div>

                {/* Card 4: Fake First Token SSE Audit */}
                <div className="ca-card">
                  <div className="ca-card-head">
                    <span className="ca-card-title">
                      <Radio size={14} />
                      <span>SSE 假首字照妖镜</span>
                    </span>
                    {streamInfo ? (
                      <span className={`ca-pill ${streamInfo.tone}`}>{streamInfo.label}</span>
                    ) : (
                      <span className="ca-pill">未检测</span>
                    )}
                  </div>
                  {rep.stream ? (
                    <>
                      <div className="ca-sse-stats">
                        <div className="ca-sse-box">
                          <span className="ca-sse-label">响应头</span>
                          <span className="ca-sse-val">{rep.stream.headerTtfbMs}ms</span>
                        </div>
                        <div className="ca-sse-box">
                          <span className="ca-sse-label">首 SSE 包</span>
                          <span className="ca-sse-val">{rep.stream.firstSseEventMs}ms</span>
                        </div>
                        <div className="ca-sse-box">
                          <span className="ca-sse-label">真实首字</span>
                          <span className="ca-sse-val">{rep.stream.realFirstCharMs}ms</span>
                        </div>
                        <div className="ca-sse-box">
                          <span className="ca-sse-label">次包间隔</span>
                          <span className="ca-sse-val">{rep.stream.secondChunkGapMs}ms</span>
                        </div>
                      </div>
                      <div className="ca-metric-sub">
                        前置空包 {rep.stream.emptyChunksBeforeRealChar} 个 / 可见包 {rep.stream.visibleChunks} 个 / 总耗时 {rep.stream.totalDurationMs}ms
                      </div>
                      <div className="ca-metric-sub">{rep.stream.diagnosis}</div>
                    </>
                  ) : (
                    <div className="ca-metric-sub">勾选「SSE 假首字照妖镜」后将抓取真实流式分包，识别空包骗首字、首字卡顿与伪流式缓冲。</div>
                  )}
                </div>
              </div>

              {rep.warnings && rep.warnings.length > 0 && (
                <div className="ca-warn-list" role="status">
                  {rep.warnings.map((w, i) => (
                    <div key={i}>{w}</div>
                  ))}
                </div>
              )}

              {/* Progressive disclosure for raw turn token breakdown */}
              {rep.turns && rep.turns.length > 0 && (
                <details className="cm-details">
                  <summary>
                    <span>逐轮 Token 与扣费明细</span>
                    <span className="cm-hint">{rep.turns.length} 轮</span>
                  </summary>
                  <div className="cm-details-body" style={{ padding: 0 }}>
                    <table className="ca-turn-table">
                      <thead>
                        <tr>
                          <th>轮次</th>
                          <th>Fresh</th>
                          <th>写缓存</th>
                          <th>读缓存</th>
                          <th>输出</th>
                          <th>官方基准</th>
                          <th>站内实扣</th>
                          <th>单轮倍率</th>
                        </tr>
                      </thead>
                      <tbody>
                        {rep.turns.map((t) => (
                          <tr key={t.turn}>
                            <td>{t.role === 'cache_hit' ? '第 2 轮(缓存)' : '第 1 轮(冷启)'}</td>
                            <td>{t.usage.inputTokens}</td>
                            <td>{t.usage.cacheCreateTokens}</td>
                            <td>{t.usage.cacheReadTokens}</td>
                            <td>{t.usage.outputTokens}</td>
                            <td>{fmtUsd(t.cost.officialCostUsd)}</td>
                            <td>{fmtUsd(t.deductedQuota)}</td>
                            <td>{t.realMultiplier != null ? `${t.realMultiplier.toFixed(2)}x` : '--'}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </details>
              )}
            </>
          )}

          {/* Past Audit History Disclosure */}
          {reports.length > 1 && (
            <details className="cm-details">
              <summary>
                <span>历史核验记录</span>
                <span className="cm-hint">共 {reports.length} 条</span>
              </summary>
              <div className="cm-details-body">
                {reports.slice(0, 8).map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    className="ca-iq-row"
                    style={{ textAlign: 'left', cursor: 'pointer', width: '100%' }}
                    onClick={() => setActiveReport(r)}
                  >
                    <div className="ca-iq-row-head">
                      <span>{r.verdictTitle}</span>
                      <span className="cm-hint">{r.model} {fmtTime(r.auditedAt)}</span>
                    </div>
                  </button>
                ))}
              </div>
            </details>
          )}
        </div>

        <div className="ohlao-modal-foot">
          <span className="cm-hint" style={{ marginRight: 'auto' }}>
            实扣探测约消耗 2k tokens；定时巡检仅开启后运行
          </span>
          <UiButton variant="ghost" size="sm" onClick={closeCostAuditModal}>
            关闭
          </UiButton>
        </div>
      </div>
    </div>
  );
}
