import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { apiGet } from '@/lib/api';
import type { LogLine, McpServerItem } from '@/shared/types';

export interface ToastItem {
  id: number;
  text: string;
  durationMs: number;
  undoLabel?: string;
  onUndo?: () => void | Promise<void>;
  tone?: 'default' | 'ok' | 'warn' | 'err';
}

export interface CcsKeyModalState {
  open: boolean;
  mode: 'add' | 'edit';
  keyId?: string;
  platformId?: string;
  returnToCloudModal?: boolean;
}

export interface CostAuditModalState {
  open: boolean;
  keyId?: string;
  platformId?: string;
}

export interface OfficialModalState {
  open: boolean;
  platformId: string;
  targetAccountId?: string;
  expectedEmail?: string;
  lockPlatform?: boolean;
}

export interface OfficialModalOpenOpts {
  accountId?: string;
  email?: string;
  lockPlatform?: boolean;
}

export interface CloudAccountModalState {
  open: boolean;
  tab: 'local' | 'cloud';
}

export interface SettingsModalState {
  open: boolean;
  tab: 'general' | 'env' | 'ext';
}

export interface SessionReplayItemRef {
  sessionId: string;
  client?: string;
}

export interface SessionReplayModalState {
  open: boolean;
  sessionId?: string;
  client?: string;
  items?: SessionReplayItemRef[];
}

export interface McpModalState {
  open: boolean;
  mode: 'add' | 'edit';
  server?: McpServerItem | null;
}

export interface OverlayFeedbackContextValue {
  logs: LogLine[];
  logDrawerOpen: boolean;
  setLogDrawerOpen: (open: boolean) => void;
  appendLog: (text: string, level?: LogLine['level']) => void;
  clearLogs: () => void;

  toasts: ToastItem[];
  pushToast: (opts: Omit<ToastItem, 'id' | 'durationMs'> & { durationMs?: number }) => number;
  dismissToast: (id: number) => void;
  triggerLatestUndo: () => boolean;

  mcpModal: McpModalState;
  openMcpModal: (opts?: { mode?: 'add' | 'edit'; server?: McpServerItem | null }) => void;
  closeMcpModal: () => void;

  ccsKeyModal: CcsKeyModalState;
  openCcsKeyModal: (opts?: Partial<Omit<CcsKeyModalState, 'open'>>) => void;
  closeCcsKeyModal: () => void;

  costAuditModal: CostAuditModalState;
  openCostAuditModal: (opts?: Partial<Omit<CostAuditModalState, 'open'>>) => void;
  closeCostAuditModal: () => void;

  officialModal: OfficialModalState;
  openOfficialModal: (platformId?: string, opts?: OfficialModalOpenOpts) => void;
  closeOfficialModal: () => void;

  cloudAccountModal: CloudAccountModalState;
  openCloudAccountModal: (tab?: 'local' | 'cloud') => void;
  closeCloudAccountModal: () => void;

  installAppsOpen: boolean;
  setInstallAppsOpen: (open: boolean) => void;

  settingsModal: SettingsModalState;
  openSettingsModal: (tab?: 'general' | 'env' | 'ext') => void;
  closeSettingsModal: () => void;

  commandPaletteOpen: boolean;
  setCommandPaletteOpen: (open: boolean | ((v: boolean) => boolean)) => void;

  sessionReplayModal: SessionReplayModalState;
  openSessionReplayModal: (sessionId: string, client?: string, items?: SessionReplayItemRef[]) => void;
  stepSessionReplayModal: (delta: -1 | 1) => void;
  closeSessionReplayModal: () => void;

  workshopPublishOpen: boolean;
  setWorkshopPublishOpen: (open: boolean) => void;

  updatePromptOpen: boolean;
  setUpdatePromptOpen: (open: boolean) => void;

  localProxyDrawerOpen: boolean;
  setLocalProxyDrawerOpen: (open: boolean) => void;

  closeAllPrimaryModals: () => void;
  closeTopmostModal: () => boolean;
}

function nowTimeStr(): string {
  return new Date().toLocaleTimeString('zh-CN', { hour12: false });
}

const OverlayFeedbackContext = createContext<OverlayFeedbackContextValue | null>(null);

export function OverlayFeedbackProvider({ children }: { children: React.ReactNode }) {
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [logDrawerOpen, setLogDrawerOpen] = useState(false);
  const logSeqRef = useRef(1);

  useEffect(() => {
    let cancelled = false;
    void apiGet<{
      ok?: boolean;
      lines?: Array<{ ts?: string; level?: LogLine['level']; text?: string }>;
    }>('/api/logs/recent')
      .then((res) => {
        if (cancelled || !res?.ok || !Array.isArray(res.lines) || res.lines.length === 0) return;
        const backfilled: LogLine[] = res.lines
          .filter((l) => Boolean(l.text && l.text.trim()))
          .map((l) => ({
            id: logSeqRef.current++,
            ts: l.ts || nowTimeStr(),
            level: l.level || 'dim',
            text: String(l.text ?? '').trim(),
          }));
        if (backfilled.length === 0) return;
        setLogs((prev) => {
          if (prev.length === 0) return backfilled.slice(-200);
          const merged = [...backfilled, ...prev];
          return merged.length > 200 ? merged.slice(merged.length - 200) : merged;
        });
      })
      .catch(() => {
        // non-blocking
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const toastSeqRef = useRef(1);
  const undoMapRef = useRef<Map<number, () => void | Promise<void>>>(new Map());

  const [mcpModal, setMcpModal] = useState<McpModalState>({ open: false, mode: 'add', server: null });
  const [ccsKeyModal, setCcsKeyModal] = useState<CcsKeyModalState>({ open: false, mode: 'add' });
  const [costAuditModal, setCostAuditModal] = useState<CostAuditModalState>({ open: false });
  const [officialModal, setOfficialModal] = useState<OfficialModalState>({ open: false, platformId: 'codex' });
  const [cloudAccountModal, setCloudAccountModal] = useState<CloudAccountModalState>({ open: false, tab: 'cloud' });
  const [installAppsOpen, setInstallAppsOpen] = useState(false);
  const [settingsModal, setSettingsModal] = useState<SettingsModalState>({ open: false, tab: 'general' });
  const [commandPaletteOpen, setCommandPaletteOpen] = useState(false);
  const [sessionReplayModal, setSessionReplayModal] = useState<SessionReplayModalState>({ open: false });
  const [workshopPublishOpen, setWorkshopPublishOpen] = useState(false);
  const [updatePromptOpen, setUpdatePromptOpen] = useState(false);
  const [localProxyDrawerOpen, setLocalProxyDrawerOpen] = useState(false);

  const appendLog = useCallback((text: string, level: LogLine['level'] = 'dim') => {
    const clean = text.trim();
    if (!clean) return;
    setLogs((prev) => {
      const next = [...prev, { id: logSeqRef.current++, ts: nowTimeStr(), text: clean, level }];
      return next.length > 200 ? next.slice(next.length - 200) : next;
    });
  }, []);

  const clearLogs = useCallback(() => setLogs([]), []);

  const dismissToast = useCallback((id: number) => {
    undoMapRef.current.delete(id);
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  const pushToast = useCallback(
    (opts: Omit<ToastItem, 'id' | 'durationMs'> & { durationMs?: number }): number => {
      const id = toastSeqRef.current++;
      const durationMs = opts.durationMs ?? (opts.onUndo ? 5000 : 3200);
      if (opts.onUndo) {
        undoMapRef.current.set(id, opts.onUndo);
      }
      setToasts((prev) => [...prev.slice(-3), { ...opts, id, durationMs }]);
      return id;
    },
    [],
  );

  const triggerLatestUndo = useCallback((): boolean => {
    const entries = Array.from(undoMapRef.current.entries());
    if (!entries.length) return false;
    const [latestId, fn] = entries[entries.length - 1];
    dismissToast(latestId);
    void fn();
    return true;
  }, [dismissToast]);

  const closeAllPrimaryModals = useCallback(() => {
    setCcsKeyModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setCostAuditModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setOfficialModal((prev) => (prev.open ? { open: false, platformId: prev.platformId } : prev));
    setMcpModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setCloudAccountModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setInstallAppsOpen(false);
    setSettingsModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setCommandPaletteOpen(false);
    setSessionReplayModal((prev) => (prev.open ? { ...prev, open: false } : prev));
    setWorkshopPublishOpen(false);
    setLocalProxyDrawerOpen(false);
  }, []);

  const openMcpModal = useCallback(
    (opts?: { mode?: 'add' | 'edit'; server?: McpServerItem | null }) => {
      closeAllPrimaryModals();
      setMcpModal({ open: true, mode: opts?.mode ?? 'add', server: opts?.server ?? null });
    },
    [closeAllPrimaryModals],
  );
  const closeMcpModal = useCallback(() => setMcpModal((prev) => ({ ...prev, open: false })), []);

  const openCcsKeyModal = useCallback(
    (opts?: Partial<Omit<CcsKeyModalState, 'open'>>) => {
      closeAllPrimaryModals();
      setCcsKeyModal({
        open: true,
        mode: opts?.mode ?? 'add',
        keyId: opts?.keyId,
        platformId: opts?.platformId,
        returnToCloudModal: opts?.returnToCloudModal,
      });
    },
    [closeAllPrimaryModals],
  );
  const closeCcsKeyModal = useCallback(() => {
    setCcsKeyModal((prev) => {
      if (prev.returnToCloudModal) {
        setCloudAccountModal({ open: true, tab: 'local' });
      }
      return { ...prev, open: false, returnToCloudModal: false };
    });
  }, []);

  const openCostAuditModal = useCallback(
    (opts?: Partial<Omit<CostAuditModalState, 'open'>>) => {
      closeAllPrimaryModals();
      setCostAuditModal({ open: true, keyId: opts?.keyId, platformId: opts?.platformId });
    },
    [closeAllPrimaryModals],
  );
  const closeCostAuditModal = useCallback(
    () => setCostAuditModal((prev) => ({ ...prev, open: false })),
    [],
  );

  const openOfficialModal = useCallback(
    (platformId?: string, opts?: OfficialModalOpenOpts) => {
      closeAllPrimaryModals();
      setOfficialModal({
        open: true,
        platformId: platformId || 'codex',
        targetAccountId: opts?.accountId,
        expectedEmail: opts?.email,
        lockPlatform: Boolean(opts?.lockPlatform),
      });
    },
    [closeAllPrimaryModals],
  );
  const closeOfficialModal = useCallback(
    () => setOfficialModal((prev) => ({ open: false, platformId: prev.platformId })),
    [],
  );

  const openCloudAccountModal = useCallback(
    (tab: 'local' | 'cloud' = 'cloud') => {
      closeAllPrimaryModals();
      setCloudAccountModal({ open: true, tab });
    },
    [closeAllPrimaryModals],
  );
  const closeCloudAccountModal = useCallback(() => setCloudAccountModal((prev) => ({ ...prev, open: false })), []);

  const openSettingsModal = useCallback(
    (tab: 'general' | 'env' | 'ext' = 'general') => {
      closeAllPrimaryModals();
      setSettingsModal({ open: true, tab });
    },
    [closeAllPrimaryModals],
  );
  const closeSettingsModal = useCallback(() => setSettingsModal((prev) => ({ ...prev, open: false })), []);

  const openSessionReplayModal = useCallback(
    (sessionId: string, client?: string, items?: SessionReplayItemRef[]) => {
      closeAllPrimaryModals();
      setSessionReplayModal({ open: true, sessionId, client, items });
    },
    [closeAllPrimaryModals],
  );
  const stepSessionReplayModal = useCallback((delta: -1 | 1) => {
    setSessionReplayModal((prev) => {
      const list = prev.items;
      if (!prev.open || !list || list.length <= 1) return prev;
      const curIdx = list.findIndex(
        (it) => it.sessionId === prev.sessionId && (!it.client || !prev.client || it.client === prev.client),
      );
      if (curIdx < 0) return prev;
      const nextIdx = curIdx + delta;
      if (nextIdx < 0 || nextIdx >= list.length) return prev;
      const next = list[nextIdx];
      return { ...prev, sessionId: next.sessionId, client: next.client };
    });
  }, []);
  const closeSessionReplayModal = useCallback(() => setSessionReplayModal((prev) => ({ ...prev, open: false })), []);

  const closeTopmostModal = useCallback((): boolean => {
    if (commandPaletteOpen) { setCommandPaletteOpen(false); return true; }
    if (updatePromptOpen) { setUpdatePromptOpen(false); return true; }
    if (mcpModal.open) { closeMcpModal(); return true; }
    if (costAuditModal.open) { closeCostAuditModal(); return true; }
    if (ccsKeyModal.open) { closeCcsKeyModal(); return true; }
    if (officialModal.open) { closeOfficialModal(); return true; }
    if (sessionReplayModal.open) { closeSessionReplayModal(); return true; }
    if (workshopPublishOpen) { setWorkshopPublishOpen(false); return true; }
    if (localProxyDrawerOpen) { setLocalProxyDrawerOpen(false); return true; }
    if (cloudAccountModal.open) { closeCloudAccountModal(); return true; }
    if (installAppsOpen) { setInstallAppsOpen(false); return true; }
    if (settingsModal.open) { closeSettingsModal(); return true; }
    return false;
  }, [
    commandPaletteOpen, updatePromptOpen, mcpModal.open, costAuditModal.open, ccsKeyModal.open,
    officialModal.open, sessionReplayModal.open, workshopPublishOpen, localProxyDrawerOpen,
    cloudAccountModal.open, installAppsOpen, settingsModal.open,
    closeMcpModal, closeCostAuditModal, closeCcsKeyModal, closeOfficialModal,
    closeSessionReplayModal, closeCloudAccountModal, closeSettingsModal,
  ]);

  const value = useMemo<OverlayFeedbackContextValue>(
    () => ({
      logs, logDrawerOpen, setLogDrawerOpen, appendLog, clearLogs,
      toasts, pushToast, dismissToast, triggerLatestUndo,
      mcpModal, openMcpModal, closeMcpModal,
      ccsKeyModal, openCcsKeyModal, closeCcsKeyModal,
      costAuditModal, openCostAuditModal, closeCostAuditModal,
      officialModal, openOfficialModal, closeOfficialModal,
      cloudAccountModal, openCloudAccountModal, closeCloudAccountModal,
      installAppsOpen, setInstallAppsOpen,
      settingsModal, openSettingsModal, closeSettingsModal,
      commandPaletteOpen, setCommandPaletteOpen,
      sessionReplayModal, openSessionReplayModal, stepSessionReplayModal, closeSessionReplayModal,
      workshopPublishOpen, setWorkshopPublishOpen,
      updatePromptOpen, setUpdatePromptOpen,
      localProxyDrawerOpen, setLocalProxyDrawerOpen,
      closeAllPrimaryModals, closeTopmostModal,
    }),
    [
      logs, logDrawerOpen, appendLog, clearLogs,
      toasts, pushToast, dismissToast, triggerLatestUndo,
      mcpModal, openMcpModal, closeMcpModal,
      ccsKeyModal, openCcsKeyModal, closeCcsKeyModal,
      costAuditModal, openCostAuditModal, closeCostAuditModal,
      officialModal, openOfficialModal, closeOfficialModal,
      cloudAccountModal, openCloudAccountModal, closeCloudAccountModal,
      installAppsOpen, settingsModal, openSettingsModal, closeSettingsModal,
      commandPaletteOpen, sessionReplayModal, openSessionReplayModal, stepSessionReplayModal, closeSessionReplayModal,
      workshopPublishOpen, updatePromptOpen, localProxyDrawerOpen, closeAllPrimaryModals, closeTopmostModal,
    ],
  );

  return <OverlayFeedbackContext.Provider value={value}>{children}</OverlayFeedbackContext.Provider>;
}

export function useOverlayFeedback(): OverlayFeedbackContextValue {
  const ctx = useContext(OverlayFeedbackContext);
  if (!ctx) throw new Error('useOverlayFeedback must be used inside OverlayFeedbackProvider');
  return ctx;
}
