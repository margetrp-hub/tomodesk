import React, { useMemo, useState } from 'react';
import { Download, ExternalLink, Layers, Sparkles } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { apiPost, authedUrl, openExternalUrl } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import { type ExtractedPaletteResp, useSkinsStudio } from './diyStore';
import './DiyPanels.css';

const DECOR_STYLES = [
  { id: 'none', label: '无装饰' },
  { id: 'orbital', label: '原子星轨' },
  { id: 'mural', label: '浮雕纹饰' },
  { id: 'petals', label: '花瓣流光' },
  { id: 'stardust', label: '极简星尘' },
];

export function AgThemePanel() {
  const { state, pushToast, appendLog, setAppearanceView } = useApp();
  const {
    skinsState,
    diy,
    includeElectron,
    patchDiyDraft,
    refreshSkins,
  } = useSkinsStudio();

  const [previewView, setPreviewView] = useState<'home' | 'chat'>('home');
  const [busyApply, setBusyApply] = useState(false);
  const [extracting, setExtracting] = useState(false);
  const [contrastText, setContrastText] = useState('护眼对比度就绪');

  const packs = skinsState?.packs ?? [];
  const activePack = useMemo(
    () => packs.find((p) => p.id === (diy.packId || skinsState?.activePack || 'muse')) ?? packs[0],
    [packs, diy.packId, skinsState?.activePack],
  );

  const effBg = diy.palette?.background || activePack?.background || '#FFFFFF';
  const effSurface = diy.palette?.surface || activePack?.surface || '#FAFAFA';
  const effFg = diy.palette?.foreground || activePack?.foreground || '#18181B';
  const effAccent = diy.accentOverride || diy.palette?.accent || activePack?.accent || '#18181B';
  const effAccentFg = diy.palette?.accentForeground || activePack?.accentForeground || '#FFFFFF';
  const effSecondary = diy.palette?.secondary || activePack?.secondary || '#2563EB';
  const effBorder = diy.palette?.border || activePack?.border || '#E4E4E7';
  const effMode = activePack?.mode === 'dark' ? 'dark' : 'light';
  const styleId = diy.chatColumnStyle || 'none';

  const stageBgSrc = useMemo(() => {
    if (previewView === 'chat' && diy.chatWallpaperUrl) {
      if (diy.chatWallpaperUrl.startsWith('http://') || diy.chatWallpaperUrl.startsWith('https://')) {
        return diy.chatWallpaperUrl;
      }
      return authedUrl('/api/skins/wallpaper-preview?id=uploaded-chat-wallpaper');
    }
    if (diy.wallpaperUrl) {
      if (diy.wallpaperUrl.startsWith('http://') || diy.wallpaperUrl.startsWith('https://')) {
        return diy.wallpaperUrl;
      }
      return authedUrl('/api/skins/wallpaper-preview?id=uploaded-wallpaper');
    }
    if (diy.wallpaperPreset) {
      return authedUrl(`/api/skins/wallpaper-preview?id=${encodeURIComponent(diy.wallpaperPreset)}`);
    }
    return '';
  }, [previewView, diy.chatWallpaperUrl, diy.wallpaperUrl, diy.wallpaperPreset]);

  const previewSvgUrl = useMemo(() => {
    if (styleId === 'none') return '';
    const qs = new URLSearchParams({
      style: styleId,
      mode: effMode,
      packId: activePack?.id || 'muse',
      accent: effAccent,
      secondary: effSecondary,
      background: effBg,
      foreground: effFg,
      border: effBorder,
      badgeCode: diy.badgeCode || '01 M',
      badgeLabel: diy.badgeLabel || 'MUSE',
      surface: previewView === 'chat' ? 'chat' : 'chatColumn',
    });
    return authedUrl(`/api/skins/template/preview-svg?${qs.toString()}`);
  }, [styleId, effMode, activePack?.id, effAccent, effSecondary, effBg, effFg, effBorder, diy.badgeCode, diy.badgeLabel, previewView]);

  const handleExtractPalette = async () => {
    setExtracting(true);
    try {
      const res = await apiPost<ExtractedPaletteResp>('/api/skins/template/extract-palette', {
        wallpaperUrl: diy.wallpaperUrl,
        presetId: diy.wallpaperPreset && diy.wallpaperPreset !== 'custom' ? diy.wallpaperPreset : '',
        packId: activePack?.id || 'muse',
        mode: effMode,
      });
      if (!res.ok) throw new Error('未能提取色板');
      patchDiyDraft({
        accentOverride: res.accent || '',
        palette: res.palette,
      });
      if (res.contrast?.bodyOnBg) {
        setContrastText(`正文 ${res.contrast.bodyOnBg.toFixed(1)}:1 · WCAG AA`);
      }
      pushToast({ text: '已按当前壁纸生成护眼色板', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setExtracting(false);
    }
  };

  const handleApplyTemplate = async () => {
    setBusyApply(true);
    try {
      const brandShort = (state?.brand?.cliName || 'tomo').toUpperCase();
      const res = await apiPost<{ ok?: boolean; applied?: string[]; error?: string }>('/api/skins/template/apply', {
        name: diy.templateName || activePack?.name || `${brandShort} 主题`,
        packId: activePack?.id || 'muse',
        mode: effMode,
        chatColumnStyle: styleId,
        badgeCode: diy.badgeCode || '01 M',
        badgeLabel: diy.badgeLabel || 'MUSE',
        homeChatSplit: diy.homeChatSplit,
        palette: diy.palette,
        accentOverride: diy.accentOverride,
        wallpaperPreset: diy.wallpaperPreset,
        wallpaperUrl: diy.wallpaperUrl,
        chatWallpaperUrl: diy.chatWallpaperUrl ?? '',
        wallpaperFit: diy.wallpaperFit || 'cover',
        includeElectron,
        targets: ['antigravity'],
      });
      if (!res.ok) throw new Error(res.error || '生成自定义主题失败');
      await refreshSkins();
      appendLog('已将自定义侧栏装饰与壁纸写入 Antigravity 预设', 'ok');
      pushToast({
        text: `已写入 Antigravity 预设「${brandShort} Craft · ${activePack?.name || '自定义'}」，在「设置 → 外观 → 预设」选用即可`,
        tone: 'ok',
        durationMs: 5200,
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyApply(false);
    }
  };

  const handleExportAgTheme = () => {
    const url = authedUrl(`/api/skins/agtheme/export?packId=${encodeURIComponent(activePack?.id || 'muse')}`);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${activePack?.id || 'ohlao-theme'}.agtheme`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    pushToast({ text: '正在导出 .agtheme 分享包', tone: 'ok' });
  };

  return (
    <div className="diy-panel">
      <section className="diy-section">
        <div className="diy-section-hd">
          <div className="diy-section-title">
            <Layers size={15} strokeWidth={1.9} />
            <span>Antigravity 侧栏装饰与 .agtheme 打包</span>
            <UiBadge variant="quiet" mono tone="success">{contrastText}</UiBadge>
          </div>
          <div className="diy-seg-group" role="tablist" aria-label="预览视图切换">
            <button
              type="button"
              className={`diy-seg-btn${previewView === 'home' ? ' active' : ''}`}
              onClick={() => setPreviewView('home')}
            >
              Home 主页
            </button>
            <button
              type="button"
              className={`diy-seg-btn${previewView === 'chat' ? ' active' : ''}`}
              onClick={() => setPreviewView('chat')}
            >
              Chat 对话
            </button>
          </div>
        </div>

        <div className="tpl-wb">
          <div className="tpl-stage" style={{ background: effBg, color: effFg, borderColor: effBorder }}>
            {stageBgSrc && (
              <img
                className="tpl-stage-bg"
                src={stageBgSrc}
                alt="预览壁纸"
                style={{ opacity: previewView === 'chat' && diy.homeChatSplit ? 0.22 : 0.72 }}
              />
            )}
            <div
              className="tpl-stage-scrim"
              style={{
                background:
                  effMode === 'dark'
                    ? previewView === 'chat'
                      ? 'rgba(16, 18, 24, 0.76)'
                      : 'rgba(16, 18, 24, 0.42)'
                    : previewView === 'chat'
                      ? 'rgba(255, 255, 255, 0.84)'
                      : 'rgba(255, 255, 255, 0.5)',
              }}
            />
            <div className="tpl-stage-win">
              <div className="tpl-stage-bar" style={{ background: effSurface, color: effFg, borderColor: effBorder }}>
                <span className="tpl-stage-dots">
                  <i style={{ background: '#ef4444' }} />
                  <i style={{ background: '#f59e0b' }} />
                  <i style={{ background: '#22c55e' }} />
                </span>
                <span>{previewView === 'home' ? 'Antigravity · Home' : 'Antigravity · Chat'}</span>
                <span style={{ opacity: 0.75 }}>{diy.badgeLabel || 'MUSE'}</span>
              </div>
              <div className="tpl-stage-body">
                <div className="tpl-stage-main">
                  <div
                    className="tpl-stage-card"
                    style={{
                      background: effSurface,
                      border: `1px solid ${effBorder}`,
                      color: effFg,
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                      <span style={{ fontSize: 12.5, fontWeight: 600 }}>{activePack?.name || '自定义主题'}</span>
                      <span
                        style={{
                          padding: '2px 8px',
                          borderRadius: 5,
                          fontSize: 12,
                          background: effAccent,
                          color: effAccentFg,
                        }}
                      >
                        开始对话
                      </span>
                    </div>
                    <div
                      className="tpl-stage-code"
                      style={{
                        background: effBg,
                        border: `1px solid ${effBorder}`,
                        color: effFg,
                      }}
                    >
                      const theme = &quot;{activePack?.id || 'muse'}&quot;;
                    </div>
                  </div>
                  <div style={{ fontSize: 12, color: effFg, opacity: 0.8 }}>
                    {diy.homeChatSplit ? '主页 / 对话背景分离：开启' : '主页 / 对话共用背景'}
                  </div>
                </div>
                <div className="tpl-stage-col" style={{ background: effSurface, borderColor: effBorder }}>
                  {previewSvgUrl && <img className="tpl-stage-col-svg" src={previewSvgUrl} alt="侧栏装饰" />}
                  <div className="tpl-stage-col-badge" style={{ color: effFg }}>
                    <div style={{ fontSize: 13, fontWeight: 600 }}>{diy.badgeCode || '01 M'}</div>
                    <div style={{ fontSize: 12, opacity: 0.72 }}>{diy.badgeLabel || 'MUSE'}</div>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div className="diy-field">
              <span className="diy-field-label">侧栏装饰样式</span>
              <div className="diy-seg-group" role="radiogroup" aria-label="侧栏装饰样式">
                {DECOR_STYLES.map((st) => (
                  <button
                    key={st.id}
                    type="button"
                    className={`diy-seg-btn${styleId === st.id ? ' active' : ''}`}
                    onClick={() => patchDiyDraft({ chatColumnStyle: st.id })}
                  >
                    {st.label}
                  </button>
                ))}
              </div>
            </div>

            <div className="diy-grid-2">
              <div className="diy-field">
                <label className="diy-field-label" htmlFor="tplBadgeCode">
                  <span>角标代号</span>
                </label>
                <input
                  id="tplBadgeCode"
                  type="text"
                  className="diy-input"
                  maxLength={12}
                  value={diy.badgeCode || ''}
                  placeholder="01 M"
                  onChange={(e) => patchDiyDraft({ badgeCode: e.target.value })}
                />
              </div>
              <div className="diy-field">
                <label className="diy-field-label" htmlFor="tplBadgeLabel">
                  <span>角标副标</span>
                </label>
                <input
                  id="tplBadgeLabel"
                  type="text"
                  className="diy-input"
                  maxLength={20}
                  value={diy.badgeLabel || ''}
                  placeholder="MUSE"
                  onChange={(e) => patchDiyDraft({ badgeLabel: e.target.value })}
                />
              </div>
            </div>

            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
              <label className="diy-check-label">
                <input
                  type="checkbox"
                  checked={Boolean(diy.homeChatSplit)}
                  onChange={(e) => patchDiyDraft({ homeChatSplit: e.target.checked })}
                />
                <span>主页 / 对话背景分离</span>
              </label>
              <UiButton variant="outline" size="sm" loading={extracting} onClick={() => void handleExtractPalette()}>
                {!extracting && <Sparkles size={13} strokeWidth={1.9} />}
                <span>按图配色</span>
              </UiButton>
            </div>

            <div className="diy-actions-row">
              <UiButton variant="primary" size="sm" loading={busyApply} onClick={() => void handleApplyTemplate()}>
                写入 Antigravity 预设
              </UiButton>
              <UiButton variant="outline" size="sm" onClick={handleExportAgTheme}>
                <Download size={13} strokeWidth={1.9} />
                <span>导出 .agtheme</span>
              </UiButton>
              <UiButton
                variant="ghost"
                size="sm"
                onClick={() => {
                  if (state?.workshopUrl) {
                    openExternalUrl(state.workshopUrl);
                  } else {
                    setAppearanceView('themes');
                  }
                }}
              >
                <ExternalLink size={13} strokeWidth={1.9} />
                <span>线上工坊</span>
              </UiButton>
            </div>
          </div>
        </div>
      </section>
    </div>
  );
}
