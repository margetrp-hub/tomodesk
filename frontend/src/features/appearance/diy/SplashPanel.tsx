import React, { useEffect, useRef, useState } from 'react';
import { ChevronDown, ChevronUp, Eye, Film, FolderOpen, Play, Trash2, Upload } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { apiGet, apiPost, authedUrl } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import { type SplashVideoItem, useSkinsStudio } from './diyStore';
import './DiyPanels.css';

const SPLASH_PRESETS = [
  { id: 'minimal-fade', label: '极简呼吸', desc: '柔和淡入淡出' },
  { id: 'arcade-squad', label: '六人选角', desc: '角色轮换登场' },
  { id: 'aurora-pulse', label: '极光星轨', desc: '渐变脉冲光环' },
  { id: 'frost-gold-crest', label: '黑金徽章', desc: '暖金线条徽标' },
  { id: 'cyber-terminal', label: '代码矩阵', desc: '终端字符流' },
  { id: 'custom', label: '自定义媒体', desc: '本地图片或短视频' },
];

const CLI_BANNER_OPTIONS = [
  { value: 'none', label: '关闭横幅' },
  { value: 'minimal', label: '极简徽标' },
  { value: 'arcade', label: '六人天团' },
  { value: 'cyber', label: '代码矩阵' },
  { value: 'crest', label: '黑金流光' },
];

export function SplashPanel() {
  const { state, pushToast, appendLog } = useApp();
  const defaultSplashTitle = `${(state?.brand?.cliName || 'tomo').toUpperCase()} STUDIO`;
  const {
    skinsState,
    diy,
    selectedTargets,
    patchDiyDraft,
    saveDiyScopes,
    restoreScopes,
    readFileAsBase64,
  } = useSkinsStudio();

  const fileInputRef = useRef<HTMLInputElement>(null);
  const [dragOver, setDragOver] = useState(false);
  const [busy, setBusy] = useState(false);
  const [presetsOpen, setPresetsOpen] = useState(false);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [mediaPreviewUrl, setMediaPreviewUrl] = useState('');
  const [mediaFileName, setMediaFileName] = useState('');
  const [localVideos, setLocalVideos] = useState<SplashVideoItem[]>([]);
  const [localVideosDir, setLocalVideosDir] = useState('');

  useEffect(() => {
    let alive = true;
    void apiGet<{ ok?: boolean; dir?: string; videos?: SplashVideoItem[] }>('/api/skins/splash-videos')
      .then((res) => {
        if (!alive) return;
        setLocalVideos(Array.isArray(res?.videos) ? res.videos : []);
        setLocalVideosDir(res?.dir || '');
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);

  const heroes = skinsState?.squadHeroes ?? [];

  const resolvedPreview = (() => {
    if (mediaPreviewUrl) return mediaPreviewUrl;
    if (diy.splashMediaDataUrl) return diy.splashMediaDataUrl;
    if (diy.splashVideoFile) {
      return authedUrl(`/api/skins/splash-video?name=${encodeURIComponent(diy.splashVideoFile)}`);
    }
    if (diy.splashMediaUrl) {
      if (diy.splashMediaUrl.startsWith('http://') || diy.splashMediaUrl.startsWith('https://')) {
        return diy.splashMediaUrl;
      }
      if (diy.splashMediaUrl.startsWith('/api/')) {
        return authedUrl(diy.splashMediaUrl);
      }
      return authedUrl('/api/skins/wallpaper-preview?id=uploaded-splash');
    }
    return '';
  })();

  const isVideoPreview =
    Boolean(diy.splashVideoFile) ||
    /\/api\/skins\/splash-video/i.test(resolvedPreview) ||
    /\.(mp4|webm)(\?|$)/i.test(resolvedPreview) ||
    /^data:video\//i.test(resolvedPreview);

  const formatVideoLabel = (fileName: string) =>
    fileName
      .replace(/\.(mp4|webm)$/i, '')
      .replace(/_1080p$/i, '')
      .replace(/^hajimi_/i, '哈吉米 · ')
      .replace(/^cmei_/i, 'C 妹 · ')
      .replace(/^gmei_/i, 'G 妹 · ')
      .replace(/^dafeiyu_/i, '大肥鱼 · ')
      .replace(/^doubao_/i, '豆包 · ')
      .replace(/^kmei_/i, 'K 妹 · ')
      .replace(/^honghou_/i, '红后 · ')
      .replace(/_/g, ' ');

  const handleSelectLocalVideo = (v: SplashVideoItem) => {
    const src = authedUrl(v.url);
    setMediaPreviewUrl(src);
    setMediaFileName(v.name);
    patchDiyDraft({
      splashEnabled: true,
      splashPreset: 'custom',
      splashVideoFile: v.name,
      splashMediaUrl: v.url,
      splashMediaDataUrl: '',
    });
    pushToast({ text: `已选中开屏视频「${formatVideoLabel(v.name)}」，点击应用即可生效`, tone: 'ok' });
  };

  const handleUploadSplash = async (file: File) => {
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
        kind: 'splash',
        fileName: file.name,
        dataBase64,
      });
      if (!res.ok) throw new Error(res.error || '上传开屏媒体失败');
      setMediaPreviewUrl(res.previewUrl ? authedUrl(res.previewUrl) : dataBase64);
      setMediaFileName(res.fileName || file.name);
      patchDiyDraft({
        splashEnabled: true,
        splashPreset: 'custom',
        splashMediaUrl: res.path || '',
        splashMediaDataUrl: '',
      });
      pushToast({ text: `已上传启动媒体 ${res.fileName || file.name}`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handlePickSplashFile = async () => {
    try {
      const res = await apiPost<{
        ok?: boolean;
        cancelled?: boolean;
        path?: string;
        previewUrl?: string;
        error?: string;
      }>('/api/skins/pick-file', { kind: 'splash' });
      if (res.cancelled) return;
      if (!res.ok || !res.path) throw new Error(res.error || '未能选择文件');
      setMediaPreviewUrl(res.previewUrl ? authedUrl(res.previewUrl) : authedUrl(`/api/skins/wallpaper-preview?id=splash&t=${Date.now()}`));
      setMediaFileName(res.path.split(/[\\/]/).pop() || '已选开屏媒体');
      patchDiyDraft({
        splashEnabled: true,
        splashPreset: 'custom',
        splashMediaUrl: res.path,
        splashMediaDataUrl: '',
      });
      pushToast({ text: '已载入本地启动媒体', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const handleApplySplash = async () => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    setBusy(true);
    try {
      const res = await saveDiyScopes({ scopes: ['splash'], applyNow: true });
      const count = res.applied?.length ?? 0;
      appendLog(`启动动画已同步到 ${count} 个客户端`, 'ok');
      pushToast({ text: `启动动画已应用到 ${count} 个客户端`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleClearSplash = async () => {
    if (selectedTargets.length === 0) {
      pushToast({ text: '请先在顶部勾选至少 1 个目标客户端', tone: 'warn' });
      return;
    }
    const prevDiy = { ...diy };
    const prevTargets = [...selectedTargets];
    setBusy(true);
    try {
      setMediaPreviewUrl('');
      setMediaFileName('');
      patchDiyDraft({
        splashEnabled: false,
        splashMediaUrl: '',
        splashMediaDataUrl: '',
        cliBannerEnabled: false,
        cliBannerStyle: 'none',
      });
      await restoreScopes(['splash'], prevTargets);
      pushToast({
        text: '已清除所选客户端的启动动画',
        tone: 'ok',
        durationMs: 5000,
        undoLabel: '撤销',
        onUndo: async () => {
          await saveDiyScopes({
            diyPatch: prevDiy,
            scopes: ['splash'],
            applyNow: true,
            targetsOverride: prevTargets,
          });
          pushToast({ text: '已恢复启动动画配置', tone: 'ok' });
        },
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const toggleRosterHero = (heroId: string) => {
    const cur = diy.splashRoster ?? [];
    const next = cur.includes(heroId) ? cur.filter((x) => x !== heroId) : [...cur, heroId];
    if (next.length === 0) return;
    patchDiyDraft({ splashRoster: next });
  };

  return (
    <div className="diy-panel">
      <section className="diy-section">
        <div className="diy-section-hd">
          <div className="diy-section-title">
            <Play size={15} strokeWidth={1.9} />
            <span>启动动画</span>
            {diy.splashEnabled && <UiBadge variant="dot" tone="success">已启用</UiBadge>}
          </div>
          <div className="diy-actions-row">
            <UiButton variant="outline" size="sm" onClick={() => void handlePickSplashFile()}>
              <FolderOpen size={13} strokeWidth={1.9} />
              <span>本地选文件</span>
            </UiButton>
            <UiButton variant="outline" size="sm" onClick={() => setPreviewOpen(true)}>
              <Eye size={13} strokeWidth={1.9} />
              <span>预览</span>
            </UiButton>
            <UiButton variant="outline" size="sm" loading={busy} onClick={() => void handleClearSplash()}>
              <Trash2 size={13} strokeWidth={1.9} />
              <span>清除</span>
            </UiButton>
          </div>
        </div>

        <div className="diy-upload-grid">
          <div
            className={`diy-dropzone${dragOver ? ' is-dragover' : ''}`}
            role="button"
            tabIndex={0}
            aria-label="拖拽或点击上传自定义启动媒体"
            onClick={() => fileInputRef.current?.click()}
            onKeyDown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault();
                fileInputRef.current?.click();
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
              if (file) void handleUploadSplash(file);
            }}
          >
            <input
              ref={fileInputRef}
              type="file"
              accept="image/*,video/mp4,video/webm"
              style={{ display: 'none' }}
              onChange={(e) => {
                const file = e.target.files?.[0];
                if (file) void handleUploadSplash(file);
                e.target.value = '';
              }}
            />
            {resolvedPreview ? (
              <>
                {isVideoPreview ? (
                  <video className="diy-drop-preview" src={resolvedPreview} autoPlay loop muted playsInline />
                ) : (
                  <img className="diy-drop-preview" src={resolvedPreview} alt="启动媒体预览" />
                )}
                <div className="diy-drop-overlay">
                  <span style={{ fontSize: 12, fontWeight: 550 }}>
                    {mediaFileName || '自定义启动媒体'}
                  </span>
                  <button
                    type="button"
                    className="ctp-quick-btn"
                    onClick={(e) => {
                      e.stopPropagation();
                      setMediaPreviewUrl('');
                      setMediaFileName('');
                      patchDiyDraft({ splashMediaUrl: '', splashMediaDataUrl: '', splashPreset: 'minimal-fade' });
                    }}
                  >
                    清除媒体
                  </button>
                </div>
              </>
            ) : (
              <div className="diy-drop-empty">
                <span className="diy-drop-icon">
                  <Upload size={16} strokeWidth={1.9} />
                </span>
                <span style={{ fontSize: 13, fontWeight: 580, color: 'var(--ui-text)' }}>
                  拖拽图片 / GIF / MP4 / WebM，或点击上传
                </span>
                <span style={{ fontSize: 12, color: 'var(--ui-muted)' }}>
                  图片 ≤ 12 MB · 视频 ≤ 24 MB
                </span>
              </div>
            )}
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 10, justifyContent: 'space-between' }}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 14 }}>
                <label className="diy-check-label">
                  <input
                    type="checkbox"
                    checked={Boolean(diy.splashEnabled)}
                    onChange={(e) => patchDiyDraft({ splashEnabled: e.target.checked })}
                  />
                  <span>启用启动动画</span>
                </label>
                <label className="diy-check-label">
                  <input
                    type="checkbox"
                    checked={Boolean(diy.cliBannerEnabled)}
                    onChange={(e) => patchDiyDraft({ cliBannerEnabled: e.target.checked })}
                  />
                  <span>终端启动横幅</span>
                </label>
              </div>

              <div className="diy-field">
                <label className="diy-field-label" htmlFor="splashTitleInp">
                  <span>开屏标语</span>
                </label>
                <input
                  id="splashTitleInp"
                  type="text"
                  className="diy-input"
                  maxLength={36}
                  value={diy.splashTitle || ''}
                  placeholder={defaultSplashTitle}
                  onChange={(e) => patchDiyDraft({ splashTitle: e.target.value })}
                />
              </div>

              <div className="diy-field">
                <span className="diy-field-label">
                  <span>展示时长</span>
                  <span className="diy-field-meta">{((diy.splashDurationMs ?? 1600) / 1000).toFixed(1)} s</span>
                </span>
                <input
                  type="range"
                  className="diy-range"
                  min={800}
                  max={4500}
                  step={100}
                  value={diy.splashDurationMs ?? 1600}
                  onChange={(e) => patchDiyDraft({ splashDurationMs: Number(e.target.value) })}
                />
              </div>
            </div>

            <UiButton variant="primary" size="sm" loading={busy} onClick={() => void handleApplySplash()}>
              仅应用启动动画到所选端
            </UiButton>
          </div>
        </div>
      </section>

      {localVideos.length > 0 && (
        <section className="diy-section">
          <div className="diy-section-hd">
            <div className="diy-section-title">
              <Film size={15} strokeWidth={1.9} />
              <span>本机 1080p 开屏剧场库</span>
              <UiBadge variant="quiet" tone="info">{localVideos.length} 部视频</UiBadge>
            </div>
            {localVideosDir && (
              <span className="diy-field-meta" title={localVideosDir}>
                {localVideosDir.split(/[\\/]/).slice(-2).join('/')}
              </span>
            )}
          </div>
          <div className="diy-hero-grid">
            {localVideos.map((v) => {
              const active = diy.splashVideoFile === v.name || mediaFileName === v.name;
              const mb = (v.sizeBytes / (1024 * 1024)).toFixed(1);
              return (
                <button
                  key={v.name}
                  type="button"
                  className={`diy-hero-card${active ? ' is-active' : ''}`}
                  onClick={() => handleSelectLocalVideo(v)}
                >
                  <span className="diy-hero-avatar" style={{ background: 'var(--ui-soft)', color: 'var(--ui-text)' }}>
                    <Play size={13} strokeWidth={2} />
                  </span>
                  <div style={{ minWidth: 0, textAlign: 'left' }}>
                    <div style={{ fontSize: 12.5, fontWeight: 580, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {formatVideoLabel(v.name)}
                    </div>
                    <div style={{ fontSize: 11.5, color: 'var(--ui-muted)' }}>
                      1080p MP4 · {mb} MB
                    </div>
                  </div>
                </button>
              );
            })}
          </div>
        </section>
      )}

      <div className="diy-disclosure">
        <button type="button" className="diy-disclosure-sum" onClick={() => setPresetsOpen((v) => !v)}>
          <span>内置动效预设与角色轮换</span>
          {presetsOpen ? <ChevronUp size={15} /> : <ChevronDown size={15} />}
        </button>
        {presetsOpen && (
          <div className="diy-disclosure-body">
            <div className="diy-grid-2">
              <div className="diy-field">
                <label className="diy-field-label" htmlFor="splashPresetSel">
                  <span>开屏动效风格</span>
                </label>
                <select
                  id="splashPresetSel"
                  className="diy-select"
                  value={diy.splashPreset || 'minimal-fade'}
                  onChange={(e) => patchDiyDraft({ splashPreset: e.target.value, splashEnabled: true })}
                >
                  {SPLASH_PRESETS.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.label} · {p.desc}
                    </option>
                  ))}
                </select>
              </div>

              <div className="diy-field">
                <label className="diy-field-label" htmlFor="cliBannerStyleSel">
                  <span>终端横幅样式</span>
                </label>
                <select
                  id="cliBannerStyleSel"
                  className="diy-select"
                  value={diy.cliBannerStyle || 'none'}
                  onChange={(e) =>
                    patchDiyDraft({
                      cliBannerStyle: e.target.value,
                      cliBannerEnabled: e.target.value !== 'none',
                    })
                  }
                >
                  {CLI_BANNER_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            {heroes.length > 0 && (
              <>
                <div className="diy-field">
                  <span className="diy-field-label">开屏登场角色</span>
                  <div className="diy-hero-grid">
                    <button
                      type="button"
                      className={`diy-hero-card${(diy.splashHero || 'auto') === 'auto' ? ' is-active' : ''}`}
                      onClick={() => patchDiyDraft({ splashHero: 'auto' })}
                    >
                      <span className="diy-hero-avatar" style={{ background: 'var(--ui-accent)' }}>
                        轮
                      </span>
                      <div style={{ minWidth: 0 }}>
                        <div style={{ fontSize: 13, fontWeight: 580 }}>随机轮换</div>
                        <div style={{ fontSize: 12, color: 'var(--ui-muted)' }}>按下方阵容切换</div>
                      </div>
                    </button>
                    {heroes.map((h) => (
                      <button
                        key={h.id}
                        type="button"
                        className={`diy-hero-card${diy.splashHero === h.id ? ' is-active' : ''}`}
                        onClick={() => patchDiyDraft({ splashHero: h.id })}
                      >
                        <span className="diy-hero-avatar" style={{ background: h.accent }}>
                          {h.code}
                        </span>
                        <div style={{ minWidth: 0 }}>
                          <div style={{ fontSize: 13, fontWeight: 580 }}>{h.name}</div>
                          <div style={{ fontSize: 12, color: 'var(--ui-muted)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                            {h.roleTitle}
                          </div>
                        </div>
                      </button>
                    ))}
                  </div>
                </div>

                <div className="diy-field">
                  <span className="diy-field-label">参与轮换阵容</span>
                  <div className="diy-mod-chips">
                    {heroes.map((h) => {
                      const checked = (diy.splashRoster ?? []).includes(h.id);
                      return (
                        <label key={h.id} className={`diy-mod-chip${checked ? ' is-checked' : ''}`}>
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() => toggleRosterHero(h.id)}
                          />
                          <span>{h.name}</span>
                        </label>
                      );
                    })}
                  </div>
                </div>
              </>
            )}
          </div>
        )}
      </div>

      {previewOpen && (
        <div
          className="diy-splash-preview-backdrop"
          role="dialog"
          aria-modal="true"
          aria-label="启动动画预览"
          onClick={() => setPreviewOpen(false)}
        >
          {resolvedPreview ? (
            isVideoPreview ? (
              <video
                src={resolvedPreview}
                autoPlay
                loop
                muted
                playsInline
                className="diy-splash-preview-media"
              />
            ) : (
              <img
                src={resolvedPreview}
                alt="开屏预览"
                className="diy-splash-preview-media"
              />
            )
          ) : (
            <div style={{ fontSize: 28, fontWeight: 600, letterSpacing: '0.08em' }}>
              {diy.splashTitle || defaultSplashTitle}
            </div>
          )}
          <div style={{ fontSize: 13, color: 'var(--ui-muted)' }}>
            {diy.splashTitle || defaultSplashTitle} · {((diy.splashDurationMs ?? 1600) / 1000).toFixed(1)}s · 点击任意处关闭预览
          </div>
        </div>
      )}
    </div>
  );
}
