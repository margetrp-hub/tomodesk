export interface InsightsClientPill {
  id: string;
  label?: string;
  name?: string;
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
  calls?: number;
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
    inputTokens?: number;
    outputTokens?: number;
    cacheReadTokens?: number;
    cacheWriteTokens?: number;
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
  hourlySeries?: InsightsDailyPoint[];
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

export interface InsightsExportMdResponse {
  ok?: boolean;
  filename?: string;
  markdown?: string;
  error?: string;
}
