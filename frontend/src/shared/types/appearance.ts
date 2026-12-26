import type { StatuslineThemeId } from './navigation';

export type AppearanceDesign =
  | 'base'
  | 'ios'
  | 'material'
  | 'glass'
  | 'geist'
  | 'carbon'
  | 'atelier'
  | 'astryx'
  | 'brutal'
  | 'nexus'
  | 'bento'
  | 'obsidian';

export type AppearanceMode = 'light' | 'dark' | 'system';
export type AppearanceMaterial = 'solid' | 'frosted' | 'glass' | 'liquid';
export type AppearanceGlassVariant = 'clear' | 'regular' | 'tinted';
export type AppearanceDensity = 'comfortable' | 'compact';

export interface AppearancePrefs {
  pack?: string;
  design: AppearanceDesign;
  palette: string;
  mode: AppearanceMode;
  modePreference: AppearanceMode;
  material: AppearanceMaterial;
  glassVariant: AppearanceGlassVariant;
  transparency: number;
  decoration: string;
  font: string;
  headingFont: string;
  fontSize: number;
  density: AppearanceDensity;
  buttonFeel?: string;
  motion?: string;
}

export interface SkinTarget {
  id: string;
  name: string;
  kind?: string;
  installed?: boolean;
  applied?: boolean;
  scopes?: string[];
  hasBackup?: boolean;
  electron?: boolean;
}

export interface DiyConfig {
  statuslineTheme?: StatuslineThemeId | string;
  [key: string]: unknown;
}

export interface SkinsState {
  ok?: boolean;
  selectedPack?: string;
  targets?: SkinTarget[];
  diy?: DiyConfig;
}

export interface WorkshopItem {
  id: string;
  kind: 'suite' | 'wallpaper' | 'splash' | 'terminal' | string;
  name: string;
  author?: string;
  description?: string;
  previewUrl?: string;
  packId?: string;
  includedScopes?: string[];
  supportedClients?: string[];
  downloads?: number;
  installed?: boolean;
}

export interface LiveSkinTheme {
  id: string;
  name: string;
  mode: 'light' | 'dark';
  background: string;
  surface: string;
  card?: string;
  foreground: string;
  muted?: string;
  accent: string;
  accentForeground?: string;
  border?: string;
}

export interface LiveWallpaperState {
  src: string;
  opacity: number;
  fit: string;
  label?: string;
}

export interface CodexPetItem {
  id: string;
  dirName: string;
  displayName: string;
  description?: string;
  spriteVersionNumber: number;
  spritesheetPath: string;
  spriteUrl: string;
  frameWidth: number;
  frameHeight: number;
  cols: number;
  rows: number;
  bytes: number;
  rootDir: string;
}

export interface CodexPetsResponse {
  ok?: boolean;
  petsDir?: string;
  scannedDirs?: string[];
  installed?: CodexPetItem[];
  hatchCmd?: string;
  spec?: string;
  error?: string;
}
