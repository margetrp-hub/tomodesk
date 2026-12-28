// Stage-2 alerts / notification center + doctor wizard API types.
// Mirrors internal/features/alerts and internal/features/cockpit
// (doctor_wizard.go) JSON contracts. Gateway-real numbers and local
// insights estimates are separate fields by design — never merge them
// in the UI either.

export type AlertSeverity = 'warning' | 'critical' | 'info' | string;

export interface AlertNotification {
  id: string;
  rule: string;
  severity: AlertSeverity;
  platformId?: string;
  platformIds?: string[];
  title: string;
  body: string;
  /** Frontend route hint from the core: /account | /installer | /settings | /usage … */
  action?: string;
  createdAt: number; // unix seconds
  readAt?: number; // absent = unread
}

export interface AlertsListResp {
  ok: boolean;
  notifications: AlertNotification[];
  unreadCount: number;
  warning?: string;
}

export interface AlertSettings {
  enabled: boolean;
  balanceWarnUsd: number;
  balanceCriticalUsd: number;
  keyExpiryWarnDays: number;
  keyExpiryCriticalDays: number;
  cooldownHours: number;
  notifyClientUpdate: boolean;
}

export interface AlertSettingsResp {
  ok: boolean;
  settings: AlertSettings;
  warning?: string;
}

export type UsageEntryStatus = 'ok' | 'low' | 'critical' | 'unknown' | string;

export interface UsageSummaryEntry {
  platformId: string;
  name: string;
  group: string;
  mode: string;
  installed?: boolean;
  configured?: boolean;
  status: UsageEntryStatus;
  unknownReason?: string;
  keyId?: string;
  keyLabel?: string;
  keyMask?: string;
  endpoint?: string;
  // Gateway-real (absent when unknown, never estimated)
  balanceUsd?: number;
  quotaUsedUsd?: number;
  quotaRemainingUsd?: number;
  todayCostUsd?: number;
  todayTokens?: number;
  balanceSource?: string;
  balanceError?: string;
  keyExpiresAt?: string;
  keyDaysUntilExpiry?: number;
  keyExpirySource?: string;
  keyExpiryUnknownReason?: string;
  // Local insights estimate (separate source, labelled as estimate)
  localDetected?: boolean;
  localSessionCount?: number;
  localTotalTokens?: number;
  localTodayTokens?: number;
  localTodayCostUsd?: number;
  localSource?: string;
  localUnknownReason?: string;
  readAt: number;
}

export interface UsageSummaryTotals {
  platformCount: number;
  knownCount: number;
  unknownCount: number;
  distinctWallets: number;
  balanceUsd?: number;
  todayCostUsd?: number;
  localTodayCostUsd?: number;
}

export interface UsageSummary {
  generatedAt: number;
  platforms: UsageSummaryEntry[];
  totals: UsageSummaryTotals;
}

export interface UsageSummaryResp {
  ok: boolean;
  summary: UsageSummary;
}

// ---------- Doctor wizard ----------

export type DoctorWizardStatus = 'ok' | 'warn' | 'error' | 'unknown' | string;

export interface DoctorWizardItem {
  id: string;
  scope: string;
  platformId?: string;
  platformName?: string;
  kind: string;
  title: string;
  status: DoctorWizardStatus;
  detail: string;
  configPath?: string;
  endpointHost?: string;
  keyMask?: string;
  version?: string;
  minVersion?: string;
  autoFixable: boolean;
  fixActionId?: string;
  manualGuide?: string;
}

export interface DoctorWizardPlatformRollup {
  id: string;
  name: string;
  installed: boolean;
  configured: boolean;
  worstStatus: DoctorWizardStatus;
  itemIds: string[];
}

export interface DoctorWizardSummary {
  total: number;
  ok: number;
  warn: number;
  error: number;
  unknown: number;
  autoFixable: number;
}

export interface DoctorWizardResult {
  schema: string;
  generatedAt: string;
  os: string;
  arch: string;
  appVersion?: string;
  summary: DoctorWizardSummary;
  platforms: DoctorWizardPlatformRollup[];
  items: DoctorWizardItem[];
}

export interface DoctorWizardResp {
  ok: boolean;
  wizard: DoctorWizardResult;
}

export interface DoctorWizardFixResult {
  itemId: string;
  fixActionId?: string;
  attempted: boolean;
  success: boolean;
  beforeStatus?: DoctorWizardStatus;
  afterStatus?: DoctorWizardStatus;
  beforeDetail?: string;
  afterDetail?: string;
  backupId?: string;
  backupFiles?: number;
  undoToken?: string;
  message: string;
  manualGuide?: string;
}

export interface DoctorWizardFixResp {
  ok: boolean;
  results: DoctorWizardFixResult[];
  summary: DoctorWizardSummary;
}
