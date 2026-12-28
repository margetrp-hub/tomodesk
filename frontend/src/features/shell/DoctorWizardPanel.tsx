import React, { useCallback, useMemo, useState } from 'react';
import { Download, Stethoscope, Wrench } from 'lucide-react';
import { UiBadge, UiButton, UiCheckbox } from '@ai-design-system/react/core';
import { apiDownload, apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  DoctorWizardFixResp,
  DoctorWizardFixResult,
  DoctorWizardItem,
  DoctorWizardResp,
  DoctorWizardResult,
} from '@/shared/types';
import './DoctorWizardPanel.css';

// Doctor wizard UI (stage 2), embedded in Settings → maintenance next
// to the existing Doctor/heal section (same entry, no new page):
// grouped diagnosis over all clients, status filter, checkbox batch
// fix with before/after results, redacted report export (md/json).

type StatusFilter = 'all' | 'problem' | 'ok' | 'warn' | 'error' | 'unknown';

const FILTERS: Array<{ id: StatusFilter; label: string }> = [
  { id: 'all', label: '全部' },
  { id: 'problem', label: '待处理' },
  { id: 'error', label: '异常' },
  { id: 'warn', label: '警告' },
  { id: 'unknown', label: '未知' },
  { id: 'ok', label: '正常' },
];

const STATUS_LABEL: Record<string, string> = {
  ok: '正常',
  warn: '警告',
  error: '异常',
  unknown: '未知',
};

function statusTone(status: string): 'success' | 'warning' | 'danger' | 'neutral' {
  switch (status) {
    case 'ok':
      return 'success';
    case 'warn':
      return 'warning';
    case 'error':
      return 'danger';
    default:
      return 'neutral';
  }
}

export function DoctorWizardPanel() {
  const { pushToast } = useApp();
  const [wizard, setWizard] = useState<DoctorWizardResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [fixBusy, setFixBusy] = useState(false);
  const [filter, setFilter] = useState<StatusFilter>('problem');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [fixResults, setFixResults] = useState<DoctorWizardFixResult[]>([]);

  const runWizard = useCallback(async () => {
    setBusy(true);
    try {
      const res = await apiGet<DoctorWizardResp>('/api/doctor/wizard');
      setWizard(res.wizard);
      setSelected(new Set());
    } catch (err) {
      pushToast({ text: `诊断失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusy(false);
    }
  }, [pushToast]);

  const visibleItems = useMemo(() => {
    if (!wizard) return [];
    return wizard.items.filter((it) => {
      switch (filter) {
        case 'all':
          return true;
        case 'problem':
          return it.status !== 'ok';
        default:
          return it.status === filter;
      }
    });
  }, [wizard, filter]);

  const groups = useMemo(() => {
    const byKey = new Map<string, { name: string; sub: string; items: DoctorWizardItem[] }>();
    for (const it of visibleItems) {
      const key = it.scope === 'global' ? '__global' : it.platformId || '__other';
      const name = it.scope === 'global' ? '全局' : it.platformName || it.platformId || '其他';
      let g = byKey.get(key);
      if (!g) {
        const rollup = wizard?.platforms.find((p) => p.id === it.platformId);
        const sub =
          it.scope === 'global'
            ? 'Key / 网关 / 自愈'
            : rollup
              ? `${rollup.installed ? '已安装' : '未安装'} · ${rollup.configured ? '已配置' : '未配置'}`
              : '';
        g = { name, sub, items: [] };
        byKey.set(key, g);
      }
      g.items.push(it);
    }
    return [...byKey.entries()].map(([key, g]) => ({ key, ...g }));
  }, [visibleItems, wizard]);

  const fixableVisible = visibleItems.filter((it) => it.autoFixable && it.status !== 'ok');

  const toggleSelect = (id: string, on: boolean) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  };

  const handleFix = async () => {
    const ids = [...selected];
    if (ids.length === 0) return;
    setFixBusy(true);
    try {
      const res = await apiPost<DoctorWizardFixResp>('/api/doctor/wizard/fix', { itemIds: ids });
      setFixResults(res.results ?? []);
      const okCount = (res.results ?? []).filter((r) => r.attempted && r.success).length;
      pushToast({
        text: `批量修复完成：成功 ${okCount} / ${ids.length} 项（原文件已备份）`,
        tone: okCount === ids.length ? 'ok' : 'warn',
      });
      await runWizard();
    } catch (err) {
      pushToast({ text: `修复失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setFixBusy(false);
    }
  };

  const handleExport = async (format: 'md' | 'json') => {
    try {
      const stamp = new Date().toISOString().slice(0, 10);
      await apiDownload(`/api/doctor/report?format=${format}`, `tomodesk-doctor-report-${stamp}.${format}`);
      pushToast({ text: `已导出脱敏诊断报告（${format.toUpperCase()}）`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: `导出失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const s = wizard?.summary;

  return (
    <div className="cm-section" data-testid="doctor-wizard-panel">
      <div className="cm-section-head">
        <span className="cm-section-title">全端诊断向导</span>
        <div className="cm-row-actions">
          <UiButton variant="outline" size="sm" loading={busy} onClick={() => void runWizard()}>
            {!busy && <Stethoscope size={13} />}
            {wizard ? '重新诊断' : '开始诊断'}
          </UiButton>
          <UiButton variant="ghost" size="sm" onClick={() => void handleExport('md')}>
            <Download size={13} />
            报告 MD
          </UiButton>
          <UiButton variant="ghost" size="sm" onClick={() => void handleExport('json')}>
            <Download size={13} />
            JSON
          </UiButton>
        </div>
      </div>

      {!wizard ? (
        <div className="ohlao-hairline-list">
          <div className="ohlao-hairline-row">
            <span className="cm-row-sub">
              逐端检查安装、配置落点、配置语法、网关连通、Key 与版本（19 端 × 7 类 + 全局 3 类），可勾选批量修复，报告自动脱敏。
            </span>
          </div>
        </div>
      ) : (
        <>
          <div className="dw-summary">
            <UiBadge variant="dot" tone={s && s.error > 0 ? 'danger' : s && s.warn > 0 ? 'warning' : 'success'}>
              共 {s?.total ?? 0} 项
            </UiBadge>
            <UiBadge variant="quiet" tone="success">正常 {s?.ok ?? 0}</UiBadge>
            <UiBadge variant="quiet" tone="warning">警告 {s?.warn ?? 0}</UiBadge>
            <UiBadge variant="quiet" tone="danger">异常 {s?.error ?? 0}</UiBadge>
            <UiBadge variant="quiet" tone="neutral">未知 {s?.unknown ?? 0}</UiBadge>
            <UiBadge variant="quiet" tone="accent">可自动修复 {s?.autoFixable ?? 0}</UiBadge>
          </div>

          <div className="dw-filter-row" role="tablist" aria-label="诊断状态筛选">
            {FILTERS.map((f) => (
              <UiButton
                key={f.id}
                variant={filter === f.id ? 'primary' : 'outline'}
                size="sm"
                onClick={() => setFilter(f.id)}
              >
                {f.label}
              </UiButton>
            ))}
            <span style={{ flex: 1 }} />
            {fixableVisible.length > 0 && (
              <UiButton
                variant="ghost"
                size="sm"
                onClick={() => setSelected(new Set(fixableVisible.map((it) => it.id)))}
              >
                全选可修复（{fixableVisible.length}）
              </UiButton>
            )}
            <UiButton
              variant="primary"
              size="sm"
              loading={fixBusy}
              disabled={selected.size === 0}
              onClick={() => void handleFix()}
            >
              {!fixBusy && <Wrench size={13} />}
              批量修复（{selected.size}）
            </UiButton>
          </div>

          {fixResults.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              {fixResults.map((r) => (
                <div key={r.itemId} className="dw-fix-result">
                  <strong>{r.itemId}</strong>
                  {' · '}
                  {r.attempted ? (r.success ? '修复成功' : '修复未成功') : '未执行'}
                  {r.beforeStatus && r.afterStatus
                    ? ` · ${STATUS_LABEL[r.beforeStatus] ?? r.beforeStatus} → ${STATUS_LABEL[r.afterStatus] ?? r.afterStatus}`
                    : ''}
                  {r.message ? ` · ${r.message}` : ''}
                  {r.backupId ? ` · 备份 ${r.backupId}` : ''}
                  {r.manualGuide ? ` · ${r.manualGuide}` : ''}
                </div>
              ))}
            </div>
          )}

          <div className="dw-list-scroll">
            {groups.length === 0 ? (
              <div className="dw-empty">当前筛选下没有项目。</div>
            ) : (
              groups.map((g) => (
                <div key={g.key} className="dw-group">
                  <div className="dw-group-head">
                    <span>{g.name}</span>
                    {g.sub && <span className="dw-group-sub">{g.sub}</span>}
                    <span className="dw-group-sub">{g.items.length} 项</span>
                  </div>
                  {g.items.map((it) => {
                    const fixable = it.autoFixable && it.status !== 'ok';
                    return (
                      <div key={it.id} className="dw-item">
                        {fixable ? (
                          <UiCheckbox
                            label={`选择修复 ${it.title}`}
                            hideLabel
                            checked={selected.has(it.id)}
                            onCheckedChange={(v) => toggleSelect(it.id, Boolean(v))}
                          />
                        ) : (
                          <span style={{ width: 16, flexShrink: 0 }} aria-hidden="true" />
                        )}
                        <div className="dw-item-main">
                          <span className="dw-item-title">
                            {it.title}
                            <UiBadge variant="dot" tone={statusTone(it.status)}>
                              {STATUS_LABEL[it.status] ?? it.status}
                            </UiBadge>
                            {fixable && (
                              <UiBadge variant="quiet" tone="accent">可自动修复</UiBadge>
                            )}
                          </span>
                          {it.detail && <span className="dw-item-detail">{it.detail}</span>}
                          {(it.configPath || it.endpointHost || it.keyMask || it.version) && (
                            <span className="dw-item-meta">
                              {[
                                it.configPath,
                                it.endpointHost,
                                it.keyMask,
                                it.version
                                  ? `v${it.version}${it.minVersion ? `（最低 v${it.minVersion}）` : ''}`
                                  : '',
                              ]
                                .filter(Boolean)
                                .join(' · ')}
                            </span>
                          )}
                          {it.manualGuide && it.status !== 'ok' && (
                            <span className="dw-item-detail">{it.manualGuide}</span>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              ))
            )}
          </div>
        </>
      )}
    </div>
  );
}
