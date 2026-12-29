import React, { useCallback, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { Brain, Clock, RefreshCw, ShieldCheck } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  CostAuditMonitorResponse,
  CostAuditStateResponse,
  IQMonitorEntry,
  KeyReconciliationSummary,
} from '@/shared/types';
import './CostAuditModal.css';

function fmtTime(ts?: number): string {
  if (!ts) return '--';
  return new Date(ts * 1000).toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  });
}

export function CostReconciliationPanel({ headerSlot = null }: { headerSlot?: HTMLDivElement | null } = {}) {
  const { state, openCostAuditModal, pushToast } = useApp();
  const [loading, setLoading] = useState(true);
  const [reconciliation, setReconciliation] = useState<KeyReconciliationSummary[]>([]);
  const [monitors, setMonitors] = useState<IQMonitorEntry[]>([]);
  const [busyKey, setBusyKey] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiGet<CostAuditStateResponse>('/api/cost-audit/state');
      setReconciliation(Array.isArray(res.reconciliation) ? res.reconciliation : []);
      setMonitors(Array.isArray(res.monitors) ? res.monitors : []);
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleRunNow = async (keyId: string) => {
    setBusyKey(`run:${keyId}`);
    try {
      const res = await apiPost<CostAuditMonitorResponse>('/api/cost-audit/monitor', {
        action: 'run_now',
        keyId,
      });
      if (res.monitors) setMonitors(res.monitors);
      pushToast({
        text: res.monitor?.lastResult?.summary || '巡检完成',
        tone: res.monitor?.lastPassed ? 'ok' : 'err',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  const handleToggleMonitor = async (m: IQMonitorEntry) => {
    setBusyKey(`tog:${m.keyId}`);
    try {
      const res = await apiPost<CostAuditMonitorResponse>('/api/cost-audit/monitor', {
        action: 'upsert',
        keyId: m.keyId,
        model: m.model,
        protocol: m.protocol,
        enabled: !m.enabled,
        intervalMinutes: m.intervalMinutes || 10,
        testFakeFirstToken: Boolean(m.testFakeFirstToken),
      });
      if (res.monitors) setMonitors(res.monitors);
      pushToast({
        text: !m.enabled ? `已恢复 ${m.keyLabel || m.keyId} 定时巡检` : `已暂停 ${m.keyLabel || m.keyId} 定时巡检`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  const localKeys = state?.keys ?? [];

  const headerActions = (
    <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
      {localKeys.length > 0 && (
        <UiButton
          variant="primary"
          size="sm"
          onClick={() => openCostAuditModal({ keyId: state?.currentId || localKeys[0].id })}
        >
          立即核验当前 KEY
        </UiButton>
      )}
      <UiButton variant="outline" size="sm" loading={loading} onClick={() => void load()}>
        {!loading && <RefreshCw size={13} />}
        <span>刷新</span>
      </UiButton>
    </div>
  );

  return (
    <div className="ca-recon-page">
      {headerSlot ? (
        createPortal(headerActions, headerSlot)
      ) : (
        <div className="ca-recon-head">
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <ShieldCheck size={16} strokeWidth={1.9} />
            <strong style={{ fontSize: 14 }}>API 实扣对账、缓存率与智商巡检</strong>
          </div>
          {headerActions}
        </div>
      )}

      {/* Section 1: 10-minute IQ & Fake-First-Token Monitors */}
      <section className="ca-recon-section" aria-label="定时智商巡检列表">
        <div className="ca-recon-section-head">
          <div className="ca-monitor-title">
            <Brain size={14} />
            <span>每 10 分钟智商双题巡检（ciallo 含 ω 且 叮咚鸡 含 大狗）</span>
          </div>
          <span className="cm-hint">{monitors.filter((m) => m.enabled).length} 个运行中</span>
        </div>

        {monitors.length === 0 ? (
          <div className="ca-recon-row">
            <span className="cm-hint">尚未配置定时巡检。点击任意 API Key 的「实扣核验」即可一键开启每 10 分钟后台巡检。</span>
          </div>
        ) : (
          <div className="ca-recon-list">
            {monitors.map((m) => (
              <div key={m.keyId} className="ca-recon-row">
                <div className="ca-recon-main">
                  <div className="ca-recon-top">
                    <strong style={{ fontSize: 13 }}>{m.keyLabel || m.keyId}</strong>
                    {m.siteHost && <span className="ca-pill">{m.siteHost}</span>}
                    <span className="ca-pill">{m.model}</span>
                    <span className={`ca-pill ${m.enabled ? 'ok' : ''}`}>
                      <Clock size={11} />
                      <span>{m.enabled ? `每 ${m.intervalMinutes} 分钟` : '已暂停'}</span>
                    </span>
                    {m.lastPassed != null && (
                      <span className={`ca-pill ${m.lastPassed ? 'ok' : 'err'}`}>
                        {m.lastPassed ? '双题通过' : `连续失败 ${m.consecutiveFails}`}
                      </span>
                    )}
                  </div>
                  <div className="ca-metric-sub">
                    {m.lastResult?.summary || m.lastError || '等待首次执行'} / 上次 {fmtTime(m.lastRunAt)} / 通过率 {m.passRuns}/{m.totalRuns}
                  </div>
                  {m.history && m.history.length > 0 && (
                    <div className="ca-history-strip">
                      {m.history.map((pt, i) => (
                        <span
                          key={`${pt.checkedAt}-${i}`}
                          className={`ca-hist-dot ${pt.passed ? 'ok' : 'err'}`}
                          title={`${fmtTime(pt.checkedAt)} ${pt.passed ? '通过' : '失败'}`}
                        />
                      ))}
                    </div>
                  )}
                </div>
                <div className="ca-recon-actions">
                  <UiButton
                    variant="ghost"
                    size="sm"
                    loading={busyKey === `run:${m.keyId}`}
                    onClick={() => void handleRunNow(m.keyId)}
                  >
                    立即测
                  </UiButton>
                  <UiButton
                    variant="outline"
                    size="sm"
                    loading={busyKey === `tog:${m.keyId}`}
                    onClick={() => void handleToggleMonitor(m)}
                  >
                    {m.enabled ? '暂停' : '开启'}
                  </UiButton>
                  <UiButton
                    variant="ghost"
                    size="sm"
                    onClick={() => openCostAuditModal({ keyId: m.keyId })}
                  >
                    详情
                  </UiButton>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* Section 2: Passive Balance & Real-Cost Reconciliation Ledger */}
      <section className="ca-recon-section" aria-label="实扣与缓存对账台账">
        <div className="ca-recon-section-head">
          <div className="ca-monitor-title">
            <ShieldCheck size={14} />
            <span>KEY 实扣倍率、缓存命中率与余额对账台账</span>
          </div>
          <span className="cm-hint">{reconciliation.length} 个已记录 KEY</span>
        </div>

        {reconciliation.length === 0 ? (
          <div className="ca-recon-row">
            <span className="cm-hint">暂无核验或余额快照记录。查询余额或点击「实扣核验」后将自动沉淀至此。</span>
          </div>
        ) : (
          <div className="ca-recon-list">
            {reconciliation.map((item) => {
              const latest = item.latestAudit;
              return (
                <div key={item.keyId} className="ca-recon-row">
                  <div className="ca-recon-main">
                    <div className="ca-recon-top">
                      <strong style={{ fontSize: 13 }}>{item.keyLabel || item.keyId}</strong>
                      {item.siteHost && <span className="ca-pill">{item.siteHost}</span>}
                      {latest?.realMultiplier != null && (
                        <span
                          className={`ca-pill ${
                            latest.healthStatus === 'healthy'
                              ? 'ok'
                              : latest.healthStatus === 'abnormal'
                                ? 'err'
                                : 'warn'
                          }`}
                        >
                          实测 {latest.realMultiplier.toFixed(2)}x
                        </span>
                      )}
                      {item.latestCacheHitPct != null && (
                        <span className={`ca-pill ${item.latestCacheHitPct >= 50 ? 'ok' : 'warn'}`}>
                          缓存 {item.latestCacheHitPct.toFixed(1)}%
                        </span>
                      )}
                      {latest?.stream?.fakeFirstTokenDetected && (
                        <span className="ca-pill err">疑假首字</span>
                      )}
                      {latest?.iq && (
                        <span className={`ca-pill ${latest.iq.passed ? 'ok' : 'err'}`}>
                          智商 {latest.iq.passCount}/{latest.iq.totalCount}
                        </span>
                      )}
                    </div>
                    <div className="ca-metric-sub">
                      累计观测扣费 ${item.observedDeductedUsd.toFixed(4)}
                      {item.latestBalanceUsd != null ? ` / 最新余额 $${item.latestBalanceUsd.toFixed(2)}` : ''}
                      {item.latestTodayCostUsd != null ? ` / 今日实扣 $${item.latestTodayCostUsd.toFixed(4)}` : ''}
                      {` / 快照 ${item.snapshotCount} 次`}
                    </div>
                  </div>
                  <div className="ca-recon-actions">
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() => openCostAuditModal({ keyId: item.keyId })}
                    >
                      实扣核验
                    </UiButton>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
}
