import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Blocks,
  BookOpen,
  Check,
  ExternalLink,
  FolderOpen,
  Github,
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
import { UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { MemoryPage } from '@/features/memory';
import { apiGet, apiPost, openExternalUrl } from '@/lib/api';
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
} from '@/shared/types';
import './PluginsPage.css';

type McpMarketSource = 'presets' | 'official' | 'workshop';
type SkillMarketSource = 'all' | 'workshop' | 'anthropic' | 'openai';
type SubPageMode = 'installed' | 'market';
type SkillSubMode = 'installed' | 'market' | 'plugins';
type PluginClientFilter = 'all' | 'shared' | 'antigravity' | 'claude' | 'codex' | 'gemini' | 'cursor' | 'opencode';

const PLUGIN_CLIENT_TABS: Array<{ id: PluginClientFilter; label: string }> = [
  { id: 'all', label: '全部端' },
  { id: 'shared', label: '全端通用' },
  { id: 'antigravity', label: 'Antigravity' },
  { id: 'claude', label: 'Claude Code' },
  { id: 'codex', label: 'Codex' },
  { id: 'gemini', label: 'Gemini CLI' },
  { id: 'cursor', label: 'Cursor' },
  { id: 'opencode', label: 'OpenCode' },
];

const PLUGIN_CLIENT_NAME: Record<string, string> = {
  antigravity: 'Antigravity',
  claude: 'Claude Code',
  codex: 'Codex',
  gemini: 'Gemini CLI',
  cursor: 'Cursor',
  opencode: 'OpenCode',
};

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
  const [skillViewTab, setSkillViewTab] = useState<SkillSubMode>('installed');
  const [pluginClientFilter, setPluginClientFilter] = useState<PluginClientFilter>('all');

  useEffect(() => {
    if (pluginSection === 'plugins') {
      setSkillViewTab('plugins');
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
  const [skillSource, setSkillSource] = useState<SkillMarketSource>('all');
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
  }, [loadMcpState, loadGuardState, mcpVersion]);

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

  const customSkills: CustomSkillItem[] = useMemo(
    () => state?.customSkills ?? [],
    [state?.customSkills],
  );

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
        sub: `${servers.length} 项 · ${fmtTok(totalEstTokens)}`,
        icon: <Server size={14} strokeWidth={1.9} />,
        dotTone: totalEstTokens > 12000 ? 'warn' : enabledServerCount > 0 ? 'ok' : '',
      },
      {
        id: 'skills',
        label: 'Skills 与插件',
        sub: `${builtinSkills.length + customSkills.length + totalPluginsCount} 项`,
        icon: <BookOpen size={14} strokeWidth={1.9} />,
        dotTone:
          builtinSkills.some((s) => s.installed) ||
          customSkills.length > 0 ||
          state?.agyFast ||
          pluginAddons.some((p) => p.installed) ||
          localClientPlugins.length > 0
            ? 'ok'
            : '',
      },
      {
        id: 'guard',
        label: '规则与护栏',
        sub: `护栏 ${enabledGuardClients}/3 · 规则与回灌`,
        icon:
          enabledGuardClients > 0 ? (
            <ShieldCheck size={14} strokeWidth={1.9} />
          ) : (
            <ShieldAlert size={14} strokeWidth={1.9} />
          ),
        dotTone: enabledGuardClients > 0 ? 'ok' : '',
      },
    ],
    [
      servers.length,
      totalEstTokens,
      enabledServerCount,
      builtinSkills,
      customSkills.length,
      state?.agyFast,
      pluginAddons,
      totalPluginsCount,
      localClientPlugins.length,
      enabledGuardClients,
      enabledGuardRules,
      guardRules.length,
    ],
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
      await apiPost('/api/mcp/toggle', {
        name: srv.name,
        client: clientId,
        enabled: nextEnabled,
      });
      void loadMcpState(true);
    } catch (err) {
      setMcpData(prevSnapshot);
      pushToast({
        text: `切换 ${srv.name} 失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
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
        text: enabled ? `已为 ${targetName} 开启防误删安全护栏` : `已关闭 ${targetName} 安全护栏`,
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
    <main className="ohlao-inset-pane" aria-label="扩展与规则">
      <div className="hub-topbar">
        <div className="hub-topbar-title">
          <Blocks size={16} strokeWidth={1.9} />
          <span>扩展与规则</span>
        </div>
        <div className="hub-seg-nav" role="tablist" aria-label="扩展与规则导航">
          {sidebarItems.map((item) => {
            const active = pluginSection === item.id;
            return (
              <button
                key={item.id}
                type="button"
                role="tab"
                aria-selected={active}
                className={`hub-seg-btn${active ? ' active' : ''}`}
                onClick={() => setPluginSection(item.id as PluginSectionId)}
              >
                {item.icon}
                <span>{item.label}</span>
              </button>
            );
          })}
        </div>
      </div>
        {/* Section 1: MCP Servers — Clean 2-page split: 已安装 | MCP 市场 */}
        {pluginSection === 'mcp' && (
          <>
            <div className="plg-head">
              <div className="plg-head-left">
                <h2 className="plg-title">MCP 服务器</h2>
                <div className="plg-subtabs" role="tablist" aria-label="MCP 页面切换">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={mcpViewTab === 'installed'}
                    className={`plg-subtab${mcpViewTab === 'installed' ? ' active' : ''}`}
                    onClick={() => setMcpViewTab('installed')}
                  >
                    <span>已安装 ({servers.length})</span>
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={mcpViewTab === 'market'}
                    className={`plg-subtab${mcpViewTab === 'market' ? ' active' : ''}`}
                    onClick={() => setMcpViewTab('market')}
                  >
                    <Store size={13} />
                    <span>MCP 市场</span>
                  </button>
                </div>
                {mcpViewTab === 'installed' && (
                  <span
                    className={`plg-token-pill${totalEstTokens > 12000 ? ' warn' : ''}`}
                    title={
                      totalEstTokens > 12000
                        ? '已启用 MCP 预估启动上下文偏高，建议停用暂不使用的重型 MCP 以节省额度'
                        : '当前已启用 MCP 的预估启动上下文开销'
                    }
                  >
                    已启用 {enabledServerCount} 项 · 预估 {fmtTok(totalEstTokens)}
                  </span>
                )}
              </div>
              <div className="plg-head-acts">
                {mcpViewTab === 'installed' && (
                  <>
                    <UiButton
                      variant="outline"
                      size="sm"
                      loading={mcpLoading}
                      onClick={() => void loadMcpState(false)}
                    >
                      {!mcpLoading && <RefreshCw size={13} />}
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
                  </>
                )}
              </div>
            </div>

            {mcpViewTab === 'installed' ? (
              <>
                {mcpError && (
                  <div className="plg-feedback err" role="alert">
                    MCP 状态加载失败：{mcpError}
                  </div>
                )}

                <div className="ohlao-hairline-list" role="list" aria-label="已配置 MCP 服务器">
                  {servers.length === 0 ? (
                    <div style={{ padding: '20px 16px' }}>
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
                  ) : (
                    servers.map((srv) => {
                      const anyEnabled = mcpClients.some((c) => serverHasClient(srv, c.id));
                      const summary = serverSummary(srv);
                      const envCount = srv.envKeys?.length ?? Object.keys(srv.envMasked ?? {}).length;

                      return (
                        <div
                          key={srv.name}
                          className={`ohlao-hairline-row${anyEnabled ? ' is-active' : ''}`}
                          role="listitem"
                          data-mcp-server={srv.name}
                        >
                          <div className="plg-row-main">
                            <div className="plg-row-top">
                              <span className={`ohlao-dot${anyEnabled ? ' ok' : ''}`} />
                              <span className="plg-row-title">{srv.name}</span>
                              <span className="plg-badge plg-mono">{transportBadge(srv.transport)}</span>
                              {Number(srv.estTokens ?? 0) > 0 && (
                                <span className="plg-badge">{fmtTok(srv.estTokens)}</span>
                              )}
                              {envCount > 0 && <span className="plg-badge">环境变量 {envCount}</span>}
                            </div>

                            {summary && (
                              <div className="plg-row-meta plg-mono" title={summary}>
                                {summary}
                              </div>
                            )}

                            <div className="plg-client-chips" role="group" aria-label={`${srv.name} 客户端开关`}>
                              {mcpClients.map((client) => {
                                const on = serverHasClient(srv, client.id);
                                return (
                                  <button
                                    key={client.id}
                                    type="button"
                                    className={`plg-client-chip${on ? ' on' : ''}`}
                                    aria-pressed={on}
                                    title={`${on ? '停用' : '启用'} ${client.name} 中的 ${srv.name}`}
                                    onClick={() => void handleToggleMcpClient(srv, client.id)}
                                  >
                                    {on && <Check size={11} strokeWidth={2.4} />}
                                    <span>{client.shortName ?? MCP_CLIENT_SHORT[client.id] ?? client.name}</span>
                                  </button>
                                );
                              })}
                            </div>
                          </div>

                          <div className="plg-row-acts">
                            <UiButton
                              variant="ghost"
                              size="sm"
                              onClick={() => openMcpModal({ mode: 'edit', server: srv })}
                            >
                              编辑
                            </UiButton>
                            <UiButton
                              variant="ghost"
                              size="sm"
                              style={{ color: 'var(--ui-danger)' }}
                              onClick={() => handleSoftDeleteMcp(srv)}
                            >
                              删除
                            </UiButton>
                          </div>
                        </div>
                      );
                    })
                  )}
                </div>
              </>
            ) : (
              <>
                <div className="plg-market-bar">
                  <div className="plg-source-pills" role="tablist" aria-label="MCP 市场来源">
                    {(
                      [
                        { id: 'presets', label: '精选内置' },
                        { id: 'official', label: 'MCP 官方注册表' },
                        { id: 'workshop', label: '创意工坊' },
                      ] as const
                    ).map((src) => (
                      <button
                        key={src.id}
                        type="button"
                        role="tab"
                        aria-selected={mcpMarketSource === src.id}
                        className={`plg-source-pill${mcpMarketSource === src.id ? ' active' : ''}`}
                        onClick={() => setMcpMarketSource(src.id)}
                      >
                        {src.label}
                      </button>
                    ))}
                  </div>

                  <div className="plg-search-group">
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
                    <UiButton
                      variant="outline"
                      size="sm"
                      loading={mcpMarketSource === 'presets' ? mcpLoading : mcpDiscoverLoading}
                      onClick={() => {
                        if (mcpMarketSource === 'presets') {
                          void loadMcpState(false);
                        } else {
                          void fetchMcpDiscover(mcpMarketSource, mcpSearchInput.trim(), true);
                        }
                      }}
                    >
                      {!(mcpMarketSource === 'presets' ? mcpLoading : mcpDiscoverLoading) && (
                        <RefreshCw size={13} />
                      )}
                      <span>刷新</span>
                    </UiButton>
                  </div>
                </div>

                {mcpMarketSource !== 'presets' && mcpDiscoverSources.length > 0 && (
                  <div className="plg-status-row">
                    {mcpDiscoverSources.map((src) => (
                      <span key={src.id} className={`plg-badge${src.ok ? '' : ' warn'}`}>
                        {src.ok ? `${src.name} · ${src.count} 项` : `${src.name} 暂不可达`}
                      </span>
                    ))}
                  </div>
                )}

                {mcpMarketSource === 'presets' ? (
                  filteredPresets.length === 0 ? (
                    <div className="plg-empty-box">未找到匹配的精选 MCP</div>
                  ) : (
                    <div className="plg-preset-grid">
                      {filteredPresets.map((preset) => {
                        const existing = installedServerMap.get(preset.name.toLowerCase());
                        const isBusy = busyKey === `preset:${preset.name}`;
                        return (
                          <article
                            key={preset.name}
                            className="plg-preset-card"
                            data-mcp-preset={preset.name}
                          >
                            <div className="plg-preset-body">
                              <div className="plg-preset-top">
                                <span className="plg-preset-name" title={preset.title || preset.name}>
                                  {preset.title || preset.name}
                                </span>
                                {preset.category && <span className="plg-badge">{preset.category}</span>}
                              </div>
                              <div className="plg-preset-tags">
                                <span className="plg-badge plg-mono">{transportBadge(preset.transport)}</span>
                                <span className="plg-badge plg-mono">{fmtTok(preset.estTokens)}</span>
                              </div>
                              {preset.desc && <div className="plg-preset-desc">{preset.desc}</div>}
                            </div>
                            <div className="plg-preset-foot">
                              <span className="plg-badge">精选内置</span>
                              <div className="plg-preset-acts">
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
                          </article>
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
                          <span>输入关键词按需搜索 MCP 官方注册表，或点选常用开发者词条</span>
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
                      <div className="plg-preset-grid">
                        {mcpDiscoverItems.map((item) => {
                          const existing = installedServerMap.get(item.name.toLowerCase());
                          const needsConfig =
                            Boolean(item.envHints?.length) ||
                            (item.transport === 'stdio' ? !item.command : !item.url);
                          const isBusy = busyKey === `dmcp:${item.source}:${item.name}`;

                          return (
                            <article
                              key={`${item.source}:${item.name}`}
                              className="plg-preset-card"
                              data-mcp-discover={item.name}
                            >
                              <div className="plg-preset-body">
                                <div className="plg-preset-top">
                                  <span className="plg-preset-name" title={item.title || item.name}>
                                    {item.title || item.name}
                                  </span>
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
                                </div>
                                <div className="plg-preset-tags">
                                  <span className="plg-badge">{item.sourceName}</span>
                                  {item.version && (
                                    <span className="plg-badge plg-mono">v{item.version}</span>
                                  )}
                                  <span className="plg-badge plg-mono">
                                    {transportBadge(item.transport)}
                                  </span>
                                  {item.envHints && item.envHints.length > 0 && (
                                    <span className="plg-badge warn">需 {item.envHints.length} 项变量</span>
                                  )}
                                </div>
                                {item.desc && <div className="plg-preset-desc">{item.desc}</div>}
                              </div>

                              <div className="plg-preset-foot">
                                {item.source !== 'official' && item.estTokens > 0 ? (
                                  <span className="plg-badge plg-mono">{fmtTok(item.estTokens)}</span>
                                ) : (
                                  <span className="plg-badge">{item.transport === 'stdio' ? '本地进程' : '远程接口'}</span>
                                )}
                                <div className="plg-preset-acts">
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
                            </article>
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

        {/* Section 2: Unified Skills & Client Plugins (已安装 Skills | 技能市场 | 客户端插件) */}
        {pluginSection === 'skills' && (
          <>
            <div className="plg-head">
              <div className="plg-head-left">
                <h2 className="plg-title">Skills 与插件</h2>
                <div className="plg-subtabs" role="tablist" aria-label="Skills 与插件切换">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={skillViewTab === 'installed'}
                    className={`plg-subtab${skillViewTab === 'installed' ? ' active' : ''}`}
                    onClick={() => setSkillViewTab('installed')}
                  >
                    <span>已安装 Skills ({builtinSkills.length + customSkills.length})</span>
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={skillViewTab === 'market'}
                    className={`plg-subtab${skillViewTab === 'market' ? ' active' : ''}`}
                    onClick={() => setSkillViewTab('market')}
                  >
                    <Store size={13} />
                    <span>技能市场</span>
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={skillViewTab === 'plugins'}
                    className={`plg-subtab${skillViewTab === 'plugins' ? ' active' : ''}`}
                    onClick={() => setSkillViewTab('plugins')}
                  >
                    <Blocks size={13} />
                    <span>客户端插件 ({totalPluginsCount})</span>
                  </button>
                </div>
              </div>
              <div className="plg-head-acts">
                <UiButton
                  variant="outline"
                  size="sm"
                  loading={stateRefreshing}
                  onClick={() => void handleRefreshAppState()}
                >
                  {!stateRefreshing && <RefreshCw size={13} />}
                  <span>刷新</span>
                </UiButton>
              </div>
            </div>

            {skillViewTab === 'installed' ? (
              <>
                <div className="plg-sec-label">
                  <span>内置全端技能包 ({builtinSkills.length})</span>
                  <UiButton variant="ghost" size="sm" onClick={() => setSkillViewTab('market')}>
                    <Store size={13} />
                    <span>前往技能市场 / GitHub 安装</span>
                  </UiButton>
                </div>
                <div className="ohlao-hairline-list" role="list" aria-label="内置全端技能包">
                  {builtinSkills.length === 0 ? (
                    <div style={{ padding: '16px', fontSize: 13, color: 'var(--ui-muted)' }}>
                      暂无内置技能包
                    </div>
                  ) : (
                    builtinSkills.map((addon) => {
                      const isBusy = busyKey === `addon:${addon.id}`;
                      return (
                        <div
                          key={addon.id}
                          className={`ohlao-hairline-row${addon.installed ? ' is-active' : ''}`}
                          role="listitem"
                        >
                          <div className="plg-row-main">
                            <div className="plg-row-top">
                              <span className={`ohlao-dot${addon.installed ? ' ok' : ''}`} />
                              <span className="plg-row-title">{addon.name}</span>
                              {addon.badge && <span className="plg-badge plg-mono">{addon.badge}</span>}
                              {addon.installed && <span className="plg-badge ok">已同步</span>}
                            </div>
                            <div className="plg-row-meta">
                              <span>{addon.desc || ''}</span>
                              {addon.syncedClients && addon.syncedClients.length > 0 && (
                                <>
                                  <span>·</span>
                                  <span>{addon.syncedClients.join(' / ')}</span>
                                </>
                              )}
                            </div>
                          </div>
                          <div className="plg-row-acts">
                            <UiButton
                              variant={addon.installed ? 'outline' : 'primary'}
                              size="sm"
                              loading={isBusy}
                              onClick={() => void handleToggleAddon(addon, true)}
                            >
                              {addon.installed ? '重装同步' : '一键安装'}
                            </UiButton>
                            {addon.installed && (
                              <UiButton
                                variant="ghost"
                                size="sm"
                                style={{ color: 'var(--ui-danger)' }}
                                disabled={isBusy}
                                onClick={() => void handleToggleAddon(addon, false)}
                              >
                                卸载
                              </UiButton>
                            )}
                          </div>
                        </div>
                      );
                    })
                  )}
                </div>

                {customSkills.length > 0 && (
                  <>
                    <div className="plg-sec-label">
                      <span>已安装自选技能 ({customSkills.length})</span>
                    </div>
                    <div className="ohlao-hairline-list" role="list" aria-label="已安装自选技能">
                      {customSkills.map((skill) => {
                        const isBusy = busyKey === `cskill:${skill.name}`;
                        const desc = skill.desc || skill.description;
                        const src = skill.sourceUrl || skill.source;
                        return (
                          <div key={skill.name} className="ohlao-hairline-row is-active" role="listitem">
                            <div className="plg-row-main">
                              <div className="plg-row-top">
                                <span className="ohlao-dot ok" />
                                <span className="plg-row-title">{skill.title || skill.name}</span>
                                <span className="plg-badge plg-mono">{skill.name}</span>
                                {skill.syncedClients && skill.syncedClients.length > 0 && (
                                  <span className="plg-badge ok">
                                    已同步 {skill.syncedClients.length} 端
                                  </span>
                                )}
                              </div>
                              <div className="plg-row-meta">
                                {desc && <span>{desc}</span>}
                                {src && (
                                  <>
                                    {desc && <span>·</span>}
                                    <span className="plg-mono">{src}</span>
                                  </>
                                )}
                              </div>
                            </div>
                            <div className="plg-row-acts">
                              {src && src.startsWith('https://') && (
                                <button
                                  type="button"
                                  className="plg-ext-btn"
                                  title="查看技能来源"
                                  aria-label={`查看 ${skill.name} 来源`}
                                  onClick={() => openExternalUrl(src)}
                                >
                                  <ExternalLink size={13} />
                                </button>
                              )}
                              <UiButton
                                variant="ghost"
                                size="sm"
                                style={{ color: 'var(--ui-danger)' }}
                                loading={isBusy}
                                onClick={() => void handleUninstallCustomSkill(skill)}
                              >
                                卸载
                              </UiButton>
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  </>
                )}
              </>
            ) : skillViewTab === 'market' ? (
              <>
                <div className="plg-gh-bar">
                  <Github size={16} strokeWidth={1.9} style={{ color: 'var(--ui-muted)', flexShrink: 0 }} />
                  <input
                    type="url"
                    className="plg-gh-inp"
                    value={ghUrl}
                    onChange={(e) => setGhUrl(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') void handleInstallGithubSkill();
                    }}
                    placeholder="粘贴 GitHub 仓库或 SKILL.md 链接（https://github.com/owner/repo/...）"
                    aria-label="GitHub 技能链接"
                  />
                  <UiButton
                    variant="primary"
                    size="sm"
                    loading={ghInstalling}
                    disabled={!ghUrl.trim()}
                    onClick={() => void handleInstallGithubSkill()}
                  >
                    一键安装
                  </UiButton>
                </div>

                {ghFeedback && (
                  <div className={`plg-feedback ${ghFeedback.tone}`} role="status">
                    {ghFeedback.text}
                  </div>
                )}

                <div className="plg-market-bar">
                  <div className="plg-source-pills" role="tablist" aria-label="技能订阅源切换">
                    {(
                      [
                        { id: 'all', label: '全部源' },
                        { id: 'workshop', label: '创意工坊' },
                        { id: 'anthropic', label: 'Anthropic 官方' },
                        { id: 'openai', label: 'OpenAI 官方' },
                      ] as const
                    ).map((src) => (
                      <button
                        key={src.id}
                        type="button"
                        role="tab"
                        aria-selected={skillSource === src.id}
                        className={`plg-source-pill${skillSource === src.id ? ' active' : ''}`}
                        onClick={() => setSkillSource(src.id)}
                      >
                        {src.label}
                      </button>
                    ))}
                  </div>

                  <div className="plg-search-group">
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
                            void fetchSkillsDiscover(skillSource, kw, false);
                          }
                        }}
                        placeholder="搜索开源技能名称…"
                        aria-label="搜索开源技能"
                      />
                    </div>
                    <UiButton
                      variant="outline"
                      size="sm"
                      loading={skillDiscoverLoading}
                      onClick={() => void fetchSkillsDiscover(skillSource, skillSearchInput.trim(), true)}
                    >
                      {!skillDiscoverLoading && <RefreshCw size={13} />}
                      <span>刷新</span>
                    </UiButton>
                  </div>
                </div>

                {skillDiscoverSources.length > 0 && (
                  <div className="plg-status-row">
                    {skillDiscoverSources.map((src) => (
                      <span key={src.id} className={`plg-badge${src.ok ? '' : ' warn'}`}>
                        {src.ok ? `${src.name} · ${src.count} 项` : `${src.name} 暂不可达`}
                      </span>
                    ))}
                  </div>
                )}

                {skillDiscoverError && (
                  <div className="plg-feedback err" role="alert">
                    开源技能订阅拉取失败：{skillDiscoverError}
                  </div>
                )}

                {skillDiscoverLoading && !skillDiscoverLoadedOnce ? (
                  <div className="plg-empty-box">正在同步开源技能订阅源…</div>
                ) : skillDiscoverItems.length === 0 ? (
                  <div className="plg-empty-box">未找到匹配的开源技能，可切换订阅源或清空关键词重试</div>
                ) : (
                  <div className="plg-preset-grid">
                    {skillDiscoverItems.map((item) => {
                      const isInstalled = item.installed || installedSkillNames.has(item.name.toLowerCase());
                      const key = `dskill:${item.source}:${item.name}`;
                      const isBusy = busyKey === key;

                      return (
                        <article
                          key={`${item.source}:${item.name}`}
                          className="plg-preset-card"
                          data-skill-discover={item.name}
                        >
                          <div className="plg-preset-body">
                            <div className="plg-preset-top">
                              <span className="plg-preset-name" title={item.title || item.name}>
                                {item.title || item.name}
                              </span>
                              {item.repoUrl && (
                                <button
                                  type="button"
                                  className="plg-ext-btn"
                                  title="在 GitHub 查看技能源码"
                                  aria-label={`查看 ${item.name} 源码`}
                                  onClick={() => openExternalUrl(item.repoUrl!)}
                                >
                                  <ExternalLink size={13} />
                                </button>
                              )}
                            </div>
                            <div className="plg-preset-tags">
                              <span className="plg-badge">{item.sourceName}</span>
                              <span className="plg-badge plg-mono">{item.name}</span>
                            </div>
                            {item.desc && <div className="plg-preset-desc">{item.desc}</div>}
                          </div>

                          <div className="plg-preset-foot">
                            <span className="plg-badge">SKILL.md</span>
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
                        </article>
                      );
                    })}
                  </div>
                )}
              </>
            ) : null}
          </>
        )}

        {/* Section 3: Client Plugins — rendered inline when Skills sub-tab is 'plugins' */}
        {pluginSection === 'skills' && skillViewTab === 'plugins' && (
          <>
            <div className="plg-sec-label">
              <span>客户端插件 · 共发现 {totalPluginsCount} 项</span>
              <span className="plg-token-pill">
                Node {state?.nodeOk === false ? '未检测到' : state?.nodeVer || '就绪'}
              </span>
            </div>

            <div className="plg-source-pills" role="tablist" aria-label="按客户端筛选插件">
              {PLUGIN_CLIENT_TABS.map((tab) => {
                let cnt = 0;
                if (tab.id === 'all') cnt = totalPluginsCount;
                else if (tab.id === 'shared') cnt = pluginAddons.length;
                else if (tab.id === 'antigravity') cnt = 1 + (localPluginsByClient.antigravity?.length ?? 0);
                else cnt = localPluginsByClient[tab.id]?.length ?? 0;

                return (
                  <button
                    key={tab.id}
                    type="button"
                    role="tab"
                    aria-selected={pluginClientFilter === tab.id}
                    className={`plg-source-pill${pluginClientFilter === tab.id ? ' active' : ''}`}
                    onClick={() => setPluginClientFilter(tab.id)}
                  >
                    <span>{tab.label}</span>
                    <span className="plg-tab-cnt">{cnt}</span>
                  </button>
                );
              })}
            </div>

            {/* Group A: Cross-client shared plugin packs */}
            {(pluginClientFilter === 'all' || pluginClientFilter === 'shared') && (
              <>
                <div className="plg-sec-label">
                  <span>全端通用插件包</span>
                  <span className="plg-badge">自动同步至已装客户端</span>
                </div>
                <div className="ohlao-hairline-list" role="list" aria-label="全端通用插件包">
                  {pluginAddons.map((addon) => {
                    const isBusy = busyKey === `addon:${addon.id}`;
                    return (
                      <div
                        key={addon.id}
                        className={`ohlao-hairline-row${addon.installed ? ' is-active' : ''}`}
                        role="listitem"
                      >
                        <div className="plg-row-main">
                          <div className="plg-row-top">
                            <span className={`ohlao-dot${addon.installed ? ' ok' : ''}`} />
                            <span className="plg-row-title">{addon.name}</span>
                            {addon.badge && <span className="plg-badge plg-mono">{addon.badge}</span>}
                            {addon.installed && <span className="plg-badge ok">已同步</span>}
                          </div>
                          <div className="plg-row-meta">
                            <span>{addon.desc || ''}</span>
                            {addon.syncedClients && addon.syncedClients.length > 0 && (
                              <>
                                <span>·</span>
                                <span>{addon.syncedClients.join(' / ')}</span>
                              </>
                            )}
                          </div>
                        </div>
                        <div className="plg-row-acts">
                          <UiButton
                            variant={addon.installed ? 'outline' : 'primary'}
                            size="sm"
                            loading={isBusy}
                            onClick={() => void handleToggleAddon(addon, true)}
                          >
                            {addon.installed ? '重装同步' : '一键安装'}
                          </UiButton>
                          {addon.installed && (
                            <UiButton
                              variant="ghost"
                              size="sm"
                              style={{ color: 'var(--ui-danger)' }}
                              disabled={isBusy}
                              onClick={() => void handleToggleAddon(addon, false)}
                            >
                              卸载
                            </UiButton>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </>
            )}

            {/* Group B: Antigravity Exclusive Plugins */}
            {(pluginClientFilter === 'all' || pluginClientFilter === 'antigravity') && (
              <>
                <div className="plg-sec-label">
                  <span>Antigravity 专属插件</span>
                  <span className="plg-badge">仅作用于 Antigravity</span>
                </div>
                <div className="ohlao-hairline-list" role="list" aria-label="Antigravity 专属插件">
                  <div
                    className={`ohlao-hairline-row${state?.agyFast ? ' is-active' : ''}`}
                    role="listitem"
                  >
                    <div className="plg-row-main">
                      <div className="plg-row-top">
                        <Zap
                          size={14}
                          style={{ color: state?.agyFast ? 'var(--ui-success)' : 'var(--ui-muted)' }}
                        />
                        <span className="plg-row-title">agy-fast 极速省流插件</span>
                        <span className="plg-badge">Antigravity 专属</span>
                        {state?.agyFastVersion && (
                          <span className="plg-badge plg-mono">v{state.agyFastVersion}</span>
                        )}
                        <span className={`plg-badge${state?.agyFast ? ' ok' : ''}`}>
                          {state?.agyFast ? '已安装' : '未安装'}
                        </span>
                      </div>
                      <div className="plg-row-meta">
                        <span>批量读取与检索提速，降低 Antigravity 多轮工具调用 Token 消耗</span>
                        {state?.nodeOk === false && (
                          <>
                            <span>·</span>
                            <span style={{ color: 'var(--ui-warning)' }}>需 Node 22+</span>
                          </>
                        )}
                      </div>
                    </div>
                    <div className="plg-row-acts">
                      <UiButton
                        variant={state?.agyFast ? 'outline' : 'primary'}
                        size="sm"
                        loading={busyKey === 'agy-fast'}
                        onClick={() => void handleAgyFast(true)}
                      >
                        {state?.agyFast ? '更新/重装' : '一键安装'}
                      </UiButton>
                      {state?.agyFast && (
                        <UiButton
                          variant="ghost"
                          size="sm"
                          style={{ color: 'var(--ui-danger)' }}
                          disabled={busyKey === 'agy-fast'}
                          onClick={() => void handleAgyFast(false)}
                        >
                          卸载
                        </UiButton>
                      )}
                    </div>
                  </div>

                  {(localPluginsByClient.antigravity ?? []).map((plug) => (
                    <div key={plug.id} className="ohlao-hairline-row is-active" role="listitem">
                      <div className="plg-row-main">
                        <div className="plg-row-top">
                          <span className="ohlao-dot ok" />
                          <span className="plg-row-title">{plug.name}</span>
                          {plug.version && <span className="plg-badge plg-mono">v{plug.version}</span>}
                          <span className="plg-badge ok">本地已装</span>
                        </div>
                        <div className="plg-row-meta" title={plug.path}>
                          {plug.desc ? <span>{plug.desc}</span> : <span className="plg-mono">{plug.path}</span>}
                        </div>
                      </div>
                      <div className="plg-row-acts">
                        <UiButton variant="ghost" size="sm" onClick={() => void handleOpenPluginDir(plug.path)}>
                          <FolderOpen size={13} />
                          <span>打开目录</span>
                        </UiButton>
                      </div>
                    </div>
                  ))}
                </div>
              </>
            )}

            {/* Group C: Per-client Local Plugins (Claude / Codex / Gemini / Cursor / OpenCode) */}
            {(['claude', 'codex', 'gemini', 'cursor', 'opencode'] as const)
              .filter((cid) => pluginClientFilter === 'all' || pluginClientFilter === cid)
              .map((cid) => {
                const list = localPluginsByClient[cid] ?? [];
                if (pluginClientFilter === 'all' && list.length === 0) return null;
                return (
                  <React.Fragment key={cid}>
                    <div className="plg-sec-label">
                      <span>{PLUGIN_CLIENT_NAME[cid]} 插件</span>
                      <span className="plg-badge">{list.length} 项本地已装</span>
                    </div>
                    {list.length === 0 ? (
                      <div className="plg-empty-box">
                        暂未在 {PLUGIN_CLIENT_NAME[cid]} 本地插件目录检测到已安装插件
                      </div>
                    ) : (
                      <div className="ohlao-hairline-list" role="list" aria-label={`${PLUGIN_CLIENT_NAME[cid]} 本地插件`}>
                        {list.map((plug) => (
                          <div key={plug.id} className="ohlao-hairline-row is-active" role="listitem">
                            <div className="plg-row-main">
                              <div className="plg-row-top">
                                <span className="ohlao-dot ok" />
                                <span className="plg-row-title">{plug.name}</span>
                                {plug.version && <span className="plg-badge plg-mono">v{plug.version}</span>}
                                <span className="plg-badge ok">本地已装</span>
                              </div>
                              <div className="plg-row-meta" title={plug.path}>
                                {plug.desc ? <span>{plug.desc}</span> : <span className="plg-mono">{plug.path}</span>}
                              </div>
                            </div>
                            <div className="plg-row-acts">
                              <UiButton variant="ghost" size="sm" onClick={() => void handleOpenPluginDir(plug.path)}>
                                <FolderOpen size={13} />
                                <span>打开目录</span>
                              </UiButton>
                            </div>
                          </div>
                        ))}
                      </div>
                    )}
                  </React.Fragment>
                );
              })}
          </>
        )}

        {/* Section 4: Unified Rules & Safety Guard (安全护栏 | 跨端规则同步 | 压缩记忆回灌) */}
        {pluginSection === 'guard' && (
          <>
            <div className="plg-head">
              <div className="plg-head-left">
                <h2 className="plg-title">规则与护栏</h2>
                <div className="plg-subtabs" role="tablist" aria-label="规则与护栏模式切换">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={guardSubTab === 'guard'}
                    className={`plg-subtab${guardSubTab === 'guard' ? ' active' : ''}`}
                    onClick={() => setGuardSubTab('guard')}
                  >
                    <ShieldCheck size={13} />
                    <span>安全护栏 ({enabledGuardClients}/3)</span>
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={guardSubTab === 'rules'}
                    className={`plg-subtab${guardSubTab === 'rules' ? ' active' : ''}`}
                    onClick={() => setGuardSubTab('rules')}
                  >
                    <BookOpen size={13} />
                    <span>跨端规则同步</span>
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={guardSubTab === 'rehydrate'}
                    className={`plg-subtab${guardSubTab === 'rehydrate' ? ' active' : ''}`}
                    onClick={() => setGuardSubTab('rehydrate')}
                  >
                    <Zap size={13} />
                    <span>压缩记忆回灌</span>
                  </button>
                </div>
              </div>
              {guardSubTab === 'guard' && (
                <div className="plg-head-acts">
                  <UiButton
                    variant="outline"
                    size="sm"
                    loading={guardLoading}
                    onClick={() => void loadGuardState(false)}
                  >
                    {!guardLoading && <RefreshCw size={13} />}
                    <span>刷新</span>
                  </UiButton>
                  <UiButton
                    variant={enabledGuardClients >= 3 ? 'outline' : 'primary'}
                    size="sm"
                    loading={busyKey === 'guard-toggle:all'}
                    onClick={() =>
                      void handleToggleGuardClient('all', enabledGuardClients < 3)
                    }
                  >
                    {busyKey !== 'guard-toggle:all' && <ShieldCheck size={13} />}
                    <span>{enabledGuardClients >= 3 ? '全部停用' : '一键全端开启'}</span>
                  </UiButton>
                </div>
              )}
            </div>

            {guardSubTab === 'rules' ? (
              <MemoryPage embeddedSection="rules" />
            ) : guardSubTab === 'rehydrate' ? (
              <MemoryPage embeddedSection="rehydrate" />
            ) : (
              <>
            {guardError && (
              <div className="plg-feedback err" role="alert">
                安全护栏状态加载失败：{guardError}
              </div>
            )}

            {/* 3-client Guard Switches */}
            <div className="plg-guard-clients" role="list" aria-label="客户端安全护栏开关">
              {GUARD_CLIENTS_DEF.map((def) => {
                const entry = guardClientsMap[def.id];
                const enabled = isGuardClientEnabled(entry);
                const meta = typeof entry === 'object' && entry !== null ? entry : null;
                const isBusy = busyKey === `guard-toggle:${def.id}` || busyKey === 'guard-toggle:all';
                return (
                  <article
                    key={def.id}
                    className={`plg-guard-card${enabled ? ' is-active' : ''}`}
                    role="listitem"
                    data-guard-client={def.id}
                  >
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 6, minWidth: 0 }}>
                      <div className="plg-guard-card-top">
                        <span className="plg-guard-card-name">
                          <span className={`ohlao-dot${enabled ? ' ok' : ''}`} />
                          <span>{meta?.name || def.name}</span>
                        </span>
                        <span className={`plg-badge${enabled ? ' ok' : ''}`}>
                          {enabled ? '防护中' : '未开启'}
                        </span>
                      </div>
                      <div className="plg-preset-desc">{def.mechanism}</div>
                      {meta?.path && (
                        <div className="plg-guard-card-path plg-mono" title={meta.path}>
                          {meta.path}
                        </div>
                      )}
                    </div>
                    <div className="plg-guard-card-foot">
                      <span className="plg-badge">
                        {meta?.installed === false ? '未检测到' : '已就绪'}
                      </span>
                      <UiButton
                        variant={enabled ? 'outline' : 'primary'}
                        size="sm"
                        loading={isBusy}
                        onClick={() => void handleToggleGuardClient(def.id, !enabled)}
                      >
                        {enabled ? '关闭' : '开启防护'}
                      </UiButton>
                    </div>
                  </article>
                );
              })}
            </div>

            {/* Interactive Command Dry-Run Tester */}
            <div className="plg-sec-label">
              <span>交互式命令试测</span>
              <span className="plg-badge">纯干跑检测，不执行真实命令</span>
            </div>
            <div className="plg-test-box">
              <div className="plg-test-row">
                <Terminal size={15} strokeWidth={1.9} style={{ color: 'var(--ui-muted)', flexShrink: 0 }} />
                <input
                  type="text"
                  className="plg-gh-inp"
                  value={guardTestCmd}
                  onChange={(e) => setGuardTestCmd(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') void handleTestGuardCommand();
                  }}
                  placeholder="试试输入 rm -rf / 或 git push --force main"
                  aria-label="试测命令输入框"
                  spellCheck={false}
                />
                <UiButton
                  variant="primary"
                  size="sm"
                  loading={guardTesting}
                  disabled={!guardTestCmd.trim()}
                  onClick={() => void handleTestGuardCommand()}
                >
                  试测规则
                </UiButton>
              </div>

              <div className="plg-sample-chips">
                <span style={{ fontSize: 12, color: 'var(--ui-muted)' }}>快捷样例：</span>
                {GUARD_TEST_SAMPLES.map((sample) => (
                  <button
                    key={sample}
                    type="button"
                    className="plg-sample-chip"
                    onClick={() => void handleTestGuardCommand(sample)}
                  >
                    {sample}
                  </button>
                ))}
              </div>

              {guardTestRes && (
                <div
                  className={`plg-feedback ${guardTestRes.error || guardTestRes.blocked ? 'err' : 'ok'}`}
                  role="status"
                  data-guard-test-result={guardTestRes.blocked ? 'blocked' : 'allowed'}
                >
                  {guardTestRes.error
                    ? `试测失败：${guardTestRes.error}`
                    : guardTestRes.blocked
                      ? `已拦截 · 命中规则「${guardTestRes.ruleName || guardTestRes.ruleId || '高危命令'}」${guardTestRes.reason ? ` — ${guardTestRes.reason}` : ''}`
                      : `已放行 · 未触发高危销毁规则${guardTestRes.matchedAllowlist ? `（命中白名单：${guardTestRes.matchedAllowlist}）` : ''}`}
                </div>
              )}
            </div>

            {/* 6 Builtin High-Risk Rules */}
            <div className="plg-sec-label">
              <span>内置高危销毁拦截规则</span>
              <span className="plg-badge">命中即以退出码 2 阻止执行</span>
            </div>
            <div className="ohlao-hairline-list" role="list" aria-label="内置高危规则列表">
              {guardRules.length === 0 ? (
                <div style={{ padding: '16px', fontSize: 13, color: 'var(--ui-muted)' }}>
                  正在加载安全护栏规则…
                </div>
              ) : (
                guardRules.map((rule) => {
                  const desc = rule.desc || rule.description;
                  return (
                    <div
                      key={rule.id}
                      className={`ohlao-hairline-row${rule.enabled ? ' is-active' : ''}`}
                      role="listitem"
                      data-guard-rule={rule.id}
                    >
                      <div className="plg-row-main">
                        <div className="plg-row-top">
                          <span className={`ohlao-dot${rule.enabled ? ' ok' : ''}`} />
                          <span className="plg-row-title">{rule.name}</span>
                          <span className="plg-badge plg-mono">{rule.id}</span>
                        </div>
                        {(desc || rule.example) && (
                          <div className="plg-row-meta">
                            {desc && <span>{desc}</span>}
                            {rule.example && (
                              <>
                                {desc && <span>·</span>}
                                <span className="plg-mono">{rule.example}</span>
                              </>
                            )}
                          </div>
                        )}
                      </div>
                      <div className="plg-row-acts">
                        <button
                          type="button"
                          className={`plg-rule-toggle${rule.enabled ? ' on' : ''}`}
                          aria-pressed={rule.enabled}
                          onClick={() => void handleToggleGuardRule(rule)}
                        >
                          {rule.enabled && <Check size={12} strokeWidth={2.4} />}
                          <span>{rule.enabled ? '已启用' : '已停用'}</span>
                        </button>
                      </div>
                    </div>
                  );
                })
              )}
            </div>

            {/* Collapsible Custom Allowlist */}
            <details className="plg-details">
              <summary>
                <span>自定义放行白名单</span>
                <span className="plg-badge">
                  {allowlistText.split(/\r?\n/).filter((s) => s.trim()).length} 条
                </span>
              </summary>
              <div className="plg-details-body">
                <div className="plg-preset-desc">
                  每行填写一条精确前缀或命令片段，命中白名单的命令将优先放行。
                </div>
                <textarea
                  className="plg-textarea"
                  value={allowlistText}
                  onChange={(e) => setAllowlistText(e.target.value)}
                  placeholder={'例如：\nrm -rf ./dist\ngit push --force-with-lease'}
                  aria-label="自定义放行白名单"
                  spellCheck={false}
                />
                <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                  <UiButton
                    variant="outline"
                    size="sm"
                    loading={savingAllowlist}
                    onClick={() => void handleSaveGuardAllowlist()}
                  >
                    保存白名单
                  </UiButton>
                </div>
              </div>
            </details>

            {/* Recent Blocked Events Log */}
            <details className="plg-details" open={guardEvents.length > 0}>
              <summary>
                <span>最近拦截日志（自动脱敏）</span>
                <span className={`plg-badge${guardEvents.length > 0 ? ' err' : ''}`}>
                  {guardEvents.length} 条记录
                </span>
              </summary>
              <div className="plg-details-body">
                {guardEvents.length === 0 ? (
                  <div style={{ fontSize: 13, color: 'var(--ui-muted)' }}>
                    暂无拦截记录，AI 客户端正在安全护栏保护下运行。
                  </div>
                ) : (
                  <div className="ohlao-hairline-list" role="list" aria-label="最近拦截日志">
                    {guardEvents.slice(0, 20).map((ev, idx) => {
                      const ts = fmtGuardEventTime(ev.timestamp ?? ev.ts ?? ev.time);
                      return (
                        <div key={`${ts}-${idx}`} className="ohlao-hairline-row" role="listitem">
                          <div className="plg-row-main">
                            <div className="plg-row-top">
                              <span className="plg-badge err">已拦截</span>
                              <span className="plg-row-title">{ev.ruleName || ev.ruleId || '高危命令'}</span>
                              {ev.client && <span className="plg-badge">{ev.client}</span>}
                              {ts && <span className="plg-badge plg-mono">{ts}</span>}
                            </div>
                            {ev.command && (
                              <div className="plg-row-meta plg-mono" title={ev.command}>
                                {ev.command}
                              </div>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            </details>
              </>
            )}
          </>
        )}
    </main>
  );
}
