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
  driftClients?: string[];
  hasDrift?: boolean;
  enabledClients?: string[];
  lastEnabledClients?: string[];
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

export interface SkillMatrixClient {
  id: string;
  name: string;
  shortName: string;
  dir: string;
  installed: boolean;
  skillCount: number;
}

export interface SkillMatrixRow {
  name: string;
  title: string;
  desc: string;
  sourceUrl?: string;
  clients: Record<string, boolean>;
  sharedClients?: Record<string, boolean>;
  driftClients?: string[];
  hasDrift?: boolean;
  syncedCount: number;
  installed: boolean;
}

export interface SkillMatrixResponse {
  ok?: boolean;
  clients?: SkillMatrixClient[];
  skills?: SkillMatrixRow[];
  driftCount?: number;
  error?: string;
}

export interface SkillsShItem {
  id: string;
  name: string;
  source: string;
  skillId: string;
  installs: number;
  installUrl: string;
  repoUrl: string;
  installed?: boolean;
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
