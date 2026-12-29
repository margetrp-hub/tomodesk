import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  BarChart3,
  BookMarked,
  Brain,
  Check,
  Database,
  FileCode2,
  FileText,
  FolderOpen,
  HeartPulse,
  Layers,
  Network,
  Plus,
  RefreshCw,
  Save,
  ShieldCheck,
  Sparkles,
  Trash2,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState, UiSkeleton } from '@ai-design-system/react/core';
import { CollapsibleSidebar, type SidebarNavItem } from '@/features/shell';
import { InsightsPage } from '@/features/usage';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { KnowledgeGraphPage } from './KnowledgeGraphPage';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  McpClientMeta,
  MemoryCleanResponse,
  MemoryGraphResponse,
  MemoryHealthResponse,
  MemoryMcpEngine,
  MemoryMcpStatusResponse,
  MemoryRulePreset,
  MemoryRuleTarget,
  MemoryRuleTargetReadResponse,
  MemoryRulesResponse,
  MemorySectionId,
  NativeMemoryClientSummary,
  NativeMemoryFileItem,
  NativeMemoryListResponse,
  NativeMemoryReadResponse,
} from '@/shared/types';
import './MemoryPage.css';

interface RehydrateHooksState {
  ok?: boolean;
  rehydrate?: {
    enabled?: boolean;
    allEnabled?: boolean;
    antigravity?: boolean;
    claude?: boolean;
    codex?: boolean;
    gemini?: boolean;
    opencode?: boolean;
    cursor?: boolean;
    nodeReady?: boolean;
    scriptPath?: string;
    antigravityPath?: string;
    claudePath?: string;
    codexPath?: string;
    geminiPath?: string;
    opencodePath?: string;
    cursorPath?: string;
  };
}

type RehydrateTargetId = 'all' | 'antigravity' | 'claude' | 'codex' | 'gemini' | 'opencode' | 'cursor';
type RulesSubTab = 'inspect' | 'sync';
type RuleViewMode = 'raw' | 'user' | 'synced';
type PersistentSubTab = 'native' | 'graph';

const CLIENT_SHORT_LABEL: Record<string, string> = {
  claude: 'Claude',
  codex: 'Codex',
  antigravity: 'AG',
  gemini: 'Gemini',
  cursor: 'Cursor',
  opencode: 'OpenCode',
};

const DEFAULT_MCP_CLIENTS: McpClientMeta[] = [
  { id: 'claude', name: 'Claude Code', installed: true },
  { id: 'codex', name: 'Codex', installed: true },
  { id: 'antigravity', name: 'Antigravity', installed: true },
  { id: 'gemini', name: 'Gemini CLI', installed: true },
  { id: 'cursor', name: 'Cursor', installed: true },
  { id: 'opencode', name: 'OpenCode', installed: true },
];

const NATIVE_KIND_LABEL: Record<string, string> = {
  memory: '长期记忆',
  summary: '会话摘要',
  knowledge: '知识条目',
  automation: '自动化记忆',
  rule: '规则文件',
};

function fmtBytes(bytes: number | undefined): string {
  const b = Math.max(0, Number(bytes) || 0);
  if (b < 1024) return `${b} B`;
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`;
  if (b < 1024 * 1024 * 1024) return `${(b / (1024 * 1024)).toFixed(2)} MB`;
  return `${(b / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function fmtUnixTime(ts?: number): string {
  if (!ts || !Number.isFinite(ts)) return '';
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return '';
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mi = String(d.getMinutes()).padStart(2, '0');
  return `${mm}-${dd} ${hh}:${mi}`;
}

function estimateTokens(text: string): { chars: number; tokens: number } {
  const trimmed = text.trim();
  if (!trimmed) return { chars: 0, tokens: 0 };
  let cjk = 0;
  let other = 0;
  for (const ch of trimmed) {
    const code = ch.codePointAt(0) ?? 0;
    if (code >= 0x4e00 && code <= 0x9fff) cjk++;
    else other++;
  }
  const tokens = Math.max(1, Math.round(cjk * 0.65 + other * 0.28));
  return { chars: trimmed.length, tokens };
}

function engineClientEnabled(engine: MemoryMcpEngine, clientId: string): boolean {
  if (engine.clients && typeof engine.clients[clientId] === 'boolean') {
    return engine.clients[clientId];
  }
  if (Array.isArray(engine.enabledClients)) {
    return engine.enabledClients.includes(clientId);
  }
  return false;
}

export function MemoryPage({ embeddedSection }: { embeddedSection?: 'rules' | 'rehydrate' } = {}) {
  const {
    memorySection,
    setMemorySection,
    openPluginSection,
    openSettingsModal,
    sidebarCollapsed,
    toggleSidebarCollapsed,
    pushToast,
    appendLog,
  } = useApp();
  const activeSection: MemorySectionId = embeddedSection
    ? embeddedSection
    : memorySection === 'rules' || memorySection === 'rehydrate'
      ? 'graph'
      : memorySection;
  const setSection = setMemorySection;

  // 1. Global Rules Sync & Per-Client Original File Viewer/Editor
  const [rulesSubTab, setRulesSubTab] = useState<RulesSubTab>('inspect');
  const [rulesLoading, setRulesLoading] = useState(false);
  const [presets, setPresets] = useState<MemoryRulePreset[]>([]);
  const [ruleTargets, setRuleTargets] = useState<MemoryRuleTarget[]>([]);
  const [selectedPresetId, setSelectedPresetId] = useState<string>('');
  const [draftName, setDraftName] = useState<string>('');
  const [draftSummary, setDraftSummary] = useState<string>('');
  const [draftContent, setDraftContent] = useState<string>('');
  const [isNewDraft, setIsNewDraft] = useState<boolean>(false);
  const [selectedTargetIds, setSelectedTargetIds] = useState<string[]>([]);
  const [savingRule, setSavingRule] = useState(false);
  const [syncingRules, setSyncingRules] = useState(false);

  // Per-client native rule file inspector
  const [inspectTargetId, setInspectTargetId] = useState<string>('claude');
  const [inspectLoading, setInspectLoading] = useState(false);
  const [inspectData, setInspectData] = useState<MemoryRuleTargetReadResponse | null>(null);
  const [inspectDraft, setInspectDraft] = useState<string>('');
  const [inspectViewMode, setInspectViewMode] = useState<RuleViewMode>('raw');
  const [savingTargetRule, setSavingTargetRule] = useState(false);

  // 2. Post-Compact Rehydrate (6 clients)
  const [hooksLoading, setHooksLoading] = useState(false);
  const [rehydrate, setRehydrate] = useState<RehydrateHooksState['rehydrate']>(undefined);
  const [busyHookTarget, setBusyHookTarget] = useState<string>('');

  // 3. Persistent Memory (Native per-client memories + Shared Memory MCP Graph)
  const [persistSubTab, setPersistSubTab] = useState<PersistentSubTab>('native');
  const [mcpLoading, setMcpLoading] = useState(false);
  const [mcpStatus, setMcpStatus] = useState<MemoryMcpStatusResponse | null>(null);
  const [busyMcpKey, setBusyMcpKey] = useState<string>('');

  const [graphData, setGraphData] = useState<MemoryGraphResponse | null>(null);
  const [newMemName, setNewMemName] = useState('');
  const [newMemType, setNewMemType] = useState('preference');
  const [newMemObs, setNewMemObs] = useState('');
  const [addingGraphMem, setAddingGraphMem] = useState(false);

  const [nativeLoading, setNativeLoading] = useState(false);
  const [nativeClients, setNativeClients] = useState<NativeMemoryClientSummary[]>([]);
  const [nativeItems, setNativeItems] = useState<NativeMemoryFileItem[]>([]);
  const [nativeFilterClient, setNativeFilterClient] = useState<string>('all');
  const [showSessionSummaries, setShowSessionSummaries] = useState(false);
  const [selectedNativePath, setSelectedNativePath] = useState<string>('');
  const [nativePreviewLoading, setNativePreviewLoading] = useState(false);
  const [nativePreviewContent, setNativePreviewContent] = useState<string>('');
  const [nativePreviewTruncated, setNativePreviewTruncated] = useState(false);

  // 4. Context Health state
  const [healthLoading, setHealthLoading] = useState(false);
  const [healthData, setHealthData] = useState<MemoryHealthResponse | null>(null);
  const [selectedCategories, setSelectedCategories] = useState<string[]>([]);
  const [selectedHealthClients, setSelectedHealthClients] = useState<string[]>([]);
  const [cleaningHealth, setCleaningHealth] = useState(false);

  const loadRules = useCallback(async () => {
    setRulesLoading(true);
    try {
      const res = await apiGet<MemoryRulesResponse>('/api/memory/rules');
      const list = Array.isArray(res?.presets) ? res.presets : [];
      const targets = Array.isArray(res?.targets) ? res.targets : [];
      setPresets(list);
      setRuleTargets(targets);

      setSelectedTargetIds((prev) => {
        if (prev.length > 0) return prev.filter((id) => targets.some((t) => t.id === id));
        const installed = targets.filter((t) => t.installed).map((t) => t.id);
        return installed.length > 0 ? installed : targets.map((t) => t.id);
      });

      const pickId =
        (selectedPresetId && list.some((p) => p.id === selectedPresetId) ? selectedPresetId : '') ||
        res?.activePresetId ||
        list[0]?.id ||
        '';
      if (pickId && !isNewDraft) {
        const hit = list.find((p) => p.id === pickId);
        if (hit) {
          setSelectedPresetId(hit.id);
          setDraftName(hit.name);
          setDraftSummary(hit.summary ?? '');
          setDraftContent(hit.content ?? '');
        }
      }
    } catch (e) {
      pushToast({ text: `加载全局规则失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setRulesLoading(false);
    }
  }, [isNewDraft, pushToast, selectedPresetId]);

  const loadTargetRuleFile = useCallback(
    async (targetId: string) => {
      if (!targetId) return;
      setInspectLoading(true);
      try {
        const res = await apiGet<MemoryRuleTargetReadResponse>(
          `/api/memory/rules/read?target=${encodeURIComponent(targetId)}`,
        );
        if (res && res.ok !== false) {
          setInspectData(res);
          setInspectDraft(res.rawContent ?? '');
          setInspectViewMode('raw');
        }
      } catch (e) {
        pushToast({ text: `读取原规则文件失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
      } finally {
        setInspectLoading(false);
      }
    },
    [pushToast],
  );

  const loadRehydrate = useCallback(async () => {
    setHooksLoading(true);
    try {
      const res = await apiGet<RehydrateHooksState>('/api/hooks/state');
      setRehydrate(res?.rehydrate);
    } catch (e) {
      pushToast({ text: `加载记忆回灌状态失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setHooksLoading(false);
    }
  }, [pushToast]);

  const loadGraphData = useCallback(async () => {
    try {
      const res = await apiGet<MemoryGraphResponse>('/api/memory/graph');
      if (res && res.ok !== false) {
        setGraphData(res);
      }
    } catch {
      // non-blocking
    }
  }, []);

  const loadNativeMemories = useCallback(async () => {
    setNativeLoading(true);
    try {
      const res = await apiGet<NativeMemoryListResponse>('/api/memory/native');
      if (res && res.ok !== false) {
        const cls = Array.isArray(res.clients) ? res.clients : [];
        const its = Array.isArray(res.items) ? res.items : [];
        setNativeClients(cls);
        setNativeItems(its);
        setSelectedNativePath((prev) => {
          if (prev && its.some((x) => x.path === prev)) return prev;
          return its[0]?.path ?? '';
        });
      }
    } catch (e) {
      pushToast({ text: `扫描各端原生记忆失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setNativeLoading(false);
    }
  }, [pushToast]);

  const loadNativeFilePreview = useCallback(async (filePath: string) => {
    if (!filePath) {
      setNativePreviewContent('');
      setNativePreviewTruncated(false);
      return;
    }
    setNativePreviewLoading(true);
    try {
      const res = await apiGet<NativeMemoryReadResponse>(
        `/api/memory/native/read?path=${encodeURIComponent(filePath)}`,
      );
      if (res && res.ok !== false) {
        setNativePreviewContent(res.content ?? '');
        setNativePreviewTruncated(Boolean(res.truncated));
      }
    } catch (e) {
      setNativePreviewContent(`读取失败：${e instanceof Error ? e.message : String(e)}`);
      setNativePreviewTruncated(false);
    } finally {
      setNativePreviewLoading(false);
    }
  }, []);

  const loadMcpMemory = useCallback(async () => {
    setMcpLoading(true);
    try {
      const [statusRes] = await Promise.all([
        apiGet<MemoryMcpStatusResponse>('/api/memory/mcp-status'),
        loadGraphData(),
        loadNativeMemories(),
      ]);
      setMcpStatus(statusRes);
    } catch (e) {
      pushToast({ text: `加载跨端记忆状态失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setMcpLoading(false);
    }
  }, [loadGraphData, loadNativeMemories, pushToast]);

  const loadHealth = useCallback(async () => {
    setHealthLoading(true);
    try {
      const res = await apiGet<MemoryHealthResponse>('/api/memory/health');
      setHealthData(res);
      const items = Array.isArray(res?.items) ? res.items : [];
      setSelectedCategories(items.filter((it) => it.fileCount > 0).map((it) => it.category));
      const cls = Array.isArray(res?.clients) ? res.clients : [];
      setSelectedHealthClients((prev) => prev.filter((id) => cls.some((c) => c.id === id)));
    } catch (e) {
      pushToast({ text: `扫描上下文健康失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      setHealthLoading(false);
    }
  }, [pushToast]);

  useEffect(() => {
    void loadRules();
    void loadRehydrate();
    void loadMcpMemory();
    void loadHealth();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (activeSection === 'rules' && rulesSubTab === 'inspect') {
      void loadTargetRuleFile(inspectTargetId);
    }
  }, [activeSection, rulesSubTab, inspectTargetId, loadTargetRuleFile]);

  useEffect(() => {
    if (selectedNativePath) {
      void loadNativeFilePreview(selectedNativePath);
    } else {
      setNativePreviewContent('');
    }
  }, [selectedNativePath, loadNativeFilePreview]);

  const currentPreset = useMemo(
    () => (isNewDraft ? null : presets.find((p) => p.id === selectedPresetId) ?? null),
    [isNewDraft, presets, selectedPresetId],
  );

  const handleSelectPreset = (p: MemoryRulePreset) => {
    setIsNewDraft(false);
    setSelectedPresetId(p.id);
    setDraftName(p.name);
    setDraftSummary(p.summary ?? '');
    setDraftContent(p.content ?? '');
  };

  const handleStartNewPreset = () => {
    setRulesSubTab('sync');
    setIsNewDraft(true);
    setSelectedPresetId('');
    setDraftName('自定义协作规则');
    setDraftSummary('适用于个人项目与代码规范');
    setDraftContent('# 协作约定\n\n- 保持改动最小化，避免无关重构。\n- 修改前先核对现有测试与调用方。\n');
  };

  const handleSaveTargetRule = async () => {
    if (!inspectData?.target) return;
    setSavingTargetRule(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/memory/rules/write-target', {
        target: inspectData.target,
        content: inspectDraft,
      });
      if (res && res.ok === false) throw new Error(res.error || '保存原规则文件失败');
      await Promise.all([loadTargetRuleFile(inspectData.target), loadRules()]);
      const msg = `已保存 ${inspectData.name} 原生规则文件（已留存 .bak-ohlao 备份）`;
      appendLog(msg, 'ok');
      pushToast({ text: msg, tone: 'ok' });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    } finally {
      setSavingTargetRule(false);
    }
  };

  const handleOpenRuleDir = async (targetId: string) => {
    try {
      await apiPost('/api/memory/rules/open', { target: targetId });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    }
  };

  const handleImportRuleToPreset = () => {
    const src = (inspectData?.userContent || inspectDraft || '').trim();
    if (!src) {
      pushToast({ text: '当前规则文件为空，无法提取预设', tone: 'warn' });
      return;
    }
    setRulesSubTab('sync');
    setIsNewDraft(true);
    setSelectedPresetId('');
    setDraftName(`来自 ${inspectData?.name || inspectTargetId} 的规则`);
    setDraftSummary(`提取自 ${inspectData?.path || ''}`);
    setDraftContent(src);
    pushToast({ text: '已载入跨端预设编辑器，可保存或批量同步到其他端', tone: 'ok' });
  };

  const handleSavePreset = async (): Promise<string | null> => {
    const name = draftName.trim();
    if (!name) {
      pushToast({ text: '请输入预设名称', tone: 'warn' });
      return null;
    }
    setSavingRule(true);
    try {
      const res = await apiPost<{ ok?: boolean; id?: string; preset?: MemoryRulePreset; error?: string }>(
        '/api/memory/rules/save',
        {
          id: isNewDraft ? '' : selectedPresetId,
          name,
          summary: draftSummary.trim(),
          content: draftContent,
        },
      );
      if (res && res.ok === false) throw new Error(res.error || '保存预设失败');
      const savedId = res?.preset?.id || res?.id || selectedPresetId;
      setIsNewDraft(false);
      if (savedId) setSelectedPresetId(savedId);
      await loadRules();
      appendLog(`全局规则预设「${name}」已保存`, 'ok');
      pushToast({ text: `已保存预设「${name}」`, tone: 'ok' });
      return savedId || null;
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
      return null;
    } finally {
      setSavingRule(false);
    }
  };

  const handleDeletePreset = async (p: MemoryRulePreset) => {
    if (p.builtIn) return;
    const backup = { ...p };
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/memory/rules/delete', { id: p.id });
      if (res && res.ok === false) throw new Error(res.error || '删除预设失败');
      setSelectedPresetId('');
      await loadRules();
      pushToast({
        text: `已删除自定义预设「${backup.name}」`,
        undoLabel: '撤销',
        onUndo: async () => {
          await apiPost('/api/memory/rules/save', {
            name: backup.name,
            summary: backup.summary ?? '',
            content: backup.content,
          });
          await loadRules();
        },
      });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    }
  };

  const handleSyncRules = async (clearMode = false) => {
    if (selectedTargetIds.length === 0) {
      pushToast({ text: '请至少勾选 1 个目标客户端', tone: 'warn' });
      return;
    }
    setSyncingRules(true);
    try {
      let presetId = selectedPresetId;
      if (!clearMode && isNewDraft) {
        const createdId = await handleSavePreset();
        if (!createdId) return;
        presetId = createdId;
      }
      const res = await apiPost<{ ok?: boolean; synced?: string[]; errors?: string[]; error?: string }>(
        '/api/memory/rules/sync',
        {
          presetId: clearMode ? '' : presetId,
          content: clearMode ? '' : draftContent,
          targets: selectedTargetIds,
          clear: clearMode,
        },
      );
      if (res && res.ok === false) throw new Error(res.error || res.errors?.join('；') || '同步规则失败');
      await loadRules();
      const count = res?.synced?.length ?? selectedTargetIds.length;
      const msg = clearMode ? `已从 ${count} 个客户端移除 OHLAO 规则块` : `已无损同步全局规则至 ${count} 个客户端`;
      appendLog(msg, 'ok');
      pushToast({ text: msg, tone: 'ok' });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    } finally {
      setSyncingRules(false);
    }
  };

  const handleToggleRehydrate = async (target: RehydrateTargetId, enable: boolean) => {
    setBusyHookTarget(target);
    try {
      const res = await apiPost<{ ok?: boolean; errors?: string[]; error?: string }>('/api/hooks/toggle', {
        kind: 'rehydrate',
        target,
        enable,
        enabled: enable,
      });
      if (res && res.ok === false) throw new Error(res.error || res.errors?.join('；') || '切换回灌钩子失败');
      await loadRehydrate();
      const nameMap: Record<RehydrateTargetId, string> = {
        all: '全部 6 端',
        antigravity: 'Antigravity',
        claude: 'Claude Code',
        codex: 'Codex',
        gemini: 'Gemini CLI',
        opencode: 'OpenCode',
        cursor: 'Cursor IDE',
      };
      const label = nameMap[target] ?? target;
      appendLog(`压缩后记忆回灌（${label}）${enable ? '已启用' : '已关闭'}`, 'ok');
      pushToast({ text: `${label}压缩后记忆回灌${enable ? '已启用' : '已关闭'}`, tone: 'ok' });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    } finally {
      setBusyHookTarget('');
    }
  };

  const handleToggleMcpMemory = async (engineId: string, clientIds: string[], enabled: boolean) => {
    if (clientIds.length === 0) {
      pushToast({ text: '当前无可用客户端', tone: 'warn' });
      return;
    }
    const key = `${engineId}:${clientIds.join(',')}`;
    setBusyMcpKey(key);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/memory/mcp-toggle', {
        engine: engineId,
        clients: clientIds,
        enabled,
      });
      if (res && res.ok === false) throw new Error(res.error || '切换跨端记忆 MCP 失败');
      await loadMcpMemory();
      const act = enabled ? '已挂载' : '已关闭';
      appendLog(`持久记忆引擎 ${engineId}（${clientIds.length} 端）${act}`, 'ok');
      pushToast({ text: `${engineId} ${act}`, tone: 'ok' });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    } finally {
      setBusyMcpKey('');
    }
  };

  const handleAddGraphMemory = async (e: React.FormEvent) => {
    e.preventDefault();
    const name = newMemName.trim();
    const lines = newMemObs
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (!name || lines.length === 0) {
      pushToast({ text: '请填写记忆标题与至少 1 条内容', tone: 'warn' });
      return;
    }
    setAddingGraphMem(true);
    try {
      const res = await apiPost<MemoryGraphResponse>('/api/memory/graph/add', {
        name,
        entityType: newMemType,
        observations: lines,
      });
      if (res && res.ok === false) throw new Error(res.error || '写入共享图谱失败');
      setGraphData(res);
      setNewMemName('');
      setNewMemObs('');
      await loadMcpMemory();
      pushToast({ text: `已写入跨端共享记忆「${name}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setAddingGraphMem(false);
    }
  };

  const handleDeleteGraphMemory = async (name: string) => {
    try {
      const res = await apiPost<MemoryGraphResponse>('/api/memory/graph/delete', { name });
      if (res && res.ok === false) throw new Error(res.error || '删除记忆条目失败');
      setGraphData(res);
      await loadMcpMemory();
      pushToast({ text: `已移除共享记忆「${name}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const handleOpenGraphDir = async () => {
    try {
      await apiPost('/api/memory/graph/open', {});
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const handleOpenNativeDir = async (opts: { path?: string; clientId?: string }) => {
    try {
      await apiPost('/api/memory/native/open', opts);
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const handleExcerptNativeToGraph = (item: NativeMemoryFileItem) => {
    const cleanExcerpt = nativePreviewContent
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter((s) => s && !s.startsWith('---'))
      .slice(0, 4)
      .join('\n');
    setNewMemName(`${item.clientName}: ${item.name.replace(/\.(md|pbtxt|json)$/i, '')}`);
    setNewMemType('project');
    setNewMemObs(cleanExcerpt || `来源文件：${item.path}`);
    setPersistSubTab('graph');
    pushToast({ text: '已摘录至共享图谱表单，可编辑后点击保存', tone: 'ok' });
  };

  const handleCleanHealth = async () => {
    if (selectedCategories.length === 0) {
      pushToast({ text: '请先勾选需要清理的缓存类别', tone: 'warn' });
      return;
    }
    setCleaningHealth(true);
    try {
      const res = await apiPost<MemoryCleanResponse>('/api/memory/clean', {
        categories: selectedCategories,
        ...(selectedHealthClients.length > 0 ? { clients: selectedHealthClients } : {}),
      });
      if (res && res.ok === false) throw new Error(res.error || '安全清理失败');
      if (res?.health) {
        setHealthData(res.health);
        const rem = Array.isArray(res.health.items) ? res.health.items : [];
        setSelectedCategories(rem.filter((it) => it.fileCount > 0).map((it) => it.category));
        const remCls = Array.isArray(res.health.clients) ? res.health.clients : [];
        setSelectedHealthClients((prev) => prev.filter((id) => remCls.some((c) => c.id === id)));
      } else {
        await loadHealth();
      }
      const msg = `已安全清理 ${res?.cleanedFiles ?? 0} 个文件，释放 ${fmtBytes(res?.freedBytes)}`;
      appendLog(msg, 'ok');
      pushToast({ text: msg, tone: 'ok' });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    } finally {
      setCleaningHealth(false);
    }
  };

  // Sidebar status counters
  const syncedRuleCount = ruleTargets.filter((t) => t.synced).length;
  const rehydrateItems = useMemo(
    () => [
      {
        id: 'antigravity' as const,
        name: 'Antigravity（桌面端 / IDE / CLI）',
        enabled: Boolean(rehydrate?.antigravity),
        desc: rehydrate?.antigravityPath || '在 ~/.gemini/antigravity/rules/ohlao-rehydrate.md 注入压缩后回灌指令',
      },
      {
        id: 'claude' as const,
        name: 'Claude Code（桌面端与 CLI）',
        enabled: Boolean(rehydrate?.claude),
        desc: rehydrate?.claudePath || '无损合并 ~/.claude/settings.json 的 SessionStart[compact] 钩子',
      },
      {
        id: 'codex' as const,
        name: 'Codex（桌面端与 CLI）',
        enabled: Boolean(rehydrate?.codex),
        desc: rehydrate?.codexPath || '在 $CODEX_HOME/AGENTS.md 标记块注入压缩后回灌规则',
      },
      {
        id: 'gemini' as const,
        name: 'Gemini CLI',
        enabled: Boolean(rehydrate?.gemini),
        desc: rehydrate?.geminiPath || '在 ~/.gemini/GEMINI.md 标记块注入压缩后回灌规则',
      },
      {
        id: 'opencode' as const,
        name: 'OpenCode（桌面端与 CLI）',
        enabled: Boolean(rehydrate?.opencode),
        desc: rehydrate?.opencodePath || '在 ~/.config/opencode/AGENTS.md 标记块注入压缩后回灌规则',
      },
      {
        id: 'cursor' as const,
        name: 'Cursor IDE',
        enabled: Boolean(rehydrate?.cursor),
        desc: rehydrate?.cursorPath || '在 ~/.cursor/rules/ohlao-rehydrate.mdc 注入压缩后回灌规则',
      },
    ],
    [rehydrate],
  );
  const rehydrateActiveCount = rehydrateItems.filter((x) => x.enabled).length;

  const mcpEngines = useMemo(() => (Array.isArray(mcpStatus?.engines) ? mcpStatus.engines : []), [mcpStatus?.engines]);
  const mcpClients = useMemo(
    () => (Array.isArray(mcpStatus?.clients) && mcpStatus.clients.length > 0 ? mcpStatus.clients : DEFAULT_MCP_CLIENTS),
    [mcpStatus?.clients],
  );
  const sharedMemoryEngine = useMemo(
    () => mcpEngines.find((e) => e.id === 'memory') ?? mcpEngines[0] ?? null,
    [mcpEngines],
  );
  const sharedMemoryMountedCount = useMemo(() => {
    if (!sharedMemoryEngine) return 0;
    return mcpClients.filter((c) => engineClientEnabled(sharedMemoryEngine, c.id)).length;
  }, [mcpClients, sharedMemoryEngine]);

  const coreNativeItems = useMemo(
    () => nativeItems.filter((x) => x.kind !== 'summary'),
    [nativeItems],
  );

  const summaryNativeCount = nativeItems.length - coreNativeItems.length;

  const visibleNativePool = showSessionSummaries ? nativeItems : coreNativeItems;

  const totalNativeFiles = visibleNativePool.length;

  const visibleNativeCountByClient = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const it of visibleNativePool) {
      counts[it.clientId] = (counts[it.clientId] || 0) + 1;
    }
    return counts;
  }, [visibleNativePool]);

  const filteredNativeItems = useMemo(() => {
    if (nativeFilterClient === 'all') return visibleNativePool;
    return visibleNativePool.filter((x) => x.clientId === nativeFilterClient);
  }, [visibleNativePool, nativeFilterClient]);

  const selectedNativeItem = useMemo(
    () => filteredNativeItems.find((x) => x.path === selectedNativePath) ?? nativeItems.find((x) => x.path === selectedNativePath) ?? null,
    [filteredNativeItems, nativeItems, selectedNativePath],
  );

  const healthItems = useMemo(() => (Array.isArray(healthData?.items) ? healthData.items : []), [healthData?.items]);
  const healthClients = useMemo(() => (Array.isArray(healthData?.clients) ? healthData.clients : []), [healthData?.clients]);
  const totalHealthFiles = Number(healthData?.totalFiles ?? 0);
  const totalHealthBytes = Number(healthData?.totalBytes ?? 0);

  const sidebarItems: SidebarNavItem[] = useMemo(
    () => [
      {
        id: 'graph',
        label: '知识图谱',
        sub: 'Obsidian 视图与知识库',
        icon: <Network size={14} strokeWidth={1.9} />,
        dotTone: 'ok',
      },
      {
        id: 'shared-mcp',
        label: '各端记忆',
        sub:
          totalNativeFiles > 0
            ? `各端 ${totalNativeFiles} 份 · 图谱 ${graphData?.entityCount ?? mcpStatus?.entityCount ?? 0}`
            : sharedMemoryMountedCount > 0
              ? `已挂载 ${sharedMemoryMountedCount} 端`
              : '本地图谱',
        icon: <Database size={14} strokeWidth={1.9} />,
        dotTone: sharedMemoryMountedCount > 0 || totalNativeFiles > 0 ? 'ok' : '',
      },
      {
        id: 'insights',
        label: '会话与用量',
        sub: '跨端本地会话回放与 Token 趋势',
        icon: <BarChart3 size={14} strokeWidth={1.9} />,
        dotTone: '',
      },
    ],
    [
      graphData?.entityCount,
      mcpStatus?.entityCount,
      sharedMemoryMountedCount,
      totalNativeFiles,
    ],
  );

  const editorStats = useMemo(() => estimateTokens(draftContent), [draftContent]);
  const inspectStats = useMemo(() => estimateTokens(inspectDraft), [inspectDraft]);

  const inspectDisplayedContent = useMemo(() => {
    if (inspectViewMode === 'user') return inspectData?.userContent ?? '';
    if (inspectViewMode === 'synced') return inspectData?.syncedBlock ?? '';
    return inspectDraft;
  }, [inspectViewMode, inspectData?.userContent, inspectData?.syncedBlock, inspectDraft]);

  const isFullHeightView = !embeddedSection && (activeSection === 'graph' || activeSection === 'insights');
  const innerSections = (
    <>
      {/* Section 0: Interactive Obsidian-Style Knowledge Graph */}
      {activeSection === 'graph' && <KnowledgeGraphPage />}

      {/* Section 0b: Cross-Client Session Replay & Usage Insights */}
      {activeSection === 'insights' && <InsightsPage />}

        {/* Section 1: Global Rules — Separate Per-Client Original Inspector + Cross-Client Preset Batch Sync */}
        {activeSection === 'rules' && (
          <>
            <div className="mem-head">
              <div className="mem-head-left">
                <h2 className="mem-title">全局规则同步</h2>
                <div className="mem-subtabs" role="tablist" aria-label="全局规则模式切换">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={rulesSubTab === 'inspect'}
                    className={`mem-subtab${rulesSubTab === 'inspect' ? ' active' : ''}`}
                    onClick={() => setRulesSubTab('inspect')}
                  >
                    <FileCode2 size={13} />
                    <span>各端原文件查看</span>
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={rulesSubTab === 'sync'}
                    className={`mem-subtab${rulesSubTab === 'sync' ? ' active' : ''}`}
                    onClick={() => setRulesSubTab('sync')}
                  >
                    <Layers size={13} />
                    <span>跨端预设同步 ({presets.length})</span>
                  </button>
                </div>
              </div>
              <div className="mem-head-acts">
                <UiButton
                  variant="ghost"
                  size="sm"
                  loading={rulesLoading || inspectLoading}
                  onClick={() => {
                    void loadRules();
                    if (rulesSubTab === 'inspect') void loadTargetRuleFile(inspectTargetId);
                  }}
                >
                  {!(rulesLoading || inspectLoading) && <RefreshCw size={13} />}
                  <span>刷新</span>
                </UiButton>
                {rulesSubTab === 'sync' && (
                  <UiButton variant="outline" size="sm" onClick={handleStartNewPreset}>
                    <Plus size={13} />
                    <span>新建预设</span>
                  </UiButton>
                )}
              </div>
            </div>

            {rulesSubTab === 'inspect' ? (
              <>
                <div className="mem-client-tabs" role="tablist" aria-label="按客户端查看原规则文件">
                  {ruleTargets.map((t) => {
                    const active = inspectTargetId === t.id;
                    return (
                      <button
                        key={t.id}
                        type="button"
                        role="tab"
                        aria-selected={active}
                        className={`mem-preset-pill${active ? ' active' : ''}`}
                        onClick={() => setInspectTargetId(t.id)}
                      >
                        <span className={`ohlao-dot${t.hasUserContent || t.synced ? ' ok' : ''}`} />
                        <span>{t.name}</span>
                        {typeof t.sizeBytes === 'number' && t.sizeBytes > 0 && (
                          <span className="mem-preset-tag">{fmtBytes(t.sizeBytes)}</span>
                        )}
                      </button>
                    );
                  })}
                </div>

                {inspectLoading && !inspectData ? (
                  <UiSkeleton lines={6} />
                ) : (
                  <div className="mem-editor-box">
                    <div className="mem-editor-meta-row">
                      <div className="mem-row-main">
                        <div className="mem-row-top">
                          <span className="mem-row-title">{inspectData?.name || inspectTargetId}</span>
                          <UiBadge
                            variant={inspectData?.exists ? 'quiet' : 'dot'}
                            mono={Boolean(inspectData?.exists)}
                            tone={inspectData?.exists ? 'success' : 'neutral'}
                          >
                            {inspectData?.exists ? fmtBytes(inspectData.sizeBytes) : '尚未创建'}
                          </UiBadge>
                          {inspectData?.synced && <UiBadge variant="dot" tone="info">含 OHLAO 同步块</UiBadge>}
                          {inspectData?.hasBackup && <UiBadge variant="quiet" mono tone="neutral">有 .bak-ohlao 备份</UiBadge>}
                        </div>
                        <span className="mem-row-sub mem-mono" title={inspectData?.path}>
                          {inspectData?.path || ''}
                        </span>
                      </div>

                      <div className="mem-head-acts">
                        {inspectData?.synced && (
                          <div className="mem-subtabs" role="tablist" aria-label="规则内容视图">
                            {(
                              [
                                { id: 'raw', label: '完整原文件' },
                                { id: 'user', label: '仅手写部分' },
                                { id: 'synced', label: '仅同步块' },
                              ] as const
                            ).map((m) => (
                              <button
                                key={m.id}
                                type="button"
                                role="tab"
                                aria-selected={inspectViewMode === m.id}
                                className={`mem-subtab${inspectViewMode === m.id ? ' active' : ''}`}
                                onClick={() => setInspectViewMode(m.id)}
                              >
                                {m.label}
                              </button>
                            ))}
                          </div>
                        )}
                        <UiButton
                          variant="ghost"
                          size="sm"
                          onClick={() => void handleOpenRuleDir(inspectTargetId)}
                        >
                          <FolderOpen size={13} />
                          <span>打开目录</span>
                        </UiButton>
                      </div>
                    </div>

                    <textarea
                      className="mem-textarea mem-textarea-tall"
                      aria-label="客户端原规则文件内容"
                      readOnly={inspectViewMode !== 'raw'}
                      placeholder={
                        inspectData?.exists
                          ? ''
                          : `当前 ${inspectData?.name || inspectTargetId} 尚未创建全局规则文件，可直接在此编写并保存。`
                      }
                      value={inspectDisplayedContent}
                      onChange={(e) => {
                        if (inspectViewMode === 'raw') {
                          setInspectDraft(e.target.value);
                        }
                      }}
                    />

                    <div className="mem-editor-foot">
                      <span className="mem-safe-note">
                        <ShieldCheck size={14} />
                        <span>
                          {inspectViewMode === 'raw'
                            ? `${inspectStats.chars} 字 · ~${inspectStats.tokens} tok · 保存前自动保留 .bak-ohlao 备份`
                            : '当前为只读拆解视图，切回「完整原文件」即可直接编辑保存'}
                        </span>
                      </span>
                      <div className="mem-head-acts">
                        <UiButton
                          variant="outline"
                          size="sm"
                          disabled={!inspectDraft.trim()}
                          onClick={handleImportRuleToPreset}
                        >
                          <Sparkles size={13} />
                          <span>提取为跨端预设</span>
                        </UiButton>
                        <UiButton
                          variant="primary"
                          size="sm"
                          loading={savingTargetRule}
                          disabled={inspectViewMode !== 'raw'}
                          onClick={() => void handleSaveTargetRule()}
                        >
                          {!savingTargetRule && <Save size={13} />}
                          <span>保存原文件</span>
                        </UiButton>
                      </div>
                    </div>
                  </div>
                )}

                {Array.isArray(inspectData?.relatedFiles) && inspectData.relatedFiles.length > 0 && (
                  <div className="mem-card">
                    <div className="mem-section-label">
                      <span>关联规则文件（{inspectData.name}）</span>
                    </div>
                    <div className="ohlao-hairline-list">
                      {inspectData.relatedFiles.map((rf) => (
                        <div key={rf.path} className="mem-target-row">
                          <div className="mem-row-main">
                            <div className="mem-row-top">
                              <span className="mem-row-title">{rf.name}</span>
                              <UiBadge variant="quiet" mono tone="neutral">{fmtBytes(rf.sizeBytes)}</UiBadge>
                            </div>
                            <span className="mem-row-sub mem-mono" title={rf.path}>
                              {rf.path}
                            </span>
                          </div>
                        </div>
                      ))}
                    </div>
                  </div>
                )}
              </>
            ) : (
              <>
                <div className="mem-preset-bar">
                  <div className="mem-preset-pills" role="tablist" aria-label="规则预设">
                    {presets.map((p) => {
                      const active = !isNewDraft && p.id === selectedPresetId;
                      return (
                        <button
                          key={p.id}
                          type="button"
                          role="tab"
                          aria-selected={active}
                          className={`mem-preset-pill${active ? ' active' : ''}`}
                          onClick={() => handleSelectPreset(p)}
                        >
                          <span>{p.name}</span>
                          {p.builtIn && <span className="mem-preset-tag">内置</span>}
                        </button>
                      );
                    })}
                    {isNewDraft && (
                      <button type="button" role="tab" aria-selected className="mem-preset-pill active">
                        <span>{draftName || '未命名预设'}</span>
                        <span className="mem-preset-tag">新建</span>
                      </button>
                    )}
                  </div>
                  {currentPreset && !currentPreset.builtIn && (
                    <UiButton variant="ghost" size="sm" onClick={() => void handleDeletePreset(currentPreset)}>
                      <Trash2 size={13} />
                      <span>删除预设</span>
                    </UiButton>
                  )}
                </div>

                <div className="mem-editor-box">
                  <div className="mem-editor-meta-row">
                    <div className="mem-editor-inputs">
                      <input
                        type="text"
                        className="mem-inline-input"
                        aria-label="预设名称"
                        placeholder="预设名称"
                        value={draftName}
                        onChange={(e) => setDraftName(e.target.value)}
                      />
                      <input
                        type="text"
                        className="mem-inline-input summary"
                        aria-label="预设摘要"
                        placeholder="简短用途说明"
                        value={draftSummary}
                        onChange={(e) => setDraftSummary(e.target.value)}
                      />
                    </div>
                    <span className="mem-token-stat">
                      {editorStats.chars} 字 · ~{editorStats.tokens} tok
                    </span>
                  </div>
                  <textarea
                    className="mem-textarea"
                    aria-label="全局规则 Markdown 内容"
                    placeholder="输入需要跨端同步的全局协作规则（Markdown）…"
                    value={draftContent}
                    onChange={(e) => setDraftContent(e.target.value)}
                  />
                  <div className="mem-editor-foot">
                    <span className="mem-safe-note">
                      <ShieldCheck size={14} />
                      <span>以标记块无损合并，完整保留各端原有手写规则与 .bak-ohlao 备份</span>
                    </span>
                    <UiButton
                      variant="outline"
                      size="sm"
                      loading={savingRule}
                      onClick={() => void handleSavePreset()}
                    >
                      {!savingRule && <Save size={13} />}
                      <span>保存预设</span>
                    </UiButton>
                  </div>
                </div>

                <div className="mem-section-label">
                  <span>同步目标客户端 ({selectedTargetIds.length}/{ruleTargets.length})</span>
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                    <UiButton
                      variant="ghost"
                      size="sm"
                      disabled={syncingRules || selectedTargetIds.length === 0}
                      onClick={() => void handleSyncRules(true)}
                    >
                      移除规则块
                    </UiButton>
                    <UiButton
                      variant="primary"
                      size="sm"
                      loading={syncingRules}
                      disabled={selectedTargetIds.length === 0}
                      onClick={() => void handleSyncRules(false)}
                    >
                      一键同步到所选端
                    </UiButton>
                  </div>
                </div>

                {rulesLoading && ruleTargets.length === 0 ? (
                  <UiSkeleton lines={4} />
                ) : (
                  <div className="ohlao-hairline-list">
                    {ruleTargets.map((t) => {
                      const checked = selectedTargetIds.includes(t.id);
                      return (
                        <div key={t.id} className={`mem-target-row${t.synced ? ' is-active' : ''}`}>
                          <label className="mem-target-check">
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={() =>
                                setSelectedTargetIds((prev) =>
                                  prev.includes(t.id) ? prev.filter((x) => x !== t.id) : [...prev, t.id],
                                )
                              }
                            />
                            <div className="mem-row-main">
                              <div className="mem-row-top">
                                <span className="mem-row-title">{t.name}</span>
                                <UiBadge variant="dot" tone={t.synced ? 'success' : 'neutral'}>
                                  {t.synced ? '已同步' : '未同步'}
                                </UiBadge>
                                {t.hasUserContent && <UiBadge variant="quiet" tone="info">含原有手写规则</UiBadge>}
                              </div>
                              <span className="mem-row-sub mem-mono" title={t.path}>
                                {t.path}
                              </span>
                            </div>
                          </label>
                          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
                            {typeof t.sizeBytes === 'number' && t.sizeBytes > 0 && (
                              <span style={{ fontSize: 12, color: 'var(--ui-muted)', fontVariantNumeric: 'tabular-nums' }}>
                                {fmtBytes(t.sizeBytes)}
                              </span>
                            )}
                            <UiButton
                              variant="ghost"
                              size="sm"
                              onClick={() => {
                                setInspectTargetId(t.id);
                                setRulesSubTab('inspect');
                              }}
                            >
                              查看原文
                            </UiButton>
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

        {/* Section 2: Post-Compact Rehydrate (All 6 Clients across Desktop / IDE / CLI) */}
        {activeSection === 'rehydrate' && (
          <>
            <div className="mem-head">
              <div className="mem-head-left">
                <h2 className="mem-title">压缩后记忆回灌</h2>
                <UiBadge
                  variant="dot"
                  tone={rehydrateActiveCount === 6 ? 'success' : rehydrateActiveCount > 0 ? 'info' : 'neutral'}
                >
                  {rehydrateActiveCount === 6
                    ? '全部 6 端已启用'
                    : rehydrateActiveCount > 0
                      ? `${rehydrateActiveCount}/6 已启用`
                      : '未启用'}
                </UiBadge>
                {rehydrate?.nodeReady === false && <UiBadge variant="dot" tone="warning">需先安装 Node.js</UiBadge>}
              </div>
              <div className="mem-head-acts">
                <UiButton variant="ghost" size="sm" loading={hooksLoading} onClick={() => void loadRehydrate()}>
                  {!hooksLoading && <RefreshCw size={13} />}
                  <span>刷新</span>
                </UiButton>
                <UiButton
                  variant={rehydrateActiveCount === 6 ? 'outline' : 'primary'}
                  size="sm"
                  loading={busyHookTarget === 'all'}
                  onClick={() => void handleToggleRehydrate('all', rehydrateActiveCount < 6)}
                >
                  {rehydrateActiveCount === 6 ? '全部关闭' : '一键全端启用'}
                </UiButton>
              </div>
            </div>

            <div className="mem-anchor-pills">
              <span className="mem-anchor-pill">指令时间线 8–12 条</span>
              <span className="mem-anchor-pill">已编辑文件 + git status</span>
              <span className="mem-anchor-pill">待办防重做锚点 · ≈600 tok</span>
            </div>

            <div className="ohlao-hairline-list">
              {rehydrateItems.map((item) => (
                <div key={item.id} className={`mem-target-row${item.enabled ? ' is-active' : ''}`}>
                  <div className="mem-row-main">
                    <div className="mem-row-top">
                      <span className="mem-row-title">{item.name}</span>
                      <UiBadge variant="dot" tone={item.enabled ? 'success' : 'neutral'}>
                        {item.enabled ? '已启用' : '未启用'}
                      </UiBadge>
                    </div>
                    <span className="mem-row-sub mem-mono" title={item.desc}>
                      {item.desc}
                    </span>
                  </div>
                  <UiButton
                    variant={item.enabled ? 'outline' : 'primary'}
                    size="sm"
                    loading={busyHookTarget === item.id}
                    onClick={() => void handleToggleRehydrate(item.id, !item.enabled)}
                  >
                    {item.enabled ? '关闭' : '启用'}
                  </UiButton>
                </div>
              ))}
            </div>

            <div className="mem-safe-note">
              <ShieldCheck size={14} />
              <span>纯本机只读解析，零联网零明文密钥；桌面端 / IDE / CLI 共享本地规则与钩子，关闭时精准剥离。</span>
            </div>
          </>
        )}

        {/* Section 3: Cross-Client Persistent Memory — Native Per-Client Memories + Shared Graph */}
        {activeSection === 'shared-mcp' && (
          <>
            <div className="mem-head">
              <div className="mem-head-left">
                <h2 className="mem-title">跨端持久记忆</h2>
                <div className="mem-subtabs" role="tablist" aria-label="持久记忆视图切换">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={persistSubTab === 'native'}
                    className={`mem-subtab${persistSubTab === 'native' ? ' active' : ''}`}
                    onClick={() => setPersistSubTab('native')}
                  >
                    <BookMarked size={13} />
                    <span>各端本地记忆 ({totalNativeFiles})</span>
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={persistSubTab === 'graph'}
                    className={`mem-subtab${persistSubTab === 'graph' ? ' active' : ''}`}
                    onClick={() => setPersistSubTab('graph')}
                  >
                    <Database size={13} />
                    <span>跨端共享图谱 ({graphData?.entityCount ?? mcpStatus?.entityCount ?? 0})</span>
                  </button>
                </div>
              </div>
              <div className="mem-head-acts">
                <UiButton variant="outline" size="sm" onClick={() => openPluginSection('mcp')}>
                  <Layers size={13} />
                  <span>在插件中心管理 MCP</span>
                </UiButton>
                <UiButton variant="outline" size="sm" onClick={() => setSection('graph')}>
                  <Network size={13} />
                  <span>图谱视图</span>
                </UiButton>
                <UiButton variant="ghost" size="sm" loading={mcpLoading || nativeLoading} onClick={() => void loadMcpMemory()}>
                  {!(mcpLoading || nativeLoading) && <RefreshCw size={13} />}
                  <span>刷新</span>
                </UiButton>
              </div>
            </div>

            {persistSubTab === 'native' ? (
              <>
                <div className="mem-client-tabs" role="tablist" aria-label="按客户端查看原生持久记忆">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={nativeFilterClient === 'all'}
                    className={`mem-preset-pill${nativeFilterClient === 'all' ? ' active' : ''}`}
                    onClick={() => setNativeFilterClient('all')}
                  >
                    <span>全部端</span>
                    <span className="mem-preset-tag">{totalNativeFiles}</span>
                  </button>
                  {nativeClients.map((cl) => {
                    const cnt = visibleNativeCountByClient[cl.id] ?? 0;
                    return (
                      <button
                        key={cl.id}
                        type="button"
                        role="tab"
                        aria-selected={nativeFilterClient === cl.id}
                        className={`mem-preset-pill${nativeFilterClient === cl.id ? ' active' : ''}`}
                        onClick={() => {
                          setNativeFilterClient(cl.id);
                          const first = visibleNativePool.find((x) => x.clientId === cl.id);
                          if (first) setSelectedNativePath(first.path);
                        }}
                      >
                        <PlatformLogo id={cl.id} size={16} />
                        <span>{cl.name}</span>
                        <span className="mem-preset-tag">{cnt}</span>
                      </button>
                    );
                  })}
                  {summaryNativeCount > 0 && (
                    <button
                      type="button"
                      className={`mem-preset-pill${showSessionSummaries ? ' active' : ''}`}
                      title="Codex 自动生成的按次会话摘要（默认隐藏，避免与核心长期记忆混杂）"
                      onClick={() => setShowSessionSummaries((v) => !v)}
                    >
                      <span>{showSessionSummaries ? '已含会话摘要' : '含会话摘要'}</span>
                      <span className="mem-preset-tag">+{summaryNativeCount}</span>
                    </button>
                  )}
                </div>

                {nativeLoading && nativeItems.length === 0 ? (
                  <UiSkeleton lines={6} />
                ) : filteredNativeItems.length === 0 ? (
                  <UiEmptyState title="当前客户端暂未扫描到本地持久记忆文件">
                    {nativeFilterClient !== 'all' && (
                      <UiButton
                        variant="outline"
                        size="sm"
                        onClick={() => void handleOpenNativeDir({ clientId: nativeFilterClient })}
                      >
                        <FolderOpen size={13} />
                        <span>打开记忆目录</span>
                      </UiButton>
                    )}
                  </UiEmptyState>
                ) : (
                  <div className="mem-native-split">
                    <div className="mem-native-list" role="listbox" aria-label="原生持久记忆文件列表">
                      {filteredNativeItems.map((it) => {
                        const active = selectedNativeItem?.path === it.path;
                        return (
                          <button
                            key={it.path}
                            type="button"
                            role="option"
                            aria-selected={active}
                            className={`mem-native-item${active ? ' active' : ''}`}
                            onClick={() => setSelectedNativePath(it.path)}
                          >
                            <div className="mem-row-top">
                              <span className="mem-row-title">{it.title || it.name}</span>
                              <UiBadge variant="quiet" tone="neutral">{it.clientName}</UiBadge>
                              <UiBadge variant="quiet" tone="info">{NATIVE_KIND_LABEL[it.kind] || it.kind}</UiBadge>
                            </div>
                            {it.excerpt && (
                              <div
                                className="mem-row-sub"
                                style={{ color: 'color-mix(in srgb, var(--ui-text) 82%, var(--ui-muted))' }}
                              >
                                {it.excerpt}
                              </div>
                            )}
                            <div className="mem-row-sub mem-mono" title={it.path}>
                              {it.relPath} · {fmtBytes(it.sizeBytes)}
                              {it.updatedAt ? ` · ${fmtUnixTime(it.updatedAt)}` : ''}
                            </div>
                          </button>
                        );
                      })}
                    </div>

                    <div className="mem-native-preview">
                      {selectedNativeItem ? (
                        <>
                          <div className="mem-editor-meta-row">
                            <div className="mem-row-main">
                              <div className="mem-row-top">
                                <span className="mem-row-title">{selectedNativeItem.name}</span>
                                <UiBadge variant="quiet" tone="neutral">{selectedNativeItem.clientName}</UiBadge>
                                <UiBadge variant="quiet" mono tone="neutral">{fmtBytes(selectedNativeItem.sizeBytes)}</UiBadge>
                              </div>
                              <span className="mem-row-sub mem-mono" title={selectedNativeItem.path}>
                                {selectedNativeItem.path}
                              </span>
                            </div>
                            <div className="mem-head-acts">
                              <UiButton
                                variant="outline"
                                size="sm"
                                onClick={() => handleExcerptNativeToGraph(selectedNativeItem)}
                              >
                                <Sparkles size={13} />
                                <span>摘录进共享图谱</span>
                              </UiButton>
                              <UiButton
                                variant="ghost"
                                size="sm"
                                onClick={() => void handleOpenNativeDir({ path: selectedNativeItem.path })}
                              >
                                <FolderOpen size={13} />
                                <span>打开目录</span>
                              </UiButton>
                            </div>
                          </div>
                          <pre className="mem-native-code">
                            {nativePreviewLoading
                              ? '正在读取文件内容…'
                              : nativePreviewContent || '（空文件）'}
                          </pre>
                          {nativePreviewTruncated && (
                            <div className="mem-editor-foot">
                              <span className="mem-safe-note">
                                文件较大，当前仅预览前 128 KB；点击右上角「打开目录」查看完整文件。
                              </span>
                            </div>
                          )}
                        </>
                      ) : (
                        <div style={{ padding: 24 }}>
                          <UiEmptyState title="在左侧选择任意记忆文件即可预览正文" />
                        </div>
                      )}
                    </div>
                  </div>
                )}
              </>
            ) : (
              <>
                {mcpLoading && !mcpStatus ? (
                  <UiSkeleton lines={5} />
                ) : (
                  <>
                    {mcpEngines.map((eng) => {
                      const isPrimary = eng.id === 'memory';
                      const installedIds = mcpClients.filter((c) => c.installed !== false).map((c) => c.id);
                      const allClientIds = installedIds.length > 0 ? installedIds : mcpClients.map((c) => c.id);
                      const mountedCount = mcpClients.filter((c) => engineClientEnabled(eng, c.id)).length;
                      const allMounted = allClientIds.length > 0 && allClientIds.every((id) => engineClientEnabled(eng, id));
                      const batchBusy = busyMcpKey === `${eng.id}:${allClientIds.join(',')}`;

                      return (
                        <div key={eng.id} className="mem-card">
                          <div className="mem-card-top">
                            <div className="mem-row-main">
                              <div className="mem-row-top">
                                <span className="mem-row-title">{eng.title || eng.name}</span>
                                <UiBadge variant="quiet" tone={isPrimary ? 'accent' : 'neutral'}>
                                  {isPrimary ? '全端共享图谱' : '社区扩展'}
                                </UiBadge>
                                {mountedCount > 0 && (
                                  <UiBadge variant="compound" prefix="已挂" mono tone="success">
                                    {mountedCount} 端
                                  </UiBadge>
                                )}
                              </div>
                              {eng.desc && <span className="mem-row-sub">{eng.desc}</span>}
                            </div>
                            <div className="mem-head-acts">
                              {isPrimary && (
                                <UiButton variant="outline" size="sm" onClick={() => void handleOpenGraphDir()}>
                                  <FolderOpen size={13} />
                                  <span>打开记忆目录</span>
                                </UiButton>
                              )}
                              <UiButton
                                variant={allMounted ? 'outline' : 'primary'}
                                size="sm"
                                loading={batchBusy}
                                onClick={() => void handleToggleMcpMemory(eng.id, allClientIds, !allMounted)}
                              >
                                {allMounted ? '全端关闭' : '全端挂载'}
                              </UiButton>
                            </div>
                          </div>

                          {isPrimary && (
                            <>
                              <div className="mem-stat-strip">
                                <div className="mem-stat-cell">
                                  <span className="mem-stat-lbl">记忆实体</span>
                                  <span className="mem-stat-val">{graphData?.entityCount ?? mcpStatus?.entityCount ?? 0}</span>
                                </div>
                                <div className="mem-stat-cell">
                                  <span className="mem-stat-lbl">关联关系</span>
                                  <span className="mem-stat-val">{graphData?.relationCount ?? mcpStatus?.relationCount ?? 0}</span>
                                </div>
                                <div className="mem-stat-cell">
                                  <span className="mem-stat-lbl">图谱体积</span>
                                  <span className="mem-stat-val">{fmtBytes(graphData?.sizeBytes ?? mcpStatus?.graphSizeBytes)}</span>
                                </div>
                              </div>
                              {mcpStatus?.graphPath && (
                                <div className="mem-row-sub mem-mono" title={mcpStatus.graphPath}>
                                  共享文件：{mcpStatus.graphPath}
                                </div>
                              )}
                            </>
                          )}

                          <div className="mem-client-chips" role="group" aria-label={`${eng.name} 目标客户端`}>
                            {mcpClients.map((c) => {
                              const on = engineClientEnabled(eng, c.id);
                              const chipBusy = busyMcpKey === `${eng.id}:${c.id}`;
                              return (
                                <button
                                  key={c.id}
                                  type="button"
                                  disabled={chipBusy}
                                  className={`mem-client-chip${on ? ' on' : ''}`}
                                  onClick={() => void handleToggleMcpMemory(eng.id, [c.id], !on)}
                                >
                                  {on && <Check size={12} strokeWidth={2.2} />}
                                  <span>{CLIENT_SHORT_LABEL[c.id] || c.name}</span>
                                </button>
                              );
                            })}
                          </div>
                        </div>
                      );
                    })}

                    {/* Interactive Shared Knowledge Graph Entries */}
                    <div className="mem-card">
                      <div className="mem-section-label">
                        <span>共享知识图谱条目 ({graphData?.entities?.length ?? 0})</span>
                        <span className="mem-safe-note">写入后全部已挂载客户端立即可检索</span>
                      </div>

                      <form className="mem-graph-form" onSubmit={handleAddGraphMemory}>
                        <div className="mem-editor-inputs">
                          <input
                            type="text"
                            className="mem-inline-input"
                            placeholder="记忆主题 / 实体名（如：开发偏好）"
                            value={newMemName}
                            onChange={(e) => setNewMemName(e.target.value)}
                          />
                          <select
                            className="mem-inline-input"
                            style={{ minWidth: 110, maxWidth: 140 }}
                            aria-label="记忆类型"
                            value={newMemType}
                            onChange={(e) => setNewMemType(e.target.value)}
                          >
                            <option value="preference">个人偏好</option>
                            <option value="project">项目约定</option>
                            <option value="environment">本机环境</option>
                            <option value="note">长期笔记</option>
                          </select>
                        </div>
                        <textarea
                          className="mem-graph-textarea"
                          placeholder="每行一条长期记忆内容（如：Windows PowerShell 5.1 环境；代码修改后必须运行单测验证）"
                          value={newMemObs}
                          onChange={(e) => setNewMemObs(e.target.value)}
                        />
                        <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                          <UiButton
                            type="submit"
                            variant="primary"
                            size="sm"
                            loading={addingGraphMem}
                            disabled={!newMemName.trim() || !newMemObs.trim()}
                          >
                            <Plus size={13} />
                            <span>写入共享记忆</span>
                          </UiButton>
                        </div>
                      </form>

                      {(graphData?.entities ?? []).length === 0 ? (
                        <div className="mem-safe-note" style={{ padding: '6px 2px' }}>
                          当前共享知识图谱为空：你可以直接在上方写入条目，或切到「各端原生记忆」将已有记忆摘录进来，也可以挂载 Memory MCP 后让 AI 自动记录。
                        </div>
                      ) : (
                        <div className="ohlao-hairline-list">
                          {(graphData?.entities ?? []).map((ent) => (
                            <div key={ent.name} className="mem-target-row">
                              <div className="mem-row-main">
                                <div className="mem-row-top">
                                  <span className="mem-row-title">{ent.name}</span>
                                  <UiBadge variant="quiet" mono tone="neutral">{ent.entityType}</UiBadge>
                                  <UiBadge variant="quiet" mono tone="info">{ent.observations.length} 条</UiBadge>
                                </div>
                                <div className="mem-graph-obs">
                                  {ent.observations.map((obs, idx) => (
                                    <div key={idx} className="mem-graph-obs-line">
                                      • {obs}
                                    </div>
                                  ))}
                                </div>
                              </div>
                              <UiButton
                                variant="ghost"
                                size="sm"
                                style={{ color: 'var(--ui-danger)', flexShrink: 0 }}
                                onClick={() => void handleDeleteGraphMemory(ent.name)}
                              >
                                <Trash2 size={13} />
                              </UiButton>
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  </>
                )}
              </>
            )}
          </>
        )}
    </>
  );

  if (embeddedSection) {
    return <div className="mem-embedded-wrap">{innerSections}</div>;
  }

  return (
    <main
      className="ohlao-inset-pane"
      style={isFullHeightView ? { padding: 0, overflow: 'hidden', display: 'flex', flexDirection: 'column' } : undefined}
      aria-label="记忆与图谱"
    >
      <div
        className="hub-topbar"
        style={isFullHeightView ? { padding: '12px 16px', marginBottom: 0 } : undefined}
      >
        <div className="hub-topbar-title">
          <Brain size={16} strokeWidth={1.9} />
          <span>记忆与图谱</span>
        </div>
        <div className="hub-seg-nav" role="tablist" aria-label="记忆与图谱导航">
          {sidebarItems.map((item) => {
            const active = activeSection === item.id;
            return (
              <button
                key={item.id}
                type="button"
                role="tab"
                aria-selected={active}
                className={`hub-seg-btn${active ? ' active' : ''}`}
                onClick={() => setSection(item.id as MemorySectionId)}
              >
                {item.icon}
                <span>{item.label}</span>
              </button>
            );
          })}
        </div>
        <UiButton
          variant="ghost"
          size="sm"
          title="全端缓存与过期备份清理已统一收口至「设置 → 环境与维护」"
          onClick={() => openSettingsModal('env')}
        >
          <HeartPulse size={13} strokeWidth={1.9} />
          <span>{totalHealthBytes > 0 ? `缓存清理 (${fmtBytes(totalHealthBytes)})` : '环境缓存清理'}</span>
        </UiButton>
      </div>
      {innerSections}
    </main>
  );
}
