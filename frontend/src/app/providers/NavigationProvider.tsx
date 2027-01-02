import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { readJsonPref, writeJsonPref } from '@/lib/uiPrefsSync';
import type {
  AgentViewMode,
  AppearanceViewMode,
  ClientZoneTabId,
  GuardSubTabId,
  MemorySectionId,
  PluginSectionId,
  TopTabId,
  UsageSubTab,
} from '@/shared/types';

export interface NavigationContextValue {
  activeTab: TopTabId;
  setActiveTab: (tab: TopTabId) => void;
  agentView: AgentViewMode;
  setAgentView: (view: AgentViewMode) => void;
  openAgentHome: () => void;
  usageSubTab: UsageSubTab;
  setUsageSubTab: (sub: UsageSubTab) => void;
  openUsageTab: (sub: UsageSubTab) => void;
  clientZoneTab: ClientZoneTabId;
  setClientZoneTab: (tab: ClientZoneTabId) => void;
  diyItem: string;
  setDiyItem: (item: string) => void;
  openDiyItem: (item: string) => void;
  appearanceView: AppearanceViewMode;
  setAppearanceView: (view: AppearanceViewMode) => void;
  memorySection: MemorySectionId;
  setMemorySection: (sec: MemorySectionId) => void;
  openMemorySection: (sec: MemorySectionId) => void;
  pluginSection: PluginSectionId;
  setPluginSection: (sec: PluginSectionId) => void;
  openPluginSection: (sec: PluginSectionId) => void;
  guardSubTab: GuardSubTabId;
  setGuardSubTab: (sub: GuardSubTabId) => void;
  sidebarCollapsed: boolean;
  toggleSidebarCollapsed: () => void;
  setSidebarCollapsed: (collapsed: boolean) => void;
  miniMode: boolean;
  setMiniMode: React.Dispatch<React.SetStateAction<boolean>>;
}

const STORAGE_SIDE_COLLAPSED = 'ohlao_side_collapsed';
const STORAGE_NAV_STATE = 'ohlao_nav_state_v1';

interface SavedNavState {
  activeTab?: TopTabId;
  agentView?: AgentViewMode;
  usageSubTab?: UsageSubTab;
  memorySection?: MemorySectionId;
  pluginSection?: PluginSectionId;
  guardSubTab?: GuardSubTabId;
  appearanceView?: AppearanceViewMode;
  diyItem?: string;
}

const VALID_TOP_TABS = new Set<TopTabId>(['main', 'providers', 'usage', 'plugins', 'memory', 'enhance']);
const VALID_AGENT_VIEWS = new Set<AgentViewMode>(['home', 'detail']);
const VALID_USAGE_SUBS = new Set<UsageSubTab>(['insights', 'audit', 'relay']);
const VALID_MEM_SECS = new Set<MemorySectionId>(['vault', 'rules', 'graph']);
const VALID_PLG_SECS = new Set<PluginSectionId>(['mcp', 'skills']);
const VALID_GUARD_SUBS = new Set<GuardSubTabId>(['guard', 'rules', 'rehydrate']);
const VALID_APP_VIEWS = new Set<AppearanceViewMode>(['themes', 'diy']);

function readSavedNavState(): SavedNavState {
  const raw = readJsonPref<SavedNavState>(STORAGE_NAV_STATE, {});
  return {
    activeTab: raw.activeTab && VALID_TOP_TABS.has(raw.activeTab) ? raw.activeTab : 'main',
    agentView: raw.agentView && VALID_AGENT_VIEWS.has(raw.agentView) ? raw.agentView : 'home',
    usageSubTab: raw.usageSubTab && VALID_USAGE_SUBS.has(raw.usageSubTab) ? raw.usageSubTab : 'insights',
    memorySection: raw.memorySection && VALID_MEM_SECS.has(raw.memorySection) ? raw.memorySection : 'vault',
    pluginSection: raw.pluginSection && VALID_PLG_SECS.has(raw.pluginSection) ? raw.pluginSection : 'mcp',
    guardSubTab: raw.guardSubTab && VALID_GUARD_SUBS.has(raw.guardSubTab) ? raw.guardSubTab : 'guard',
    appearanceView: raw.appearanceView && VALID_APP_VIEWS.has(raw.appearanceView) ? raw.appearanceView : 'themes',
    diyItem: typeof raw.diyItem === 'string' && raw.diyItem ? normalizeAppearanceModule(raw.diyItem) : 'themes',
  };
}

function readSavedSidebarCollapsed(): boolean {
  try {
    return localStorage.getItem(STORAGE_SIDE_COLLAPSED) === '1';
  } catch {
    return false;
  }
}

function normalizeAppearanceModule(raw: string): string {
  switch (raw) {
    case 'mascot': return 'pet';
    case 'palettes': return 'themes';
    case 'splash':
    case 'sounds':
    case 'sound': return 'splash-sound';
    case 'statusline': return 'cli-hud';
    case 'agtheme': return 'ag-sidebar';
    case 'app-theme':
    case 'themes':
    case 'workshop':
    case 'wallpapers':
    case 'pet':
    case 'editor':
    case 'splash-sound':
    case 'ag-sidebar':
    case 'cli-hud':
      return raw;
    default:
      return 'themes';
  }
}

const NavigationContext = createContext<NavigationContextValue | null>(null);

export function NavigationProvider({ children }: { children: React.ReactNode }) {
  const initialNav = useMemo(() => readSavedNavState(), []);
  const [activeTab, setActiveTab] = useState<TopTabId>(initialNav.activeTab ?? 'main');
  const [agentView, setAgentView] = useState<AgentViewMode>(initialNav.agentView ?? 'home');
  const [usageSubTab, setUsageSubTab] = useState<UsageSubTab>(initialNav.usageSubTab ?? 'insights');
  const [clientZoneTab, setClientZoneTab] = useState<ClientZoneTabId>('keys');
  const [appearanceView, setAppearanceViewState] = useState<AppearanceViewMode>(initialNav.appearanceView ?? 'themes');
  const [diyItem, setDiyItemState] = useState<string>(initialNav.diyItem ?? 'themes');
  const [memorySection, setMemorySection] = useState<MemorySectionId>(initialNav.memorySection ?? 'vault');
  const [pluginSection, setPluginSection] = useState<PluginSectionId>(initialNav.pluginSection ?? 'mcp');
  const [guardSubTab, setGuardSubTab] = useState<GuardSubTabId>(initialNav.guardSubTab ?? 'guard');
  const [sidebarCollapsed, setSidebarCollapsedState] = useState<boolean>(readSavedSidebarCollapsed);
  const [miniMode, setMiniMode] = useState<boolean>(() =>
    Boolean((window as unknown as { __OHLAO_WIN_MINI__?: boolean }).__OHLAO_WIN_MINI__),
  );

  useEffect(() => {
    document.documentElement.classList.toggle('ohlao-mini-mode', miniMode);
    return () => {
      document.documentElement.classList.remove('ohlao-mini-mode');
    };
  }, [miniMode]);

  useEffect(() => {
    const onWinMini = (ev: Event) => {
      const detail = (ev as CustomEvent<{ mini?: boolean }>).detail;
      if (typeof detail?.mini === 'boolean') {
        setMiniMode(detail.mini);
      }
    };
    window.addEventListener('ohlao:win-mini', onWinMini);
    return () => {
      window.removeEventListener('ohlao:win-mini', onWinMini);
    };
  }, []);

  useEffect(() => {
    writeJsonPref(STORAGE_NAV_STATE, {
      activeTab,
      agentView,
      usageSubTab,
      memorySection,
      pluginSection,
      guardSubTab,
      appearanceView,
      diyItem,
    });
  }, [activeTab, agentView, usageSubTab, memorySection, pluginSection, guardSubTab, appearanceView, diyItem]);

  const setSidebarCollapsed = useCallback((collapsed: boolean) => {
    setSidebarCollapsedState(collapsed);
    try {
      localStorage.setItem(STORAGE_SIDE_COLLAPSED, collapsed ? '1' : '0');
    } catch {
      // ignore
    }
  }, []);

  const toggleSidebarCollapsed = useCallback(() => {
    setSidebarCollapsedState((prev) => {
      const next = !prev;
      try {
        localStorage.setItem(STORAGE_SIDE_COLLAPSED, next ? '1' : '0');
      } catch {
        // ignore
      }
      return next;
    });
  }, []);

  const openAgentHome = useCallback(() => {
    setAgentView('home');
    setActiveTab('main');
  }, []);

  const openUsageTab = useCallback((sub: UsageSubTab) => {
    setUsageSubTab(sub === 'audit' || sub === 'relay' ? sub : 'insights');
    setActiveTab('usage');
  }, []);

  const openMemorySection = useCallback((sec: MemorySectionId) => {
    if (sec === 'rules') {
      setMemorySection('rules');
      setGuardSubTab('rules');
      setActiveTab('memory');
      return;
    }
    if (sec === 'rehydrate' || sec === 'shared-mcp') {
      setMemorySection('rules');
      setGuardSubTab('rehydrate');
      setActiveTab('memory');
      return;
    }
    setMemorySection(sec);
    setActiveTab('memory');
  }, []);

  const openPluginSection = useCallback((sec: PluginSectionId) => {
    if (sec === 'guard') {
      setMemorySection('rules');
      setGuardSubTab('guard');
      setActiveTab('memory');
      return;
    }
    setPluginSection(sec === 'skills' || sec === 'plugins' ? 'skills' : 'mcp');
    setActiveTab('plugins');
  }, []);

  const setAppearanceView = useCallback((view: AppearanceViewMode) => {
    setAppearanceViewState(view);
    if (view === 'themes') setDiyItemState('themes');
  }, []);

  const setDiyItem = useCallback((item: string) => {
    if (item === 'rehydrate') {
      setMemorySection('rules');
      setGuardSubTab('rehydrate');
      setActiveTab('memory');
      return;
    }
    setDiyItemState(normalizeAppearanceModule(item));
  }, []);

  const openDiyItem = useCallback((item: string) => {
    if (item === 'rehydrate') {
      setMemorySection('rules');
      setGuardSubTab('rehydrate');
      setActiveTab('memory');
      return;
    }
    const next = normalizeAppearanceModule(item);
    setDiyItemState(next);
    setAppearanceViewState(next === 'themes' ? 'themes' : 'diy');
    setActiveTab('enhance');
  }, []);

  const value = useMemo<NavigationContextValue>(
    () => ({
      activeTab, setActiveTab,
      agentView, setAgentView, openAgentHome,
      usageSubTab, setUsageSubTab, openUsageTab,
      clientZoneTab, setClientZoneTab,
      diyItem, setDiyItem, openDiyItem,
      appearanceView, setAppearanceView,
      memorySection, setMemorySection, openMemorySection,
      pluginSection, setPluginSection, openPluginSection,
      guardSubTab, setGuardSubTab,
      sidebarCollapsed, toggleSidebarCollapsed, setSidebarCollapsed,
      miniMode, setMiniMode,
    }),
    [
      activeTab, agentView, openAgentHome, usageSubTab, openUsageTab, clientZoneTab,
      diyItem, setDiyItem, openDiyItem, appearanceView, setAppearanceView,
      memorySection, openMemorySection, pluginSection, openPluginSection,
      guardSubTab,
      sidebarCollapsed, toggleSidebarCollapsed, setSidebarCollapsed,
      miniMode,
    ],
  );

  return <NavigationContext.Provider value={value}>{children}</NavigationContext.Provider>;
}

export function useNavigation(): NavigationContextValue {
  const ctx = useContext(NavigationContext);
  if (!ctx) throw new Error('useNavigation must be used inside NavigationProvider');
  return ctx;
}
