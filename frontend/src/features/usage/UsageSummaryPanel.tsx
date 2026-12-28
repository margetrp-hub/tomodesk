import React, { useCallback, useEffect, useState } from 'react';
import { RefreshCw } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { apiGet, cleanHost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type { UsageSummary, UsageSummaryEntry, UsageSummaryResp } from '@/shared/types';
import './UsageSummaryPanel.css';

// 19-client usage aggregation (stage 2): GET /api/usage/summary.
// Honesty rules mirrored from the core: gateway balance/today-cost are
// real billing numbers (absent → “未知” with the reason, never filled
// with an estimate); local session statistics are a separate estimate
// column with its own source label.

function fmtUsd(v?: number): string {
  return typeof v === 'number' ? `$${v.toFixed(2)}` : '—';
}

function fmtTokens(v?: number): string {
  if (typeof v !== 'number') return '—';
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(2)}M`;
  if (v >= 1_000) return `${(v / 1_000).toFixed(1)}K`;
  return String(v);
}

function statusBadge(e: UsageSummaryEntry) {
  switch (e.status) {
    case 'ok':
      return <UiBadge variant="dot" tone="success">正常</UiBadge>;
    case 'low':
      return <UiBadge variant="dot" tone="warning">余额偏低</UiBadge>;
    case 'critical':
      return <UiBadge variant="dot" tone="danger">余额严重不足</UiBadge>;
    default:
      return <UiBadge variant="dot" tone="neutral">未知</UiBadge>;
  }
}

export function UsageSummaryPanel() {
  const { pushToast } = useApp();
  const [summary, setSummary] = useState<UsageSummary | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    setBusy(true);
    try {
      const res = await apiGet<UsageSummaryResp>('/api/usage/summary');
      setSummary(res.summary);
      setError('');
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setError(msg);
      pushToast({ text: `读取用量总览失败：${msg}`, tone: 'err' });
    } finally {
      setBusy(false);
    }
  }, [pushToast]);

  useEffect(() => {
    void load();
  }, [load]);

  const t = summary?.totals;

  return (
    <div className="us-shell" data-testid="usage-summary-panel">
      <div className="us-head">
        <div className="us-totals">
          {t ? (
            <>
              <UiBadge variant="quiet" tone="accent">
                {t.platformCount} 端 · 已知 {t.knownCount} · 未知 {t.unknownCount}
              </UiBadge>
              <UiBadge variant="quiet" tone="neutral">
                网关余额合计 {fmtUsd(t.balanceUsd)}（{t.distinctWallets} 个钱包去重）
              </UiBadge>
              <UiBadge variant="quiet" tone="neutral">
                网关今日实扣 {fmtUsd(t.todayCostUsd)}
              </UiBadge>
              <UiBadge variant="quiet" tone="neutral">
                本地今日估算 {fmtUsd(t.localTodayCostUsd)}
              </UiBadge>
            </>
          ) : (
            <span className="us-note">{busy ? '正在聚合 19 端用量…' : '尚未读取'}</span>
          )}
        </div>
        <UiButton variant="outline" size="sm" loading={busy} onClick={() => void load()}>
          {!busy && <RefreshCw size={13} />}
          刷新
        </UiButton>
      </div>

      <div className="us-note">
        「网关真实」列来自网关 /v1/usage 账单接口，读不到时如实显示未知及原因；「本地估算」列来自本机会话扫描的价格表估算，与网关实扣分列、不合并。
        {summary?.generatedAt
          ? ` 生成于 ${new Date(summary.generatedAt * 1000).toLocaleTimeString('zh-CN', { hour12: false })}。`
          : ''}
      </div>

      {error && !summary ? (
        <div className="us-empty">读取失败：{error}</div>
      ) : (
        <div className="us-table-wrap">
          <table className="us-table">
            <thead>
              <tr>
                <th>客户端</th>
                <th>状态</th>
                <th>网关真实 · 余额</th>
                <th>网关真实 · 今日</th>
                <th>Key 过期</th>
                <th>本地估算 · 今日</th>
                <th>本地会话</th>
              </tr>
            </thead>
            <tbody>
              {(summary?.platforms ?? []).map((e) => (
                <tr key={e.platformId}>
                  <td>
                    <span className="us-name">{e.name}</span>
                    <span className="us-sub">
                      {e.mode === 'official' ? '官方账号模式' : cleanHost(e.endpoint) || '未配置网关'}
                      {e.keyMask ? ` · ${e.keyMask}` : ''}
                      {e.keyLabel ? ` · ${e.keyLabel}` : ''}
                    </span>
                  </td>
                  <td>
                    {statusBadge(e)}
                    {e.status === 'unknown' && e.unknownReason && (
                      <span className="us-sub us-unknown">{e.unknownReason}</span>
                    )}
                  </td>
                  <td className="us-num">
                    {typeof e.balanceUsd === 'number' ? (
                      <>
                        {fmtUsd(e.balanceUsd)}
                        <span className="us-sub">{e.balanceSource || '网关账单'}</span>
                      </>
                    ) : (
                      <span className="us-unknown">未知</span>
                    )}
                  </td>
                  <td className="us-num">
                    {typeof e.todayCostUsd === 'number' || typeof e.todayTokens === 'number' ? (
                      <>
                        {fmtUsd(e.todayCostUsd)}
                        <span className="us-sub">{fmtTokens(e.todayTokens)} tokens</span>
                      </>
                    ) : (
                      <span className="us-unknown">未知</span>
                    )}
                  </td>
                  <td className="us-num">
                    {typeof e.keyDaysUntilExpiry === 'number' ? (
                      <>
                        {e.keyDaysUntilExpiry < 0 ? '已过期' : `剩余 ${e.keyDaysUntilExpiry} 天`}
                        {e.keyExpiresAt && <span className="us-sub">{e.keyExpiresAt}</span>}
                      </>
                    ) : (
                      <>
                        <span className="us-unknown">未知</span>
                        {e.keyExpiryUnknownReason && (
                          <span className="us-sub us-unknown">{e.keyExpiryUnknownReason}</span>
                        )}
                      </>
                    )}
                  </td>
                  <td className="us-num">
                    {typeof e.localTodayCostUsd === 'number' ||
                    typeof e.localTodayTokens === 'number' ? (
                      <>
                        {fmtUsd(e.localTodayCostUsd)}
                        <span className="us-sub">
                          {fmtTokens(e.localTodayTokens)} tokens · 估算
                        </span>
                      </>
                    ) : (
                      <>
                        <span className="us-unknown">未知</span>
                        {e.localUnknownReason && (
                          <span className="us-sub us-unknown">{e.localUnknownReason}</span>
                        )}
                      </>
                    )}
                  </td>
                  <td className="us-num">
                    {typeof e.localSessionCount === 'number' ? (
                      <>
                        {e.localSessionCount} 会话
                        <span className="us-sub">
                          累计 {fmtTokens(e.localTotalTokens)} tokens
                          {e.localDetected === false ? ' · 未检测到' : ''}
                        </span>
                      </>
                    ) : (
                      <span className="us-unknown">未知</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {summary && summary.platforms.length === 0 && (
            <div className="us-empty">暂无客户端数据。</div>
          )}
        </div>
      )}
    </div>
  );
}
