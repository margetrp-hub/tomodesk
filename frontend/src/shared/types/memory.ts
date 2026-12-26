import type { McpClientMeta } from './plugin';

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
