import React, { useEffect, useMemo, useState } from 'react';
import { Bell, Copy, RefreshCw, Terminal, Trash2, Volume2 } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import { type SkinDIYConfig, useSkinsStudio } from './diyStore';
import './DiyPanels.css';

type HudThemeId = 'obsidian' | 'nord' | 'amber' | 'mono';

interface DiyWithHudTheme extends SkinDIYConfig {
  statuslineTheme?: HudThemeId | string;
}

interface StatuslineHookWithTheme {
  claude?: boolean;
  enabled?: boolean;
  command?: string;
  style?: string;
  theme?: string;
  modules?: string[];
  preview?: string;
  ansiPreview?: string;
}

const HUD_THEMES: Array<{ id: HudThemeId; label: string; dot: string }> = [
  { id: 'obsidian', label: '曜石默认', dot: '#fbbf24' },
  { id: 'nord', label: '北欧冰蓝', dot: '#88c0d0' },
  { id: 'amber', label: '暖琥珀', dot: '#f59e0b' },
  { id: 'mono', label: '极简纯灰', dot: '#a1a1aa' },
];

const STATUSLINE_STYLES = [
  { id: 'pill', label: '紧凑胶囊' },
  { id: 'powerline', label: '极客色块' },
  { id: 'minimal', label: '极简纯文' },
  { id: 'neon', label: '青紫高亮' },
];

const STATUSLINE_MODULES = [
  { id: 'brand', label: '品牌标识', sample: 'BRAND', tone: 'is-brand' },
  { id: 'group', label: '当前分组', sample: '主力组', tone: 'is-group' },
  { id: 'model', label: '模型名', sample: 'Opus 4.6', tone: '' },
  { id: 'git', label: 'Git 分支', sample: 'git:main', tone: 'is-git' },
  { id: 'cache', label: '缓存率', sample: '缓存 93%', tone: 'is-ok' },
  { id: 'balance', label: '实时余额', sample: '余额 $48.50', tone: '' },
  { id: 'ctxbar', label: '上下文水位', sample: 'Ctx [████░░░░░░] 42%', tone: 'is-ok' },
  { id: 'cost', label: '今日实付', sample: '$0.28', tone: 'is-muted' },
];

const SOUND_PACKS = [
  { value: 'off', label: '静音关闭 (off)' },
  { value: 'mechanical', label: '机械青轴 (mechanical)' },
  { value: 'arcade', label: '复古方波 (arcade)' },
  { value: 'chime', label: '轻触风铃 (chime)' },
  { value: 'minimal', label: '极简滴答 (minimal)' },
];

const SOUND_EVENTS = [
  { id: 'task_done', label: '任务完成' },
  { id: 'task_error', label: '异常报错' },
  { id: 'low_balance', label: '余额预警' },
  { id: 'cache_drop', label: '缓存掉线' },
];

const PROMPT_ENGINES = [
  { value: 'off', label: '不同步 Shell 提示符' },
  { value: 'powershell', label: 'PowerShell + PSReadLine' },
  { value: 'starship', label: 'Starship TOML 调色板' },
  { value: 'oh-my-posh', label: 'Oh-My-Posh v3 主题' },
];

function normalizeHudTheme(raw?: string): HudThemeId {
  if (raw === 'nord' || raw === 'amber' || raw === 'mono' || raw === 'obsidian') {
    return raw;
  }
  return 'obsidian';
}

function classifyHudToken(text: string): string {
  const t = text.trim();
  if (/^(OHLAO|TOMO|TOMODESK)/i.test(t) || /^\[(OHLAO|TOMO|TOMODESK)\]/i.test(t)) return 'is-brand';
  if (/^(git:|⎇|branch:)/i.test(t) || /^main$|^master$|^feat\//i.test(t)) return 'is-git';
  const cacheMatch = t.match(/缓存[^\d]*(\d+)%/);
  if (cacheMatch) {
    const pct = Number(cacheMatch[1]);
    if (pct < 40) return 'is-danger';
    if (pct < 70) return 'is-warn';
    return 'is-ok';
  }
  const ctxMatch = t.match(/Ctx[^\d]*(\d+)%/i);
  if (ctxMatch) {
    const pct = Number(ctxMatch[1]);
    if (pct >= 85) return 'is-danger';
    if (pct >= 65) return 'is-warn';
    return 'is-ok';
  }
  if (/组|官方|直连/.test(t)) return 'is-group';
  return '';
}

function renderHudPreviewBar(
  rawPreview: string | undefined,
  modules: string[],
  style: string,
  brandTag: string,
): React.ReactNode {
  const sep =
    style === 'powerline' ? '' : style === 'minimal' ? '|' : '·';

  if (rawPreview && rawPreview.trim()) {
    const segments = rawPreview
      .split(/\s*(?:·|\|||•)\s*/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (segments.length > 0) {
      return segments.map((seg, idx) => (
        <React.Fragment key={`${seg}-${idx}`}>
          {idx > 0 && <span className="diy-hud-sep">{sep}</span>}
          <span className={`diy-hud-tok ${classifyHudToken(seg)}`}>{seg}</span>
        </React.Fragment>
      ));
    }
  }

  const effMods = modules.length > 0 ? modules : ['brand', 'group', 'git', 'cache', 'balance', 'ctxbar'];
  const items = STATUSLINE_MODULES.filter((m) => effMods.includes(m.id));
  if (items.length === 0) {
    return <span className="diy-hud-tok is-muted">{brandTag} · 至少选择 1 个状态栏模块</span>;
  }

  return items.map((m, idx) => {
    const rawSample = m.id === 'brand' ? brandTag : m.sample;
    const label = style === 'neon' ? `[${rawSample}]` : rawSample;
    return (
      <React.Fragment key={m.id}>
        {idx > 0 && <span className="diy-hud-sep">{sep}</span>}
        <span className={`diy-hud-tok ${m.tone}`}>{label}</span>
      </React.Fragment>
    );
  });
}

export function StatuslineSoundPanel({ mode = 'all' }: { mode?: 'all' | 'sound' | 'cli' }) {
  const { state, pushToast, appendLog } = useApp();
  const cliName = state?.brand?.cliName || 'tomo';
  const brandTag = cliName.toUpperCase();
  const {
    skinsState,
    hooksState,
    diy,
    selectedTargets,
    patchDiyDraft,
    saveDiyScopes,
    restoreScopes,
    refreshHooks,
  } = useSkinsStudio();

  const diyHud = diy as DiyWithHudTheme;
  const statuslineHook = hooksState?.statusline as StatuslineHookWithTheme | undefined;

  const [hudTheme, setHudTheme] = useState<HudThemeId>(() =>
    normalizeHudTheme(diyHud.statuslineTheme || statuslineHook?.theme),
  );
  const [savingTheme, setSavingTheme] = useState(false);
  const [refreshingHooks, setRefreshingHooks] = useState(false);
  const [togglingKind, setTogglingKind] = useState('');
  const [busySave, setBusySave] = useState(false);
  const [testingSound, setTestingSound] = useState(false);

  useEffect(() => {
    const remote = diyHud.statuslineTheme || statuslineHook?.theme;
    if (remote) {
      setHudTheme(normalizeHudTheme(remote));
    }
  }, [diyHud.statuslineTheme, statuslineHook?.theme]);

  const slEnabled = Boolean(statuslineHook?.enabled);
  const notifyEnabled = Boolean(hooksState?.notify?.enabled);
  const cliCommand = statuslineHook?.command || `${cliName} statusline`;

  const hudThemeClass = hudTheme === 'obsidian' ? '' : ` hud-${hudTheme}`;
  const activeThemeMeta = useMemo(
    () => HUD_THEMES.find((t) => t.id === hudTheme) ?? HUD_THEMES[0],
    [hudTheme],
  );

  const handleSelectHudTheme = async (nextTheme: HudThemeId) => {
    setHudTheme(nextTheme);
    setSavingTheme(true);
    try {
      await apiPost('/api/skins/diy', {
        diy: {
          ...diy,
          statuslineTheme: nextTheme,
        },
        applyNow: false,
      });
      await refreshHooks();
      const label = HUD_THEMES.find((t) => t.id === nextTheme)?.label || nextTheme;
      appendLog(`终端 HUD 状态栏配色已切换为「${label}」`, 'ok');
      pushToast({ text: `HUD 状态栏配色已切换为「${label}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setSavingTheme(false);
    }
  };

  const handleRefreshHooks = async () => {
    setRefreshingHooks(true);
    try {
      await refreshHooks();
    } finally {
      setRefreshingHooks(false);
    }
  };

  const handleToggleHook = async (kind: 'statusline' | 'notify', nextEnable: boolean) => {
    setTogglingKind(kind);
    try {
      const res = await apiPost<{ ok?: boolean; errors?: string[] }>('/api/hooks/toggle', {
        kind,
        target: 'claude',
        enable: nextEnable,
      });
      if (!res.ok) throw new Error(res.errors?.join('；') || '切换钩子失败');
      await refreshHooks();
      const label = kind === 'statusline' ? 'Claude Code 终端状态栏' : 'Claude 完成提示音与桌宠钩子';
      appendLog(`${label}${nextEnable ? '已启用' : '已关闭'}`, 'ok');
      pushToast({ text: `${label}${nextEnable ? '已启用' : '已关闭'}`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setTogglingKind('');
    }
  };

  const toggleModule = (modId: string) => {
    const cur = diy.statuslineModules ?? [];
    const next = cur.includes(modId) ? cur.filter((x) => x !== modId) : [...cur, modId];
    if (next.length === 0) return;
    patchDiyDraft({ statuslineModules: next });
  };

  const toggleSoundEvent = (evId: string) => {
    const cur = diy.soundEvents ?? [];
    const next = cur.includes(evId) ? cur.filter((x) => x !== evId) : [...cur, evId];
    patchDiyDraft({ soundEvents: next });
  };

  const handleSyncTerminalAndSound = async () => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    setBusySave(true);
    try {
      const diyPatchWithTheme = { statuslineTheme: hudTheme } as Partial<SkinDIYConfig>;
      const res = await saveDiyScopes({
        diyPatch: diyPatchWithTheme,
        scopes: ['terminal', 'sound'],
        applyNow: true,
      });
      await refreshHooks();
      appendLog(`状态栏与提示音已同步至 ${res.applied?.length ?? 0} 端`, 'ok');
      pushToast({ text: `状态栏、提示符与音效已同步（${res.applied?.length ?? 0} 端）`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusySave(false);
    }
  };

  const handleClearTerminalAndSound = async () => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    const prevDiy = { ...diy };
    const prevTargets = [...selectedTargets];
    setBusySave(true);
    try {
      patchDiyDraft({ soundEnabled: false, soundPack: 'off', promptEngine: 'off' });
      await restoreScopes(['terminal', 'sound'], prevTargets);
      pushToast({
        text: '已清除所选端的状态栏与提示音配置',
        tone: 'ok',
        durationMs: 5000,
        undoLabel: '撤销',
        onUndo: async () => {
          await saveDiyScopes({
            diyPatch: prevDiy,
            scopes: ['terminal', 'sound'],
            applyNow: true,
            targetsOverride: prevTargets,
          });
          pushToast({ text: '已恢复状态栏与提示音配置', tone: 'ok' });
        },
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusySave(false);
    }
  };

  const handleTestSound = async () => {
    setTestingSound(true);
    try {
      const pack = diy.soundPack && diy.soundPack !== 'off' ? diy.soundPack : 'chime';
      const res = await apiPost<{ ok?: boolean; soundPlayed?: boolean; error?: string }>('/api/pet/emit', {
        kind: 'task_done',
        title: '提示音试听',
        message: `试听 ${pack} 音效包`,
        playSound: true,
        soundPack: pack,
      });
      if (!res.ok) throw new Error(res.error || '试听失败');
      pushToast({ text: `已播放 ${pack} 提示音`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setTestingSound(false);
    }
  };

  const handleCopyCommand = async () => {
    try {
      await navigator.clipboard.writeText(cliCommand);
      pushToast({ text: '已复制状态栏命令', tone: 'ok' });
    } catch {
      pushToast({ text: '复制失败', tone: 'err' });
    }
  };

  const activeStyle = diy.statuslineStyle || 'pill';
  const activeModules = diy.statuslineModules ?? [];

  if (mode === 'sound') {
    return (
      <div className="diy-panel">
        <section className="diy-section">
          <div className="diy-section-hd">
            <div className="diy-section-title">
              <Volume2 size={15} strokeWidth={1.9} />
              <span>事件提示音</span>
              <UiBadge variant="dot" tone={diy.soundEnabled && diy.soundPack !== 'off' ? 'success' : 'neutral'}>
                {diy.soundEnabled && diy.soundPack !== 'off' ? diy.soundPack : '静音'}
              </UiBadge>
            </div>
            <div className="diy-actions-row">
              <UiButton variant="outline" size="sm" loading={testingSound} onClick={() => void handleTestSound()}>
                {!testingSound && <Volume2 size={13} strokeWidth={1.9} />}
                <span>试听音效</span>
              </UiButton>
              <UiButton variant="primary" size="sm" loading={busySave} onClick={() => void handleSyncTerminalAndSound()}>
                保存提示音
              </UiButton>
            </div>
          </div>

          <div className="diy-grid-2">
            <div className="diy-field">
              <label className="diy-field-label" htmlFor="diySoundPackOnlySel">
                <span>原生事件提示音包</span>
              </label>
              <select
                id="diySoundPackOnlySel"
                className="diy-select"
                value={diy.soundPack || 'off'}
                onChange={(e) =>
                  patchDiyDraft({
                    soundPack: e.target.value,
                    soundEnabled: e.target.value !== 'off',
                  })
                }
              >
                {SOUND_PACKS.map((p) => (
                  <option key={p.value} value={p.value}>
                    {p.label}
                  </option>
                ))}
              </select>
            </div>

            <div className="diy-field">
              <span className="diy-field-label">触发提示音的事件</span>
              <div className="diy-mod-chips">
                {SOUND_EVENTS.map((ev) => {
                  const checked = (diy.soundEvents ?? []).includes(ev.id);
                  return (
                    <label key={ev.id} className={`diy-mod-chip${checked ? ' is-checked' : ''}`}>
                      <input type="checkbox" checked={checked} onChange={() => toggleSoundEvent(ev.id)} />
                      <span>{ev.label}</span>
                    </label>
                  );
                })}
              </div>
            </div>
          </div>
        </section>
      </div>
    );
  }

  return (
    <div className="diy-panel">
      <section className="diy-section">
        <div className="diy-section-hd">
          <div className="diy-section-title">
            <Terminal size={15} strokeWidth={1.9} />
            <span>Claude Code 终端状态栏</span>
            <UiBadge variant="quiet" tone="info">仅 Claude Code</UiBadge>
            <UiBadge variant="dot" tone={slEnabled ? 'success' : 'neutral'}>{slEnabled ? '已启用' : '未启用'}</UiBadge>
            <UiBadge variant="quiet" tone="neutral">{activeThemeMeta.label}</UiBadge>
          </div>
          <div className="diy-actions-row">
            <UiButton variant="ghost" size="sm" loading={refreshingHooks} onClick={() => void handleRefreshHooks()}>
              {!refreshingHooks && <RefreshCw size={13} strokeWidth={1.9} />}
              <span>刷新</span>
            </UiButton>
            <UiButton variant="outline" size="sm" onClick={() => void handleCopyCommand()}>
              <Copy size={13} strokeWidth={1.9} />
              <span>复制命令</span>
            </UiButton>
            <UiButton
              variant={slEnabled ? 'outline' : 'primary'}
              size="sm"
              loading={togglingKind === 'statusline'}
              onClick={() => void handleToggleHook('statusline', !slEnabled)}
            >
              {slEnabled ? '关闭状态栏' : '启用状态栏'}
            </UiButton>
          </div>
        </div>

        <div className="diy-field">
          <span className="diy-field-label">
            <span>HUD 终端配色</span>
            <span className="diy-field-meta">{savingTheme ? '保存中…' : hudTheme}</span>
          </span>
          <div className="diy-seg-group" role="radiogroup" aria-label="HUD 终端配色主题">
            {HUD_THEMES.map((t) => (
              <button
                key={t.id}
                type="button"
                role="radio"
                aria-checked={hudTheme === t.id}
                className={`diy-hud-theme-pill${hudTheme === t.id ? ' active' : ''}`}
                disabled={savingTheme}
                onClick={() => void handleSelectHudTheme(t.id)}
              >
                <span className="diy-hud-dot" style={{ background: t.dot }} />
                <span>{t.label}</span>
              </button>
            ))}
          </div>
        </div>

        <div className={`diy-term-preview${hudThemeClass}`} data-hud-theme={hudTheme}>
          <div className="diy-term-hd">
            <span>claude-code · {cliCommand}</span>
            <span>{slEnabled ? 'Claude Code 已挂载' : '未挂载'}</span>
          </div>
          <div className="diy-term-body">
            <div>&gt; claude &quot;检查多端配置并运行测试&quot;</div>
            <div>Edited 3 files · Prompt Cache Warm · Tests Passed</div>
          </div>
          <div className="diy-term-bar" data-testid="hud-statusline-preview">
            {renderHudPreviewBar(statuslineHook?.preview, activeModules, activeStyle, brandTag)}
          </div>
        </div>

        <div className="ohlao-hairline-list">
          <div className="ohlao-hairline-row">
            <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <Bell size={14} strokeWidth={1.9} />
                <span style={{ fontSize: 13.5, fontWeight: 600 }}>Claude 完成提示音与桌宠钩子</span>
                <UiBadge variant="dot" tone={notifyEnabled ? 'success' : 'neutral'}>
                  {notifyEnabled ? '已挂载' : '未挂载'}
                </UiBadge>
              </div>
              <span style={{ fontSize: 12, color: 'var(--ui-muted)' }}>
                hooks.Stop 自动触发 ohlao notify task_done
              </span>
            </div>
            <UiButton
              variant={notifyEnabled ? 'outline' : 'primary'}
              size="sm"
              loading={togglingKind === 'notify'}
              onClick={() => void handleToggleHook('notify', !notifyEnabled)}
            >
              {notifyEnabled ? '关闭' : '启用'}
            </UiButton>
          </div>
        </div>
      </section>

      <section className="diy-section">
        <div className="diy-section-hd">
          <div className="diy-section-title">
            <span>状态栏积木、Shell 提示符与事件提示音</span>
            <UiBadge variant="quiet" tone="neutral">终端与音效</UiBadge>
          </div>
          <div className="diy-actions-row">
            <UiButton variant="outline" size="sm" loading={testingSound} onClick={() => void handleTestSound()}>
              {!testingSound && <Volume2 size={13} strokeWidth={1.9} />}
              <span>试听音效</span>
            </UiButton>
            <UiButton variant="outline" size="sm" loading={busySave} onClick={() => void handleClearTerminalAndSound()}>
              {!busySave && <Trash2 size={13} strokeWidth={1.9} />}
              <span>清除</span>
            </UiButton>
            <UiButton variant="primary" size="sm" loading={busySave} onClick={() => void handleSyncTerminalAndSound()}>
              同步状态栏与音效
            </UiButton>
          </div>
        </div>

        <div className="diy-field">
          <span className="diy-field-label">分隔风格</span>
          <div className="diy-seg-group" role="radiogroup" aria-label="状态栏分隔风格">
            {STATUSLINE_STYLES.map((st) => (
              <button
                key={st.id}
                type="button"
                className={`diy-seg-btn${activeStyle === st.id ? ' active' : ''}`}
                onClick={() => patchDiyDraft({ statuslineStyle: st.id })}
              >
                {st.label}
              </button>
            ))}
          </div>
        </div>

        <div className="diy-field">
          <span className="diy-field-label">展示模块</span>
          <div className="diy-mod-chips">
            {STATUSLINE_MODULES.map((m) => {
              const checked = activeModules.includes(m.id);
              return (
                <label key={m.id} className={`diy-mod-chip${checked ? ' is-checked' : ''}`}>
                  <input type="checkbox" checked={checked} onChange={() => toggleModule(m.id)} />
                  <span>{m.label}</span>
                </label>
              );
            })}
          </div>
        </div>

        <div className={`diy-term-preview${hudThemeClass}`}>
          <div className="diy-term-bar">
            {renderHudPreviewBar(undefined, activeModules, activeStyle, brandTag)}
          </div>
        </div>

        {mode !== 'cli' && (
          <div className="diy-grid-2">
            <div className="diy-field">
              <label className="diy-field-label" htmlFor="diySoundPackSel">
                <span>原生事件提示音</span>
              </label>
              <select
                id="diySoundPackSel"
                className="diy-select"
                value={diy.soundPack || 'off'}
                onChange={(e) =>
                  patchDiyDraft({
                    soundPack: e.target.value,
                    soundEnabled: e.target.value !== 'off',
                  })
                }
              >
                {SOUND_PACKS.map((p) => (
                  <option key={p.value} value={p.value}>
                    {p.label}
                  </option>
                ))}
              </select>
            </div>

            <div className="diy-field">
              <label className="diy-field-label" htmlFor="diyPromptEngineSel">
                <span>Shell 提示符配色同步</span>
              </label>
              <select
                id="diyPromptEngineSel"
                className="diy-select"
                value={diy.promptEngine || 'off'}
                onChange={(e) => patchDiyDraft({ promptEngine: e.target.value })}
              >
                {PROMPT_ENGINES.map((p) => (
                  <option key={p.value} value={p.value}>
                    {p.label}
                  </option>
                ))}
              </select>
            </div>
          </div>
        )}

        {mode === 'cli' && (
          <div className="diy-field">
            <label className="diy-field-label" htmlFor="diyPromptEngineCliSel">
              <span>Shell 提示符配色同步</span>
            </label>
            <select
              id="diyPromptEngineCliSel"
              className="diy-select"
              value={diy.promptEngine || 'off'}
              onChange={(e) => patchDiyDraft({ promptEngine: e.target.value })}
            >
              {PROMPT_ENGINES.map((p) => (
                <option key={p.value} value={p.value}>
                  {p.label}
                </option>
              ))}
            </select>
          </div>
        )}

        {mode !== 'cli' && (
          <div className="diy-field">
            <span className="diy-field-label">触发提示音的事件</span>
            <div className="diy-mod-chips">
              {SOUND_EVENTS.map((ev) => {
                const checked = (diy.soundEvents ?? []).includes(ev.id);
                return (
                  <label key={ev.id} className={`diy-mod-chip${checked ? ' is-checked' : ''}`}>
                    <input type="checkbox" checked={checked} onChange={() => toggleSoundEvent(ev.id)} />
                    <span>{ev.label}</span>
                  </label>
                );
              })}
            </div>
          </div>
        )}

        {(skinsState?.promptEngines ?? []).length > 0 && (
          <div className="diy-actions-row">
            {(skinsState?.promptEngines ?? []).map((pe) => (
              <UiBadge
                key={pe.id}
                variant="compound"
                prefix={pe.name}
                tone={pe.applied ? 'success' : pe.installed ? 'neutral' : 'warning'}
              >
                {pe.applied ? '已同步' : pe.installed ? '已检测' : '未安装'}
              </UiBadge>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
