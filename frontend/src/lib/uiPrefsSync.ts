import { apiGet, apiPost } from '@/lib/api';

const PREF_PREFIX = 'ohlao_';
const HYDRATED_EVENT = 'ohlao:ui-prefs-hydrated';

let bridgeInstalled = false;
let suppressPush = false;
const pendingSet = new Map<string, string>();
const pendingDel = new Set<string>();
let flushTimer: number | null = null;

function flushUIPrefs(useKeepalive = false): void {
  if (flushTimer !== null) {
    window.clearTimeout(flushTimer);
    flushTimer = null;
  }
  if (pendingSet.size === 0 && pendingDel.size === 0) return;
  const setObj: Record<string, string> = {};
  pendingSet.forEach((v, k) => {
    setObj[k] = v;
  });
  const delArr = Array.from(pendingDel);
  pendingSet.clear();
  pendingDel.clear();
  void apiPost(
    '/api/ui-prefs',
    { set: setObj, delete: delArr },
    useKeepalive ? { keepalive: true } : undefined,
  ).catch(() => {
    // non-blocking best-effort disk mirror
  });
}

function scheduleFlush(): void {
  if (flushTimer !== null) window.clearTimeout(flushTimer);
  flushTimer = window.setTimeout(() => flushUIPrefs(false), 260);
}

/**
 * Intercepts localStorage mutations for `ohlao_*` keys and mirrors them
 * to `AGHub/ui-prefs.json` via `/api/ui-prefs`, preventing preference resets
 * when port fallback or WebView2 profile cleanup occurs.
 */
export function installUIPrefsDiskBridge(): void {
  if (bridgeInstalled || typeof window === 'undefined') return;
  bridgeInstalled = true;
  try {
    const proto = Storage.prototype;
    const origSet = proto.setItem;
    const origRemove = proto.removeItem;

    proto.setItem = function patchedSetItem(this: Storage, key: string, value: string): void {
      origSet.call(this, key, value);
      if (this === window.localStorage && !suppressPush && key.startsWith(PREF_PREFIX)) {
        pendingDel.delete(key);
        pendingSet.set(key, String(value));
        scheduleFlush();
      }
    };

    proto.removeItem = function patchedRemoveItem(this: Storage, key: string): void {
      origRemove.call(this, key);
      if (this === window.localStorage && !suppressPush && key.startsWith(PREF_PREFIX)) {
        pendingSet.delete(key);
        pendingDel.add(key);
        scheduleFlush();
      }
    };

    window.addEventListener('pagehide', () => flushUIPrefs(true));
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'hidden') flushUIPrefs(true);
    });
  } catch {
    // ignore environments with frozen Storage prototype
  }
}

/**
 * Hydrates `localStorage` from disk-backed `/api/ui-prefs` before React mounts,
 * with a tight timeout budget so first paint stays instant.
 */
export async function hydrateUIPrefsFromDisk(timeoutMs = 380): Promise<void> {
  installUIPrefsDiskBridge();
  if (typeof window === 'undefined') return;
  try {
    const res = await Promise.race([
      apiGet<{ ok?: boolean; prefs?: Record<string, string> }>('/api/ui-prefs'),
      new Promise<null>((resolve) => window.setTimeout(() => resolve(null), timeoutMs)),
    ]);
    if (!res?.ok || !res.prefs) return;
    suppressPush = true;
    try {
      const diskKeys = Object.keys(res.prefs);
      for (const k of diskKeys) {
        if (!k.startsWith(PREF_PREFIX)) continue;
        const val = res.prefs[k];
        if (typeof val === 'string') {
          window.localStorage.setItem(k, val);
        }
      }
      // First-run migration: if disk store was empty, seed it with existing localStorage prefs.
      if (diskKeys.length === 0) {
        const seed: Record<string, string> = {};
        for (let i = 0; i < window.localStorage.length; i += 1) {
          const k = window.localStorage.key(i);
          if (!k || !k.startsWith(PREF_PREFIX)) continue;
          const v = window.localStorage.getItem(k);
          if (typeof v === 'string') seed[k] = v;
        }
        if (Object.keys(seed).length > 0) {
          void apiPost('/api/ui-prefs', { set: seed }).catch(() => {});
        }
      }
    } finally {
      suppressPush = false;
    }
    window.dispatchEvent(new CustomEvent(HYDRATED_EVENT, { detail: res.prefs }));
  } catch {
    // non-blocking
  }
}

export function readJsonPref<T>(key: string, fallback: T): T {
  try {
    const raw = window.localStorage.getItem(key);
    if (!raw) return fallback;
    const parsed = JSON.parse(raw) as T;
    return parsed ?? fallback;
  } catch {
    return fallback;
  }
}

export function writeJsonPref(key: string, value: unknown): void {
  try {
    window.localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // ignore
  }
}
