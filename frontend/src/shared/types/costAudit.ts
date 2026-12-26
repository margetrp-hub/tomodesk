export interface AuditTokenUsage {
  inputTokens: number;
  cacheCreateTokens: number;
  cacheReadTokens: number;
  outputTokens: number;
  totalInputTokens: number;
}

export interface AuditCostBreakdown {
  model: string;
  priceRule: string;
  officialCostUsd: number;
  uncachedEquivalentUsd: number;
  cacheSavedUsd: number;
  cacheHitRatePct: number;
  expectedCacheDiscount: number;
}

export interface AuditTurnResult {
  turn: number;
  role: 'cold' | 'cache_hit' | string;
  latencyMs: number;
  modelReturned?: string;
  usage: AuditTokenUsage;
  cost: AuditCostBreakdown;
  deductedQuota?: number | null;
  deductSignal?: string;
  realMultiplier?: number | null;
  uncachedMultiplier?: number | null;
  error?: string;
}

export interface IQQuestionSpec {
  id: string;
  label: string;
  prompt: string;
  expectedKeyword: string;
}

export interface IQQuestionResult {
  id: string;
  label: string;
  prompt: string;
  expectedKeyword: string;
  reply: string;
  passed: boolean;
  latencyMs: number;
  modelReturned?: string;
  error?: string;
}

export interface IQAuditResult {
  checkedAt: number;
  model: string;
  protocol: string;
  passed: boolean;
  passCount: number;
  totalCount: number;
  summary: string;
  questions: IQQuestionResult[];
}

export interface StreamChunkSample {
  offsetMs: number;
  kind: string;
  text?: string;
}

export interface FakeFirstTokenResult {
  checkedAt: number;
  model: string;
  protocol: string;
  headerTtfbMs: number;
  firstSseEventMs: number;
  firstReasoningMs?: number;
  realFirstCharMs: number;
  secondVisibleChunkMs?: number;
  secondChunkGapMs: number;
  maxInterChunkGapMs: number;
  totalDurationMs: number;
  emptyChunksBeforeRealChar: number;
  whitespaceOnlyChunks: number;
  visibleChunks: number;
  totalChunks: number;
  outputChars: number;
  firstVisibleText?: string;
  outputPreview?: string;
  fakeFirstTokenDetected: boolean;
  fakeType: 'clean' | 'empty_padding' | 'first_char_stall' | 'buffered_dump' | 'unverified' | string;
  diagnosis: string;
  timeline?: StreamChunkSample[];
  error?: string;
}

export interface AuditReport {
  ok: boolean;
  id: string;
  keyId: string;
  keyLabel?: string;
  keyMask?: string;
  siteHost?: string;
  protocol: string;
  model: string;
  priceRule: string;
  auditedAt: number;
  nominalMultiplier: number;
  quotaCnyRate?: number;
  balanceSource: string;
  deductSignalLabel?: string;
  turns?: AuditTurnResult[];
  totalOfficialCostUsd: number;
  totalDeductedQuota?: number | null;
  realMultiplier?: number | null;
  ratioDriftPct?: number | null;
  cnyPerOfficialUsd?: number | null;
  officialDiscountFold?: number | null;
  billingKind: 'token' | 'per_unit' | 'unverified' | string;
  cacheTested: boolean;
  cacheHitRatePct: number;
  cacheStatus: 'discounted' | 'hit_overbilled' | 'no_hit' | 'untested' | 'hit_unverified' | string;
  cacheSummary?: string;
  turn2DeductionDropPct?: number | null;
  upstreamTodayCachePct?: number | null;
  iq?: IQAuditResult | null;
  stream?: FakeFirstTokenResult | null;
  healthStatus: 'healthy' | 'fluctuating' | 'abnormal' | 'unverified' | string;
  verdictTitle: string;
  warnings?: string[];
  error?: string;
}

export interface IQHistoryPoint {
  checkedAt: number;
  passed: boolean;
  passCount: number;
  totalCount: number;
  fakeFirstTokenDetected?: boolean;
  realFirstCharMs?: number;
}

export interface IQMonitorEntry {
  keyId: string;
  keyLabel?: string;
  siteHost?: string;
  model: string;
  protocol: string;
  enabled: boolean;
  intervalMinutes: number;
  testFakeFirstToken?: boolean;
  lastRunAt?: number;
  nextRunAt?: number;
  lastPassed?: boolean | null;
  consecutiveFails: number;
  totalRuns: number;
  passRuns: number;
  lastResult?: IQAuditResult | null;
  lastStream?: FakeFirstTokenResult | null;
  lastError?: string;
  history?: IQHistoryPoint[];
}

export interface KeyReconciliationSummary {
  keyId: string;
  keyLabel?: string;
  siteHost?: string;
  snapshotCount: number;
  observedDeductedUsd: number;
  latestBalanceUsd?: number | null;
  latestTodayCostUsd?: number | null;
  latestCacheHitPct?: number | null;
  firstSeenAt?: number;
  lastSeenAt?: number;
  latestAudit?: AuditReport | null;
}

export interface CostAuditStateResponse {
  ok: boolean;
  reports: AuditReport[];
  reconciliation: KeyReconciliationSummary[];
  monitors: IQMonitorEntry[];
  defaultIntervalMinutes: number;
  iqQuestions?: IQQuestionSpec[];
}

export interface CostAuditRunResponse {
  ok: boolean;
  error?: string;
  report: AuditReport;
  reconciliation?: KeyReconciliationSummary[];
  monitors?: IQMonitorEntry[];
}

export interface CostAuditMonitorResponse {
  ok: boolean;
  error?: string;
  monitor?: IQMonitorEntry;
  monitors?: IQMonitorEntry[];
}
