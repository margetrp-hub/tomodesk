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
  ownerPlatform?: string;
  groupPlatform?: string;
  groupName?: string;
  baseUrl?: string;
  model?: string;
  protocol?: string;
  claudeSlots?: ClaudeSlots;
  note?: string;
  nominalMultiplier?: number;
  quotaCnyRate?: number;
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
  executablePath?: string;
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
  extraText?: string;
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
  dismissed?: boolean;
}

export interface BillingResponse {
  ok: boolean;
  empty?: boolean;
  mode?: string;
  plan?: string;
  planName?: string;
  primary?: string;
  detail?: string;
  remainingUsd?: number;
  limitUsd?: number;
  usedUsd?: number;
  balanceUsd?: number;
  quotaUsedUsd?: number;
  unlimited?: boolean;
  currency?: string;
  todayCost?: number;
  todayRequests?: number;
  todayTokens?: number;
  todayInputTokens?: number;
  todayOutputTokens?: number;
  todayCacheReadTokens?: number;
  totalCost?: number;
  totalRequests?: number;
  totalTokens?: number;
  dailyUsageUsd?: number;
  dailyLimitUsd?: number;
  weeklyUsageUsd?: number;
  weeklyLimitUsd?: number;
  monthlyUsageUsd?: number;
  monthlyLimitUsd?: number;
  expiresAt?: string;
  daysUntilExpiry?: number;
  cacheHitRate?: number;
  hasCacheStat?: boolean;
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
