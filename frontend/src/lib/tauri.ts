// Tauri shell bridge (stage-2). The core UI runs in three hosts:
// the Tauri Rust shell (system notifications available), the legacy
// WebView2 shell, and a plain browser (preview). Only the Tauri host
// exposes window.__TAURI_INTERNALS__.invoke; everything else must
// degrade gracefully (toast) instead of assuming the shell exists.

interface TauriInternals {
  invoke: (cmd: string, args?: Record<string, unknown>) => Promise<unknown>;
}

function tauriInternals(): TauriInternals | null {
  try {
    const w = window as unknown as { __TAURI_INTERNALS__?: TauriInternals };
    if (w.__TAURI_INTERNALS__ && typeof w.__TAURI_INTERNALS__.invoke === 'function') {
      return w.__TAURI_INTERNALS__;
    }
  } catch {
    // ignore
  }
  return null;
}

export function isTauriShell(): boolean {
  return tauriInternals() !== null;
}

/**
 * Raise a system notification through the shell's shell_notify command.
 * Returns true when the shell accepted it; false outside the shell or
 * on failure, so callers can fall back to an in-app toast.
 */
export async function shellNotify(title: string, body: string): Promise<boolean> {
  const internals = tauriInternals();
  if (!internals) return false;
  try {
    await internals.invoke('shell_notify', { title, body });
    return true;
  } catch {
    return false;
  }
}

export async function shellInvoke<T = unknown>(
  cmd: string,
  args?: Record<string, unknown>,
): Promise<T | null> {
  const internals = tauriInternals();
  if (!internals) return null;
  return (await internals.invoke(cmd, args)) as T;
}

export interface StagedTauriUpdatePayload {
  kind: 'portable' | 'nsis';
  newVersion: string;
  stagingDir: string;
  shellPath?: string;
  corePath?: string;
  installerPath?: string;
}

export async function shellApplyStagedUpdate(payload: StagedTauriUpdatePayload): Promise<void> {
  const internals = tauriInternals();
  if (!internals) {
    throw new Error('当前非 Tauri 桌面壳环境');
  }
  await internals.invoke('shell_apply_staged_update', { payload });
}
