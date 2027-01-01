import { useCallback, useEffect, useState } from 'react';
import type { PlatformInfo } from '@/shared/types';
import type { SortedPlatformsResult } from './platformOrder';

export interface SidebarAppsPrefs {
  /** Explicitly pinned to the top of the sidebar (always visible). */
  pinned: string[];
  /** Explicitly hidden from the sidebar. */
  hidden: string[];
  /** Uninstalled apps explicitly opted into showing in the sidebar. */
  shown: string[];
}

const STORAGE_KEY = 'ohlao_sidebar_apps_v1';
const CHANGE_EVENT = 'ohlao:sidebar-apps-changed';

const EMPTY_PREFS: SidebarAppsPrefs = {
  pinned: [],
  hidden: [],
  shown: [],
};

function uniqueIds(list: unknown): string[] {
  if (!Array.isArray(list)) return [];
  const seen = new Set<string>();
  const out: string[] = [];
  for (const item of list) {
    const id = typeof item === 'string' ? item.trim().toLowerCase() : '';
    if (id && !seen.has(id)) {
      seen.add(id);
      out.push(id);
    }
  }
  return out;
}

export function readSidebarAppsPrefs(): SidebarAppsPrefs {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return EMPTY_PREFS;
    const parsed = JSON.parse(raw) as Partial<SidebarAppsPrefs>;
    const pinned = uniqueIds(parsed.pinned);
    const pinnedSet = new Set(pinned);
    const hidden = uniqueIds(parsed.hidden).filter((id) => !pinnedSet.has(id));
    const hiddenSet = new Set(hidden);
    const shown = uniqueIds(parsed.shown).filter((id) => !hiddenSet.has(id));
    return { pinned, hidden, shown };
  } catch {
    return EMPTY_PREFS;
  }
}

export function writeSidebarAppsPrefs(next: SidebarAppsPrefs): void {
  const clean: SidebarAppsPrefs = {
    pinned: uniqueIds(next.pinned),
    hidden: uniqueIds(next.hidden),
    shown: uniqueIds(next.shown),
  };
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(clean));
  } catch {
    // ignore quota errors
  }
  window.dispatchEvent(new CustomEvent(CHANGE_EVENT, { detail: clean }));
}

export interface ResolvedSidebarApps {
  visible: PlatformInfo[];
  pinnedIds: Set<string>;
  hiddenIds: Set<string>;
  shownIds: Set<string>;
  hiddenInstalledCount: number;
}

/**
 * Computes which client apps appear in the left rail (and tray quick list):
 *  1. Pinned apps first (preserving pinned priority, then sorted tier order)
 *  2. Visible installed/configured apps (unless hidden) + explicitly shown uninstalled apps
 */
export function resolveSidebarApps(
  sorted: SortedPlatformsResult,
  prefs: SidebarAppsPrefs,
): ResolvedSidebarApps {
  const pinnedIds = new Set(prefs.pinned.map((s) => s.toLowerCase()));
  const hiddenIds = new Set(prefs.hidden.map((s) => s.toLowerCase()));
  const shownIds = new Set(prefs.shown.map((s) => s.toLowerCase()));

  const byId = new Map<string, PlatformInfo>();
  for (const p of sorted.all) {
    byId.set(p.id.toLowerCase(), p);
  }

  const visible: PlatformInfo[] = [];
  const added = new Set<string>();

  // 1. Pinned apps first (follow user's sorted order if dragged, else pin order)
  const pinnedFromSorted = sorted.all.filter((p) => pinnedIds.has(p.id.toLowerCase()));
  for (const p of pinnedFromSorted) {
    const k = p.id.toLowerCase();
    if (!added.has(k)) {
      visible.push(p);
      added.add(k);
    }
  }
  // Fallback for any pinned id not captured above
  for (const pid of prefs.pinned) {
    const p = byId.get(pid);
    if (p && !added.has(pid)) {
      visible.push(p);
      added.add(pid);
    }
  }

  // 2. Installed/configured apps (unless explicitly hidden)
  let hiddenInstalledCount = 0;
  for (const p of sorted.primary) {
    const k = p.id.toLowerCase();
    if (added.has(k)) continue;
    if (hiddenIds.has(k)) {
      hiddenInstalledCount += 1;
      continue;
    }
    visible.push(p);
    added.add(k);
  }

  // 3. Uninstalled apps explicitly opted into showing
  for (const p of sorted.uninstalled) {
    const k = p.id.toLowerCase();
    if (added.has(k)) continue;
    if (shownIds.has(k) && !hiddenIds.has(k)) {
      visible.push(p);
      added.add(k);
    }
  }

  return {
    visible,
    pinnedIds,
    hiddenIds,
    shownIds,
    hiddenInstalledCount,
  };
}

export function isAppVisibleInSidebar(
  plat: Pick<PlatformInfo, 'id' | 'installed' | 'configured'>,
  prefs: SidebarAppsPrefs,
): boolean {
  const k = plat.id.toLowerCase();
  if (prefs.pinned.includes(k)) return true;
  if (prefs.hidden.includes(k)) return false;
  if (plat.installed || plat.configured) return true;
  return prefs.shown.includes(k);
}

export function useSidebarAppsPrefs() {
  const [prefs, setPrefs] = useState<SidebarAppsPrefs>(readSidebarAppsPrefs);

  useEffect(() => {
    const onCustom = (ev: Event) => {
      const detail = (ev as CustomEvent<SidebarAppsPrefs>).detail;
      if (detail) setPrefs(detail);
      else setPrefs(readSidebarAppsPrefs());
    };
    const onStorage = (ev: StorageEvent) => {
      if (ev.key === STORAGE_KEY) setPrefs(readSidebarAppsPrefs());
    };
    window.addEventListener(CHANGE_EVENT, onCustom);
    window.addEventListener('storage', onStorage);
    return () => {
      window.removeEventListener(CHANGE_EVENT, onCustom);
      window.removeEventListener('storage', onStorage);
    };
  }, []);

  const update = useCallback((updater: (prev: SidebarAppsPrefs) => SidebarAppsPrefs) => {
    setPrefs((prev) => {
      const next = updater(prev);
      writeSidebarAppsPrefs(next);
      return next;
    });
  }, []);

  const togglePin = useCallback(
    (id: string) => {
      const k = id.trim().toLowerCase();
      if (!k) return;
      update((prev) => {
        const isPinned = prev.pinned.includes(k);
        if (isPinned) {
          return { ...prev, pinned: prev.pinned.filter((x) => x !== k) };
        }
        return {
          pinned: [...prev.pinned, k],
          hidden: prev.hidden.filter((x) => x !== k),
          shown: prev.shown,
        };
      });
    },
    [update],
  );

  const setAppVisible = useCallback(
    (id: string, visible: boolean, isInstalled: boolean) => {
      const k = id.trim().toLowerCase();
      if (!k) return;
      update((prev) => {
        if (visible) {
          return {
            pinned: prev.pinned,
            hidden: prev.hidden.filter((x) => x !== k),
            shown: isInstalled ? prev.shown : [...prev.shown.filter((x) => x !== k), k],
          };
        }
        return {
          pinned: prev.pinned.filter((x) => x !== k),
          hidden: [...prev.hidden.filter((x) => x !== k), k],
          shown: prev.shown.filter((x) => x !== k),
        };
      });
    },
    [update],
  );

  const resetPrefs = useCallback(() => {
    writeSidebarAppsPrefs(EMPTY_PREFS);
    setPrefs(EMPTY_PREFS);
  }, []);

  return {
    prefs,
    togglePin,
    setAppVisible,
    resetPrefs,
  };
}
