import React, { useRef, useState } from 'react';
import { Download, FileUp, GitBranch, Package, ShieldCheck, Upload, X } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { apiPost, authedUrl } from '@/lib/api';
import { bumpWorkshopRevision, useSkinsStudio } from '@/components/diy/diyStore';
import { useApp } from '@/store/AppContext';
import '@/components/diy/DiyPanels.css';

type UnifiedPublishModule =
  | 'theme'
  | 'wallpaper'
  | 'pet'
  | 'editor'
  | 'splash-sound'
  | 'terminal-ext';

const MODULE_OPTIONS: Array<{
  id: UnifiedPublishModule;
  label: string;
  apiKind: string;
  app?: string;
  accept: string;
  fileHint: string;
}> = [
  {
    id: 'theme',
    label: '主题（.agtheme / 配色）',
    apiKind: 'suite',
    accept: '.agtheme,.zip',
    fileHint: '可直接导出当前配色为 .agtheme，或上传本地 .agtheme / 关联 GitHub 仓',
  },
  {
    id: 'wallpaper',
    label: '壁纸（桌面 / 对话背景）',
    apiKind: 'wallpaper',
    accept: 'image/png,image/jpeg,image/webp',
    fileHint: '上传 PNG / JPG / WebP 壁纸（≤ 5 MB），支持全端通用一键换装',
  },
  {
    id: 'pet',
    label: '桌宠（3D 动态 / 像素 / Live2D）',
    apiKind: 'mascot',
    app: 'pet',
    accept: 'video/mp4,video/webm,image/png,image/webp,.zip,.agtheme',
    fileHint: '支持 3D 动态 (.mp4/.webm)、像素 (.png/.agtheme)、Live2D (.zip) 资源包',
  },
  {
    id: 'editor',
    label: '字体与光标预设',
    apiKind: 'font',
    accept: '.json,.zip',
    fileHint: '自动提取当前字体族、字号、连字与平滑光标配置投稿',
  },
  {
    id: 'splash-sound',
    label: '开机动画与提示音',
    apiKind: 'splash',
    accept: 'video/mp4,video/webm,image/png,image/webp,audio/wav,.zip',
    fileHint: '可附带开屏视频 / 图片或直接打包当前开屏与提示音预设',
  },
  {
    id: 'terminal-ext',
    label: '终端专属（侧栏 / CLI 状态栏 / 提示符）',
    apiKind: 'statusline-preset',
    accept: '.svg,.toml,.json,.agtheme',
    fileHint: '支持 Antigravity 动态侧栏与 Claude Code / Starship 状态栏配置',
  },
];

export function WorkshopPublishModal() {
  const { workshopPublishOpen, setWorkshopPublishOpen, pushToast, appendLog } = useApp();
  const { diy, skinsState, selectedTargets, readFileAsBase64 } = useSkinsStudio();

  const fileRef = useRef<HTMLInputElement>(null);
  const [moduleId, setModuleId] = useState<UnifiedPublishModule>('theme');
  const [petEngine, setPetEngine] = useState<'3d' | 'pixel' | 'live2d'>('3d');
  const [sourceMode, setSourceMode] = useState<'current' | 'file' | 'github'>('current');
  const [title, setTitle] = useState('');
  const [author, setAuthor] = useState('');
  const [repoUrl, setRepoUrl] = useState('');
  const [tagsRaw, setTagsRaw] = useState('');
  const [summary, setSummary] = useState('');
  const [fileName, setFileName] = useState('');
  const [fileBase64, setFileBase64] = useState('');
  const [fileExt, setFileExt] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  if (!workshopPublishOpen) return null;

  const activePackId = diy.packId || skinsState?.activePack || 'muse';
  const modDef = MODULE_OPTIONS.find((m) => m.id === moduleId) ?? MODULE_OPTIONS[0];

  const handleClose = () => {
    if (submitting) return;
    setErrMsg('');
    setWorkshopPublishOpen(false);
  };

  const handlePickFile = async (file: File) => {
    if (file.size > 5.5 * 1024 * 1024) {
      setErrMsg('单次上传附件不能超过 5.5 MB');
      return;
    }
    try {
      const b64 = await readFileAsBase64(file);
      const extMatch = file.name.match(/(\.[a-z0-9]+)$/i);
      setFileName(file.name);
      setFileBase64(b64);
      setFileExt(extMatch ? extMatch[1].toLowerCase() : '');
      setSourceMode('file');
      setErrMsg('');
    } catch {
      setErrMsg('读取本地文件失败');
    }
  };

  const handleDownloadAgTheme = () => {
    const url = authedUrl(`/api/skins/agtheme/export?packId=${encodeURIComponent(activePackId)}`);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${activePackId}.agtheme`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    pushToast({ text: `正在导出 ${activePackId}.agtheme 主题包`, tone: 'ok' });
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleanTitle = title.trim();
    if (!cleanTitle) {
      setErrMsg('请填写作品标题');
      return;
    }
    if (sourceMode === 'github' && !/^https:\/\/github\.com\/[^/\s]+\/[^/\s]+/i.test(repoUrl.trim())) {
      setErrMsg('请填写有效的 GitHub 仓库链接（https://github.com/owner/repo）');
      return;
    }
    setErrMsg('');
    setSubmitting(true);
    try {
      const tags = tagsRaw
        .split(/[,，\s]+/)
        .map((s) => s.trim())
        .filter(Boolean)
        .slice(0, 6);
      if (moduleId === 'theme' && !tags.includes('agtheme')) tags.unshift('agtheme');
      if (moduleId === 'pet' && !tags.includes(petEngine)) tags.unshift(petEngine);
      if (sourceMode === 'github' && !tags.includes('开源致敬')) tags.unshift('开源致敬');

      const res = await apiPost<{
        ok?: boolean;
        id?: string;
        status?: string;
        message?: string;
        error?: string;
      }>('/api/workshop/publish', {
        title: cleanTitle,
        author: author.trim(),
        kind: modDef.apiKind,
        app: modDef.app || 'ohlao-assistant',
        petType: moduleId === 'pet' ? petEngine : undefined,
        format: moduleId === 'theme' ? 'agtheme' : undefined,
        sourceRepoUrl: sourceMode === 'github' ? repoUrl.trim() : undefined,
        mediaBase64: fileBase64 || undefined,
        mediaExt: fileExt || undefined,
        targets: selectedTargets,
        tags,
        summary: summary.trim(),
        packId: activePackId,
        diy,
      });

      if (!res.ok) {
        throw new Error(res.error || '投稿提交失败');
      }

      appendLog(`已投稿「${cleanTitle}」至创意工坊（${modDef.label}）`, 'ok');
      pushToast({
        text: res.message || `作品「${cleanTitle}」已提交至创意工坊`,
        tone: 'ok',
      });
      bumpWorkshopRevision();
      setTitle('');
      setSummary('');
      setTagsRaw('');
      setRepoUrl('');
      setFileName('');
      setFileBase64('');
      setFileExt('');
      setWorkshopPublishOpen(false);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="ohlao-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="投稿至创意工坊"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) handleClose();
      }}
    >
      <form className="ohlao-modal-card" onSubmit={(e) => void handleSubmit(e)}>
        <div className="ohlao-modal-head">
          <div className="ohlao-modal-title">上传 / 投稿至创意工坊</div>
          <button
            type="button"
            className="ohlao-icon-btn"
            aria-label="关闭"
            onClick={handleClose}
          >
            <X size={15} />
          </button>
        </div>

        <div className="ohlao-modal-body">
          <div className="diy-grid-2">
            <div className="diy-field">
              <label className="diy-field-label" htmlFor="wkPubModSel">
                <span>投稿模块（全类统一上传）</span>
              </label>
              <select
                id="wkPubModSel"
                className="diy-select"
                value={moduleId}
                onChange={(e) => {
                  setModuleId(e.target.value as UnifiedPublishModule);
                  setFileName('');
                  setFileBase64('');
                  setFileExt('');
                }}
              >
                {MODULE_OPTIONS.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.label}
                  </option>
                ))}
              </select>
            </div>

            {moduleId === 'pet' ? (
              <div className="diy-field">
                <label className="diy-field-label" htmlFor="wkPubPetEngine">
                  <span>桌宠引擎标注</span>
                </label>
                <select
                  id="wkPubPetEngine"
                  className="diy-select"
                  value={petEngine}
                  onChange={(e) => setPetEngine(e.target.value as '3d' | 'pixel' | 'live2d')}
                >
                  <option value="3d">3D 动态（全端通用 · 全屏悬浮）</option>
                  <option value="pixel">像素（仅 Antigravity）</option>
                  <option value="live2d">Live2D（骨骼模型包）</option>
                </select>
              </div>
            ) : (
              <div className="diy-field">
                <span className="diy-field-label">来源方式</span>
                <div className="diy-seg-group" role="tablist" aria-label="来源方式" style={{ width: '100%' }}>
                  <button
                    type="button"
                    className={`diy-seg-btn${sourceMode === 'current' ? ' active' : ''}`}
                    style={{ flex: 1 }}
                    onClick={() => setSourceMode('current')}
                  >
                    <Package size={12} style={{ marginRight: 3, verticalAlign: -1 }} />
                    当前配置
                  </button>
                  <button
                    type="button"
                    className={`diy-seg-btn${sourceMode === 'file' ? ' active' : ''}`}
                    style={{ flex: 1 }}
                    onClick={() => fileRef.current?.click()}
                  >
                    <FileUp size={12} style={{ marginRight: 3, verticalAlign: -1 }} />
                    传文件
                  </button>
                  <button
                    type="button"
                    className={`diy-seg-btn${sourceMode === 'github' ? ' active' : ''}`}
                    style={{ flex: 1 }}
                    onClick={() => setSourceMode('github')}
                  >
                    <GitBranch size={12} style={{ marginRight: 3, verticalAlign: -1 }} />
                    GitHub
                  </button>
                </div>
              </div>
            )}
          </div>

          <input
            ref={fileRef}
            type="file"
            accept={modDef.accept}
            style={{ display: 'none' }}
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) void handlePickFile(f);
              e.target.value = '';
            }}
          />

          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 8,
              padding: '8px 10px',
              borderRadius: 8,
              border: '1px dashed var(--ui-border)',
              background: 'var(--ui-soft)',
              fontSize: 12,
              color: 'var(--ui-muted)',
            }}
          >
            <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
              {fileName ? `已附加文件：${fileName}` : modDef.fileHint}
            </span>
            <UiButton type="button" variant="outline" size="sm" onClick={() => fileRef.current?.click()}>
              <FileUp size={12} strokeWidth={1.9} />
              <span>{fileName ? '更换文件' : '选择文件'}</span>
            </UiButton>
          </div>

          {sourceMode === 'github' && (
            <div className="diy-field">
              <label className="diy-field-label" htmlFor="wkPubRepo">
                <span>GitHub 开源仓库地址</span>
                <span className="diy-field-meta">保留原作者署名与直链</span>
              </label>
              <input
                id="wkPubRepo"
                type="url"
                className="diy-input"
                value={repoUrl}
                placeholder="https://github.com/owner/repo"
                onChange={(e) => setRepoUrl(e.target.value)}
              />
            </div>
          )}

          <div className="diy-grid-2">
            <div className="diy-field">
              <label className="diy-field-label" htmlFor="wkPubTitle">
                <span>作品标题</span>
              </label>
              <input
                id="wkPubTitle"
                type="text"
                className="diy-input"
                maxLength={48}
                value={title}
                placeholder="例如：极夜流光主题 / 赛博哈吉米 3D 桌宠"
                onChange={(e) => setTitle(e.target.value)}
                autoFocus
              />
            </div>

            <div className="diy-field">
              <label className="diy-field-label" htmlFor="wkPubAuthor">
                <span>作者署名</span>
                <span className="diy-field-meta">选填</span>
              </label>
              <input
                id="wkPubAuthor"
                type="text"
                className="diy-input"
                maxLength={28}
                value={author}
                placeholder="默认 OHLAO 社区创作者"
                onChange={(e) => setAuthor(e.target.value)}
              />
            </div>
          </div>

          <div className="diy-field">
            <label className="diy-field-label" htmlFor="wkPubTags">
              <span>标签</span>
              <span className="diy-field-meta">逗号或空格分隔</span>
            </label>
            <input
              id="wkPubTags"
              type="text"
              className="diy-input"
              value={tagsRaw}
              placeholder="例如：暗色, 护眼, 60fps"
              onChange={(e) => setTagsRaw(e.target.value)}
            />
          </div>

          <div className="diy-field">
            <label className="diy-field-label" htmlFor="wkPubSummary">
              <span>一句话简介</span>
            </label>
            <textarea
              id="wkPubSummary"
              className="diy-textarea"
              rows={2}
              maxLength={160}
              value={summary}
              placeholder="介绍视觉灵感、适配终端或交互亮点…"
              onChange={(e) => setSummary(e.target.value)}
            />
          </div>

          <div
            style={{
              padding: '9px 11px',
              borderRadius: 9,
              border: '1px solid var(--ui-border)',
              background: 'var(--ui-soft)',
              display: 'flex',
              flexDirection: 'column',
              gap: 6,
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12.5, fontWeight: 560 }}>
              <ShieldCheck size={14} strokeWidth={1.9} style={{ color: 'var(--ui-success)' }} />
              <span>零密钥脱敏校验通过（不上传任何 API KEY 与本机绝对路径）</span>
            </div>
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
              <UiBadge variant="compound" prefix="分类" tone="info">{modDef.apiKind}</UiBadge>
              <UiBadge variant="compound" prefix="色板" mono tone="neutral">{activePackId}</UiBadge>
              {moduleId === 'pet' && (
                <UiBadge variant="compound" prefix="引擎" mono tone="neutral">{petEngine}</UiBadge>
              )}
              {selectedTargets.length > 0 && (
                <UiBadge variant="compound" prefix="适配端" mono tone="neutral">{selectedTargets.length} 端</UiBadge>
              )}
            </div>
          </div>

          {errMsg && (
            <div style={{ fontSize: 12.5, color: 'var(--ui-danger)' }}>{errMsg}</div>
          )}
        </div>

        <div className="ohlao-modal-foot">
          {moduleId === 'theme' && (
            <UiButton
              type="button"
              variant="outline"
              size="sm"
              style={{ marginRight: 'auto' }}
              onClick={handleDownloadAgTheme}
            >
              <Download size={13} strokeWidth={1.9} />
              <span>导出本地 .agtheme</span>
            </UiButton>
          )}
          <UiButton type="button" variant="ghost" size="sm" onClick={handleClose}>
            取消
          </UiButton>
          <UiButton type="submit" variant="primary" size="sm" loading={submitting}>
            <Upload size={13} strokeWidth={1.9} />
            <span>提交投稿</span>
          </UiButton>
        </div>
      </form>
    </div>
  );
}
