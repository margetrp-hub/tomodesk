import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Film,
  GitBranch,
  Image,
  Layers,
  Monitor,
  MoreHorizontal,
  Palette,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Store,
  Terminal,
  Trash2,
  Type,
  Upload,
} from 'lucide-react';
import {
  ALL_BUNDLES,
  DEFAULT_FONTS,
  UiAppearancePicker,
  UiBadge,
  UiButton,
  UiEmptyState,
  withThemeTransition,
} from '@ai-design-system/react/core';
import { UiDrawer, UiDropdownMenu, UiTabs, type UiMenuItem } from '@ai-design-system/react/primitives';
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
  CORE_SKIN_PACK_IDS,
  type CraftSkinPack,
  type SkinReceiptItem,
  type WorkshopItemFull,
  type WorkshopListResp,
  getInstalledMascotIdSet,
  getInstalledPackIdSet,
  getInstalledWallpaperIdSet,
  refreshMascotPack,
  useCustomMascots,
  useMascotPack,
  useSkinsStudio,
} from './diy/diyStore';
import { useApp } from '@/store/AppContext';
import './diy/DiyPanels.css';
import './DiyStudioPage.css';
import './AppearancePage.css';

type HeroSection = 'app-theme' | 'themes' | 'pet' | 'workshop';
type ClientThemeSubTab = 'clients' | 'installed';
type WorkshopCategory = 'all' | 'theme' | 'mascot' | 'wallpaper' | 'terminal';
type WorkshopInstallFilter = 'all' | 'uninstalled';

const CURATED_APP_PACK_IDS = ['paper', 'liquid', 'frost-gold', 'ink'] as const;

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
    id: 'wallpapers',
    group: '全端通用',
    label: '壁纸',
    sub: '主页与对话背景',
    pickerScope: 'wallpaper',
    icon: Image,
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
    label: '开屏与音效',
    sub: '开屏剧场与事件音效',
    pickerScope: 'splash',
    icon: Film,
  },
  {
    id: 'ag-sidebar',
    group: '终端专属',
    label: 'Antigravity 侧栏',
    sub: '动态侧栏与打包导出',
    scopeBadge: '仅 Antigravity',
    icon: Layers,
  },
  {
    id: 'cli-hud',
    group: '终端专属',
    label: '终端状态栏',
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
      className={`ui-media-thumb app-real-cover${coverRendering === 'pixelated' ? ' is-pixelated' : ''}`}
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
    appearance,
    resolvedMode,
    setAppearance,
    applyAppearanceBundle,
    resetAppearance,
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
    workshopRevision,
  } = useSkinsStudio();
  const customMascots = useCustomMascots();
  const portraitPack = useMascotPack();

  const isAdvancedModule =
    diyItem === 'wallpapers' ||
    diyItem === 'editor' ||
    diyItem === 'splash-sound' ||
    diyItem === 'ag-sidebar' ||
    diyItem === 'cli-hud';

  const activeAdvancedModule = useMemo(
    () => APPEARANCE_MODULES.find((m) => m.id === diyItem) ?? APPEARANCE_MODULES[0],
    [diyItem],
  );

  const [lastHeroSection, setLastHeroSection] = useState<HeroSection>('themes');
  const heroSection: HeroSection =
    diyItem === 'app-theme' || diyItem === 'themes' || diyItem === 'pet' || diyItem === 'workshop'
      ? diyItem
      : lastHeroSection;

  useEffect(() => {
    if (diyItem === 'app-theme' || diyItem === 'themes' || diyItem === 'pet' || diyItem === 'workshop') {
      setLastHeroSection(diyItem);
    }
  }, [diyItem]);

  const fileInputRef = useRef<HTMLInputElement>(null);
  const [clientThemeSub, setClientThemeSub] = useState<ClientThemeSubTab>('clients');
  const [workshopCat, setWorkshopCat] = useState<WorkshopCategory>('all');
  const [workshopFilter, setWorkshopFilter] = useState<WorkshopInstallFilter>('all');
  const [searchQuery, setSearchQuery] = useState('');
  const [paletteTuneOpen, setPaletteTuneOpen] = useState(false);

  const [catalog, setCatalog] = useState<AgThemeCatalogResp | null>(null);
  const [catalogLoading, setCatalogLoading] = useState(false);
  const [workshopItems, setWorkshopItems] = useState<WorkshopItemFull[]>([]);
  const [workshopLoading, setWorkshopLoading] = useState(false);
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

  // Listen for cross-panel jump into Workshop with a preselected category
  useEffect(() => {
    const onOpenWorkshop = (ev: Event) => {
      const cat = (ev as CustomEvent<{ category?: WorkshopCategory }>).detail?.category;
      if (cat && ['all', 'theme', 'mascot', 'wallpaper', 'terminal'].includes(cat)) {
        setWorkshopCat(cat);
      }
      setDiyItem('workshop');
    };
    window.addEventListener('ohlao:open-workshop', onOpenWorkshop);
    return () => window.removeEventListener('ohlao:open-workshop', onOpenWorkshop);
  }, [setDiyItem]);

  // Curated 4 assistant themes (compatible across CraftUI 27.101.1 & 27.102.2)
  const curatedAppBundles = useMemo(() => {
    const list = CURATED_APP_PACK_IDS
      .map((id) => ALL_BUNDLES.find((b) => b.id === id || b.packId === id))
      .filter((b): b is (typeof ALL_BUNDLES)[number] => Boolean(b));
    return list.length > 0 ? list : ALL_BUNDLES.slice(0, 4);
  }, []);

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

  const loadWorkshopCatalog = useCallback(async () => {
    setWorkshopLoading(true);
    try {
      const res = await apiGet<WorkshopListResp>('/api/workshop/items?app=all&includeCatalog=1');
      setWorkshopItems(Array.isArray(res?.items) ? res.items : []);
    } catch {
      setWorkshopItems([]);
    } finally {
      setWorkshopLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadCatalog();
    void loadWorkshopCatalog();
  }, [loadCatalog, loadWorkshopCatalog, workshopRevision]);

  const userInstalledPlugins = useMemo(
    () => (catalog?.installed ?? []).filter((pl) => !pl.isOhlaoManaged),
    [catalog?.installed],
  );
  const installedPluginIds = useMemo(
    () => new Set(userInstalledPlugins.map((p) => p.pluginId)),
    [userInstalledPlugins],
  );

  const corePackSet = useMemo(
    () => new Set<string>(skinsState?.corePackIds?.length ? skinsState.corePackIds : CORE_SKIN_PACK_IDS),
    [skinsState?.corePackIds],
  );
  const installedPackSet = useMemo(() => getInstalledPackIdSet(skinsState), [skinsState]);
  const installedWPSet = useMemo(() => getInstalledWallpaperIdSet(skinsState), [skinsState]);
  const installedMascotSet = useMemo(() => getInstalledMascotIdSet(skinsState), [skinsState]);

  const installedBuiltinPacks = useMemo(
    () => (skinsState?.packs ?? []).filter((p) => installedPackSet.has(p.id)),
    [skinsState?.packs, installedPackSet],
  );
  const activePackId = diy.packId || skinsState?.activePack || '';

  const filteredInstalledPlugins = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return userInstalledPlugins.filter((pl) => {
      if (!q) return true;
      const hay = `${pl.displayName || ''} ${pl.name || ''} ${pl.pluginId} ${pl.authorName || ''}`.toLowerCase();
      return hay.includes(q);
    });
  }, [userInstalledPlugins, searchQuery]);

  const filteredInstalledPacks = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return installedBuiltinPacks.filter((p) => {
      if (!q) return true;
      const hay = `${p.name} ${p.subtitle || ''} ${p.desc || ''} ${p.author || ''} ${p.id}`.toLowerCase();
      return hay.includes(q);
    });
  }, [installedBuiltinPacks, searchQuery]);

  // Split unified Workshop catalog into clean categories (avoiding duplicate .agtheme cards)
  const communityAgThemes = catalog?.community ?? [];
  const workshopThemePacks = useMemo(
    () => workshopItems.filter((it) => it.kind === 'theme' || it.id.startsWith('theme-pack:')),
    [workshopItems],
  );
  const workshopMascotItems = useMemo(
    () =>
      workshopItems.filter(
        (it) =>
          it.kind === 'mascot' ||
          it.kind === 'pet-skin' ||
          it.kind === 'pet-motion' ||
          it.id.startsWith('mascot-pack:'),
      ),
    [workshopItems],
  );
  const workshopWallpaperItems = useMemo(
    () =>
      workshopItems.filter(
        (it) => it.kind === 'wallpaper' || it.kind === 'background' || it.id.startsWith('wallpaper-pack:'),
      ),
    [workshopItems],
  );
  const workshopTerminalItems = useMemo(
    () =>
      workshopItems.filter((it) =>
        ['terminal', 'terminal-diy', 'statusline-preset', 'splash', 'sound', 'prompt'].includes(it.kind),
      ),
    [workshopItems],
  );

  const isWorkshopItemInstalled = useCallback(
    (item: WorkshopItemFull): boolean => {
      if (item.packId && installedPackSet.has(item.packId)) return true;
      if (item.wallpaperId && installedWPSet.has(item.wallpaperId)) return true;
      if (item.mascotId && installedMascotSet.has(item.mascotId)) return true;
      if (item.installed) return true;
      return Boolean(skinsState?.installedWorkshopIds?.includes(item.id));
    },
    [installedPackSet, installedWPSet, installedMascotSet, skinsState?.installedWorkshopIds],
  );

  const matchesSearch = useCallback(
    (hay: string) => {
      const q = searchQuery.trim().toLowerCase();
      if (!q) return true;
      return hay.toLowerCase().includes(q);
    },
    [searchQuery],
  );

  const visibleAgThemes = useMemo(() => {
    if (workshopCat !== 'all' && workshopCat !== 'theme') return [];
    return communityAgThemes.filter((it) => {
      const inst = installedPluginIds.has(it.pluginId);
      if (workshopFilter === 'uninstalled' && inst) return false;
      return matchesSearch(`${it.displayName || ''} ${it.name || ''} ${it.authorName || ''} ${it.description || ''}`);
    });
  }, [workshopCat, communityAgThemes, installedPluginIds, workshopFilter, matchesSearch]);

  const visibleWsThemes = useMemo(() => {
    if (workshopCat !== 'all' && workshopCat !== 'theme') return [];
    return workshopThemePacks.filter((it) => {
      if (workshopFilter === 'uninstalled' && isWorkshopItemInstalled(it)) return false;
      return matchesSearch(`${it.name} ${it.summary || ''} ${it.author || ''} ${(it.tags ?? []).join(' ')}`);
    });
  }, [workshopCat, workshopThemePacks, workshopFilter, isWorkshopItemInstalled, matchesSearch]);

  const visibleWsMascots = useMemo(() => {
    if (workshopCat !== 'all' && workshopCat !== 'mascot') return [];
    return workshopMascotItems.filter((it) => {
      if (workshopFilter === 'uninstalled' && isWorkshopItemInstalled(it)) return false;
      return matchesSearch(`${it.name} ${it.summary || ''} ${it.author || ''} ${(it.tags ?? []).join(' ')}`);
    });
  }, [workshopCat, workshopMascotItems, workshopFilter, isWorkshopItemInstalled, matchesSearch]);

  const visibleWsWallpapers = useMemo(() => {
    if (workshopCat !== 'all' && workshopCat !== 'wallpaper') return [];
    return workshopWallpaperItems.filter((it) => {
      if (workshopFilter === 'uninstalled' && isWorkshopItemInstalled(it)) return false;
      return matchesSearch(`${it.name} ${it.summary || ''} ${it.author || ''} ${(it.tags ?? []).join(' ')}`);
    });
  }, [workshopCat, workshopWallpaperItems, workshopFilter, isWorkshopItemInstalled, matchesSearch]);

  const visibleWsTerminal = useMemo(() => {
    if (workshopCat !== 'all' && workshopCat !== 'terminal') return [];
    return workshopTerminalItems.filter((it) => {
      if (workshopFilter === 'uninstalled' && isWorkshopItemInstalled(it)) return false;
      return matchesSearch(`${it.name} ${it.summary || ''} ${it.author || ''} ${(it.tags ?? []).join(' ')}`);
    });
  }, [workshopCat, workshopTerminalItems, workshopFilter, isWorkshopItemInstalled, matchesSearch]);

  const totalWorkshopCount =
    communityAgThemes.length +
    workshopThemePacks.length +
    workshopMascotItems.length +
    workshopWallpaperItems.length +
    workshopTerminalItems.length;

  const visibleWorkshopTotal =
    visibleAgThemes.length +
    visibleWsThemes.length +
    visibleWsMascots.length +
    visibleWsWallpapers.length +
    visibleWsTerminal.length;

  const equippedDotMap = useMemo<Record<string, boolean>>(() => {
    const scopes = skinsState?.activeScopes ?? {};
    const hasPet =
      (diy.petType === '3d' && Boolean(diy.mascotEnabled)) ||
      diy.petType === 'pixel' ||
      (diy.petType === 'codex' && Boolean(diy.mascotEnabled));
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

  const activeThemeLabel = useMemo(() => {
    if (liveSkinTheme?.name) return liveSkinTheme.name;
    const foundPack = (skinsState?.packs ?? []).find((p) => p.id === activePackId);
    if (foundPack) return foundPack.name;
    const foundPlug = userInstalledPlugins.find((p) => p.pluginId === catalog?.activePluginId);
    return foundPlug?.displayName || activePackId || '默认';
  }, [liveSkinTheme?.name, skinsState?.packs, activePackId, userInstalledPlugins, catalog?.activePluginId]);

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
    if (pt === 'codex' && diy.mascotEnabled) return `Codex · ${diy.codexPetId || '精灵宠'}`;
    if (pt === 'pixel') {
      const name =
        userInstalledPlugins.find((p) => p.pluginId === diy.pixelPetPluginId)?.displayName ||
        diy.pixelPetPluginId ||
        'Antigravity';
      return `像素 · ${name}`;
    }
    return '';
  }, [diy.petType, diy.mascotEnabled, diy.mascotMember, diy.pixelPetPluginId, diy.codexPetId, customMascots, userInstalledPlugins]);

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
        pushToast({ text: '已卸下壁纸', tone: 'ok' });
        return;
      }
      if (slotId === 'pet') {
        await saveDiyScopes({
          diyPatch: {
            petType: 'off',
            mascotEnabled: false,
            desktopOverlay: false,
            composerPetDisabled: true,
            pixelPetPluginId: '',
            codexPetId: '',
          },
          applyNow: true,
        });
        pushToast({ text: '已关闭桌宠', tone: 'ok' });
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
            ? `已启用「${chosen.label}」（已同步其他 ${syncedN} 端）`
            : `已启用「${chosen.label}」`,
        tone: 'ok',
        durationMs: 4200,
      });
      window.dispatchEvent(new CustomEvent('ohlao:mascot-say', {
        detail: { line: `新主题「${chosen.label}」上身啦，好看吗？` },
      }));
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleInstallCommunityAgTheme = async (item: AgThemeCommunityItem) => {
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

  const handleInstallWorkshopItem = async (item: WorkshopItemFull, applyNow = true) => {
    setBusyId(`ws:${item.id}`);
    try {
      const targets =
        applyNow && !item.id.startsWith('mascot-pack:') && selectedTargets.length > 0
          ? selectedTargets
          : undefined;
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/workshop/install', {
        id: item.id,
        applyNow,
        ...(targets ? { targets } : {}),
      });
      if (res && res.ok === false) throw new Error(res.error || '安装失败');
      await Promise.all([refreshSkins(), loadWorkshopCatalog(), item.id.startsWith('mascot-pack:') ? refreshMascotPack() : Promise.resolve()]);
      if (applyNow && item.wallpaperId) {
        applyLiveWallpaper({
          src: authedUrl(`/api/skins/wallpaper-preview?id=${encodeURIComponent(item.wallpaperId)}`),
          opacity: diy.bgOpacity ?? 84,
          fit: diy.wallpaperFit || 'cover',
          label: item.name,
        });
      }
      pushToast({
        text: applyNow ? `已安装并启用「${item.name}」` : `已安装「${item.name}」到本地素材库`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyId('');
    }
  };

  const handleUninstallWorkshopItem = async (id: string, name: string) => {
    setBusyId(`wsrm:${id}`);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/workshop/uninstall', { id });
      if (res && res.ok === false) throw new Error(res.error || '卸载失败');
      if (id.startsWith('theme-pack:') && liveSkinTheme?.id === id.slice(11)) {
        applyLiveSkinTheme(null);
      }
      await Promise.all([refreshSkins(), loadWorkshopCatalog()]);
      pushToast({ text: `已卸载「${name}」（可随时在工坊重装）`, tone: 'ok' });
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
        setDiyItem('themes');
        setClientThemeSub('installed');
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
        setDiyItem('themes');
        setClientThemeSub('installed');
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
        text: `已启用「${pack.name}」（已同步 ${count} 端）`,
        tone: 'ok',
        durationMs: 4200,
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
      await Promise.all([refreshAll(), loadCatalog(), loadWorkshopCatalog()]);
    } finally {
      setRefreshingAll(false);
    }
  };

  const totalInstalledThemes = userInstalledPlugins.length + installedBuiltinPacks.length;

  const equippedRemovable = [
    { id: 'themes', label: '各端主题预览', val: activeThemeLabel, equipped: Boolean(liveSkinTheme) },
    { id: 'wallpapers', label: '壁纸', val: activeWallpaperLabel, equipped: Boolean(activeWallpaperLabel) },
    { id: 'pet', label: '桌宠', val: activePetLabel, equipped: Boolean(activePetLabel) },
  ].filter((s) => s.equipped);

  const moreMenuItems: UiMenuItem[] = [
    ...APPEARANCE_MODULES.map((m) => ({
      id: `adv:${m.id}`,
      label: equippedDotMap[m.id] ? `${m.label} · 已启用` : m.label,
    })),
    ...equippedRemovable.map((slot, idx) => ({
      id: `unequip:${slot.id}`,
      label: `卸下${slot.label}（${slot.val}）`,
      separator: idx === 0,
    })),
    ...(liveSkinTheme || liveWallpaper
      ? [{ id: 'reset-default', label: '恢复默认外观', separator: true, danger: true }]
      : []),
  ];

  const handleMoreMenuSelect = (id: string) => {
    if (id.startsWith('adv:')) {
      setDiyItem(id.slice(4));
    } else if (id.startsWith('unequip:')) {
      void handleUnequipSlot(id.slice(8));
    } else if (id === 'reset-default') {
      applyLiveSkinTheme(null);
      applyLiveWallpaper(null);
      pushToast({ text: '已恢复默认外观', tone: 'ok' });
    }
  };

  return (
    <main className="ohlao-inset-pane" aria-label="外观与桌宠">
      {/* Clean 4-Category Hero Bar: 助手主题 | 各端主题 | 桌宠 | 创意工坊 */}
      <div className="hub-topbar">
        <div className="hub-topbar-title">
          <Sparkles size={16} strokeWidth={1.9} />
          <span>外观与桌宠</span>
        </div>

        <UiTabs
          variant="segment"
          size="sm"
          hidePanels
          label="外观分类切换"
          value={heroSection}
          onValueChange={(v) => setDiyItem(v)}
          items={[
            { value: 'app-theme', label: '助手主题' },
            { value: 'themes', label: '各端主题' },
            { value: 'pet', label: '桌宠' },
            { value: 'workshop', label: '创意工坊', badge: totalWorkshopCount },
          ]}
        />

        <div className="app-topbar-actions">
          <UiButton
            variant={isAdvancedModule ? 'primary' : 'outline'}
            size="sm"
            title="壁纸、字体光标、开机音效、Antigravity 侧栏与 CLI 状态栏"
            onClick={() => setDiyItem(isAdvancedModule ? heroSection : 'wallpapers')}
          >
            <SlidersHorizontal size={13} strokeWidth={1.9} />
            <span>高级微调</span>
          </UiButton>
          <UiButton
            variant="ghost"
            size="sm"
            loading={refreshingAll}
            title="刷新目录与同步状态"
            aria-label="刷新"
            onClick={() => void handleRefreshAll()}
          >
            {!refreshingAll && <RefreshCw size={13} strokeWidth={1.9} />}
          </UiButton>
          <UiButton
            variant="outline"
            size="sm"
            title="投稿主题、壁纸、桌宠或终端配置至创意工坊"
            onClick={() => setWorkshopPublishOpen(true)}
          >
            <Upload size={13} strokeWidth={1.9} />
            <span>投稿</span>
          </UiButton>
          <UiDropdownMenu
            label="外观更多操作"
            items={moreMenuItems}
            onSelect={handleMoreMenuSelect}
            trigger={
              <UiButton variant="ghost" size="sm" title="高级模块与恢复默认" aria-label="高级模块与恢复默认">
                <MoreHorizontal size={14} strokeWidth={2} />
              </UiButton>
            }
          />
        </div>
      </div>

      <SkinApplyReceiptBar items={lastReceipt} />

      <div className="diy-stage-body">
        {/* Category 1: 助手本体主题（精选 4 款：温润纸墨 / 液态玻璃 / 黑金奢曜 / 极简工程） */}
        {heroSection === 'app-theme' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14, maxWidth: 920 }}>
            <div className="app-effect-strip">
              <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                <Monitor size={14} strokeWidth={1.9} />
                <span>
                  仅作用于 <strong>OHLAO 助手</strong> 界面本身；精选 4 套核心风格，保持纯净轻盈。
                </span>
              </div>
              {liveSkinTheme && (
                <UiButton
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    applyLiveSkinTheme(null);
                    pushToast({ text: '已退出外端主题预览，恢复助手原生风格', tone: 'ok' });
                  }}
                >
                  退出「{liveSkinTheme.name}」预览
                </UiButton>
              )}
            </div>

            <UiAppearancePicker
              inline
              locale="zh-CN"
              allowSystemMode
              adaptivePreview
              showReset
              mode={resolvedMode}
              modePreference={appearance.modePreference}
              design={appearance.design}
              palette={appearance.palette}
              pack={appearance.pack}
              glassVariant={appearance.glassVariant}
              transparency={appearance.transparency}
              decoration={appearance.decoration}
              font={appearance.font}
              fontSize={appearance.fontSize}
              density={appearance.density}
              bundles={curatedAppBundles}
              fonts={DEFAULT_FONTS}
              title="助手界面主题与通透度"
              className="cm-appearance-picker"
              onModePreferenceChange={(nextPref) => {
                applyLiveSkinTheme(null);
                setAppearance({ modePreference: nextPref, mode: nextPref });
              }}
              onModeChange={(nextMode) => {
                applyLiveSkinTheme(null);
                setAppearance({ mode: nextMode });
              }}
              onBundleSelect={(bundle) => {
                applyLiveSkinTheme(null);
                withThemeTransition(() => {
                  applyAppearanceBundle(bundle);
                });
              }}
              onDesignChange={(nextDesign) => {
                applyLiveSkinTheme(null);
                setAppearance({ design: nextDesign as typeof appearance.design });
              }}
              onPaletteChange={(nextPalette) => {
                applyLiveSkinTheme(null);
                setAppearance({ palette: nextPalette });
              }}
              onGlassVariantChange={(nextVariant) => setAppearance({ glassVariant: nextVariant })}
              onTransparencyChange={(nextTransparency) => setAppearance({ transparency: nextTransparency })}
              onDecorationChange={(nextDecoration) => setAppearance({ decoration: nextDecoration })}
              onFontChange={(nextFont) => setAppearance({ font: nextFont })}
              onFontSizeChange={(nextSize) => setAppearance({ fontSize: nextSize })}
              onDensityChange={(nextDensity) => {
                withThemeTransition(() => {
                  setAppearance({ density: nextDensity });
                });
              }}
              onReset={() => {
                applyLiveSkinTheme(null);
                withThemeTransition(() => resetAppearance());
                pushToast({ text: '已恢复助手默认外观', tone: 'ok' });
              }}
            />
          </div>
        )}

        {/* Category 2: 各端主题（按端装扮 + 已装主题库：仅 4 核心 + 工坊已装） */}
        {heroSection === 'themes' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12, paddingBottom: 14 }}>
            <div className="app-toolbar">
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', flex: 1 }}>
                <UiTabs
                  variant="segment"
                  size="sm"
                  hidePanels
                  label="各端主题视图"
                  value={clientThemeSub}
                  onValueChange={(v) => setClientThemeSub(v as ClientThemeSubTab)}
                  items={[
                    { value: 'clients', label: '按端装扮' },
                    { value: 'installed', label: '已装主题库', badge: totalInstalledThemes },
                  ]}
                />
                {clientThemeSub === 'installed' && (
                  <div className="app-search-wrap">
                    <Search size={14} className="app-search-icon" />
                    <input
                      type="text"
                      className="app-search-inp"
                      value={searchQuery}
                      placeholder="搜索已安装主题…"
                      onChange={(e) => setSearchQuery(e.target.value)}
                    />
                  </div>
                )}
              </div>
              <UiButton
                variant="outline"
                size="sm"
                onClick={() => {
                  setWorkshopCat('theme');
                  setDiyItem('workshop');
                }}
              >
                <Store size={13} strokeWidth={1.9} />
                <span>去工坊安装更多主题</span>
              </UiButton>
            </div>

            {clientThemeSub === 'clients' && <ClientDiyWall />}

            {clientThemeSub === 'installed' && (
              <>
                <div className="app-gallery-grid">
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
                            <span className="app-card-meta">{pl.authorName || '工坊主题'}</span>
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

                  {filteredInstalledPacks.map((pack) => {
                    const isActive = liveSkinTheme?.id === pack.id || (!liveSkinTheme && activePackId === pack.id);
                    const isCore = corePackSet.has(pack.id);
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
                              prefix={isCore ? '内置精选' : '工坊已装'}
                              tone={isCore ? 'neutral' : 'info'}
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
                            <div style={{ display: 'inline-flex', gap: 6 }}>
                              {!isCore && (
                                <UiButton
                                  variant="ghost"
                                  size="sm"
                                  title="卸载（可随时从工坊重新安装）"
                                  loading={busyId === `wsrm:theme-pack:${pack.id}`}
                                  onClick={() => void handleUninstallWorkshopItem(`theme-pack:${pack.id}`, pack.name)}
                                >
                                  {busyId !== `wsrm:theme-pack:${pack.id}` && <Trash2 size={13} strokeWidth={1.9} />}
                                </UiButton>
                              )}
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
              </>
            )}
          </div>
        )}

        {/* Category 3: 桌宠（仅内置 2 核心 + 工坊按需装卸 + 像素宠） */}
        {heroSection === 'pet' && <MascotPanel />}

        {/* Category 4: 统一创意工坊（各端主题 / 3D 桌宠 / 壁纸 / 终端组件 一站下载安装与卸载） */}
        {heroSection === 'workshop' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12, paddingBottom: 14 }}>
            <div className="app-toolbar">
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', flex: 1 }}>
                <UiTabs
                  variant="segment"
                  size="sm"
                  hidePanels
                  label="工坊分类"
                  value={workshopCat}
                  onValueChange={(v) => setWorkshopCat(v as WorkshopCategory)}
                  items={[
                    { value: 'all', label: '全部', badge: totalWorkshopCount },
                    { value: 'theme', label: '各端主题', badge: communityAgThemes.length + workshopThemePacks.length },
                    { value: 'mascot', label: '3D 桌宠', badge: workshopMascotItems.length },
                    { value: 'wallpaper', label: '壁纸', badge: workshopWallpaperItems.length },
                    { value: 'terminal', label: '终端组件', badge: workshopTerminalItems.length },
                  ]}
                />
                <div className="app-search-wrap">
                  <Search size={14} className="app-search-icon" />
                  <input
                    type="text"
                    className="app-search-inp"
                    value={searchQuery}
                    placeholder="搜索主题、桌宠、壁纸或作者…"
                    onChange={(e) => setSearchQuery(e.target.value)}
                  />
                </div>
                <UiTabs
                  variant="segment"
                  size="sm"
                  hidePanels
                  label="安装状态筛选"
                  value={workshopFilter}
                  onValueChange={(v) => setWorkshopFilter(v as WorkshopInstallFilter)}
                  items={[
                    { value: 'all', label: '全部' },
                    { value: 'uninstalled', label: '未安装' },
                  ]}
                />
              </div>
              <UiButton
                variant="ghost"
                size="sm"
                loading={catalogLoading || workshopLoading}
                onClick={() => void Promise.all([loadCatalog(), loadWorkshopCatalog()])}
              >
                {!(catalogLoading || workshopLoading) && <RefreshCw size={13} strokeWidth={1.9} />}
                <span>刷新工坊</span>
              </UiButton>
            </div>

            {(workshopCat === 'all' || workshopCat === 'theme') && (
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
            )}

            {visibleWorkshopTotal === 0 && !catalogLoading && !workshopLoading ? (
              <UiEmptyState title="未找到匹配的工坊素材" illustration="search" />
            ) : (
              <div className="app-gallery-grid">
                {/* A. Community .agtheme Themes */}
                {visibleAgThemes.map((item) => {
                  const matchedInstalled = userInstalledPlugins.find((p) => p.pluginId === item.pluginId);
                  const isActive =
                    catalog?.activePluginId === item.pluginId ||
                    Boolean(liveSkinTheme?.id.startsWith(`${item.pluginId}:`));
                  return (
                    <article key={`ag:${item.id}`} className={`app-item-card${matchedInstalled ? ' is-installed' : ''}`}>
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
                          <UiBadge variant="compound" prefix="AG 主题" tone="info">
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
                            {item.version && <UiBadge variant="quiet" mono tone="neutral">v{item.version}</UiBadge>}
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
                              <>
                                <UiButton
                                  variant="ghost"
                                  size="sm"
                                  title="卸载"
                                  loading={busyId === `rm:${matchedInstalled.pluginId}`}
                                  onClick={() => void handleUninstallPlugin(matchedInstalled)}
                                >
                                  {busyId !== `rm:${matchedInstalled.pluginId}` && <Trash2 size={13} />}
                                </UiButton>
                                <UiButton
                                  variant="outline"
                                  size="sm"
                                  loading={busyId === `act:${matchedInstalled.pluginId}`}
                                  onClick={() => void handleActivatePlugin(matchedInstalled)}
                                >
                                  {isActive ? '重新应用' : '启用'}
                                </UiButton>
                              </>
                            ) : (
                              <UiButton
                                variant="primary"
                                size="sm"
                                loading={busyId === `inst:${item.id}`}
                                onClick={() => void handleInstallCommunityAgTheme(item)}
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

                {/* B. Extended Multi-Client Theme Packs (Tokyo Night, Dracula, Catppuccin, Nord, Bento, Obsidian...) */}
                {visibleWsThemes.map((item) => {
                  const isInst = isWorkshopItemInstalled(item);
                  const isActive = Boolean(item.packId && (liveSkinTheme?.id === item.packId || activePackId === item.packId));
                  return (
                    <article key={item.id} className={`app-item-card${isInst ? ' is-installed' : ''}`}>
                      <div className="app-card-media">
                        <ThemeMiniPreview swatches={item.swatches} mode={item.mode} />
                        <div className="app-card-media-badges">
                          <UiBadge variant="compound" prefix="各端配色" tone="neutral">
                            {item.mode === 'light' ? '浅色' : '深色'}
                          </UiBadge>
                        </div>
                      </div>
                      <div className="app-card-body">
                        <div className="app-card-title-row">
                          <span className="app-card-name">{item.name}</span>
                          {isActive ? (
                            <UiBadge variant="dot" tone="success">使用中</UiBadge>
                          ) : isInst ? (
                            <UiBadge variant="quiet" tone="info">已安装</UiBadge>
                          ) : null}
                        </div>
                        {item.summary && <div className="app-card-summary">{item.summary}</div>}
                        <div className="app-card-foot">
                          <span className="app-card-meta">{item.author || '开源经典'}</span>
                          <div style={{ display: 'inline-flex', gap: 6 }}>
                            {isInst ? (
                              <>
                                <UiButton
                                  variant="ghost"
                                  size="sm"
                                  title="卸载"
                                  loading={busyId === `wsrm:${item.id}`}
                                  onClick={() => void handleUninstallWorkshopItem(item.id, item.name)}
                                >
                                  {busyId !== `wsrm:${item.id}` && <Trash2 size={13} />}
                                </UiButton>
                                <UiButton
                                  variant="outline"
                                  size="sm"
                                  loading={busyId === `ws:${item.id}`}
                                  onClick={() => void handleInstallWorkshopItem(item, true)}
                                >
                                  {isActive ? '重新应用' : '启用'}
                                </UiButton>
                              </>
                            ) : (
                              <UiButton
                                variant="primary"
                                size="sm"
                                loading={busyId === `ws:${item.id}`}
                                onClick={() => void handleInstallWorkshopItem(item, false)}
                              >
                                下载安装
                              </UiButton>
                            )}
                          </div>
                        </div>
                      </div>
                    </article>
                  );
                })}

                {/* C. 3D Mascot Roles */}
                {visibleWsMascots.map((item) => {
                  const mid = item.mascotId || (item.id.startsWith('mascot-pack:') ? item.id.slice(12) : '');
                  const pAvatar = mid ? portraitPack[mid]?.avatar : '';
                  const isInst = isWorkshopItemInstalled(item);
                  const isActive = Boolean(mid && diy.mascotEnabled && diy.mascotMember === mid);
                  return (
                    <article key={item.id} className={`app-item-card${isInst ? ' is-installed' : ''}`}>
                      <div className="app-card-media">
                        {pAvatar ? (
                          <div
                            className="cz-swatch-fallback"
                            style={{
                              background: `linear-gradient(135deg, ${item.swatches?.[0] || '#131722'} 0%, ${item.swatches?.[1] || '#1C2333'} 100%)`,
                            }}
                          >
                            <img
                              src={pAvatar}
                              alt={item.name}
                              className="diy-hero-avatar-img"
                              style={{ width: 64, height: 64, borderColor: item.swatches?.[2] || 'var(--ui-accent)' }}
                            />
                          </div>
                        ) : (
                          <div
                            className="cz-swatch-fallback"
                            style={{
                              background: `linear-gradient(135deg, ${item.swatches?.[0] || '#131722'} 0%, ${item.swatches?.[2] || '#38BDF8'} 100%)`,
                            }}
                          >
                            <span className="cz-swatch-label">{item.name}</span>
                          </div>
                        )}
                        <div className="app-card-media-badges">
                          <UiBadge variant="compound" prefix="3D 桌宠" tone="info">
                            {item.author === 'OHLAO 官方角色' ? '官方角色' : '社区'}
                          </UiBadge>
                        </div>
                      </div>
                      <div className="app-card-body">
                        <div className="app-card-title-row">
                          <span className="app-card-name">{item.name}</span>
                          {isActive ? (
                            <UiBadge variant="dot" tone="success">值班中</UiBadge>
                          ) : isInst ? (
                            <UiBadge variant="quiet" tone="info">已安装</UiBadge>
                          ) : null}
                        </div>
                        {item.summary && <div className="app-card-summary">{item.summary}</div>}
                        <div className="app-card-foot">
                          <span className="app-card-meta">{item.author || '官方角色'}</span>
                          <div style={{ display: 'inline-flex', gap: 6 }}>
                            {isInst ? (
                              <>
                                <UiButton
                                  variant="ghost"
                                  size="sm"
                                  title="卸载"
                                  loading={busyId === `wsrm:${item.id}`}
                                  onClick={() => void handleUninstallWorkshopItem(item.id, item.name)}
                                >
                                  {busyId !== `wsrm:${item.id}` && <Trash2 size={13} />}
                                </UiButton>
                                <UiButton
                                  variant="outline"
                                  size="sm"
                                  loading={busyId === `ws:${item.id}`}
                                  onClick={() => void handleInstallWorkshopItem(item, true)}
                                >
                                  {isActive ? '当前值班' : '启用'}
                                </UiButton>
                              </>
                            ) : (
                              <UiButton
                                variant="primary"
                                size="sm"
                                loading={busyId === `ws:${item.id}`}
                                onClick={() => void handleInstallWorkshopItem(item, true)}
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

                {/* D. Extended Wallpapers */}
                {visibleWsWallpapers.map((item) => {
                  const isInst = isWorkshopItemInstalled(item);
                  const isActive = Boolean(
                    item.wallpaperId &&
                      (skinsState?.activeWallpaperId === item.wallpaperId || diy.wallpaperPreset === item.wallpaperId),
                  );
                  return (
                    <article key={item.id} className={`app-item-card${isInst ? ' is-installed' : ''}`}>
                      <div className="app-card-media">
                        <ThemeArtworkCover
                          coverUrl={item.wallpaperPreview}
                          alt={item.name}
                          swatches={item.swatches}
                          mode={item.mode}
                        />
                        <div className="app-card-media-badges">
                          <UiBadge variant="compound" prefix="壁纸" tone="neutral">
                            {item.mode === 'light' ? '浅色' : '深色'}
                          </UiBadge>
                        </div>
                      </div>
                      <div className="app-card-body">
                        <div className="app-card-title-row">
                          <span className="app-card-name">{item.name}</span>
                          {isActive ? (
                            <UiBadge variant="dot" tone="success">使用中</UiBadge>
                          ) : isInst ? (
                            <UiBadge variant="quiet" tone="info">已安装</UiBadge>
                          ) : null}
                        </div>
                        {item.summary && <div className="app-card-summary">{item.summary}</div>}
                        <div className="app-card-foot">
                          <span className="app-card-meta">{item.author || 'Craft Studio'}</span>
                          <div style={{ display: 'inline-flex', gap: 6 }}>
                            {isInst ? (
                              <>
                                <UiButton
                                  variant="ghost"
                                  size="sm"
                                  title="卸载"
                                  loading={busyId === `wsrm:${item.id}`}
                                  onClick={() => void handleUninstallWorkshopItem(item.id, item.name)}
                                >
                                  {busyId !== `wsrm:${item.id}` && <Trash2 size={13} />}
                                </UiButton>
                                <UiButton
                                  variant="outline"
                                  size="sm"
                                  loading={busyId === `ws:${item.id}`}
                                  onClick={() => void handleInstallWorkshopItem(item, true)}
                                >
                                  {isActive ? '重新应用' : '应用壁纸'}
                                </UiButton>
                              </>
                            ) : (
                              <UiButton
                                variant="primary"
                                size="sm"
                                loading={busyId === `ws:${item.id}`}
                                onClick={() => void handleInstallWorkshopItem(item, true)}
                              >
                                安装并应用
                              </UiButton>
                            )}
                          </div>
                        </div>
                      </div>
                    </article>
                  );
                })}

                {/* E. Terminal / Splash / Sound Presets */}
                {visibleWsTerminal.map((item) => {
                  const isInst = isWorkshopItemInstalled(item);
                  return (
                    <article key={item.id} className={`app-item-card${isInst ? ' is-installed' : ''}`}>
                      <div className="app-card-media">
                        <ThemeMiniPreview swatches={item.swatches} mode={item.mode} badgeText={item.kind} />
                        <div className="app-card-media-badges">
                          <UiBadge variant="compound" prefix="终端组件" tone="neutral">
                            {item.kind === 'splash' ? '开屏' : item.kind === 'sound' ? '音效' : '状态栏/提示符'}
                          </UiBadge>
                        </div>
                      </div>
                      <div className="app-card-body">
                        <div className="app-card-title-row">
                          <span className="app-card-name">{item.name}</span>
                          {isInst && <UiBadge variant="dot" tone="success">已安装</UiBadge>}
                        </div>
                        {item.summary && <div className="app-card-summary">{item.summary}</div>}
                        <div className="app-card-foot">
                          <span className="app-card-meta">{item.author || '官方精选'}</span>
                          <div style={{ display: 'inline-flex', gap: 6 }}>
                            {isInst ? (
                              <UiButton
                                variant="outline"
                                size="sm"
                                loading={busyId === `wsrm:${item.id}`}
                                onClick={() => void handleUninstallWorkshopItem(item.id, item.name)}
                              >
                                卸载
                              </UiButton>
                            ) : (
                              <UiButton
                                variant="primary"
                                size="sm"
                                loading={busyId === `ws:${item.id}`}
                                onClick={() => void handleInstallWorkshopItem(item, true)}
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
      </div>

      {/* Right-side Advanced Appearance Drawer (壁纸 / 字体光标 / 开机音效 / AG 侧栏 / CLI HUD) */}
      <UiDrawer
        open={isAdvancedModule}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) setDiyItem(heroSection);
        }}
        side="right"
        title="高级外观微调"
        className="app-adv-ui-drawer"
      >
        <div className="app-adv-tabs">
          <UiTabs
            variant="segment"
            size="sm"
            hidePanels
            edgeFade
            label="高级外观模块"
            value={activeAdvancedModule.id}
            onValueChange={(v) => setDiyItem(v)}
            items={APPEARANCE_MODULES.map((m) => ({ value: m.id, label: m.label }))}
          />
        </div>

        <div className="app-adv-body">
          {activeAdvancedModule.pickerScope && <CompactTargetPicker scopeFilter={activeAdvancedModule.pickerScope} />}
          {activeAdvancedModule.id === 'wallpapers' && <WallpapersPanel />}
          {activeAdvancedModule.id === 'editor' && <EditorFeelPanel />}
          {activeAdvancedModule.id === 'splash-sound' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
              <SplashPanel />
              <StatuslineSoundPanel mode="sound" />
            </div>
          )}
          {activeAdvancedModule.id === 'ag-sidebar' && <AgThemePanel />}
          {activeAdvancedModule.id === 'cli-hud' && <StatuslineSoundPanel mode="cli" />}
        </div>
      </UiDrawer>
    </main>
  );
}
