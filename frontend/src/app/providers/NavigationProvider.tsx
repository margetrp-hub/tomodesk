import React, { createContext, useCallback, useContext, useMemo, useState } from 'react';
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
}

const STORAGE_SIDE_COLLAPSED = 'ohlao_side_collapsed';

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
    case 'themes':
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
  const [activeTab, setActiveTab] = useState<TopTabId>('main');
  const [agentView, setAgentView] = useState<AgentViewMode>('home');
  const [usageSubTab, setUsageSubTab] = useState<UsageSubTab>('insights');
  const [clientZoneTab, setClientZoneTab] = useState<ClientZoneTabId>('keys');
  const [appearanceView, setAppearanceViewState] = useState<AppearanceViewMode>('themes');
  const [diyItem, setDiyItemState] = useState<string>('themes');
  const [memorySection, setMemorySection] = useState<MemorySectionId>('vault');
  const [pluginSection, setPluginSection] = useState<PluginSectionId>('mcp');
  const [guardSubTab, setGuardSubTab] = useState<GuardSubTabId>('guard');
  const [sidebarCollapsed, setSidebarCollapsedState] = useState<boolean>(readSavedSidebarCollapsed);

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
    }),
    [
      activeTab, agentView, openAgentHome, usageSubTab, openUsageTab, clientZoneTab,
      diyItem, setDiyItem, openDiyItem, appearanceView, setAppearanceView,
      memorySection, openMemorySection, pluginSection, openPluginSection,
      guardSubTab,
      sidebarCollapsed, toggleSidebarCollapsed, setSidebarCollapsed,
    ],
  );

  return <NavigationContext.Provider value={value}>{children}</NavigationContext.Provider>;
}

export function useNavigation(): NavigationContextValue {
  const ctx = useContext(NavigationContext);
  if (!ctx) throw new Error('useNavigation must be used inside NavigationProvider');
  return ctx;
}
