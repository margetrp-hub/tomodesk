import React, { useMemo, useState } from 'react';
import { ArrowLeft, Check, ChevronRight, Copy, RotateCcw, TriangleAlert } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { useApp } from '@/store/AppContext';
import {
  SCOPE_LABELS,
  useSkinsStudio,
  type CraftSuiteItem,
  type SkinMethodMeta,
  type SkinTargetStatus,
} from './diyStore';
import './ClientDiyWall.css';

/**
 * 按端 DIY：好玩页主段。
 * 组织轴是「给哪个端换装」，不是素材。每端每项的方法/侵入等级/官方属性/
 * 还原方式由后端 methods 说明书下发（internal/features/skins/methods.go），
 * 前端只渲染。工坊降级为素材库（AppearancePage 的素材 tab）。
 */

const CATEGORY_ORDER: Array<{ id: string; label: string }> = [
  { id: 'chat', label: '桌面对话' },
  { id: 'graphic', label: '图形编程' },
  { id: 'cli', label: '终端工具' },
  { id: 'host-editor', label: '编辑器宿主' },
  { id: 'host-terminal', label: '终端宿主' },
];

const SUPPORT_LABEL: Record<string, { text: string; tone: 'success' | 'warning' | 'info' | 'neutral' }> = {
  full: { text: '真支持', tone: 'success' },
  partial: { text: '部分支持', tone: 'warning' },
  manual: { text: '手动一步', tone: 'info' },
  guide: { text: '说明卡', tone: 'neutral' },
};

const INTRUSION_LABEL: Record<string, { text: string; cls: string }> = {
  none: { text: '非侵入', cls: 'is-none' },
  light: { text: '轻侵入', cls: 'is-light' },
  heavy: { text: '重侵入', cls: 'is-heavy' },
};

const OFFICIAL_LABEL: Record<string, string> = {
  recommended: '官方推荐',
  tolerated: '官方容忍',
  community: '社区方案',
};

const STATUS_LABEL: Record<string, { text: string; cls: string }> = {
  active: { text: '真生效', cls: 'is-active' },
  manual: { text: '需手动一步', cls: 'is-manual' },
  nominal: { text: '名义支持', cls: 'is-nominal' },
  guide: { text: '官方设置内', cls: 'is-guide' },
  unsupported: { text: '无接口', cls: 'is-guide' },
};

const ELECTRON_OF: Record<string, string> = {
  codex: 'codex-electron',
  opencode: 'opencode-electron',
};

function worstIntrusion(t: SkinTargetStatus): string {
  const rank: Record<string, number> = { none: 0, light: 1, heavy: 2 };
  let worst = 'none';
  for (const md of t.methods ?? []) {
    if (md.status === 'active' || md.status === 'manual') {
      if ((rank[md.intrusion] ?? 0) > (rank[worst] ?? 0)) worst = md.intrusion;
    }
  }
  return worst;
}

function currentLabel(t: SkinTargetStatus): string {
  if (t.pendingManual) return '已生成 · 待手动粘贴';
  if (t.applied && t.currentTheme) return `当前：${t.currentTheme}`;
  if (t.applied) return '已装扮';
  if (t.support === 'guide') return '无可下发接口';
  return '未装扮';
}

function MethodBadges({ md }: { md: SkinMethodMeta }) {
  const intrusion = INTRUSION_LABEL[md.intrusion] ?? INTRUSION_LABEL.none;
  const status = STATUS_LABEL[md.status] ?? STATUS_LABEL.guide;
  return (
    <span className="cdw-badges">
      <span className={`cdw-badge ${status.cls}`}>{status.text}</span>
      <span className={`cdw-badge ${intrusion.cls}`}>{intrusion.text}</span>
      <span className="cdw-badge is-official">{OFFICIAL_LABEL[md.official] ?? md.official}</span>
    </span>
  );
}

export function ClientDiyWall() {
  const { pushToast } = useApp();
  const { skinsState, diy, saveDiyScopes, restoreScopes, setIncludeElectron } = useSkinsStudio();
  const [openId, setOpenId] = useState('');
  const [busy, setBusy] = useState('');
  const [suitePick, setSuitePick] = useState<CraftSuiteItem | null>(null);
  const [packPick, setPackPick] = useState('');

  const targets = useMemo<SkinTargetStatus[]>(() => {
    const main = skinsState?.targets ?? [];
    const prompts = (skinsState?.promptEngines ?? []).map((t) => ({
      ...t,
      category: t.category || 'host-terminal',
    }));
    return [...main, ...prompts];
  }, [skinsState?.targets, skinsState?.promptEngines]);

  const wallTargets = useMemo(
    () => targets.filter((t) => t.layer !== 'electron'),
    [targets],
  );
  const openTarget = wallTargets.find((t) => t.id === openId) ?? null;
  const electronTarget = openTarget ? targets.find((t) => t.id === ELECTRON_OF[openTarget.id]) : undefined;
  const packs = skinsState?.packs ?? [];
  const suites = skinsState?.suites ?? [];
  const activePackId = packPick || diy.packId || skinsState?.activePack || packs[0]?.id || '';

  // 套装确认清单：逐端列方法与侵入等级，说明卡端明说跳过。
  const suiteRows = useMemo(() => {
    if (!suitePick) return [];
    return wallTargets
      .filter((t) => t.installed)
      .map((t) => {
        const themeMethod = (t.methods ?? []).find((md) => md.scope === 'theme');
        return { target: t, method: themeMethod };
      });
  }, [suitePick, wallTargets]);
  const suiteApplyIds = suiteRows
    .filter((r) => r.target.support !== 'guide')
    .map((r) => r.target.id);

  const applyToTarget = async (t: SkinTargetStatus, scopes?: string[]) => {
    if (!activePackId) return;
    setBusy(`apply:${t.id}`);
    try {
      const res = await saveDiyScopes({
        diyPatch: { packId: activePackId },
        packId: activePackId,
        scopes: scopes && scopes.length > 0 ? scopes : undefined,
        applyNow: true,
        targetsOverride: [t.id],
      });
      const skipped = (res.skipped ?? []).join('；');
      if ((res.applied ?? []).includes(t.id)) {
        pushToast({
          text:
            t.support === 'manual'
              ? `已为 ${t.name} 生成装扮文件，还差手动一步（见端页说明）`
              : `已给 ${t.name} 换装`,
          tone: 'ok',
        });
      } else {
        pushToast({ text: skipped || `未能给 ${t.name} 换装`, tone: 'warn' });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy('');
    }
  };

  const restoreTarget = async (t: SkinTargetStatus) => {
    setBusy(`restore:${t.id}`);
    try {
      await restoreScopes(undefined, [t.id]);
      pushToast({ text: `已还原 ${t.name} 的装扮`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy('');
    }
  };

  const applySuite = async () => {
    if (!suitePick || suiteApplyIds.length === 0) return;
    setBusy(`suite:${suitePick.id}`);
    try {
      const res = await saveDiyScopes({
        suiteId: suitePick.id,
        applyNow: true,
        targetsOverride: suiteApplyIds,
      });
      pushToast({
        text: `套装「${suitePick.name}」已应用到 ${res.applied?.length ?? 0} 端`,
        tone: 'ok',
      });
      setSuitePick(null);
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy('');
    }
  };

  const applyElectronDeep = async (t: SkinTargetStatus) => {
    setBusy(`deep:${t.id}`);
    try {
      setIncludeElectron(true);
      const res = await saveDiyScopes({
        diyPatch: { packId: activePackId },
        packId: activePackId,
        applyNow: true,
        targetsOverride: [t.id],
      });
      if ((res.applied ?? []).includes(t.id)) {
        pushToast({ text: `已对 ${t.name} 做深度换肤（注入）`, tone: 'ok' });
      } else {
        pushToast({ text: (res.skipped ?? []).join('；') || '深度换肤被跳过', tone: 'warn' });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy('');
    }
  };

  const copyCherryCss = async () => {
    const snippet = skinsState?.cherryCssSnippet ?? '';
    if (!snippet) {
      pushToast({ text: '还没有生成 CSS，先点「生成装扮文件」', tone: 'warn' });
      return;
    }
    try {
      await navigator.clipboard.writeText(snippet);
      pushToast({ text: 'CSS 已复制，粘贴进 Cherry「外观 → 自定义 CSS」即生效', tone: 'ok' });
    } catch {
      pushToast({ text: '复制失败', tone: 'warn' });
    }
  };

  if (openTarget) {
    const t = openTarget;
    const support = SUPPORT_LABEL[t.support ?? 'guide'] ?? SUPPORT_LABEL.guide;
    const canApply = t.support !== 'guide';
    return (
      <div className="cdw-detail">
        <div className="cdw-detail-head">
          <UiButton variant="ghost" size="sm" onClick={() => setOpenId('')}>
            <ArrowLeft size={13} strokeWidth={1.9} />
            <span>全部端</span>
          </UiButton>
          <span className="cdw-detail-name">{t.name}</span>
          <UiBadge variant="dot" tone={support.tone}>{support.text}</UiBadge>
          <span className="cdw-detail-current">{t.installed ? currentLabel(t) : '未安装'}</span>
          <span style={{ flex: 1 }} />
          {canApply && (t.applied || t.pendingManual || t.hasBackup) && (
            <UiButton
              variant="outline"
              size="sm"
              loading={busy === `restore:${t.id}`}
              onClick={() => void restoreTarget(t)}
            >
              <RotateCcw size={13} strokeWidth={1.9} />
              <span>一键还原</span>
            </UiButton>
          )}
        </div>

        {t.note && <div className="cdw-detail-note">{t.note}</div>}

        <div className="cdw-method-list">
          {(t.methods ?? []).map((md) => (
            <div key={`${md.scope}-${md.label}`} className={`cdw-method${md.status === 'nominal' || md.status === 'unsupported' ? ' is-dim' : ''}`}>
              <div className="cdw-method-main">
                <div className="cdw-method-title">
                  <span>{md.label}</span>
                  <span className="cdw-method-scope">{SCOPE_LABELS[md.scope] ?? md.scope}</span>
                  <MethodBadges md={md} />
                </div>
                <div className="cdw-method-desc">{md.method}</div>
                {md.note && <div className="cdw-method-note">{md.note}</div>}
                <div className="cdw-method-restore">还原：{md.restore}</div>
              </div>
              {canApply && (md.status === 'active' || md.status === 'manual') && (
                <UiButton
                  variant="outline"
                  size="sm"
                  loading={busy === `apply:${t.id}`}
                  onClick={() => void applyToTarget(t, [md.scope])}
                >
                  <span>{md.status === 'manual' ? '生成文件' : '换这一项'}</span>
                </UiButton>
              )}
            </div>
          ))}
        </div>

        {canApply && (
          <div className="cdw-apply-box">
            <div className="cdw-apply-title">给 {t.name} 换装（选配色，只下发到这一端）</div>
            <div className="cdw-pack-row" role="radiogroup" aria-label="选择配色">
              {packs.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  role="radio"
                  aria-checked={activePackId === p.id}
                  className={`cdw-pack-chip${activePackId === p.id ? ' is-selected' : ''}`}
                  onClick={() => setPackPick(p.id)}
                  title={p.name}
                >
                  <span className="cdw-pack-swatches">
                    {(p.swatches ?? []).slice(0, 3).map((c, i) => (
                      <span key={i} style={{ background: c }} />
                    ))}
                  </span>
                  <span>{p.name}</span>
                  {activePackId === p.id && <Check size={12} strokeWidth={2.2} />}
                </button>
              ))}
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <UiButton
                variant="primary"
                size="sm"
                loading={busy === `apply:${t.id}`}
                onClick={() => void applyToTarget(t)}
              >
                <span>{t.support === 'manual' ? '生成装扮文件' : `应用到 ${t.name}`}</span>
              </UiButton>
              {t.id === 'cherry' && (
                <UiButton variant="outline" size="sm" onClick={() => void copyCherryCss()}>
                  <Copy size={13} strokeWidth={1.9} />
                  <span>复制生成的 CSS</span>
                </UiButton>
              )}
            </div>
            {t.id === 'cherry' && (
              <div className="cdw-method-note">
                两步生效：① 生成装扮文件 ② 复制 CSS 粘贴进 Cherry「外观 → 自定义 CSS」。助手检测不到粘贴，所以粘贴前这里只显示「待手动粘贴」，不算已装。
              </div>
            )}
          </div>
        )}

        {electronTarget && (
          <details className="cdw-deep">
            <summary>
              <TriangleAlert size={13} strokeWidth={1.9} />
              <span>深度换肤（桌面壳注入，默认关）</span>
            </summary>
            <div className="cdw-deep-body">
              {(electronTarget.methods ?? []).map((md) => (
                <div key={md.scope} className="cdw-method-desc">
                  {md.method}。还原：{md.restore}。{md.note}
                </div>
              ))}
              <UiButton
                variant="outline"
                size="sm"
                loading={busy === `deep:${electronTarget.id}`}
                onClick={() => void applyElectronDeep(electronTarget)}
              >
                <span>对桌面壳做注入换肤</span>
              </UiButton>
            </div>
          </details>
        )}
      </div>
    );
  }

  return (
    <div className="cdw-wall">
      {suites.length > 0 && (
        <section className="cdw-suites" aria-label="跨端套装">
          <div className="cdw-section-title">跨端套装（一键全端同色，应用前逐端确认方法）</div>
          <div className="cdw-suite-strip">
            {suites.map((s) => (
              <button
                key={s.id}
                type="button"
                className={`cdw-suite-chip${suitePick?.id === s.id ? ' is-selected' : ''}${s.installed ? ' is-active' : ''}`}
                onClick={() => setSuitePick(suitePick?.id === s.id ? null : s)}
                title={s.summary || s.subtitle || s.name}
              >
                <span className="cdw-pack-swatches">
                  {(s.swatches ?? []).slice(0, 3).map((c, i) => (
                    <span key={i} style={{ background: c }} />
                  ))}
                </span>
                <span>{s.name}</span>
                {s.installed && <UiBadge variant="dot" tone="success">使用中</UiBadge>}
              </button>
            ))}
          </div>
          {suitePick && (
            <div className="cdw-suite-confirm">
              <div className="cdw-apply-title">
                应用套装「{suitePick.name}」前确认：每端用什么方法、侵入到什么程度
              </div>
              <div className="cdw-suite-rows">
                {suiteRows.map(({ target: t, method }) => (
                  <div key={t.id} className="cdw-suite-row">
                    <span className="cdw-suite-row-name">{t.name}</span>
                    {t.support === 'guide' ? (
                      <span className="cdw-method-note">跳过：{method?.method ?? '无可下发接口'}</span>
                    ) : (
                      <>
                        <span className="cdw-method-desc">{method?.method ?? t.note}</span>
                        {method && <MethodBadges md={method} />}
                      </>
                    )}
                  </div>
                ))}
                {suiteRows.length === 0 && (
                  <div className="cdw-method-note">还没有检测到已安装的端，先去「接上」装一个工具。</div>
                )}
              </div>
              <div style={{ display: 'flex', gap: 8 }}>
                <UiButton
                  variant="primary"
                  size="sm"
                  disabled={suiteApplyIds.length === 0}
                  loading={busy === `suite:${suitePick.id}`}
                  onClick={() => void applySuite()}
                >
                  <span>确认应用到 {suiteApplyIds.length} 端</span>
                </UiButton>
                <UiButton variant="ghost" size="sm" onClick={() => setSuitePick(null)}>
                  <span>取消</span>
                </UiButton>
              </div>
            </div>
          )}
        </section>
      )}

      {CATEGORY_ORDER.map((cat) => {
        const group = wallTargets.filter((t) => (t.category || 'cli') === cat.id);
        if (group.length === 0) return null;
        return (
          <section key={cat.id} className="cdw-group" aria-label={cat.label}>
            <div className="cdw-section-title">{cat.label}</div>
            <div className="cdw-grid">
              {group.map((t) => {
                const support = SUPPORT_LABEL[t.support ?? 'guide'] ?? SUPPORT_LABEL.guide;
                const intrusion = INTRUSION_LABEL[worstIntrusion(t)];
                return (
                  <button
                    key={t.id}
                    type="button"
                    className={`cdw-card${t.installed ? '' : ' is-uninstalled'}`}
                    onClick={() => setOpenId(t.id)}
                  >
                    <span className="cdw-card-head">
                      <span className="cdw-card-name">{t.name}</span>
                      <ChevronRight size={14} strokeWidth={1.9} />
                    </span>
                    <span className="cdw-card-meta">
                      <UiBadge variant="dot" tone={support.tone}>{support.text}</UiBadge>
                      {t.support !== 'guide' && (
                        <span className={`cdw-badge ${intrusion.cls}`}>{intrusion.text}</span>
                      )}
                      {!t.installed && <span className="cdw-badge is-guide">未安装</span>}
                    </span>
                    <span className="cdw-card-current">{currentLabel(t)}</span>
                    <span className="cdw-card-caps">
                      {(t.methods ?? [])
                        .filter((md) => md.status === 'active' || md.status === 'manual')
                        .map((md) => md.label)
                        .join(' · ') || (t.methods?.[0]?.label ?? '')}
                    </span>
                  </button>
                );
              })}
            </div>
          </section>
        );
      })}
    </div>
  );
}
