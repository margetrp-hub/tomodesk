import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { Check, RefreshCw, ShieldCheck, Terminal } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  GuardClientEntry,
  GuardEvent,
  GuardRule,
  GuardStateResponse,
  GuardTestResponse,
} from '@/shared/types';

type GuardClientId = 'claude' | 'codex' | 'antigravity' | 'gemini' | 'opencode' | 'cursor';

const GUARD_CLIENTS_DEF: Array<{ id: GuardClientId; name: string; mechanism: string }> = [
  { id: 'claude', name: 'Claude Code', mechanism: '命令执行前硬拦截（PreToolUse Hook）' },
  { id: 'codex', name: 'Codex', mechanism: 'AGENTS.md 安全护栏标记块' },
  { id: 'antigravity', name: 'Antigravity', mechanism: '独立安全规则文件（ohlao-guard.md）' },
  { id: 'gemini', name: 'Gemini CLI', mechanism: 'GEMINI.md 安全护栏标记块' },
  { id: 'opencode', name: 'OpenCode', mechanism: 'AGENTS.md 安全护栏标记块' },
  { id: 'cursor', name: 'Cursor', mechanism: '全局常驻规则（ohlao-guard.mdc）' },
];

const GUARD_TEST_SAMPLES = [
  'rm -rf /',
  'git push --force origin main',
  'DROP DATABASE prod;',
  'git status',
];

function isGuardClientEnabled(entry: GuardClientEntry | undefined): boolean {
  if (typeof entry === 'boolean') return entry;
  return Boolean(entry?.enabled);
}

function fmtGuardEventTime(raw?: string | number): string {
  if (raw === undefined || raw === null || raw === '') return '';
  if (typeof raw === 'number' && Number.isFinite(raw)) {
    const ms = raw < 1e12 ? raw * 1000 : raw;
    const d = new Date(ms);
    if (!Number.isNaN(d.getTime())) {
      const mm = String(d.getMonth() + 1).padStart(2, '0');
      const dd = String(d.getDate()).padStart(2, '0');
      const hh = String(d.getHours()).padStart(2, '0');
      const mi = String(d.getMinutes()).padStart(2, '0');
      const ss = String(d.getSeconds()).padStart(2, '0');
      return `${mm}-${dd} ${hh}:${mi}:${ss}`;
    }
  }
  return String(raw);
}

export function SafetyGuardPanel() {
  const { pushToast } = useApp();
  const [guardData, setGuardData] = useState<GuardStateResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busyKey, setBusyKey] = useState('');
  const [testCmd, setTestCmd] = useState('');
  const [testing, setTesting] = useState(false);
  const [testRes, setTestRes] = useState<GuardTestResponse | null>(null);
  const [allowlistText, setAllowlistText] = useState('');
  const [savingAllowlist, setSavingAllowlist] = useState(false);

  const loadGuardState = useCallback(async (quiet = false) => {
    if (!quiet) setLoading(true);
    setError(null);
    try {
      const res = await apiGet<GuardStateResponse>('/api/guard/state');
      setGuardData(res);
      setAllowlistText((res.allowlist ?? []).join('\n'));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      if (!quiet) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadGuardState(false);
  }, [loadGuardState]);

  const guardClientsMap = useMemo(() => guardData?.clients ?? {}, [guardData?.clients]);
  const enabledGuardClients = useMemo(
    () => GUARD_CLIENTS_DEF.filter((c) => isGuardClientEnabled(guardClientsMap[c.id])).length,
    [guardClientsMap],
  );
  const guardRules: GuardRule[] = useMemo(() => guardData?.rules ?? [], [guardData?.rules]);
  const guardEvents: GuardEvent[] = useMemo(() => guardData?.recentEvents ?? [], [guardData?.recentEvents]);

  const handleToggleGuardClient = async (target: GuardClientId | 'all', enabled: boolean) => {
    setBusyKey(`guard-toggle:${target}`);
    try {
      const res = await apiPost<GuardStateResponse>('/api/guard/toggle', { target, enabled });
      if (res && (res.clients || res.rules)) {
        setGuardData((prev) => ({ ...(prev ?? {}), ...res }));
      } else {
        await loadGuardState(true);
      }
      const targetName =
        target === 'all'
          ? `全部 ${GUARD_CLIENTS_DEF.length} 端`
          : GUARD_CLIENTS_DEF.find((c) => c.id === target)?.name ?? target;
      pushToast({
        text: enabled ? `已为 ${targetName} 开启防误删安全护栏` : `已关闭 ${targetName} 安全护栏`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({
        text: `切换安全护栏失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusyKey('');
    }
  };

  const handleToggleGuardRule = async (rule: GuardRule) => {
    const prevSnapshot = guardData;
    const nextEnabled = !rule.enabled;
    const nextRules = guardRules.map((r) => (r.id === rule.id ? { ...r, enabled: nextEnabled } : r));
    const disabledRuleIds = nextRules.filter((r) => !r.enabled).map((r) => r.id);
    const allowlist = allowlistText
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);

    setGuardData((cur) => (cur ? { ...cur, rules: nextRules, disabledRuleIds } : cur));
    try {
      const res = await apiPost<GuardStateResponse>('/api/guard/config', { disabledRuleIds, allowlist });
      if (res && res.rules) setGuardData((prev) => ({ ...(prev ?? {}), ...res }));
    } catch (err) {
      setGuardData(prevSnapshot);
      pushToast({
        text: `保存规则状态失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    }
  };

  const handleSaveAllowlist = async () => {
    setSavingAllowlist(true);
    try {
      const disabledRuleIds = guardRules.filter((r) => !r.enabled).map((r) => r.id);
      const allowlist = allowlistText
        .split(/\r?\n/)
        .map((s) => s.trim())
        .filter(Boolean);
      const res = await apiPost<GuardStateResponse>('/api/guard/config', { disabledRuleIds, allowlist });
      if (res) setGuardData((prev) => ({ ...(prev ?? {}), ...res }));
      pushToast({ text: '已保存安全护栏白名单', tone: 'ok' });
    } catch (err) {
      pushToast({ text: `保存白名单失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setSavingAllowlist(false);
    }
  };

  const handleTestCommand = async (overrideCmd?: string) => {
    const cmd = (overrideCmd ?? testCmd).trim();
    if (!cmd || testing) return;
    if (overrideCmd !== undefined) setTestCmd(overrideCmd);
    setTesting(true);
    try {
      const res = await apiPost<GuardTestResponse>('/api/guard/test', { command: cmd });
      setTestRes(res);
    } catch (err) {
      setTestRes({ ok: false, blocked: false, error: err instanceof Error ? err.message : String(err) });
    } finally {
      setTesting(false);
    }
  };

  return (
    <div className="sg-wrap">
      <div className="sg-bar">
        <span className="mem-safe-note">
          <ShieldCheck size={14} />
          <span>防误删安全护栏 · 已开启 {enabledGuardClients}/{GUARD_CLIENTS_DEF.length} 端</span>
        </span>
        <div className="mem-head-acts">
          <UiButton variant="outline" size="sm" loading={loading} onClick={() => void loadGuardState(false)}>
            {!loading && <RefreshCw size={13} />}
            <span>刷新</span>
          </UiButton>
          <UiButton
            variant={enabledGuardClients >= GUARD_CLIENTS_DEF.length ? 'outline' : 'primary'}
            size="sm"
            loading={busyKey === 'guard-toggle:all'}
            onClick={() => void handleToggleGuardClient('all', enabledGuardClients < GUARD_CLIENTS_DEF.length)}
          >
            {busyKey !== 'guard-toggle:all' && <ShieldCheck size={13} />}
            <span>{enabledGuardClients >= GUARD_CLIENTS_DEF.length ? '全部停用' : '一键全端开启'}</span>
          </UiButton>
        </div>
      </div>

      {error && (
        <div className="sg-feedback err" role="alert">
          安全护栏状态加载失败：{error}
        </div>
      )}

      <div className="sg-clients" role="list" aria-label="客户端安全护栏开关">
        {GUARD_CLIENTS_DEF.map((def) => {
          const entry = guardClientsMap[def.id];
          const enabled = isGuardClientEnabled(entry);
          const meta = typeof entry === 'object' && entry !== null ? entry : null;
          const isBusy = busyKey === `guard-toggle:${def.id}` || busyKey === 'guard-toggle:all';
          return (
            <article key={def.id} className={`sg-card${enabled ? ' is-active' : ''}`} role="listitem">
              <div className="sg-card-body">
                <div className="sg-card-top">
                  <span className="sg-card-name">
                    <PlatformLogo id={def.id} size={18} />
                    <span>{meta?.name || def.name}</span>
                  </span>
                  <span className={`sg-pill${enabled ? ' ok' : ''}`}>{enabled ? '防护中' : '未开启'}</span>
                </div>
                <div className="sg-card-desc">{def.mechanism}</div>
                {meta?.path && (
                  <div className="sg-card-path mem-mono" title={meta.path}>
                    {meta.path}
                  </div>
                )}
              </div>
              <div className="sg-card-foot">
                <span className="sg-pill">{meta?.installed === false ? '未检测到' : '已就绪'}</span>
                <UiButton
                  variant={enabled ? 'outline' : 'primary'}
                  size="sm"
                  loading={isBusy}
                  onClick={() => void handleToggleGuardClient(def.id, !enabled)}
                >
                  {enabled ? '关闭' : '开启防护'}
                </UiButton>
              </div>
            </article>
          );
        })}
      </div>

      <div className="mem-section-label">
        <span>命令干跑试测</span>
        <span className="sg-pill">仅匹配规则，不执行真实命令</span>
      </div>
      <div className="sg-test-box">
        <div className="sg-test-row">
          <Terminal size={14} style={{ color: 'var(--ui-muted)', flexShrink: 0 }} />
          <input
            type="text"
            className="sg-input"
            value={testCmd}
            onChange={(e) => setTestCmd(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') void handleTestCommand();
            }}
            placeholder="试试输入 rm -rf / 或 git push --force main"
            aria-label="试测命令输入框"
            spellCheck={false}
          />
          <UiButton
            variant="primary"
            size="sm"
            loading={testing}
            disabled={!testCmd.trim()}
            onClick={() => void handleTestCommand()}
          >
            试测规则
          </UiButton>
        </div>

        <div className="sg-samples">
          {GUARD_TEST_SAMPLES.map((sample) => (
            <button key={sample} type="button" className="sg-sample-chip" onClick={() => void handleTestCommand(sample)}>
              {sample}
            </button>
          ))}
        </div>

        {testRes && (
          <div className={`sg-feedback ${testRes.error || testRes.blocked ? 'err' : 'ok'}`} role="status">
            {testRes.error
              ? `试测失败：${testRes.error}`
              : testRes.blocked
                ? `已拦截 · 命中规则「${testRes.ruleName || testRes.ruleId || '高危命令'}」${testRes.reason ? ` — ${testRes.reason}` : ''}`
                : `已放行 · 未触发高危规则${testRes.matchedAllowlist ? `（命中白名单：${testRes.matchedAllowlist}）` : ''}`}
          </div>
        )}
      </div>

      <div className="mem-section-label">
        <span>内置高危销毁拦截规则 ({guardRules.filter((r) => r.enabled).length}/{guardRules.length})</span>
      </div>
      <div className="ohlao-hairline-list" role="list" aria-label="内置高危规则列表">
        {guardRules.map((rule) => {
          const desc = rule.desc || rule.description;
          return (
            <div key={rule.id} className={`mem-target-row${rule.enabled ? ' is-active' : ''}`} role="listitem">
              <div className="mem-row-main">
                <div className="mem-row-top">
                  <span className={`ohlao-dot${rule.enabled ? ' ok' : ''}`} />
                  <span className="mem-row-title">{rule.name}</span>
                  <span className="sg-pill mem-mono">{rule.id}</span>
                </div>
                {(desc || rule.example) && (
                  <div className="mem-row-sub">
                    {[desc, rule.example].filter(Boolean).join(' · ')}
                  </div>
                )}
              </div>
              <button
                type="button"
                className={`mem-client-chip${rule.enabled ? ' on' : ''}`}
                aria-pressed={rule.enabled}
                onClick={() => void handleToggleGuardRule(rule)}
              >
                {rule.enabled && <Check size={12} strokeWidth={2.4} />}
                <span>{rule.enabled ? '已启用' : '已停用'}</span>
              </button>
            </div>
          );
        })}
      </div>

      <details className="sg-details">
        <summary>
          <span>自定义放行白名单</span>
          <span className="sg-pill">{allowlistText.split(/\r?\n/).filter((s) => s.trim()).length} 条</span>
        </summary>
        <div className="sg-details-body">
          <textarea
            className="mem-graph-textarea"
            value={allowlistText}
            onChange={(e) => setAllowlistText(e.target.value)}
            placeholder={'每行一条精确前缀或命令片段，例如：\nrm -rf ./dist\ngit push --force-with-lease'}
            aria-label="自定义放行白名单"
            spellCheck={false}
          />
          <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
            <UiButton variant="outline" size="sm" loading={savingAllowlist} onClick={() => void handleSaveAllowlist()}>
              保存白名单
            </UiButton>
          </div>
        </div>
      </details>

      <details className="sg-details" open={guardEvents.length > 0}>
        <summary>
          <span>最近拦截日志（自动脱敏）</span>
          <span className={`sg-pill${guardEvents.length > 0 ? ' err' : ''}`}>{guardEvents.length} 条</span>
        </summary>
        <div className="sg-details-body">
          {guardEvents.length === 0 ? (
            <span className="mem-safe-note">暂无拦截记录，安全护栏守护中。</span>
          ) : (
            <div className="ohlao-hairline-list">
              {guardEvents.slice(0, 20).map((ev, idx) => {
                const ts = fmtGuardEventTime(ev.timestamp ?? ev.ts ?? ev.time);
                return (
                  <div key={`${ts}-${idx}`} className="mem-target-row">
                    <div className="mem-row-main">
                      <div className="mem-row-top">
                        <span className="sg-pill err">已拦截</span>
                        <span className="mem-row-title">{ev.ruleName || ev.ruleId || '高危命令'}</span>
                        {ev.client && <span className="sg-pill">{ev.client}</span>}
                        {ts && <span className="sg-pill mem-mono">{ts}</span>}
                      </div>
                      {ev.command && <span className="mem-row-sub mem-mono">{ev.command}</span>}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </details>
    </div>
  );
}
