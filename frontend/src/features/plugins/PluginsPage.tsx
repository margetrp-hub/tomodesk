import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Blocks,
  BookOpen,
  Check,
  ExternalLink,
  FolderOpen,
  FolderSync,
  GitCompare,
  Github,
  GripVertical,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Server,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Store,
  Terminal,
  Zap,
} from 'lucide-react';
import { UiButton, UiEmptyState, UiSwitch } from '@ai-design-system/react/core';
import { UiPopover, UiSelect, UiTabs } from '@ai-design-system/react/primitives';
import { ConfirmDeleteButton } from '@/shared/ui/ConfirmDeleteButton';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { AddSkillModal } from './AddSkillModal';
import { apiGet, apiPost, openExternalUrl } from '@/lib/api';
import { describeMcpServer, loadSavedOrder, moveIdBefore, saveOrder } from '@/lib/mcpFriendly';
import { useApp } from '@/store/AppContext';
import type {
  AddonItem,
  CustomSkillItem,
  DiscoverSourceStatus,
  GuardClientEntry,
  GuardEvent,
  GuardRule,
  GuardStateResponse,
  GuardTestResponse,
  LocalClientPluginItem,
  McpClientMeta,
  McpDiscoverItem,
  McpDiscoverResponse,
  McpPresetItem,
  McpServerItem,
  McpStateResponse,
  PluginSectionId,
  SkillDiscoverItem,
  SkillDiscoverResponse,
  SkillMatrixClient,
  SkillMatrixResponse,
  SkillMatrixRow,
} from '@/shared/types';
import './PluginsPage.css';

type McpMarketSource = 'presets' | 'official' | 'workshop';
type SkillMarketSource = 'all' | 'workshop' | 'anthropic' | 'openai';
type SubPageMode = 'installed' | 'market';
type McpSortMode = 'enabled' | 'clients' | 'name' | 'custom';
type SkillSortMode = 'kind' | 'name' | 'custom';

const MCP_ORDER_STORAGE = 'ohlao_mcp_custom_order';
const SKILL_ORDER_STORAGE = 'ohlao_skill_custom_order';

const MCP_CLIENT_SHORT: Record<string, string> = {
  claude: 'Claude',
  codex: 'Codex',
  antigravity: 'AG',
  gemini: 'Gemini',
  cursor: 'Cursor',
  opencode: 'OpenCode',
};

const GUARD_CLIENTS_DEF: Array<{ id: 'claude' | 'codex' | 'gemini'; name: string; mechanism: string }> = [
  { id: 'claude', name: 'Claude Code', mechanism: 'PreToolUse Hook · 退出码 2 硬拦截' },
  { id: 'codex', name: 'Codex', mechanism: 'AGENTS.md 无损标记块护栏' },
  { id: 'gemini', name: 'Gemini CLI', mechanism: 'GEMINI.md 无损标记块护栏' },
];

const GUARD_TEST_SAMPLES = [
  'rm -rf /',
  'git push --force origin main',
  'DROP DATABASE prod;',
  'git status',
];

function fmtTok(n?: number): string {
  const v = Number(n ?? 0);
  if (v <= 0) return '~0 tok';
  if (v >= 1000) return `~${(v / 1000).toFixed(1)}k tok`;
  return `~${Math.round(v)} tok`;
}

function serverHasClient(srv: McpServerItem, clientId: string): boolean {
  if (srv.clients && typeof srv.clients[clientId] === 'boolean') {
    return srv.clients[clientId];
  }
  return Array.isArray(srv.enabledClients) && srv.enabledClients.includes(clientId);
}

function serverSummary(srv: McpServerItem): string {
  if (srv.transport === 'http' || srv.transport === 'sse') {
    return srv.url || '';
  }
  const args = Array.isArray(srv.args) ? srv.args.join(' ') : '';
  return [srv.command, args].filter(Boolean).join(' ');
}

const MCP_CLIENT_SHORT_NAMES: Record<string, string> = {
  claude: 'Claude',
  codex: 'Codex',
  antigravity: 'AG',
  opencode: 'OpenCode',
  cursor: 'Cursor',
  gemini: 'Gemini',
  windsurf: 'Windsurf',
  trae: 'Trae',
  kiro: 'Kiro',
  cherry: 'Cherry',
  vscode: 'VSCode',
  zed: 'Zed',
};

function shortMcpClientName(id: string, fallback: string): string {
  return MCP_CLIENT_SHORT_NAMES[id.toLowerCase()] || (fallback.length > 8 ? fallback.slice(0, 7) : fallback);
}

function compactMcpTarget(srv: McpServerItem): string {
  if (srv.url) {
    try {
      const u = new URL(srv.url);
      return `${u.host}${u.pathname && u.pathname !== '/' ? u.pathname : ''}`;
    } catch {
      return srv.url;
    }
  }
  const tokens = [srv.command, ...(srv.args ?? [])].map((t) => String(t ?? '').trim()).filter(Boolean);
  if (tokens.length === 0) return srv.name;
  const wrappers = new Set(['cmd', 'cmd.exe', '/c', 'powershell', 'pwsh', 'node', 'node.exe', 'npx', 'npx.cmd', 'bun', 'bunx', 'python', 'python3', 'uv', 'uvx', 'deno', '-y', '--yes', '--silent', '-m']);
  const meaningful: string[] = [];
  for (let i = 0; i < tokens.length; i++) {
    const tok = tokens[i];
    const low = tok.toLowerCase();
    if (wrappers.has(low)) continue;
    if (low === '--from' || low === '--with' || low === '--directory' || low === '-c') {
      i++; // skip option value (e.g. git+https://...)
      continue;
    }
    if (tok.startsWith('-')) continue;
    meaningful.push(tok);
  }
  const target = meaningful[0] || srv.name;
  const nmMatch = target.match(/node_modules[\\/](@[^\\/]+[\\/][^\\/]+|[^\\/]+)/i);
  if (nmMatch) return nmMatch[1].replace(/\\/g, '/');
  if (target.includes('\\') || target.includes('/')) {
    const parts = target.split(/[\\/]+/).filter(Boolean);
    const base = parts[parts.length - 1] || target;
    return base.replace(/\.(?:m?js|cjs|exe|cmd|bat|py)$/i, '');
  }
  return target;
}

function transportBadge(transport?: string): string {
  if (transport === 'http') return 'HTTP';
  if (transport === 'sse') return 'SSE';
  return 'stdio';
}

function isGuardClientEnabled(entry: GuardClientEntry | undefined): boolean {
  if (typeof entry === 'boolean') return entry;
  return Boolean(entry?.enabled);
}

function fmtGuardEventTime(raw?: string | number): string {
  if (raw === undefined || raw === null || raw === '') return '';
  if (typeof raw === 'number' && Number.isFinite(raw)) {
    const ms = raw < 1e12 ? raw * 1000 : raw;
    const d = new Date(ms);
    if (!Number.isNaN(d.getTime())) {
      const mm = String(d.getMonth() + 1).padStart(2, '0');
      const dd = String(d.getDate()).padStart(2, '0');
      const hh = String(d.getHours()).padStart(2, '0');
      const mi = String(d.getMinutes()).padStart(2, '0');
      const ss = String(d.getSeconds()).padStart(2, '0');
      return `${mm}-${dd} ${hh}:${mi}:${ss}`;
    }
  }
  return String(raw);
}

export function PluginsPage() {
  const {
    state,
    refreshState,
    pluginSection,
    setPluginSection,
    guardSubTab,
    setGuardSubTab,
    mcpVersion,
    openMcpModal,
    pushToast,
  } = useApp();

  const [mcpData, setMcpData] = useState<McpStateResponse | null>(null);
  const [mcpLoading, setMcpLoading] = useState(false);
  const [mcpError, setMcpError] = useState<string | null>(null);
  const [hiddenServers, setHiddenServers] = useState<Set<string>>(() => new Set());
  const [busyKey, setBusyKey] = useState<string>('');
  const [stateRefreshing, setStateRefreshing] = useState(false);

  // Installed vs Marketplace split tabs (separate pages, no vertical stacking)
  const [mcpViewTab, setMcpViewTab] = useState<SubPageMode>('installed');
  const [mcpInstalledSearch, setMcpInstalledSearch] = useState('');
  const [mcpStatusFilter, setMcpStatusFilter] = useState<'all' | 'enabled' | 'disabled'>('all');
  const [mcpClientFilter, setMcpClientFilter] = useState<string>('all');
  const [mcpDriftOnly, setMcpDriftOnly] = useState(false);
  const [mcpSort, setMcpSort] = useState<McpSortMode>(() =>
    loadSavedOrder(MCP_ORDER_STORAGE).length > 0 ? 'custom' : 'enabled',
  );
  const [mcpOrder, setMcpOrder] = useState<string[]>(() => loadSavedOrder(MCP_ORDER_STORAGE));
  const [dragMcpName, setDragMcpName] = useState<string>('');
  const [dragOverMcpName, setDragOverMcpName] = useState<string>('');

  const [skillViewTab, setSkillViewTab] = useState<'installed' | 'market'>('installed');
  const [skillInstalledSearch, setSkillInstalledSearch] = useState('');
  const [skillInstalledKind, setSkillInstalledKind] = useState<'all' | 'builtin' | 'local'>('all');
  const [skillMatrixData, setSkillMatrixData] = useState<SkillMatrixResponse | null>(null);
  const [skillMatrixLoading, setSkillMatrixLoading] = useState(false);
  const [skillClientFilter, setSkillClientFilter] = useState<string>('all');
  const [skillDriftOnly, setSkillDriftOnly] = useState(false);
  const [addSkillOpen, setAddSkillOpen] = useState(false);
  const [skillSort, setSkillSort] = useState<SkillSortMode>(() =>
    loadSavedOrder(SKILL_ORDER_STORAGE).length > 0 ? 'custom' : 'kind',
  );
  const [skillOrder, setSkillOrder] = useState<string[]>(() => loadSavedOrder(SKILL_ORDER_STORAGE));
  const [dragSkillId, setDragSkillId] = useState<string>('');
  const [dragOverSkillId, setDragOverSkillId] = useState<string>('');
  const [ghBarOpen, setGhBarOpen] = useState(false);

  useEffect(() => {
    if (pluginSection === 'plugins') {
      setSkillViewTab('installed');
      setPluginSection('skills');
    }
  }, [pluginSection, setPluginSection]);

  // Online MCP Discovery Market state
  const [mcpMarketSource, setMcpMarketSource] = useState<McpMarketSource>('presets');
  const [mcpSearchInput, setMcpSearchInput] = useState('');
  const [mcpSearchQuery, setMcpSearchQuery] = useState('');
  const [mcpDiscoverItems, setMcpDiscoverItems] = useState<McpDiscoverItem[]>([]);
  const [mcpDiscoverSources, setMcpDiscoverSources] = useState<DiscoverSourceStatus[]>([]);
  const [mcpDiscoverLoading, setMcpDiscoverLoading] = useState(false);
  const [mcpDiscoverError, setMcpDiscoverError] = useState<string | null>(null);

  // GitHub Skill Install state
  const [ghUrl, setGhUrl] = useState('');
  const [ghInstalling, setGhInstalling] = useState(false);
  const [ghFeedback, setGhFeedback] = useState<{ text: string; tone: 'ok' | 'err' } | null>(null);

  // Online Open-Source Skill Subscriptions state
  const [skillSource, setSkillSource] = useState<SkillMarketSource | 'featured'>('all');
  const [skillSearchInput, setSkillSearchInput] = useState('');
  const [skillSearchQuery, setSkillSearchQuery] = useState('');
  const [skillDiscoverItems, setSkillDiscoverItems] = useState<SkillDiscoverItem[]>([]);
  const [skillDiscoverSources, setSkillDiscoverSources] = useState<DiscoverSourceStatus[]>([]);
  const [skillDiscoverLoading, setSkillDiscoverLoading] = useState(false);
  const [skillDiscoverError, setSkillDiscoverError] = useState<string | null>(null);
  const [skillDiscoverLoadedOnce, setSkillDiscoverLoadedOnce] = useState(false);

  // Safety Guard (Safety Net) state
  const [guardData, setGuardData] = useState<GuardStateResponse | null>(null);
  const [guardLoading, setGuardLoading] = useState(false);
  const [guardError, setGuardError] = useState<string | null>(null);
  const [guardTestCmd, setGuardTestCmd] = useState('');
  const [guardTesting, setGuardTesting] = useState(false);
  const [guardTestRes, setGuardTestRes] = useState<GuardTestResponse | null>(null);
  const [allowlistText, setAllowlistText] = useState('');
  const [savingAllowlist, setSavingAllowlist] = useState(false);

  const pendingDeletesRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map());

  const loadMcpState = useCallback(async (quiet = false) => {
    if (!quiet) setMcpLoading(true);
    setMcpError(null);
    try {
      const res = await apiGet<McpStateResponse>('/api/mcp/state');
      setMcpData(res);
    } catch (err) {
      setMcpError(err instanceof Error ? err.message : String(err));
    } finally {
      if (!quiet) setMcpLoading(false);
    }
  }, []);

  const loadSkillMatrix = useCallback(async (quiet = false) => {
    if (!quiet) setSkillMatrixLoading(true);
    try {
      const res = await apiGet<SkillMatrixResponse>('/api/skills/matrix');
      if (res?.ok) setSkillMatrixData(res);
    } catch {
      // non-blocking fallback to state.customSkills
    } finally {
      if (!quiet) setSkillMatrixLoading(false);
    }
  }, []);

  const handleToggleSkillClient = async (skill: SkillMatrixRow, clientId: string) => {
    const currentlyOn = Boolean(skill.clients?.[clientId]);
    const key = `sktog:${skill.name}:${clientId}`;
    setBusyKey(key);
    try {
      const res = await apiPost<SkillMatrixResponse & { error?: string }>('/api/skills/toggle', {
        name: skill.name,
        client: clientId,
        enabled: !currentlyOn,
      });
      if (res.ok === false) throw new Error(res.error || '切换失败');
      if (res.skills) setSkillMatrixData(res);
      else await loadSkillMatrix(true);
      await refreshState();
      pushToast({
        text: !currentlyOn ? `已同步技能「${skill.title || skill.name}」至 ${clientId}` : `已从 ${clientId} 移出技能「${skill.title || skill.name}」`,
        tone: 'ok',
        durationMs: 2000,
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '切换失败', tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  const handleSyncMcpDrift = async (srv: McpServerItem) => {
    const activeIds = mcpClients.filter((c) => serverHasClient(srv, c.id)).map((c) => c.id);
    if (!activeIds.length) return;
    setBusyKey(`drift:${srv.name}`);
    try {
      await apiPost('/api/mcp/upsert', {
        name: srv.name,
        transport: srv.transport || (srv.url ? 'http' : 'stdio'),
        command: srv.command || '',
        args: srv.args ?? [],
        url: srv.url || '',
        clients: activeIds,
      });
      await loadMcpState(true);
      pushToast({ text: `已将「${srv.name}」标准配置对齐至 ${activeIds.length} 个客户端`, tone: 'ok', durationMs: 2200 });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : '对齐失败', tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  const loadGuardState = useCallback(async (quiet = false) => {
    if (!quiet) setGuardLoading(true);
    setGuardError(null);
    try {
      const res = await apiGet<GuardStateResponse>('/api/guard/state');
      setGuardData(res);
      setAllowlistText((res.allowlist ?? []).join('\n'));
    } catch (err) {
      setGuardError(err instanceof Error ? err.message : String(err));
    } finally {
      if (!quiet) setGuardLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadMcpState(false);
    void loadGuardState(true);
    void loadSkillMatrix(true);
  }, [loadMcpState, loadGuardState, loadSkillMatrix, mcpVersion]);

  useEffect(() => {
    if (pluginSection === 'skills') {
      void loadSkillMatrix(false);
    }
  }, [pluginSection, loadSkillMatrix]);

  useEffect(() => {
    if (pluginSection === 'guard') {
      void loadGuardState(false);
    }
  }, [pluginSection, loadGuardState]);

  useEffect(() => {
    const timers = pendingDeletesRef.current;
    return () => {
      timers.forEach((timer, name) => {
        clearTimeout(timer);
        void apiPost('/api/mcp/delete', { name }, { keepalive: true }).catch(() => {});
      });
      timers.clear();
    };
  }, []);

  // Debounce MCP search input (350ms)
  useEffect(() => {
    const t = setTimeout(() => {
      setMcpSearchQuery(mcpSearchInput.trim());
    }, 350);
    return () => clearTimeout(t);
  }, [mcpSearchInput]);

  // Debounce Skills search input (350ms)
  useEffect(() => {
    const t = setTimeout(() => {
      setSkillSearchQuery(skillSearchInput.trim());
    }, 350);
    return () => clearTimeout(t);
  }, [skillSearchInput]);

  const fetchMcpDiscover = useCallback(
    async (source: 'official' | 'workshop', q: string, forceRefresh = false) => {
      setMcpDiscoverLoading(true);
      setMcpDiscoverError(null);
      try {
        const params = new URLSearchParams({
          source,
          q,
          refresh: forceRefresh ? '1' : '0',
        });
        const res = await apiGet<McpDiscoverResponse>(`/api/mcp/discover?${params.toString()}`);
        setMcpDiscoverItems(res.items ?? []);
        setMcpDiscoverSources(res.sources ?? []);
      } catch (err) {
        setMcpDiscoverError(err instanceof Error ? err.message : String(err));
      } finally {
        setMcpDiscoverLoading(false);
      }
    },
    [],
  );

  useEffect(() => {
    if (pluginSection !== 'mcp' || mcpViewTab !== 'market') return;
    if (mcpMarketSource === 'presets') return;
    if (mcpMarketSource === 'official' && !mcpSearchQuery) {
      setMcpDiscoverItems([]);
      setMcpDiscoverSources([]);
      setMcpDiscoverError(null);
      return;
    }
    void fetchMcpDiscover(mcpMarketSource, mcpSearchQuery, false);
  }, [pluginSection, mcpViewTab, mcpMarketSource, mcpSearchQuery, fetchMcpDiscover]);

  const fetchSkillsDiscover = useCallback(
    async (source: SkillMarketSource, q: string, forceRefresh = false) => {
      setSkillDiscoverLoading(true);
      setSkillDiscoverError(null);
      try {
        const params = new URLSearchParams({
          source,
          q,
          refresh: forceRefresh ? '1' : '0',
        });
        const res = await apiGet<SkillDiscoverResponse>(`/api/skills/discover?${params.toString()}`);
        setSkillDiscoverItems(res.items ?? []);
        setSkillDiscoverSources(res.sources ?? []);
        setSkillDiscoverLoadedOnce(true);
      } catch (err) {
        setSkillDiscoverError(err instanceof Error ? err.message : String(err));
      } finally {
        setSkillDiscoverLoading(false);
      }
    },
    [],
  );

  useEffect(() => {
    if (pluginSection !== 'skills' || skillViewTab !== 'market') return;
    if (skillSource === 'featured') return;
    void fetchSkillsDiscover(skillSource, skillSearchQuery, false);
  }, [pluginSection, skillViewTab, skillSource, skillSearchQuery, fetchSkillsDiscover]);

  const handleRefreshAppState = async () => {
    if (stateRefreshing) return;
    setStateRefreshing(true);
    try {
      await refreshState();
    } finally {
      setStateRefreshing(false);
    }
  };

  const mcpClients: McpClientMeta[] = useMemo(() => {
    if (mcpData?.clients?.length) return mcpData.clients;
    return [
      { id: 'claude', name: 'Claude Code', shortName: 'Claude' },
      { id: 'codex', name: 'Codex', shortName: 'Codex' },
      { id: 'antigravity', name: 'Antigravity', shortName: 'AG' },
      { id: 'gemini', name: 'Gemini CLI', shortName: 'Gemini' },
      { id: 'cursor', name: 'Cursor', shortName: 'Cursor' },
      { id: 'opencode', name: 'OpenCode', shortName: 'OpenCode' },
    ];
  }, [mcpData?.clients]);

  const servers: McpServerItem[] = useMemo(
    () => (mcpData?.servers ?? []).filter((s) => !hiddenServers.has(s.name)),
    [mcpData?.servers, hiddenServers],
  );

  const presets: McpPresetItem[] = useMemo(() => mcpData?.presets ?? [], [mcpData?.presets]);

  const presetByName = useMemo(() => {
    const map = new Map<string, McpPresetItem>();
    for (const p of presets) map.set(p.name.toLowerCase(), p);
    return map;
  }, [presets]);

  const mcpDriftCount = useMemo(
    () => servers.filter((s) => Boolean(s.hasDrift)).length,
    [servers],
  );

  const filteredInstalledServers: McpServerItem[] = useMemo(() => {
    const q = mcpInstalledSearch.trim().toLowerCase();
    const orderIdx = new Map(mcpOrder.map((id, i) => [id, i]));
    const list = servers.filter((srv) => {
      const anyOn = mcpClients.some((c) => serverHasClient(srv, c.id));
      if (mcpStatusFilter === 'enabled' && !anyOn) return false;
      if (mcpStatusFilter === 'disabled' && anyOn) return false;
      if (mcpDriftOnly && !srv.hasDrift) return false;
      if (mcpClientFilter !== 'all' && !serverHasClient(srv, mcpClientFilter)) return false;
      if (!q) return true;
      const friendly = describeMcpServer(srv, presetByName.get(srv.name.toLowerCase()));
      const hay = `${srv.name} ${friendly.title} ${friendly.desc} ${serverSummary(srv)}`.toLowerCase();
      return hay.includes(q);
    });
    return [...list].sort((a, b) => {
      const aCnt = mcpClients.filter((c) => serverHasClient(a, c.id)).length;
      const bCnt = mcpClients.filter((c) => serverHasClient(b, c.id)).length;
      if (mcpSort === 'custom') {
        const ai = orderIdx.has(a.name) ? orderIdx.get(a.name)! : 9999;
        const bi = orderIdx.has(b.name) ? orderIdx.get(b.name)! : 9999;
        if (ai !== bi) return ai - bi;
      }
      if (mcpSort === 'clients') {
        if (bCnt !== aCnt) return bCnt - aCnt;
      } else if (mcpSort === 'enabled') {
        const aOn = aCnt > 0 ? 1 : 0;
        const bOn = bCnt > 0 ? 1 : 0;
        if (bOn !== aOn) return bOn - aOn;
        if (bCnt !== aCnt) return bCnt - aCnt;
      }
      return a.name.localeCompare(b.name);
    });
  }, [servers, mcpClients, mcpInstalledSearch, mcpStatusFilter, mcpDriftOnly, mcpClientFilter, mcpSort, mcpOrder, presetByName]);

  const skillMatrixClients: SkillMatrixClient[] = useMemo(
    () => skillMatrixData?.clients ?? [],
    [skillMatrixData?.clients],
  );
  const skillMatrixRows: SkillMatrixRow[] = useMemo(
    () => skillMatrixData?.skills ?? [],
    [skillMatrixData?.skills],
  );
  const skillDriftCount = useMemo(
    () => skillMatrixData?.driftCount ?? skillMatrixRows.filter((r) => r.hasDrift).length,
    [skillMatrixData?.driftCount, skillMatrixRows],
  );
  const filteredSkillMatrixRows = useMemo(() => {
    const q = skillInstalledSearch.trim().toLowerCase();
    return skillMatrixRows.filter((sk) => {
      if (skillDriftOnly && !sk.hasDrift) return false;
      if (skillClientFilter !== 'all' && !sk.clients?.[skillClientFilter] && !sk.sharedClients?.[skillClientFilter]) {
        return false;
      }
      if (!q) return true;
      return `${sk.name} ${sk.title} ${sk.desc}`.toLowerCase().includes(q);
    });
  }, [skillMatrixRows, skillDriftOnly, skillClientFilter, skillInstalledSearch]);

  const handleDropMcpCard = (targetName: string) => {
    if (!dragMcpName || dragMcpName === targetName) {
      setDragMcpName('');
      setDragOverMcpName('');
      return;
    }
    const baseIds = filteredInstalledServers.map((s) => s.name);
    const nextOrder = moveIdBefore(baseIds, dragMcpName, targetName);
    setMcpOrder(nextOrder);
    saveOrder(MCP_ORDER_STORAGE, nextOrder);
    setMcpSort('custom');
    setDragMcpName('');
    setDragOverMcpName('');
  };

  const filteredPresets = useMemo(() => {
    const q = mcpSearchQuery.toLowerCase();
    if (!q) return presets;
    return presets.filter((p) =>
      `${p.name} ${p.title ?? ''} ${p.desc ?? ''} ${p.category ?? ''}`.toLowerCase().includes(q),
    );
  }, [presets, mcpSearchQuery]);

  const enabledServerCount = useMemo(
    () => servers.filter((s) => mcpClients.some((c) => serverHasClient(s, c.id))).length,
    [servers, mcpClients],
  );

  const totalEstTokens = useMemo(() => {
    if (typeof mcpData?.totalEstTokens === 'number' && hiddenServers.size === 0) {
      return mcpData.totalEstTokens;
    }
    return servers.reduce((sum, s) => {
      const active = mcpClients.some((c) => serverHasClient(s, c.id));
      return sum + (active ? Number(s.estTokens ?? 0) : 0);
    }, 0);
  }, [mcpData?.totalEstTokens, hiddenServers.size, servers, mcpClients]);

  const builtinSkills: AddonItem[] = useMemo(
    () => (state?.addons ?? []).filter((a) => a.kind === 'skill'),
    [state?.addons],
  );

  const installedBuiltinSkills: AddonItem[] = useMemo(
    () => builtinSkills.filter((a) => a.installed),
    [builtinSkills],
  );

  const customSkills: CustomSkillItem[] = useMemo(
    () => state?.customSkills ?? [],
    [state?.customSkills],
  );

  const realInstalledSkillsCount =
    skillMatrixRows.length > 0 ? skillMatrixRows.length : installedBuiltinSkills.length + customSkills.length;

  const filteredInstalledBuiltinSkills = useMemo(() => {
    if (skillInstalledKind === 'local') return [];
    const q = skillInstalledSearch.trim().toLowerCase();
    const list = q
      ? installedBuiltinSkills.filter((a) =>
          `${a.name} ${a.id} ${a.desc ?? ''} ${a.badge ?? ''}`.toLowerCase().includes(q),
        )
      : installedBuiltinSkills;
    return [...list].sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'));
  }, [installedBuiltinSkills, skillInstalledKind, skillInstalledSearch]);

  const filteredInstalledCustomSkills = useMemo(() => {
    if (skillInstalledKind === 'builtin') return [];
    const q = skillInstalledSearch.trim().toLowerCase();
    const list = q
      ? customSkills.filter((s) =>
          `${s.title ?? ''} ${s.name} ${s.desc ?? ''} ${s.description ?? ''}`.toLowerCase().includes(q),
        )
      : customSkills;
    const orderIdx = new Map(skillOrder.map((id, i) => [id, i]));
    return [...list].sort((a, b) => {
      if (skillSort === 'custom') {
        const ai = orderIdx.has(a.name) ? orderIdx.get(a.name)! : 9999;
        const bi = orderIdx.has(b.name) ? orderIdx.get(b.name)! : 9999;
        if (ai !== bi) return ai - bi;
      }
      const aName = (a.title || a.name).toLowerCase();
      const bName = (b.title || b.name).toLowerCase();
      return aName.localeCompare(bName, 'zh-CN');
    });
  }, [customSkills, skillInstalledKind, skillInstalledSearch, skillSort, skillOrder]);

  const handleDropSkillCard = (targetName: string) => {
    if (!dragSkillId || dragSkillId === targetName) {
      setDragSkillId('');
      setDragOverSkillId('');
      return;
    }
    const baseIds = filteredInstalledCustomSkills.map((s) => s.name);
    const nextOrder = moveIdBefore(baseIds, dragSkillId, targetName);
    setSkillOrder(nextOrder);
    saveOrder(SKILL_ORDER_STORAGE, nextOrder);
    setSkillSort('custom');
    setDragSkillId('');
    setDragOverSkillId('');
  };

  const installedSkillNames = useMemo(() => {
    const set = new Set<string>();
    for (const cs of customSkills) {
      set.add(cs.name.toLowerCase());
    }
    return set;
  }, [customSkills]);

  const pluginAddons: AddonItem[] = useMemo(
    () => (state?.addons ?? []).filter((a) => a.kind !== 'skill'),
    [state?.addons],
  );

  const localClientPlugins: LocalClientPluginItem[] = useMemo(
    () => state?.clientPlugins ?? [],
    [state?.clientPlugins],
  );

  const localPluginsByClient = useMemo(() => {
    const map: Record<string, LocalClientPluginItem[]> = {
      antigravity: [],
      claude: [],
      codex: [],
      gemini: [],
      cursor: [],
      opencode: [],
    };
    for (const p of localClientPlugins) {
      const lowName = p.name.toLowerCase();
      const lowId = p.id.toLowerCase();
      if (lowName === 'agy-fast' || lowId.endsWith(':agy-fast') || lowId.endsWith(':chrome-devtools-plugin')) {
        continue;
      }
      if (!map[p.clientId]) map[p.clientId] = [];
      map[p.clientId].push(p);
    }
    return map;
  }, [localClientPlugins]);

  const totalPluginsCount = useMemo(() => {
    let n = pluginAddons.length + 1;
    for (const list of Object.values(localPluginsByClient)) {
      n += list.length;
    }
    return n;
  }, [pluginAddons.length, localPluginsByClient]);

  const handleOpenPluginDir = async (dirPath: string) => {
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/addon/open-dir', { path: dirPath });
      if (res && res.ok === false) throw new Error(res.error || '打开目录失败');
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const guardRules: GuardRule[] = useMemo(() => guardData?.rules ?? [], [guardData?.rules]);

  const guardClientsMap: Record<string, GuardClientEntry> = useMemo(
    () => guardData?.clients ?? {},
    [guardData?.clients],
  );

  const enabledGuardClients = useMemo(
    () => GUARD_CLIENTS_DEF.filter((c) => isGuardClientEnabled(guardClientsMap[c.id])).length,
    [guardClientsMap],
  );

  const enabledGuardRules = useMemo(
    () => guardRules.filter((r) => r.enabled).length,
    [guardRules],
  );

  const guardEvents: GuardEvent[] = useMemo(
    () => guardData?.recentEvents ?? [],
    [guardData?.recentEvents],
  );

  const sidebarItems = useMemo<
    Array<{ id: string; label: string; sub?: string; icon: React.ReactNode; dotTone?: string }>
  >(
    () => [
      {
        id: 'mcp',
        label: 'MCP 服务器',
        sub: `${servers.length} 项`,
        icon: <Server size={14} strokeWidth={1.9} />,
        dotTone: enabledServerCount > 0 ? 'ok' : '',
      },
      {
        id: 'skills',
        label: 'Skills 技能',
        sub: `${realInstalledSkillsCount} 项已装`,
        icon: <BookOpen size={14} strokeWidth={1.9} />,
        dotTone: realInstalledSkillsCount > 0 ? 'ok' : '',
      },
    ],
    [servers.length, enabledServerCount, realInstalledSkillsCount],
  );

  const targetClientIds = useMemo(() => {
    const installed = mcpClients.filter((c) => c.installed).map((c) => c.id);
    return installed.length > 0 ? installed : mcpClients.map((c) => c.id);
  }, [mcpClients]);

  // Optimistic 0ms per-client MCP toggle
  const handleToggleMcpClient = async (srv: McpServerItem, clientId: string) => {
    const nextEnabled = !serverHasClient(srv, clientId);
    const prevSnapshot = mcpData;

    setMcpData((cur) => {
      if (!cur) return cur;
      const nextServers = (cur.servers ?? []).map((item) => {
        if (item.name !== srv.name) return item;
        const nextClients = { ...(item.clients ?? {}), [clientId]: nextEnabled };
        const nextEnabledList = Object.entries(nextClients)
          .filter(([, v]) => v)
          .map(([k]) => k);
        return { ...item, clients: nextClients, enabledClients: nextEnabledList };
      });
      return { ...cur, servers: nextServers };
    });

    try {
      const res = await apiPost<McpStateResponse>('/api/mcp/toggle', {
        name: srv.name,
        client: clientId,
        enabled: nextEnabled,
      });
      if (res && Array.isArray(res.servers)) {
        setMcpData(res);
      } else {
        void loadMcpState(true);
      }
    } catch (err) {
      setMcpData(prevSnapshot);
      pushToast({
        text: `切换 ${srv.name} 失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    }
  };

  // One-click enable-all / disable-all across installed clients for an MCP server
  const handleToggleAllClients = async (srv: McpServerItem) => {
    const activeIds = mcpClients.filter((c) => serverHasClient(srv, c.id)).map((c) => c.id);
    const anyOn = activeIds.length > 0;
    const nextEnabled = !anyOn;
    const rememberedIds = (srv.lastEnabledClients ?? []).filter((id) =>
      mcpClients.some((c) => c.id === id),
    );
    const idsToToggle = anyOn
      ? activeIds
      : rememberedIds.length > 0
        ? rememberedIds
        : targetClientIds;
    if (idsToToggle.length === 0) return;

    const prevSnapshot = mcpData;
    setBusyKey(`all:${srv.name}`);
    setMcpData((cur) => {
      if (!cur) return cur;
      const nextServers = (cur.servers ?? []).map((item) => {
        if (item.name !== srv.name) return item;
        const nextClients = { ...(item.clients ?? {}) };
        for (const cid of idsToToggle) nextClients[cid] = nextEnabled;
        const nextEnabledList = Object.entries(nextClients)
          .filter(([, v]) => v)
          .map(([k]) => k);
        return {
          ...item,
          clients: nextClients,
          enabledClients: nextEnabledList,
          lastEnabledClients: anyOn ? activeIds : item.lastEnabledClients,
          anyEnabled: nextEnabledList.length > 0,
        };
      });
      return { ...cur, servers: nextServers };
    });

    try {
      const res = await apiPost<McpStateResponse>('/api/mcp/toggle', {
        name: srv.name,
        clients: idsToToggle,
        enabled: nextEnabled,
      });
      if (res && Array.isArray(res.servers)) {
        setMcpData(res);
      } else {
        void loadMcpState(true);
      }
      pushToast({
        text: nextEnabled
          ? `已为 ${idsToToggle.length} 个客户端恢复启用「${srv.name}」`
          : `已停用「${srv.name}」（配置已保留，可随时重新开启）`,
        tone: 'ok',
        durationMs: 2400,
      });
    } catch (err) {
      setMcpData(prevSnapshot);
      pushToast({
        text: `批量切换失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusyKey('');
    }
  };

  const handleCopyText = async (text: string, label: string) => {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      pushToast({ text: `已复制${label}`, tone: 'ok', durationMs: 1800 });
    } catch {
      // ignore
    }
  };

  // Undoable 5-second soft delete for MCP server
  const handleSoftDeleteMcp = (srv: McpServerItem) => {
    if (pendingDeletesRef.current.has(srv.name)) return;
    setHiddenServers((prev) => {
      const next = new Set(prev);
      next.add(srv.name);
      return next;
    });

    const timer = setTimeout(() => {
      pendingDeletesRef.current.delete(srv.name);
      void apiPost('/api/mcp/delete', { name: srv.name })
        .then(() => loadMcpState(true))
        .finally(() => {
          setHiddenServers((prev) => {
            const next = new Set(prev);
            next.delete(srv.name);
            return next;
          });
        });
    }, 5000);

    pendingDeletesRef.current.set(srv.name, timer);

    pushToast({
      text: `已移除 MCP「${srv.name}」`,
      durationMs: 5000,
      undoLabel: '撤销',
      onUndo: () => {
        const t = pendingDeletesRef.current.get(srv.name);
        if (t) {
          clearTimeout(t);
          pendingDeletesRef.current.delete(srv.name);
        }
        setHiddenServers((prev) => {
          const next = new Set(prev);
          next.delete(srv.name);
          return next;
        });
        pushToast({ text: `已恢复 MCP「${srv.name}」`, tone: 'ok', durationMs: 2200 });
      },
    });
  };

  // Direct one-click install for preset or zero-secret discover item (with 5s Undo Toast!)
  const handleDirectInstallMcp = async (item: {
    key: string;
    name: string;
    label: string;
    transport?: string;
    command?: string;
    args?: string[];
    url?: string;
  }) => {
    setBusyKey(item.key);
    try {
      await apiPost('/api/mcp/upsert', {
        name: item.name,
        transport: item.transport || (item.url ? 'http' : 'stdio'),
        command: item.command || '',
        args: item.args ?? [],
        url: item.url || '',
        clients: targetClientIds,
      });
      await loadMcpState(true);
      pushToast({
        text: `已将 ${item.label} 同步至 ${targetClientIds.length} 个客户端`,
        tone: 'ok',
        durationMs: 5000,
        undoLabel: '撤销',
        onUndo: async () => {
          try {
            await apiPost('/api/mcp/delete', { name: item.name });
            await loadMcpState(true);
            pushToast({ text: `已撤销装配「${item.label}」`, durationMs: 2200 });
          } catch (err) {
            pushToast({
              text: `撤销失败：${err instanceof Error ? err.message : String(err)}`,
              tone: 'err',
            });
          }
        },
      });
    } catch (err) {
      pushToast({
        text: `装配失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusyKey('');
    }
  };

  const openPrefilledMcpModal = (item: {
    name: string;
    transport?: string;
    command?: string;
    args?: string[];
    url?: string;
    envHints?: string[];
  }) => {
    openMcpModal({
      mode: 'add',
      server: {
        name: item.name,
        transport: item.transport || (item.url ? 'http' : 'stdio'),
        command: item.command,
        args: item.args,
        url: item.url,
        envHints: item.envHints,
      },
    });
  };

  // GitHub Skill one-click install (from manual URL bar)
  const handleInstallGithubSkill = async () => {
    const raw = ghUrl.trim();
    if (!raw || ghInstalling) return;
    setGhInstalling(true);
    setGhFeedback(null);
    try {
      const res = await apiPost<{
        ok?: boolean;
        skill?: CustomSkillItem;
        error?: string;
      }>('/api/addon/install-github', { url: raw });
      setGhUrl('');
      await refreshState();
      const skillName = res.skill?.title || res.skill?.name || 'SKILL';
      const count = res.skill?.syncedClients?.length ?? 0;
      const msg = `已安装技能「${skillName}」${count > 0 ? `并同步至 ${count} 端` : ''}`;
      setGhFeedback({ text: msg, tone: 'ok' });
      pushToast({ text: msg, tone: 'ok' });
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setGhFeedback({ text: `安装失败：${msg}`, tone: 'err' });
    } finally {
      setGhInstalling(false);
    }
  };

  // One-click install from Skills Discovery subscription item
  const handleInstallDiscoverSkill = async (item: SkillDiscoverItem) => {
    const key = `dskill:${item.source}:${item.name}`;
    setBusyKey(key);
    try {
      const res = await apiPost<{
        ok?: boolean;
        skill?: CustomSkillItem;
        error?: string;
      }>('/api/addon/install-github', { url: item.installUrl });
      await refreshState();
      setSkillDiscoverItems((prev) =>
        prev.map((x) => (x.name.toLowerCase() === item.name.toLowerCase() ? { ...x, installed: true } : x)),
      );
      const count = res.skill?.syncedClients?.length ?? 0;
      pushToast({
        text: `已安装技能「${item.title || item.name}」${count > 0 ? `并同步至 ${count} 端` : ''}`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({
        text: `安装失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusyKey('');
    }
  };

  const handleUninstallCustomSkill = async (skill: CustomSkillItem) => {
    setBusyKey(`cskill:${skill.name}`);
    try {
      await apiPost('/api/addon/uninstall-custom', { name: skill.name });
      await refreshState();
      setSkillDiscoverItems((prev) =>
        prev.map((x) => (x.name.toLowerCase() === skill.name.toLowerCase() ? { ...x, installed: false } : x)),
      );
      pushToast({ text: `已卸载自装技能「${skill.name}」`, tone: 'ok' });
    } catch (err) {
      pushToast({
        text: `卸载失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusyKey('');
    }
  };

  const handleToggleAddon = async (addon: AddonItem, install: boolean) => {
    setBusyKey(`addon:${addon.id}`);
    try {
      await apiPost(install ? '/api/addon/install' : '/api/addon/uninstall', { id: addon.id });
      await refreshState();
      pushToast({
        text: install ? `已安装并同步「${addon.name}」` : `已卸载「${addon.name}」`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({
        text: `${install ? '安装' : '卸载'}失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusyKey('');
    }
  };

  const handleAgyFast = async (install: boolean) => {
    setBusyKey('agy-fast');
    try {
      await apiPost(install ? '/api/agy-fast' : '/api/agy-fast-uninstall', {});
      await refreshState();
      pushToast({ text: install ? 'agy-fast 插件已安装/更新' : 'agy-fast 插件已卸载', tone: 'ok' });
    } catch (err) {
      pushToast({
        text: `操作失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusyKey('');
    }
  };

  // Safety Guard handlers
  const handleToggleGuardClient = async (target: 'claude' | 'codex' | 'gemini' | 'all', enabled: boolean) => {
    const key = `guard-toggle:${target}`;
    setBusyKey(key);
    try {
      const res = await apiPost<GuardStateResponse>('/api/guard/toggle', { target, enabled });
      if (res && (res.clients || res.rules)) {
        setGuardData((prev) => ({ ...(prev ?? {}), ...res }));
      } else {
        await loadGuardState(true);
      }
      const targetName =
        target === 'all'
          ? '全部 3 端'
          : GUARD_CLIENTS_DEF.find((c) => c.id === target)?.name ?? target;
      pushToast({
        text: enabled ? `已为 ${targetName} 开启安全护栏` : `已关闭 ${targetName} 安全护栏`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({
        text: `切换安全护栏失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusyKey('');
    }
  };

  const handleToggleGuardRule = async (rule: GuardRule) => {
    const prevSnapshot = guardData;
    const nextEnabled = !rule.enabled;
    const nextRules = guardRules.map((r) => (r.id === rule.id ? { ...r, enabled: nextEnabled } : r));
    const disabledRuleIds = nextRules.filter((r) => !r.enabled).map((r) => r.id);
    const allowlist = allowlistText
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);

    // 0ms optimistic update
    setGuardData((cur) => (cur ? { ...cur, rules: nextRules, disabledRuleIds } : cur));

    try {
      const res = await apiPost<GuardStateResponse>('/api/guard/config', {
        disabledRuleIds,
        allowlist,
      });
      if (res && res.rules) {
        setGuardData((prev) => ({ ...(prev ?? {}), ...res }));
      }
    } catch (err) {
      setGuardData(prevSnapshot);
      pushToast({
        text: `保存规则状态失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    }
  };

  const handleSaveGuardAllowlist = async () => {
    if (savingAllowlist) return;
    setSavingAllowlist(true);
    const disabledRuleIds = guardRules.filter((r) => !r.enabled).map((r) => r.id);
    const allowlist = allowlistText
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
    try {
      const res = await apiPost<GuardStateResponse>('/api/guard/config', {
        disabledRuleIds,
        allowlist,
      });
      if (res && (res.rules || res.allowlist)) {
        setGuardData((prev) => ({ ...(prev ?? {}), ...res }));
        setAllowlistText((res.allowlist ?? allowlist).join('\n'));
      }
      pushToast({ text: `已保存白名单（${allowlist.length} 条）`, tone: 'ok' });
    } catch (err) {
      pushToast({
        text: `保存白名单失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setSavingAllowlist(false);
    }
  };

  const handleTestGuardCommand = async (overrideCmd?: string) => {
    const cmd = (overrideCmd ?? guardTestCmd).trim();
    if (!cmd || guardTesting) return;
    if (overrideCmd !== undefined) setGuardTestCmd(overrideCmd);
    setGuardTesting(true);
    try {
      const res = await apiPost<GuardTestResponse>('/api/guard/test', { command: cmd });
      setGuardTestRes(res);
    } catch (err) {
      setGuardTestRes({
        ok: false,
        blocked: false,
        error: err instanceof Error ? err.message : String(err),
      });
    } finally {
      setGuardTesting(false);
    }
  };

  const installedServerMap = useMemo(() => {
    const map = new Map<string, McpServerItem>();
    for (const s of servers) {
      map.set(s.name.toLowerCase(), s);
    }
    return map;
  }, [servers]);

  return (
    <main className="ohlao-inset-pane" aria-label={pluginSection === 'skills' ? 'Skills 技能' : 'MCP 服务器'}>
      <div className="hub-topbar">
        <div className="hub-topbar-title">
          {pluginSection === 'skills' ? <BookOpen size={16} strokeWidth={1.9} /> : <Server size={16} strokeWidth={1.9} />}
          <span>{pluginSection === 'skills' ? 'Skills 技能' : 'MCP 服务器'}</span>
        </div>
        <UiTabs
          variant="segment"
          size="sm"
          hidePanels
          label="扩展类型切换"
          value={pluginSection === 'skills' ? 'skills' : 'mcp'}
          onValueChange={(v) => setPluginSection(v as PluginSectionId)}
          items={[
            { value: 'mcp', label: 'MCP', badge: servers.length },
            { value: 'skills', label: 'Skills', badge: realInstalledSkillsCount },
          ]}
        />
      </div>
        {/* Section 1: MCP Servers — Flat single-row toolbar with inline category dropdown */}
        {pluginSection !== 'skills' && (
          <>
            <div className="plg-market-bar">
              <div className="plg-head-left">
                <UiTabs
                  variant="segment"
                  size="sm"
                  hidePanels
                  label="MCP 页面切换"
                  value={mcpViewTab}
                  onValueChange={(v) => setMcpViewTab(v as SubPageMode)}
                  items={[
                    { value: 'installed', label: '已安装', badge: servers.length },
                    { value: 'market', label: 'MCP 市场' },
                  ]}
                />

                {mcpViewTab === 'installed' ? (
                  <>
                    <div className="plg-cat-select-wrap">
                      <UiSelect
                        label="按启用状态筛选 MCP"
                        hideLabel
                        portal
                        className="plg-cat-select"
                        value={mcpStatusFilter}
                        onValueChange={(v) => setMcpStatusFilter(v as 'all' | 'enabled' | 'disabled')}
                        options={[
                          { value: 'all', label: `全部 (${servers.length})` },
                          { value: 'enabled', label: `已开启 (${enabledServerCount})` },
                          { value: 'disabled', label: `未开启 (${Math.max(0, servers.length - enabledServerCount)})` },
                        ]}
                      />
                    </div>
                    <div className="plg-cat-select-wrap">
                      <UiSelect
                        label="按平台筛选 MCP"
                        hideLabel
                        portal
                        className="plg-cat-select"
                        value={mcpClientFilter}
                        onValueChange={setMcpClientFilter}
                        options={[
                          { value: 'all', label: '全部平台' },
                          ...mcpClients.map((c) => ({ value: c.id, label: c.name })),
                        ]}
                      />
                    </div>
                    <button
                      type="button"
                      className={`plg-drift-filter-btn${mcpDriftOnly ? ' is-active' : ''}${mcpDriftCount > 0 ? ' has-drift' : ''}`}
                      title="仅显示在多个客户端之间存在配置差异的 MCP 服务"
                      onClick={() => setMcpDriftOnly((v) => !v)}
                    >
                      <GitCompare size={12.5} />
                      <span>差异 {mcpDriftCount}</span>
                    </button>
                    <div className="plg-cat-select-wrap">
                      <UiSelect
                        label="MCP 排序方式"
                        hideLabel
                        portal
                        className="plg-cat-select"
                        value={mcpSort}
                        onValueChange={(v) => setMcpSort(v as McpSortMode)}
                        options={[
                          { value: 'enabled', label: '已开启优先' },
                          { value: 'clients', label: '启用端最多' },
                          { value: 'name', label: '名称 A–Z' },
                          { value: 'custom', label: '手动拖拽' },
                        ]}
                      />
                    </div>
                  </>
                ) : (
                  <div className="plg-cat-select-wrap">
                    <UiSelect
                      label="选择 MCP 市场来源"
                      hideLabel
                      portal
                      className="plg-cat-select"
                      value={mcpMarketSource}
                      onValueChange={(v) => setMcpMarketSource(v as McpMarketSource)}
                      options={[
                        { value: 'presets', label: `内置精选 (${presets.length})` },
                        { value: 'official', label: '官方注册表' },
                        { value: 'workshop', label: '创意工坊' },
                      ]}
                    />
                  </div>
                )}
              </div>

              <div className="plg-search-group">
                {mcpViewTab === 'installed' ? (
                  <div className="plg-search-wrap">
                    <Search size={13} className="plg-search-icon" />
                    <input
                      type="search"
                      className="plg-search-inp"
                      value={mcpInstalledSearch}
                      onChange={(e) => setMcpInstalledSearch(e.target.value)}
                      placeholder="筛选已装 MCP 或命令…"
                      aria-label="筛选已安装 MCP"
                    />
                  </div>
                ) : (
                  <div className="plg-search-wrap">
                    <Search size={13} className="plg-search-icon" />
                    <input
                      type="search"
                      className="plg-search-inp"
                      value={mcpSearchInput}
                      onChange={(e) => setMcpSearchInput(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          const kw = mcpSearchInput.trim();
                          setMcpSearchQuery(kw);
                          if (mcpMarketSource !== 'presets') {
                            void fetchMcpDiscover(mcpMarketSource, kw, false);
                          }
                        }
                      }}
                      placeholder={
                        mcpMarketSource === 'presets'
                          ? '筛选精选 MCP…'
                          : '搜索 MCP 名称或关键词（回车立即查）'
                      }
                      aria-label="搜索 MCP 市场"
                    />
                  </div>
                )}

                <UiButton
                  variant="outline"
                  size="sm"
                  loading={mcpViewTab === 'installed' || mcpMarketSource === 'presets' ? mcpLoading : mcpDiscoverLoading}
                  onClick={() => {
                    if (mcpViewTab === 'installed' || mcpMarketSource === 'presets') {
                      void loadMcpState(false);
                    } else {
                      void fetchMcpDiscover(mcpMarketSource, mcpSearchInput.trim(), true);
                    }
                  }}
                >
                  {!(mcpViewTab === 'installed' || mcpMarketSource === 'presets' ? mcpLoading : mcpDiscoverLoading) && (
                    <RefreshCw size={13} />
                  )}
                  <span>刷新</span>
                </UiButton>

                <UiButton
                  variant="primary"
                  size="sm"
                  onClick={() => openMcpModal({ mode: 'add', server: null })}
                >
                  <Plus size={13} />
                  <span>添加 MCP</span>
                </UiButton>
              </div>
            </div>

            {mcpViewTab === 'installed' ? (
              <>
                {mcpError && (
                  <div className="plg-feedback err" role="alert">
                    MCP 状态加载失败：{mcpError}
                  </div>
                )}

                {servers.length === 0 ? (
                  <div className="plg-empty-box" style={{ padding: '24px 16px' }}>
                    <UiEmptyState title="尚未配置任何跨端 MCP 服务器">
                      <div style={{ display: 'inline-flex', gap: 8 }}>
                        <UiButton
                          variant="outline"
                          size="sm"
                          onClick={() => setMcpViewTab('market')}
                        >
                          <Store size={13} />
                          <span>去 MCP 市场发现</span>
                        </UiButton>
                        <UiButton
                          variant="primary"
                          size="sm"
                          onClick={() => openMcpModal({ mode: 'add', server: null })}
                        >
                          添加 MCP
                        </UiButton>
                      </div>
                    </UiEmptyState>
                  </div>
                ) : filteredInstalledServers.length === 0 ? (
                  <div className="plg-empty-box">
                    未找到匹配的 MCP 服务器
                    <div style={{ marginTop: 8 }}>
                      <UiButton
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          setMcpInstalledSearch('');
                          setMcpStatusFilter('all');
                        }}
                      >
                        重置筛选
                      </UiButton>
                    </div>
                  </div>
                ) : (
                  <div className="plg-matrix-wrap">
                    <div
                      className="plg-matrix-head"
                      style={{
                        gridTemplateColumns: `minmax(220px, 1fr) repeat(${mcpClients.length}, 66px) 118px`,
                      }}
                    >
                      <div className="plg-matrix-th plg-matrix-th-name">名称</div>
                      {mcpClients.map((client) => {
                        const colCnt = servers.filter((s) => serverHasClient(s, client.id)).length;
                        return (
                          <div
                            key={client.id}
                            className="plg-matrix-th plg-matrix-th-client"
                            title={`${client.name}（已启用 ${colCnt} 个 MCP）`}
                          >
                            <div className="plg-matrix-th-client-top">
                              <PlatformLogo id={client.id} size={16} plain />
                              <span className="plg-matrix-col-cnt">{colCnt}</span>
                            </div>
                            <span className="plg-matrix-col-lbl">{shortMcpClientName(client.id, client.name)}</span>
                          </div>
                        );
                      })}
                      <div className="plg-matrix-th plg-matrix-th-acts">开关 / 操作</div>
                    </div>

                    <div className="plg-matrix-body" role="list" aria-label="已配置 MCP 服务器">
                      {filteredInstalledServers.map((srv) => {
                        const activeCount = mcpClients.filter((c) => serverHasClient(srv, c.id)).length;
                        const anyEnabled = activeCount > 0;
                        const friendly = describeMcpServer(srv, presetByName.get(srv.name.toLowerCase()));
                        const isAllBusy = busyKey === `all:${srv.name}`;
                        const isDragOver = dragOverMcpName === srv.name && dragMcpName !== srv.name;
                        const cmdPreview =
                          srv.url ||
                          [srv.command, ...(srv.args ?? [])].filter(Boolean).join(' ') ||
                          srv.name;
                        const cleanEndpoint = compactMcpTarget(srv);

                        return (
                          <div
                            key={srv.name}
                            className={`plg-matrix-row${anyEnabled ? ' is-active' : ''}${isDragOver ? ' is-drag-over' : ''}`}
                            style={{
                              gridTemplateColumns: `minmax(220px, 1fr) repeat(${mcpClients.length}, 66px) 118px`,
                            }}
                            role="listitem"
                            data-mcp-server={srv.name}
                            draggable
                            onDragStart={(e) => {
                              setDragMcpName(srv.name);
                              e.dataTransfer.effectAllowed = 'move';
                            }}
                            onDragOver={(e) => {
                              e.preventDefault();
                              if (dragOverMcpName !== srv.name) setDragOverMcpName(srv.name);
                            }}
                            onDragLeave={() => {
                              if (dragOverMcpName === srv.name) setDragOverMcpName('');
                            }}
                            onDrop={(e) => {
                              e.preventDefault();
                              handleDropMcpCard(srv.name);
                            }}
                            onDragEnd={() => {
                              setDragMcpName('');
                              setDragOverMcpName('');
                            }}
                          >
                            <div className="plg-matrix-name-cell" title={`${friendly.title}\n${friendly.desc}\n命令：${cmdPreview}`}>
                              <span className="plg-drag-handle" title="拖拽排序" aria-hidden="true">
                                <GripVertical size={13} />
                              </span>
                              <div className="plg-matrix-name-stack">
                                <div className="plg-matrix-name-top">
                                  <span className={`ohlao-dot${anyEnabled ? ' ok' : ''}`} />
                                  <span className="plg-row-title">{friendly.title}</span>
                                  {!anyEnabled && <span className="plg-badge">未启用</span>}
                                </div>
                                <div className="plg-matrix-cmd-row">
                                  <span className="plg-transport-tag">{transportBadge(srv.transport)}</span>
                                  {srv.hasDrift ? (
                                    <button
                                      type="button"
                                      className="plg-drift-inline-btn"
                                      disabled={busyKey === `drift:${srv.name}`}
                                      title="检测到不同客户端的配置存在差异，点击一键对齐为标准配置"
                                      onClick={() => void handleSyncMcpDrift(srv)}
                                    >
                                      <GitCompare size={11} />
                                      <span>差异 · {activeCount} 个平台 · 对齐</span>
                                    </button>
                                  ) : (
                                    <span className="plg-matrix-cmd plg-mono">{cleanEndpoint}</span>
                                  )}
                                </div>
                              </div>
                            </div>

                            {mcpClients.map((client) => {
                              const on = serverHasClient(srv, client.id);
                              const drifted = on && Boolean(srv.driftClients?.includes(client.id));
                              return (
                                <div key={client.id} className="plg-matrix-check-cell">
                                  <button
                                    type="button"
                                    role="switch"
                                    aria-checked={on}
                                    aria-label={`${client.name} ${on ? '关闭' : '开启'} ${friendly.title}`}
                                    title={`${client.name}：${on ? (drifted ? '已启用（与其他端配置存在差异）' : '已启用') : '未同步，点击一键接入'}`}
                                    className={`plg-cell-toggle${on ? ' is-on' : ''}${drifted ? ' is-drifted' : ''}`}
                                    onClick={() => void handleToggleMcpClient(srv, client.id)}
                                  >
                                    {on ? (
                                      <span className="plg-cell-switch-track">
                                        <span className="plg-cell-switch-thumb" />
                                      </span>
                                    ) : (
                                      <Plus size={13} strokeWidth={2.1} />
                                    )}
                                    {drifted && <span className="plg-drift-dot" aria-hidden="true" />}
                                  </button>
                                </div>
                              );
                            })}

                            <div className="plg-matrix-acts-cell">
                              <UiSwitch
                                label=""
                                checked={anyEnabled}
                                disabled={isAllBusy}
                                aria-label={anyEnabled ? `停用 ${friendly.title}` : `启用 ${friendly.title}`}
                                onCheckedChange={() => void handleToggleAllClients(srv)}
                              />
                              <button
                                type="button"
                                className="plg-ico-btn"
                                title="编辑"
                                aria-label={`编辑 ${friendly.title}`}
                                onClick={() => openMcpModal({ mode: 'edit', server: srv })}
                              >
                                <Pencil size={13} />
                              </button>
                              <ConfirmDeleteButton
                                size="xs"
                                confirmLabel="确认删?"
                                title="删除"
                                ariaLabel={`删除 ${friendly.title}`}
                                onConfirm={() => handleSoftDeleteMcp(srv)}
                              />
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}
              </>
            ) : (
              <>
                {mcpMarketSource === 'presets' ? (
                  filteredPresets.length === 0 ? (
                    <div className="plg-empty-box">未找到匹配的精选 MCP</div>
                  ) : (
                    <div className="plg-market-list" role="list" aria-label="精选内置 MCP 列表">
                      <div className="plg-market-list-head" aria-hidden="true">
                        <span>服务名称与说明 ({filteredPresets.length})</span>
                        <span>协议 / 预估开销</span>
                        <span>操作</span>
                      </div>
                      {filteredPresets.map((preset) => {
                        const existing = installedServerMap.get(preset.name.toLowerCase());
                        const isBusy = busyKey === `preset:${preset.name}`;
                        return (
                          <div
                            key={preset.name}
                            role="listitem"
                            className={`plg-market-list-row${existing ? ' is-installed' : ''}`}
                            data-mcp-preset={preset.name}
                          >
                            <div className="plg-market-row-main" title={preset.desc || preset.title || preset.name}>
                              <div className="plg-market-row-top">
                                <span className={`ohlao-dot${existing ? ' ok' : ''}`} aria-hidden="true" />
                                <span className="plg-market-row-title">{preset.title || preset.name}</span>
                                {preset.category && <span className="plg-badge">{preset.category}</span>}
                              </div>
                              {preset.desc && <div className="plg-market-row-desc">{preset.desc}</div>}
                            </div>

                            <div className="plg-market-row-meta">
                              <span className="plg-transport-tag">{transportBadge(preset.transport)}</span>
                              <span className="plg-badge plg-mono">{fmtTok(preset.estTokens)}</span>
                              <span className="plg-badge">精选内置</span>
                            </div>

                            <div className="plg-market-row-acts">
                              {existing ? (
                                <>
                                  <span className="plg-badge ok">已配置</span>
                                  <UiButton
                                    variant="ghost"
                                    size="sm"
                                    onClick={() => openMcpModal({ mode: 'edit', server: existing })}
                                  >
                                    编辑
                                  </UiButton>
                                </>
                              ) : (
                                <>
                                  <button
                                    type="button"
                                    className="plg-ext-btn"
                                    title="微调参数后装配"
                                    aria-label={`微调 ${preset.title || preset.name}`}
                                    onClick={() => openPrefilledMcpModal(preset)}
                                  >
                                    <SlidersHorizontal size={13} />
                                  </button>
                                  <UiButton
                                    variant="outline"
                                    size="sm"
                                    loading={isBusy}
                                    onClick={() =>
                                      void handleDirectInstallMcp({
                                        key: `preset:${preset.name}`,
                                        name: preset.name,
                                        label: preset.title || preset.name,
                                        transport: preset.transport,
                                        command: preset.command,
                                        args: preset.args,
                                        url: preset.url,
                                      })
                                    }
                                  >
                                    一键装配
                                  </UiButton>
                                </>
                              )}
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  )
                ) : (
                  <>
                    {mcpDiscoverError && (
                      <div className="plg-feedback err" role="alert">
                        在线市场加载失败：{mcpDiscoverError}
                      </div>
                    )}
                    {mcpDiscoverLoading && mcpDiscoverItems.length === 0 ? (
                      <div className="plg-empty-box">正在拉取在线 MCP 列表…</div>
                    ) : mcpDiscoverItems.length === 0 ? (
                      mcpMarketSource === 'official' && !mcpSearchQuery ? (
                        <div className="plg-empty-box" style={{ display: 'flex', flexDirection: 'column', gap: 10, alignItems: 'center' }}>
                          <span>输入关键词或点选常用词条</span>
                          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', justifyContent: 'center' }}>
                            {['github', 'notion', 'postgres', 'supabase', 'cloudflare', 'docker', 'linear', 'slack', 'figma'].map((kw) => (
                              <button
                                key={kw}
                                type="button"
                                className="plg-source-pill"
                                onClick={() => {
                                  setMcpSearchInput(kw);
                                  setMcpSearchQuery(kw);
                                  void fetchMcpDiscover('official', kw, false);
                                }}
                              >
                                {kw}
                              </button>
                            ))}
                          </div>
                        </div>
                      ) : (
                        <div className="plg-empty-box">
                          {mcpMarketSource === 'workshop'
                            ? '创意工坊暂未收录匹配条件的 MCP 作品，可切换至「精选内置」或按关键词查「MCP 官方注册表」'
                            : '未找到匹配的 MCP 服务器，可更换关键词后重试'}
                        </div>
                      )
                    ) : (
                      <div className="plg-market-list" role="list" aria-label="在线 MCP 发现列表">
                        <div className="plg-market-list-head" aria-hidden="true">
                          <span>服务名称与说明 ({mcpDiscoverItems.length})</span>
                          <span>协议 / 来源</span>
                          <span>操作</span>
                        </div>
                        {mcpDiscoverItems.map((item) => {
                          const existing = installedServerMap.get(item.name.toLowerCase());
                          const needsConfig =
                            Boolean(item.envHints?.length) ||
                            (item.transport === 'stdio' ? !item.command : !item.url);
                          const isBusy = busyKey === `dmcp:${item.source}:${item.name}`;

                          return (
                            <div
                              key={`${item.source}:${item.name}`}
                              role="listitem"
                              className={`plg-market-list-row${existing ? ' is-installed' : ''}`}
                              data-mcp-discover={item.name}
                            >
                              <div className="plg-market-row-main" title={item.desc || item.title || item.name}>
                                <div className="plg-market-row-top">
                                  <span className={`ohlao-dot${existing ? ' ok' : ''}`} aria-hidden="true" />
                                  <span className="plg-market-row-title">{item.title || item.name}</span>
                                  {item.version && <span className="plg-badge plg-mono">v{item.version}</span>}
                                  {item.envHints && item.envHints.length > 0 && (
                                    <span className="plg-badge warn">需 {item.envHints.length} 项变量</span>
                                  )}
                                </div>
                                {item.desc && <div className="plg-market-row-desc">{item.desc}</div>}
                              </div>

                              <div className="plg-market-row-meta">
                                <span className="plg-transport-tag">{transportBadge(item.transport)}</span>
                                <span className="plg-badge">{item.sourceName}</span>
                                {item.source !== 'official' && item.estTokens > 0 && (
                                  <span className="plg-badge plg-mono">{fmtTok(item.estTokens)}</span>
                                )}
                              </div>

                              <div className="plg-market-row-acts">
                                {item.repoUrl && (
                                  <button
                                    type="button"
                                    className="plg-ext-btn"
                                    title="打开项目主页"
                                    aria-label={`打开 ${item.title || item.name} 主页`}
                                    onClick={() => openExternalUrl(item.repoUrl!)}
                                  >
                                    <ExternalLink size={13} />
                                  </button>
                                )}
                                {existing ? (
                                  <>
                                    <span className="plg-badge ok">已配置</span>
                                    <UiButton
                                      variant="ghost"
                                      size="sm"
                                      onClick={() => openMcpModal({ mode: 'edit', server: existing })}
                                    >
                                      编辑
                                    </UiButton>
                                  </>
                                ) : needsConfig ? (
                                  <UiButton
                                    variant="outline"
                                    size="sm"
                                    onClick={() => openPrefilledMcpModal(item)}
                                  >
                                    配置并装配
                                  </UiButton>
                                ) : (
                                  <>
                                    <button
                                      type="button"
                                      className="plg-ext-btn"
                                      title="微调参数后装配"
                                      aria-label={`微调 ${item.title || item.name}`}
                                      onClick={() => openPrefilledMcpModal(item)}
                                    >
                                      <SlidersHorizontal size={13} />
                                    </button>
                                    <UiButton
                                      variant="outline"
                                      size="sm"
                                      loading={isBusy}
                                      onClick={() =>
                                        void handleDirectInstallMcp({
                                          key: `dmcp:${item.source}:${item.name}`,
                                          name: item.name,
                                          label: item.title || item.name,
                                          transport: item.transport,
                                          command: item.command,
                                          args: item.args,
                                          url: item.url,
                                        })
                                      }
                                    >
                                      一键装配
                                    </UiButton>
                                  </>
                                )}
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </>
                )}
              </>
            )}
          </>
        )}

        {/* Section 2: Clean Skills (Real Installed vs Market with Inline Category Dropdown) */}
        {pluginSection === 'skills' && (
          <>
            <div className="plg-market-bar">
              <div className="plg-head-left">
                <UiTabs
                  variant="segment"
                  size="sm"
                  hidePanels
                  label="Skills 视图切换"
                  value={skillViewTab}
                  onValueChange={(v) => setSkillViewTab(v as SubPageMode)}
                  items={[
                    { value: 'installed', label: '已安装', badge: realInstalledSkillsCount },
                    { value: 'market', label: '技能市场' },
                  ]}
                />

                {skillViewTab === 'installed' ? (
                  <>
                    <div className="plg-cat-select-wrap">
                      <UiSelect
                        label="按平台筛选技能"
                        hideLabel
                        portal
                        className="plg-cat-select"
                        value={skillClientFilter}
                        onValueChange={setSkillClientFilter}
                        options={[
                          { value: 'all', label: '全部平台' },
                          ...skillMatrixClients.map((c) => ({
                            value: c.id,
                            label: `${c.name} (${c.skillCount})`,
                          })),
                        ]}
                      />
                    </div>
                    <button
                      type="button"
                      className={`plg-drift-filter-btn${skillDriftOnly ? ' is-active' : ''}${skillDriftCount > 0 ? ' has-drift' : ''}`}
                      title="仅显示在多个客户端之间内容存在差异的技能"
                      onClick={() => setSkillDriftOnly((v) => !v)}
                    >
                      <GitCompare size={12.5} />
                      <span>差异 {skillDriftCount}</span>
                    </button>
                  </>
                ) : (
                  <div className="plg-cat-select-wrap">
                    <UiSelect
                      label="选择技能订阅源"
                      hideLabel
                      portal
                      className="plg-cat-select"
                      value={skillSource}
                      onValueChange={(v) => setSkillSource(v as SkillMarketSource | 'featured')}
                      options={[
                        { value: 'all', label: '全部开源' },
                        { value: 'featured', label: `内置精选 (${builtinSkills.length})` },
                        {
                          value: 'anthropic',
                          label: `Anthropic 官方${
                            skillDiscoverSources.find((s) => s.id === 'anthropic')?.ok
                              ? ` (${skillDiscoverSources.find((s) => s.id === 'anthropic')?.count ?? 0})`
                              : ''
                          }`,
                        },
                        {
                          value: 'openai',
                          label: `OpenAI 官方${
                            skillDiscoverSources.find((s) => s.id === 'openai')?.ok
                              ? ` (${skillDiscoverSources.find((s) => s.id === 'openai')?.count ?? 0})`
                              : ''
                          }`,
                        },
                        {
                          value: 'workshop',
                          label: `创意工坊${
                            skillDiscoverSources.find((s) => s.id === 'workshop')?.ok
                              ? ` (${skillDiscoverSources.find((s) => s.id === 'workshop')?.count ?? 0})`
                              : ''
                          }`,
                        },
                      ]}
                    />
                  </div>
                )}
              </div>

              <div className="plg-search-group">
                {skillViewTab === 'installed' ? (
                  <div className="plg-search-wrap">
                    <Search size={13} className="plg-search-icon" />
                    <input
                      type="search"
                      className="plg-search-inp"
                      value={skillInstalledSearch}
                      onChange={(e) => setSkillInstalledSearch(e.target.value)}
                      placeholder="筛选已装技能…"
                      aria-label="筛选已安装技能"
                    />
                  </div>
                ) : (
                  <div className="plg-search-wrap">
                    <Search size={13} className="plg-search-icon" />
                    <input
                      type="search"
                      className="plg-search-inp"
                      value={skillSearchInput}
                      onChange={(e) => setSkillSearchInput(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          const kw = skillSearchInput.trim();
                          setSkillSearchQuery(kw);
                          if (skillSource !== 'featured') {
                            void fetchSkillsDiscover(skillSource, kw, false);
                          }
                        }
                      }}
                      placeholder="搜索技能名称…"
                      aria-label="搜索开源技能"
                    />
                  </div>
                )}

                <UiButton
                  variant="primary"
                  size="sm"
                  onClick={() => setAddSkillOpen(true)}
                >
                  <Plus size={13} />
                  <span>添加技能</span>
                </UiButton>

                <UiButton
                  variant="outline"
                  size="sm"
                  loading={skillViewTab === 'installed' ? (stateRefreshing || skillMatrixLoading) : skillDiscoverLoading}
                  onClick={() => {
                    if (skillViewTab === 'installed') {
                      void handleRefreshAppState();
                      void loadSkillMatrix(false);
                    } else if (skillSource !== 'featured') {
                      void fetchSkillsDiscover(skillSource, skillSearchInput.trim(), true);
                    }
                  }}
                >
                  {!(skillViewTab === 'installed' ? (stateRefreshing || skillMatrixLoading) : skillDiscoverLoading) && (
                    <RefreshCw size={13} />
                  )}
                  <span>刷新</span>
                </UiButton>
              </div>
            </div>

            {skillViewTab === 'installed' ? (
              skillMatrixRows.length > 0 ? (
                filteredSkillMatrixRows.length === 0 ? (
                  <div className="plg-empty-box">
                    未找到匹配的本机技能
                    <div style={{ marginTop: 8 }}>
                      <UiButton
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          setSkillInstalledSearch('');
                          setSkillClientFilter('all');
                          setSkillDriftOnly(false);
                        }}
                      >
                        重置筛选
                      </UiButton>
                    </div>
                  </div>
                ) : (
                  <div className="plg-matrix-wrap">
                    <div
                      className="plg-matrix-head"
                      style={{
                        gridTemplateColumns: `minmax(220px, 1fr) repeat(${skillMatrixClients.length}, 66px) 52px`,
                      }}
                    >
                      <div className="plg-matrix-th plg-matrix-th-name">技能 ({filteredSkillMatrixRows.length})</div>
                      {skillMatrixClients.map((client) => (
                        <div
                          key={client.id}
                          className="plg-matrix-th plg-matrix-th-client"
                          title={`${client.name}（${client.dir}）`}
                        >
                          <div className="plg-matrix-th-client-top">
                            <PlatformLogo id={client.id} size={16} plain />
                            <span className="plg-matrix-col-cnt">{client.skillCount}</span>
                          </div>
                          <span className="plg-matrix-col-lbl">{client.shortName || client.name}</span>
                        </div>
                      ))}
                      <div className="plg-matrix-th plg-matrix-th-acts">操作</div>
                    </div>

                    <div className="plg-matrix-body" role="list" aria-label="跨端技能同步矩阵">
                      {filteredSkillMatrixRows.map((sk) => {
                        const sharedCnt = Object.keys(sk.sharedClients ?? {}).length;
                        const totalPlats = sk.syncedCount + sharedCnt;
                        return (
                          <div
                            key={sk.name}
                            className={`plg-matrix-row${sk.installed ? ' is-active' : ''}`}
                            style={{
                              gridTemplateColumns: `minmax(220px, 1fr) repeat(${skillMatrixClients.length}, 66px) 52px`,
                            }}
                            role="listitem"
                            data-skill-row={sk.name}
                          >
                            <div className="plg-matrix-name-cell" title={`${sk.title || sk.name}\n${sk.desc || ''}`}>
                              <div className="plg-matrix-name-stack">
                                <div className="plg-matrix-name-top">
                                  <BookOpen size={13} style={{ color: 'var(--ui-accent)', flexShrink: 0 }} />
                                  <span className="plg-row-title">{sk.title || sk.name}</span>
                                </div>
                                <div className="plg-matrix-cmd-row">
                                  {sk.hasDrift ? (
                                    <span className="plg-drift-pill-mini">
                                      <GitCompare size={10.5} />
                                      <span>差异 · {totalPlats} 个平台</span>
                                    </span>
                                  ) : (
                                    <span className="plg-matrix-cmd">
                                      {totalPlats > 0 ? `已同步 · ${totalPlats} 个平台` : '未分发'}
                                    </span>
                                  )}
                                </div>
                              </div>
                            </div>

                            {skillMatrixClients.map((client) => {
                              const on = Boolean(sk.clients?.[client.id]);
                              const shared = !on && Boolean(sk.sharedClients?.[client.id]);
                              const drifted = on && Boolean(sk.driftClients?.includes(client.id));
                              const isBusy = busyKey === `sktog:${sk.name}:${client.id}`;
                              return (
                                <div key={client.id} className="plg-matrix-check-cell">
                                  <button
                                    type="button"
                                    disabled={isBusy}
                                    aria-label={`${client.name} ${on ? '移除' : '同步'} ${sk.name}`}
                                    title={
                                      on
                                        ? drifted
                                          ? `${client.name}：已同步（内容与其他端存在差异，点击可移除）`
                                          : `${client.name}：已独立同步，点击移出`
                                        : shared
                                          ? `${client.name}：通过 ~/.agents/skills 共享生效，点击独立复制`
                                          : `${client.name}：未同步，点击一键复制`
                                    }
                                    className={`plg-skill-cell-btn${on ? ' is-synced' : shared ? ' is-shared' : ''}${drifted ? ' is-drifted' : ''}`}
                                    onClick={() => void handleToggleSkillClient(sk, client.id)}
                                  >
                                    {on ? (
                                      <Check size={14} strokeWidth={2.5} />
                                    ) : shared ? (
                                      <FolderSync size={13.5} strokeWidth={2} />
                                    ) : (
                                      <Plus size={13} strokeWidth={2} />
                                    )}
                                    {drifted && <span className="plg-drift-dot" aria-hidden="true" />}
                                  </button>
                                </div>
                              );
                            })}

                            <div className="plg-matrix-acts-cell">
                              <ConfirmDeleteButton
                                size="xs"
                                disabled={busyKey === `cskill:${sk.name}`}
                                confirmLabel="确认?"
                                title="从所有客户端卸载此技能"
                                ariaLabel={`卸载 ${sk.name}`}
                                onConfirm={() =>
                                  void handleUninstallCustomSkill({
                                    name: sk.name,
                                    title: sk.title,
                                    desc: sk.desc,
                                  }).then(() => loadSkillMatrix(true))
                                }
                              />
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )
              ) : realInstalledSkillsCount === 0 ? (
                <div className="plg-empty-box" style={{ padding: 28 }}>
                  <UiEmptyState title="尚未安装任何技能">
                    <UiButton variant="primary" size="sm" onClick={() => setSkillViewTab('market')}>
                      <Store size={13} />
                      <span>逛技能市场</span>
                    </UiButton>
                  </UiEmptyState>
                </div>
              ) : filteredInstalledBuiltinSkills.length === 0 && filteredInstalledCustomSkills.length === 0 ? (
                <div className="plg-empty-box">
                  未找到匹配的已安装技能
                  <div style={{ marginTop: 8 }}>
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        setSkillInstalledSearch('');
                        setSkillInstalledKind('all');
                      }}
                    >
                      重置筛选
                    </UiButton>
                  </div>
                </div>
              ) : (
                <>
                  {filteredInstalledBuiltinSkills.length > 0 && (
                    <>
                      <div className="plg-sec-label">
                        <span>内置精选技能包 ({filteredInstalledBuiltinSkills.length})</span>
                      </div>
                      <div className="plg-skill-grid" role="list" aria-label="已装精选技能包">
                        {filteredInstalledBuiltinSkills.map((addon) => {
                          const isBusy = busyKey === `addon:${addon.id}`;
                          return (
                            <article key={addon.id} className="plg-srv-card is-active" role="listitem">
                              <div className="plg-srv-head">
                                <div className="plg-srv-title-row">
                                  <span className="ohlao-dot ok" />
                                  <span className="plg-row-title">{addon.name}</span>
                                  {addon.badge && <span className="plg-badge accent plg-mono">{addon.badge}</span>}
                                  <span className="plg-badge ok">已同步</span>
                                </div>
                                <div className="plg-srv-acts">
                                  <button
                                    type="button"
                                    className="plg-card-btn"
                                    disabled={isBusy}
                                    onClick={() => void handleToggleAddon(addon, true)}
                                  >
                                    <RefreshCw size={12} />
                                    <span>重装同步</span>
                                  </button>
                                  <ConfirmDeleteButton
                                    size="xs"
                                    disabled={isBusy}
                                    confirmLabel="确认卸载?"
                                    title="卸载该技能包"
                                    ariaLabel={`卸载 ${addon.name}`}
                                    onConfirm={() => void handleToggleAddon(addon, false)}
                                  />
                                </div>
                              </div>
                              {addon.desc && <div className="plg-preset-desc">{addon.desc}</div>}
                              {addon.syncedClients && addon.syncedClients.length > 0 && (
                                <div className="plg-preset-tags">
                                  {addon.syncedClients.map((c) => (
                                    <span key={c} className="plg-badge ok">
                                      <Check size={10} strokeWidth={2.5} />
                                      <span>{c}</span>
                                    </span>
                                  ))}
                                </div>
                              )}
                            </article>
                          );
                        })}
                      </div>
                    </>
                  )}

                  {filteredInstalledCustomSkills.length > 0 && (
                    <>
                      <div className="plg-sec-label">
                        <span>本机已安装 Skills ({filteredInstalledCustomSkills.length})</span>
                      </div>
                      <div className="plg-skill-grid" role="list" aria-label="本机已安装 Skills">
                        {filteredInstalledCustomSkills.map((skill) => {
                          const isBusy = busyKey === `cskill:${skill.name}`;
                          const desc = skill.desc || skill.description;
                          const src = skill.sourceUrl || skill.source;
                          const isDragOver = dragOverSkillId === skill.name && dragSkillId !== skill.name;
                          return (
                            <article
                              key={skill.name}
                              className={`plg-srv-card${isDragOver ? ' is-drag-over' : ''}`}
                              role="listitem"
                              draggable
                              onDragStart={(e) => {
                                setDragSkillId(skill.name);
                                e.dataTransfer.effectAllowed = 'move';
                              }}
                              onDragOver={(e) => {
                                e.preventDefault();
                                if (dragOverSkillId !== skill.name) setDragOverSkillId(skill.name);
                              }}
                              onDragLeave={() => {
                                if (dragOverSkillId === skill.name) setDragOverSkillId('');
                              }}
                              onDrop={(e) => {
                                e.preventDefault();
                                handleDropSkillCard(skill.name);
                              }}
                              onDragEnd={() => {
                                setDragSkillId('');
                                setDragOverSkillId('');
                              }}
                            >
                              <div className="plg-srv-head">
                                <div className="plg-srv-title-row">
                                  <span className="plg-drag-handle" title="按住拖拽调整排序" aria-hidden="true">
                                    <GripVertical size={13} />
                                  </span>
                                  <span className="ohlao-dot ok" />
                                  <span className="plg-row-title" title={skill.title || skill.name}>
                                    {skill.title || skill.name}
                                  </span>
                                  <span className="plg-badge">本机</span>
                                </div>
                                <div className="plg-srv-acts">
                                  {src && src.startsWith('https://') && (
                                    <button
                                      type="button"
                                      className="plg-ico-btn"
                                      title="查看技能来源"
                                      aria-label={`查看 ${skill.name} 来源`}
                                      onClick={() => openExternalUrl(src)}
                                    >
                                      <ExternalLink size={13} />
                                    </button>
                                  )}
                                  <ConfirmDeleteButton
                                    size="xs"
                                    disabled={isBusy}
                                    confirmLabel="确认卸载?"
                                    title="卸载技能"
                                    ariaLabel={`卸载 ${skill.name}`}
                                    onConfirm={() => void handleUninstallCustomSkill(skill)}
                                  />
                                </div>
                              </div>
                              {desc && <div className="plg-preset-desc">{desc}</div>}
                              {skill.syncedClients && skill.syncedClients.length > 0 && (
                                <div className="plg-preset-tags">
                                  {skill.syncedClients.map((c) => (
                                    <span key={c} className="plg-badge ok">
                                      <Check size={10} strokeWidth={2.5} />
                                      <span>{c}</span>
                                    </span>
                                  ))}
                                </div>
                              )}
                            </article>
                          );
                        })}
                      </div>
                    </>
                  )}
                </>
              )
            ) : (
              <>
                {(skillSource === 'featured' || (skillSource === 'all' && !skillSearchQuery)) && builtinSkills.length > 0 && (
                  <>
                    <div className="plg-sec-label">
                      <span>内置精选全端技能包 ({builtinSkills.length})</span>
                    </div>
                    <div className="plg-market-list" role="list" aria-label="内置精选技能包列表">
                      <div className="plg-market-list-head" aria-hidden="true">
                        <span>内置技能包 ({builtinSkills.length})</span>
                        <span>来源</span>
                        <span>操作</span>
                      </div>
                      {builtinSkills
                        .filter((a) => !skillSearchQuery || `${a.name} ${a.desc}`.toLowerCase().includes(skillSearchQuery.toLowerCase()))
                        .map((addon) => {
                          const isBusy = busyKey === `addon:${addon.id}`;
                          return (
                            <div
                              key={addon.id}
                              role="listitem"
                              className={`plg-market-list-row${addon.installed ? ' is-installed' : ''}`}
                            >
                              <div className="plg-market-row-main" title={addon.desc || addon.name}>
                                <div className="plg-market-row-top">
                                  <BookOpen size={13} style={{ color: 'var(--ui-accent)', flexShrink: 0 }} />
                                  <span className="plg-market-row-title">{addon.name}</span>
                                  {addon.badge && <span className="plg-badge">{addon.badge}</span>}
                                </div>
                                {addon.desc && <div className="plg-market-row-desc">{addon.desc}</div>}
                              </div>
                              <div className="plg-market-row-meta">
                                <span className="plg-badge">全端内置</span>
                              </div>
                              <div className="plg-market-row-acts">
                                {addon.installed ? (
                                  <span className="plg-badge ok">已安装</span>
                                ) : (
                                  <UiButton
                                    variant="primary"
                                    size="sm"
                                    loading={isBusy}
                                    onClick={() => void handleToggleAddon(addon, true)}
                                  >
                                    一键安装
                                  </UiButton>
                                )}
                              </div>
                            </div>
                          );
                        })}
                    </div>
                  </>
                )}

                {skillSource !== 'featured' && (
                  <>
                    {skillDiscoverError && (
                      <div className="plg-feedback err" role="alert">
                        开源技能订阅拉取失败：{skillDiscoverError}
                      </div>
                    )}

                    {skillDiscoverLoading && !skillDiscoverLoadedOnce ? (
                      <div className="plg-empty-box">正在同步开源技能订阅源…</div>
                    ) : skillDiscoverItems.length === 0 ? (
                      <div className="plg-empty-box">无匹配技能</div>
                    ) : (
                      <div className="plg-market-list" role="list" aria-label="开源技能市场列表">
                        <div className="plg-market-list-head" aria-hidden="true">
                          <span>技能名称与说明 ({skillDiscoverItems.length})</span>
                          <span>来源 / 标识</span>
                          <span>操作</span>
                        </div>
                        {skillDiscoverItems.map((item) => {
                          const isInstalled = item.installed || installedSkillNames.has(item.name.toLowerCase());
                          const key = `dskill:${item.source}:${item.name}`;
                          const isBusy = busyKey === key;

                          return (
                            <div
                              key={`${item.source}:${item.name}`}
                              role="listitem"
                              className={`plg-market-list-row${isInstalled ? ' is-installed' : ''}`}
                              data-skill-discover={item.name}
                            >
                              <div className="plg-market-row-main" title={item.desc || item.title || item.name}>
                                <div className="plg-market-row-top">
                                  <BookOpen size={13} style={{ color: 'var(--ui-accent)', flexShrink: 0 }} />
                                  <span className="plg-market-row-title">{item.title || item.name}</span>
                                  {item.title && item.title !== item.name && (
                                    <span className="plg-badge plg-mono">{item.name}</span>
                                  )}
                                </div>
                                {item.desc && <div className="plg-market-row-desc">{item.desc}</div>}
                              </div>

                              <div className="plg-market-row-meta">
                                <span className="plg-badge">{item.sourceName}</span>
                                <span className="plg-badge">SKILL.md</span>
                              </div>

                              <div className="plg-market-row-acts">
                                {item.repoUrl && (
                                  <button
                                    type="button"
                                    className="plg-ext-btn"
                                    title="在浏览器打开项目源码"
                                    aria-label={`查看 ${item.name} 源码`}
                                    onClick={() => openExternalUrl(item.repoUrl!)}
                                  >
                                    <ExternalLink size={13} />
                                  </button>
                                )}
                                {isInstalled ? (
                                  <span className="plg-badge ok">已安装</span>
                                ) : (
                                  <UiButton
                                    variant="outline"
                                    size="sm"
                                    loading={isBusy}
                                    onClick={() => void handleInstallDiscoverSkill(item)}
                                  >
                                    一键安装
                                  </UiButton>
                                )}
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </>
                )}
              </>
            )}
          </>
        )}

        <AddSkillModal
          open={addSkillOpen}
          onOpenChange={setAddSkillOpen}
          clients={skillMatrixClients}
          onInstalled={() => {
            void refreshState();
            void loadSkillMatrix(true);
          }}
          onToast={pushToast}
        />
    </main>
  );
}
