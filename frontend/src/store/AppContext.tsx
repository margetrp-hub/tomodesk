import React, { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  ALL_FONTS,
  ALL_PALETTES,
  DEFAULT_DESIGNS,
  applyAppearanceToRoot,
  resolveThemePack,
  type AppearanceBundleOption,
} from '@ai-design-system/tokens/appearance-presets';
import {
  apiGet,
  apiPost,
  subscribeEvents,
  syncWindowTheme,
} from '@/lib/api';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import type {
  AppearanceDensity,
  AppearanceDesign,
  AppearanceGlassVariant,
  AppearanceMaterial,
  AppearanceMode,
  AppearancePrefs,
  AppearanceViewMode,
  AppStateResponse,
  ClientZoneTabId,
  LiveSkinTheme,
  LiveWallpaperState,
  LogLine,
  McpServerItem,
  MemorySectionId,
  PluginSectionId,
  TopTabId,
  UpdateCheckResult,
  UsageSubTab,
} from '@/types/ohlao';

export interface ToastItem {
  id: number;
  text: string;
  durationMs: number;
  undoLabel?: string;
  onUndo?: () => void | Promise<void>;
  tone?: 'default' | 'ok' | 'warn' | 'err';
}

export interface CcsKeyModalState {
  open: boolean;
  mode: 'add' | 'edit';
  keyId?: string;
  platformId?: string;
  returnToCloudModal?: boolean;
}

export interface OfficialModalState {
  open: boolean;
  platformId: string;
}

export interface CloudAccountModalState {
  open: boolean;
  tab: 'local' | 'cloud';
}

export interface SettingsModalState {
  open: boolean;
  tab: 'general' | 'env' | 'ext';
}

export interface SessionReplayModalState {
  open: boolean;
  sessionId?: string;
  client?: string;
}

export interface McpModalState {
  open: boolean;
  mode: 'add' | 'edit';
  server?: McpServerItem | null;
}

export interface AppContextValue {
  state: AppStateResponse | null;
  loading: boolean;
  error: string | null;
  refreshState: () => Promise<AppStateResponse | null>;

  activeTab: TopTabId;
  setActiveTab: (tab: TopTabId) => void;

  usageSubTab: UsageSubTab;
  setUsageSubTab: (sub: UsageSubTab) => void;
  openUsageTab: (sub: UsageSubTab) => void;

  selectedPlatform: string;
  selectPlatform: (id: string) => Promise<void>;
  clientZoneTab: ClientZoneTabId;
  setClientZoneTab: (tab: ClientZoneTabId) => void;
  openClientZone: (platformId: string, zoneTab?: ClientZoneTabId) => void;
  platformOrder: string[];
  reorderPlatforms: (nextOrder: string[]) => void;
  resetPlatformOrder: () => void;

  diyItem: string;
  setDiyItem: (item: string) => void;
  openDiyItem: (item: string) => void;
  appearanceView: AppearanceViewMode;
  setAppearanceView: (view: AppearanceViewMode) => void;

  memorySection: MemorySectionId;
  setMemorySection: (sec: MemorySectionId) => void;
  openMemorySection: (sec: MemorySectionId) => void;

  pluginSection: PluginSectionId;
  setPluginSection: (sec: PluginSectionId) => void;
  openPluginSection: (sec: PluginSectionId) => void;

  mcpVersion: number;
  bumpMcpVersion: () => void;

  mcpModal: McpModalState;
  openMcpModal: (opts?: { mode?: 'add' | 'edit'; server?: McpServerItem | null }) => void;
  closeMcpModal: () => void;

  sidebarCollapsed: boolean;
  toggleSidebarCollapsed: () => void;
  setSidebarCollapsed: (collapsed: boolean) => void;

  appearance: AppearancePrefs;
  resolvedMode: 'light' | 'dark';
  setAppearance: (next: Partial<AppearancePrefs>) => void;
  applyAppearanceBundle: (bundle: AppearanceBundleOption) => void;
  resetAppearance: () => void;
  liveSkinTheme: LiveSkinTheme | null;
  applyLiveSkinTheme: (theme: LiveSkinTheme | null) => void;
  liveWallpaper: LiveWallpaperState | null;
  applyLiveWallpaper: (wp: LiveWallpaperState | null) => void;

  updateInfo: UpdateCheckResult | null;
  updatePromptOpen: boolean;
  setUpdatePromptOpen: (open: boolean) => void;
  checkForUpdate: (opts?: { silent?: boolean }) => Promise<UpdateCheckResult | null>;

  logs: LogLine[];
  logDrawerOpen: boolean;
  setLogDrawerOpen: (open: boolean) => void;
  appendLog: (text: string, level?: LogLine['level']) => void;
  clearLogs: () => void;

  toasts: ToastItem[];
  pushToast: (opts: Omit<ToastItem, 'id' | 'durationMs'> & { durationMs?: number }) => number;
  dismissToast: (id: number) => void;
  triggerLatestUndo: () => boolean;

  // Modals
  ccsKeyModal: CcsKeyModalState;
  openCcsKeyModal: (opts?: Partial<Omit<CcsKeyModalState, 'open'>>) => void;
  closeCcsKeyModal: () => void;

  officialModal: OfficialModalState;
  openOfficialModal: (platformId?: string) => void;
  closeOfficialModal: () => void;

  cloudAccountModal: CloudAccountModalState;
  openCloudAccountModal: (tab?: 'local' | 'cloud') => void;
  closeCloudAccountModal: () => void;

  installAppsOpen: boolean;
  setInstallAppsOpen: (open: boolean) => void;

  settingsModal: SettingsModalState;
  openSettingsModal: (tab?: 'general' | 'env' | 'ext') => void;
  closeSettingsModal: () => void;

  commandPaletteOpen: boolean;
  setCommandPaletteOpen: (open: boolean) => void;

  sessionReplayModal: SessionReplayModalState;
  openSessionReplayModal: (sessionId: string, client?: string) => void;
  closeSessionReplayModal: () => void;

  workshopPublishOpen: boolean;
  setWorkshopPublishOpen: (open: boolean) => void;

  closeTopmostModal: () => boolean;
}

const STORAGE_SIDE_COLLAPSED = 'ohlao_side_collapsed';
const STORAGE_PLATFORM_ORDER = 'ohlao_platform_order_v1';
const STORAGE_APPEARANCE = 'ohlao_ui_appearance_v1';

function readSavedPlatformOrder(): string[] {
  try {
    const raw = localStorage.getItem(STORAGE_PLATFORM_ORDER);
    if (!raw) return [];
    const arr = JSON.parse(raw);
    if (!Array.isArray(arr)) return [];
    return arr.filter((x): x is string => typeof x === 'string' && x.trim().length > 0);
  } catch {
    return [];
  }
}
const STORAGE_LIVE_SKIN = 'ohlao_live_skin_v1';
const STORAGE_LIVE_WP = 'ohlao_live_wp_v1';

function readSavedLiveWallpaper(): LiveWallpaperState | null {
  try {
    const raw = localStorage.getItem(STORAGE_LIVE_WP);
    if (!raw) return null;
    const p = JSON.parse(raw) as Partial<LiveWallpaperState>;
    if (!p.src || typeof p.src !== 'string') return null;
    return {
      src: p.src,
      opacity: typeof p.opacity === 'number' ? Math.max(15, Math.min(100, p.opacity)) : 82,
      fit: typeof p.fit === 'string' && p.fit ? p.fit : 'cover',
      label: typeof p.label === 'string' ? p.label : undefined,
    };
  } catch {
    return null;
  }
}

function readSavedLiveSkinTheme(): LiveSkinTheme | null {
  try {
    const raw = localStorage.getItem(STORAGE_LIVE_SKIN);
    if (!raw) return null;
    const p = JSON.parse(raw) as Partial<LiveSkinTheme>;
    if (!p.background || !p.foreground || !p.accent) return null;
    return {
      id: p.id || 'custom',
      name: p.name || '自定义主题',
      mode: p.mode === 'dark' ? 'dark' : 'light',
      background: p.background,
      surface: p.surface || p.background,
      card: p.card,
      foreground: p.foreground,
      muted: p.muted,
      accent: p.accent,
      accentForeground: p.accentForeground,
      border: p.border,
    };
  } catch {
    return null;
  }
}

const VALID_DESIGNS = new Set<string>(DEFAULT_DESIGNS.map((d) => d.value));
const VALID_PALETTES = new Set<string>(ALL_PALETTES.map((p) => p.value));
const VALID_FONTS = new Set<string>(ALL_FONTS.map((f) => f.value));
const VALID_MODES: AppearanceMode[] = ['light', 'dark', 'system'];
const VALID_MATERIALS: AppearanceMaterial[] = ['solid', 'frosted', 'glass', 'liquid'];
const VALID_GLASS_VARIANTS: AppearanceGlassVariant[] = ['clear', 'regular', 'tinted'];
const VALID_DENSITIES: AppearanceDensity[] = ['comfortable', 'compact'];

const DEFAULT_PACK = resolveThemePack('ink');

const DEFAULT_APPEARANCE: AppearancePrefs = {
  pack: DEFAULT_PACK?.id ?? 'ink',
  design: (DEFAULT_PACK?.design as AppearanceDesign) ?? 'geist',
  palette: DEFAULT_PACK?.palette ?? 'neutral-black',
  mode: 'light',
  modePreference: 'light',
  material: (DEFAULT_PACK?.material as AppearanceMaterial) ?? 'solid',
  glassVariant: (DEFAULT_PACK?.glassVariant as AppearanceGlassVariant) ?? 'clear',
  transparency: 86,
  decoration: DEFAULT_PACK?.decoration ?? 'grid',
  font: DEFAULT_PACK?.font ?? 'geist',
  headingFont: DEFAULT_PACK?.headingFont ?? 'geist',
  fontSize: 15,
  density: 'comfortable',
  buttonFeel: DEFAULT_PACK?.buttonFeel ?? 'flat',
  motion: DEFAULT_PACK?.motion ?? 'crisp',
};

function clampTransparency(raw: unknown, fallback = 86): number {
  const n = Number(raw);
  if (!Number.isFinite(n)) return fallback;
  return Math.max(0, Math.min(100, Math.round(n)));
}

function clampFontSize(raw: unknown, fallback = 15): number {
  const n = Number(raw);
  if (!Number.isFinite(n)) return fallback;
  return Math.max(13, Math.min(19, Math.round(n)));
}

function inferLegacyPack(design?: string, palette?: string): string | undefined {
  if (design === 'geist' && (!palette || palette === 'neutral-black')) return 'ink';
  if (design === 'astryx' && (!palette || palette === 'vermilion')) return 'paper';
  if (design === 'ios' && (!palette || palette === 'ios')) return 'liquid';
  if (design === 'glass' && (!palette || palette === 'black-gold')) return 'frost-gold';
  return undefined;
}

function readSavedSidebarCollapsed(): boolean {
  try {
    return localStorage.getItem(STORAGE_SIDE_COLLAPSED) === '1';
  } catch {
    return false;
  }
}

function readSavedAppearance(): AppearancePrefs {
  try {
    const raw = localStorage.getItem(STORAGE_APPEARANCE);
    if (!raw) return DEFAULT_APPEARANCE;
    const parsed = JSON.parse(raw) as Partial<AppearancePrefs>;
    const inferredPackId =
      typeof parsed.pack === 'string' && parsed.pack.trim()
        ? parsed.pack.trim()
        : inferLegacyPack(parsed.design, parsed.palette);
    const packMeta = inferredPackId ? resolveThemePack(inferredPackId) : undefined;

    const design: AppearanceDesign =
      typeof parsed.design === 'string' && VALID_DESIGNS.has(parsed.design)
        ? (parsed.design as AppearanceDesign)
        : ((packMeta?.design as AppearanceDesign) ?? DEFAULT_APPEARANCE.design);
    const palette =
      typeof parsed.palette === 'string' && VALID_PALETTES.has(parsed.palette)
        ? parsed.palette
        : (packMeta?.palette ?? DEFAULT_APPEARANCE.palette);
    const rawModePref = parsed.modePreference ?? parsed.mode;
    const modePreference: AppearanceMode = VALID_MODES.includes(rawModePref as AppearanceMode)
      ? (rawModePref as AppearanceMode)
      : DEFAULT_APPEARANCE.modePreference;
    const mode: AppearanceMode = VALID_MODES.includes(parsed.mode as AppearanceMode)
      ? (parsed.mode as AppearanceMode)
      : modePreference;
    const material: AppearanceMaterial = VALID_MATERIALS.includes(parsed.material as AppearanceMaterial)
      ? (parsed.material as AppearanceMaterial)
      : ((packMeta?.material as AppearanceMaterial) ??
          (design === 'ios' ? 'liquid' : design === 'glass' ? 'glass' : DEFAULT_APPEARANCE.material));
    const glassVariant: AppearanceGlassVariant = VALID_GLASS_VARIANTS.includes(
      parsed.glassVariant as AppearanceGlassVariant,
    )
      ? (parsed.glassVariant as AppearanceGlassVariant)
      : ((packMeta?.glassVariant as AppearanceGlassVariant) ?? DEFAULT_APPEARANCE.glassVariant);
    const transparency = clampTransparency(
      parsed.transparency,
      packMeta?.transparency ?? DEFAULT_APPEARANCE.transparency,
    );
    const decoration =
      typeof parsed.decoration === 'string' && parsed.decoration
        ? parsed.decoration
        : (packMeta?.decoration ?? DEFAULT_APPEARANCE.decoration);
    const font =
      typeof parsed.font === 'string' && VALID_FONTS.has(parsed.font)
        ? parsed.font
        : (packMeta?.font ?? DEFAULT_APPEARANCE.font);
    const headingFont =
      typeof parsed.headingFont === 'string' && VALID_FONTS.has(parsed.headingFont)
        ? parsed.headingFont
        : (packMeta?.headingFont ?? font);
    const fontSize = clampFontSize(parsed.fontSize, DEFAULT_APPEARANCE.fontSize);
    const density: AppearanceDensity = VALID_DENSITIES.includes(parsed.density as AppearanceDensity)
      ? (parsed.density as AppearanceDensity)
      : DEFAULT_APPEARANCE.density;

    return {
      pack: packMeta?.id ?? inferredPackId,
      design,
      palette,
      mode,
      modePreference,
      material,
      glassVariant,
      transparency,
      decoration,
      font,
      headingFont,
      fontSize,
      density,
      buttonFeel: parsed.buttonFeel || packMeta?.buttonFeel || DEFAULT_APPEARANCE.buttonFeel,
      motion: parsed.motion || packMeta?.motion || DEFAULT_APPEARANCE.motion,
    };
  } catch {
    return DEFAULT_APPEARANCE;
  }
}

function nowTimeStr(): string {
  const d = new Date();
  return d.toLocaleTimeString('zh-CN', { hour12: false });
}

const AppContext = createContext<AppContextValue | null>(null);

export function AppProvider({ children }: { children: React.ReactNode }) {
  const [state, setState] = useState<AppStateResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [activeTab, setActiveTab] = useState<TopTabId>('main');
  const [usageSubTab, setUsageSubTab] = useState<UsageSubTab>('quota');
  const [selectedPlatform, setSelectedPlatform] = useState<string>('');
  const [clientZoneTab, setClientZoneTab] = useState<ClientZoneTabId>('keys');
  const [platformOrder, setPlatformOrderState] = useState<string[]>(readSavedPlatformOrder);
  const initialPlatformPickedRef = useRef(false);
  const [appearanceView, setAppearanceViewState] = useState<AppearanceViewMode>('themes');
  const [diyItem, setDiyItemState] = useState<string>('themes');
  const [memorySection, setMemorySection] = useState<MemorySectionId>('graph');
  const [pluginSection, setPluginSection] = useState<PluginSectionId>('mcp');
  const [mcpVersion, setMcpVersion] = useState<number>(0);
  const [mcpModal, setMcpModal] = useState<McpModalState>({ open: false, mode: 'add', server: null });
  const [sidebarCollapsed, setSidebarCollapsedState] = useState<boolean>(readSavedSidebarCollapsed);
  const [appearance, setAppearanceState] = useState<AppearancePrefs>(readSavedAppearance);
  const [liveSkinTheme, setLiveSkinThemeState] = useState<LiveSkinTheme | null>(readSavedLiveSkinTheme);
  const [systemDark, setSystemDark] = useState<boolean>(() =>
    typeof window !== 'undefined' && window.matchMedia?.('(prefers-color-scheme: dark)').matches,
  );
  const [updateInfo, setUpdateInfo] = useState<UpdateCheckResult | null>(null);
  const lastUpdateCheckAtRef = useRef<number>(0);
  const notifiedUpdateVerRef = useRef<string>('');

  const [logs, setLogs] = useState<LogLine[]>([]);
  const [logDrawerOpen, setLogDrawerOpen] = useState(false);
  const logSeqRef = useRef(1);

  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const toastSeqRef = useRef(1);
  const undoMapRef = useRef<Map<number, () => void | Promise<void>>>(new Map());

  // Modals
  const [ccsKeyModal, setCcsKeyModal] = useState<CcsKeyModalState>({ open: false, mode: 'add' });
  const [officialModal, setOfficialModal] = useState<OfficialModalState>({ open: false, platformId: 'codex' });
  const [cloudAccountModal, setCloudAccountModal] = useState<CloudAccountModalState>({ open: false, tab: 'cloud' });
  const [installAppsOpen, setInstallAppsOpen] = useState(false);
  const [settingsModal, setSettingsModal] = useState<SettingsModalState>({ open: false, tab: 'general' });
  const [commandPaletteOpen, setCommandPaletteOpen] = useState(false);
  const [sessionReplayModal, setSessionReplayModal] = useState<SessionReplayModalState>({ open: false });
  const [workshopPublishOpen, setWorkshopPublishOpen] = useState(false);
  const [updatePromptOpen, setUpdatePromptOpen] = useState(false);
  const [liveWallpaper, setLiveWallpaperState] = useState<LiveWallpaperState | null>(readSavedLiveWallpaper);

  const applyLiveWallpaper = useCallback((wp: LiveWallpaperState | null) => {
    setLiveWallpaperState(wp);
    try {
      if (wp?.src) {
        localStorage.setItem(STORAGE_LIVE_WP, JSON.stringify(wp));
      } else {
        localStorage.removeItem(STORAGE_LIVE_WP);
      }
    } catch {
      // ignore storage quota
    }
  }, []);

  const resolvedMode: 'light' | 'dark' =
    liveSkinTheme?.mode ??
    (appearance.modePreference === 'system'
      ? (systemDark ? 'dark' : 'light')
      : appearance.modePreference === 'dark' || appearance.mode === 'dark'
        ? 'dark'
        : 'light');

  const applyLiveSkinTheme = useCallback((theme: LiveSkinTheme | null) => {
    setLiveSkinThemeState(theme);
    try {
      if (theme) {
        localStorage.setItem(STORAGE_LIVE_SKIN, JSON.stringify(theme));
      } else {
        localStorage.removeItem(STORAGE_LIVE_SKIN);
      }
    } catch {
      // ignore storage quota
    }
    if (theme) {
      setAppearanceState((prev) => {
        const merged: AppearancePrefs = {
          ...prev,
          mode: theme.mode,
          modePreference: theme.mode,
        };
        try {
          localStorage.setItem(STORAGE_APPEARANCE, JSON.stringify(merged));
        } catch {
          // ignore
        }
        return merged;
      });
    }
  }, []);

  const appendLog = useCallback((text: string, level: LogLine['level'] = 'dim') => {
    const clean = text.trim();
    if (!clean) return;
    setLogs((prev) => {
      const next = [...prev, { id: logSeqRef.current++, ts: nowTimeStr(), text: clean, level }];
      return next.length > 200 ? next.slice(next.length - 200) : next;
    });
  }, []);

  const clearLogs = useCallback(() => setLogs([]), []);

  const refreshState = useCallback(async (): Promise<AppStateResponse | null> => {
    try {
      const res = await apiGet<AppStateResponse>('/api/state');
      setState(res);
      setError(null);
      const serverOrder = Array.isArray(res.platformOrder) ? res.platformOrder : [];
      const effectiveOrder = serverOrder.length > 0 ? serverOrder : readSavedPlatformOrder();
      if (serverOrder.length > 0) {
        setPlatformOrderState(serverOrder);
        try {
          localStorage.setItem(STORAGE_PLATFORM_ORDER, JSON.stringify(serverOrder));
        } catch {
          // ignore
        }
      }
      setSelectedPlatform((prev) => {
        const plats = res.platforms ?? [];
        if (plats.length === 0) return prev;
        const sorted = sortPlatformsByTier(plats, effectiveOrder);
        if (!initialPlatformPickedRef.current) {
          initialPlatformPickedRef.current = true;
          return sorted.primary[0]?.id ?? sorted.all[0]?.id ?? prev;
        }
        if (prev && plats.some((p) => p.id === prev)) return prev;
        return sorted.primary[0]?.id ?? sorted.all[0]?.id ?? prev;
      });
      return res;
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setError(msg);
      appendLog(`状态加载失败：${msg}`, 'err');
      return null;
    } finally {
      setLoading(false);
    }
  }, [appendLog]);

  const selectPlatform = useCallback(
    async (id: string) => {
      initialPlatformPickedRef.current = true;
      setSelectedPlatform(id);
      try {
        await apiPost('/api/platform/active', { platform: id });
      } catch {
        // non-blocking
      }
    },
    [],
  );

  const openClientZone = useCallback(
    (platformId: string, zoneTab?: ClientZoneTabId) => {
      initialPlatformPickedRef.current = true;
      setSelectedPlatform(platformId);
      setClientZoneTab(zoneTab ?? 'keys');
      setActiveTab('main');
      void apiPost('/api/platform/active', { platform: platformId }).catch(() => {});
    },
    [],
  );

  const reorderPlatforms = useCallback((nextOrder: string[]) => {
    const seen = new Set<string>();
    const clean: string[] = [];
    for (const raw of nextOrder) {
      const id = raw.trim().toLowerCase();
      if (!id || seen.has(id)) continue;
      seen.add(id);
      clean.push(id);
    }
    setPlatformOrderState(clean);
    try {
      localStorage.setItem(STORAGE_PLATFORM_ORDER, JSON.stringify(clean));
    } catch {
      // ignore
    }
    void apiPost('/api/platform/order', { order: clean }).catch(() => {});
  }, []);

  const resetPlatformOrder = useCallback(() => {
    setPlatformOrderState([]);
    try {
      localStorage.removeItem(STORAGE_PLATFORM_ORDER);
    } catch {
      // ignore
    }
    void apiPost('/api/platform/order', { order: [] }).catch(() => {});
  }, []);

  const setSidebarCollapsed = useCallback((collapsed: boolean) => {
    setSidebarCollapsedState(collapsed);
    try {
      localStorage.setItem(STORAGE_SIDE_COLLAPSED, collapsed ? '1' : '0');
    } catch {
      // ignore
    }
  }, []);

  const toggleSidebarCollapsed = useCallback(() => {
    setSidebarCollapsedState((prev) => {
      const next = !prev;
      try {
        localStorage.setItem(STORAGE_SIDE_COLLAPSED, next ? '1' : '0');
      } catch {
        // ignore
      }
      return next;
    });
  }, []);

  const persistAppearance = useCallback((next: AppearancePrefs) => {
    try {
      localStorage.setItem(STORAGE_APPEARANCE, JSON.stringify(next));
    } catch {
      // ignore
    }
  }, []);

  const setAppearance = useCallback(
    (patch: Partial<AppearancePrefs>) => {
      setAppearanceState((prev) => {
        const nextModePref =
          patch.modePreference !== undefined
            ? patch.modePreference
            : patch.mode === 'system'
              ? 'system'
              : prev.modePreference;
        const nextMode =
          patch.mode !== undefined
            ? patch.mode
            : patch.modePreference !== undefined
              ? patch.modePreference
              : prev.mode;
        const next: AppearancePrefs = {
          ...prev,
          ...patch,
          mode: nextMode,
          modePreference: nextModePref,
          transparency:
            patch.transparency !== undefined
              ? clampTransparency(patch.transparency, prev.transparency)
              : prev.transparency,
          fontSize:
            patch.fontSize !== undefined
              ? clampFontSize(patch.fontSize, prev.fontSize)
              : prev.fontSize,
        };
        persistAppearance(next);
        return next;
      });
    },
    [persistAppearance],
  );

  const applyAppearanceBundle = useCallback(
    (bundle: AppearanceBundleOption) => {
      applyLiveSkinTheme(null);
      const packId = bundle.packId ?? bundle.id;
      const pack = resolveThemePack(packId);
      setAppearanceState((prev) => {
        const design = (
          pack?.design ??
          (VALID_DESIGNS.has(bundle.design) ? bundle.design : prev.design)
        ) as AppearanceDesign;
        const next: AppearancePrefs = {
          ...prev,
          pack: pack?.id ?? packId,
          design,
          palette: pack?.palette ?? bundle.palette ?? prev.palette,
          mode: bundle.mode,
          modePreference: bundle.mode,
          material: (pack?.material ??
            bundle.material ??
            (design === 'ios' ? 'liquid' : design === 'glass' ? 'glass' : 'solid')) as AppearanceMaterial,
          glassVariant: (bundle.glassVariant ??
            pack?.glassVariant ??
            (design === 'ios' ? 'clear' : prev.glassVariant)) as AppearanceGlassVariant,
          transparency: clampTransparency(
            bundle.transparency ?? pack?.transparency,
            design === 'ios' ? 86 : prev.transparency,
          ),
          decoration: pack?.decoration ?? bundle.decoration ?? 'none',
          font: pack?.font ?? bundle.font ?? prev.font,
          headingFont: pack?.headingFont ?? bundle.headingFont ?? pack?.font ?? bundle.font ?? prev.headingFont,
          buttonFeel: pack?.buttonFeel ?? bundle.buttonFeel ?? 'standard',
          motion: pack?.motion ?? bundle.motion ?? 'standard',
        };
        persistAppearance(next);
        return next;
      });
    },
    [applyLiveSkinTheme, persistAppearance],
  );

  const resetAppearance = useCallback(() => {
    applyLiveSkinTheme(null);
    setAppearanceState(DEFAULT_APPEARANCE);
    persistAppearance(DEFAULT_APPEARANCE);
  }, [applyLiveSkinTheme, persistAppearance]);

  const dismissToast = useCallback((id: number) => {
    undoMapRef.current.delete(id);
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  const pushToast = useCallback(
    (opts: Omit<ToastItem, 'id' | 'durationMs'> & { durationMs?: number }): number => {
      const id = toastSeqRef.current++;
      const durationMs = opts.durationMs ?? (opts.onUndo ? 5000 : 3200);
      if (opts.onUndo) {
        undoMapRef.current.set(id, opts.onUndo);
      }
      setToasts((prev) => [...prev.slice(-3), { ...opts, id, durationMs }]);
      return id;
    },
    [],
  );

  const triggerLatestUndo = useCallback((): boolean => {
    const entries = Array.from(undoMapRef.current.entries());
    if (!entries.length) return false;
    const [latestId, fn] = entries[entries.length - 1];
    dismissToast(latestId);
    void fn();
    return true;
  }, [dismissToast]);

  // Modal helpers
  const closeAllPrimaryModals = useCallback(() => {
    setCcsKeyModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setOfficialModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setMcpModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setCloudAccountModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setInstallAppsOpen(false);
    setSettingsModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setCommandPaletteOpen(false);
    setSessionReplayModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setWorkshopPublishOpen(false);
  }, []);

  const bumpMcpVersion = useCallback(() => {
    setMcpVersion((v) => v + 1);
  }, []);

  const openMcpModal = useCallback(
    (opts?: { mode?: 'add' | 'edit'; server?: McpServerItem | null }) => {
      closeAllPrimaryModals();
      setMcpModal({
        open: true,
        mode: opts?.mode ?? (opts?.server ? 'edit' : 'add'),
        server: opts?.server ?? null,
      });
    },
    [closeAllPrimaryModals],
  );

  const closeMcpModal = useCallback(() => {
    setMcpModal((prev) => ({ ...prev, open: false }));
  }, []);

  const openCcsKeyModal = useCallback(
    (opts?: Partial<Omit<CcsKeyModalState, 'open'>>) => {
      closeAllPrimaryModals();
      setCcsKeyModal({
        open: true,
        mode: opts?.mode ?? 'add',
        keyId: opts?.keyId,
        platformId: opts?.platformId,
        returnToCloudModal: opts?.returnToCloudModal,
      });
    },
    [closeAllPrimaryModals],
  );

  const closeCcsKeyModal = useCallback(() => {
    setCcsKeyModal((prev) => {
      if (prev.returnToCloudModal) {
        setCloudAccountModal({ open: true, tab: 'local' });
      }
      return { ...prev, open: false, returnToCloudModal: false };
    });
  }, []);

  const openOfficialModal = useCallback(
    (platformId?: string) => {
      closeAllPrimaryModals();
      setOfficialModal({ open: true, platformId: platformId || 'codex' });
    },
    [closeAllPrimaryModals],
  );

  const closeOfficialModal = useCallback(() => {
    setOfficialModal((prev) => ({ ...prev, open: false }));
  }, []);

  const openCloudAccountModal = useCallback(
    (tab: 'local' | 'cloud' = 'cloud') => {
      closeAllPrimaryModals();
      setCloudAccountModal({ open: true, tab });
    },
    [closeAllPrimaryModals],
  );

  const closeCloudAccountModal = useCallback(() => {
    setCloudAccountModal((prev) => ({ ...prev, open: false }));
  }, []);

  const openSettingsModal = useCallback(
    (tab: 'general' | 'env' | 'ext' = 'general') => {
      closeAllPrimaryModals();
      setSettingsModal({ open: true, tab });
    },
    [closeAllPrimaryModals],
  );

  const closeSettingsModal = useCallback(() => {
    setSettingsModal((prev) => ({ ...prev, open: false }));
  }, []);

  const openSessionReplayModal = useCallback(
    (sessionId: string, client?: string) => {
      closeAllPrimaryModals();
      setSessionReplayModal({ open: true, sessionId, client });
    },
    [closeAllPrimaryModals],
  );

  const closeSessionReplayModal = useCallback(() => {
    setSessionReplayModal((prev) => ({ ...prev, open: false }));
  }, []);

  const closeTopmostModal = useCallback((): boolean => {
    if (commandPaletteOpen) { setCommandPaletteOpen(false); return true; }
    if (updatePromptOpen) { setUpdatePromptOpen(false); return true; }
    if (mcpModal.open) { closeMcpModal(); return true; }
    if (ccsKeyModal.open) { closeCcsKeyModal(); return true; }
    if (officialModal.open) { closeOfficialModal(); return true; }
    if (sessionReplayModal.open) { closeSessionReplayModal(); return true; }
    if (workshopPublishOpen) { setWorkshopPublishOpen(false); return true; }
    if (cloudAccountModal.open) { closeCloudAccountModal(); return true; }
    if (installAppsOpen) { setInstallAppsOpen(false); return true; }
    if (settingsModal.open) { closeSettingsModal(); return true; }
    return false;
  }, [
    commandPaletteOpen,
    updatePromptOpen,
    mcpModal.open,
    ccsKeyModal.open,
    officialModal.open,
    sessionReplayModal.open,
    workshopPublishOpen,
    cloudAccountModal.open,
    installAppsOpen,
    settingsModal.open,
    closeMcpModal,
    closeCcsKeyModal,
    closeOfficialModal,
    closeSessionReplayModal,
    closeCloudAccountModal,
    closeSettingsModal,
  ]);

  // System dark-mode listener
  useEffect(() => {
    const mq = window.matchMedia?.('(prefers-color-scheme: dark)');
    if (!mq) return;
    const onChange = (e: MediaQueryListEvent) => setSystemDark(e.matches);
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, []);

  // Sync unified v1.40 appearance attributes to :root + apply liveSkinTheme palette overrides + sync Win32 frame
  useLayoutEffect(() => {
    const root = document.documentElement;
    root.classList.add('ui-theme');
    applyAppearanceToRoot(
      {
        mode: liveSkinTheme ? liveSkinTheme.mode : appearance.modePreference,
        design: appearance.design,
        palette: appearance.palette,
        pack: appearance.pack ?? null,
        material: appearance.material,
        glassVariant: appearance.glassVariant,
        transparency: appearance.transparency,
        decoration: appearance.decoration,
        font: appearance.font,
        headingFont: appearance.headingFont,
        fontSize: appearance.fontSize,
        density: appearance.density,
        buttonFeel: appearance.buttonFeel,
        motion: appearance.motion,
      },
      root,
      { syncThemeColor: false, transition: false },
    );
    // Keep html font-size neutral for desktop pixel layout; scale via --ui-font-scale on .ohlao-root
    root.style.removeProperty('font-size');

    const isDark = resolvedMode === 'dark';
    const bg = liveSkinTheme?.background || (isDark ? '#141518' : '#f7f8fa');
    const border = liveSkinTheme?.border || (isDark ? '#2a2c32' : '#e5e6eb');
    syncWindowTheme(isDark ? 'dark' : 'light', bg, border);

    const targets: HTMLElement[] = [root];
    const rootEl = document.querySelector<HTMLElement>('.ohlao-root');
    if (rootEl) targets.push(rootEl);

    const varNames = [
      '--ui-canvas',
      '--ui-surface',
      '--ui-soft',
      '--ui-text',
      '--ui-muted',
      '--ui-accent',
      '--ui-on-accent',
      '--ui-border',
    ];
    if (liveSkinTheme) {
      const pairs: Array<[string, string | undefined]> = [
        ['--ui-canvas', liveSkinTheme.background],
        ['--ui-surface', liveSkinTheme.card || liveSkinTheme.surface || liveSkinTheme.background],
        ['--ui-soft', liveSkinTheme.surface || liveSkinTheme.background],
        ['--ui-text', liveSkinTheme.foreground],
        ['--ui-muted', liveSkinTheme.muted],
        ['--ui-accent', liveSkinTheme.accent],
        ['--ui-on-accent', liveSkinTheme.accentForeground],
        ['--ui-border', liveSkinTheme.border],
      ];
      for (const el of targets) {
        for (const [k, v] of pairs) {
          if (v) el.style.setProperty(k, v);
          else el.style.removeProperty(k);
        }
      }
    } else {
      for (const el of targets) {
        for (const k of varNames) el.style.removeProperty(k);
      }
    }
  }, [appearance, resolvedMode, liveSkinTheme]);

  const checkForUpdate = useCallback(
    async (opts?: { silent?: boolean }): Promise<UpdateCheckResult | null> => {
      lastUpdateCheckAtRef.current = Date.now();
      try {
        const raw = await apiGet<UpdateCheckResult>('/api/app/update');
        const avail = Boolean(raw && (raw.updateAvailable || raw.hasUpdate));
        const normalized: UpdateCheckResult = {
          ...raw,
          updateAvailable: avail,
          hasUpdate: avail,
        };
        if (avail) {
          setUpdateInfo(normalized);
          const ver = normalized.latestVersion || '';
          let skippedVer = '';
          try {
            skippedVer = localStorage.getItem('ohlao_skip_update_ver') || '';
          } catch {
            // ignore
          }
          if (!opts?.silent) {
            setUpdatePromptOpen(true);
          } else if (ver && ver !== skippedVer && notifiedUpdateVerRef.current !== ver) {
            notifiedUpdateVerRef.current = ver;
            setUpdatePromptOpen(true);
          }
        } else {
          setUpdateInfo(null);
          if (!opts?.silent && normalized.ok) {
            pushToast({
              text: `当前已是最新版本 v${normalized.currentVersion || ''}`,
              tone: 'default',
            });
          }
        }
        return normalized;
      } catch (err) {
        if (!opts?.silent) {
          pushToast({
            text: `检查更新失败：${err instanceof Error ? err.message : String(err)}`,
            tone: 'err',
          });
        }
        return null;
      }
    },
    [pushToast],
  );

  // Initial state load + periodic background update check (20m & visibilitychange) + SSE subscription
  useEffect(() => {
    void refreshState();
    void checkForUpdate({ silent: true });

    const intervalId = window.setInterval(() => {
      void checkForUpdate({ silent: true });
    }, 20 * 60 * 1000);

    const onVisibility = () => {
      if (document.visibilityState === 'visible' && Date.now() - lastUpdateCheckAtRef.current > 5 * 60 * 1000) {
        void checkForUpdate({ silent: true });
      }
    };
    document.addEventListener('visibilitychange', onVisibility);

    const unsub = subscribeEvents((ev) => {
      if (ev.text) appendLog(ev.text, ev.level ?? 'dim');
      if (ev.done) {
        void refreshState();
        if (ev.text && ev.text.includes('自动同步新版本')) {
          void checkForUpdate({ silent: true });
        }
      }
    });
    return () => {
      window.clearInterval(intervalId);
      document.removeEventListener('visibilitychange', onVisibility);
      unsub();
    };
  }, [refreshState, appendLog, checkForUpdate]);

  const openUsageTab = useCallback((sub: UsageSubTab) => {
    setUsageSubTab(sub);
    setActiveTab('usage');
  }, []);

  const openMemorySection = useCallback((sec: MemorySectionId) => {
    setMemorySection(sec);
    setActiveTab('memory');
  }, []);

  const openPluginSection = useCallback((sec: PluginSectionId) => {
    setPluginSection(sec);
    setActiveTab('plugins');
  }, []);

  const normalizeAppearanceModule = useCallback((raw: string): string => {
    switch (raw) {
      case 'mascot':
        return 'pet';
      case 'palettes':
        return 'themes';
      case 'splash':
        return 'splash-sound';
      case 'statusline':
        return 'cli-hud';
      case 'agtheme':
        return 'ag-sidebar';
      case 'themes':
      case 'wallpapers':
      case 'pet':
      case 'editor':
      case 'splash-sound':
      case 'ag-sidebar':
      case 'cli-hud':
        return raw;
      default:
        return 'themes';
    }
  }, []);

  const setAppearanceView = useCallback((view: AppearanceViewMode) => {
    setAppearanceViewState(view);
    if (view === 'themes') {
      setDiyItemState('themes');
    }
  }, []);

  const setDiyItem = useCallback(
    (item: string) => {
      if (item === 'rehydrate') {
        setMemorySection('rehydrate');
        setActiveTab('memory');
        return;
      }
      setDiyItemState(normalizeAppearanceModule(item));
    },
    [normalizeAppearanceModule],
  );

  const openDiyItem = useCallback(
    (item: string) => {
      if (item === 'rehydrate') {
        setMemorySection('rehydrate');
        setActiveTab('memory');
        return;
      }
      const next = normalizeAppearanceModule(item);
      setDiyItemState(next);
      setAppearanceViewState(next === 'themes' ? 'themes' : 'diy');
      setActiveTab('enhance');
    },
    [normalizeAppearanceModule],
  );

  // Global keyboard shortcuts: Ctrl+1..7, Ctrl+B, Ctrl+K, Ctrl+Z, Alt+R, Esc
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      const mod = e.ctrlKey || e.metaKey;
      if (mod && (e.key === '+' || e.key === '-' || e.key === '0')) {
        e.preventDefault();
        return;
      }
      if (mod && !e.shiftKey && !e.altKey) {
        const lower = e.key.toLowerCase();
        if (lower === 'k') {
          e.preventDefault();
          setCommandPaletteOpen((v) => !v);
          return;
        }
        if (lower === 'b') {
          e.preventDefault();
          toggleSidebarCollapsed();
          return;
        }
        const tabMap: Record<string, TopTabId> = {
          '1': 'main',
          '2': 'usage',
          '3': 'plugins',
          '4': 'memory',
          '5': 'enhance',
        };
        if (tabMap[e.key]) {
          e.preventDefault();
          closeAllPrimaryModals();
          if (tabMap[e.key] === 'enhance') setAppearanceView('themes');
          setActiveTab(tabMap[e.key]);
          return;
        }
      }

      const target = e.target as HTMLElement | null;
      const tag = target?.tagName?.toUpperCase() ?? '';
      const inInput = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || Boolean(target?.isContentEditable);

      if (mod && !e.shiftKey && e.key.toLowerCase() === 'z' && !inInput) {
        if (triggerLatestUndo()) {
          e.preventDefault();
          return;
        }
      }

      if (e.altKey && e.key.toLowerCase() === 'r') {
        e.preventDefault();
        void refreshState();
        return;
      }

      if (e.key === 'Escape') {
        if (closeTopmostModal()) {
          e.preventDefault();
        }
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [toggleSidebarCollapsed, closeAllPrimaryModals, triggerLatestUndo, refreshState, closeTopmostModal]);

  const value = useMemo<AppContextValue>(
    () => ({
      state,
      loading,
      error,
      refreshState,
      activeTab,
      setActiveTab,
      usageSubTab,
      setUsageSubTab,
      openUsageTab,
      selectedPlatform,
      selectPlatform,
      clientZoneTab,
      setClientZoneTab,
      openClientZone,
      platformOrder,
      reorderPlatforms,
      resetPlatformOrder,
      diyItem,
      setDiyItem,
      openDiyItem,
      appearanceView,
      setAppearanceView,
      memorySection,
      setMemorySection,
      openMemorySection,
      pluginSection,
      setPluginSection,
      openPluginSection,
      mcpVersion,
      bumpMcpVersion,
      mcpModal,
      openMcpModal,
      closeMcpModal,
      sidebarCollapsed,
      toggleSidebarCollapsed,
      setSidebarCollapsed,
      appearance,
      resolvedMode,
      setAppearance,
      applyAppearanceBundle,
      resetAppearance,
      liveSkinTheme,
      applyLiveSkinTheme,
      liveWallpaper,
      applyLiveWallpaper,
      updateInfo,
      updatePromptOpen,
      setUpdatePromptOpen,
      checkForUpdate,
      logs,
      logDrawerOpen,
      setLogDrawerOpen,
      appendLog,
      clearLogs,
      toasts,
      pushToast,
      dismissToast,
      triggerLatestUndo,
      ccsKeyModal,
      openCcsKeyModal,
      closeCcsKeyModal,
      officialModal,
      openOfficialModal,
      closeOfficialModal,
      cloudAccountModal,
      openCloudAccountModal,
      closeCloudAccountModal,
      installAppsOpen,
      setInstallAppsOpen,
      settingsModal,
      openSettingsModal,
      closeSettingsModal,
      commandPaletteOpen,
      setCommandPaletteOpen,
      sessionReplayModal,
      openSessionReplayModal,
      closeSessionReplayModal,
      workshopPublishOpen,
      setWorkshopPublishOpen,
      closeTopmostModal,
    }),
    [
      state,
      loading,
      error,
      refreshState,
      activeTab,
      usageSubTab,
      selectedPlatform,
      selectPlatform,
      clientZoneTab,
      openClientZone,
      platformOrder,
      reorderPlatforms,
      resetPlatformOrder,
      diyItem,
      setDiyItem,
      openDiyItem,
      appearanceView,
      setAppearanceView,
      memorySection,
      openMemorySection,
      pluginSection,
      openPluginSection,
      mcpVersion,
      bumpMcpVersion,
      mcpModal,
      openMcpModal,
      closeMcpModal,
      sidebarCollapsed,
      toggleSidebarCollapsed,
      setSidebarCollapsed,
      appearance,
      resolvedMode,
      setAppearance,
      applyAppearanceBundle,
      resetAppearance,
      liveSkinTheme,
      applyLiveSkinTheme,
      liveWallpaper,
      applyLiveWallpaper,
      updateInfo,
      updatePromptOpen,
      checkForUpdate,
      logs,
      logDrawerOpen,
      appendLog,
      clearLogs,
      toasts,
      pushToast,
      dismissToast,
      triggerLatestUndo,
      ccsKeyModal,
      openCcsKeyModal,
      closeCcsKeyModal,
      officialModal,
      openOfficialModal,
      closeOfficialModal,
      cloudAccountModal,
      openCloudAccountModal,
      closeCloudAccountModal,
      installAppsOpen,
      settingsModal,
      openSettingsModal,
      closeSettingsModal,
      commandPaletteOpen,
      sessionReplayModal,
      openSessionReplayModal,
      closeSessionReplayModal,
      workshopPublishOpen,
      closeTopmostModal,
    ],
  );

  return <AppContext.Provider value={value}>{children}</AppContext.Provider>;
}

export function useApp(): AppContextValue {
  const ctx = useContext(AppContext);
  if (!ctx) throw new Error('useApp must be used inside AppProvider');
  return ctx;
}
