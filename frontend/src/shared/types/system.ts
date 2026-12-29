import type { StatuslineThemeId } from './navigation';
import type { AccountGroup, KeyEntry, OfficialAccount, OfficialLiveStatus, PlatformInfo } from './client';
import type { AddonItem, CustomSkillItem, LocalClientPluginItem } from './plugin';

export interface BrandSponsorInfo {
  enabled?: boolean;
  hidden?: boolean;
  name?: string;
  url?: string;
  endpoint?: string;
}

export interface BrandMeta {
  edition?: 'oss' | 'ohlao' | string;
  appName?: string;
  displayName?: string;
  cliName?: string;
  deepLinkScheme?: string;
  homeUrl?: string;
  workshopUrl?: string;
  defaultWorkshop?: string;
  repoUrl?: string;
  hasShim?: boolean;
  lockOfficialSite?: boolean;
  localProxyEnabled?: boolean;
  localProxyDefaultPort?: number;
  sponsor?: BrandSponsorInfo;
}

export interface AppStateResponse {
  version: string;
  os: 'windows' | 'darwin' | 'linux' | string;
  arch: string;
  brand?: BrandMeta;
  endpoint: string;
  pinnedEndpoint?: string;
  endpoints?: string[];
  registerUrl?: string;
  pinnedRegister?: string;
  registerUrls?: string[];
  officialSites?: string[];
  customSites?: string[];
  allowedSites?: string[];
  workshopUrl?: string;
  customWorkshopUrl?: string;
  hideSponsor?: boolean;
  accountGroups?: AccountGroup[];
  currentId?: string;
  keys: KeyEntry[];
  activePlatform?: string;
  platformOrder?: string[];
  mode?: 'gateway' | 'official' | string;
  installDir?: string;
  downloadUrl?: string;
  downloadLabel?: string;
  agVersion?: string;
  agNativeChinese?: boolean;
  nodeOk?: boolean;
  nodeVer?: string;
  theme?: boolean;
  themeDone?: boolean;
  themeVersion?: string;
  agyFast?: boolean;
  agyFastVersion?: string;
  protocolRegistered?: boolean;
  pendingConnect?: Record<string, unknown> | null;
  pendingProfileImport?: string;
  pendingAgTheme?: string;
  addons?: AddonItem[];
  clientPlugins?: LocalClientPluginItem[];
  customSkills?: CustomSkillItem[];
  platforms: PlatformInfo[];
  officialAccounts?: OfficialAccount[];
  officialLive?: Record<string, OfficialLiveStatus>;
  activeOfficialAccounts?: Record<string, string>;
}

export interface HooksState {
  ok?: boolean;
  rehydrate?: Record<string, { enabled?: boolean; installed?: boolean; path?: string }>;
  statusline?: { enabled?: boolean; preview?: string; cliHint?: string; theme?: StatuslineThemeId | string };
  notifyHook?: { enabled?: boolean };
}

export interface BootstrapApp {
  appId: string;
  name: string;
  group: string;
  beginnerBadge?: string;
  plainIntro?: string;
  installed?: boolean;
  canAutoInstall?: boolean;
  canDirectLaunch?: boolean;
  needsNode?: boolean;
  officialUrl?: string;
  desktopUrl?: string;
  platform?: string;
  canDownloadApk?: boolean;
}

export interface BootstrapCatalog {
  ok?: boolean;
  apps?: BootstrapApp[];
  mobileApps?: BootstrapApp[];
  prereqs?: Array<{ id: string; name: string; ok: boolean; version?: string; detail?: string }>;
}

export interface DoctorCheckItem {
  id: string;
  name: string;
  status: 'ok' | 'warn' | 'err' | string;
  detail?: string;
  fixable?: boolean;
}

export interface DoctorReport {
  ok?: boolean;
  checks?: DoctorCheckItem[];
  markdown?: string;
}

export interface CockpitSnapshot {
  id: string;
  note?: string;
  label?: string;
  createdAt?: string | number;
  sizeBytes?: number;
  files?: number;
}

export interface CockpitContextHint {
  id: string;
  severity: 'err' | 'error' | 'warn' | 'warning' | 'info' | string;
  title?: string;
  explain?: string;
  actionKind?: string;
  intent?: string;
  actionTarget?: string;
  actionLabel?: string;
}

export interface CockpitOverview {
  ok?: boolean;
  hotkey?: { ok?: boolean; enabled?: boolean; combo?: string };
  contextHints?: CockpitContextHint[];
  keys?: KeyEntry[];
  snapshots?: CockpitSnapshot[];
}

export interface LogLine {
  id: number;
  ts: string;
  text: string;
  level: 'ok' | 'err' | 'warn' | 'dim' | 'info';
}

export interface UpdateCheckResult {
  ok?: boolean;
  enabled?: boolean;
  hasUpdate?: boolean;
  updateAvailable?: boolean;
  canSelfUpgrade?: boolean;
  autoSyncEnabled?: boolean;
  stagedReady?: boolean;
  stagedVersion?: string;
  latestVersion?: string;
  currentVersion?: string;
  changelog?: string[] | string;
  releaseNotes?: string;
  releaseUrl?: string;
  downloadUrl?: string;
  platform?: string;
  error?: string;
}
