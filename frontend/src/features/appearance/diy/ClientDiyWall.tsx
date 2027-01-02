import React, { useMemo, useState } from 'react';
import { ArrowLeft, Check, ChevronRight, Copy, RotateCcw, TriangleAlert } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { useApp } from '@/store/AppContext';
import {
  CORE_SUITE_IDS,
  SCOPE_LABELS,
  getInstalledPackIdSet,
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
  full: { text: '可自动换肤', tone: 'success' },
  partial: { text: '部分支持', tone: 'warning' },
  manual: { text: '需手动粘贴', tone: 'info' },
  guide: { text: '暂不支持', tone: 'neutral' },
};

const STATUS_LABEL: Record<string, { text: string; cls: string }> = {
  active: { text: '自动生效', cls: 'is-active' },
  manual: { text: '需手动粘贴', cls: 'is-manual' },
  nominal: { text: '待验证', cls: 'is-nominal' },
  guide: { text: '软件内设置', cls: 'is-guide' },
  unsupported: { text: '暂不支持', cls: 'is-guide' },
};

const ELECTRON_OF: Record<string, string> = {
  codex: 'codex-electron',
  opencode: 'opencode-electron',
};

const KNOWN_THEME_NAMES: Record<string, string> = {
  'ohlao-muse': '柔光展陈',
  muse: '柔光展陈',
  'craft-material-light': '彩阶质感',
  'craft-geist-dark': '极简工程 · 深色',
  'craft-geist-light': '极简工程',
  'craft-black-gold-dark': '黑金奢耀',
  'craft-glass-light': '液态玻璃',
  'craft-brutal-light': '波普扁平',
  'craft-paper-light': '温润纸墨',
  'craft-obsidian-dark': '曜石极光',
  'craft-atelier-light': '柔光展陈',
  'craft-bento-light': '便当柔影',
  'craft-nexus-light': '商业中台',
};

function humanizeThemeName(raw: string, packs: Array<{ id: string; name: string }> = []): string {
  const s = raw.trim();
  if (!s) return '';
  const exactPack = packs.find((p) => p.id.toLowerCase() === s.toLowerCase());
  if (exactPack) return exactPack.name;
  const low = s.toLowerCase();
  if (KNOWN_THEME_NAMES[low]) return KNOWN_THEME_NAMES[low];
  // Handle compound strings like "muse (craft-material-light)"
  const paren = s.match(/^([^\s(]+)\s*\(([^)]+)\)$/);
  if (paren) {
    const outer = KNOWN_THEME_NAMES[paren[1].toLowerCase()] || paren[1];
    const inner = KNOWN_THEME_NAMES[paren[2].toLowerCase()] || paren[2];
    return outer === inner ? outer : `${outer}（${inner}）`;
  }
  return s;
}

function humanizeCapLabel(raw: string): string {
  return raw
    .replace(/home\/chat\s*壁纸/gi, '界面壁纸')
    .replace(/字体与\s*CSS\s*变量/gi, '字体与配色')
    .replace(/CSS\s*变量/gi, '界面配色')
    .replace(/24-bit\s*主题/gi, '配色主题')
    .trim();
}

function stripSuiteSuffix(name: string): string {
  return name.replace(/套装$/u, '').trim() || name;
}

function currentLabel(t: SkinTargetStatus, packs: Array<{ id: string; name: string }> = []): string {
  if (t.pendingManual) return '已生成 · 待手动粘贴';
  if (t.applied && t.currentTheme) return `当前：${humanizeThemeName(t.currentTheme, packs)}`;
  if (t.applied) return '已应用定制主题';
  if (t.support === 'guide') return '仅支持在软件内修改';
  return '默认外观';
}

function MethodBadges({ md }: { md: SkinMethodMeta }) {
  const status = STATUS_LABEL[md.status] ?? STATUS_LABEL.guide;
  return (
    <span className="cdw-badges">
      <span className={`cdw-badge ${status.cls}`}>{status.text}</span>
      {md.intrusion === 'heavy' && <span className="cdw-badge is-heavy">需修改程序文件</span>}
    </span>
  );
}

export function ClientDiyWall() {
  const { pushToast, openDiyItem } = useApp();
  const { skinsState, diy, saveDiyScopes, restoreScopes, setIncludeElectron } = useSkinsStudio();
  const [openId, setOpenId] = useState('');
  const [busy, setBusy] = useState('');
  const [selectedSuiteId, setSelectedSuiteId] = useState('');
  const [suiteConfirmOpen, setSuiteConfirmOpen] = useState(false);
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
  const installedPackSet = useMemo(() => getInstalledPackIdSet(skinsState), [skinsState]);
  const allPacks = skinsState?.packs ?? [];
  const packs = useMemo(
    () => allPacks.filter((p) => installedPackSet.has(p.id)),
    [allPacks, installedPackSet],
  );
  const coreSuiteSet = useMemo(
    () => new Set<string>(skinsState?.coreSuiteIds?.length ? skinsState.coreSuiteIds : CORE_SUITE_IDS),
    [skinsState?.coreSuiteIds],
  );
  const suites = useMemo(
    () =>
      (skinsState?.suites ?? []).filter(
        (s) => coreSuiteSet.has(s.id) || s.installed || installedPackSet.has(s.packId),
      ),
    [skinsState?.suites, coreSuiteSet, installedPackSet],
  );
  const activePackId = packPick || diy.packId || skinsState?.activePack || packs[0]?.id || '';
  const activeSuite: CraftSuiteItem | null = useMemo(() => {
    if (suites.length === 0) return null;
    if (selectedSuiteId) {
      const hit = suites.find((s) => s.id === selectedSuiteId);
      if (hit) return hit;
    }
    return suites.find((s) => s.installed) ?? suites[0] ?? null;
  }, [suites, selectedSuiteId]);

  // 全端换肤确认清单：仅展示已安装工具
  const suiteRows = useMemo(() => {
    if (!suiteConfirmOpen || !activeSuite) return [];
    return wallTargets
      .filter((t) => t.installed)
      .map((t) => {
        const themeMethod = (t.methods ?? []).find((md) => md.scope === 'theme');
        return { target: t, method: themeMethod };
      });
  }, [suiteConfirmOpen, activeSuite, wallTargets]);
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
    if (!activeSuite || suiteApplyIds.length === 0) return;
    setBusy(`suite:${activeSuite.id}`);
    try {
      const res = await saveDiyScopes({
        suiteId: activeSuite.id,
        applyNow: true,
        targetsOverride: suiteApplyIds,
      });
      pushToast({
        text: `已将「${stripSuiteSuffix(activeSuite.name)}」应用到 ${res.applied?.length ?? 0} 端`,
        tone: 'ok',
      });
      setSuiteConfirmOpen(false);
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
          <span className="cdw-detail-current">{t.installed ? currentLabel(t, packs) : '未安装'}</span>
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
            <div className="cdw-apply-title">选择配色（仅应用到 {t.name}）</div>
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
              <button
                type="button"
                className="cdw-pack-chip"
                onClick={() => {
                  openDiyItem('workshop');
                  window.dispatchEvent(new CustomEvent('ohlao:open-workshop', { detail: { category: 'theme' } }));
                }}
              >
                <span>+ 去工坊下载更多</span>
              </button>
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
              <span>高级：桌面端界面注入（可选）</span>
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
      {suites.length > 0 && activeSuite && (
        <section className="cdw-suites" aria-label="全端换肤">
          <div className="cdw-suite-bar">
            <span className="cdw-suite-bar-label">全端换肤</span>
            <div className="cdw-suite-picker">
              <span className="cdw-pack-swatches" aria-hidden="true">
                {(activeSuite.swatches ?? []).slice(0, 3).map((c, i) => (
                  <span key={i} style={{ background: c }} />
                ))}
              </span>
              <select
                className="cdw-suite-select"
                aria-label="选择全端配色"
                value={activeSuite.id}
                onChange={(e) => {
                  setSelectedSuiteId(e.target.value);
                  setSuiteConfirmOpen(false);
                }}
              >
                {suites.map((s) => (
                  <option key={s.id} value={s.id}>
                    {stripSuiteSuffix(s.name)}{s.installed ? '（当前）' : ''}
                  </option>
                ))}
              </select>
            </div>
            {activeSuite.subtitle && (
              <span className="cdw-suite-bar-sub">{activeSuite.subtitle}</span>
            )}
            <UiButton
              variant={suiteConfirmOpen ? 'outline' : 'primary'}
              size="sm"
              onClick={() => setSuiteConfirmOpen((v) => !v)}
            >
              <span>{suiteConfirmOpen ? '收起确认' : '应用到全部端'}</span>
            </UiButton>
          </div>

          {suiteConfirmOpen && (
            <div className="cdw-suite-confirm">
              <div className="cdw-apply-title">
                将「{stripSuiteSuffix(activeSuite.name)}」应用到以下已安装工具
              </div>
              <div className="cdw-suite-rows">
                {suiteRows.map(({ target: t, method }) => (
                  <div key={t.id} className="cdw-suite-row">
                    <span className="cdw-suite-row-name">{t.name}</span>
                    {t.support === 'guide' ? (
                      <span className="cdw-method-note">暂不支持自动换肤，跳过</span>
                    ) : (
                      <>
                        <span className="cdw-method-desc">{method?.method ?? t.note}</span>
                        {method && <MethodBadges md={method} />}
                      </>
                    )}
                  </div>
                ))}
                {suiteRows.length === 0 && (
                  <div className="cdw-method-note">暂未检测到已安装工具，请先点击左侧栏底部「安装」。</div>
                )}
              </div>
              <div style={{ display: 'flex', gap: 8 }}>
                <UiButton
                  variant="primary"
                  size="sm"
                  disabled={suiteApplyIds.length === 0}
                  loading={busy === `suite:${activeSuite.id}`}
                  onClick={() => void applySuite()}
                >
                  <span>确认应用 ({suiteApplyIds.length} 端)</span>
                </UiButton>
                <UiButton variant="ghost" size="sm" onClick={() => setSuiteConfirmOpen(false)}>
                  <span>取消</span>
                </UiButton>
              </div>
            </div>
          )}
        </section>
      )}

      {(() => {
        const readyTargets = wallTargets.filter((t) => t.installed && t.support !== 'guide');
        const secondaryTargets = wallTargets.filter((t) => !t.installed || t.support === 'guide');
        const renderCard = (t: SkinTargetStatus) => {
          const support = SUPPORT_LABEL[t.support ?? 'guide'] ?? SUPPORT_LABEL.guide;
          const capChips = (t.methods ?? [])
            .filter((md) => md.status === 'active' || md.status === 'manual')
            .map((md) => humanizeCapLabel(md.label))
            .filter(Boolean)
            .slice(0, 3);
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
                {!t.installed && <span className="cdw-badge is-guide">未安装</span>}
              </span>
              <span className="cdw-card-current">{currentLabel(t, packs)}</span>
              {capChips.length > 0 && (
                <span className="cdw-card-cap-row">
                  {capChips.map((chip) => (
                    <span key={chip} className="cdw-cap-chip">{chip}</span>
                  ))}
                </span>
              )}
            </button>
          );
        };

        return (
          <>
            {CATEGORY_ORDER.map((cat) => {
              const group = readyTargets.filter((t) => (t.category || 'cli') === cat.id);
              if (group.length === 0) return null;
              return (
                <section key={cat.id} className="cdw-group" aria-label={cat.label}>
                  <div className="cdw-section-title">{cat.label}</div>
                  <div className="cdw-grid">{group.map(renderCard)}</div>
                </section>
              );
            })}

            {secondaryTargets.length > 0 && (
              <details className="cdw-more-drawer" open={readyTargets.length === 0}>
                <summary className="cdw-more-summary">
                  <span>更多应用（未安装或需软件内修改）</span>
                  <UiBadge variant="quiet" tone="neutral">{secondaryTargets.length}</UiBadge>
                </summary>
                <div className="cdw-grid cdw-more-grid">{secondaryTargets.map(renderCard)}</div>
              </details>
            )}
          </>
        );
      })()}
    </div>
  );
}
