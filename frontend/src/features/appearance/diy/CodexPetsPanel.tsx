import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  Copy,
  FolderOpen,
  Link2,
  RefreshCw,
  Sparkles,
  Trash2,
  Upload,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { apiGet, apiPost, authedUrl } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import { useSkinsStudio } from './diyStore';
import type { CodexPetItem, CodexPetsResponse } from '@/shared/types';

const CODEX_ANIM_ROWS = [
  { row: 0, frames: 6, label: '待机' },
  { row: 1, frames: 8, label: '向右跑' },
  { row: 3, frames: 4, label: '挥手' },
  { row: 4, frames: 5, label: '跳跃' },
  { row: 8, frames: 6, label: '庆祝' },
];

function CodexSpritePreview({
  pet,
  animRow,
  frameCount,
}: {
  pet: CodexPetItem;
  animRow: number;
  frameCount: number;
}) {
  const [frame, setFrame] = useState(0);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    setFrame(0);
    const total = Math.max(1, frameCount);
    const timer = window.setInterval(() => {
      setFrame((f) => (f + 1) % total);
    }, 170);
    return () => window.clearInterval(timer);
  }, [frameCount, animRow]);

  const cols = Math.max(1, pet.cols || 8);
  const rows = Math.max(1, pet.rows || 9);
  const safeRow = Math.min(rows - 1, Math.max(0, animRow));
  const src = authedUrl(pet.spriteUrl);

  if (failed) {
    return (
      <div className="cz-sprite-fallback">
        <Sparkles size={20} strokeWidth={1.7} />
        <span>{pet.displayName.slice(0, 2)}</span>
      </div>
    );
  }

  return (
    <div className="cz-sprite-stage" aria-label={`${pet.displayName} 精灵动画预览`}>
      <img
        src={src}
        alt=""
        style={{ display: 'none' }}
        onError={() => setFailed(true)}
      />
      <div
        className="cz-sprite-sheet"
        style={{
          backgroundImage: `url("${src}")`,
          backgroundSize: `${cols * 100}% ${rows * 100}%`,
          backgroundPosition: `${cols > 1 ? (frame / (cols - 1)) * 100 : 0}% ${rows > 1 ? (safeRow / (rows - 1)) * 100 : 0}%`,
        }}
      />
    </div>
  );
}

export function CodexPetsPanel() {
  const { pushToast, appendLog, setWorkshopPublishOpen } = useApp();
  const { diy, patchDiyDraft, saveDiyScopes } = useSkinsStudio();
  const [data, setData] = useState<CodexPetsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [importing, setImporting] = useState(false);
  const [urlInput, setUrlInput] = useState('');
  const [previewRowIdx, setPreviewRowIdx] = useState(0);
  const [busyId, setBusyId] = useState('');
  const fileRef = useRef<HTMLInputElement>(null);

  const loadPets = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiGet<CodexPetsResponse>('/api/codex/pets');
      setData(res);
    } catch (err) {
      pushToast({ text: `读取 Codex 宠物目录失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setLoading(false);
    }
  }, [pushToast]);

  useEffect(() => {
    void loadPets();
  }, [loadPets]);

  const handleOpenDir = async () => {
    try {
      await apiPost('/api/codex/pets/open-dir', {});
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const handleCopyHatch = async () => {
    const cmd = data?.hatchCmd || '$skill-installer hatch-pet';
    try {
      await navigator.clipboard.writeText(cmd);
      pushToast({ text: `已复制 ${cmd}，粘贴到 Codex 对话即可孵化新宠`, tone: 'ok' });
    } catch {
      pushToast({ text: cmd, tone: 'default' });
    }
  };

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setImporting(true);
    try {
      const b64 = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result || ''));
        reader.onerror = () => reject(new Error('读取文件失败'));
        reader.readAsDataURL(file);
      });
      const res = await apiPost<{ ok?: boolean; pet?: CodexPetItem; error?: string }>('/api/codex/pets/import', {
        zipBase64: b64,
        fileName: file.name,
      });
      if (res && res.ok === false) throw new Error(res.error || '导入失败');
      await loadPets();
      const name = res?.pet?.displayName || file.name;
      appendLog(`已导入 Codex 官方宠物「${name}」`, 'ok');
      pushToast({ text: `已安装 Codex 宠物「${name}」，在 Codex 设置 → Pets 刷新即可启用`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setImporting(false);
    }
  };

  const handleImportUrl = async (e: React.FormEvent) => {
    e.preventDefault();
    const u = urlInput.trim();
    if (!u) return;
    setImporting(true);
    try {
      const res = await apiPost<{ ok?: boolean; pet?: CodexPetItem; error?: string }>('/api/codex/pets/import', {
        url: u,
      });
      if (res && res.ok === false) throw new Error(res.error || '安装失败');
      setUrlInput('');
      await loadPets();
      const name = res?.pet?.displayName || 'Codex 宠物';
      pushToast({ text: `已从链接安装 Codex 宠物「${name}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setImporting(false);
    }
  };

  const handleDelete = async (pet: CodexPetItem) => {
    setBusyId(pet.dirName);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/codex/pets/delete', { id: pet.dirName });
      if (res && res.ok === false) throw new Error(res.error || '删除失败');
      await loadPets();
      pushToast({ text: `已移除 Codex 宠物「${pet.displayName}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const installed = data?.installed ?? [];
  const activeAnim = CODEX_ANIM_ROWS[previewRowIdx] ?? CODEX_ANIM_ROWS[0];

  return (
    <div className="cz-stack">
      <input
        ref={fileRef}
        type="file"
        accept=".zip,application/zip"
        style={{ display: 'none' }}
        onChange={(e) => void handleFileChange(e)}
      />

      <div className="cz-card-bar">
        <div className="cz-card-bar-meta">
          <div className="cz-card-bar-title">
            <span>Codex 官方宠物</span>
            <UiBadge variant="quiet" tone="info">~/.codex/pets</UiBadge>
            <UiBadge variant="quiet" tone="neutral">{installed.length} 只已安装</UiBadge>
          </div>
          <div className="cz-card-bar-sub">
            {data?.petsDir || '~/.codex/pets'} · 兼容 Codex v1/v2 精灵表（192×208 · 8 列）
          </div>
        </div>
        <div className="cz-btn-row">
          <UiButton variant="outline" size="sm" onClick={() => void handleOpenDir()}>
            <FolderOpen size={13} />
            <span>打开目录</span>
          </UiButton>
          <UiButton variant="primary" size="sm" loading={importing} onClick={() => fileRef.current?.click()}>
            <Upload size={13} />
            <span>导入 .zip 宠物包</span>
          </UiButton>
          <UiButton variant="ghost" size="sm" loading={loading} onClick={() => void loadPets()}>
            {!loading && <RefreshCw size={13} />}
          </UiButton>
        </div>
      </div>

      {/* Quick remote ZIP install & official hatch command */}
      <form className="cz-url-row" onSubmit={(e) => void handleImportUrl(e)}>
        <div className="cz-url-input-wrap">
          <Link2 size={13} className="cz-url-ico" />
          <input
            type="url"
            className="cz-url-input"
            value={urlInput}
            onChange={(e) => setUrlInput(e.target.value)}
            placeholder="粘贴 Codex 宠物 .zip 链接（含 pet.json 与 spritesheet.webp/.png）"
          />
        </div>
        <UiButton variant="outline" size="sm" type="submit" loading={importing} disabled={!urlInput.trim()}>
          链接安装
        </UiButton>
        <UiButton variant="outline" size="sm" type="button" onClick={() => void handleCopyHatch()}>
          <Copy size={13} />
          <span>复制孵化指令</span>
        </UiButton>
      </form>

      {/* Animation row switcher when pets exist */}
      {installed.length > 0 && (
        <div className="cz-anim-bar">
          <span className="cz-anim-label">预览动作</span>
          <div className="cz-seg-pills">
            {CODEX_ANIM_ROWS.map((row, idx) => (
              <button
                key={row.label}
                type="button"
                className={`cz-seg-pill${previewRowIdx === idx ? ' active' : ''}`}
                onClick={() => setPreviewRowIdx(idx)}
              >
                {row.label}
              </button>
            ))}
          </div>
        </div>
      )}

      {installed.length === 0 && !loading ? (
        <UiEmptyState title="尚未检测到 Codex 官方宠物">
          <div className="cz-empty-acts">
            <UiButton variant="primary" size="sm" onClick={() => fileRef.current?.click()}>
              <Upload size={13} />
              <span>导入宠物 .zip 包</span>
            </UiButton>
            <UiButton variant="outline" size="sm" onClick={() => void handleCopyHatch()}>
              <Copy size={13} />
              <span>复制 $skill-installer hatch-pet</span>
            </UiButton>
            <UiButton variant="ghost" size="sm" onClick={() => setWorkshopPublishOpen(true)}>
              投稿到开放工坊
            </UiButton>
          </div>
        </UiEmptyState>
      ) : (
        <div className="cz-codex-pet-grid">
          {installed.map((pet) => (
            <article key={pet.id} className="cz-codex-pet-card">
              <div className="cz-codex-pet-visual">
                <CodexSpritePreview
                  pet={pet}
                  animRow={activeAnim.row}
                  frameCount={activeAnim.frames}
                />
                <div className="cz-codex-pet-badges">
                  <UiBadge variant="quiet" tone="info">
                    {pet.spriteVersionNumber === 2 ? 'v2 · 360°视线' : 'v1 · 9行精灵'}
                  </UiBadge>
                </div>
              </div>
              <div className="cz-codex-pet-body">
                <div className="cz-codex-pet-name" title={pet.displayName}>
                  {pet.displayName}
                </div>
                {pet.description && <div className="cz-codex-pet-desc">{pet.description}</div>}
                <div className="cz-codex-pet-foot">
                  <span className="cz-mono-sm">{pet.id}</span>
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                    <UiButton
                      variant={diy.petType === 'codex' && diy.codexPetId === pet.id ? 'secondary' : 'outline'}
                      size="sm"
                      onClick={async () => {
                        patchDiyDraft({
                          petType: 'codex',
                          codexPetId: pet.id,
                          mascotEnabled: true,
                          desktopOverlay: true,
                          composerPetDisabled: true,
                        });
                        try {
                          await saveDiyScopes({
                            diyPatch: {
                              petType: 'codex',
                              codexPetId: pet.id,
                              mascotEnabled: true,
                              desktopOverlay: true,
                              composerPetDisabled: true,
                            },
                            applyNow: true,
                          });
                          pushToast({ text: `已将「${pet.displayName}」设为全屏透明桌宠（支持 16 向跟随）`, tone: 'ok' });
                        } catch (err) {
                          pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
                        }
                      }}
                    >
                      {diy.petType === 'codex' && diy.codexPetId === pet.id ? '桌面值班中' : '设为桌面宠'}
                    </UiButton>
                    <UiButton
                      variant="ghost"
                      size="sm"
                      style={{ color: 'var(--ui-danger)' }}
                      loading={busyId === pet.dirName}
                      onClick={() => void handleDelete(pet)}
                    >
                      <Trash2 size={12} />
                      <span>移除</span>
                    </UiButton>
                  </div>
                </div>
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
