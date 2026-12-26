// Core TypeScript contracts mirroring OHLAO Assistant Go backend APIs

export type TopTabId = 'main' | 'usage' | 'plugins' | 'memory' | 'enhance';
export type ClientZoneTabId = 'keys' | 'plugins' | 'memory' | 'customize';
export type UsageSubTab = 'quota' | 'insights';
export type AppearanceViewMode = 'themes' | 'diy';
export type PluginSectionId = 'mcp' | 'skills' | 'plugins' | 'guard';
export type MemorySectionId = 'graph' | 'rules' | 'shared-mcp' | 'rehydrate';
export type StatuslineThemeId = 'obsidian' | 'nord' | 'amber' | 'mono';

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

export interface ClaudeSlots {
  opus?: string;
  sonnet?: string;
  haiku?: string;
  smallFast?: string;
}

export interface KeyEntry {
  id: string;
  label: string;
  mask: string;
  groupPlatform?: string;
  groupName?: string;
  baseUrl?: string;
  model?: string;
  protocol?: string;
  claudeSlots?: ClaudeSlots;
  note?: string;
}

export interface PlatformInfo {
  id: string;
  name: string;
  group: string;
  requiredGroup?: string;
  requiredGroupLabel?: string;
  installed: boolean;
  configured: boolean;
  mode: 'gateway' | 'official' | string;
  keyId?: string;
  effectiveKeyId?: string;
  defaultModel?: string;
  protocol?: string;
  supportsProto?: boolean;
  claudeSlots?: ClaudeSlots;
  configPath?: string;
  detail?: string;
  plainIntro?: string;
  shortDesc?: string;
  beginnerBadge?: string;
  hasBackup?: boolean;
  hasCli?: boolean;
  installHint?: string;
  officialUrl?: string;
  desktopUrl?: string;
  activeOfficialAccountId?: string;
}

export interface AccountGroup {
  id: number | string;
  name: string;
  platform: string;
  groupPlatform?: string;
  rateMultiplier?: number;
}

export interface OfficialQuotaBucket {
  key: string;
  label: string;
  remainingPct: number;
  resetAt?: number;
  resetLabel?: string;
}

export interface OfficialQuotaSnapshot {
  status: 'ok' | 'expired' | 'rate_limited' | 'error' | string;
  summary?: string;
  tier?: string;
  buckets?: OfficialQuotaBucket[];
  fetchedAt?: number;
  error?: string;
}

export interface OfficialAccount {
  id: string;
  platform: 'antigravity' | 'codex' | 'claude' | 'gemini' | string;
  email?: string;
  label?: string;
  plan?: string;
  accountUid?: string;
  capturedAt?: number;
  lastUsedAt?: number;
  active?: boolean;
  quota?: OfficialQuotaSnapshot;
}

export interface OfficialLiveStatus {
  loggedIn?: boolean;
  email?: string;
  label?: string;
  plan?: string;
  accountUid?: string;
  captured?: boolean;
}

export interface AddonItem {
  id: string;
  kind: string;
  scope?: string;
  name: string;
  badge?: string;
  desc?: string;
  installed?: boolean;
  installedCount?: number;
  totalCount?: number;
  syncedClients?: string[];
}

export interface CustomSkillItem {
  name: string;
  title?: string;
  desc?: string;
  description?: string;
  sourceUrl?: string;
  source?: string;
  syncedClients?: string[];
}

export interface LocalClientPluginItem {
  id: string;
  name: string;
  clientId: string;
  version?: string;
  desc?: string;
  path: string;
  managed?: boolean;
}

export interface McpClientMeta {
  id: string;
  name: string;
  shortName?: string;
  installed?: boolean;
  configPath?: string;
}

export interface McpServerItem {
  name: string;
  transport: 'stdio' | 'http' | 'sse' | string;
  command?: string;
  args?: string[];
  url?: string;
  envKeys?: string[];
  envMasked?: Record<string, string>;
  envHints?: string[];
  clients?: Record<string, boolean>;
  enabledClients?: string[];
  anyEnabled?: boolean;
  estTokens?: number;
  desc?: string;
  category?: string;
}

export interface McpPresetItem {
  name: string;
  title?: string;
  desc?: string;
  category?: string;
  transport: 'stdio' | 'http' | 'sse' | string;
  command?: string;
  args?: string[];
  url?: string;
  envHints?: string[];
  estTokens?: number;
}

export interface McpStateResponse {
  ok?: boolean;
  servers?: McpServerItem[];
  presets?: McpPresetItem[];
  clients?: McpClientMeta[];
  totalEstTokens?: number;
  error?: string;
}

export interface DiscoverSourceStatus {
  id: string;
  name: string;
  ok: boolean;
  count: number;
  error?: string;
}

export interface McpDiscoverItem {
  name: string;
  title: string;
  desc: string;
  version?: string;
  source: 'official' | 'workshop' | string;
  sourceName: string;
  repoUrl?: string;
  transport: 'stdio' | 'http' | 'sse' | string;
  command?: string;
  args?: string[];
  url?: string;
  envHints?: string[];
  estTokens: number;
}

export interface McpDiscoverResponse {
  ok?: boolean;
  items?: McpDiscoverItem[];
  sources?: DiscoverSourceStatus[];
  cachedAt?: number;
  error?: string;
}

export interface SkillDiscoverItem {
  name: string;
  title: string;
  desc?: string;
  source: 'workshop' | 'anthropic' | 'openai' | string;
  sourceName: string;
  installUrl: string;
  repoUrl?: string;
  installed: boolean;
}

export interface SkillDiscoverResponse {
  ok?: boolean;
  items?: SkillDiscoverItem[];
  sources?: DiscoverSourceStatus[];
  cachedAt?: number;
  error?: string;
}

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
  homeUrl?: string;
  workshopUrl?: string;
  defaultWorkshop?: string;
  repoUrl?: string;
  hasShim?: boolean;
  lockOfficialSite?: boolean;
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

export interface BillingResponse {
  ok: boolean;
  plan?: string;
  planName?: string;
  primary?: string;
  detail?: string;
  todayCost?: number;
  needsTopup?: boolean;
  status?: string;
  error?: string;
}

export interface AccountCloudKey {
  id: number | string;
  name: string;
  keyMask?: string;
  groupId?: number | string;
  rateMultiplier?: number;
  quota?: number;
  quotaUsed?: number;
  status?: string;
  inLocalVault?: boolean;
  localKeyId?: string;
}

export interface AccountState {
  loggedIn: boolean;
  siteUrl: string;
  allowedSites: string[];
  email?: string;
  username?: string;
  balance?: number;
  groups?: AccountGroup[];
  keys?: AccountCloudKey[];
}

export interface InsightsClientPill {
  id: string;
  label: string;
  short?: string;
  detected?: boolean;
  sessionCount: number;
}

export interface InsightsDiscoveredSource {
  client: string;
  path: string;
  kind?: 'auto' | 'custom' | string;
}

export interface InsightsDailyPoint {
  date: string;
  tokens: number;
  costUsd: number;
  sessions?: number;
}

export interface InsightsSession {
  id: string;
  client: string;
  source?: string;
  title?: string;
  project?: string;
  model?: string;
  totalTokens?: number;
  costUsd?: number;
  cacheHitRate?: number;
  turns?: number;
  archived?: boolean;
  updatedAt?: string;
}

export interface InsightsPayload {
  ok?: boolean;
  elapsedMs?: number;
  clients?: InsightsClientPill[];
  discoveredSources?: InsightsDiscoveredSource[];
  extraDirs?: string[];
  gatewayAccount?: {
    configured?: boolean;
    ok?: boolean;
    primary?: string;
    todayCost?: number;
    needsTopup?: boolean;
    error?: string;
  };
  range?: { startDate: string; endDate: string; label?: string };
  kpi?: {
    totalSessions?: number;
    archivedSessions?: number;
    totalTokens?: number;
    totalTurns?: number;
    estimatedCostUsd?: number;
    cacheSavedUsd?: number;
    pricedSessions?: number;
    cacheHitRate?: number;
    cacheHitSessions?: number;
    totalToolCalls?: number;
    toolExecMs?: number;
    activeDurationMs?: number;
    totalModelCalls?: number;
    outputTokPerSec?: number;
  };
  rangeSeries?: InsightsDailyPoint[];
  activityHeatmap?: InsightsDailyPoint[];
  tokenBreakdown?: Record<string, number>;
  timingBreakdown?: Record<string, number>;
  cacheAnomalies?: Array<{
    id?: string;
    sessionId?: string;
    client?: string;
    source?: string;
    title?: string;
    project?: string;
    totalTokens?: number;
    cacheHitRate?: number;
    reason?: string;
    suggestion?: string;
  }>;
  topProjects?: Array<{ name: string; tokens?: number; costUsd?: number; sessions?: number; count?: number }>;
  topSkills?: Array<{ name: string; tokens?: number; count?: number }>;
  topTools?: Array<{ name: string; tokens?: number; count?: number }>;
  topCommands?: Array<{ name: string; tokens?: number; count?: number }>;
  sessions?: InsightsSession[];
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

export interface HooksState {
  ok?: boolean;
  rehydrate?: Record<string, { enabled?: boolean; installed?: boolean; path?: string }>;
  statusline?: { enabled?: boolean; preview?: string; cliHint?: string; theme?: StatuslineThemeId | string };
  notifyHook?: { enabled?: boolean };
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

export interface MemoryRulePreset {
  id: string;
  name: string;
  summary?: string;
  content: string;
  builtIn?: boolean;
  updatedAt?: string;
}

export interface MemoryRuleTarget {
  id: string;
  name: string;
  path: string;
  installed: boolean;
  synced: boolean;
  hasUserContent?: boolean;
  sizeBytes?: number;
  updatedAt?: string;
}

export interface MemoryRulesResponse {
  ok?: boolean;
  presets?: MemoryRulePreset[];
  activePresetId?: string;
  targets?: MemoryRuleTarget[];
  error?: string;
}

export interface MemoryRuleRelatedFile {
  name: string;
  path: string;
  sizeBytes: number;
}

export interface MemoryRuleTargetReadResponse {
  ok?: boolean;
  target: string;
  name: string;
  path: string;
  exists: boolean;
  installed: boolean;
  sizeBytes: number;
  updatedAt?: number;
  hasBackup?: boolean;
  synced: boolean;
  rawContent: string;
  userContent: string;
  syncedBlock: string;
  relatedFiles?: MemoryRuleRelatedFile[];
  error?: string;
}

export interface MemoryGraphEntity {
  name: string;
  entityType: string;
  observations: string[];
}

export interface MemoryGraphRelation {
  from: string;
  to: string;
  relationType: string;
}

export interface MemoryGraphResponse {
  ok?: boolean;
  path: string;
  dir: string;
  exists: boolean;
  sizeBytes: number;
  entityCount: number;
  relationCount: number;
  entities: MemoryGraphEntity[];
  relations: MemoryGraphRelation[];
  error?: string;
}

export interface NativeMemoryFileItem {
  id: string;
  clientId: string;
  clientName: string;
  name: string;
  title?: string;
  excerpt?: string;
  relPath: string;
  path: string;
  kind: string;
  sizeBytes: number;
  updatedAt: number;
}

export interface NativeMemoryClientSummary {
  id: string;
  name: string;
  rootDir: string;
  fileCount: number;
  sizeBytes: number;
}

export interface NativeMemoryListResponse {
  ok?: boolean;
  clients: NativeMemoryClientSummary[];
  items: NativeMemoryFileItem[];
  totalFiles: number;
  totalBytes: number;
  error?: string;
}

export interface NativeMemoryReadResponse {
  ok?: boolean;
  item?: NativeMemoryFileItem;
  content: string;
  truncated?: boolean;
  error?: string;
}

export interface KnowledgeGraphNode {
  id: string;
  label: string;
  group: 'shared' | 'native' | 'rules' | 'vault' | 'tag' | 'hub' | string;
  subgroup?: string;
  path?: string;
  relPath?: string;
  vaultName?: string;
  tags?: string[];
  summary?: string;
  sizeBytes?: number;
  updatedAt?: number;
  degree: number;
  obsCount?: number;
}

export interface KnowledgeGraphEdge {
  id: string;
  source: string;
  target: string;
  label?: string;
  kind: 'wikilink' | 'mdlink' | 'relation' | 'tag' | 'cluster' | 'mention' | string;
}

export interface KnowledgeVaultInfo {
  path: string;
  name: string;
  exists: boolean;
  noteCount: number;
}

export interface KnowledgeGraphResponse {
  ok?: boolean;
  nodes: KnowledgeGraphNode[];
  edges: KnowledgeGraphEdge[];
  vaults: KnowledgeVaultInfo[];
  tags: Array<{ tag: string; count: number }>;
  stats?: {
    totalNodes?: number;
    totalEdges?: number;
    sharedCount?: number;
    nativeCount?: number;
    rulesCount?: number;
    vaultCount?: number;
    tagCount?: number;
    hubCount?: number;
  };
  error?: string;
}

export interface KnowledgeGraphNeighborRef {
  id: string;
  label: string;
  group: string;
  kind: string;
  edge?: string;
}

export interface KnowledgeGraphNodeDetailResponse {
  ok?: boolean;
  node: KnowledgeGraphNode;
  content: string;
  truncated?: boolean;
  observations?: string[];
  outlinks: KnowledgeGraphNeighborRef[];
  backlinks: KnowledgeGraphNeighborRef[];
  error?: string;
}

export interface MemoryMcpEngine {
  id: string;
  name: string;
  title?: string;
  desc?: string;
  command?: string;
  args?: string[];
  clients?: Record<string, boolean>;
  enabledClients?: string[];
  anyEnabled?: boolean;
  estTokens?: number;
}

export interface MemoryMcpStatusResponse {
  ok?: boolean;
  engines?: MemoryMcpEngine[];
  graphPath?: string;
  graphSizeBytes?: number;
  entityCount?: number;
  relationCount?: number;
  clients?: McpClientMeta[];
  error?: string;
}

export interface MemoryHealthItem {
  id: string;
  category: string;
  label: string;
  desc?: string;
  fileCount: number;
  sizeBytes: number;
  samplePaths?: string[];
}

export interface MemoryHealthClientSummary {
  id: string;
  name: string;
  fileCount: number;
  sizeBytes: number;
  categories?: Record<string, number>;
}

export interface MemoryHealthResponse {
  ok?: boolean;
  items?: MemoryHealthItem[];
  clients?: MemoryHealthClientSummary[];
  totalFiles?: number;
  totalBytes?: number;
  scannedAt?: string;
  error?: string;
}

export interface MemoryCleanResponse {
  ok?: boolean;
  cleanedFiles?: number;
  freedBytes?: number;
  health?: MemoryHealthResponse;
  error?: string;
}

export interface GuardRule {
  id: string;
  name: string;
  desc?: string;
  description?: string;
  severity?: string;
  example?: string;
  enabled: boolean;
}

export interface GuardClientStatus {
  id?: string;
  name?: string;
  installed?: boolean;
  enabled?: boolean;
  path?: string;
  mode?: string;
}

export type GuardClientEntry = boolean | GuardClientStatus;

export interface GuardEvent {
  ts?: string | number;
  time?: string | number;
  timestamp?: string | number;
  client?: string;
  ruleId?: string;
  ruleName?: string;
  reason?: string;
  command?: string;
}

export interface GuardStateResponse {
  ok?: boolean;
  rules?: GuardRule[];
  disabledRuleIds?: string[];
  allowlist?: string[];
  clients?: Record<string, GuardClientEntry>;
  recentEvents?: GuardEvent[];
  cliReady?: boolean;
  error?: string;
}

export interface GuardTestResponse {
  ok?: boolean;
  blocked?: boolean;
  ruleId?: string;
  ruleName?: string;
  reason?: string;
  matchedAllowlist?: string;
  error?: string;
}

export interface InsightsExportMdResponse {
  ok?: boolean;
  filename?: string;
  markdown?: string;
  error?: string;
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
