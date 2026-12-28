import React, { useState } from 'react';
import { ChevronDown, ChevronUp, Code2, RotateCcw, Trash2, Type } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { useApp } from '@/store/AppContext';
import { DEFAULT_DIY, useSkinsStudio } from './diyStore';
import './DiyPanels.css';

const RECOMMENDED_FONTS = [
  'JetBrains Mono',
  'Cascadia Code',
  'Maple Mono',
  'Fira Code',
  'LXGW WenKai Mono',
  'Sarasa Mono SC',
];

const CURSOR_SHAPES = [
  { id: 'bar', label: '竖线 (bar)' },
  { id: 'filledBox', label: '实心块 (filledBox)' },
  { id: 'vintage', label: '复古底线 (vintage)' },
];

export function EditorFeelPanel() {
  const { pushToast, appendLog } = useApp();
  const {
    diy,
    selectedTargets,
    patchDiyDraft,
    saveDiyScopes,
    restoreScopes,
  } = useSkinsStudio();

  const [syncWinTerm, setSyncWinTerm] = useState(true);
  const [cssOpen, setCssOpen] = useState(() => Boolean(diy.customCss?.trim()));
  const [busy, setBusy] = useState(false);

  const handleApplyEditor = async () => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    setBusy(true);
    try {
      const scopes = syncWinTerm ? ['editor', 'theme'] : ['editor'];
      const res = await saveDiyScopes({
        scopes,
        applyNow: true,
      });
      const count = res.applied?.length ?? 0;
      appendLog(`字体与光标手感已同步到 ${count} 个客户端`, 'ok');
      pushToast({ text: `字体与光标已应用到 ${count} 个客户端`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleClearEditor = async () => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    const prevDiy = { ...diy };
    const prevTargets = [...selectedTargets];
    setBusy(true);
    try {
      await restoreScopes(['editor'], prevTargets);
      pushToast({
        text: '已移除所选客户端的字体与光标增强',
        tone: 'ok',
        durationMs: 5000,
        undoLabel: '撤销',
        onUndo: async () => {
          await saveDiyScopes({
            diyPatch: prevDiy,
            scopes: ['editor'],
            applyNow: true,
            targetsOverride: prevTargets,
          });
          pushToast({ text: '已恢复字体与光标增强', tone: 'ok' });
        },
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleResetDefaults = () => {
    patchDiyDraft({
      fontFamily: DEFAULT_DIY.fontFamily,
      fontSize: DEFAULT_DIY.fontSize,
      fontLigatures: DEFAULT_DIY.fontLigatures,
      smoothCursor: DEFAULT_DIY.smoothCursor,
      retroCrt: DEFAULT_DIY.retroCrt,
      cursorShape: DEFAULT_DIY.cursorShape,
      borderRadius: DEFAULT_DIY.borderRadius,
      customCss: '',
    });
    pushToast({ text: '已重置为默认字体与光标参数', tone: 'default' });
  };

  return (
    <div className="diy-panel">
      <section className="diy-section">
        <div className="diy-section-hd">
          <div className="diy-section-title">
            <Type size={15} strokeWidth={1.9} />
            <span>编程字体与编辑器手感</span>
            {diy.fontFamily && <UiBadge variant="quiet" mono tone="neutral">{diy.fontFamily}</UiBadge>}
          </div>
          <div className="diy-actions-row">
            <UiButton variant="ghost" size="sm" onClick={handleResetDefaults}>
              <RotateCcw size={13} strokeWidth={1.9} />
              <span>恢复默认</span>
            </UiButton>
            <UiButton variant="outline" size="sm" loading={busy} onClick={() => void handleClearEditor()}>
              <Trash2 size={13} strokeWidth={1.9} />
              <span>移除手感增强</span>
            </UiButton>
            <UiButton variant="primary" size="sm" loading={busy} onClick={() => void handleApplyEditor()}>
              同步字体与光标
            </UiButton>
          </div>
        </div>

        <div className="diy-grid-2">
          <div className="diy-field">
            <label className="diy-field-label" htmlFor="editorFontInp">
              <span>编程字体</span>
              <span className="diy-field-meta">Cursor · VS Code · WT</span>
            </label>
            <input
              id="editorFontInp"
              type="text"
              className="diy-input"
              list="editorRecommendedFonts"
              value={diy.fontFamily || ''}
              placeholder="JetBrains Mono / Maple Mono"
              onChange={(e) => patchDiyDraft({ fontFamily: e.target.value })}
            />
            <datalist id="editorRecommendedFonts">
              {RECOMMENDED_FONTS.map((f) => (
                <option key={f} value={f} />
              ))}
            </datalist>
            <div className="diy-mod-chips" style={{ marginTop: 4 }}>
              {RECOMMENDED_FONTS.slice(0, 4).map((f) => (
                <button
                  key={f}
                  type="button"
                  className="ctp-quick-btn"
                  onClick={() => patchDiyDraft({ fontFamily: f })}
                >
                  {f}
                </button>
              ))}
            </div>
          </div>

          <div className="diy-field">
            <span className="diy-field-label">
              <span>编辑器字号</span>
              <span className="diy-field-meta">{diy.fontSize ?? 14} px</span>
            </span>
            <input
              type="range"
              className="diy-range"
              min={12}
              max={18}
              step={1}
              value={diy.fontSize ?? 14}
              onChange={(e) => patchDiyDraft({ fontSize: Number(e.target.value) })}
            />

            <span className="diy-field-label" style={{ marginTop: 6 }}>
              <span>卡片圆角</span>
              <span className="diy-field-meta">{diy.borderRadius ?? 10} px</span>
            </span>
            <input
              type="range"
              className="diy-range"
              min={0}
              max={18}
              step={1}
              value={diy.borderRadius ?? 10}
              onChange={(e) => patchDiyDraft({ borderRadius: Number(e.target.value) })}
            />
          </div>
        </div>

        <div className="diy-switch-grid">
          <label className="diy-check-label">
            <input
              type="checkbox"
              checked={Boolean(diy.smoothCursor)}
              onChange={(e) => patchDiyDraft({ smoothCursor: e.target.checked })}
            />
            <span>IDE 平滑光标动画</span>
          </label>
          <label className="diy-check-label">
            <input
              type="checkbox"
              checked={Boolean(diy.fontLigatures)}
              onChange={(e) => patchDiyDraft({ fontLigatures: e.target.checked })}
            />
            <span>启用编程连字 (Ligatures)</span>
          </label>
          <label className="diy-check-label">
            <input
              type="checkbox"
              checked={Boolean(diy.retroCrt)}
              onChange={(e) => patchDiyDraft({ retroCrt: e.target.checked })}
            />
            <span>Windows Terminal 复古 CRT 微光</span>
          </label>
          <label className="diy-check-label">
            <input
              type="checkbox"
              checked={syncWinTerm}
              onChange={(e) => setSyncWinTerm(e.target.checked)}
            />
            <span>同步 Windows Terminal 16 色方案</span>
          </label>
        </div>

        <div className="diy-field">
          <span className="diy-field-label">终端光标形状</span>
          <div className="diy-seg-group" role="radiogroup" aria-label="终端光标形状">
            {CURSOR_SHAPES.map((opt) => (
              <button
                key={opt.id}
                type="button"
                className={`diy-seg-btn${(diy.cursorShape || 'bar') === opt.id ? ' active' : ''}`}
                onClick={() => patchDiyDraft({ cursorShape: opt.id })}
              >
                {opt.label}
              </button>
            ))}
          </div>
        </div>

        <div className="diy-disclosure">
          <button
            type="button"
            className="diy-disclosure-sum"
            aria-expanded={cssOpen}
            onClick={() => setCssOpen((v) => !v)}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
              <Code2 size={14} strokeWidth={1.9} />
              <span>自定义 CSS（进阶）</span>
              {diy.customCss?.trim() && <UiBadge variant="quiet" tone="info">已填写</UiBadge>}
            </span>
            {cssOpen ? <ChevronUp size={15} /> : <ChevronDown size={15} />}
          </button>
          {cssOpen && (
            <div className="diy-disclosure-body">
              <textarea
                id="editorCustomCss"
                className="diy-textarea"
                rows={3}
                value={diy.customCss || ''}
                placeholder="/* 例如微调代码块行高或侧栏描边 */"
                onChange={(e) => patchDiyDraft({ customCss: e.target.value })}
              />
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
