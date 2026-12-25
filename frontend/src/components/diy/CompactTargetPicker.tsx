import React, { useMemo, useState } from 'react';
import { Check, ChevronDown, ChevronUp, RotateCcw } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { useApp } from '@/store/AppContext';
import { useSkinsStudio } from './diyStore';
import './CompactTargetPicker.css';

export type TargetScopeFilter = 'theme' | 'wallpaper' | 'splash' | 'editor' | 'terminal' | 'antigravity-only';

export interface CompactTargetPickerProps {
  compact?: boolean;
  scopeFilter?: TargetScopeFilter;
}

const SCOPE_PICKER_LABEL: Record<TargetScopeFilter, string> = {
  theme: '适用端',
  wallpaper: '支持壁纸端',
  splash: '支持开屏/横幅端',
  editor: '支持字体光标端',
  terminal: '支持终端端',
  'antigravity-only': '仅 Antigravity',
};

export function CompactTargetPicker({ compact = false, scopeFilter }: CompactTargetPickerProps) {
  const { pushToast, appendLog } = useApp();
  const {
    skinsState,
    diy,
    selectedTargets,
    includeElectron,
    setSelectedTargets,
    setIncludeElectron,
    restoreScopes,
    saveDiyScopes,
  } = useSkinsStudio();

  const [expanded, setExpanded] = useState(false);
  const [restoring, setRestoring] = useState(false);

  const targets = useMemo(() => {
    const base = (skinsState?.targets ?? []).filter((t) => t.id.toLowerCase() !== 'dsh');
    if (!scopeFilter) return base;
    if (scopeFilter === 'antigravity-only') {
      return base.filter((t) => t.id === 'antigravity');
    }
    return base.filter((t) => Array.isArray(t.capabilities) && t.capabilities.includes(scopeFilter));
  }, [skinsState?.targets, scopeFilter]);

  const allowedIdSet = useMemo(() => new Set(targets.map((t) => t.id)), [targets]);

  const effectiveSelected = useMemo(
    () => selectedTargets.filter((id) => allowedIdSet.has(id)),
    [selectedTargets, allowedIdSet],
  );

  const installedTargets = useMemo(() => targets.filter((t) => t.installed), [targets]);

  const labelPrefix = scopeFilter ? SCOPE_PICKER_LABEL[scopeFilter] : '适用端';

  const summaryText = useMemo(() => {
    if (targets.length === 0) return '检测目标客户端…';
    if (effectiveSelected.length === 0) return `${labelPrefix}：未选择`;
    if (
      installedTargets.length > 0 &&
      effectiveSelected.length === installedTargets.length &&
      installedTargets.every((t) => effectiveSelected.includes(t.id))
    ) {
      return `${labelPrefix}：全部已装 (${effectiveSelected.length})`;
    }
    return `${labelPrefix}：已选 ${effectiveSelected.length} / ${targets.length}`;
  }, [targets.length, installedTargets, effectiveSelected, labelPrefix]);

  const selectedNamesPreview = useMemo(() => {
    if (effectiveSelected.length === 0) return '';
    const map = new Map(targets.map((t) => [t.id, t.name]));
    const names = effectiveSelected.map((id) => map.get(id) ?? id);
    if (names.length <= 3) return names.join(' · ');
    return `${names.slice(0, 3).join(' · ')} 等 ${names.length} 端`;
  }, [targets, effectiveSelected]);

  const toggleTarget = (id: string) => {
    if (selectedTargets.includes(id)) {
      setSelectedTargets(selectedTargets.filter((x) => x !== id));
    } else {
      setSelectedTargets([...selectedTargets, id]);
    }
  };

  const selectPreset = (mode: 'installed' | 'desktop' | 'cli' | 'clear') => {
    const outsideScope = selectedTargets.filter((id) => !allowedIdSet.has(id));
    if (mode === 'clear') {
      setSelectedTargets(outsideScope);
      return;
    }
    if (mode === 'installed') {
      setSelectedTargets([...outsideScope, ...installedTargets.map((t) => t.id)]);
      return;
    }
    if (mode === 'desktop') {
      const ids = targets.filter((t) => t.group === 'desktop' && t.installed).map((t) => t.id);
      const picked = ids.length > 0 ? ids : targets.filter((t) => t.group === 'desktop').map((t) => t.id);
      setSelectedTargets([...outsideScope, ...picked]);
      return;
    }
    const ids = targets.filter((t) => t.group === 'cli' && t.installed).map((t) => t.id);
    const picked = ids.length > 0 ? ids : targets.filter((t) => t.group === 'cli').map((t) => t.id);
    setSelectedTargets([...outsideScope, ...picked]);
  };

  const handleRestore = async () => {
    if (effectiveSelected.length === 0) {
      pushToast({ text: '请先至少勾选 1 个要还原的目标客户端', tone: 'warn' });
      setExpanded(true);
      return;
    }
    const prevDiySnapshot = { ...diy };
    const prevTargets = [...effectiveSelected];
    const restoreScopeList =
      scopeFilter && scopeFilter !== 'antigravity-only' ? [scopeFilter] : undefined;
    setRestoring(true);
    try {
      const res = await restoreScopes(restoreScopeList, prevTargets);
      const count = res.restored?.length ?? prevTargets.length;
      appendLog(`已无损还原 ${count} 个目标客户端的原生外观`, 'ok');
      pushToast({
        text: `已还原 ${count} 个客户端的原生外观`,
        tone: 'ok',
        durationMs: 5000,
        undoLabel: '撤销',
        onUndo: async () => {
          await saveDiyScopes({
            diyPatch: prevDiySnapshot,
            packId: prevDiySnapshot.packId,
            scopes: restoreScopeList ?? ['all'],
            applyNow: true,
            targetsOverride: prevTargets,
          });
          pushToast({ text: '已恢复刚才的美化配置', tone: 'ok' });
        },
      });
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      pushToast({ text: `还原失败：${msg}`, tone: 'err' });
    } finally {
      setRestoring(false);
    }
  };

  const hasDesktopTargets = targets.some((t) => t.group === 'desktop');
  const hasCliTargets = targets.some((t) => t.group === 'cli');

  return (
    <div className="ctp-wrap" data-testid="compact-target-picker">
      <div className="ctp-bar">
        <div className="ctp-left">
          <button
            type="button"
            className={`ctp-trigger${effectiveSelected.length === 0 ? ' is-empty' : ''}`}
            aria-expanded={expanded}
            onClick={() => setExpanded((v) => !v)}
          >
            <span>{summaryText}</span>
            {expanded ? <ChevronUp size={14} strokeWidth={1.9} /> : <ChevronDown size={14} strokeWidth={1.9} />}
          </button>
          {!compact && !expanded && selectedNamesPreview && (
            <span className="ctp-preview-names" title={selectedNamesPreview}>
              {selectedNamesPreview}
            </span>
          )}
        </div>

        <div className="ctp-right">
          {hasDesktopTargets && (
            <label
              className="ctp-electron-toggle"
              title="开启后允许向桌面壳层写入样式，并自动保存 .bak-ohlao 原始备份"
            >
              <input
                type="checkbox"
                checked={includeElectron}
                onChange={(e) => setIncludeElectron(e.target.checked)}
              />
              <span>桌面壳层</span>
            </label>
          )}
          <UiButton
            variant="outline"
            size="sm"
            loading={restoring}
            onClick={() => void handleRestore()}
          >
            {!restoring && <RotateCcw size={13} strokeWidth={1.9} />}
            <span>一键还原所选端</span>
          </UiButton>
        </div>
      </div>

      {expanded && (
        <div className="ctp-drawer">
          <div className="ctp-drawer-tools">
            <div className="ctp-quick-btns">
              <button type="button" className="ctp-quick-btn" onClick={() => selectPreset('installed')}>
                全选已装 ({installedTargets.length})
              </button>
              {hasDesktopTargets && hasCliTargets && (
                <>
                  <button type="button" className="ctp-quick-btn" onClick={() => selectPreset('desktop')}>
                    仅桌面
                  </button>
                  <button type="button" className="ctp-quick-btn" onClick={() => selectPreset('cli')}>
                    仅终端
                  </button>
                </>
              )}
              <button type="button" className="ctp-quick-btn" onClick={() => selectPreset('clear')}>
                清空
              </button>
            </div>
            <span style={{ fontSize: 12, color: 'var(--ui-muted)' }}>
              仅展示支持当前项的客户端，未勾选端保持原状
            </span>
          </div>

          <div className="ctp-chip-grid" role="group" aria-label="目标客户端勾选列表">
            {targets.map((t) => {
              const checked = effectiveSelected.includes(t.id);
              return (
                <button
                  key={t.id}
                  type="button"
                  role="checkbox"
                  aria-checked={checked}
                  title={t.note || t.configPath || t.name}
                  className={`ctp-chip${checked ? ' is-selected' : ''}${!t.installed ? ' is-uninstalled' : ''}`}
                  onClick={() => toggleTarget(t.id)}
                >
                  {checked ? (
                    <Check size={13} strokeWidth={2.2} style={{ color: 'var(--ui-accent)' }} />
                  ) : (
                    <span className={`ohlao-dot${t.installed ? ' ok' : ''}`} />
                  )}
                  <span>{t.name}</span>
                  {t.applied && <span className="ctp-chip-applied">已生效</span>}
                  {!t.installed && <span className="ctp-chip-tag">未装</span>}
                </button>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}
