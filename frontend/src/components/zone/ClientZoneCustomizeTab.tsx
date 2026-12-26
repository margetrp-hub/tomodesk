import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Copy,
  Gamepad2,
  Palette,
  RefreshCw,
  Sparkles,
  Terminal,
  Type,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { apiGet, apiPost, authedUrl } from '@/lib/api';
import { CodexPetsPanel } from '@/components/diy/CodexPetsPanel';
import { AgThemePanel } from '@/components/diy/AgThemePanel';
import { PalettesPanel } from '@/components/diy/PalettesPanel';
import { WallpapersPanel } from '@/components/diy/WallpapersPanel';
import { SplashPanel } from '@/components/diy/SplashPanel';
import { EditorFeelPanel } from '@/components/diy/EditorFeelPanel';
import { StatuslineSoundPanel } from '@/components/diy/StatuslineSoundPanel';
import {
  type AgThemeCatalogResp,
  type AgThemeCommunityItem,
  type AgThemeInstalledPlugin,
  useSkinsStudio,
} from '@/components/diy/diyStore';
import type { ClientCapabilities } from '@/lib/platformOrder';
import { useApp } from '@/store/AppContext';
import type { PlatformInfo } from '@/shared/types';

function PixelCoverMedia({
  src,
  alt,
  pixelated,
  swatches,
}: {
  src?: string;
  alt: string;
  pixelated?: boolean;
  swatches?: string[];
}) {
  const [broken, setBroken] = useState(false);
  const resolved = src ? (src.startsWith('/api/') ? authedUrl(src) : src) : '';
  const bg0 = swatches?.[0] || '#121826';
  const bg1 = swatches?.[2] || '#24314a';
  const accent = swatches?.[1] || '#38bdf8';

  if (!resolved || broken) {
    return (
      <div
        className="cz-swatch-fallback"
        style={{
          background: `linear-gradient(135deg, ${bg0} 0%, ${bg1} 100%)`,
        }}
      >
        <div className="cz-swatch-dots">
          <span style={{ background: accent }} />
          <span style={{ background: swatches?.[3] || accent, opacity: 0.7 }} />
        </div>
        <span className="cz-swatch-label">{alt}</span>
      </div>
    );
  }

  return (
    <img
      src={resolved}
      alt={alt}
      className={`app-real-cover${pixelated ? ' is-pixelated' : ''}`}
      onError={() => setBroken(true)}
    />
  );
}

function AntigravityPixelPetsSection() {
  const { pushToast, appendLog } = useApp();
  const { diy, patchDiyDraft, saveDiyScopes } = useSkinsStudio();
  const [catalog, setCatalog] = useState<AgThemeCatalogResp | null>(null);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState('');

  const loadCatalog = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiGet<AgThemeCatalogResp>('/api/skins/agtheme/catalog');
      setCatalog(res);
    } catch {
      // non-blocking
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadCatalog();
  }, [loadCatalog]);

  const installed = useMemo(
    () => (catalog?.installed ?? []).filter((pl) => pl.hasComposerPet && !pl.isOhlaoManaged),
    [catalog?.installed],
  );
  const community = useMemo(
    () => (catalog?.community ?? []).filter((it) => it.hasComposerPet),
    [catalog?.community],
  );
  const activePixelId = diy.petType === 'pixel' ? (diy.pixelPetPluginId || '') : '';

  const activatePixel = async (pl: AgThemeInstalledPlugin) => {
    setBusyId(pl.pluginId);
    try {
      const patch = {
        petType: 'pixel' as const,
        pixelPetPluginId: pl.pluginId,
        mascotEnabled: false,
        composerPetDisabled: false,
      };
      patchDiyDraft(patch);
      await saveDiyScopes({ diyPatch: patch, applyNow: true });
      const msg = `已切换 Antigravity 像素宠「${pl.displayName || pl.name}」（已自动互斥关闭全屏 3D 桌宠）`;
      appendLog(msg, 'ok');
      pushToast({ text: msg, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const installAndActivate = async (item: AgThemeCommunityItem) => {
    setBusyId(item.id);
    try {
      await apiPost('/api/skins/agtheme/install-remote', {
        id: item.id,
        pluginId: item.pluginId,
        downloadUrl: item.downloadUrl,
        fallbackUrl: item.fallbackUrl,
        sha256: item.sha256,
        syncTargets: ['antigravity'],
      });
      await loadCatalog();
      const patch = {
        petType: 'pixel' as const,
        pixelPetPluginId: item.pluginId,
        mascotEnabled: false,
        composerPetDisabled: false,
      };
      patchDiyDraft(patch);
      await saveDiyScopes({ diyPatch: patch, applyNow: true });
      pushToast({ text: `已安装并切换像素宠「${item.displayName || item.name}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  return (
    <div className="cz-stack">
      <div className="cz-card-bar">
        <div className="cz-card-bar-meta">
          <div className="cz-card-bar-title">
            <Gamepad2 size={15} strokeWidth={1.9} />
            <span>Antigravity 输入框像素宠</span>
            <UiBadge variant="quiet" tone="info">{community.length} 款开源宠物</UiBadge>
          </div>
          <div className="cz-card-bar-sub">运行在 Antigravity 对话输入框上方，启用任意一只将与全桌面 3D 桌宠自动互斥</div>
        </div>
        <UiButton variant="ghost" size="sm" loading={loading} onClick={() => void loadCatalog()}>
          {!loading && <RefreshCw size={13} />}
          <span>刷新</span>
        </UiButton>
      </div>

      {community.length === 0 && !loading ? (
        <UiEmptyState title="暂无像素宠物目录" />
      ) : (
        <div className="app-gallery-grid">
          {community.map((item) => {
            const inst = installed.find((p) => p.pluginId === item.pluginId);
            const active = activePixelId === item.pluginId;
            return (
              <article key={item.id} className={`app-item-card${active ? ' is-active' : ''}`}>
                <div className="app-card-media">
                  <PixelCoverMedia
                    src={inst?.coverUrl || item.coverUrl}
                    alt={item.displayName || item.name}
                    pixelated={item.coverRendering === 'pixelated'}
                    swatches={item.swatches}
                  />
                  <div className="app-card-media-badges">
                    <UiBadge variant="compound" prefix="像素" tone="info">Antigravity</UiBadge>
                    {active && <UiBadge variant="dot" tone="success">使用中</UiBadge>}
                  </div>
                </div>
                <div className="app-card-body">
                  <div className="app-card-title-row">
                    <span className="app-card-name">{item.displayName || item.name}</span>
                    {inst && !active && <UiBadge variant="quiet" tone="neutral">已安装</UiBadge>}
                  </div>
                  {item.description && <div className="app-card-summary">{item.description}</div>}
                  <div className="app-card-foot">
                    <span className="app-card-meta">作者：{item.authorName || '开源社区'}</span>
                    {inst ? (
                      <UiButton
                        variant={active ? 'outline' : 'primary'}
                        size="sm"
                        loading={busyId === inst.pluginId}
                        onClick={() => void activatePixel(inst)}
                      >
                        {active ? '使用中' : '切换'}
                      </UiButton>
                    ) : (
                      <UiButton
                        variant="primary"
                        size="sm"
                        loading={busyId === item.id}
                        onClick={() => void installAndActivate(item)}
                      >
                        安装并切换
                      </UiButton>
                    )}
                  </div>
                </div>
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}

function ClaudeBuddySection() {
  const { pushToast, openDiyItem } = useApp();
  const copyCmd = async (cmd: string) => {
    try {
      await navigator.clipboard.writeText(cmd);
      pushToast({ text: `已复制 ${cmd}`, tone: 'ok', durationMs: 2200 });
    } catch {
      pushToast({ text: cmd, tone: 'default' });
    }
  };

  return (
    <div className="cz-stack">
      <div className="cz-card-bar">
        <div className="cz-card-bar-meta">
          <div className="cz-card-bar-title">
            <Sparkles size={15} strokeWidth={1.9} />
            <span>Claude Code 官方终端伴侣 (/buddy)</span>
            <UiBadge variant="quiet" tone="info">内置 18 种角色</UiBadge>
          </div>
          <div className="cz-card-bar-sub">
            Claude Code 官方支持在终端输入框旁孵化 ASCII/像素伴侣，随写码状态互动；可配合下方 Stop 钩子同步触发全桌面桌宠。
          </div>
        </div>
        <div className="cz-btn-row">
          <UiButton variant="primary" size="sm" onClick={() => void copyCmd('/buddy')}>
            <Copy size={13} />
            <span>复制 /buddy</span>
          </UiButton>
          <UiButton variant="outline" size="sm" onClick={() => void copyCmd('/tui fullscreen')}>
            <Copy size={13} />
            <span>复制全屏指令</span>
          </UiButton>
          <UiButton variant="ghost" size="sm" onClick={() => openDiyItem('pet')}>
            全桌面 3D 桌宠
          </UiButton>
        </div>
      </div>

      <StatuslineSoundPanel />
    </div>
  );
}

export function ClientZoneCustomizeTab({
  platform,
  caps,
}: {
  platform: PlatformInfo;
  caps: ClientCapabilities;
}) {
  const { openDiyItem } = useApp();

  const subModules = useMemo(() => {
    const list: Array<{ id: string; label: string; Icon: typeof Palette }> = [];
    if (caps.hasCodexPets) list.push({ id: 'codex-pets', label: 'Codex 官方宠物', Icon: Sparkles });
    if (caps.hasAgPixelPets) list.push({ id: 'ag-pets', label: '输入框像素宠', Icon: Gamepad2 });
    if (caps.hasClaudeHudAndBuddy) list.push({ id: 'claude-buddy', label: '/buddy 与状态栏 HUD', Icon: Terminal });
    if (caps.hasAgThemeAndSidebar) {
      list.push({ id: 'ag-theme', label: '.agtheme 与动态侧栏', Icon: Palette });
      list.push({ id: 'ag-media', label: '壁纸与开屏', Icon: Sparkles });
    }
    if (caps.hasPaletteSync && !caps.hasAgThemeAndSidebar) {
      list.push({ id: 'palette', label: '配色主题', Icon: Palette });
    }
    if (caps.hasTerminalHud && !caps.hasClaudeHudAndBuddy) {
      list.push({ id: 'cli-hud', label: '终端提示符与音效', Icon: Terminal });
    }
    if (caps.hasEditorFeel) {
      list.push({ id: 'editor', label: '字体与光标', Icon: Type });
    }
    return list;
  }, [caps]);

  const [activeSub, setActiveSub] = useState<string>(() => subModules[0]?.id ?? 'palette');

  useEffect(() => {
    if (!subModules.some((m) => m.id === activeSub)) {
      setActiveSub(subModules[0]?.id ?? 'palette');
    }
  }, [subModules, activeSub]);

  return (
    <div className="cz-stack">
      <div className="cz-customize-bar">
        <div className="cz-seg-pills" role="tablist" aria-label={`${platform.name} 专属装扮模块`}>
          {subModules.map(({ id, label, Icon }) => (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={activeSub === id}
              className={`cz-seg-pill${activeSub === id ? ' active' : ''}`}
              onClick={() => setActiveSub(id)}
            >
              <Icon size={13} strokeWidth={1.9} />
              <span>{label}</span>
            </button>
          ))}
        </div>
        <UiButton variant="ghost" size="sm" onClick={() => openDiyItem('pet')}>
          <Sparkles size={13} />
          <span>全桌面 3D 桌宠</span>
        </UiButton>
      </div>

      {activeSub === 'codex-pets' && <CodexPetsPanel />}
      {activeSub === 'ag-pets' && <AntigravityPixelPetsSection />}
      {activeSub === 'claude-buddy' && <ClaudeBuddySection />}
      {activeSub === 'ag-theme' && <AgThemePanel />}
      {activeSub === 'ag-media' && (
        <div className="cz-stack">
          <WallpapersPanel />
          <SplashPanel />
        </div>
      )}
      {activeSub === 'palette' && <PalettesPanel />}
      {activeSub === 'cli-hud' && <StatuslineSoundPanel />}
      {activeSub === 'editor' && <EditorFeelPanel />}
    </div>
  );
}
