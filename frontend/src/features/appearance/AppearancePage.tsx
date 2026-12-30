import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowLeft,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Film,
  GitBranch,
  Image,
  Layers,
  MoreHorizontal,
  Palette,
  RefreshCw,
  RotateCcw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Store,
  Terminal,
  Trash2,
  Type,
  Upload,
  X,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { UiGlowBorder } from '@ai-design-system/react/effects';
import { apiGet, apiPost, authedUrl, openExternalUrl } from '@/lib/api';
import { CompactTargetPicker, type TargetScopeFilter } from './diy/CompactTargetPicker';
import { ClientDiyWall } from './diy/ClientDiyWall';
import { SkinApplyReceiptBar } from './diy/SkinApplyReceiptBar';
import { WallpapersPanel } from './diy/WallpapersPanel';
import { PalettesPanel } from './diy/PalettesPanel';
import { SplashPanel } from './diy/SplashPanel';
import { EditorFeelPanel } from './diy/EditorFeelPanel';
import { MascotPanel } from './diy/MascotPanel';
import { AgThemePanel } from './diy/AgThemePanel';
import { StatuslineSoundPanel } from './diy/StatuslineSoundPanel';
import { AI_SQUAD_PERSONAS } from './FloatingMascot';
import {
  type AgThemeCatalogResp,
  type AgThemeCommunityItem,
  type AgThemeInstalledPlugin,
  type CraftSkinPack,
  type SkinReceiptItem,
  useCustomMascots,
  useSkinsStudio,
} from './diy/diyStore';
import { useApp } from '@/store/AppContext';
import './diy/DiyPanels.css';
import './DiyStudioPage.css';
import './AppearancePage.css';

type ThemeSourceTab = 'clients' | 'installed' | 'workshop';
type WorkshopFilter = 'all' | 'uninstalled';

interface AppearanceModuleDef {
  id: string;
  group: '全端通用' | '终端专属';
  label: string;
  sub: string;
  scopeBadge?: string;
  pickerScope?: TargetScopeFilter;
  icon: typeof Palette;
}

const APPEARANCE_MODULES: AppearanceModuleDef[] = [
  {
    id: 'themes',
    group: '全端通用',
    label: '主题',
    sub: '全端配色与 .agtheme',
    pickerScope: 'theme',
    icon: Palette,
  },
  {
    id: 'wallpapers',
    group: '全端通用',
    label: '壁纸',
    sub: '主页与对话背景',
    pickerScope: 'wallpaper',
    icon: Image,
  },
  {
    id: 'pet',
    group: '全端通用',
    label: '桌宠',
    sub: '3D 动态 · 像素 · Live2D',
    scopeBadge: '单只互斥',
    icon: Sparkles,
  },
  {
    id: 'editor',
    group: '全端通用',
    label: '字体与光标',
    sub: 'IDE 与终端手感',
    pickerScope: 'editor',
    icon: Type,
  },
  {
    id: 'splash-sound',
    group: '全端通用',
    label: '开机与提示音',
    sub: '开屏剧场与事件音效',
    pickerScope: 'splash',
    icon: Film,
  },
  {
    id: 'ag-sidebar',
    group: '终端专属',
    label: 'Antigravity · 侧栏',
    sub: '动态侧栏与打包导出',
    scopeBadge: '仅 Antigravity',
    icon: Layers,
  },
  {
    id: 'cli-hud',
    group: '终端专属',
    label: 'CLI · 状态栏与提示符',
    sub: 'Claude HUD 与 Shell',
    scopeBadge: '仅 CLI 终端',
    icon: Terminal,
  },
];

interface ActivateAgThemeResp {
  ok?: boolean;
  pluginId?: string;
  variantId?: string;
  variantLabel?: string;
  mode?: string;
  modeLabel?: string;
  disabledInAg?: boolean;
  applied?: string[];
  receipt?: SkinReceiptItem[];
  guide?: string;
  palette?: {
    mode?: string;
    background?: string;
    surface?: string;
    card?: string;
    foreground?: string;
    muted?: string;
    accent?: string;
    accentForeground?: string;
    border?: string;
  };
  error?: string;
}

function ThemeMiniPreview({
  swatches,
  badgeText,
}: {
  swatches?: string[];
  mode?: string;
  badgeText?: string;
}) {
  const s = swatches && swatches.length > 0 ? swatches : [];
  const bg = s[0] || 'var(--ui-canvas)';
  const sidebar = s[1] || 'var(--ui-soft)';
  const accent = s[2] || 'var(--ui-accent)';
  const fg = s[3] || 'var(--ui-text)';

  return (
    <div className="app-mock-ide" style={{ background: bg, color: fg }}>
      <div className="app-mock-ide-side" style={{ background: sidebar }}>
        <span className="app-mock-line short" style={{ background: accent }} />
        <span className="app-mock-line" style={{ background: fg, opacity: 0.28 }} />
        <span className="app-mock-line mid" style={{ background: fg, opacity: 0.2 }} />
        <span className="app-mock-line" style={{ background: accent, opacity: 0.65 }} />
      </div>
      <div className="app-mock-ide-main">
        <div className="app-mock-ide-bar">
          <span className="app-mock-line short" style={{ background: fg, opacity: 0.5 }} />
          <span className="app-mock-ide-cta" style={{ background: accent }} />
        </div>
        <div className="app-mock-ide-card" style={{ background: sidebar }}>
          <span className="app-mock-line mid" style={{ background: accent, opacity: 0.85 }} />
          <span className="app-mock-line" style={{ background: fg, opacity: 0.38 }} />
          <span className="app-mock-line short" style={{ background: fg, opacity: 0.25 }} />
        </div>
        {badgeText && (
          <span className="app-mock-ag-tag" style={{ color: accent }}>
            {badgeText}
          </span>
        )}
      </div>
    </div>
  );
}

function ThemeArtworkCover({
  coverUrl,
  coverRendering,
  alt,
  swatches,
  mode,
  badgeText,
}: {
  coverUrl?: string;
  coverRendering?: string;
  alt: string;
  swatches?: string[];
  mode?: string;
  badgeText?: string;
}) {
  const [imgFailed, setImgFailed] = useState(false);
  const resolvedSrc = useMemo(() => {
    if (!coverUrl) return '';
    if (coverUrl.startsWith('http://') || coverUrl.startsWith('https://')) return coverUrl;
    if (coverUrl.startsWith('/api/')) return authedUrl(coverUrl);
    return coverUrl;
  }, [coverUrl]);

  useEffect(() => {
    setImgFailed(false);
  }, [resolvedSrc]);

  if (!resolvedSrc || imgFailed) {
    return <ThemeMiniPreview swatches={swatches} mode={mode} badgeText={badgeText} />;
  }

  return (
    <img
      src={resolvedSrc}
      alt={alt}
      loading="lazy"
      className={`app-real-cover${coverRendering === 'pixelated' ? ' is-pixelated' : ''}`}
      onError={() => setImgFailed(true)}
    />
  );
}

export function AppearancePage() {
  const {
    diyItem,
    setDiyItem,
    pushToast,
    appendLog,
    setWorkshopPublishOpen,
    liveSkinTheme,
    applyLiveSkinTheme,
    liveWallpaper,
    applyLiveWallpaper,
  } = useApp();
  const {
    skinsState,
    hooksState,
    diy,
    selectedTargets,
    lastReceipt,
    setLastReceipt,
    refreshAll,
    refreshSkins,
    saveDiyScopes,
    restoreScopes,
    readFileAsBase64,
  } = useSkinsStudio();
  const customMascots = useCustomMascots();

  const activeModule = useMemo(
    () => APPEARANCE_MODULES.find((m) => m.id === diyItem) ?? APPEARANCE_MODULES[0],
    [diyItem],
  );

  const fileInputRef = useRef<HTMLInputElement>(null);
  const moreMenuRef = useRef<HTMLDivElement>(null);
  const [moreMenuOpen, setMoreMenuOpen] = useState(false);
  const [themeTab, setThemeTab] = useState<ThemeSourceTab>('clients');
  const [workshopFilter, setWorkshopFilter] = useState<WorkshopFilter>('all');
  const [searchQuery, setSearchQuery] = useState('');
  const [paletteTuneOpen, setPaletteTuneOpen] = useState(false);
  const [lastHeroTab, setLastHeroTab] = useState<'pet' | 'themes'>('pet');

  const isAdvancedModule =
    activeModule.id === 'wallpapers' ||
    activeModule.id === 'editor' ||
    activeModule.id === 'splash-sound' ||
    activeModule.id === 'ag-sidebar' ||
    activeModule.id === 'cli-hud';
  const heroTab: 'pet' | 'themes' =
    activeModule.id === 'pet' ? 'pet' : activeModule.id === 'themes' ? 'themes' : lastHeroTab;

  useEffect(() => {
    if (activeModule.id === 'pet' || activeModule.id === 'themes') {
      setLastHeroTab(activeModule.id);
    }
  }, [activeModule.id]);

  useEffect(() => {
    if (!isAdvancedModule) return;
    const onEsc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setDiyItem(heroTab);
    };
    document.addEventListener('keydown', onEsc);
    return () => document.removeEventListener('keydown', onEsc);
  }, [isAdvancedModule, heroTab, setDiyItem]);

  useEffect(() => {
    if (!moreMenuOpen) return;
    const onDocDown = (e: MouseEvent) => {
      if (moreMenuRef.current && !moreMenuRef.current.contains(e.target as Node)) {
        setMoreMenuOpen(false);
      }
    };
    const onEsc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMoreMenuOpen(false);
    };
    document.addEventListener('mousedown', onDocDown);
    document.addEventListener('keydown', onEsc);
    return () => {
      document.removeEventListener('mousedown', onDocDown);
      document.removeEventListener('keydown', onEsc);
    };
  }, [moreMenuOpen]);

  const [catalog, setCatalog] = useState<AgThemeCatalogResp | null>(null);
  const [catalogLoading, setCatalogLoading] = useState(false);
  const [refreshingAll, setRefreshingAll] = useState(false);
  const [repoUrl, setRepoUrl] = useState('');
  const [busyId, setBusyId] = useState('');
  const [importing, setImporting] = useState(false);
  const [pickedVariants, setPickedVariants] = useState<Record<string, string>>({});
  const [lastGuide, setLastGuide] = useState<{
    pluginId: string;
    variantLabel: string;
    text: string;
  } | null>(null);

  const loadCatalog = useCallback(async () => {
    setCatalogLoading(true);
    try {
      const res = await apiGet<AgThemeCatalogResp>('/api/skins/agtheme/catalog');
      setCatalog(res);
    } catch (err) {
      pushToast({ text: `主题目录加载失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setCatalogLoading(false);
    }
  }, [pushToast]);

  useEffect(() => {
    void loadCatalog();
  }, [loadCatalog]);

  const userInstalledPlugins = useMemo(
    () => (catalog?.installed ?? []).filter((pl) => !pl.isOhlaoManaged),
    [catalog?.installed],
  );
  const installedPluginIds = useMemo(
    () => new Set(userInstalledPlugins.map((p) => p.pluginId)),
    [userInstalledPlugins],
  );

  const builtinPacks = skinsState?.packs ?? [];
  const activePackId = diy.packId || skinsState?.activePack || '';

  const filteredInstalledPlugins = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return userInstalledPlugins.filter((pl) => {
      if (!q) return true;
      const hay = `${pl.displayName || ''} ${pl.name || ''} ${pl.pluginId} ${pl.authorName || ''}`.toLowerCase();
      return hay.includes(q);
    });
  }, [userInstalledPlugins, searchQuery]);

  const filteredBuiltinPacks = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return builtinPacks.filter((p) => {
      if (!q) return true;
      const hay = `${p.name} ${p.subtitle || ''} ${p.desc || ''} ${p.author || ''} ${p.id}`.toLowerCase();
      return hay.includes(q);
    });
  }, [builtinPacks, searchQuery]);

  const allCommunityItems = catalog?.community ?? [];
  const uninstalledCount = useMemo(
    () => allCommunityItems.filter((it) => !installedPluginIds.has(it.pluginId)).length,
    [allCommunityItems, installedPluginIds],
  );

  const filteredWorkshopItems = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return allCommunityItems.filter((item) => {
      const isInst = installedPluginIds.has(item.pluginId);
      if (workshopFilter === 'uninstalled' && isInst) return false;
      if (!q) return true;
      const hay = `${item.displayName || ''} ${item.name || ''} ${item.authorName || ''} ${item.description || ''}`.toLowerCase();
      return hay.includes(q);
    });
  }, [allCommunityItems, installedPluginIds, workshopFilter, searchQuery]);

  const equippedDotMap = useMemo<Record<string, boolean>>(() => {
    const scopes = skinsState?.activeScopes ?? {};
    const hasPet = (diy.petType === '3d' && Boolean(diy.mascotEnabled)) || diy.petType === 'pixel' || (diy.petType === 'codex' && Boolean(diy.mascotEnabled));
    return {
      themes: Boolean(liveSkinTheme || scopes.theme || skinsState?.activePack),
      wallpapers: Boolean(liveWallpaper?.src || skinsState?.activeWallpaperId || diy.wallpaperUrl),
      pet: hasPet,
      editor: Boolean(scopes.editor || diy.fontFamily || diy.smoothCursor),
      'splash-sound': Boolean(diy.splashEnabled || (diy.soundEnabled && diy.soundPack !== 'off')),
      'ag-sidebar': Boolean(diy.chatColumnStyle && diy.chatColumnStyle !== 'none'),
      'cli-hud': Boolean(hooksState?.statusline?.enabled || (diy.promptEngine && diy.promptEngine !== 'off')),
    };
  }, [skinsState, hooksState, diy, liveSkinTheme, liveWallpaper]);

  // Equipped orthogonal slot summary
  const activeThemeLabel = useMemo(() => {
    if (liveSkinTheme?.name) return liveSkinTheme.name;
    const foundPack = builtinPacks.find((p) => p.id === activePackId);
    if (foundPack) return foundPack.name;
    const foundPlug = userInstalledPlugins.find((p) => p.pluginId === catalog?.activePluginId);
    return foundPlug?.displayName || activePackId || '默认';
  }, [liveSkinTheme?.name, builtinPacks, activePackId, userInstalledPlugins, catalog?.activePluginId]);

  const activeWallpaperLabel = useMemo(() => {
    if (liveWallpaper?.label) return liveWallpaper.label;
    if (diy.wallpaperPreset && diy.wallpaperPreset !== 'none') return diy.wallpaperPreset;
    if (diy.wallpaperUrl) return '自定义壁纸';
    return '';
  }, [liveWallpaper?.label, diy.wallpaperPreset, diy.wallpaperUrl]);

  const activePetLabel = useMemo(() => {
    const pt = diy.petType || (diy.mascotEnabled ? '3d' : 'off');
    if (pt === '3d' && diy.mascotEnabled) {
      const name =
        AI_SQUAD_PERSONAS.find((p) => p.id === diy.mascotMember)?.name ||
        customMascots.find((c) => c.id === diy.mascotMember)?.name ||
        diy.mascotMember;
      return `3D · ${name}`;
    }
    if (pt === 'codex' && diy.mascotEnabled) {
      return `Codex · ${diy.codexPetId || '精灵宠'}`;
    }
    if (pt === 'pixel') {
      const name =
        userInstalledPlugins.find((p) => p.pluginId === diy.pixelPetPluginId)?.displayName ||
        diy.pixelPetPluginId ||
        'Antigravity';
      return `像素 · ${name}`;
    }
    return '';
  }, [diy.petType, diy.mascotEnabled, diy.mascotMember, diy.pixelPetPluginId, diy.codexPetId, customMascots, userInstalledPlugins]);

  const activeEditorLabel = useMemo(() => {
    if (diy.fontFamily) return diy.fontFamily.split(',')[0].replace(/['"]/g, '');
    if (diy.smoothCursor) return '丝滑光标';
    return '';
  }, [diy.fontFamily, diy.smoothCursor]);

  const activeSplashSoundLabel = useMemo(() => {
    const parts: string[] = [];
    if (diy.splashEnabled) parts.push(diy.splashVideoFile ? '1080p开屏' : diy.splashPreset || '开屏');
    if (diy.soundEnabled && diy.soundPack && diy.soundPack !== 'off') parts.push(diy.soundPack);
    return parts.join(' + ');
  }, [diy.splashEnabled, diy.splashVideoFile, diy.splashPreset, diy.soundEnabled, diy.soundPack]);

  const activeTerminalLabel = useMemo(() => {
    const parts: string[] = [];
    if (diy.chatColumnStyle && diy.chatColumnStyle !== 'none') parts.push('动态侧栏');
    if (hooksState?.statusline?.enabled) parts.push('HUD');
    if (diy.promptEngine && diy.promptEngine !== 'off') parts.push(diy.promptEngine);
    return parts.join(' + ');
  }, [diy.chatColumnStyle, hooksState?.statusline?.enabled, diy.promptEngine]);

  const handleUnequipSlot = async (slotId: string) => {
    try {
      if (slotId === 'themes') {
        applyLiveSkinTheme(null);
        pushToast({ text: '助手已恢复默认配色（其他端保留当前主题）', tone: 'ok' });
        return;
      }
      if (slotId === 'wallpapers') {
        applyLiveWallpaper(null);
        await saveDiyScopes({
          diyPatch: { wallpaperPreset: '', wallpaperUrl: '', chatWallpaperUrl: '' },
          scopes: ['wallpaper'],
          applyNow: true,
        });
        pushToast({ text: '已卸下壁纸（保留其他模块）', tone: 'ok' });
        return;
      }
      if (slotId === 'pet') {
        await saveDiyScopes({
          diyPatch: { petType: 'off', mascotEnabled: false, desktopOverlay: false, composerPetDisabled: true, pixelPetPluginId: '', codexPetId: '' },
          applyNow: true,
        });
        pushToast({ text: '已关闭桌宠（保留其他模块）', tone: 'ok' });
        return;
      }
      if (slotId === 'editor') {
        await saveDiyScopes({
          diyPatch: { fontFamily: '', smoothCursor: false, retroCrt: false },
          scopes: ['editor'],
          applyNow: true,
        });
        pushToast({ text: '已重置字体与光标微调', tone: 'ok' });
        return;
      }
      if (slotId === 'splash-sound') {
        await saveDiyScopes({
          diyPatch: { splashEnabled: false, splashVideoFile: '', soundEnabled: false, soundPack: 'off' },
          scopes: ['splash', 'sound'],
          applyNow: true,
        });
        pushToast({ text: '已关闭开机动画与提示音', tone: 'ok' });
        return;
      }
      if (slotId === 'cli-hud') {
        await restoreScopes(['terminal']);
        pushToast({ text: '已清除终端专属状态栏/提示符', tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const getSelectedVariant = (pl: AgThemeInstalledPlugin) => {
    const vars = pl.variants ?? [];
    if (vars.length === 0) return null;
    const pickedId =
      pickedVariants[pl.pluginId] ||
      (catalog?.activePluginId === pl.pluginId ? catalog.activeVariantId : '');
    return vars.find((v) => v.id === pickedId) ?? vars[0];
  };

  const handleActivatePlugin = async (pl: AgThemeInstalledPlugin, variantIdOverride?: string) => {
    const chosen =
      (variantIdOverride ? pl.variants?.find((v) => v.id === variantIdOverride) : null) ??
      getSelectedVariant(pl);
    if (!chosen) return;
    setPickedVariants((prev) => ({ ...prev, [pl.pluginId]: chosen.id }));
    setBusyId(`act:${pl.pluginId}`);
    try {
      const nonAgTargets = selectedTargets.filter((t) => t !== 'antigravity');
      const res = await apiPost<ActivateAgThemeResp>('/api/skins/agtheme/activate', {
        pluginId: pl.pluginId,
        variantId: chosen.id,
        syncOthers: nonAgTargets.length > 0,
        targets: nonAgTargets,
      });
      if (!res.ok) throw new Error(res.error || '启用主题失败');

      if (res.palette?.background && res.palette?.foreground && res.palette?.accent) {
        applyLiveSkinTheme({
          id: `${pl.pluginId}:${chosen.id}`,
          name: res.variantLabel || chosen.label,
          mode: res.palette.mode === 'dark' ? 'dark' : 'light',
          background: res.palette.background,
          surface: res.palette.surface || res.palette.background,
          card: res.palette.card || res.palette.surface,
          foreground: res.palette.foreground,
          muted: res.palette.muted,
          accent: res.palette.accent,
          accentForeground: res.palette.accentForeground,
          border: res.palette.border,
        });
      }
      if (Array.isArray(res.receipt) && res.receipt.length > 0) {
        setLastReceipt(res.receipt);
      }
      setLastGuide({
        pluginId: pl.pluginId,
        variantLabel: res.variantLabel || chosen.label,
        text: res.guide || `已启用「${chosen.label}」`,
      });
      await loadCatalog();
      await refreshSkins();
      appendLog(res.guide || `已启用主题「${chosen.label}」`, 'ok');
      const syncedN = res.applied?.length ?? 0;
      pushToast({
        text:
          syncedN > 0
            ? `已启用「${chosen.label}」（助手已实时变色，已同步其他 ${syncedN} 端）`
            : `已启用「${chosen.label}」（助手已实时变色）`,
        tone: 'ok',
        durationMs: 5200,
      });
      // Mascot reacts to the new look (appearance <-> pet linkage).
      window.dispatchEvent(new CustomEvent('ohlao:mascot-say', {
        detail: { line: `新主题「${chosen.label}」上身啦，好看吗？` },
      }));
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleInstallCommunity = async (item: AgThemeCommunityItem) => {
    setBusyId(`inst:${item.id}`);
    try {
      const nonAgTargets = selectedTargets.filter((t) => t !== 'antigravity');
      const res = await apiPost<{ ok?: boolean; pluginId?: string; error?: string }>('/api/skins/agtheme/install-remote', {
        id: item.id,
        downloadUrl: item.downloadUrl,
        fallbackUrl: item.fallbackUrl,
        sha256: item.sha256,
        pluginId: item.pluginId,
        syncTargets: nonAgTargets,
      });
      if (!res.ok) throw new Error(res.error || '安装主题失败');
      const fresh = await apiGet<AgThemeCatalogResp>('/api/skins/agtheme/catalog');
      setCatalog(fresh);
      const installed = fresh.installed?.find((p) => p.pluginId === (res.pluginId || item.pluginId));
      if (installed) {
        await handleActivatePlugin(installed);
      } else {
        await refreshSkins();
        pushToast({ text: `已安装「${item.displayName || item.name}」`, tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleInstallGitHubRepo = async () => {
    const trimmed = repoUrl.trim();
    if (!trimmed) {
      pushToast({ text: '请粘贴 GitHub 主题仓地址', tone: 'warn' });
      return;
    }
    setBusyId('github-direct');
    try {
      const nonAgTargets = selectedTargets.filter((t) => t !== 'antigravity');
      const res = await apiPost<{ ok?: boolean; pluginId?: string; plugin?: { displayName?: string }; error?: string }>(
        '/api/skins/agtheme/install-remote',
        {
          repoUrl: trimmed,
          syncTargets: nonAgTargets,
        },
      );
      if (!res.ok) throw new Error(res.error || '安装 GitHub 主题仓失败');
      setRepoUrl('');
      const fresh = await apiGet<AgThemeCatalogResp>('/api/skins/agtheme/catalog');
      setCatalog(fresh);
      const installed = fresh.installed?.find((p) => p.pluginId === res.pluginId);
      if (installed) {
        await handleActivatePlugin(installed);
        setThemeTab('installed');
      } else {
        await refreshSkins();
        pushToast({ text: `已安装「${res.plugin?.displayName || trimmed}」`, tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleImportFile = async (file: File) => {
    setImporting(true);
    try {
      const archiveBase64 = await readFileAsBase64(file);
      const nonAgTargets = selectedTargets.filter((t) => t !== 'antigravity');
      const res = await apiPost<{ ok?: boolean; pluginId?: string; error?: string }>('/api/skins/agtheme/import', {
        archiveBase64,
        fileName: file.name,
        syncTargets: nonAgTargets,
      });
      if (!res.ok) throw new Error(res.error || '导入主题包失败');
      const fresh = await apiGet<AgThemeCatalogResp>('/api/skins/agtheme/catalog');
      setCatalog(fresh);
      const installed = fresh.installed?.find((p) => p.pluginId === res.pluginId);
      if (installed) {
        await handleActivatePlugin(installed);
        setThemeTab('installed');
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setImporting(false);
    }
  };

  const handleUninstallPlugin = async (pl: AgThemeInstalledPlugin) => {
    setBusyId(`rm:${pl.pluginId}`);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/skins/agtheme/uninstall', {
        pluginId: pl.pluginId,
      });
      if (!res.ok) throw new Error(res.error || '卸载失败');
      if (liveSkinTheme?.id.startsWith(`${pl.pluginId}:`)) {
        applyLiveSkinTheme(null);
      }
      await loadCatalog();
      pushToast({ text: `已卸载「${pl.displayName || pl.pluginId}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleApplyPack = async (pack: CraftSkinPack) => {
    setBusyId(`pack:${pack.id}`);
    try {
      applyLiveSkinTheme({
        id: pack.id,
        name: pack.name,
        mode: pack.mode === 'dark' ? 'dark' : 'light',
        background: pack.background,
        surface: pack.surface,
        card: pack.card || pack.surface,
        foreground: pack.foreground,
        muted: pack.muted,
        accent: pack.accent,
        accentForeground: pack.accentForeground,
        border: pack.border,
      });

      const targets = selectedTargets.length > 0 ? selectedTargets : undefined;
      const res = await saveDiyScopes({
        diyPatch: { packId: pack.id, accentOverride: '', palette: undefined },
        packId: pack.id,
        scopes: ['theme'],
        applyNow: true,
        targetsOverride: targets,
      });
      const count = res.applied?.length ?? 0;
      appendLog(`已启用主题「${pack.name}」并同步 ${count} 端`, 'ok');
      pushToast({
        text: `已启用「${pack.name}」（助手已实时变色，已同步 ${count} 端）`,
        tone: 'ok',
        durationMs: 4800,
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleCopyPresetName = async (label: string) => {
    try {
      await navigator.clipboard.writeText(label);
      pushToast({ text: `已复制预设名「${label}」，前往 Antigravity「设置 → 外观 → 预设」选用`, tone: 'ok' });
    } catch {
      pushToast({ text: '复制失败', tone: 'warn' });
    }
  };

  const handleRefreshAll = async () => {
    setRefreshingAll(true);
    try {
      await Promise.all([refreshAll(), loadCatalog()]);
    } finally {
      setRefreshingAll(false);
    }
  };

  const totalInstalledThemes = userInstalledPlugins.length + builtinPacks.length;

  const equippedSlots = [
    { id: 'themes', label: '主题', val: activeThemeLabel, equipped: Boolean(activeThemeLabel) },
    { id: 'wallpapers', label: '壁纸', val: activeWallpaperLabel || '未选', equipped: Boolean(activeWallpaperLabel) },
    { id: 'pet', label: '桌宠', val: activePetLabel || '关闭', equipped: Boolean(activePetLabel) },
    { id: 'editor', label: '字体光标', val: activeEditorLabel || '默认', equipped: Boolean(activeEditorLabel) },
    { id: 'splash-sound', label: '开屏音效', val: activeSplashSoundLabel || '关闭', equipped: Boolean(activeSplashSoundLabel) },
    { id: 'cli-hud', label: '终端扩展', val: activeTerminalLabel || '未配', equipped: Boolean(activeTerminalLabel) },
  ];

  const slotTitleById = useMemo(
    () => new Map(equippedSlots.map((s) => [s.id, `${s.label}：${s.val}`])),
    [equippedSlots],
  );
  const advancedModules = useMemo(
    () => APPEARANCE_MODULES.filter((m) => m.id !== 'pet' && m.id !== 'themes'),
    [],
  );
  const equippedRemovable = equippedSlots.filter((s) => s.equipped);

  return (
    <main className="ohlao-inset-pane" aria-label="外观与桌宠">
      {/* Streamlined 2-stage hero bar (桌宠 | 主题与工坊) + 高级外观 drawer trigger */}
      <div className="hub-topbar">
        <div className="hub-topbar-title">
          <Sparkles size={16} strokeWidth={1.9} />
          <span>外观与桌宠</span>
        </div>

        <div className="hub-seg-nav" role="tablist" aria-label="桌宠与主题切换">
          {(['pet', 'themes'] as const).map((id) => {
            const m = APPEARANCE_MODULES.find((item) => item.id === id)!;
            const Icon = m.icon;
            const active = heroTab === id;
            const hasActive = equippedDotMap[m.id];
            return (
              <button
                key={m.id}
                type="button"
                role="tab"
                aria-selected={active}
                title={slotTitleById.get(m.id) || m.label}
                className={`hub-seg-btn${active ? ' active' : ''}`}
                onClick={() => setDiyItem(m.id)}
              >
                <Icon size={13} strokeWidth={1.9} />
                <span>{id === 'themes' ? '外观 DIY' : '桌宠'}</span>
                {hasActive && <span className="ohlao-dot ok" aria-hidden="true" />}
              </button>
            );
          })}
        </div>

        <div className="app-topbar-actions">
          <UiButton
            variant={isAdvancedModule ? 'primary' : 'outline'}
            size="sm"
            title="壁纸、字体光标、开机音效、Antigravity 侧栏与 CLI 状态栏"
            onClick={() => setDiyItem(isAdvancedModule ? heroTab : 'wallpapers')}
          >
            <SlidersHorizontal size={13} strokeWidth={1.9} />
            <span>高级外观</span>
          </UiButton>
          <UiButton
            variant="ghost"
            size="sm"
            loading={refreshingAll}
            title="刷新主题目录与同步状态"
            aria-label="刷新"
            onClick={() => void handleRefreshAll()}
          >
            {!refreshingAll && <RefreshCw size={13} strokeWidth={1.9} />}
          </UiButton>
          <UiButton
            variant="outline"
            size="sm"
            title="将主题、壁纸、桌宠或终端配置投稿至创意工坊"
            onClick={() => setWorkshopPublishOpen(true)}
          >
            <Upload size={13} strokeWidth={1.9} />
            <span>投稿工坊</span>
          </UiButton>
          <div className="app-more-wrap" ref={moreMenuRef}>
            <UiButton
              variant={moreMenuOpen ? 'outline' : 'ghost'}
              size="sm"
              aria-expanded={moreMenuOpen}
              aria-haspopup="menu"
              title="已装扮管理与还原默认"
              onClick={() => setMoreMenuOpen((v) => !v)}
            >
              <MoreHorizontal size={14} strokeWidth={2} />
            </UiButton>
            {moreMenuOpen && (
              <div className="app-more-menu" role="menu">
                <div className="app-more-label">高级外观抽屉</div>
                {advancedModules.map((m) => {
                  const Icon = m.icon;
                  const active = activeModule.id === m.id;
                  return (
                    <button
                      key={m.id}
                      type="button"
                      role="menuitem"
                      className={`app-more-item${active ? ' is-active' : ''}`}
                      onClick={() => {
                        setDiyItem(m.id);
                        setMoreMenuOpen(false);
                      }}
                    >
                      <Icon size={13} strokeWidth={1.9} />
                      <span>{m.label}</span>
                      {equippedDotMap[m.id] && <span className="ohlao-dot ok" />}
                    </button>
                  );
                })}
                {equippedRemovable.length > 0 && (
                  <>
                    <div className="app-more-sep" />
                    <div className="app-more-label">快速卸下当前装扮</div>
                    {equippedRemovable.map((slot) => (
                      <button
                        key={slot.id}
                        type="button"
                        role="menuitem"
                        className="app-more-item"
                        onClick={() => {
                          setMoreMenuOpen(false);
                          void handleUnequipSlot(slot.id);
                        }}
                      >
                        <X size={13} strokeWidth={2} />
                        <span>卸下{slot.label}（{slot.val}）</span>
                      </button>
                    ))}
                  </>
                )}
                {(liveSkinTheme || liveWallpaper) && (
                  <>
                    <div className="app-more-sep" />
                    <button
                      type="button"
                      role="menuitem"
                      className="app-more-item"
                      onClick={() => {
                        applyLiveSkinTheme(null);
                        applyLiveWallpaper(null);
                        setMoreMenuOpen(false);
                        pushToast({ text: '已恢复默认外观', tone: 'ok' });
                      }}
                    >
                      <RotateCcw size={13} strokeWidth={1.9} />
                      <span>恢复默认外观</span>
                    </button>
                  </>
                )}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* 按端 DIY 为主段：适用端勾选器退役，点端进详情换装；素材在素材库 tab */}
      <SkinApplyReceiptBar items={lastReceipt} />

      <div className="diy-stage-body">
          {/* Hero Stage 1: 按端 DIY（主段）— 点端看方法/侵入/官方属性，工坊退素材库 */}
          {heroTab === 'themes' && themeTab === 'clients' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12, paddingBottom: 14 }}>
              <div className="app-toolbar">
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', flex: 1 }}>
                  <div className="app-tab-group" role="tablist" aria-label="外观组织方式">
                    <button type="button" role="tab" aria-selected={true} className="app-tab-btn active" onClick={() => setThemeTab('clients')}>
                      <Layers size={13} strokeWidth={1.9} />
                      <span>按端 DIY</span>
                    </button>
                    <button type="button" role="tab" aria-selected={false} className="app-tab-btn" onClick={() => setThemeTab('installed')}>
                      <Palette size={13} strokeWidth={1.9} />
                      <span>素材库 · 已安装 ({totalInstalledThemes})</span>
                    </button>
                    <button type="button" role="tab" aria-selected={false} className="app-tab-btn" onClick={() => setThemeTab('workshop')}>
                      <Store size={13} strokeWidth={1.9} />
                      <span>素材库 · 工坊 ({allCommunityItems.length})</span>
                    </button>
                  </div>
                </div>
              </div>
              <ClientDiyWall />
            </div>
          )}

          {/* Hero Stage 1b: 素材库 · 已安装（原主题平铺降级为素材） */}
          {heroTab === 'themes' && themeTab === 'installed' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12, paddingBottom: 14 }}>
              <div className="app-toolbar">
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', flex: 1 }}>
                  <div className="app-tab-group" role="tablist" aria-label="外观组织方式">
                    <button type="button" role="tab" aria-selected={false} className="app-tab-btn" onClick={() => setThemeTab('clients')}>
                      <Layers size={13} strokeWidth={1.9} />
                      <span>按端 DIY</span>
                    </button>
                    <button
                      type="button"
                      role="tab"
                      aria-selected={themeTab === 'installed'}
                      className="app-tab-btn active"
                      onClick={() => setThemeTab('installed')}
                    >
                      <Palette size={13} strokeWidth={1.9} />
                      <span>素材库 · 已安装 ({totalInstalledThemes})</span>
                    </button>
                    <button
                      type="button"
                      role="tab"
                      aria-selected={false}
                      className="app-tab-btn"
                      onClick={() => setThemeTab('workshop')}
                    >
                      <Store size={13} strokeWidth={1.9} />
                      <span>素材库 · 工坊 ({allCommunityItems.length})</span>
                    </button>
                  </div>
                  <div className="app-search-wrap">
                    <Search size={14} className="app-search-icon" />
                    <input
                      type="text"
                      className="app-search-inp"
                      value={searchQuery}
                      placeholder="搜索已装主题…"
                      onChange={(e) => setSearchQuery(e.target.value)}
                    />
                  </div>
                </div>
              </div>

              <div className="app-gallery-grid">
                {/* 1A. Installed community .agtheme themes — unified card format */}
                {filteredInstalledPlugins.map((pl) => {
                  const selVar = getSelectedVariant(pl);
                  const isPluginActive =
                    catalog?.activePluginId === pl.pluginId ||
                    Boolean(liveSkinTheme?.id.startsWith(`${pl.pluginId}:`));
                  const vars = pl.variants ?? [];
                  const guideForThis = lastGuide?.pluginId === pl.pluginId ? lastGuide : null;

                  const card = (
                    <article
                      key={isPluginActive ? undefined : pl.pluginId}
                      className={`app-item-card${isPluginActive ? ' is-installed' : ''}`}
                    >
                      <div className="app-card-media">
                        <ThemeArtworkCover
                          coverUrl={selVar?.coverUrl || pl.coverUrl}
                          coverRendering={selVar?.coverRendering || pl.coverRendering}
                          alt={pl.displayName || pl.name}
                          swatches={selVar?.swatches}
                          mode={selVar?.mode}
                          badgeText=".agtheme"
                        />
                        <div className="app-card-media-badges">
                          <UiBadge variant="compound" prefix=".agtheme" tone="info">
                            {selVar?.mode === 'light' ? '浅色' : '深色'}
                          </UiBadge>
                          {vars.length > 1 && (
                            <UiBadge variant="quiet" tone="neutral">{vars.length} 变体</UiBadge>
                          )}
                        </div>
                      </div>

                      <div className="app-card-body">
                        <div className="app-card-title-row">
                          <span className="app-card-name" title={pl.displayName || pl.name}>
                            {pl.displayName || pl.name}
                          </span>
                          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 5, flexShrink: 0 }}>
                            {isPluginActive && <UiBadge variant="dot" tone="success">使用中</UiBadge>}
                            {pl.version && <UiBadge variant="quiet" mono tone="neutral">v{pl.version}</UiBadge>}
                          </div>
                        </div>

                        {pl.description && <div className="app-card-summary">{pl.description}</div>}

                        {vars.length > 1 && (
                          <div className="app-card-variants" role="radiogroup" aria-label={`${pl.displayName} 变体`}>
                            {vars.map((v) => {
                              const selected = selVar?.id === v.id;
                              return (
                                <button
                                  key={v.id}
                                  type="button"
                                  role="radio"
                                  aria-checked={selected}
                                  className={`app-card-var-pill${selected ? ' is-selected' : ''}`}
                                  onClick={() => setPickedVariants((prev) => ({ ...prev, [pl.pluginId]: v.id }))}
                                >
                                  {v.swatches?.[2] && (
                                    <span className="app-card-var-dot" style={{ background: v.swatches[2] }} />
                                  )}
                                  <span>{v.label}</span>
                                </button>
                              );
                            })}
                          </div>
                        )}

                        {(guideForThis || (isPluginActive && selVar)) && (
                          <div className="app-card-guide-inline">
                            <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                              AG 预设：{guideForThis?.variantLabel || selVar?.label}
                            </span>
                            <button
                              type="button"
                              className="ohlao-icon-btn"
                              style={{ width: 22, height: 22 }}
                              title="复制 Antigravity 预设名"
                              onClick={() => void handleCopyPresetName(guideForThis?.variantLabel || selVar?.label || '')}
                            >
                              <Copy size={11} />
                            </button>
                          </div>
                        )}

                        <div className="app-card-foot">
                          <span className="app-card-meta">{pl.authorName || '开源主题'}</span>
                          <div style={{ display: 'inline-flex', gap: 6 }}>
                            <UiButton
                              variant="ghost"
                              size="sm"
                              title="卸载此主题"
                              loading={busyId === `rm:${pl.pluginId}`}
                              onClick={() => void handleUninstallPlugin(pl)}
                            >
                              {busyId !== `rm:${pl.pluginId}` && <Trash2 size={13} strokeWidth={1.9} />}
                            </UiButton>
                            {selVar && (
                              <UiButton
                                variant={isPluginActive ? 'outline' : 'primary'}
                                size="sm"
                                loading={busyId === `act:${pl.pluginId}`}
                                onClick={() => void handleActivatePlugin(pl, selVar.id)}
                              >
                                {busyId !== `act:${pl.pluginId}` && isPluginActive && <Check size={12} strokeWidth={2.2} />}
                                <span>{isPluginActive && catalog?.activeVariantId === selVar.id ? '重新应用' : '立即启用'}</span>
                              </UiButton>
                            )}
                          </div>
                        </div>
                      </div>
                    </article>
                  );

                  return isPluginActive ? (
                    <UiGlowBorder
                      key={pl.pluginId}
                      intensity="subtle"
                      trigger="hover"
                      frame="flush"
                      className="app-card-glow"
                    >
                      {card}
                    </UiGlowBorder>
                  ) : (
                    card
                  );
                })}

                {/* 1B. All built-in OHLAO Craft & Open-Source Classic themes — IDENTICAL card layout */}
                {filteredBuiltinPacks.map((pack) => {
                  const isActive = liveSkinTheme?.id === pack.id || (!liveSkinTheme && activePackId === pack.id);
                  const card = (
                    <article key={isActive ? undefined : pack.id} className={`app-item-card${isActive ? ' is-installed' : ''}`}>
                      <div className="app-card-media">
                        <ThemeMiniPreview
                          swatches={[pack.background, pack.surface, pack.accent, pack.foreground]}
                          mode={pack.mode}
                        />
                        <div className="app-card-media-badges">
                          <UiBadge
                            variant="compound"
                            prefix={pack.category === 'opensource' ? '开源经典' : '内置经典'}
                            tone="neutral"
                          >
                            {pack.mode === 'dark' ? '深色' : '浅色'}
                          </UiBadge>
                        </div>
                      </div>

                      <div className="app-card-body">
                        <div className="app-card-title-row">
                          <span className="app-card-name">{pack.name}</span>
                          {isActive && <UiBadge variant="dot" tone="success">使用中</UiBadge>}
                        </div>
                        <div className="app-card-summary">{pack.desc || pack.subtitle}</div>
                        <div className="app-card-foot">
                          <span className="app-card-meta">{pack.author || 'Craft Studio'}</span>
                          <UiButton
                            variant={isActive ? 'outline' : 'primary'}
                            size="sm"
                            loading={busyId === `pack:${pack.id}`}
                            onClick={() => void handleApplyPack(pack)}
                          >
                            {isActive ? '重新应用' : '立即启用'}
                          </UiButton>
                        </div>
                      </div>
                    </article>
                  );

                  return isActive ? (
                    <UiGlowBorder
                      key={pack.id}
                      intensity="subtle"
                      trigger="hover"
                      frame="flush"
                      className="app-card-glow"
                    >
                      {card}
                    </UiGlowBorder>
                  ) : (
                    card
                  );
                })}
              </div>

              {/* Inline Palette Fine-Tune Disclosure (keeps all existing custom accent & eyedropper features) */}
              <div className="diy-disclosure">
                <button
                  type="button"
                  className="diy-disclosure-sum"
                  aria-expanded={paletteTuneOpen}
                  onClick={() => setPaletteTuneOpen((v) => !v)}
                >
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                    <SlidersHorizontal size={14} strokeWidth={1.9} />
                    <span>微调当前主题强调色 / 按图吸色（进阶）</span>
                  </span>
                  {paletteTuneOpen ? <ChevronUp size={15} /> : <ChevronDown size={15} />}
                </button>
                {paletteTuneOpen && (
                  <div className="diy-disclosure-body">
                    <PalettesPanel />
                  </div>
                )}
              </div>
            </div>
          )}

          {/* Hero Stage 1b: 创意工坊 */}
          {heroTab === 'themes' && themeTab === 'workshop' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12, paddingBottom: 14 }}>
              <div className="diy-actions-row" style={{ width: '100%' }}>
                <input
                  ref={fileInputRef}
                  type="file"
                  accept=".agtheme,.zip,application/zip"
                  style={{ display: 'none' }}
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (file) void handleImportFile(file);
                    e.target.value = '';
                  }}
                />
                <UiButton
                  variant="outline"
                  size="sm"
                  className="agtheme-nowrap-btn"
                  loading={importing}
                  onClick={() => fileInputRef.current?.click()}
                >
                  {!importing && <Upload size={13} strokeWidth={1.9} />}
                  <span>导入 .agtheme</span>
                </UiButton>
                <div className="agtheme-repo-row">
                  <input
                    type="text"
                    className="diy-input"
                    value={repoUrl}
                    placeholder="粘贴任意 GitHub 主题仓链接，如 https://github.com/itwanger/agy-dunhuang-theme"
                    onChange={(e) => setRepoUrl(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') void handleInstallGitHubRepo();
                    }}
                  />
                  <UiButton
                    variant="primary"
                    size="sm"
                    className="agtheme-nowrap-btn"
                    loading={busyId === 'github-direct'}
                    onClick={() => void handleInstallGitHubRepo()}
                  >
                    {busyId !== 'github-direct' && <GitBranch size={13} strokeWidth={1.9} />}
                    <span>直装</span>
                  </UiButton>
                </div>
              </div>

              <div className="app-toolbar">
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', flex: 1 }}>
                  <div className="app-tab-group" role="tablist" aria-label="外观组织方式">
                    <button type="button" role="tab" aria-selected={false} className="app-tab-btn" onClick={() => setThemeTab('clients')}>
                      <Layers size={13} strokeWidth={1.9} />
                      <span>按端 DIY</span>
                    </button>
                    <button
                      type="button"
                      role="tab"
                      aria-selected={false}
                      className="app-tab-btn"
                      onClick={() => setThemeTab('installed')}
                    >
                      <Palette size={13} strokeWidth={1.9} />
                      <span>素材库 · 已安装 ({totalInstalledThemes})</span>
                    </button>
                    <button
                      type="button"
                      role="tab"
                      aria-selected={true}
                      className="app-tab-btn active"
                      onClick={() => setThemeTab('workshop')}
                    >
                      <Store size={13} strokeWidth={1.9} />
                      <span>素材库 · 工坊 ({allCommunityItems.length})</span>
                    </button>
                  </div>
                  <div className="app-search-wrap">
                    <Search size={14} className="app-search-icon" />
                    <input
                      type="text"
                      className="app-search-inp"
                      value={searchQuery}
                      placeholder="搜索工坊素材或作者…"
                      onChange={(e) => setSearchQuery(e.target.value)}
                    />
                  </div>
                  <div className="app-tab-group" role="tablist" aria-label="工坊主题筛选">
                    <button
                      type="button"
                      className={`app-tab-btn${workshopFilter === 'all' ? ' active' : ''}`}
                      onClick={() => setWorkshopFilter('all')}
                    >
                      全部 ({allCommunityItems.length})
                    </button>
                    <button
                      type="button"
                      className={`app-tab-btn${workshopFilter === 'uninstalled' ? ' active' : ''}`}
                      onClick={() => setWorkshopFilter('uninstalled')}
                    >
                      未安装 ({uninstalledCount})
                    </button>
                  </div>
                </div>
                <UiButton variant="ghost" size="sm" loading={catalogLoading} onClick={() => void loadCatalog()}>
                  {!catalogLoading && <RefreshCw size={13} strokeWidth={1.9} />}
                  <span>刷新素材</span>
                </UiButton>
              </div>

              {filteredWorkshopItems.length === 0 && !catalogLoading ? (
                <UiEmptyState title="未找到匹配的工坊素材" illustration="search" />
              ) : (
                <div className="app-gallery-grid">
                  {filteredWorkshopItems.map((item) => {
                    const matchedInstalled = userInstalledPlugins.find((p) => p.pluginId === item.pluginId);
                    const isActive =
                      catalog?.activePluginId === item.pluginId ||
                      Boolean(liveSkinTheme?.id.startsWith(`${item.pluginId}:`));
                    return (
                      <article key={item.id} className={`app-item-card${matchedInstalled ? ' is-installed' : ''}`}>
                        <div className="app-card-media">
                          <ThemeArtworkCover
                            coverUrl={item.coverUrl || item.coverDarkUrl || item.coverLightUrl}
                            coverRendering={item.coverRendering}
                            alt={item.displayName || item.name}
                            swatches={item.variants?.[0]?.swatches || item.swatches}
                            mode={item.variants?.[0]?.mode || 'dark'}
                            badgeText=".agtheme"
                          />
                          <div className="app-card-media-badges">
                            <UiBadge variant="compound" prefix=".agtheme" tone="neutral">
                              {(item.variants?.length ?? 1) > 1 ? `${item.variants?.length} 变体` : '单模式'}
                            </UiBadge>
                          </div>
                        </div>

                        <div className="app-card-body">
                          <div className="app-card-title-row">
                            <span className="app-card-name" title={item.displayName || item.name}>
                              {item.displayName || item.name}
                            </span>
                            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 5, flexShrink: 0 }}>
                              {isActive ? (
                                <UiBadge variant="dot" tone="success">使用中</UiBadge>
                              ) : matchedInstalled ? (
                                <UiBadge variant="dot" tone="success">已安装</UiBadge>
                              ) : null}
                              {item.version && (
                                <UiBadge variant="quiet" mono tone="neutral">v{item.version}</UiBadge>
                              )}
                            </div>
                          </div>
                          {item.description && <div className="app-card-summary">{item.description}</div>}
                          <div className="app-card-foot">
                            <span className="app-card-meta">作者：{item.authorName || '开源社区'}</span>
                            <div style={{ display: 'inline-flex', gap: 6 }}>
                              {item.homepage && (
                                <UiButton variant="ghost" size="sm" onClick={() => openExternalUrl(item.homepage!)}>
                                  原仓
                                </UiButton>
                              )}
                              {matchedInstalled ? (
                                <UiButton
                                  variant="outline"
                                  size="sm"
                                  loading={busyId === `act:${matchedInstalled.pluginId}`}
                                  onClick={() => void handleActivatePlugin(matchedInstalled)}
                                >
                                  {isActive ? '重新应用' : '启用'}
                                </UiButton>
                              ) : (
                                <UiButton
                                  variant="primary"
                                  size="sm"
                                  loading={busyId === `inst:${item.id}`}
                                  onClick={() => void handleInstallCommunity(item)}
                                >
                                  安装并启用
                                </UiButton>
                              )}
                            </div>
                          </div>
                        </div>
                      </article>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {/* Hero Stage 2: 桌宠（3D 动态 · 像素 · Live2D · 创意工坊） */}
          {heroTab === 'pet' && <MascotPanel />}
        </div>

      {/* Right-side Advanced Appearance Drawer (壁纸 / 字体光标 / 开机音效 / AG 侧栏 / CLI HUD) */}
      {isAdvancedModule && (
        <div
          className="app-adv-backdrop"
          role="dialog"
          aria-modal="true"
          aria-label="高级外观微调"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setDiyItem(heroTab);
          }}
        >
          <aside className="app-adv-drawer">
            <div className="app-adv-head">
              <div className="app-adv-title">
                <SlidersHorizontal size={15} strokeWidth={1.9} />
                <span>高级外观微调</span>
              </div>
              <button
                type="button"
                className="ohlao-icon-btn"
                aria-label="关闭高级外观抽屉"
                onClick={() => setDiyItem(heroTab)}
              >
                <X size={15} />
              </button>
            </div>

            <div className="app-adv-tabs" role="tablist" aria-label="高级外观模块">
              {advancedModules.map((m) => {
                const Icon = m.icon;
                const active = activeModule.id === m.id;
                return (
                  <button
                    key={m.id}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    className={`app-adv-tab${active ? ' active' : ''}`}
                    onClick={() => setDiyItem(m.id)}
                  >
                    <Icon size={13} strokeWidth={1.9} />
                    <span>{m.label}</span>
                  </button>
                );
              })}
            </div>

            <div className="app-adv-body">
              {activeModule.pickerScope && <CompactTargetPicker scopeFilter={activeModule.pickerScope} />}
              {activeModule.id === 'wallpapers' && <WallpapersPanel />}
              {activeModule.id === 'editor' && <EditorFeelPanel />}
              {activeModule.id === 'splash-sound' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                  <SplashPanel />
                  <StatuslineSoundPanel mode="sound" />
                </div>
              )}
              {activeModule.id === 'ag-sidebar' && <AgThemePanel />}
              {activeModule.id === 'cli-hud' && <StatuslineSoundPanel mode="cli" />}
            </div>
          </aside>
        </div>
      )}
    </main>
  );
}
