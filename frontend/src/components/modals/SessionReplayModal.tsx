import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  FileDown,
  RefreshCw,
  Wrench,
  X,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState, UiSkeleton } from '@ai-design-system/react/core';
import { apiGet } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import '@/pages/InsightsPage.css';

interface ReplaySummary {
  totalTurns?: number;
  peakContextTokens?: number;
  avgCacheHitRate?: number;
  cacheReadTokens?: number;
  wastedUncachedTokens?: number;
  estimatedWasteUsd?: number;
  totalToolContextTokens?: number;
  totalToolCalls?: number;
  dropCount?: number;
  headline?: string;
}

interface ReplayRecommendation {
  title?: string;
  text?: string;
  wastedTokens?: number;
}

interface ReplayTurn {
  turn?: number;
  model?: string;
  input?: number;
  cacheRead?: number;
  cacheHitRate?: number;
  deltaHitRate?: number;
  dropFlag?: boolean;
  dropReason?: string;
  dropReasonLabel?: string;
  preview?: string;
}

interface ReplayToolWaste {
  rank?: number;
  tool?: string;
  turn?: number;
  summary?: string;
  target?: string;
  estimatedTokens?: number;
  sharePct?: number;
}

interface SessionReplayResponse {
  ok?: boolean;
  error?: string;
  needNode?: boolean;
  id?: string;
  source?: string;
  clientLabel?: string;
  title?: string;
  model?: string;
  project?: string;
  cwd?: string;
  summary?: ReplaySummary;
  recommendations?: ReplayRecommendation[];
  turns?: ReplayTurn[];
  topToolWaste?: ReplayToolWaste[];
}

function fmtCompactTok(n: number | undefined): string {
  const v = Number(n) || 0;
  if (v >= 1_000_000_000) return `${(v / 1_000_000_000).toFixed(2)}B`;
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(2)}M`;
  if (v >= 1_000) return `${(v / 1_000).toFixed(1)}k`;
  return String(Math.round(v));
}

function fmtCountK(n: number | undefined): string {
  const v = Number(n) || 0;
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(1)}M`;
  if (v >= 10_000) return `${(v / 1_000).toFixed(1)}k`;
  return String(Math.round(v));
}

function stripEmoji(s: string | undefined): string {
  return String(s ?? '')
    .replace(/[\u{1F300}-\u{1FAFF}]/gu, '')
    .replace(/\s+/g, ' ')
    .trim();
}

async function copyClipboardText(txt: string): Promise<void> {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(txt);
      return;
    } catch {
      // fallback
    }
  }
  const ta = document.createElement('textarea');
  ta.value = txt;
  ta.style.position = 'fixed';
  ta.style.left = '-9999px';
  ta.style.top = '0';
  ta.style.opacity = '0';
  document.body.appendChild(ta);
  ta.select();
  document.execCommand('copy');
  ta.remove();
}

export function SessionReplayModal() {
  const { sessionReplayModal, closeSessionReplayModal, pushToast } = useApp();
  const [loading, setLoading] = useState(false);
  const [data, setData] = useState<SessionReplayResponse | null>(null);
  const [errMsg, setErrMsg] = useState<string>('');
  const [copyingHandoff, setCopyingHandoff] = useState(false);
  const [exportingMd, setExportingMd] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);

  const open = sessionReplayModal.open;
  const sessionId = sessionReplayModal.sessionId ?? '';
  const client = sessionReplayModal.client ?? '';

  useEffect(() => {
    if (!open || !sessionId) return;
    const ctrl = new AbortController();
    setLoading(true);
    setErrMsg('');
    setData(null);

    const qs = new URLSearchParams({ id: sessionId });
    if (client) qs.set('source', client);

    apiGet<SessionReplayResponse>(`/api/insights/session?${qs.toString()}`, ctrl.signal)
      .then((res) => {
        if (ctrl.signal.aborted) return;
        if (!res || !res.ok) {
          setErrMsg(res?.error || '未找到原始会话逐轮记录');
          setData(null);
        } else {
          setData(res);
        }
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted) return;
        setErrMsg(err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false);
      });

    const handleExportMd = async () => {
    const src = data?.source || client;
    if (!sessionId) return;
    setExportingMd(true);
    try {
      const qs = new URLSearchParams({ id: sessionId });
      if (src) qs.set('source', src);
      const res = await apiGet<{ ok?: boolean; filename?: string; markdown?: string; error?: string }>(
        `/api/insights/export-md?${qs.toString()}`,
      );
      if (!res?.ok || !res.markdown) {
        pushToast({ text: `导出 Markdown 失败：${res?.error || '未找到会话记录'}`, tone: 'err' });
        return;
      }
      const fname = res.filename || `session-${sessionId.slice(0, 12)}.md`;
      const blob = new Blob([res.markdown], { type: 'text/markdown;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = fname;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      await copyClipboardText(res.markdown).catch(() => {});
      pushToast({ text: `已导出 Markdown：${fname}`, tone: 'ok' });
    } catch (e) {
      pushToast({ text: `导出 Markdown 失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setExportingMd(false);
    }
  };

  return () => ctrl.abort();
  }, [open, sessionId, client, reloadTick]);

  if (!open) return null;

  const sum = data?.summary ?? {};
  const dropCount = Number(sum.dropCount ?? 0);
  const recs = Array.isArray(data?.recommendations) ? data.recommendations : [];
  const turns = Array.isArray(data?.turns) ? data.turns : [];
  const tools = Array.isArray(data?.topToolWaste) ? data.topToolWaste : [];

  const titleText = data ? stripEmoji(data.title || sessionId) : '单会话逐轮回放';
  const subParts = data
    ? [data.clientLabel || data.source || '', data.model || '', data.project || data.cwd || ''].filter(Boolean)
    : [client, sessionId].filter(Boolean);

  const handleCopyHandoff = async () => {
    const src = data?.source || client;
    if (!src || !sessionId) return;
    setCopyingHandoff(true);
    try {
      const qs = new URLSearchParams({ client: src, id: sessionId });
      const res = await apiGet<{ ok?: boolean; markdown?: string; error?: string; stats?: { approxTokens?: number } }>(
        `/api/insights/handoff?${qs.toString()}`,
      );
      if (!res?.ok || !res.markdown) {
        pushToast({ text: `提取接力包失败：${res?.error || '未找到会话记录'}`, tone: 'err' });
        return;
      }
      await copyClipboardText(res.markdown);
      const tokInfo = res.stats?.approxTokens ? ` · 源会话 ${fmtCompactTok(res.stats.approxTokens)}` : '';
      pushToast({ text: `已复制脱敏接力包${tokInfo}`, tone: 'ok' });
    } catch (e) {
      pushToast({ text: `提取接力包失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setCopyingHandoff(false);
    }
  };

  const handleExportMd = async () => {
    const src = data?.source || client;
    if (!sessionId) return;
    setExportingMd(true);
    try {
      const qs = new URLSearchParams({ id: sessionId });
      if (src) qs.set('source', src);
      const res = await apiGet<{ ok?: boolean; filename?: string; markdown?: string; error?: string }>(
        `/api/insights/export-md?${qs.toString()}`,
      );
      if (!res?.ok || !res.markdown) {
        pushToast({ text: `导出 Markdown 失败：${res?.error || '未找到会话记录'}`, tone: 'err' });
        return;
      }
      const fname = res.filename || `session-${sessionId.slice(0, 12)}.md`;
      const blob = new Blob([res.markdown], { type: 'text/markdown;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = fname;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      await copyClipboardText(res.markdown).catch(() => {});
      pushToast({ text: `已导出 Markdown：${fname}`, tone: 'ok' });
    } catch (e) {
      pushToast({ text: `导出 Markdown 失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setExportingMd(false);
    }
  };

  return (
    <div
      className="ohlao-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="会话回放"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) closeSessionReplayModal();
      }}
    >
      <div className="ohlao-modal-card xl">
        <div className="ohlao-modal-head">
          <div style={{ minWidth: 0, display: 'flex', flexDirection: 'column', gap: 2 }}>
            <div className="ohlao-modal-title" style={{ whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
              {titleText}
            </div>
            {subParts.length > 0 && (
              <div style={{ fontSize: 12, color: 'var(--ui-muted)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                {subParts.join(' · ')}
              </div>
            )}
          </div>
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
            <UiButton
              variant="outline"
              size="sm"
              loading={exportingMd}
              onClick={() => void handleExportMd()}
            >
              {!exportingMd && <FileDown size={13} />}
              <span>导出 MD</span>
            </UiButton>
            <button
              type="button"
              className="ohlao-icon-btn"
              aria-label="重新加载"
              title="重新加载"
              onClick={() => setReloadTick((t) => t + 1)}
            >
              <RefreshCw size={14} />
            </button>
            <button type="button" className="ohlao-icon-btn" aria-label="关闭" onClick={closeSessionReplayModal}>
              <X size={15} />
            </button>
          </div>
        </div>

        <div className="ohlao-modal-body">
          {loading ? (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <UiSkeleton lines={2} />
              <UiSkeleton lines={5} />
            </div>
          ) : errMsg ? (
            <UiEmptyState title="无法回放该会话" description={errMsg}>
              <UiButton variant="outline" size="sm" onClick={() => setReloadTick((t) => t + 1)}>
                重试
              </UiButton>
            </UiEmptyState>
          ) : data ? (
            <>
              <div className={`rp-banner ${dropCount > 0 ? 'warn' : 'ok'}`}>
                <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                  {dropCount > 0 ? (
                    <AlertTriangle size={15} style={{ color: 'var(--ui-warning)', flexShrink: 0 }} />
                  ) : (
                    <CheckCircle2 size={15} style={{ color: 'var(--ui-success)', flexShrink: 0 }} />
                  )}
                  <span>
                    {stripEmoji(
                      sum.headline || `共 ${sum.totalTurns ?? 0} 轮 · 检出 ${dropCount} 次缓存掉线`,
                    )}
                  </span>
                </div>
                <UiBadge variant="dot" tone={dropCount > 0 ? 'danger' : 'success'}>
                  {dropCount > 0 ? `掉线 ${dropCount} 次` : '缓存稳定'}
                </UiBadge>
              </div>

              <div className="rp-kpi-grid">
                <div className="ins-kpi-cell">
                  <span className="ins-kpi-lbl">总轮次 / 峰值上下文</span>
                  <strong className="ins-kpi-val" style={{ fontSize: 16 }}>
                    {fmtCountK(sum.totalTurns)} 轮
                  </strong>
                  <span className="ins-kpi-sub">峰值 {fmtCompactTok(sum.peakContextTokens)}</span>
                </div>
                <div className="ins-kpi-cell">
                  <span className="ins-kpi-lbl">均值缓存命中率</span>
                  <strong className="ins-kpi-val" style={{ fontSize: 16 }}>
                    {Number(sum.avgCacheHitRate ?? 0).toFixed(1)}%
                  </strong>
                  <span className="ins-kpi-sub">缓存读 {fmtCompactTok(sum.cacheReadTokens)}</span>
                </div>
                <div className="ins-kpi-cell">
                  <span className="ins-kpi-lbl">掉线重算消耗</span>
                  <strong className="ins-kpi-val" style={{ fontSize: 16 }}>
                    {fmtCompactTok(sum.wastedUncachedTokens)}
                  </strong>
                  <span className="ins-kpi-sub">额外 ≈ ${Number(sum.estimatedWasteUsd ?? 0).toFixed(2)}</span>
                </div>
                <div className="ins-kpi-cell">
                  <span className="ins-kpi-lbl">工具上下文负载</span>
                  <strong className="ins-kpi-val" style={{ fontSize: 16 }}>
                    {fmtCompactTok(sum.totalToolContextTokens)}
                  </strong>
                  <span className="ins-kpi-sub">调用 {fmtCountK(sum.totalToolCalls)} 次</span>
                </div>
              </div>

              {recs.length > 0 && (
                <>
                  <div className="rp-sec-title">优化建议 ({recs.length})</div>
                  <div className="ohlao-hairline-list">
                    {recs.map((rc, idx) => (
                      <div key={idx} className="rp-tool-row">
                        <div style={{ minWidth: 0 }}>
                          <div style={{ fontWeight: 600, color: 'var(--ui-text)' }}>
                            {stripEmoji(rc.title || '优化建议')}
                          </div>
                          {rc.text && (
                            <div style={{ fontSize: 12, color: 'var(--ui-muted)', marginTop: 2 }}>
                              {stripEmoji(rc.text)}
                            </div>
                          )}
                        </div>
                        {rc.wastedTokens ? (
                          <UiBadge variant="quiet" mono tone="warning">≈{fmtCompactTok(rc.wastedTokens)}</UiBadge>
                        ) : null}
                      </div>
                    ))}
                  </div>
                </>
              )}

              <div className="rp-sec-title">逐轮缓存命中轨迹 ({turns.length})</div>
              {turns.length > 0 ? (
                <div className="ohlao-hairline-list">
                  {turns.map((t, idx) => {
                    const isDrop = Boolean(t.dropFlag);
                    const hitPct = `${Number(t.cacheHitRate ?? 0).toFixed(1)}%`;
                    const hasDelta = typeof t.deltaHitRate === 'number' && Number(t.turn ?? 0) > 1;
                    const deltaStr = hasDelta
                      ? `${(t.deltaHitRate ?? 0) >= 0 ? '+' : ''}${(t.deltaHitRate ?? 0).toFixed(1)}%`
                      : '';
                    return (
                      <div key={idx} className={`rp-turn-row${isDrop ? ' drop' : ''}`}>
                        <div style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontWeight: 600 }}>
                          #{Number(t.turn ?? idx + 1)}
                        </div>
                        <div style={{ minWidth: 0 }}>
                          <div style={{ fontWeight: 600, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                            {t.model || data.model || '-'}
                          </div>
                          <div style={{ fontSize: 12, color: 'var(--ui-muted)', fontVariantNumeric: 'tabular-nums' }}>
                            入 {fmtCompactTok(t.input)} · 缓 {fmtCompactTok(t.cacheRead)}
                          </div>
                        </div>
                        <div className="ins-mono-r">
                          <div style={{ fontWeight: 600 }}>{hitPct}</div>
                          {deltaStr && (
                            <div style={{ fontSize: 12, color: isDrop ? 'var(--ui-danger)' : 'var(--ui-muted)' }}>
                              {deltaStr}
                            </div>
                          )}
                        </div>
                        <div style={{ textAlign: 'right' }}>
                          <UiBadge variant="dot" tone={isDrop ? 'danger' : 'success'}>
                            {isDrop ? t.dropReasonLabel || t.dropReason || '缓存掉线' : '命中稳定'}
                          </UiBadge>
                        </div>
                        <div
                          className="rp-col-prev"
                          style={{
                            fontSize: 12,
                            color: 'var(--ui-muted)',
                            whiteSpace: 'nowrap',
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                          }}
                          title={stripEmoji(t.preview)}
                        >
                          {stripEmoji(t.preview) || '-'}
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div style={{ fontSize: 12.5, color: 'var(--ui-muted)' }}>暂无逐轮 Token 明细</div>
              )}

              {tools.length > 0 && (
                <>
                  <div className="rp-sec-title" style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                    <Wrench size={13} />
                    <span>上下文膨胀工具 Top {tools.length}</span>
                  </div>
                  <div className="ohlao-hairline-list">
                    {tools.map((tw, idx) => (
                      <div key={idx} className="rp-tool-row">
                        <div style={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                          <span style={{ fontWeight: 600 }}>
                            #{Number(tw.rank ?? idx + 1)} {tw.tool || 'tool'}
                          </span>{' '}
                          <span style={{ fontSize: 12, color: 'var(--ui-muted)' }}>
                            (第 {Number(tw.turn ?? 1)} 轮)
                          </span>
                          {(tw.summary || tw.target) && (
                            <>
                              {' · '}
                              <code style={{ fontSize: 12 }}>{stripEmoji(tw.summary || tw.target)}</code>
                            </>
                          )}
                        </div>
                        <UiBadge variant="compound" prefix={fmtCompactTok(tw.estimatedTokens)} mono tone="warning">
                          {Number(tw.sharePct ?? 0).toFixed(1)}%
                        </UiBadge>
                      </div>
                    ))}
                  </div>
                </>
              )}
            </>
          ) : null}
        </div>

        <div className="ohlao-modal-foot">
          {data && (
            <UiButton variant="outline" size="sm" loading={copyingHandoff} onClick={() => void handleCopyHandoff()}>
              {!copyingHandoff && <Copy size={13} />}
              <span>复制接力包</span>
            </UiButton>
          )}
          <UiButton variant="ghost" size="sm" onClick={closeSessionReplayModal}>
            关闭
          </UiButton>
        </div>
      </div>
    </div>
  );
}
