import { useCallback, useEffect, useState } from 'react';
import { apiGet, apiPost } from '@/lib/api';

export interface SkinDIYPaletteOverride {
  background?: string;
  bg?: string;
  surface?: string;
  sidebar?: string;
  card?: string;
  foreground?: string;
  fg?: string;
  muted?: string;
  primary?: string;
  accent?: string;
  accentForeground?: string;
  secondary?: string;
  border?: string;
}

export interface SkinDIYConfig {
  packId?: string;
  templateName?: string;
  accentOverride: string;
  fontFamily: string;
  fontSize: number;
  fontLigatures: boolean;
  borderRadius: number;
  glassBlur: number;
  bgOpacity: number;
  wallpaperPreset: string;
  wallpaperUrl: string;
  chatWallpaperUrl?: string;
  wallpaperFit: string;
  chatColumnStyle?: string;
  badgeCode?: string;
  badgeLabel?: string;
  homeChatSplit: boolean;
  composerPetDisabled?: boolean;
  smoothCursor: boolean;
  windowAcrylic: boolean;
  retroCrt: boolean;
  cursorShape: string;
  customCss: string;
  statuslineStyle: string;
  statuslineModules: string[];
  splashEnabled: boolean;
  splashPreset: string;
  splashDurationMs: number;
  splashTitle: string;
  splashHero: string;
  splashRoster: string[];
  splashMediaDataUrl?: string;
  splashMediaUrl?: string;
  cliBannerEnabled: boolean;
  cliBannerStyle: string;
  soundEnabled: boolean;
  soundPack: string;
  soundEvents: string[];
  promptEngine: string;
  mascotEnabled: boolean;
  mascotMember: string;
  mascotQuickSwitch: boolean;
  mascotHoverBar: boolean;
  mascotBubble: boolean;
  mascotSize: string;
  petType?: '3d' | 'codex' | 'pixel' | 'live2d' | 'off';
  codexPetId?: string;
  pixelPetPluginId?: string;
  desktopOverlay?: boolean;
  mascotVideoDir?: string;
  splashVideoDir?: string;
  splashVideoFile?: string;
  palette?: SkinDIYPaletteOverride;
  installedWorkshopId?: string;
  updatedAt?: string;
}

export interface SkinMethodMeta {
  scope: string;
  label: string;
  method: string;
  intrusion: 'none' | 'light' | 'heavy' | string;
  official: 'recommended' | 'tolerated' | 'community' | string;
  restore: string;
  status: 'active' | 'manual' | 'nominal' | 'guide' | 'unsupported' | string;
  note?: string;
}

export interface SkinTargetStatus {
  id: string;
  name: string;
  layer: 'native' | 'electron' | 'prompt' | string;
  group: 'desktop' | 'cli' | string;
  capabilities: string[];
  installed: boolean;
  applied: boolean;
  hasBackup: boolean;
  currentTheme?: string;
  configPath?: string;
  safeToInject?: boolean;
  note?: string;
  /** 按端 DIY 方法说明书（后端下发） */
  category?: 'chat' | 'graphic' | 'cli' | 'host-editor' | 'host-terminal' | string;
  support?: 'full' | 'partial' | 'manual' | 'guide' | string;
  methods?: SkinMethodMeta[];
  /** 已生成待手动一步（如 Cherry 粘贴 CSS），不算已装 */
  pendingManual?: boolean;
}

export interface CraftSkinPack {
  id: string;
  category: 'craft' | 'opensource' | string;
  name: string;
  subtitle?: string;
  desc?: string;
  author?: string;
  mode: 'light' | 'dark' | string;
  agPreset?: string;
  swatches: string[];
  background: string;
  surface: string;
  card: string;
  foreground: string;
  muted: string;
  accent: string;
  accentForeground: string;
  secondary: string;
  border: string;
}

export interface CraftSuiteItem {
  id: string;
  name: string;
  subtitle?: string;
  summary?: string;
  mode: 'light' | 'dark' | string;
  packId: string;
  wallpaperPreset?: string;
  wallpaperFit?: string;
  chatColumnStyle?: string;
  badgeCode?: string;
  badgeLabel?: string;
  homeChatSplit?: boolean;
  bgOpacity?: number;
  glassBlur?: number;
  splashPreset?: string;
  splashHero?: string;
  splashTitle?: string;
  cliBannerStyle?: string;
  fontFamily?: string;
  smoothCursor?: boolean;
  windowAcrylic?: boolean;
  cursorShape?: string;
  statuslineStyle?: string;
  soundPack?: string;
  promptEngine?: string;
  swatches: string[];
  defaultScopes?: string[];
  supportedClients?: string[];
  previewUrl?: string;
  installed?: boolean;
}

export interface WallpaperPresetItem {
  id: string;
  name: string;
  subtitle?: string;
  mode: 'light' | 'dark' | string;
  packId?: string;
  colors: string[];
  previewUrl: string;
  installed?: boolean;
}

export interface SquadHeroMeta {
  id: string;
  code: string;
  name: string;
  roleTitle: string;
  quote: string;
  accent: string;
}

export interface CustomMascotMeta {
  id: string;
  name: string;
  roleTitle?: string;
  accent?: string;
  greeting?: string;
  petType?: '3d' | 'pixel' | 'live2d';
  mediaKind?: 'video' | 'image';
  avatar?: string;
  videoUrl?: string;
  isCustom?: boolean;
}

export interface SplashVideoItem {
  name: string;
  sizeBytes: number;
  url: string;
}

export interface SkinReceiptItem {
  id: string;
  name: string;
  status: 'instant' | 'restart' | 'manual_preset' | 'skipped' | string;
  detail: string;
  presetLabel?: string;
}

export interface SkinsStateFull {
  ok?: boolean;
  activePack?: string;
  installedSuiteId?: string;
  activeSuiteId?: string;
  activeWallpaperId?: string;
  activeSplashId?: string;
  activeSoundPack?: string;
  activePromptEngine?: string;
  activeScopes?: Record<string, boolean>;
  installedWorkshopIds?: string[];
  corePackIds?: string[];
  installedPackIds?: string[];
  coreWallpaperIds?: string[];
  installedWallpaperIds?: string[];
  coreSuiteIds?: string[];
  coreMascotIds?: string[];
  installedMascotIds?: string[];
  includeElectron?: boolean;
  suites?: CraftSuiteItem[];
  wallpapers?: WallpaperPresetItem[];
  packs?: CraftSkinPack[];
  targets?: SkinTargetStatus[];
  promptEngines?: SkinTargetStatus[];
  squadHeroes?: SquadHeroMeta[];
  customMascots?: CustomMascotMeta[];
  cherryCssPath?: string;
  cherryCssSnippet?: string;
  diy?: SkinDIYConfig;
}

export interface HooksStateFull {
  ok?: boolean;
  rehydrate?: {
    claude?: boolean;
    codex?: boolean;
    enabled?: boolean;
    allEnabled?: boolean;
    nodeReady?: boolean;
    scriptPath?: string;
    desc?: string;
  };
  statusline?: {
    claude?: boolean;
    enabled?: boolean;
    command?: string;
    style?: string;
    modules?: string[];
    preview?: string;
    ansiPreview?: string;
  };
  notify?: {
    claude?: boolean;
    enabled?: boolean;
    command?: string;
  };
}

export interface WorkshopItemFull {
  id: string;
  app?: string;
  kind: string;
  name: string;
  author?: string;
  version?: string;
  mode?: string;
  summary?: string;
  tags?: string[];
  swatches?: string[];
  featured?: boolean;
  downloads?: number;
  likes?: number;
  installed?: boolean;
  defaultScopes?: string[];
  includedScopes?: string[];
  supportedClients?: string[];
  wallpaperPreview?: string;
  downloadUrl?: string;
  format?: string;
  packageUrl?: string;
  sha256?: string;
  pluginId?: string;
  packId?: string;
  wallpaperId?: string;
  mascotId?: string;
  diy?: Partial<SkinDIYConfig>;
}

export interface WorkshopListResp {
  ok?: boolean;
  source?: string;
  offlineFallback?: boolean;
  installedId?: string;
  installedIds?: string[];
  count?: number;
  items?: WorkshopItemFull[];
}

export const CORE_SKIN_PACK_IDS = ['muse', 'carbon-element', 'liquid', 'frost-gold'] as const;
export const CORE_WALLPAPER_IDS = [
  'muse-porcelain-mist',
  'carbon-orbital-glow',
  'liquid-ice-aurora',
  'frost-gold-atelier',
] as const;
export const CORE_SUITE_IDS = [
  'suite-muse-porcelain',
  'suite-carbon-element',
  'suite-liquid-ice',
  'suite-frost-gold',
] as const;
export const CORE_MASCOT_IDS = ['hajimi', 'gmei'] as const;

export function getInstalledPackIdSet(st?: SkinsStateFull | null): Set<string> {
  const s = new Set<string>(st?.corePackIds?.length ? st.corePackIds : CORE_SKIN_PACK_IDS);
  for (const id of st?.installedPackIds ?? []) if (id) s.add(id);
  if (st?.activePack) s.add(st.activePack);
  if (st?.diy?.packId) s.add(st.diy.packId);
  return s;
}

export function getInstalledWallpaperIdSet(st?: SkinsStateFull | null): Set<string> {
  const s = new Set<string>(st?.coreWallpaperIds?.length ? st.coreWallpaperIds : CORE_WALLPAPER_IDS);
  for (const id of st?.installedWallpaperIds ?? []) if (id) s.add(id);
  if (st?.activeWallpaperId && st.activeWallpaperId !== 'custom') s.add(st.activeWallpaperId);
  if (st?.diy?.wallpaperPreset && st.diy.wallpaperPreset !== 'custom') s.add(st.diy.wallpaperPreset);
  return s;
}

export function getInstalledMascotIdSet(st?: SkinsStateFull | null): Set<string> {
  const s = new Set<string>(st?.coreMascotIds?.length ? st.coreMascotIds : CORE_MASCOT_IDS);
  for (const id of st?.installedMascotIds ?? []) if (id) s.add(id);
  if (st?.diy?.mascotMember) s.add(st.diy.mascotMember);
  return s;
}

export interface AgThemeVariantDTO {
  id: string;
  label: string;
  mode: string;
  file?: string;
  coverUrl?: string;
  coverRendering?: string;
  hasWallpaper?: boolean;
  hasChatColumn?: boolean;
  swatches?: string[];
  preview?: Record<string, string>;
}

export interface AgThemeInstalledPlugin {
  pluginId: string;
  name: string;
  displayName: string;
  version?: string;
  description?: string;
  authorName?: string;
  authorUrl?: string;
  homepage?: string;
  coverUrl?: string;
  coverRendering?: string;
  hasComposerPet?: boolean;
  hasChatColumn?: boolean;
  isOhlaoManaged?: boolean;
  enabledInAg?: boolean;
  disabledInAg?: boolean;
  variants?: AgThemeVariantDTO[];
}

export interface AgThemeCommunityItem {
  id: string;
  pluginId: string;
  source?: string;
  name: string;
  displayName: string;
  description?: string;
  version?: string;
  authorName?: string;
  authorUrl?: string;
  homepage?: string;
  license?: string;
  downloadUrl?: string;
  fallbackUrl?: string;
  sha256?: string;
  coverUrl?: string;
  coverLightUrl?: string;
  coverDarkUrl?: string;
  coverRendering?: string;
  hasComposerPet?: boolean;
  hasChatColumn?: boolean;
  hasWallpaper?: boolean;
  tags?: string[];
  swatches?: string[];
  variants?: AgThemeVariantDTO[];
  installed?: boolean;
}

export interface AgThemeCatalogResp {
  ok?: boolean;
  pluginsDir?: string;
  activePluginId?: string;
  activeVariantId?: string;
  installed?: AgThemeInstalledPlugin[];
  community?: AgThemeCommunityItem[];
  source?: string;
  offlineFallback?: boolean;
}

export interface PetEventRecord {
  id?: string;
  ts?: number;
  time?: string;
  kind: string;
  title?: string;
  message?: string;
}

export interface PetStatusResp {
  ok?: boolean;
  logPath?: string;
  subscribers?: number;
  totalStored?: number;
  supportedKinds?: string[];
  soundEnabled?: boolean;
  soundPack?: string;
  recentEvents?: PetEventRecord[];
}

export interface ExtractedPaletteResp {
  ok?: boolean;
  mode?: string;
  source?: string;
  background?: string;
  surface?: string;
  card?: string;
  foreground?: string;
  muted?: string;
  accent?: string;
  accentForeground?: string;
  secondary?: string;
  border?: string;
  contrast?: {
    bodyOnBg?: number;
    accentOnBg?: number;
    fgOnAccent?: number;
    passAA?: boolean;
  };
  palette?: SkinDIYPaletteOverride;
}

export const SCOPE_LABELS: Record<string, string> = {
  theme: '配色',
  wallpaper: '壁纸',
  splash: '开屏',
  editor: '字体光标',
  terminal: '状态栏',
  sound: '提示音',
  all: '全部模块',
};

const DEFAULT_SKIN_CORNER_RADIUS = 10;

export const DEFAULT_DIY: SkinDIYConfig = {
  packId: 'muse',
  accentOverride: '',
  fontFamily: '',
  fontSize: 14,
  fontLigatures: true,
  borderRadius: DEFAULT_SKIN_CORNER_RADIUS,
  glassBlur: 12,
  bgOpacity: 100,
  wallpaperPreset: '',
  wallpaperUrl: '',
  chatWallpaperUrl: '',
  wallpaperFit: 'cover',
  chatColumnStyle: 'none',
  badgeCode: '01 M',
  badgeLabel: 'MUSE',
  homeChatSplit: true,
  smoothCursor: false,
  windowAcrylic: false,
  retroCrt: false,
  cursorShape: 'bar',
  customCss: '',
  statuslineStyle: 'pill',
  statuslineModules: ['brand', 'group', 'cache', 'balance', 'ctxbar'],
  splashEnabled: true,
  splashPreset: 'minimal-fade',
  splashDurationMs: 1600,
  splashTitle: '',
  splashHero: 'auto',
  splashRoster: ['hajimi', 'cmei', 'gmei', 'dafeiyu', 'doubao', 'kmei'],
  cliBannerEnabled: false,
  cliBannerStyle: 'none',
  soundEnabled: false,
  soundPack: 'off',
  soundEvents: ['task_done', 'task_error', 'low_balance', 'cache_drop'],
  promptEngine: 'off',
  mascotEnabled: true,
  mascotMember: 'hajimi',
  mascotQuickSwitch: true,
  mascotHoverBar: true,
  mascotBubble: true,
  mascotSize: 'standard',
  petType: '3d',
  pixelPetPluginId: '',
  desktopOverlay: true,
};

interface SharedStudioSnapshot {
  skinsState: SkinsStateFull | null;
  diy: SkinDIYConfig;
  selectedTargets: string[];
  targetsInitialized: boolean;
  includeElectron: boolean;
  hooksState: HooksStateFull | null;
  lastReceipt: SkinReceiptItem[];
  workshopRevision: number;
  loading: boolean;
}

let snapshot: SharedStudioSnapshot = {
  skinsState: null,
  diy: { ...DEFAULT_DIY },
  selectedTargets: [],
  targetsInitialized: false,
  includeElectron: false,
  hooksState: null,
  lastReceipt: [],
  workshopRevision: 0,
  loading: false,
};

const listeners = new Set<() => void>();
let inFlightSkins: Promise<SkinsStateFull | null> | null = null;
let inFlightHooks: Promise<HooksStateFull | null> | null = null;

function notify() {
  for (const fn of listeners) fn();
}

function setSnapshot(patch: Partial<SharedStudioSnapshot>) {
  snapshot = { ...snapshot, ...patch };
  notify();
}

export function getStudioSnapshot(): SharedStudioSnapshot {
  return snapshot;
}

export function bumpWorkshopRevision(): void {
  setSnapshot({ workshopRevision: snapshot.workshopRevision + 1 });
}

export function applySkinsStateSnapshot(next: SkinsStateFull | null, nextDiy?: SkinDIYConfig): void {
  if (!next) return;
  const targets = next.targets ?? [];
  const cleaned: SkinsStateFull = { ...next, targets };
  let sel = snapshot.selectedTargets;
  let inited = snapshot.targetsInitialized;
  if (!inited && targets.length > 0) {
    const installed = targets.filter((t) => t.installed && t.support !== 'guide').map((t) => t.id);
    sel = installed.length > 0 ? installed : targets.slice(0, 3).map((t) => t.id);
    inited = true;
  } else if (inited && targets.length > 0) {
    const valid = new Set(targets.map((t) => t.id));
    sel = sel.filter((id) => valid.has(id));
  }
  const mergedDiy: SkinDIYConfig = {
    ...DEFAULT_DIY,
    ...(next.diy ?? {}),
    ...(nextDiy ?? {}),
  };
  setSnapshot({
    skinsState: cleaned,
    diy: mergedDiy,
    selectedTargets: sel,
    targetsInitialized: inited,
    includeElectron: next.includeElectron ?? snapshot.includeElectron,
    loading: false,
  });
}

export async function refreshSkinsStudio(force = false): Promise<SkinsStateFull | null> {
  if (!force && snapshot.skinsState) return snapshot.skinsState;
  if (inFlightSkins) return inFlightSkins;
  setSnapshot({ loading: true });
  inFlightSkins = apiGet<SkinsStateFull>('/api/skins/state')
    .then((res) => {
      applySkinsStateSnapshot(res);
      return res;
    })
    .catch(() => {
      setSnapshot({ loading: false });
      return null;
    })
    .finally(() => {
      inFlightSkins = null;
    });
  return inFlightSkins;
}

export async function refreshHooksStudio(force = false): Promise<HooksStateFull | null> {
  if (!force && snapshot.hooksState) return snapshot.hooksState;
  if (inFlightHooks) return inFlightHooks;
  inFlightHooks = apiGet<HooksStateFull>('/api/hooks/state')
    .then((res) => {
      setSnapshot({ hooksState: res });
      return res;
    })
    .catch(() => null)
    .finally(() => {
      inFlightHooks = null;
    });
  return inFlightHooks;
}

export function setSelectedTargetsGlobal(next: string[]): void {
  setSnapshot({ selectedTargets: next, targetsInitialized: true });
}

export function setIncludeElectronGlobal(val: boolean): void {
  setSnapshot({ includeElectron: val });
}

export function patchDiyDraftGlobal(patch: Partial<SkinDIYConfig>): void {
  setSnapshot({ diy: { ...snapshot.diy, ...patch } });
}

export function setLastReceiptGlobal(items: SkinReceiptItem[]): void {
  setSnapshot({ lastReceipt: items });
}

export function useSkinsStudio() {
  const [snap, setSnap] = useState<SharedStudioSnapshot>(snapshot);

  useEffect(() => {
    const onChange = () => setSnap(snapshot);
    listeners.add(onChange);
    if (!snapshot.skinsState) {
      void refreshSkinsStudio(false);
    }
    if (!snapshot.hooksState) {
      void refreshHooksStudio(false);
    }
    return () => {
      listeners.delete(onChange);
    };
  }, []);

  const refreshAll = useCallback(async () => {
    await Promise.all([refreshSkinsStudio(true), refreshHooksStudio(true)]);
  }, []);

  const saveDiyScopes = useCallback(
    async (opts: {
      diyPatch?: Partial<SkinDIYConfig>;
      packId?: string;
      suiteId?: string;
      scopes?: string[];
      applyNow?: boolean;
      reset?: boolean;
      targetsOverride?: string[];
    }) => {
      const mergedDiy: SkinDIYConfig = { ...snapshot.diy, ...(opts.diyPatch ?? {}) };
      const targets = opts.targetsOverride ?? snapshot.selectedTargets;
      const body: Record<string, unknown> = {
        diy: mergedDiy,
        targets,
        includeElectron: snapshot.includeElectron,
        applyNow: opts.applyNow ?? true,
      };
      if (opts.packId) body.packId = opts.packId;
      if (opts.suiteId) body.suiteId = opts.suiteId;
      if (opts.scopes && opts.scopes.length > 0) body.scopes = opts.scopes;
      if (opts.reset) body.reset = true;

      const res = await apiPost<{
        ok?: boolean;
        error?: string;
        errors?: string[];
        applied?: string[];
        skipped?: string[];
        receipt?: SkinReceiptItem[];
        diy?: SkinDIYConfig;
        state?: SkinsStateFull;
        statuslinePreview?: string;
      }>('/api/skins/diy', body);
      if (res.state) {
        applySkinsStateSnapshot(res.state, res.diy);
      } else if (res.diy) {
        setSnapshot({ diy: { ...DEFAULT_DIY, ...res.diy } });
      }
      if (Array.isArray(res.receipt) && res.receipt.length > 0) {
        setLastReceiptGlobal(res.receipt);
      }
      // Immediately wake native Win32 pet when mascot fields change (<40ms switch)
      const p = opts.diyPatch;
      const touchedMascot =
        opts.scopes?.includes('mascot') ||
        Boolean(
          p &&
            ('mascotMember' in p ||
              'mascotEnabled' in p ||
              'mascotSize' in p ||
              'mascotBubble' in p ||
              'petType' in p ||
              'codexPetId' in p),
        );
      if (touchedMascot && typeof window !== 'undefined') {
        const inv =
          (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (c: string) => Promise<unknown> } })
            .__TAURI_INTERNALS__?.invoke ??
          (window as unknown as { __TAURI__?: { core?: { invoke?: (c: string) => Promise<unknown> } } })
            .__TAURI__?.core?.invoke;
        if (typeof inv === 'function') {
          const enabled =
            typeof p?.mascotEnabled === 'boolean' ? p.mascotEnabled : mergedDiy.mascotEnabled !== false;
          void inv(enabled ? 'pet_show' : 'pet_hide').catch(() => {});
        }
      }
      return res;
    },
    [],
  );

  const restoreScopes = useCallback(async (scopes?: string[], targetsOverride?: string[]) => {
    const targets = targetsOverride ?? snapshot.selectedTargets;
    const body: Record<string, unknown> = { targets };
    if (scopes && scopes.length > 0) body.scopes = scopes;
    const res = await apiPost<{
      ok?: boolean;
      error?: string;
      errors?: string[];
      restored?: string[];
      state?: SkinsStateFull;
    }>('/api/skins/restore', body);
    if (res.state) {
      applySkinsStateSnapshot(res.state);
    } else {
      await refreshSkinsStudio(true);
    }
    return res;
  }, []);

  const readFileAsBase64 = useCallback((file: File): Promise<string> => {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result ?? ''));
      reader.onerror = () => reject(new Error('读取文件失败'));
      reader.readAsDataURL(file);
    });
  }, []);

  return {
    ...snap,
    refreshAll,
    refreshSkins: () => refreshSkinsStudio(true),
    refreshHooks: () => refreshHooksStudio(true),
    setSelectedTargets: setSelectedTargetsGlobal,
    setIncludeElectron: setIncludeElectronGlobal,
    patchDiyDraft: patchDiyDraftGlobal,
    setLastReceipt: setLastReceiptGlobal,
    saveDiyScopes,
    restoreScopes,
    readFileAsBase64,
  };
}

export interface MascotPortraitSet {
  avatar: string;
  working?: string;
  cheer?: string;
}

export interface MascotPackMap {
  [memberId: string]: MascotPortraitSet;
}

export interface MascotVideoMap {
  [memberId: string]: Record<string, string>;
}

interface MascotPackSnapshot {
  members: MascotPackMap;
  customList: CustomMascotMeta[];
  videos: MascotVideoMap;
  videoDir: string;
}

let cachedMascotSnap: MascotPackSnapshot | null = null;
let inFlightMascotPack: Promise<MascotPackSnapshot> | null = null;
const mascotListeners = new Set<() => void>();

function notifyMascotListeners() {
  for (const fn of mascotListeners) fn();
}

export function fetchMascotPackOnce(force = false): Promise<MascotPackSnapshot> {
  if (!force && cachedMascotSnap) return Promise.resolve(cachedMascotSnap);
  if (!force && inFlightMascotPack) return inFlightMascotPack;
  inFlightMascotPack = apiGet<{
    members?: MascotPackMap;
    customList?: CustomMascotMeta[];
    videos?: MascotVideoMap;
    videoDir?: string;
  }>('/api/pet/mascot-pack')
    .then((res) => {
      cachedMascotSnap = {
        members: res?.members ?? {},
        customList: Array.isArray(res?.customList) ? res.customList : [],
        videos: res?.videos ?? {},
        videoDir: typeof res?.videoDir === 'string' ? res.videoDir : '',
      };
      notifyMascotListeners();
      return cachedMascotSnap;
    })
    .catch(() => cachedMascotSnap ?? { members: {}, customList: [], videos: {}, videoDir: '' })
    .finally(() => {
      inFlightMascotPack = null;
    });
  return inFlightMascotPack;
}

export function refreshMascotPack(): Promise<MascotPackSnapshot> {
  return fetchMascotPackOnce(true);
}

export function useMascotPack(): MascotPackMap {
  const [snap, setSnap] = useState<MascotPackSnapshot>(
    () => cachedMascotSnap ?? { members: {}, customList: [], videos: {}, videoDir: '' },
  );

  useEffect(() => {
    const onUpdate = () => {
      if (cachedMascotSnap) setSnap(cachedMascotSnap);
    };
    mascotListeners.add(onUpdate);
    if (!cachedMascotSnap) {
      void fetchMascotPackOnce(false);
    } else {
      setSnap(cachedMascotSnap);
    }
    return () => {
      mascotListeners.delete(onUpdate);
    };
  }, []);

  return snap.members;
}

export function useMascotMedia(): { videos: MascotVideoMap; videoDir: string } {
  const [snap, setSnap] = useState<MascotPackSnapshot>(
    () => cachedMascotSnap ?? { members: {}, customList: [], videos: {}, videoDir: '' },
  );

  useEffect(() => {
    const onUpdate = () => {
      if (cachedMascotSnap) setSnap(cachedMascotSnap);
    };
    mascotListeners.add(onUpdate);
    if (!cachedMascotSnap) {
      void fetchMascotPackOnce(false);
    } else {
      setSnap(cachedMascotSnap);
    }
    return () => {
      mascotListeners.delete(onUpdate);
    };
  }, []);

  return { videos: snap.videos, videoDir: snap.videoDir };
}

export function useCustomMascots(): CustomMascotMeta[] {
  const [list, setList] = useState<CustomMascotMeta[]>(() => cachedMascotSnap?.customList ?? []);

  useEffect(() => {
    const onUpdate = () => {
      if (cachedMascotSnap) setList(cachedMascotSnap.customList);
    };
    mascotListeners.add(onUpdate);
    if (!cachedMascotSnap) {
      void fetchMascotPackOnce(false);
    } else {
      setList(cachedMascotSnap.customList);
    }
    return () => {
      mascotListeners.delete(onUpdate);
    };
  }, []);

  return list;
}
