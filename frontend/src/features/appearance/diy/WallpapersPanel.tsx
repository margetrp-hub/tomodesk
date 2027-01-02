import React, { useRef, useState } from 'react';
import { ChevronDown, ChevronUp, Copy, FolderOpen, Image, Sparkles, Trash2, Upload } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { apiPost, authedUrl } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import {
  type ExtractedPaletteResp,
  getInstalledWallpaperIdSet,
  useSkinsStudio,
} from './diyStore';
import './DiyPanels.css';

export function WallpapersPanel() {
  const { pushToast, appendLog, applyLiveWallpaper, openDiyItem } = useApp();
  const {
    skinsState,
    diy,
    selectedTargets,
    patchDiyDraft,
    saveDiyScopes,
    restoreScopes,
    readFileAsBase64,
  } = useSkinsStudio();

  const mainFileRef = useRef<HTMLInputElement>(null);
  const chatFileRef = useRef<HTMLInputElement>(null);

  const [dragOver, setDragOver] = useState(false);
  const [busy, setBusy] = useState(false);
  const [extracting, setExtracting] = useState(false);
  const [tuningOpen, setTuningOpen] = useState(false);
  const [presetsOpen, setPresetsOpen] = useState(false);
  const [mainPreviewSrc, setMainPreviewSrc] = useState<string>('');
  const [chatPreviewSrc, setChatPreviewSrc] = useState<string>('');
  const [mainFileName, setMainFileName] = useState<string>('');
  const [chatFileName, setChatFileName] = useState<string>('');

  const installedWPSet = getInstalledWallpaperIdSet(skinsState);
  const wallpapers = (skinsState?.wallpapers ?? []).filter((w) => installedWPSet.has(w.id));

  const resolvedMainPreview = (() => {
    if (mainPreviewSrc) return mainPreviewSrc;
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
  })();

  const resolvedChatPreview = (() => {
    if (chatPreviewSrc) return chatPreviewSrc;
    if (diy.chatWallpaperUrl) {
      if (diy.chatWallpaperUrl.startsWith('http://') || diy.chatWallpaperUrl.startsWith('https://')) {
        return diy.chatWallpaperUrl;
      }
      return authedUrl('/api/skins/wallpaper-preview?id=uploaded-chat-wallpaper');
    }
    return '';
  })();

  const handleUploadFile = async (file: File, kind: 'wallpaper' | 'chat-wallpaper') => {
    setBusy(true);
    try {
      const dataBase64 = await readFileAsBase64(file);
      const res = await apiPost<{
        ok?: boolean;
        path?: string;
        fileName?: string;
        previewUrl?: string;
        error?: string;
      }>('/api/skins/upload-media', {
        kind,
        fileName: file.name,
        dataBase64,
      });
      if (!res.ok) throw new Error(res.error || '上传失败');
      const nextPreview = res.previewUrl ? authedUrl(res.previewUrl) : dataBase64;
      if (kind === 'wallpaper') {
        setMainPreviewSrc(nextPreview);
        setMainFileName(res.fileName || file.name);
        patchDiyDraft({ wallpaperUrl: res.path || '', wallpaperPreset: 'custom' });
      } else {
        setChatPreviewSrc(nextPreview);
        setChatFileName(res.fileName || file.name);
        patchDiyDraft({ chatWallpaperUrl: res.path || '', homeChatSplit: true });
      }
      pushToast({ text: `已上传 ${res.fileName || file.name}`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleNativePick = async () => {
    try {
      const res = await apiPost<{
        ok?: boolean;
        cancelled?: boolean;
        path?: string;
        previewUrl?: string;
        error?: string;
      }>('/api/skins/pick-file', { kind: 'wallpaper' });
      if (res.cancelled) return;
      if (!res.ok || !res.path) throw new Error(res.error || '未能选择文件');
      setMainPreviewSrc(res.previewUrl ? authedUrl(res.previewUrl) : authedUrl(`/api/skins/wallpaper-preview?id=wallpaper&t=${Date.now()}`));
      setMainFileName(res.path.split(/[\\/]/).pop() || '已选本地图片');
      patchDiyDraft({ wallpaperUrl: res.path, wallpaperPreset: 'custom' });
      pushToast({ text: '已载入本地图片', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const handleApplyWallpaper = async (overridePreset?: string) => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    setBusy(true);
    try {
      const patch = overridePreset
        ? { wallpaperPreset: overridePreset, wallpaperUrl: '' }
        : undefined;
      const nextPreviewUrl = overridePreset
        ? authedUrl(`/api/skins/wallpaper-preview?id=${encodeURIComponent(overridePreset)}`)
        : resolvedMainPreview;
      if (overridePreset) {
        setMainPreviewSrc(nextPreviewUrl);
        setMainFileName(overridePreset);
        patchDiyDraft({ wallpaperPreset: overridePreset, wallpaperUrl: '' });
      }
      const res = await saveDiyScopes({
        diyPatch: patch,
        scopes: ['wallpaper'],
        applyNow: true,
      });
      if (nextPreviewUrl) {
        applyLiveWallpaper({
          src: nextPreviewUrl,
          opacity: diy.bgOpacity ?? 82,
          fit: diy.wallpaperFit || 'cover',
          label: overridePreset || mainFileName || '自定义壁纸',
        });
      }
      const count = res.applied?.length ?? 0;
      appendLog(`壁纸已同步到 ${count} 个客户端（助手已即时铺底）`, 'ok');
      pushToast({ text: `壁纸已生效（助手即时铺底，同步 ${count} 个客户端）`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleClearWallpaper = async () => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    const prevDiy = { ...diy };
    const prevTargets = [...selectedTargets];
    const prevWpSrc = resolvedMainPreview;
    setBusy(true);
    try {
      setMainPreviewSrc('');
      setChatPreviewSrc('');
      setMainFileName('');
      setChatFileName('');
      applyLiveWallpaper(null);
      patchDiyDraft({ wallpaperUrl: '', chatWallpaperUrl: '', wallpaperPreset: '' });
      await restoreScopes(['wallpaper'], prevTargets);
      pushToast({
        text: '已清除助手及所选客户端的自定义背景',
        tone: 'ok',
        durationMs: 5000,
        undoLabel: '撤销',
        onUndo: async () => {
          await saveDiyScopes({
            diyPatch: prevDiy,
            scopes: ['wallpaper'],
            applyNow: true,
            targetsOverride: prevTargets,
          });
          if (prevWpSrc) {
            applyLiveWallpaper({
              src: prevWpSrc,
              opacity: prevDiy.bgOpacity ?? 82,
              fit: prevDiy.wallpaperFit || 'cover',
            });
          }
          pushToast({ text: '已恢复刚才的壁纸设置', tone: 'ok' });
        },
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleExtractPalette = async () => {
    setExtracting(true);
    try {
      const res = await apiPost<ExtractedPaletteResp>('/api/skins/template/extract-palette', {
        wallpaperUrl: diy.wallpaperUrl,
        presetId: diy.wallpaperPreset && diy.wallpaperPreset !== 'custom' ? diy.wallpaperPreset : '',
        packId: diy.packId || '',
      });
      if (!res.ok) throw new Error('未能从当前壁纸提取色板');
      patchDiyDraft({
        accentOverride: res.accent || diy.accentOverride,
        palette: res.palette,
      });
      pushToast({
        text: `已按当前壁纸提取护眼主色 ${res.accent || ''}`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setExtracting(false);
    }
  };

  const handleCopyCherryCss = async () => {
    const snippet = skinsState?.cherryCssSnippet || '';
    if (!snippet) {
      pushToast({ text: '尚未生成 Cherry Studio CSS，请先应用壁纸或配色', tone: 'warn' });
      return;
    }
    try {
      await navigator.clipboard.writeText(snippet);
      pushToast({ text: '已复制 Cherry Studio CSS 片段', tone: 'ok' });
    } catch {
      pushToast({ text: '复制失败，请检查剪贴板权限', tone: 'err' });
    }
  };

  return (
    <div className="diy-panel">
      <section className="diy-section">
        <div className="diy-section-hd">
          <div className="diy-section-title">
            <Image size={15} strokeWidth={1.9} />
            <span>自定义壁纸</span>
            {skinsState?.activeWallpaperId && <UiBadge variant="dot" tone="success">已生效</UiBadge>}
          </div>
          <div className="diy-actions-row">
            <UiButton variant="outline" size="sm" onClick={() => void handleNativePick()}>
              <FolderOpen size={13} strokeWidth={1.9} />
              <span>从本地选图</span>
            </UiButton>
            <UiButton variant="outline" size="sm" loading={busy} onClick={() => void handleClearWallpaper()}>
              <Trash2 size={13} strokeWidth={1.9} />
              <span>清除背景</span>
            </UiButton>
          </div>
        </div>

        <div className="diy-upload-grid">
          <div
            className={`diy-dropzone${dragOver ? ' is-dragover' : ''}`}
            role="button"
            tabIndex={0}
            aria-label="拖拽或点击上传主壁纸图片"
            onClick={() => mainFileRef.current?.click()}
            onKeyDown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault();
                mainFileRef.current?.click();
              }
            }}
            onDragOver={(e) => {
              e.preventDefault();
              setDragOver(true);
            }}
            onDragLeave={() => setDragOver(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragOver(false);
              const file = e.dataTransfer.files?.[0];
              if (file) void handleUploadFile(file, 'wallpaper');
            }}
          >
            <input
              ref={mainFileRef}
              type="file"
              accept="image/png,image/jpeg,image/webp,image/gif"
              style={{ display: 'none' }}
              onChange={(e) => {
                const file = e.target.files?.[0];
                if (file) void handleUploadFile(file, 'wallpaper');
                e.target.value = '';
              }}
            />
            {resolvedMainPreview ? (
              <>
                <img className="diy-drop-preview" src={resolvedMainPreview} alt="主壁纸预览" />
                <div className="diy-drop-overlay">
                  <span style={{ fontSize: 12, fontWeight: 550, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {mainFileName || diy.wallpaperPreset || '自定义主壁纸'}
                  </span>
                  <button
                    type="button"
                    className="ctp-quick-btn"
                    onClick={(e) => {
                      e.stopPropagation();
                      setMainPreviewSrc('');
                      setMainFileName('');
                      patchDiyDraft({ wallpaperUrl: '', wallpaperPreset: '' });
                    }}
                  >
                    移除
                  </button>
                </div>
              </>
            ) : (
              <div className="diy-drop-empty">
                <span className="diy-drop-icon">
                  <Upload size={16} strokeWidth={1.9} />
                </span>
                <span style={{ fontSize: 13, fontWeight: 580, color: 'var(--ui-text)' }}>
                  拖拽图片到这里，或点击上传主壁纸
                </span>
                <span style={{ fontSize: 12, color: 'var(--ui-muted)' }}>
                  PNG / JPG / WebP / GIF（≤ 12 MB）
                </span>
              </div>
            )}
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 10, justifyContent: 'space-between' }}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div className="diy-mini-slot">
                <input
                  ref={chatFileRef}
                  type="file"
                  accept="image/png,image/jpeg,image/webp,image/gif"
                  style={{ display: 'none' }}
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (file) void handleUploadFile(file, 'chat-wallpaper');
                    e.target.value = '';
                  }}
                />
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                  {resolvedChatPreview && (
                    <img className="ui-media-thumb diy-mini-thumb" src={resolvedChatPreview} alt="对话背景预览" />
                  )}
                  <div style={{ minWidth: 0 }}>
                    <div style={{ fontSize: 13, fontWeight: 560 }}>独立对话背景图（仅 Antigravity）</div>
                    <div style={{ fontSize: 12, color: 'var(--ui-muted)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {chatFileName || (diy.chatWallpaperUrl ? '已设置独立对话图' : '留空则对话区自动柔化底纹')}
                    </div>
                  </div>
                </div>
                <div className="diy-actions-row">
                  <UiButton variant="outline" size="sm" onClick={() => chatFileRef.current?.click()}>
                    上传
                  </UiButton>
                  {resolvedChatPreview && (
                    <UiButton
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        setChatPreviewSrc('');
                        setChatFileName('');
                        patchDiyDraft({ chatWallpaperUrl: '' });
                      }}
                    >
                      清空
                    </UiButton>
                  )}
                </div>
              </div>

              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
                <span style={{ fontSize: 12.5, fontWeight: 560 }}>侧栏装饰</span>
                <div className="diy-seg-group" role="radiogroup" aria-label="侧栏装饰选择">
                  <button
                    type="button"
                    className={`diy-seg-btn${(diy.chatColumnStyle || 'none') === 'none' ? ' active' : ''}`}
                    onClick={() => patchDiyDraft({ chatColumnStyle: 'none' })}
                  >
                    无装饰
                  </button>
                  <button
                    type="button"
                    className={`diy-seg-btn${diy.chatColumnStyle === 'orbital' ? ' active' : ''}`}
                    onClick={() => patchDiyDraft({ chatColumnStyle: 'orbital' })}
                  >
                    轻量星轨
                  </button>
                </div>
              </div>

              <div className="diy-field">
                <label className="diy-field-label" htmlFor="wpUrlInput">
                  <span>图片路径或链接</span>
                </label>
                <input
                  id="wpUrlInput"
                  type="text"
                  className="diy-input"
                  value={diy.wallpaperUrl || ''}
                  placeholder="上传后自动填充，或粘贴图片路径 / https://"
                  onChange={(e) => patchDiyDraft({ wallpaperUrl: e.target.value })}
                />
              </div>
            </div>

            <div className="diy-actions-row" style={{ paddingTop: 4 }}>
              <UiButton
                variant="primary"
                size="sm"
                loading={busy}
                style={{ flex: 1 }}
                onClick={() => void handleApplyWallpaper()}
              >
                仅应用壁纸到所选端
              </UiButton>
              <UiButton
                variant="outline"
                size="sm"
                loading={extracting}
                onClick={() => void handleExtractPalette()}
              >
                <Sparkles size={13} strokeWidth={1.9} />
                <span>按图配色</span>
              </UiButton>
            </div>
          </div>
        </div>
      </section>

      <div className="diy-disclosure">
        <button type="button" className="diy-disclosure-sum" onClick={() => setTuningOpen((v) => !v)}>
          <span>铺展方式与毛玻璃微调</span>
          {tuningOpen ? <ChevronUp size={15} /> : <ChevronDown size={15} />}
        </button>
        {tuningOpen && (
          <div className="diy-disclosure-body">
            <div className="diy-grid-3">
              <div className="diy-field">
                <span className="diy-field-label">铺展方式</span>
                <div className="diy-seg-group">
                  {[
                    { id: 'cover', label: '铺满' },
                    { id: 'contain', label: '居中' },
                    { id: 'bottom-right', label: '右下角' },
                  ].map((opt) => (
                    <button
                      key={opt.id}
                      type="button"
                      className={`diy-seg-btn${(diy.wallpaperFit || 'cover') === opt.id ? ' active' : ''}`}
                      onClick={() => patchDiyDraft({ wallpaperFit: opt.id })}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
              </div>

              <div className="diy-field">
                <span className="diy-field-label">
                  <span>毛玻璃模糊</span>
                  <span className="diy-field-meta">{diy.glassBlur ?? 12} px</span>
                </span>
                <input
                  type="range"
                  className="diy-range"
                  min={0}
                  max={24}
                  step={2}
                  value={diy.glassBlur ?? 12}
                  onChange={(e) => patchDiyDraft({ glassBlur: Number(e.target.value) })}
                />
              </div>

              <div className="diy-field">
                <span className="diy-field-label">
                  <span>背景不透明度</span>
                  <span className="diy-field-meta">{diy.bgOpacity ?? 100}%</span>
                </span>
                <input
                  type="range"
                  className="diy-range"
                  min={50}
                  max={100}
                  step={2}
                  value={diy.bgOpacity ?? 100}
                  onChange={(e) => patchDiyDraft({ bgOpacity: Number(e.target.value) })}
                />
              </div>
            </div>

            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
              <label className="diy-check-label">
                <input
                  type="checkbox"
                  checked={Boolean(diy.windowAcrylic)}
                  onChange={(e) => patchDiyDraft({ windowAcrylic: e.target.checked })}
                />
                <span>启用窗口亚克力 / 半透毛玻璃层</span>
              </label>
              <UiButton variant="outline" size="sm" onClick={() => void handleCopyCherryCss()}>
                <Copy size={13} strokeWidth={1.9} />
                <span>复制 Cherry Studio CSS</span>
              </UiButton>
            </div>
          </div>
        )}
      </div>

      <div className="diy-disclosure">
        <button type="button" className="diy-disclosure-sum" onClick={() => setPresetsOpen((v) => !v)}>
          <span>已安装壁纸 ({wallpapers.length})</span>
          {presetsOpen ? <ChevronUp size={15} /> : <ChevronDown size={15} />}
        </button>
        {presetsOpen && (
          <div className="diy-disclosure-body">
            <div className="diy-wp-grid">
              {wallpapers.map((wp) => {
                const isActive = skinsState?.activeWallpaperId === wp.id || diy.wallpaperPreset === wp.id;
                return (
                  <div key={wp.id} className={`diy-wp-card${isActive ? ' is-active' : ''}`}>
                    <img
                      className="ui-media-thumb diy-wp-thumb"
                      src={authedUrl(wp.previewUrl)}
                      alt={wp.name}
                      loading="lazy"
                    />
                    <div className="diy-wp-meta">
                      <span className="diy-wp-name" title={wp.subtitle || wp.name}>
                        {wp.name}
                      </span>
                      <UiButton
                        variant={isActive ? 'secondary' : 'outline'}
                        size="sm"
                        disabled={busy}
                        onClick={() => void handleApplyWallpaper(wp.id)}
                      >
                        {isActive ? '使用中' : '应用'}
                      </UiButton>
                    </div>
                  </div>
                );
              })}
            </div>
            <div style={{ marginTop: 10, display: 'flex', justifyContent: 'flex-end' }}>
              <UiButton
                variant="outline"
                size="sm"
                onClick={() => {
                  openDiyItem('workshop');
                  window.dispatchEvent(new CustomEvent('ohlao:open-workshop', { detail: { category: 'wallpaper' } }));
                }}
              >
                去创意工坊下载更多壁纸
              </UiButton>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
