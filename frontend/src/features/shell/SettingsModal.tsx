import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Archive,
  ArrowUpCircle,
  Cloud,
  Download,
  FolderOpen,
  Globe,
  HardDrive,
  Keyboard,
  Link2,
  Lock,
  Palette,
  Pin,
  Plus,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Sparkles,
  Trash2,
  Upload,
  Wrench,
  X,
} from 'lucide-react';
import {
  ALL_BUNDLES,
  DEFAULT_FONTS,
  UiAppearancePicker,
  UiBadge,
  UiButton,
  UiCopyButton,
  UiSwitch,
  withThemeTransition,
} from '@ai-design-system/react/core';
import { apiGet, apiPost, cleanHost, openExternalUrl } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  AccountState,
  CockpitOverview,
  CockpitSnapshot,
} from '@/shared/types';
import { DoctorWizardPanel } from './DoctorWizardPanel';
import '@/shared/styles/ModalsCommon.css';

type SettingsSectionId = 'appearance' | 'providers' | 'maintenance';

interface ProbeNode {
  url: string;
  ok: boolean;
  ms: number;
  err?: string;
}

interface DoctorEnvConflict {
  var: string;
  valueMask: string;
  affects: string;
  severity: string;
  advice: string;
  canFixWin?: boolean;
}

interface DoctorApiReport {
  timestamp?: string;
  score: number;
  summaryOk: boolean;
  activeEndpoint?: string;
  envConflicts?: DoctorEnvConflict[];
  proxyWarnings?: string[];
  nodes?: ProbeNode[];
}

interface TidyWorkspaceItem {
  path: string;
  isDefault?: boolean;
  isPrimary?: boolean;
  exists: boolean;
}

interface TidyHealthClient {
  id: string;
  name: string;
  fileCount: number;
  sizeBytes: number;
}

interface TidyScanResp {
  ok: boolean;
  workspace?: TidyWorkspaceItem;
  workspaces?: TidyWorkspaceItem[];
  extraSessionDirs?: string[];
  clientHealth?: {
    totalFiles: number;
    totalBytes: number;
    clients?: TidyHealthClient[];
  };
  summary?: {
    installedCount: number;
    configuredCount: number;
    unalignedCount: number;
    reclaimableBytes: number;
    installerCacheFiles: number;
    expiredStashCount: number;
    clientHealthFiles?: number;
    clientHealthBytes?: number;
    workspaceCount?: number;
    envConflictCount: number;
  };
}

interface AppUpdateResp {
  ok?: boolean;
  currentVersion?: string;
  latestVersion?: string;
  updateAvailable?: boolean;
  hasUpdate?: boolean;
  canSelfUpgrade?: boolean;
  changelog?: string[] | string;
  releaseUrl?: string;
  error?: string;
}

interface DoctorHealIssue {
  id: string;
  category: string;
  severity: string;
  title: string;
  target: string;
  detail: string;
  actionDesc: string;
  reversible?: boolean;
}

interface DoctorHealPreviewResp {
  ok: boolean;
  count: number;
  healthy: boolean;
  issues?: DoctorHealIssue[];
  latestUndo?: string;
}

interface ProfileExportResp {
  ok: boolean;
  json?: string;
  shareUri?: string;
  error?: string;
}

function formatBytes(n?: number): string {
  const bytes = Number(n ?? 0);
  if (!bytes || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function formatSnapTime(v?: string | number): string {
  if (!v) return '';
  if (typeof v === 'number') {
    return new Date(v).toLocaleString('zh-CN', { hour12: false });
  }
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? String(v) : d.toLocaleString('zh-CN', { hour12: false });
}

export function SettingsModal() {
  const {
    state,
    refreshState,
    settingsModal,
    closeSettingsModal,
    openCloudAccountModal,
    appearance,
    resolvedMode,
    setAppearance,
    applyAppearanceBundle,
    resetAppearance,
    liveSkinTheme,
    applyLiveSkinTheme,
    setActiveTab,
    openUsageTab,
    updateInfo,
    checkForUpdate,
    pushToast,
    appendLog,
  } = useApp();

  const [section, setSection] = useState<SettingsSectionId>('appearance');
  const deepLinkScheme = state?.brand?.deepLinkScheme || 'tomodesk';

  // Providers & Nodes
  const [newSiteUrl, setNewSiteUrl] = useState('');
  const [siteBusy, setSiteBusy] = useState(false);
  const [siteErr, setSiteErr] = useState('');
  const [probing, setProbing] = useState(false);
  const [probeResults, setProbeResults] = useState<Record<string, ProbeNode>>({});
  const [workshopUrlInput, setWorkshopUrlInput] = useState('');
  const [workshopUrlBusy, setWorkshopUrlBusy] = useState(false);
  const [sponsorBusy, setSponsorBusy] = useState(false);

  // Cloud Account summary
  const [cloudState, setCloudState] = useState<AccountState | null>(null);
  const [cloudLoading, setCloudLoading] = useState(false);

  // Maintenance: Doctor, Tidy, Snapshots, Hotkey, Update, Reset
  const [doctor, setDoctor] = useState<DoctorApiReport | null>(null);
  const [doctorBusy, setDoctorBusy] = useState(false);
  const [tidy, setTidy] = useState<TidyScanResp | null>(null);
  const [tidyBusy, setTidyBusy] = useState(false);
  const [newWorkspaceDir, setNewWorkspaceDir] = useState('');
  const [selectedTidyClients, setSelectedTidyClients] = useState<string[]>([]);
  const [newSessionDir, setNewSessionDir] = useState('');
  const [sessionDirBusy, setSessionDirBusy] = useState(false);
  const [snapshots, setSnapshots] = useState<CockpitSnapshot[]>([]);
  const [snapNote, setSnapNote] = useState('');
  const [snapBusy, setSnapBusy] = useState(false);
  const [hotkey, setHotkey] = useState<{ enabled: boolean; combo: string; supported?: boolean }>({
    enabled: false,
    combo: 'Ctrl+Shift+O',
    supported: true,
  });
  const [hotkeyBusy, setHotkeyBusy] = useState(false);
  const [updateCheck, setUpdateCheck] = useState<AppUpdateResp | null>(null);
  const [updateBusy, setUpdateBusy] = useState(false);
  const [upgrading, setUpgrading] = useState(false);
  const [resetBusy, setResetBusy] = useState(false);

  // Self-heal, zero-secret profile share, protocol & shortcut
  const [healPreview, setHealPreview] = useState<DoctorHealPreviewResp | null>(null);
  const [healBusy, setHealBusy] = useState(false);
  const [profileExport, setProfileExport] = useState<ProfileExportResp | null>(null);
  const [profileInput, setProfileInput] = useState('');
  const [profileBusy, setProfileBusy] = useState(false);
  const [protocolBusy, setProtocolBusy] = useState(false);
  const [shortcutBusy, setShortcutBusy] = useState(false);

  useEffect(() => {
    if (!settingsModal.open) return;
    if (settingsModal.tab === 'env') setSection('maintenance');
    else if (settingsModal.tab === 'ext') setSection('providers');
    else setSection('appearance');
  }, [settingsModal.open, settingsModal.tab]);

  const loadCloudSummary = useCallback(async () => {
    setCloudLoading(true);
    try {
      const res = await apiGet<AccountState>('/api/account/state');
      setCloudState(res);
    } catch {
      setCloudState(null);
    } finally {
      setCloudLoading(false);
    }
  }, []);

  const loadMaintenance = useCallback(async () => {
    const [ov, td] = await Promise.allSettled([
      apiGet<CockpitOverview>('/api/cockpit/overview?skipBilling=1'),
      apiGet<TidyScanResp>('/api/tidy/scan'),
    ]);
    if (ov.status === 'fulfilled' && ov.value) {
      setSnapshots(ov.value.snapshots ?? []);
      if (ov.value.hotkey) {
        setHotkey({
          enabled: Boolean(ov.value.hotkey.enabled),
          combo: ov.value.hotkey.combo || 'Ctrl+Shift+O',
          supported: true,
        });
      }
    }
    if (td.status === 'fulfilled' && td.value) {
      setTidy(td.value);
    }
  }, []);

  useEffect(() => {
    if (!settingsModal.open) return;
    setWorkshopUrlInput(state?.customWorkshopUrl || '');
    if (section === 'providers') {
      void loadCloudSummary();
    } else if (section === 'maintenance') {
      void loadMaintenance();
    }
  }, [settingsModal.open, section, state?.customWorkshopUrl, loadCloudSummary, loadMaintenance]);

  const officialSites = useMemo(() => state?.officialSites ?? [], [state?.officialSites]);
  const customSites = useMemo(() => state?.customSites ?? [], [state?.customSites]);
  const endpoints = useMemo(() => state?.endpoints ?? [], [state?.endpoints]);

  if (!settingsModal.open) return null;

  const handleResetAppearance = () => {
    const prevAppearance = { ...appearance };
    const prevLiveSkin = liveSkinTheme;
    withThemeTransition(() => {
      resetAppearance();
    });
    pushToast({
      text: '已恢复默认外观设置',
      tone: 'ok',
      undoLabel: '撤销',
      onUndo: () => {
        withThemeTransition(() => {
          setAppearance(prevAppearance);
          if (prevLiveSkin) applyLiveSkinTheme(prevLiveSkin);
        });
      },
    });
  };

  const handleSaveWorkshopUrl = async (urlOverride?: string) => {
    const val = (urlOverride !== undefined ? urlOverride : workshopUrlInput).trim();
    setWorkshopUrlBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; workshopUrl?: string; error?: string }>('/api/settings/workshop-url', {
        url: val,
      });
      if (!res.ok) throw new Error(res.error || '保存工坊源失败');
      setWorkshopUrlInput(val);
      await refreshState();
      pushToast({
        text: val ? `已切换创意工坊源：${cleanHost(val)}` : '已恢复默认官方创意工坊源',
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setWorkshopUrlBusy(false);
    }
  };

  const handleToggleSponsorHidden = async (hide: boolean) => {
    setSponsorBusy(true);
    try {
      await apiPost('/api/settings/sponsor', { hide });
      await refreshState();
      pushToast({ text: hide ? '已隐藏 Sponsor 推荐项（随时可恢复）' : '已恢复 Sponsor 推荐项', tone: 'default' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setSponsorBusy(false);
    }
  };

  const handleAddCustomSite = async (e: React.FormEvent) => {
    e.preventDefault();
    const url = newSiteUrl.trim();
    if (!url) return;
    setSiteErr('');
    setSiteBusy(true);
    try {
      await apiPost('/api/sites/custom', { action: 'add', url, pin: false });
      setNewSiteUrl('');
      await refreshState();
      pushToast({ text: `已添加站点 ${cleanHost(url)}`, tone: 'ok' });
    } catch (err) {
      setSiteErr(err instanceof Error ? err.message : String(err));
    } finally {
      setSiteBusy(false);
    }
  };

  const handleUseSite = async (url: string) => {
    setSiteBusy(true);
    setSiteErr('');
    try {
      await apiPost('/api/sites/custom', { action: 'use', url, pin: false });
      await refreshState();
      pushToast({ text: `已切换至 ${cleanHost(url)}`, tone: 'ok' });
    } catch (err) {
      setSiteErr(err instanceof Error ? err.message : String(err));
    } finally {
      setSiteBusy(false);
    }
  };

  const handleRemoveCustomSite = async (url: string) => {
    setSiteBusy(true);
    setSiteErr('');
    try {
      await apiPost('/api/sites/custom', { action: 'remove', url });
      await refreshState();
      pushToast({
        text: `已移除自定义站点 ${cleanHost(url)}`,
        tone: 'warn',
        undoLabel: '撤销',
        onUndo: async () => {
          await apiPost('/api/sites/custom', { action: 'add', url, pin: false });
          await refreshState();
        },
      });
    } catch (err) {
      setSiteErr(err instanceof Error ? err.message : String(err));
    } finally {
      setSiteBusy(false);
    }
  };

  const handleProbeNodes = async () => {
    setProbing(true);
    try {
      const res = await apiPost<{ endpoints?: ProbeNode[] }>('/api/probe', {});
      const map: Record<string, ProbeNode> = {};
      for (const n of res.endpoints ?? []) {
        map[n.url] = n;
      }
      setProbeResults(map);
      await refreshState();
      pushToast({ text: '线路测速完成', tone: 'ok' });
    } catch (err) {
      pushToast({ text: `测速失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setProbing(false);
    }
  };

  const handlePinNode = async (url: string) => {
    try {
      await apiPost('/api/pin', { url, kind: 'endpoint' });
      await refreshState();
      pushToast({ text: url ? `已固定线路 ${cleanHost(url)}` : '已恢复自动优选线路', tone: 'ok' });
    } catch (err) {
      pushToast({ text: `固定线路失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleRunDoctor = async () => {
    setDoctorBusy(true);
    try {
      const rep = await apiGet<DoctorApiReport>('/api/doctor');
      setDoctor(rep);
      pushToast({ text: `体检完成 · 健康分 ${rep.score}`, tone: rep.summaryOk ? 'ok' : 'warn' });
    } catch (err) {
      pushToast({ text: `体检失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setDoctorBusy(false);
    }
  };

  const handleFixEnvConflicts = async (vars: string[]) => {
    if (!vars.length) return;
    setDoctorBusy(true);
    try {
      await apiPost('/api/doctor/fix-env', { vars });
      await handleRunDoctor();
      pushToast({ text: `已清理 ${vars.length} 项环境变量冲突`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: `清理失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setDoctorBusy(false);
    }
  };

  const handleTidyApply = async (alignByGroup = false) => {
    setTidyBusy(true);
    try {
      const res = await apiPost<{ ok: boolean; reclaimedBytes?: number; actions?: string[]; errors?: string[] }>('/api/tidy/apply', {
        initWorkspace: true,
        unifyKeys: false,
        alignByGroup,
        cleanInstallerCache: true,
        pruneExpiredStashes: true,
        cleanClientHealth: true,
        ...(selectedTidyClients.length > 0 ? { cleanHealthClients: selectedTidyClients } : {}),
      });
      await loadMaintenance();
      pushToast({
        text: `整理完成，已释放 ${formatBytes(res.reclaimedBytes)}`,
        tone: res.ok ? 'ok' : 'warn',
      });
    } catch (err) {
      pushToast({ text: `整理失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setTidyBusy(false);
    }
  };

  const handleOpenWorkspace = async (targetPath?: string) => {
    try {
      await apiPost('/api/tidy/workspace', {
        action: 'open',
        ...(targetPath ? { path: targetPath } : {}),
        openFolder: true,
        initSubdirs: true,
      });
    } catch (err) {
      pushToast({ text: `打开目录失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleAddWorkspace = async (e: React.FormEvent) => {
    e.preventDefault();
    const p = newWorkspaceDir.trim();
    if (!p) return;
    setTidyBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/tidy/workspace', {
        action: 'add',
        path: p,
        initSubdirs: true,
      });
      if (res && res.ok === false) throw new Error(res.error || '添加工作目录失败');
      setNewWorkspaceDir('');
      await loadMaintenance();
      pushToast({ text: '已添加并初始化工作目录', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setTidyBusy(false);
    }
  };

  const handleWorkspaceAction = async (action: 'remove' | 'setPrimary', path: string) => {
    setTidyBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/tidy/workspace', { action, path });
      if (res && res.ok === false) throw new Error(res.error || '操作失败');
      await loadMaintenance();
      if (action === 'remove') {
        pushToast({
          text: '已移除工作目录',
          tone: 'warn',
          undoLabel: '撤销',
          onUndo: async () => {
            await apiPost('/api/tidy/workspace', { action: 'add', path, initSubdirs: false });
            await loadMaintenance();
          },
        });
      } else {
        pushToast({ text: '已设为主工作目录', tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setTidyBusy(false);
    }
  };

  const handleAddSessionDir = async (e: React.FormEvent) => {
    e.preventDefault();
    const p = newSessionDir.trim();
    if (!p) return;
    setSessionDirBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/insights/sources', { action: 'add', path: p });
      if (res && res.ok === false) throw new Error(res.error || '添加会话扫描目录失败');
      setNewSessionDir('');
      await loadMaintenance();
      pushToast({ text: '已添加本地会话扫描目录', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setSessionDirBusy(false);
    }
  };

  const handleRemoveSessionDir = async (path: string) => {
    setSessionDirBusy(true);
    try {
      await apiPost('/api/insights/sources', { action: 'remove', path });
      await loadMaintenance();
      pushToast({
        text: '已移除本地会话扫描目录',
        tone: 'warn',
        undoLabel: '撤销',
        onUndo: async () => {
          await apiPost('/api/insights/sources', { action: 'add', path });
          await loadMaintenance();
        },
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setSessionDirBusy(false);
    }
  };

  const handleCreateSnapshot = async () => {
    setSnapBusy(true);
    try {
      const res = await apiPost<{ snapshots?: CockpitSnapshot[] }>('/api/cockpit/snapshot/create', {
        note: snapNote.trim() || '手动配置快照',
      });
      setSnapNote('');
      if (res.snapshots) setSnapshots(res.snapshots);
      pushToast({ text: '已保存配置快照', tone: 'ok' });
    } catch (err) {
      pushToast({ text: `创建快照失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setSnapBusy(false);
    }
  };

  const handleRestoreSnapshot = async (snap: CockpitSnapshot) => {
    setSnapBusy(true);
    try {
      const res = await apiPost<{ restoredCount?: number; snapshots?: CockpitSnapshot[] }>(
        '/api/cockpit/snapshot/restore',
        { id: snap.id },
      );
      if (res.snapshots) setSnapshots(res.snapshots);
      await refreshState();
      pushToast({ text: `已恢复 ${res.restoredCount ?? 0} 项配置文件`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: `恢复失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setSnapBusy(false);
    }
  };

  const handleDeleteSnapshot = async (snap: CockpitSnapshot) => {
    setSnapBusy(true);
    try {
      const res = await apiPost<{ undoId?: string; snapshots?: CockpitSnapshot[] }>(
        '/api/cockpit/snapshot/delete',
        { id: snap.id },
      );
      if (res.snapshots) setSnapshots(res.snapshots);
      const undoId = res.undoId;
      pushToast({
        text: `已删除快照「${snap.note || snap.label || snap.id}」`,
        tone: 'warn',
        undoLabel: undoId ? '撤销' : undefined,
        onUndo: undoId
          ? async () => {
              const u = await apiPost<{ snapshots?: CockpitSnapshot[] }>('/api/cockpit/snapshot/undo', {
                undoId,
              });
              if (u.snapshots) setSnapshots(u.snapshots);
            }
          : undefined,
      });
    } catch (err) {
      pushToast({ text: `删除失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setSnapBusy(false);
    }
  };

  const handleToggleHotkey = async (next: boolean) => {
    setHotkeyBusy(true);
    setHotkey((prev) => ({ ...prev, enabled: next }));
    try {
      const res = await apiPost<{ enabled?: boolean; combo?: string }>('/api/hotkey', { enabled: next });
      setHotkey((prev) => ({
        ...prev,
        enabled: res.enabled ?? next,
        combo: res.combo || prev.combo,
      }));
      pushToast({ text: next ? '已启用全局唤起热键' : '已关闭全局唤起热键', tone: 'ok' });
    } catch (err) {
      setHotkey((prev) => ({ ...prev, enabled: !next }));
      pushToast({ text: `热键设置失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setHotkeyBusy(false);
    }
  };

  const handleCheckUpdate = async () => {
    setUpdateBusy(true);
    try {
      const res = await checkForUpdate({ silent: false });
      if (res) setUpdateCheck(res);
    } finally {
      setUpdateBusy(false);
    }
  };

  const handleUpgrade = async () => {
    setUpgrading(true);
    try {
      const res = await apiPost<{ ok?: boolean; message?: string; error?: string }>('/api/app/upgrade', {});
      if (res.ok) {
        pushToast({ text: res.message || '升级包已就绪，即将重启', tone: 'ok' });
      } else {
        pushToast({ text: res.error || '未能完成自动升级', tone: 'warn' });
      }
    } catch (err) {
      pushToast({ text: `升级失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setUpgrading(false);
    }
  };

  const handleFactoryReset = async () => {
    setResetBusy(true);
    try {
      await apiPost('/api/reset', {});
      appendLog('已触发无损还原出厂设置', 'warn');
      await refreshState();
      pushToast({ text: '已执行无损还原，历史备份文件完整保留', tone: 'ok' });
    } catch (err) {
      pushToast({ text: `还原失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setResetBusy(false);
    }
  };

  const handleHealPreview = async () => {
    setHealBusy(true);
    try {
      const res = await apiGet<DoctorHealPreviewResp>('/api/doctor/heal/preview');
      setHealPreview(res);
      pushToast({
        text: res.healthy ? '未发现需要自愈的环境异常' : `检测到 ${res.count} 项可自愈异常`,
        tone: res.healthy ? 'ok' : 'warn',
      });
    } catch (err) {
      pushToast({ text: `自愈扫描失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setHealBusy(false);
    }
  };

  const handleHealApply = async () => {
    setHealBusy(true);
    try {
      const res = await apiPost<{
        ok?: boolean;
        fixedCount?: number;
        undoToken?: string;
        remaining?: DoctorHealIssue[];
        error?: string;
      }>('/api/doctor/heal/apply', {});
      const rem = res.remaining ?? [];
      setHealPreview({
        ok: true,
        count: rem.length,
        healthy: rem.length === 0,
        issues: rem,
        latestUndo: res.undoToken,
      });
      await refreshState();
      const undoTok = res.undoToken;
      pushToast({
        text: `已完成 ${res.fixedCount ?? 0} 项自动修复`,
        tone: 'ok',
        undoLabel: undoTok ? '撤销' : undefined,
        onUndo: undoTok
          ? async () => {
              await apiPost('/api/doctor/heal/undo', { undoToken: undoTok });
              const next = await apiGet<DoctorHealPreviewResp>('/api/doctor/heal/preview');
              setHealPreview(next);
              await refreshState();
              pushToast({ text: '已撤销自愈修复并还原原状态', tone: 'default' });
            }
          : undefined,
      });
    } catch (err) {
      pushToast({ text: `执行自愈失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setHealBusy(false);
    }
  };

  const handleProfileExport = async () => {
    setProfileBusy(true);
    try {
      const res = await apiGet<ProfileExportResp>('/api/profile/export');
      if (!res.ok) {
        pushToast({ text: res.error || '导出失败', tone: 'err' });
        return;
      }
      setProfileExport(res);
      if (res.json) {
        const blob = new Blob([res.json], { type: 'application/json;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = `ohlao-profile-${new Date().toISOString().slice(0, 10)}.json`;
        a.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      }
      pushToast({ text: '已导出零密钥跨机配置快照', tone: 'ok' });
    } catch (err) {
      pushToast({ text: `导出失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setProfileBusy(false);
    }
  };

  const handleProfileImport = async () => {
    const raw = profileInput.trim();
    if (!raw) return;
    setProfileBusy(true);
    try {
      const payload = /^[a-z][a-z0-9+.-]*:\/\//i.test(raw) && !raw.startsWith('https://')
        ? { uri: raw }
        : raw.startsWith('https://')
          ? { url: raw }
          : JSON.parse(raw);
      const res = await apiPost<{
        ok?: boolean;
        profileName?: string;
        undoToken?: string;
        error?: string;
      }>('/api/profile/import', payload);
      if (!res.ok) {
        pushToast({ text: res.error || '导入配置快照失败', tone: 'err' });
        return;
      }
      setProfileInput('');
      await refreshState();
      const undoTok = res.undoToken;
      pushToast({
        text: `已导入跨机配置「${res.profileName || '快照'}」`,
        tone: 'ok',
        undoLabel: undoTok ? '撤销' : undefined,
        onUndo: undoTok
          ? async () => {
              await apiPost('/api/profile/undo', { undoToken: undoTok });
              await refreshState();
              pushToast({ text: '已撤销配置快照导入', tone: 'default' });
            }
          : undefined,
      });
    } catch (err) {
      pushToast({ text: `导入失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setProfileBusy(false);
    }
  };

  const handleRegisterProtocol = async () => {
    setProtocolBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/protocol/register', {});
      if (!res.ok) {
        pushToast({ text: res.error || '注册协议失败', tone: 'err' });
        return;
      }
      await refreshState();
      pushToast({ text: `已注册 ${deepLinkScheme}:// 快捷连接协议`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: `注册协议失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setProtocolBusy(false);
    }
  };

  const handleCreateShortcut = async () => {
    setShortcutBusy(true);
    try {
      await apiPost('/api/shortcut', {});
      pushToast({ text: '已创建桌面快捷方式', tone: 'ok' });
    } catch (err) {
      pushToast({ text: `创建快捷方式失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setShortcutBusy(false);
    }
  };

  const navItems: Array<{
    id: SettingsSectionId;
    label: string;
    Icon: React.ComponentType<{ size?: number; strokeWidth?: number }>;
  }> = [
    { id: 'appearance', label: '界面基础风格', Icon: Palette },
    { id: 'providers', label: '供应商与账号', Icon: Globe },
    { id: 'maintenance', label: '环境整理与维护', Icon: Wrench },
  ];

  return (
    <div
      className="ohlao-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="设置"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) closeSettingsModal();
      }}
    >
      <div className="ohlao-modal-card xl">
        <div className="ohlao-modal-head">
          <div className="ohlao-modal-title">设置</div>
          <button type="button" className="ohlao-icon-btn" aria-label="关闭" onClick={closeSettingsModal}>
            <X size={15} />
          </button>
        </div>

        <div className="cm-settings-shell">
          <nav className="cm-settings-nav" aria-label="设置分组">
            {navItems.map(({ id, label, Icon }) => (
              <button
                key={id}
                type="button"
                className={`cm-settings-nav-btn${section === id ? ' active' : ''}`}
                onClick={() => setSection(id)}
              >
                <Icon size={15} strokeWidth={1.85} />
                <span>{label}</span>
              </button>
            ))}
          </nav>

          <div className="cm-settings-pane">
            {section === 'appearance' && (
              <div className="cm-section">
                <div className="cm-section-head">
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <span className="cm-section-title">外观与主题</span>
                    {liveSkinTheme && (
                      <UiBadge variant="compound" prefix="DIY 预览" tone="accent">
                        {liveSkinTheme.name}
                      </UiBadge>
                    )}
                  </div>
                  <div className="cm-row-actions">
                    {liveSkinTheme && (
                      <UiButton
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          applyLiveSkinTheme(null);
                          pushToast({ text: '已切回统一外观主题', tone: 'ok' });
                        }}
                      >
                        退出皮肤预览
                      </UiButton>
                    )}
                    <UiButton
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        closeSettingsModal();
                        setActiveTab('enhance');
                      }}
                    >
                      前往外观中心
                    </UiButton>
                  </div>
                </div>

                <UiAppearancePicker
                  inline
                  locale="zh-CN"
                  allowSystemMode
                  adaptivePreview
                  showReset
                  mode={resolvedMode}
                  modePreference={appearance.modePreference}
                  design={appearance.design}
                  palette={appearance.palette}
                  pack={appearance.pack}
                  glassVariant={appearance.glassVariant}
                  transparency={appearance.transparency}
                  decoration={appearance.decoration}
                  font={appearance.font}
                  fontSize={appearance.fontSize}
                  density={appearance.density}
                  bundles={ALL_BUNDLES}
                  fonts={DEFAULT_FONTS}
                  title="主题风格与通透度"
                  className="cm-appearance-picker"
                  onModePreferenceChange={(nextPref) => {
                    applyLiveSkinTheme(null);
                    setAppearance({ modePreference: nextPref, mode: nextPref });
                  }}
                  onModeChange={(nextMode) => {
                    applyLiveSkinTheme(null);
                    setAppearance({ mode: nextMode });
                  }}
                  onBundleSelect={(bundle) => {
                    withThemeTransition(() => {
                      applyAppearanceBundle(bundle);
                    });
                  }}
                  onDesignChange={(nextDesign) => {
                    applyLiveSkinTheme(null);
                    setAppearance({ design: nextDesign as typeof appearance.design });
                  }}
                  onPaletteChange={(nextPalette) => {
                    applyLiveSkinTheme(null);
                    setAppearance({ palette: nextPalette });
                  }}
                  onGlassVariantChange={(nextVariant) => setAppearance({ glassVariant: nextVariant })}
                  onTransparencyChange={(nextTransparency) => setAppearance({ transparency: nextTransparency })}
                  onDecorationChange={(nextDecoration) => setAppearance({ decoration: nextDecoration })}
                  onFontChange={(nextFont) => setAppearance({ font: nextFont })}
                  onFontSizeChange={(nextSize) => setAppearance({ fontSize: nextSize })}
                  onDensityChange={(nextDensity) => {
                    withThemeTransition(() => {
                      setAppearance({ density: nextDensity });
                    });
                  }}
                  onReset={handleResetAppearance}
                />
              </div>
            )}

            {section === 'providers' && (
              <>
                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">供应商站点</span>
                    {!state?.brand?.lockOfficialSite && state?.brand?.sponsor?.hidden && (
                      <UiButton variant="ghost" size="sm" loading={sponsorBusy} onClick={() => void handleToggleSponsorHidden(false)}>
                        恢复 Sponsor 推荐
                      </UiButton>
                    )}
                  </div>
                  <div className="ohlao-hairline-list">
                    {state?.brand?.lockOfficialSite && (
                      <div className="ohlao-hairline-row is-active">
                        <div className="cm-row-main">
                          <div className="cm-row-title">
                            <span>{state?.brand?.displayName || state?.brand?.appName || '官方'}（默认）</span>
                            <UiBadge variant="quiet" tone="neutral">
                              <Lock size={11} style={{ marginRight: 3 }} />
                              内置默认
                            </UiBadge>
                          </div>
                          <span className="cm-row-sub cm-mono">
                            {officialSites.map((s) => cleanHost(s)).join(' · ') || cleanHost(state?.endpoint)}
                          </span>
                        </div>
                        <div className="cm-row-actions">
                          {officialSites[0] && (
                            <UiButton
                              variant="outline"
                              size="sm"
                              disabled={siteBusy}
                              onClick={() => void handleUseSite(officialSites[0])}
                            >
                              使用官方
                            </UiButton>
                          )}
                        </div>
                      </div>
                    )}

                    {!state?.brand?.lockOfficialSite && state?.brand?.sponsor?.enabled && state.brand.sponsor.endpoint && (
                      <div className="ohlao-hairline-row">
                        <div className="cm-row-main">
                          <div className="cm-row-title">
                            <span>{state.brand.sponsor.name || 'Sponsor API'}</span>
                            <UiBadge variant="quiet" tone="info">Sponsor · 可隐藏</UiBadge>
                          </div>
                          <span className="cm-row-sub cm-mono">{state.brand.sponsor.endpoint}</span>
                        </div>
                        <div className="cm-row-actions">
                          <UiButton
                            variant="outline"
                            size="sm"
                            disabled={siteBusy}
                            onClick={async () => {
                              setSiteBusy(true);
                              try {
                                await apiPost('/api/sites/custom', {
                                  action: 'add',
                                  url: state.brand?.sponsor?.endpoint,
                                  pin: true,
                                });
                                await refreshState();
                                pushToast({ text: '已添加为自定义站点，可随时删除', tone: 'ok' });
                              } catch (err) {
                                setSiteErr(err instanceof Error ? err.message : String(err));
                              } finally {
                                setSiteBusy(false);
                              }
                            }}
                          >
                            一键添加
                          </UiButton>
                          <UiButton
                            variant="ghost"
                            size="sm"
                            loading={sponsorBusy}
                            onClick={() => void handleToggleSponsorHidden(true)}
                          >
                            隐藏
                          </UiButton>
                        </div>
                      </div>
                    )}

                    {customSites.map((site) => {
                      const isPinned = state?.pinnedEndpoint === site || state?.endpoint === site;
                      return (
                        <div key={site} className={`ohlao-hairline-row${isPinned ? ' is-active' : ''}`}>
                          <div className="cm-row-main">
                            <div className="cm-row-title">
                              <span className="cm-mono">{cleanHost(site)}</span>
                              {isPinned && <UiBadge variant="dot" tone="success">当前站点</UiBadge>}
                            </div>
                            <span className="cm-row-sub cm-mono">{site}</span>
                          </div>
                          <div className="cm-row-actions">
                            {!isPinned && (
                              <UiButton
                                variant="outline"
                                size="sm"
                                disabled={siteBusy}
                                onClick={() => void handleUseSite(site)}
                              >
                                切换
                              </UiButton>
                            )}
                            <UiButton
                              variant="ghost"
                              size="sm"
                              disabled={siteBusy}
                              onClick={() => void handleRemoveCustomSite(site)}
                              aria-label={`删除 ${cleanHost(site)}`}
                            >
                              <Trash2 size={13} />
                            </UiButton>
                          </div>
                        </div>
                      );
                    })}
                  </div>

                  <form className="cm-inline-form" onSubmit={handleAddCustomSite}>
                    <input
                      type="url"
                      className="cm-input"
                      placeholder="添加自定义 HTTPS sub2api 站点（如 https://api.example.com）"
                      value={newSiteUrl}
                      onChange={(e) => setNewSiteUrl(e.target.value)}
                    />
                    <UiButton type="submit" variant="secondary" size="sm" loading={siteBusy}>
                      <Plus size={14} />
                      添加站点
                    </UiButton>
                  </form>
                  {siteErr && <div className="cm-err-box">{siteErr}</div>}
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">开放创意工坊源</span>
                    <UiBadge variant="quiet" mono tone="neutral">
                      {cleanHost(state?.workshopUrl || state?.brand?.defaultWorkshop || '')}
                    </UiBadge>
                  </div>
                  <div className="cm-inline-form">
                    <input
                      type="url"
                      className="cm-input"
                      placeholder={
                        state?.brand?.defaultWorkshop
                          ? `默认：${state.brand.defaultWorkshop}（可填入任意自建 HTTPS 工坊地址）`
                          : '填入自建 HTTPS 工坊地址'
                      }
                      value={workshopUrlInput}
                      onChange={(e) => setWorkshopUrlInput(e.target.value)}
                    />
                    <UiButton
                      type="button"
                      variant="secondary"
                      size="sm"
                      loading={workshopUrlBusy}
                      onClick={() => void handleSaveWorkshopUrl()}
                    >
                      保存源
                    </UiButton>
                    {state?.customWorkshopUrl && (
                      <UiButton
                        type="button"
                        variant="ghost"
                        size="sm"
                        loading={workshopUrlBusy}
                        onClick={() => void handleSaveWorkshopUrl('')}
                      >
                        恢复默认
                      </UiButton>
                    )}
                  </div>
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">网关线路优选</span>
                    <div className="cm-row-actions">
                      {state?.pinnedEndpoint && (
                        <UiButton variant="ghost" size="sm" onClick={() => void handlePinNode('')}>
                          取消固定
                        </UiButton>
                      )}
                      <UiButton variant="outline" size="sm" loading={probing} onClick={() => void handleProbeNodes()}>
                        {!probing && <RefreshCw size={13} />}
                        测速优选
                      </UiButton>
                    </div>
                  </div>

                  <div className="ohlao-hairline-list">
                    {endpoints.map((ep) => {
                      const isCur = state?.endpoint === ep;
                      const isPinned = state?.pinnedEndpoint === ep;
                      const probe = probeResults[ep];
                      return (
                        <div key={ep} className={`ohlao-hairline-row${isCur ? ' is-active' : ''}`}>
                          <div className="cm-row-main">
                            <div className="cm-row-title">
                              <span className="cm-mono">{cleanHost(ep)}</span>
                              {isCur && <UiBadge variant="dot" tone="success">当前</UiBadge>}
                              {isPinned && <UiBadge variant="quiet" tone="info">已固定</UiBadge>}
                            </div>
                            {probe && (
                              <span className="cm-row-sub cm-mono">
                                {probe.ok ? `${probe.ms} ms` : probe.err || '不可达'}
                              </span>
                            )}
                          </div>
                          <div className="cm-row-actions">
                            <UiButton
                              variant={isPinned ? 'secondary' : 'ghost'}
                              size="sm"
                              onClick={() => void handlePinNode(isPinned ? '' : ep)}
                            >
                              <Pin size={13} />
                              {isPinned ? '已固定' : '固定'}
                            </UiButton>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">云端账号</span>
                    <UiButton variant="ghost" size="sm" loading={cloudLoading} onClick={() => void loadCloudSummary()}>
                      {!cloudLoading && <RefreshCw size={13} />}
                      刷新
                    </UiButton>
                  </div>

                  <div className="ohlao-hairline-list">
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <div className="cm-row-title">
                          <span>
                            {cloudState?.loggedIn
                              ? cloudState.email || cloudState.username || '已登录云端账号'
                              : '尚未登录云端账号'}
                          </span>
                          {cloudState?.loggedIn && <UiBadge variant="dot" tone="success">已连接</UiBadge>}
                        </div>
                        <span className="cm-row-sub cm-mono">
                          {cloudState?.loggedIn
                            ? `${cleanHost(cloudState.siteUrl)}${
                                typeof cloudState.balance === 'number' ? ` · 余额 $${cloudState.balance.toFixed(2)}` : ''
                              }`
                            : '登录后可在客户端内直接查看分组、新建并加密导入 API KEY'}
                        </span>
                      </div>
                      <div className="cm-row-actions">
                        <UiButton variant="primary" size="sm" onClick={() => openCloudAccountModal('cloud')}>
                          <Cloud size={14} />
                          {cloudState?.loggedIn ? '管理云端 KEY' : '登录云端账号'}
                        </UiButton>
                      </div>
                    </div>
                  </div>
                </div>
              </>
            )}

            {section === 'maintenance' && (
              <>
                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">配置体检与一键自愈</span>
                    <div className="cm-row-actions">
                      <UiButton variant="outline" size="sm" loading={doctorBusy} onClick={() => void handleRunDoctor()}>
                        {!doctorBusy && <ShieldCheck size={13} />}
                        立即体检
                      </UiButton>
                      <UiButton variant="outline" size="sm" loading={healBusy} onClick={() => void handleHealPreview()}>
                        {!healBusy && <Wrench size={13} />}
                        自愈扫描
                      </UiButton>
                      {healPreview && !healPreview.healthy && (
                        <UiButton variant="primary" size="sm" loading={healBusy} onClick={() => void handleHealApply()}>
                          一键修复 ({healPreview.count})
                        </UiButton>
                      )}
                    </div>
                  </div>
                  <div className="ohlao-hairline-list">
                    {!doctor && !healPreview ? (
                      <div className="ohlao-hairline-row">
                        <span className="cm-row-sub">检测环境变量冲突、死代理、BOM 异常与可自愈配置问题</span>
                      </div>
                    ) : (
                      <>
                        {doctor && (
                          <>
                            <div className="ohlao-hairline-row">
                              <div className="cm-row-main">
                                <div className="cm-row-title">
                                  <span>健康评分 {doctor.score} / 100</span>
                                  <UiBadge variant="dot" tone={doctor.summaryOk ? 'success' : 'warning'}>
                                    {doctor.summaryOk ? '状态正常' : '存在待处理项'}
                                  </UiBadge>
                                </div>
                                <span className="cm-row-sub">
                                  冲突环境变量 {doctor.envConflicts?.length ?? 0} 项 · 代理提示{' '}
                                  {doctor.proxyWarnings?.length ?? 0} 项
                                </span>
                              </div>
                              {doctor.envConflicts && doctor.envConflicts.some((c) => c.canFixWin) && (
                                <UiButton
                                  variant="secondary"
                                  size="sm"
                                  loading={doctorBusy}
                                  onClick={() =>
                                    void handleFixEnvConflicts(
                                      (doctor.envConflicts ?? []).filter((c) => c.canFixWin).map((c) => c.var),
                                    )
                                  }
                                >
                                  一键清理冲突变量
                                </UiButton>
                              )}
                            </div>
                            {(doctor.envConflicts ?? []).map((c) => (
                              <div key={c.var} className="ohlao-hairline-row">
                                <div className="cm-row-main">
                                  <div className="cm-row-title">
                                    <span className="cm-mono">{c.var}</span>
                                    <UiBadge variant="compound" prefix="影响" tone={c.severity === 'error' ? 'danger' : 'warning'}>
                                      {c.affects}
                                    </UiBadge>
                                  </div>
                                  <span className="cm-row-sub">{c.advice}</span>
                                </div>
                              </div>
                            ))}
                          </>
                        )}
                        {healPreview && (
                          <>
                            <div className="ohlao-hairline-row">
                              <div className="cm-row-main">
                                <div className="cm-row-title">
                                  <span>自愈预检</span>
                                  <UiBadge variant="dot" tone={healPreview.healthy ? 'success' : 'warning'}>
                                    {healPreview.healthy ? '全部健康' : `待修复 ${healPreview.count} 项`}
                                  </UiBadge>
                                </div>
                              </div>
                            </div>
                            {(healPreview.issues ?? []).map((iss) => (
                              <div key={iss.id} className="ohlao-hairline-row">
                                <div className="cm-row-main">
                                  <div className="cm-row-title">
                                    <span>{iss.title}</span>
                                    <UiBadge variant="quiet" mono tone={iss.severity === 'error' ? 'danger' : 'warning'}>
                                      {iss.target}
                                    </UiBadge>
                                  </div>
                                  <span className="cm-row-sub">{iss.actionDesc || iss.detail}</span>
                                </div>
                              </div>
                            ))}
                          </>
                        )}
                      </>
                    )}
                  </div>
                </div>

                <DoctorWizardPanel />

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">多工作目录与全端缓存整理</span>
                    <div className="cm-row-actions">
                      <UiButton variant="outline" size="sm" loading={tidyBusy} onClick={() => void handleTidyApply(false)}>
                        {!tidyBusy && <Sparkles size={13} />}
                        无损整理
                      </UiButton>
                      {(tidy?.summary?.unalignedCount ?? 0) > 0 && (
                        <UiButton variant="secondary" size="sm" loading={tidyBusy} onClick={() => void handleTidyApply(true)}>
                          按分组对齐 ({tidy?.summary?.unalignedCount})
                        </UiButton>
                      )}
                    </div>
                  </div>
                  <div className="ohlao-hairline-list">
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <span className="cm-row-title">
                          已装 {tidy?.summary?.installedCount ?? 0} 端 · 可回收{' '}
                          {formatBytes(tidy?.summary?.reclaimableBytes)}
                        </span>
                        <span className="cm-row-sub">
                          安装包 {tidy?.summary?.installerCacheFiles ?? 0} 项 · 客户端冗余缓存/过期备份{' '}
                          {tidy?.clientHealth?.totalFiles ?? 0} 项（{formatBytes(tidy?.clientHealth?.totalBytes)}）
                        </span>
                      </div>
                    </div>

                    {(tidy?.workspaces && tidy.workspaces.length > 0
                      ? tidy.workspaces
                      : tidy?.workspace
                        ? [tidy.workspace]
                        : []
                    ).map((ws) => (
                      <div key={ws.path} className={`ohlao-hairline-row${ws.isPrimary ? ' is-active' : ''}`}>
                        <div className="cm-row-main">
                          <div className="cm-row-title">
                            <span className="cm-mono">{ws.path}</span>
                            {ws.isPrimary && <UiBadge variant="dot" tone="accent">主工作区</UiBadge>}
                          </div>
                          <span className="cm-row-sub">
                            {ws.exists ? '已就绪 · projects / chats / downloads' : '整理时自动初始化子目录'}
                          </span>
                        </div>
                        <div className="cm-row-actions">
                          <UiButton variant="ghost" size="sm" onClick={() => void handleOpenWorkspace(ws.path)}>
                            <FolderOpen size={13} />
                            打开
                          </UiButton>
                          {!ws.isPrimary && (
                            <>
                              <UiButton
                                variant="outline"
                                size="sm"
                                disabled={tidyBusy}
                                onClick={() => void handleWorkspaceAction('setPrimary', ws.path)}
                              >
                                设为主目录
                              </UiButton>
                              <UiButton
                                variant="ghost"
                                size="sm"
                                disabled={tidyBusy}
                                onClick={() => void handleWorkspaceAction('remove', ws.path)}
                                aria-label={`移除工作目录 ${ws.path}`}
                              >
                                <Trash2 size={13} />
                              </UiButton>
                            </>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>

                  <form className="cm-inline-form" onSubmit={handleAddWorkspace}>
                    <input
                      type="text"
                      className="cm-input cm-mono"
                      placeholder="添加额外工作目录（如 D:\Work\AI-Workspace）"
                      value={newWorkspaceDir}
                      onChange={(e) => setNewWorkspaceDir(e.target.value)}
                    />
                    <UiButton type="submit" variant="secondary" size="sm" loading={tidyBusy} disabled={!newWorkspaceDir.trim()}>
                      <Plus size={13} />
                      添加工作区
                    </UiButton>
                  </form>

                  {(tidy?.clientHealth?.clients?.length ?? 0) > 0 && (
                    <div className="cm-chip-row" style={{ display: 'flex', flexWrap: 'wrap', gap: 6, marginTop: 6 }}>
                      <UiButton
                        variant={selectedTidyClients.length === 0 ? 'secondary' : 'outline'}
                        size="sm"
                        onClick={() => setSelectedTidyClients([])}
                      >
                        全部端 ({tidy?.clientHealth?.clients?.length})
                      </UiButton>
                      {(tidy?.clientHealth?.clients ?? []).map((cl) => {
                        const on = selectedTidyClients.includes(cl.id);
                        return (
                          <UiButton
                            key={cl.id}
                            variant={on ? 'primary' : 'outline'}
                            size="sm"
                            onClick={() =>
                              setSelectedTidyClients((prev) =>
                                prev.includes(cl.id) ? prev.filter((x) => x !== cl.id) : [...prev, cl.id],
                              )
                            }
                          >
                            {cl.name} · {formatBytes(cl.sizeBytes)}
                          </UiButton>
                        );
                      })}
                    </div>
                  )}
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">本地会话扫描数据源</span>
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        closeSettingsModal();
                        openUsageTab('insights');
                      }}
                    >
                      前往「用量与额度 → 数据源」管理
                    </UiButton>
                  </div>
                  <div className="ohlao-hairline-list">
                    <div className="ohlao-hairline-row">
                      <span className="cm-row-sub">
                        已配置自定义目录 {tidy?.extraSessionDirs?.length ?? 0} 个 · 会话数据源已统一收口至「用量与额度」页
                      </span>
                    </div>
                  </div>
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">配置快照备份</span>
                    <span className="cm-row-sub">{snapshots.length} 份</span>
                  </div>
                  <div className="cm-inline-form">
                    <input
                      type="text"
                      className="cm-input"
                      placeholder="快照备注（可选）"
                      value={snapNote}
                      onChange={(e) => setSnapNote(e.target.value)}
                    />
                    <UiButton variant="secondary" size="sm" loading={snapBusy} onClick={() => void handleCreateSnapshot()}>
                      {!snapBusy && <Archive size={13} />}
                      立即备份
                    </UiButton>
                  </div>
                  {snapshots.length > 0 && (
                    <div className="ohlao-hairline-list">
                      {snapshots.slice(0, 6).map((snap) => (
                        <div key={snap.id} className="ohlao-hairline-row">
                          <div className="cm-row-main">
                            <span className="cm-row-title">{snap.note || snap.label || snap.id}</span>
                            <span className="cm-row-sub cm-mono">
                              {formatSnapTime(snap.createdAt)}
                              {snap.files ? ` · ${snap.files} 项配置` : ''}
                            </span>
                          </div>
                          <div className="cm-row-actions">
                            <UiButton
                              variant="outline"
                              size="sm"
                              disabled={snapBusy}
                              onClick={() => void handleRestoreSnapshot(snap)}
                            >
                              恢复
                            </UiButton>
                            <UiButton
                              variant="ghost"
                              size="sm"
                              disabled={snapBusy}
                              onClick={() => void handleDeleteSnapshot(snap)}
                              aria-label="删除快照"
                            >
                              <Trash2 size={13} />
                            </UiButton>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">零密钥跨机配置快照</span>
                    <div className="cm-row-actions">
                      <UiButton
                        variant="outline"
                        size="sm"
                        loading={profileBusy}
                        onClick={() => void handleProfileExport()}
                      >
                        {!profileBusy && <Download size={13} />}
                        导出快照
                      </UiButton>
                      {profileExport?.shareUri && (
                        <UiCopyButton text={profileExport.shareUri} label="复制链接" />
                      )}
                    </div>
                  </div>
                  <div className="cm-inline-form">
                    <input
                      type="text"
                      className="cm-input cm-mono"
                      placeholder={`粘贴 ${deepLinkScheme}://import-profile 链接或零密钥 JSON 配置导入`}
                      value={profileInput}
                      onChange={(e) => setProfileInput(e.target.value)}
                    />
                    <UiButton
                      variant="secondary"
                      size="sm"
                      loading={profileBusy}
                      disabled={!profileInput.trim()}
                      onClick={() => void handleProfileImport()}
                    >
                      {!profileBusy && <Upload size={13} />}
                      导入
                    </UiButton>
                  </div>
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">系统集成与版本</span>
                  </div>
                  <div className="ohlao-hairline-list">
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <div className="cm-row-title">
                          <Link2 size={14} />
                          <span>系统协议与桌面入口</span>
                          {state?.protocolRegistered && <UiBadge variant="dot" tone="success">协议已注册</UiBadge>}
                        </div>
                      </div>
                      <div className="cm-row-actions">
                        <UiButton
                          variant="outline"
                          size="sm"
                          loading={protocolBusy}
                          onClick={() => void handleRegisterProtocol()}
                        >
                          注册 {deepLinkScheme}://
                        </UiButton>
                        <UiButton
                          variant="outline"
                          size="sm"
                          loading={shortcutBusy}
                          onClick={() => void handleCreateShortcut()}
                        >
                          创建桌面快捷方式
                        </UiButton>
                      </div>
                    </div>

                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <div className="cm-row-title">
                          <Keyboard size={14} />
                          <span>全局唤起热键</span>
                          <span className="cm-kbd">{hotkey.combo}</span>
                        </div>
                      </div>
                      <UiSwitch
                        label="全局唤起热键"
                        hideLabel
                        checked={hotkey.enabled}
                        disabled={hotkeyBusy}
                        onCheckedChange={(v) => void handleToggleHotkey(v)}
                      />
                    </div>

                    <div className="ohlao-hairline-row">
                      {(() => {
                        const effUpdate = updateCheck || updateInfo;
                        const hasNew = Boolean(effUpdate?.updateAvailable || effUpdate?.hasUpdate);
                        const changelogText = Array.isArray(effUpdate?.changelog)
                          ? effUpdate.changelog.join(' · ')
                          : effUpdate?.changelog || '';
                        return (
                          <>
                            <div className="cm-row-main">
                              <div className="cm-row-title">
                                <HardDrive size={14} />
                                <span>客户端版本 v{state?.version || '—'}</span>
                                {hasNew && (
                                  <UiBadge variant="compound" prefix="新版本" mono tone="accent">
                                    v{effUpdate?.latestVersion}
                                  </UiBadge>
                                )}
                              </div>
                              <span className="cm-row-sub">
                                {changelogText || '启动与后台每 20 分钟自动检查更新，点击升级同步更新桌面端与 CLI'}
                              </span>
                            </div>
                            <div className="cm-row-actions">
                              {hasNew && effUpdate?.canSelfUpgrade ? (
                                <UiButton variant="primary" size="sm" loading={upgrading} onClick={() => void handleUpgrade()}>
                                  {!upgrading && <ArrowUpCircle size={13} />}
                                  立即升级
                                </UiButton>
                              ) : (
                                <UiButton
                                  variant="outline"
                                  size="sm"
                                  loading={updateBusy}
                                  onClick={() => void handleCheckUpdate()}
                                >
                                  检查更新
                                </UiButton>
                              )}
                              {effUpdate?.releaseUrl && (
                                <UiButton
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => openExternalUrl(effUpdate.releaseUrl || '')}
                                >
                                  发布页
                                </UiButton>
                              )}
                            </div>
                          </>
                        );
                      })()}
                    </div>

                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <div className="cm-row-title">
                          <RotateCcw size={14} />
                          <span>无损还原出厂设置</span>
                        </div>
                        <span className="cm-row-sub">按住按钮 1.2 秒执行，还原各端默认配置并保留 .bak-ohlao 备份</span>
                      </div>
                      <UiButton
                        variant="danger"
                        size="sm"
                        loading={resetBusy}
                        holdDuration={1200}
                        onHoldConfirm={() => void handleFactoryReset()}
                      >
                        按住还原
                      </UiButton>
                    </div>
                  </div>
                </div>
              </>
            )}
          </div>
        </div>

        <div className="ohlao-modal-foot">
          <UiButton variant="ghost" size="sm" onClick={closeSettingsModal}>
            关闭
          </UiButton>
        </div>
      </div>
    </div>
  );
}
