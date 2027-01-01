import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { apiGet, apiPost, subscribeEvents } from '@/lib/api';
import { sortPlatformsByTier } from '@/lib/platformOrder';
import type { AppStateResponse, ClientZoneTabId, TopTabId, UpdateCheckResult } from '@/shared/types';
import { useNavigation } from './NavigationProvider';
import { useOverlayFeedback } from './OverlayFeedbackProvider';

export interface AppDataContextValue {
  state: AppStateResponse | null;
  loading: boolean;
  error: string | null;
  refreshState: () => Promise<AppStateResponse | null>;
  selectedPlatform: string;
  selectPlatform: (id: string) => Promise<void>;
  openClientZone: (platformId: string, zoneTab?: ClientZoneTabId) => void;
  platformOrder: string[];
  reorderPlatforms: (nextOrder: string[]) => void;
  resetPlatformOrder: () => void;
  mcpVersion: number;
  bumpMcpVersion: () => void;
  updateInfo: UpdateCheckResult | null;
  checkForUpdate: (opts?: { silent?: boolean }) => Promise<UpdateCheckResult | null>;
}

const STORAGE_PLATFORM_ORDER = 'ohlao_platform_order_v1';
const STORAGE_SELECTED_PLATFORM = 'ohlao_selected_platform_v1';

function readSavedSelectedPlatform(): string {
  try {
    return (localStorage.getItem(STORAGE_SELECTED_PLATFORM) || '').trim();
  } catch {
    return '';
  }
}

function readSavedPlatformOrder(): string[] {
  try {
    const raw = localStorage.getItem(STORAGE_PLATFORM_ORDER);
    if (!raw) return [];
    const arr = JSON.parse(raw);
    if (!Array.isArray(arr)) return [];
    return arr.filter((x): x is string => typeof x === 'string' && x.trim().length > 0);
  } catch {
    return [];
  }
}

const AppDataContext = createContext<AppDataContextValue | null>(null);

export type ShellRuntimeMode = 'main' | 'tray' | 'pet';

export function AppDataProvider({
  children,
  shellMode = 'main',
}: {
  children: React.ReactNode;
  shellMode?: ShellRuntimeMode;
}) {
  const {
    setActiveTab,
    setAgentView,
    setClientZoneTab,
    setAppearanceView,
    toggleSidebarCollapsed,
  } = useNavigation();
  const {
    appendLog,
    pushToast,
    triggerLatestUndo,
    setUpdatePromptOpen,
    setCommandPaletteOpen,
    closeAllPrimaryModals,
    closeTopmostModal,
  } = useOverlayFeedback();

  const [state, setState] = useState<AppStateResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [selectedPlatform, setSelectedPlatform] = useState<string>(readSavedSelectedPlatform);
  const [platformOrder, setPlatformOrderState] = useState<string[]>(readSavedPlatformOrder);
  const [mcpVersion, setMcpVersion] = useState<number>(0);
  const [updateInfo, setUpdateInfo] = useState<UpdateCheckResult | null>(null);

  const initialPlatformPickedRef = useRef(false);
  const lastUpdateCheckAtRef = useRef<number>(0);
  const notifiedUpdateVerRef = useRef<string>('');

  const bumpMcpVersion = useCallback(() => setMcpVersion((v) => v + 1), []);

  const refreshState = useCallback(async (): Promise<AppStateResponse | null> => {
    try {
      const res = await apiGet<AppStateResponse>('/api/state');
      setState(res);
      setError(null);
      const serverOrder = Array.isArray(res.platformOrder) ? res.platformOrder : [];
      const effectiveOrder = serverOrder.length > 0 ? serverOrder : readSavedPlatformOrder();
      if (serverOrder.length > 0) {
        setPlatformOrderState(serverOrder);
        try {
          localStorage.setItem(STORAGE_PLATFORM_ORDER, JSON.stringify(serverOrder));
        } catch {
          // ignore
        }
      }
      setSelectedPlatform((prev) => {
        const plats = res.platforms ?? [];
        if (plats.length === 0) return prev;
        const sorted = sortPlatformsByTier(plats, effectiveOrder);
        if (!initialPlatformPickedRef.current) {
          initialPlatformPickedRef.current = true;
          const saved = prev || readSavedSelectedPlatform();
          if (saved && plats.some((p) => p.id === saved)) return saved;
          return sorted.primary[0]?.id ?? sorted.all[0]?.id ?? prev;
        }
        if (prev && plats.some((p) => p.id === prev)) return prev;
        return sorted.primary[0]?.id ?? sorted.all[0]?.id ?? prev;
      });
      const tauriInvoke = (window as unknown as {
        __TAURI_INTERNALS__?: { invoke?: (cmd: string) => Promise<unknown> };
      }).__TAURI_INTERNALS__?.invoke;
      if (typeof tauriInvoke === 'function') {
        void tauriInvoke('shell_refresh_tray').catch(() => {});
      }
      return res;
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setError(msg);
      appendLog(`状态加载失败：${msg}`, 'err');
      return null;
    } finally {
      setLoading(false);
    }
  }, [appendLog]);

  const selectPlatform = useCallback(async (id: string) => {
    initialPlatformPickedRef.current = true;
    setSelectedPlatform(id);
    try {
      localStorage.setItem(STORAGE_SELECTED_PLATFORM, id);
    } catch {
      // ignore
    }
    try {
      await apiPost('/api/platform/active', { platform: id });
    } catch {
      // non-blocking
    }
  }, []);

  const openClientZone = useCallback(
    (platformId: string, zoneTab?: ClientZoneTabId) => {
      initialPlatformPickedRef.current = true;
      setSelectedPlatform(platformId);
      try {
        localStorage.setItem(STORAGE_SELECTED_PLATFORM, platformId);
      } catch {
        // ignore
      }
      setClientZoneTab(zoneTab ?? 'keys');
      setAgentView('detail');
      setActiveTab('main');
      void apiPost('/api/platform/active', { platform: platformId }).catch(() => {});
    },
    [setActiveTab, setAgentView, setClientZoneTab],
  );

  const reorderPlatforms = useCallback((nextOrder: string[]) => {
    const seen = new Set<string>();
    const clean: string[] = [];
    for (const raw of nextOrder) {
      const id = raw.trim().toLowerCase();
      if (!id || seen.has(id)) continue;
      seen.add(id);
      clean.push(id);
    }
    setPlatformOrderState(clean);
    try {
      localStorage.setItem(STORAGE_PLATFORM_ORDER, JSON.stringify(clean));
    } catch {
      // ignore
    }
    void apiPost('/api/platform/order', { order: clean }).catch(() => {});
  }, []);

  const resetPlatformOrder = useCallback(() => {
    setPlatformOrderState([]);
    try {
      localStorage.removeItem(STORAGE_PLATFORM_ORDER);
    } catch {
      // ignore
    }
    void apiPost('/api/platform/order', { order: [] }).catch(() => {});
  }, []);

  const checkForUpdate = useCallback(
    async (opts?: { silent?: boolean }): Promise<UpdateCheckResult | null> => {
      lastUpdateCheckAtRef.current = Date.now();
      try {
        const raw = await apiGet<UpdateCheckResult>('/api/app/update');
        const avail = Boolean(raw && (raw.updateAvailable || raw.hasUpdate));
        const normalized: UpdateCheckResult = { ...raw, updateAvailable: avail, hasUpdate: avail };
        if (avail) {
          setUpdateInfo(normalized);
          const ver = normalized.latestVersion || '';
          let skippedVer = '';
          try {
            skippedVer = localStorage.getItem('ohlao_skip_update_ver') || '';
          } catch {
            // ignore
          }
          if (!opts?.silent) {
            setUpdatePromptOpen(true);
          } else if (ver && ver !== skippedVer && notifiedUpdateVerRef.current !== ver) {
            notifiedUpdateVerRef.current = ver;
            setUpdatePromptOpen(true);
          }
        } else {
          setUpdateInfo(null);
          if (!opts?.silent && normalized.ok) {
            pushToast({ text: `当前已是最新版本 v${normalized.currentVersion || ''}`, tone: 'default' });
          }
        }
        return normalized;
      } catch (err) {
        if (!opts?.silent) {
          pushToast({
            text: `检查更新失败：${err instanceof Error ? err.message : String(err)}`,
            tone: 'err',
          });
        }
        return null;
      }
    },
    [pushToast, setUpdatePromptOpen],
  );

  useEffect(() => {
    // Pet overlay only renders mascot & uses its own lightweight /api/diy/state + /api/pet/events;
    // skip full /api/state, update polling, and duplicate /api/events SSE entirely.
    if (shellMode === 'pet') {
      setLoading(false);
      return;
    }

    void refreshState();

    // Tray popover refreshes on demand when opened; skip duplicate SSE and update polling.
    if (shellMode === 'tray') {
      const onTrayRefresh = () => {
        void refreshState();
      };
      window.addEventListener('ohlao:refresh-state', onTrayRefresh);
      return () => {
        window.removeEventListener('ohlao:refresh-state', onTrayRefresh);
      };
    }

    void checkForUpdate({ silent: true });

    const intervalId = window.setInterval(() => {
      void checkForUpdate({ silent: true });
    }, 20 * 60 * 1000);

    const onVisibility = () => {
      if (document.visibilityState === 'visible' && Date.now() - lastUpdateCheckAtRef.current > 5 * 60 * 1000) {
        void checkForUpdate({ silent: true });
      }
    };
    const onTrayRefresh = () => {
      void refreshState();
    };
    document.addEventListener('visibilitychange', onVisibility);
    window.addEventListener('ohlao:refresh-state', onTrayRefresh);

    const unsub = subscribeEvents((ev) => {
      if (ev.text) appendLog(ev.text, ev.level ?? 'dim');
      if (ev.done) {
        void refreshState();
        if (ev.text && ev.text.includes('自动同步新版本')) {
          void checkForUpdate({ silent: true });
        }
      }
    });
    return () => {
      window.clearInterval(intervalId);
      document.removeEventListener('visibilitychange', onVisibility);
      window.removeEventListener('ohlao:refresh-state', onTrayRefresh);
      unsub();
    };
  }, [shellMode, refreshState, appendLog, checkForUpdate]);

  useEffect(() => {
    if (shellMode !== 'main') return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      const mod = e.ctrlKey || e.metaKey;
      if (mod && (e.key === '+' || e.key === '-' || e.key === '0')) {
        e.preventDefault();
        return;
      }
      if (mod && !e.shiftKey && !e.altKey) {
        const lower = e.key.toLowerCase();
        if (lower === 'k') {
          e.preventDefault();
          setCommandPaletteOpen((v) => !v);
          return;
        }
        if (lower === 'b') {
          e.preventDefault();
          toggleSidebarCollapsed();
          return;
        }
        const tabMap: Record<string, TopTabId> = {
          '1': 'main',
          '2': 'providers',
          '3': 'usage',
          '4': 'plugins',
          '5': 'memory',
        };
        if (tabMap[e.key]) {
          e.preventDefault();
          closeAllPrimaryModals();
          if (tabMap[e.key] === 'main') setAgentView('home');
          setActiveTab(tabMap[e.key]);
          return;
        }
      }

      const target = e.target as HTMLElement | null;
      const tag = target?.tagName?.toUpperCase() ?? '';
      const inInput = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || Boolean(target?.isContentEditable);

      if (mod && !e.shiftKey && e.key.toLowerCase() === 'z' && !inInput) {
        if (triggerLatestUndo()) {
          e.preventDefault();
          return;
        }
      }
      if (e.altKey && e.key.toLowerCase() === 'r') {
        e.preventDefault();
        void refreshState();
        return;
      }
      if (e.key === 'Escape') {
        if (closeTopmostModal()) {
          e.preventDefault();
        }
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    shellMode,
    toggleSidebarCollapsed, closeAllPrimaryModals, triggerLatestUndo,
    refreshState, closeTopmostModal, setActiveTab, setAgentView, setAppearanceView, setCommandPaletteOpen,
  ]);

  const value = useMemo<AppDataContextValue>(
    () => ({
      state, loading, error, refreshState,
      selectedPlatform, selectPlatform, openClientZone,
      platformOrder, reorderPlatforms, resetPlatformOrder,
      mcpVersion, bumpMcpVersion,
      updateInfo, checkForUpdate,
    }),
    [
      state, loading, error, refreshState,
      selectedPlatform, selectPlatform, openClientZone,
      platformOrder, reorderPlatforms, resetPlatformOrder,
      mcpVersion, bumpMcpVersion,
      updateInfo, checkForUpdate,
    ],
  );

  return <AppDataContext.Provider value={value}>{children}</AppDataContext.Provider>;
}

export function useAppData(): AppDataContextValue {
  const ctx = useContext(AppDataContext);
  if (!ctx) throw new Error('useAppData must be used inside AppDataProvider');
  return ctx;
}
