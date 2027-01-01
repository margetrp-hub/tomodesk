import { beforeEach, describe, expect, it } from 'vitest';
import type { PlatformInfo } from '@/shared/types';
import {
  isAppVisibleInSidebar,
  readSidebarAppsPrefs,
  resolveSidebarApps,
  writeSidebarAppsPrefs,
} from '../sidebarApps';

function makePlat(id: string, installed: boolean, configured = false): PlatformInfo {
  return {
    id,
    name: id.toUpperCase(),
    installed,
    configured,
    mode: configured ? 'gateway' : 'official',
  } as PlatformInfo;
}

describe('sidebarApps preferences & resolution', () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it('prioritizes pinned apps, hides explicitly hidden apps, and tracks hiddenInstalledCount', () => {
    const pCodex = makePlat('codex', true, true);
    const pClaude = makePlat('claude', true, false);
    const pCursor = makePlat('cursor', false, false);
    const sorted = {
      primary: [pCodex, pClaude],
      secondary: [],
      uninstalled: [pCursor],
      all: [pCodex, pClaude, pCursor],
      draggedSet: new Set<string>(),
    };

    const res = resolveSidebarApps(sorted, {
      pinned: ['claude'],
      hidden: ['codex'],
      shown: ['cursor'],
    });

    expect(res.visible.map((p) => p.id)).toEqual(['claude', 'cursor']);
    expect(res.hiddenInstalledCount).toBe(1);
    expect(isAppVisibleInSidebar(pClaude, { pinned: ['claude'], hidden: ['codex'], shown: [] })).toBe(true);
    expect(isAppVisibleInSidebar(pCodex, { pinned: ['claude'], hidden: ['codex'], shown: [] })).toBe(false);
  });

  it('deduplicates and sanitizes persisted preferences across reads', () => {
    writeSidebarAppsPrefs({
      pinned: ['Codex', 'codex', ''],
      hidden: ['codex', 'claude'],
      shown: ['claude', 'zed'],
    });

    const loaded = readSidebarAppsPrefs();
    expect(loaded.pinned).toEqual(['codex']);
    // Pinned takes precedence over hidden; hidden takes precedence over shown
    expect(loaded.hidden).toEqual(['claude']);
    expect(loaded.shown).toEqual(['zed']);
  });
});
