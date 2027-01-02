// Strongly typed HTTP + SSE + Tauri 2 Desktop Shell bridge
import { isTauriShell, shellInvoke } from './tauri';

export function getSessionToken(): string {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="ag-token"]');
  const token = (meta?.content ?? '').trim();
  if (token && token !== '__AG_SESSION_TOKEN__') {
    return token;
  }
  try {
    const q = new URLSearchParams(window.location.search).get('token');
    if (q && q.trim()) return q.trim();
  } catch {
    // ignore
  }
  return '';
}

export function authedUrl(path: string): string {
  const token = getSessionToken();
  if (!token) return path;
  const sep = path.includes('?') ? '&' : '?';
  return `${path}${sep}token=${encodeURIComponent(token)}`;
}

function buildHeaders(extra?: Record<string, string>): HeadersInit {
  const headers: Record<string, string> = { ...extra };
  const token = getSessionToken();
  if (token) {
    headers['X-AG-Token'] = token;
  }
  return headers;
}

export async function apiGet<T = unknown>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(path, {
    method: 'GET',
    cache: 'no-store',
    headers: buildHeaders(),
    signal,
  });
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { ok: res.ok, raw: text };
    }
  }
  if (!res.ok) {
    const errMsg =
      (data && typeof data === 'object' && 'error' in data && typeof (data as { error: unknown }).error === 'string'
        ? (data as { error: string }).error
        : text) || `HTTP ${res.status}`;
    throw new Error(errMsg);
  }
  return data as T;
}

export async function apiPost<T = unknown>(
  path: string,
  body?: unknown,
  options?: { keepalive?: boolean; signal?: AbortSignal },
): Promise<T> {
  const res = await fetch(path, {
    method: 'POST',
    keepalive: options?.keepalive,
    signal: options?.signal,
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
    body: body === undefined ? '{}' : JSON.stringify(body),
  });
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { ok: res.ok, raw: text };
    }
  }
  if (!res.ok) {
    const errMsg =
      (data && typeof data === 'object' && 'error' in data && typeof (data as { error: unknown }).error === 'string'
        ? (data as { error: string }).error
        : text) || `HTTP ${res.status}`;
    throw new Error(errMsg);
  }
  return data as T;
}

export async function apiPut<T = unknown>(path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method: 'PUT',
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
    body: body === undefined ? '{}' : JSON.stringify(body),
  });
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { ok: res.ok, raw: text };
    }
  }
  if (!res.ok) {
    const errMsg =
      (data && typeof data === 'object' && 'error' in data && typeof (data as { error: unknown }).error === 'string'
        ? (data as { error: string }).error
        : text) || `HTTP ${res.status}`;
    throw new Error(errMsg);
  }
  return data as T;
}

/** Download an authed GET endpoint (e.g. doctor report) as a file. */
export async function apiDownload(path: string, filename: string): Promise<void> {
  const res = await fetch(path, { method: 'GET', headers: buildHeaders() });
  if (!res.ok) {
    throw new Error(`HTTP ${res.status}`);
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export interface SseLogEvent {
  text: string;
  level?: 'ok' | 'err' | 'warn' | 'dim' | 'info';
  done?: boolean;
  ok?: boolean;
}

export function subscribeEvents(onEvent: (ev: SseLogEvent) => void): () => void {
  let closed = false;
  let es: EventSource | null = null;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;

  const connect = () => {
    if (closed) return;
    try {
      es = new EventSource(authedUrl('/api/events'));
      es.onmessage = (e) => {
        if (!e.data) return;
        try {
          const parsed = JSON.parse(e.data) as Record<string, unknown>;
          const msg = String(parsed.msg ?? parsed.text ?? parsed.line ?? '').trim();
          const lvl = String(parsed.kind ?? parsed.level ?? 'dim') as SseLogEvent['level'];
          onEvent({
            text: msg,
            level: lvl,
            done: Boolean(parsed.done),
            ok: parsed.ok === undefined ? undefined : Boolean(parsed.ok),
          });
        } catch {
          onEvent({ text: String(e.data), level: 'dim' });
        }
      };
      es.onerror = () => {
        if (es) {
          es.close();
          es = null;
        }
        if (!closed) {
          retryTimer = setTimeout(connect, 3000);
        }
      };
    } catch {
      if (!closed) {
        retryTimer = setTimeout(connect, 4000);
      }
    }
  };

  connect();

  return () => {
    closed = true;
    if (retryTimer) clearTimeout(retryTimer);
    if (es) es.close();
  };
}

// Desktop frameless window controls (native Tauri 2 commands when inside Tauri shell)
export type ResizeEdge = 'n' | 's' | 'w' | 'e' | 'nw' | 'ne' | 'sw' | 'se';

export function windowDrag(): void {
  if (isTauriShell()) {
    void shellInvoke('shell_win_drag').catch(() => {});
    return;
  }
  void apiPost('/api/drag', {}).catch(() => {});
}

export function windowResize(edge: ResizeEdge): void {
  if (isTauriShell()) {
    void shellInvoke('shell_win_resize', { edge }).catch(() => {});
    return;
  }
  void apiPost('/api/resize', { edge }).catch(() => {});
}

export function windowMinimize(): void {
  if (isTauriShell()) {
    void shellInvoke('shell_win_minimize').catch(() => {});
    return;
  }
  void apiPost('/api/minimize', {}).catch(() => {});
}

export async function windowMaximize(): Promise<{ maximized?: boolean }> {
  if (isTauriShell()) {
    try {
      const maximized = await shellInvoke<boolean>('shell_win_toggle_maximize');
      return typeof maximized === 'boolean' ? { maximized } : {};
    } catch {
      return {};
    }
  }
  try {
    return await apiPost<{ maximized?: boolean }>('/api/maximize', {});
  } catch {
    return {};
  }
}

export async function windowToggleMini(): Promise<{ mini?: boolean }> {
  if (isTauriShell()) {
    try {
      const mini = await shellInvoke<boolean>('shell_win_toggle_mini');
      return typeof mini === 'boolean' ? { mini } : {};
    } catch {
      return {};
    }
  }
  return {};
}

export function windowHideTray(os?: string): void {
  if (isTauriShell()) {
    void shellInvoke('shell_win_hide_tray').catch(() => {});
    return;
  }
  if (os === 'windows') {
    void apiPost('/api/hide-tray', {}).catch(() => {});
  } else {
    void apiPost('/api/quit', {}).catch(() => {});
  }
}

export function windowQuit(): void {
  if (isTauriShell()) {
    void shellInvoke('shell_win_quit').catch(() => {});
    return;
  }
  void apiPost('/api/quit', {}).catch(() => {});
}

export function syncWindowTheme(mode: 'light' | 'dark', bgHex: string, borderHex: string): void {
  if (isTauriShell()) {
    void shellInvoke('shell_set_theme_mode', { dark: mode === 'dark' }).catch(() => {});
  }
  void apiPost('/api/window/theme', { mode, bgHex, borderHex }).catch(() => {});
}

export function openExternalUrl(url: string): void {
  const clean = String(url ?? '').trim();
  if (!clean) return;
  void apiPost('/api/open', { u: clean, url: clean }).catch(() => {
    try {
      window.open(clean, '_blank', 'noopener,noreferrer');
    } catch {
      // ignore
    }
  });
}

export function cleanHost(url?: string): string {
  const raw = String(url ?? '').trim();
  if (!raw) return '';
  try {
    return new URL(raw).host;
  } catch {
    return raw.replace(/^https?:\/\//i, '').replace(/\/.*$/, '');
  }
}
