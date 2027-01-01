import React, { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useState } from 'react';
import {
  ALL_FONTS,
  ALL_PALETTES,
  DEFAULT_DESIGNS,
  applyAppearanceToRoot,
  resolveThemePack,
  type AppearanceBundleOption,
} from '@ai-design-system/tokens/appearance-presets';
import { syncWindowTheme } from '@/lib/api';
import type {
  AppearanceDensity,
  AppearanceDesign,
  AppearanceGlassVariant,
  AppearanceMaterial,
  AppearanceMode,
  AppearancePrefs,
  LiveSkinTheme,
  LiveWallpaperState,
} from '@/shared/types';

export interface ThemeAppearanceContextValue {
  appearance: AppearancePrefs;
  resolvedMode: 'light' | 'dark';
  setAppearance: (next: Partial<AppearancePrefs>) => void;
  applyAppearanceBundle: (bundle: AppearanceBundleOption) => void;
  resetAppearance: () => void;
  liveSkinTheme: LiveSkinTheme | null;
  applyLiveSkinTheme: (theme: LiveSkinTheme | null) => void;
  liveWallpaper: LiveWallpaperState | null;
  applyLiveWallpaper: (wp: LiveWallpaperState | null) => void;
}

const STORAGE_APPEARANCE = 'ohlao_ui_appearance_v2';
const STORAGE_LIVE_SKIN = 'ohlao_live_skin_v1';
const STORAGE_LIVE_WP = 'ohlao_live_wp_v1';

const VALID_DESIGNS = new Set<string>(DEFAULT_DESIGNS.map((d) => d.value));
const VALID_PALETTES = new Set<string>(ALL_PALETTES.map((p) => p.value));
const VALID_FONTS = new Set<string>(ALL_FONTS.map((f) => f.value));
const VALID_MODES: AppearanceMode[] = ['light', 'dark', 'system'];
const VALID_MATERIALS: AppearanceMaterial[] = ['solid', 'frosted', 'glass', 'liquid'];
const VALID_GLASS_VARIANTS: AppearanceGlassVariant[] = ['clear', 'regular', 'tinted'];
const VALID_DENSITIES: AppearanceDensity[] = ['comfortable', 'compact'];

const WARM_PALETTES = new Set(['vermilion', 'warm', 'bento', 'black-gold', 'mineral', 'yellow-violet', 'dream-pink']);

export function isWarmDesktopSurface(appearance: Pick<AppearancePrefs, 'pack' | 'design' | 'palette'>): boolean {
  return (
    appearance.pack === 'paper' ||
    appearance.design === 'astryx' ||
    WARM_PALETTES.has(appearance.palette)
  );
}

const DEFAULT_PACK = resolveThemePack('paper');

const DEFAULT_APPEARANCE: AppearancePrefs = {
  pack: DEFAULT_PACK?.id ?? 'paper',
  design: (DEFAULT_PACK?.design as AppearanceDesign) ?? 'astryx',
  palette: DEFAULT_PACK?.palette ?? 'vermilion',
  mode: 'light',
  modePreference: 'light',
  material: (DEFAULT_PACK?.material as AppearanceMaterial) ?? 'solid',
  glassVariant: (DEFAULT_PACK?.glassVariant as AppearanceGlassVariant) ?? 'clear',
  transparency: 86,
  decoration: DEFAULT_PACK?.decoration ?? 'none',
  font: DEFAULT_PACK?.font ?? 'system',
  headingFont: DEFAULT_PACK?.headingFont ?? 'system',
  fontSize: 14,
  density: 'comfortable',
  buttonFeel: DEFAULT_PACK?.buttonFeel ?? 'standard',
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

const ThemeAppearanceContext = createContext<ThemeAppearanceContextValue | null>(null);

export function ThemeAppearanceProvider({ children }: { children: React.ReactNode }) {
  const [appearance, setAppearanceState] = useState<AppearancePrefs>(readSavedAppearance);
  const [liveSkinTheme, setLiveSkinThemeState] = useState<LiveSkinTheme | null>(readSavedLiveSkinTheme);
  const [liveWallpaper, setLiveWallpaperState] = useState<LiveWallpaperState | null>(readSavedLiveWallpaper);
  const [systemDark, setSystemDark] = useState<boolean>(() =>
    typeof window !== 'undefined' && window.matchMedia?.('(prefers-color-scheme: dark)').matches,
  );

  const resolvedMode: 'light' | 'dark' =
    liveSkinTheme?.mode ??
    (appearance.modePreference === 'system'
      ? (systemDark ? 'dark' : 'light')
      : appearance.modePreference === 'dark' || appearance.mode === 'dark'
        ? 'dark'
        : 'light');

  const persistAppearance = useCallback((next: AppearancePrefs) => {
    try {
      localStorage.setItem(STORAGE_APPEARANCE, JSON.stringify(next));
    } catch {
      // ignore storage quota
    }
  }, []);

  const applyLiveWallpaper = useCallback((wp: LiveWallpaperState | null) => {
    setLiveWallpaperState(wp);
    try {
      if (wp?.src) localStorage.setItem(STORAGE_LIVE_WP, JSON.stringify(wp));
      else localStorage.removeItem(STORAGE_LIVE_WP);
    } catch {
      // ignore
    }
  }, []);

  const applyLiveSkinTheme = useCallback((theme: LiveSkinTheme | null) => {
    setLiveSkinThemeState(theme);
    try {
      if (theme) localStorage.setItem(STORAGE_LIVE_SKIN, JSON.stringify(theme));
      else localStorage.removeItem(STORAGE_LIVE_SKIN);
    } catch {
      // ignore
    }
    if (theme) {
      setAppearanceState((prev) => {
        const merged: AppearancePrefs = { ...prev, mode: theme.mode, modePreference: theme.mode };
        persistAppearance(merged);
        return merged;
      });
    }
  }, [persistAppearance]);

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

  useEffect(() => {
    const mq = window.matchMedia?.('(prefers-color-scheme: dark)');
    if (!mq) return;
    const onChange = (e: MediaQueryListEvent) => setSystemDark(e.matches);
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, []);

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
    root.style.removeProperty('font-size');
    const isWarmSurface = isWarmDesktopSurface(appearance);
    const surfaceTargets = [root, ...Array.from(document.querySelectorAll<HTMLElement>('.ui-theme'))];
    for (const el of surfaceTargets) {
      if (isWarmSurface) el.setAttribute('data-ui-desktop-surface', 'warm-paper');
      else el.removeAttribute('data-ui-desktop-surface');
    }

    const isDark = resolvedMode === 'dark';
    const bg = liveSkinTheme?.background || (isDark ? (isWarmSurface ? '#141210' : '#111317') : (isWarmSurface ? '#f3efe9' : '#eff1f5'));
    const border = liveSkinTheme?.border || (isDark ? '#2e2924' : '#ded7cc');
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

  const value = useMemo<ThemeAppearanceContextValue>(
    () => ({
      appearance,
      resolvedMode,
      setAppearance,
      applyAppearanceBundle,
      resetAppearance,
      liveSkinTheme,
      applyLiveSkinTheme,
      liveWallpaper,
      applyLiveWallpaper,
    }),
    [
      appearance,
      resolvedMode,
      setAppearance,
      applyAppearanceBundle,
      resetAppearance,
      liveSkinTheme,
      applyLiveSkinTheme,
      liveWallpaper,
      applyLiveWallpaper,
    ],
  );

  return <ThemeAppearanceContext.Provider value={value}>{children}</ThemeAppearanceContext.Provider>;
}

export function useThemeAppearance(): ThemeAppearanceContextValue {
  const ctx = useContext(ThemeAppearanceContext);
  if (!ctx) throw new Error('useThemeAppearance must be used inside ThemeAppearanceProvider');
  return ctx;
}
