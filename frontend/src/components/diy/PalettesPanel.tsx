import React, { useState } from 'react';
import { Palette, Sparkles, Trash2 } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import { type ExtractedPaletteResp, useSkinsStudio } from './diyStore';
import './DiyPanels.css';

export function PalettesPanel() {
  const { pushToast, appendLog, applyLiveSkinTheme, setAppearanceView } = useApp();
  const {
    skinsState,
    diy,
    selectedTargets,
    patchDiyDraft,
    saveDiyScopes,
    restoreScopes,
  } = useSkinsStudio();

  const [busy, setBusy] = useState(false);
  const [extracting, setExtracting] = useState(false);

  const packs = skinsState?.packs ?? [];
  const activePackId = diy.packId || skinsState?.activePack || 'muse';
  const activePack = packs.find((p) => p.id === activePackId);

  const palBg = diy.palette?.background || activePack?.background || '#FFFFFF';
  const palFg = diy.palette?.foreground || activePack?.foreground || '#18181B';
  const palAccent = diy.accentOverride || diy.palette?.accent || activePack?.accent || '#2563EB';

  const handleApplyPalette = async () => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    setBusy(true);
    try {
      if (activePack) {
        applyLiveSkinTheme({
          id: activePack.id,
          name: activePack.name,
          mode: activePack.mode === 'dark' ? 'dark' : 'light',
          background: diy.palette?.background || activePack.background,
          surface: diy.palette?.surface || activePack.surface,
          card: diy.palette?.card || activePack.card || activePack.surface,
          foreground: diy.palette?.foreground || activePack.foreground,
          muted: activePack.muted,
          accent: diy.accentOverride || diy.palette?.accent || activePack.accent,
          accentForeground: activePack.accentForeground,
          border: activePack.border,
        });
      }
      const res = await saveDiyScopes({
        diyPatch: { packId: activePackId },
        packId: activePackId,
        scopes: ['theme'],
        applyNow: true,
      });
      const count = res.applied?.length ?? 0;
      appendLog(`自定义配色已同步到 ${count} 个客户端（助手自身已实时生效）`, 'ok');
      pushToast({ text: `配色微调已生效（同步 ${count} 端）`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleClearPalette = async () => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    const prevDiy = { ...diy };
    const prevTargets = [...selectedTargets];
    setBusy(true);
    try {
      patchDiyDraft({ accentOverride: '', palette: undefined });
      applyLiveSkinTheme(null);
      await restoreScopes(['theme'], prevTargets);
      pushToast({
        text: '已清除所选客户端的自定义配色微调',
        tone: 'ok',
        durationMs: 5000,
        undoLabel: '撤销',
        onUndo: async () => {
          await saveDiyScopes({
            diyPatch: prevDiy,
            packId: prevDiy.packId,
            scopes: ['theme'],
            applyNow: true,
            targetsOverride: prevTargets,
          });
          pushToast({ text: '已恢复刚才的配色微调', tone: 'ok' });
        },
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleExtractFromWallpaper = async () => {
    setExtracting(true);
    try {
      const res = await apiPost<ExtractedPaletteResp>('/api/skins/template/extract-palette', {
        wallpaperUrl: diy.wallpaperUrl,
        presetId: diy.wallpaperPreset && diy.wallpaperPreset !== 'custom' ? diy.wallpaperPreset : '',
        packId: activePackId,
      });
      if (!res.ok) throw new Error('未能提取有效色板');
      patchDiyDraft({
        accentOverride: res.accent || '',
        palette: res.palette,
      });
      pushToast({ text: `已提取护眼配色（主色 ${res.accent || ''}）`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setExtracting(false);
    }
  };

  const updateCustomPaletteField = (field: 'background' | 'foreground', val: string) => {
    patchDiyDraft({
      palette: {
        ...(diy.palette ?? {}),
        [field]: val,
      },
    });
  };

  return (
    <div className="diy-panel">
      <section className="diy-section">
        <div className="diy-section-hd">
          <div className="diy-section-title">
            <Palette size={15} strokeWidth={1.9} />
            <span>自定义色板微调</span>
            {activePack && (
              <UiBadge variant="compound" prefix="基底" tone="neutral">
                {activePack.name}
              </UiBadge>
            )}
          </div>
          <div className="diy-actions-row">
            <UiButton variant="ghost" size="sm" onClick={() => setAppearanceView('themes')}>
              切换内置配色
            </UiButton>
            <UiButton variant="outline" size="sm" loading={extracting} onClick={() => void handleExtractFromWallpaper()}>
              {!extracting && <Sparkles size={13} strokeWidth={1.9} />}
              <span>按壁纸吸色</span>
            </UiButton>
            <UiButton variant="outline" size="sm" loading={busy} onClick={() => void handleClearPalette()}>
              <Trash2 size={13} strokeWidth={1.9} />
              <span>重置微调</span>
            </UiButton>
            <UiButton variant="primary" size="sm" loading={busy} onClick={() => void handleApplyPalette()}>
              应用微调
            </UiButton>
          </div>
        </div>

        <div className="diy-grid-3">
          <div className="diy-field">
            <label className="diy-field-label" htmlFor="palAccentHex">
              <span>主强调色</span>
              <span className="diy-field-meta">{diy.accentOverride || '跟随基底'}</span>
            </label>
            <div className="diy-color-pair">
              <input
                type="color"
                className="diy-color-swatch-inp"
                aria-label="主强调色取色器"
                value={/^#[0-9a-fA-F]{6}$/.test(palAccent) ? palAccent : '#2563EB'}
                onChange={(e) => patchDiyDraft({ accentOverride: e.target.value.toUpperCase() })}
              />
              <input
                id="palAccentHex"
                type="text"
                className="diy-input"
                value={diy.accentOverride || ''}
                placeholder="留空跟随基底"
                onChange={(e) => patchDiyDraft({ accentOverride: e.target.value.trim() })}
              />
            </div>
          </div>

          <div className="diy-field">
            <label className="diy-field-label" htmlFor="palBgHex">
              <span>背景底色</span>
              <span className="diy-field-meta">{diy.palette?.background || '默认'}</span>
            </label>
            <div className="diy-color-pair">
              <input
                type="color"
                className="diy-color-swatch-inp"
                aria-label="背景底色取色器"
                value={/^#[0-9a-fA-F]{6}$/.test(palBg) ? palBg : '#FFFFFF'}
                onChange={(e) => updateCustomPaletteField('background', e.target.value.toUpperCase())}
              />
              <input
                id="palBgHex"
                type="text"
                className="diy-input"
                value={diy.palette?.background || ''}
                placeholder={activePack?.background || '#FFFFFF'}
                onChange={(e) => updateCustomPaletteField('background', e.target.value.trim())}
              />
            </div>
          </div>

          <div className="diy-field">
            <label className="diy-field-label" htmlFor="palFgHex">
              <span>前景文字色</span>
              <span className="diy-field-meta">{diy.palette?.foreground || '默认'}</span>
            </label>
            <div className="diy-color-pair">
              <input
                type="color"
                className="diy-color-swatch-inp"
                aria-label="前景文字色取色器"
                value={/^#[0-9a-fA-F]{6}$/.test(palFg) ? palFg : '#18181B'}
                onChange={(e) => updateCustomPaletteField('foreground', e.target.value.toUpperCase())}
              />
              <input
                id="palFgHex"
                type="text"
                className="diy-input"
                value={diy.palette?.foreground || ''}
                placeholder={activePack?.foreground || '#18181B'}
                onChange={(e) => updateCustomPaletteField('foreground', e.target.value.trim())}
              />
            </div>
          </div>
        </div>
      </section>
    </div>
  );
}
