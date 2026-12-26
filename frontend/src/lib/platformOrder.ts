import type { ClientZoneTabId, PlatformInfo } from '@/shared/types';

export interface SortedPlatformsResult {
  primary: PlatformInfo[];
  uninstalled: PlatformInfo[];
  all: PlatformInfo[];
  draggedSet: Set<string>;
}

/**
 * Three-tier deterministic priority sort:
 *   Tier 0: User manually dragged order (platformOrder) — highest priority
 *   Tier 1: Installed / configured tools (active/configured first, then catalog order)
 *   Tier 2: Uninstalled tools (catalog order, folded by default at bottom)
 */
export function sortPlatformsByTier(
  platforms: PlatformInfo[],
  draggedOrder: string[],
): SortedPlatformsResult {
  const orderMap = new Map<string, number>();
  draggedOrder.forEach((id, idx) => {
    const k = id.trim().toLowerCase();
    if (k && !orderMap.has(k)) orderMap.set(k, idx);
  });

  const catalogIdx = new Map<string, number>();
  platforms.forEach((p, i) => catalogIdx.set(p.id, i));

  const primary: PlatformInfo[] = [];
  const uninstalled: PlatformInfo[] = [];

  for (const p of platforms) {
    const k = p.id.toLowerCase();
    if (orderMap.has(k) || p.installed || p.configured) {
      primary.push(p);
    } else {
      uninstalled.push(p);
    }
  }

  primary.sort((a, b) => {
    const ka = a.id.toLowerCase();
    const kb = b.id.toLowerCase();
    const da = orderMap.has(ka) ? orderMap.get(ka)! : Number.POSITIVE_INFINITY;
    const db = orderMap.has(kb) ? orderMap.get(kb)! : Number.POSITIVE_INFINITY;
    if (da !== db) return da - db;

    const ia = a.installed || a.configured ? 0 : 1;
    const ib = b.installed || b.configured ? 0 : 1;
    if (ia !== ib) return ia - ib;

    const ca = a.configured ? 0 : 1;
    const cb = b.configured ? 0 : 1;
    if (ca !== cb) return ca - cb;

    return (catalogIdx.get(a.id) ?? 0) - (catalogIdx.get(b.id) ?? 0);
  });

  uninstalled.sort((a, b) => (catalogIdx.get(a.id) ?? 0) - (catalogIdx.get(b.id) ?? 0));

  return {
    primary,
    uninstalled,
    all: [...primary, ...uninstalled],
    draggedSet: new Set(orderMap.keys()),
  };
}

export interface ClientCapabilities {
  mcpClientId?: string;
  memoryClientId?: string;
  guardClientId?: 'claude' | 'codex' | 'gemini';
  skinTargetId?: string;
  hasOfficialMultiAccount: boolean;
  hasPluginsTab: boolean;
  hasMemoryTab: boolean;
  hasCustomizeTab: boolean;
  hasCodexPets: boolean;
  hasAgPixelPets: boolean;
  hasAgThemeAndSidebar: boolean;
  hasClaudeHudAndBuddy: boolean;
  hasEditorFeel: boolean;
  hasTerminalHud: boolean;
  hasPaletteSync: boolean;
  customizeSummary: string;
}

const MCP_MEMORY_CLIENTS = new Set(['antigravity', 'claude', 'codex', 'gemini', 'cursor', 'opencode']);
const OFFICIAL_ACCOUNTS_CLIENTS = new Set(['antigravity', 'codex', 'claude', 'gemini']);

export function getClientCapabilities(platformId: string): ClientCapabilities {
  const id = platformId.trim().toLowerCase();
  const isMcpMem = MCP_MEMORY_CLIENTS.has(id);
  const guardClientId: 'claude' | 'codex' | 'gemini' | undefined =
    id === 'claude' || id === 'codex' || id === 'gemini' ? id : undefined;

  if (id === 'antigravity') {
    return {
      mcpClientId: 'antigravity',
      memoryClientId: 'antigravity',
      skinTargetId: 'antigravity',
      hasOfficialMultiAccount: true,
      hasPluginsTab: true,
      hasMemoryTab: true,
      hasCustomizeTab: true,
      hasCodexPets: false,
      hasAgPixelPets: true,
      hasAgThemeAndSidebar: true,
      hasClaudeHudAndBuddy: false,
      hasEditorFeel: true,
      hasTerminalHud: false,
      hasPaletteSync: true,
      customizeSummary: '.agtheme 主题 · 输入框像素宠 · 动态侧栏 · 壁纸开屏',
    };
  }

  if (id === 'codex') {
    return {
      mcpClientId: 'codex',
      memoryClientId: 'codex',
      guardClientId: 'codex',
      skinTargetId: 'codex',
      hasOfficialMultiAccount: true,
      hasPluginsTab: true,
      hasMemoryTab: true,
      hasCustomizeTab: true,
      hasCodexPets: true,
      hasAgPixelPets: false,
      hasAgThemeAndSidebar: false,
      hasClaudeHudAndBuddy: false,
      hasEditorFeel: true,
      hasTerminalHud: true,
      hasPaletteSync: true,
      customizeSummary: 'Codex 官方宠物 (~/.codex/pets) · 终端配色与提示音',
    };
  }

  if (id === 'claude') {
    return {
      mcpClientId: 'claude',
      memoryClientId: 'claude',
      guardClientId: 'claude',
      skinTargetId: 'claude',
      hasOfficialMultiAccount: true,
      hasPluginsTab: true,
      hasMemoryTab: true,
      hasCustomizeTab: true,
      hasCodexPets: false,
      hasAgPixelPets: false,
      hasAgThemeAndSidebar: false,
      hasClaudeHudAndBuddy: true,
      hasEditorFeel: true,
      hasTerminalHud: true,
      hasPaletteSync: true,
      customizeSummary: 'Claude 终端状态栏 HUD · /buddy 伴侣 · 完成钩子音效',
    };
  }

  if (id === 'cursor' || id === 'vscode' || id === 'zed' || id === 'roo' || id === 'windsurf') {
    const skinTarget = id === 'roo' ? 'vscode' : id;
    return {
      mcpClientId: isMcpMem ? id : undefined,
      memoryClientId: isMcpMem ? id : undefined,
      skinTargetId: skinTarget,
      hasOfficialMultiAccount: false,
      hasPluginsTab: isMcpMem,
      hasMemoryTab: isMcpMem,
      hasCustomizeTab: true,
      hasCodexPets: false,
      hasAgPixelPets: false,
      hasAgThemeAndSidebar: false,
      hasClaudeHudAndBuddy: false,
      hasEditorFeel: true,
      hasTerminalHud: false,
      hasPaletteSync: true,
      customizeSummary: '编辑器配色主题 · 字体与光标手感',
    };
  }

  if (id === 'gemini' || id === 'opencode' || id === 'qwen' || id === 'codebuddy' || id === 'openclaw' || id === 'pi' || id === 'aider' || id === 'kimi') {
    return {
      mcpClientId: isMcpMem ? id : undefined,
      memoryClientId: isMcpMem ? id : undefined,
      guardClientId,
      skinTargetId: id === 'gemini' || id === 'opencode' ? id : 'terminal',
      hasOfficialMultiAccount: OFFICIAL_ACCOUNTS_CLIENTS.has(id),
      hasPluginsTab: isMcpMem,
      hasMemoryTab: isMcpMem,
      hasCustomizeTab: true,
      hasCodexPets: false,
      hasAgPixelPets: false,
      hasAgThemeAndSidebar: false,
      hasClaudeHudAndBuddy: false,
      hasEditorFeel: false,
      hasTerminalHud: true,
      hasPaletteSync: true,
      customizeSummary: '终端配色 · Shell 提示符与事件提示音',
    };
  }

  return {
    mcpClientId: isMcpMem ? id : undefined,
    memoryClientId: isMcpMem ? id : undefined,
    guardClientId,
    hasOfficialMultiAccount: OFFICIAL_ACCOUNTS_CLIENTS.has(id),
    hasPluginsTab: isMcpMem,
    hasMemoryTab: isMcpMem,
    hasCustomizeTab: false,
    hasCodexPets: false,
    hasAgPixelPets: false,
    hasAgThemeAndSidebar: false,
    hasClaudeHudAndBuddy: false,
    hasEditorFeel: false,
    hasTerminalHud: false,
    hasPaletteSync: false,
    customizeSummary: '',
  };
}

export function getAvailableZoneTabs(caps: ClientCapabilities): Array<{ id: ClientZoneTabId; label: string }> {
  const tabs: Array<{ id: ClientZoneTabId; label: string }> = [
    { id: 'keys', label: '账号与 KEY' },
  ];
  if (caps.hasPluginsTab) tabs.push({ id: 'plugins', label: '插件与护栏' });
  if (caps.hasMemoryTab) tabs.push({ id: 'memory', label: '规则与记忆' });
  if (caps.hasCustomizeTab) tabs.push({ id: 'customize', label: '宠物与装扮' });
  return tabs;
}
