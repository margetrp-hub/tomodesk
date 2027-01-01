import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Archive,
  ArrowLeft,
  ArrowUpCircle,
  Cloud,
  Download,
  Feather,
  FolderCog,
  FolderOpen,
  Globe,
  HardDrive,
  HeartPulse,
  Keyboard,
  Lock,
  Monitor,
  MousePointerClick,
  Palette,
  Pin,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Settings,
  ShieldCheck,
  Smile,
  Sparkles,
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
import { UiSelect } from '@ai-design-system/react/primitives';
import { AI_SQUAD_PERSONAS, useSkinsStudio } from '@/features/appearance';
import { ConfirmDeleteButton } from '@/shared/ui/ConfirmDeleteButton';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, apiPost, cleanHost, openExternalUrl } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  AccountState,
  CockpitOverview,
  CockpitSnapshot,
  PlatformInfo,
} from '@/shared/types';
import { DoctorWizardPanel } from './DoctorWizardPanel';
import '@/shared/styles/ModalsCommon.css';

type SettingsSectionId =
  | 'general'
  | 'appearance'
  | 'pet'
  | 'client-skins'
  | 'client-paths'
  | 'providers'
  | 'client-doctor'
  | 'backup';

type SettingsScope = 'assistant' | 'client' | 'backup';

interface SettingsNavItem {
  id: SettingsSectionId;
  label: string;
  subtitle: string;
  scope: SettingsScope;
  keywords: string;
  Icon: React.ComponentType<{ size?: number; strokeWidth?: number }>;
}

interface SettingsNavGroup {
  id: string;
  label: string;
  tag: string;
  scope: SettingsScope;
  items: SettingsNavItem[];
}

const SETTINGS_NAV_GROUPS: SettingsNavGroup[] = [
  {
    id: 'assistant',
    label: '助手',
    tag: '仅助手',
    scope: 'assistant',
    items: [
      {
        id: 'general',
        label: '常规',
        subtitle: '开机自启、全局唤起热键、快捷键与版本更新。',
        scope: 'assistant',
        keywords: '常规 启动 开机 自启 热键 快捷键 版本 升级 更新 general hotkey autostart',
        Icon: Settings,
      },
      {
        id: 'appearance',
        label: '界面',
        subtitle: '主题明暗、视觉风格、字体字号与排版密度。',
        scope: 'assistant',
        keywords: '外观 界面 主题 浅色 深色 暗色 字体 字号 密度 玻璃 极简 appearance theme font',
        Icon: Palette,
      },
      {
        id: 'pet',
        label: '桌宠',
        subtitle: '桌面精灵显示开关、悬浮方式与陪伴角色。',
        scope: 'assistant',
        keywords: '桌宠 哈吉米 AI天团 悬浮 全屏 气泡 大小 3D 精灵 pet mascot overlay',
        Icon: Smile,
      },
    ],
  },
  {
    id: 'client',
    label: '客户端',
    tag: '写入各端',
    scope: 'client',
    items: [
      {
        id: 'client-skins',
        label: '皮肤',
        subtitle: '多端主题包、壁纸开屏、像素精灵与创意工坊源。',
        scope: 'client',
        keywords: '皮肤 外观 agtheme 壁纸 开屏 提示音 精灵 工坊 workshop codex antigravity claude cursor',
        Icon: Sparkles,
      },
      {
        id: 'client-paths',
        label: '目录',
        subtitle: '自动扫描与手动指定各客户端配置目录。',
        scope: 'client',
        keywords: '目录 路径 配置目录 工作区 扫描 重扫 codex claude antigravity config path workspace',
        Icon: FolderCog,
      },
      {
        id: 'providers',
        label: '线路',
        subtitle: '中转 API 站点管理与网关节点测速优选。',
        scope: 'client',
        keywords: '站点 供应商 中转 线路 测速 节点 provider site endpoint relay',
        Icon: Globe,
      },
      {
        id: 'client-doctor',
        label: '体检',
        subtitle: '冲突变量诊断、自愈修复、快捷方式与缓存清理。',
        scope: 'client',
        keywords: '体检 自愈 诊断 环境变量 冲突 缓存 清理 整理 快捷方式 doctor heal tidy cache',
        Icon: HeartPulse,
      },
    ],
  },
  {
    id: 'backup-grp',
    label: '数据',
    tag: '本机数据',
    scope: 'backup',
    items: [
      {
        id: 'backup',
        label: '备份还原',
        subtitle: '本机配置快照、脱敏跨机迁移与旧工具一键导入。',
        scope: 'backup',
        keywords: '备份 快照 恢复 导出 导入 跨机 迁移 重置 还原 出厂 snapshot export import reset',
        Icon: Archive,
      },
    ],
  },
];

const SHORTCUT_ITEMS: Array<{ label: string; keys: string }> = [
  { label: '切换 全部应用 / 供应商 / 用量 / MCP / 记忆库', keys: 'Ctrl + 1~5' },
  { label: '打开命令面板', keys: 'Ctrl + K' },
  { label: '聚焦账号搜索框', keys: '/' },
  { label: '收起 / 展开左侧栏', keys: 'Ctrl + B' },
  { label: '重新扫描工具与状态', keys: 'Alt + R' },
  { label: '全局呼出 / 隐藏窗口', keys: 'Ctrl + Alt + O' },
];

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

function invokeTauri<T = unknown>(cmd: string, args?: Record<string, unknown>): Promise<T> | null {
  const w = window as unknown as {
    __TAURI_INTERNALS__?: { invoke?: (c: string, a?: Record<string, unknown>) => Promise<T> };
  };
  const fn = w.__TAURI_INTERNALS__?.invoke;
  return typeof fn === 'function' ? fn(cmd, args) : null;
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
    openSettingsModal,
    closeSettingsModal,
    openCloudAccountModal,
    appearance,
    resolvedMode,
    setAppearance,
    applyAppearanceBundle,
    resetAppearance,
    liveSkinTheme,
    applyLiveSkinTheme,
    openDiyItem,
    openUsageTab,
    updateInfo,
    checkForUpdate,
    pushToast,
    appendLog,
  } = useApp();

  const { skinsState, diy, patchDiyDraft, saveDiyScopes } = useSkinsStudio();

  const [section, setSection] = useState<SettingsSectionId>('general');
  const [navQuery, setNavQuery] = useState('');
  const deepLinkScheme = state?.brand?.deepLinkScheme || 'tomodesk';

  // Tauri native autostart, lightweight resident mode & pet click-through state
  const [autostartSupported, setAutostartSupported] = useState(false);
  const [autostartEnabled, setAutostartEnabled] = useState(false);
  const [autostartBusy, setAutostartBusy] = useState(false);
  const [shellStateSupported, setShellStateSupported] = useState(false);
  const [lightweightEnabled, setLightweightEnabled] = useState(true);
  const [lightweightBusy, setLightweightBusy] = useState(false);
  const [petClickThrough, setPetClickThrough] = useState(true);
  const [petClickThroughBusy, setPetClickThroughBusy] = useState(false);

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

  // Client Paths
  const [pathBusyId, setPathBusyId] = useState('');

  // Maintenance: Doctor, Tidy, Snapshots, Hotkey, Update, Reset
  const [doctor, setDoctor] = useState<DoctorApiReport | null>(null);
  const [doctorBusy, setDoctorBusy] = useState(false);
  const [tidy, setTidy] = useState<TidyScanResp | null>(null);
  const [tidyBusy, setTidyBusy] = useState(false);
  const [newWorkspaceDir, setNewWorkspaceDir] = useState('');
  const [selectedTidyClients, setSelectedTidyClients] = useState<string[]>([]);
  const [snapshots, setSnapshots] = useState<CockpitSnapshot[]>([]);
  const [snapNote, setSnapNote] = useState('');
  const [snapBusy, setSnapBusy] = useState(false);
  const [hotkey, setHotkey] = useState<{ enabled: boolean; combo: string; supported?: boolean }>({
    enabled: true,
    combo: 'Ctrl+Alt+O',
    supported: true,
  });
  const [shellHotkeySupported, setShellHotkeySupported] = useState(false);
  const [hotkeyBusy, setHotkeyBusy] = useState(false);
  const [updateCheck, setUpdateCheck] = useState<AppUpdateResp | null>(null);
  const [updateBusy, setUpdateBusy] = useState(false);
  const [upgrading, setUpgrading] = useState(false);
  const [resetBusy, setResetBusy] = useState(false);
  const [extImportBusy, setExtImportBusy] = useState(false);

  // Self-heal, zero-secret profile share, protocol & shortcut
  const [healPreview, setHealPreview] = useState<DoctorHealPreviewResp | null>(null);
  const [healBusy, setHealBusy] = useState(false);
  const [profileExport, setProfileExport] = useState<ProfileExportResp | null>(null);
  const [profileInput, setProfileInput] = useState('');
  const [profileBusy, setProfileBusy] = useState(false);
  const [protocolBusy, setProtocolBusy] = useState(false);
  const [shortcutBusy, setShortcutBusy] = useState(false);

  // Listen to tray menu "打开设置…" event
  useEffect(() => {
    const onTrayOpen = () => openSettingsModal('general');
    window.addEventListener('ohlao:open-settings', onTrayOpen);
    return () => window.removeEventListener('ohlao:open-settings', onTrayOpen);
  }, [openSettingsModal]);

  useEffect(() => {
    if (!settingsModal.open) return;
    setNavQuery('');
    if (settingsModal.tab === 'env') setSection('client-doctor');
    else if (settingsModal.tab === 'ext') setSection('providers');
    else setSection('general');
  }, [settingsModal.open, settingsModal.tab]);

  const loadCloudSummary = useCallback(async () => {
    try {
      const res = await apiGet<AccountState>('/api/account/state');
      setCloudState(res);
    } catch {
      setCloudState(null);
    }
  }, []);

  const loadMaintenance = useCallback(async () => {
    const [ov, td] = await Promise.allSettled([
      apiGet<CockpitOverview>('/api/cockpit/overview?skipBilling=1'),
      apiGet<TidyScanResp>('/api/tidy/scan'),
    ]);
    if (ov.status === 'fulfilled' && ov.value) {
      setSnapshots(ov.value.snapshots ?? []);
      if (ov.value.hotkey && !invokeTauri('shell_hotkey_get')) {
        setHotkey({
          enabled: Boolean(ov.value.hotkey.enabled),
          combo: ov.value.hotkey.combo || 'Ctrl+Alt+O',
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
    void loadCloudSummary();
    void loadMaintenance();
    const p = invokeTauri<boolean>('shell_autostart_get');
    if (p) {
      setAutostartSupported(true);
      p.then((val) => setAutostartEnabled(Boolean(val))).catch(() => {});
    }
    const hk = invokeTauri<{ enabled?: boolean; combo?: string; registered?: boolean }>('shell_hotkey_get');
    if (hk) {
      setShellHotkeySupported(true);
      hk.then((st) => {
        if (!st) return;
        setHotkey({
          enabled: Boolean(st.enabled),
          combo: st.combo || 'Ctrl+Alt+O',
          supported: true,
        });
      }).catch(() => {});
    }
    const sp = invokeTauri<{
      lightweightMode?: boolean;
      petClickThrough?: boolean;
    }>('tray_popover_get_state');
    if (sp) {
      setShellStateSupported(true);
      sp.then((st) => {
        if (!st) return;
        if (typeof st.lightweightMode === 'boolean') setLightweightEnabled(st.lightweightMode);
        if (typeof st.petClickThrough === 'boolean') setPetClickThrough(st.petClickThrough);
      }).catch(() => {});
    }
  }, [settingsModal.open, state?.customWorkshopUrl, loadCloudSummary, loadMaintenance]);

  const filteredNavGroups = useMemo(() => {
    const q = navQuery.trim().toLowerCase();
    if (!q) return SETTINGS_NAV_GROUPS;
    return SETTINGS_NAV_GROUPS.map((g) => ({
      ...g,
      items: g.items.filter((it) => `${it.label} ${it.keywords} ${g.label}`.toLowerCase().includes(q)),
    })).filter((g) => g.items.length > 0);
  }, [navQuery]);

  const activeNavMeta = useMemo(() => {
    for (const g of SETTINGS_NAV_GROUPS) {
      const hit = g.items.find((it) => it.id === section);
      if (hit) return { group: g, item: hit };
    }
    return { group: SETTINGS_NAV_GROUPS[0], item: SETTINGS_NAV_GROUPS[0].items[0] };
  }, [section]);

  const officialSites = useMemo(() => state?.officialSites ?? [], [state?.officialSites]);
  const customSites = useMemo(() => state?.customSites ?? [], [state?.customSites]);
  const endpoints = useMemo(() => state?.endpoints ?? [], [state?.endpoints]);
  const installedPlatforms = useMemo(
    () => (state?.platforms ?? []).filter((p) => p.installed || p.configured),
    [state?.platforms],
  );

  if (!settingsModal.open) return null;

  const handleToggleAutostart = async (next: boolean) => {
    const p = invokeTauri('shell_autostart_set', { enabled: next });
    if (!p) return;
    setAutostartBusy(true);
    setAutostartEnabled(next);
    try {
      await p;
      pushToast({ text: next ? '已开启开机自启动' : '已关闭开机自启动', tone: 'ok' });
    } catch (err) {
      setAutostartEnabled(!next);
      pushToast({ text: `设置失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setAutostartBusy(false);
    }
  };

  const handleToggleLightweight = async (next: boolean) => {
    const p = invokeTauri<boolean>('tray_popover_set_lightweight', { enabled: next });
    if (!p) return;
    setLightweightBusy(true);
    setLightweightEnabled(next);
    try {
      await p;
      pushToast({
        text: next ? '已开启轻量常驻模式（关闭主窗自动回收 WebView2）' : '已关闭轻量常驻模式（隐藏保留主窗秒开）',
        tone: 'ok',
      });
    } catch (err) {
      setLightweightEnabled(!next);
      pushToast({ text: `设置失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setLightweightBusy(false);
    }
  };

  const handleTogglePetClickThrough = async (next: boolean) => {
    const p = invokeTauri('pet_set_click_through', { enabled: next });
    if (!p) return;
    setPetClickThroughBusy(true);
    setPetClickThrough(next);
    try {
      await p;
      pushToast({ text: next ? '已开启桌宠空白区点击穿透' : '已关闭空白区点击穿透', tone: 'ok' });
    } catch (err) {
      setPetClickThrough(!next);
      pushToast({ text: `设置失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setPetClickThroughBusy(false);
    }
  };

  const handlePetPatch = async (patch: Partial<typeof diy>, toastText?: string) => {
    const prevDiy = { ...diy };
    patchDiyDraft(patch);
    try {
      // Desktop pet switches only persist skin-diy.json (mascot scope, applyNow: false) —
      // never rewrite 12 client theme configs on every character click!
      await saveDiyScopes({ diyPatch: patch, scopes: ['mascot'], applyNow: false });
      const nextEnabled =
        typeof patch.mascotEnabled === 'boolean' ? patch.mascotEnabled : diy.mascotEnabled !== false;
      if (typeof patch.mascotEnabled === 'boolean') {
        void invokeTauri(patch.mascotEnabled ? 'pet_show' : 'pet_hide');
      } else if (nextEnabled) {
        // Immediately nudge the native Win32 pet loop to reload without waiting for poll interval
        void invokeTauri('pet_show');
      }
      if (toastText) pushToast({ text: toastText, tone: 'ok', durationMs: 2000 });
    } catch (err) {
      patchDiyDraft(prevDiy);
      pushToast({ text: `保存桌宠设置失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handlePlatformDirAction = async (plat: PlatformInfo, action: 'open' | 'pick' | 'reset') => {
    setPathBusyId(`${plat.id}:${action}`);
    try {
      if (action === 'open') {
        await apiPost('/api/platform/open-config', { platform: plat.id });
        return;
      }
      if (plat.id === 'antigravity') {
        await apiPost(action === 'pick' ? '/api/pick-dir' : '/api/redetect', {});
      } else {
        const res = await apiPost<{ cancelled?: boolean }>('/api/platform/config-dir', {
          platform: plat.id,
          action,
        });
        if (res?.cancelled) return;
      }
      await refreshState();
      pushToast({
        text: action === 'reset' ? `已自动重扫 ${plat.name} 配置目录` : `已更新 ${plat.name} 配置目录`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: `操作失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setPathBusyId('');
    }
  };

  const handleResetAppearance = () => {
    const prevAppearance = { ...appearance };
    const prevLiveSkin = liveSkinTheme;
    withThemeTransition(() => {
      resetAppearance();
    });
    pushToast({
      text: '已恢复助手默认外观',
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
        text: val ? `已切换创意工坊源：${cleanHost(val)}` : '已恢复默认创意工坊源',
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
      const res = await apiPost<{ ok: boolean; reclaimedBytes?: number }>('/api/tidy/apply', {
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
    const prev = hotkey;
    setHotkey((cur) => ({ ...cur, enabled: next }));
    try {
      const shellCall = invokeTauri<{ enabled?: boolean; combo?: string }>('shell_hotkey_set', {
        enabled: next,
        combo: prev.combo,
      });
      if (shellCall) {
        const res = await shellCall;
        setHotkey((cur) => ({
          ...cur,
          enabled: res?.enabled ?? next,
          combo: res?.combo || cur.combo,
        }));
      } else {
        const res = await apiPost<{ enabled?: boolean; combo?: string }>('/api/hotkey', { enabled: next });
        setHotkey((cur) => ({
          ...cur,
          enabled: res.enabled ?? next,
          combo: res.combo || cur.combo,
        }));
      }
      pushToast({ text: next ? `已启用全局热键 ${prev.combo}` : '已关闭全局唤起热键', tone: 'ok' });
    } catch (err) {
      setHotkey(prev);
      pushToast({ text: `热键设置失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setHotkeyBusy(false);
    }
  };

  const handleChangeHotkeyCombo = async (nextCombo: string) => {
    if (!nextCombo || nextCombo === hotkey.combo) return;
    setHotkeyBusy(true);
    const prev = hotkey;
    setHotkey((cur) => ({ ...cur, combo: nextCombo }));
    try {
      const shellCall = invokeTauri<{ enabled?: boolean; combo?: string }>('shell_hotkey_set', {
        enabled: prev.enabled,
        combo: nextCombo,
      });
      if (shellCall) {
        const res = await shellCall;
        setHotkey((cur) => ({
          ...cur,
          enabled: res?.enabled ?? prev.enabled,
          combo: res?.combo || nextCombo,
        }));
        pushToast({ text: `全局热键已切换为 ${res?.combo || nextCombo}`, tone: 'ok' });
      }
    } catch (err) {
      setHotkey(prev);
      pushToast({ text: `切换热键失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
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

  const brandName = state?.brand?.displayName || state?.brand?.appName || 'OHLAO 助手';
  const skinTargets = skinsState?.targets ?? [];
  const activePet3D = Boolean(diy.mascotEnabled) && diy.petType !== 'off' && diy.petType !== 'pixel';
  void protocolBusy;
  void handleRegisterProtocol;

  return (
    <div
      className="ohlao-modal-backdrop is-settings-fullpage"
      role="dialog"
      aria-modal="true"
      aria-label="设置"
    >
      <div className="ohlao-modal-card settings-nisoo">
        <div className="cm-settings-shell">
          {/* Nisoo-style grouped sidebar with ← 返回应用 + live keyword search */}
          <aside className="cm-settings-sidebar" aria-label="设置分组">
            <div className="cm-settings-sidebar-top">
              <button
                type="button"
                className="cm-settings-back-btn"
                onClick={closeSettingsModal}
              >
                <ArrowLeft size={14.5} strokeWidth={2} />
                <span>返回应用</span>
              </button>
            </div>

            <div className="cm-settings-search-wrap">
              <Search size={13} className="cm-settings-search-ico" />
              <input
                type="text"
                className="cm-settings-search-inp"
                placeholder="搜索设置…"
                value={navQuery}
                onChange={(e) => setNavQuery(e.target.value)}
                aria-label="搜索设置"
              />
              {navQuery && (
                <button
                  type="button"
                  className="cm-settings-search-clear"
                  aria-label="清空搜索"
                  onClick={() => setNavQuery('')}
                >
                  <X size={12} />
                </button>
              )}
            </div>

            <nav className="cm-settings-nav">
              {filteredNavGroups.length === 0 ? (
                <div style={{ padding: '12px 8px', fontSize: 12.5, color: 'var(--ui-muted)' }}>
                  未找到匹配的设置项
                </div>
              ) : (
                filteredNavGroups.map((group) => (
                  <div key={group.id} className="cm-settings-nav-group">
                    <div className="cm-settings-group-head">
                      <span className="cm-settings-group-label">{group.label}</span>
                    </div>
                    {group.items.map(({ id, label, Icon }) => (
                      <button
                        key={id}
                        type="button"
                        className={`cm-settings-nav-btn${section === id ? ' active' : ''}`}
                        onClick={() => setSection(id)}
                      >
                        <Icon size={14} strokeWidth={1.85} />
                        <span>{label}</span>
                      </button>
                    ))}
                  </div>
                ))
              )}
            </nav>

            <div className="cm-settings-sidebar-foot">
              <button
                type="button"
                className="cm-settings-acct-btn"
                onClick={() => openCloudAccountModal('cloud')}
                title="管理云端账号与同步 KEY"
              >
                <span className="cm-settings-acct-av">
                  {cloudState?.loggedIn
                    ? (cloudState.email || cloudState.username || 'U').slice(0, 1).toUpperCase()
                    : <Cloud size={13} />}
                </span>
                <span className="cm-settings-acct-meta">
                  <span className="cm-settings-acct-name">
                    {cloudState?.loggedIn
                      ? cloudState.email || cloudState.username || '已登录云端'
                      : '未登录云端账号'}
                  </span>
                  <span className="cm-settings-acct-sub">
                    {brandName} v{state?.version || '—'}
                  </span>
                </span>
              </button>
            </div>
          </aside>

          {/* Right Nisoo-style Centered Full-Width Canvas (below 38px TitleBar) */}
          <div className="cm-settings-main">
            <div className="cm-settings-topbar">
              <UiButton
                variant="ghost"
                size="sm"
                title="返回应用 (Esc)"
                onClick={closeSettingsModal}
              >
                <X size={13.5} strokeWidth={1.85} />
                <span>关闭设置</span>
              </UiButton>
            </div>

            <div className="cm-settings-pane">
              <div className="cm-settings-canvas">
                <div className="cm-pane-hero">
                  <div className="cm-pane-hero-left">
                    <h3 className="cm-pane-title">{activeNavMeta.item.label}</h3>
                    <p className="cm-pane-subtitle">{activeNavMeta.item.subtitle}</p>
                  </div>
                  {section === 'pet' && (
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        closeSettingsModal();
                        openDiyItem('pet');
                      }}
                    >
                      <Sparkles size={13} />
                      <span>上传自定义桌宠</span>
                    </UiButton>
                  )}
                  {section === 'client-skins' && (
                    <UiButton
                      variant="primary"
                      size="sm"
                      onClick={() => {
                        closeSettingsModal();
                        openDiyItem('themes');
                      }}
                    >
                      <Sparkles size={13} />
                      <span>打开外观与桌宠</span>
                    </UiButton>
                  )}
                </div>

            {/* 1. ASSISTANT: General, Autostart, Hotkeys, Shortcuts & Version */}
            {section === 'general' && (
              <>
                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">启动与系统集成</span>
                  </div>
                  <div className="ohlao-hairline-list">
                    {autostartSupported && (
                      <div className="ohlao-hairline-row">
                        <div className="cm-row-main">
                          <div className="cm-row-title">
                            <Monitor size={14} />
                            <span>开机自动启动</span>
                          </div>
                        </div>
                        <UiSwitch
                          label="开机自动启动"
                          hideLabel
                          checked={autostartEnabled}
                          disabled={autostartBusy}
                          onCheckedChange={(v) => void handleToggleAutostart(v)}
                        />
                      </div>
                    )}

                    {shellStateSupported && (
                      <div className="ohlao-hairline-row">
                        <div className="cm-row-main">
                          <div className="cm-row-title">
                            <Feather size={14} />
                            <span>轻量常驻模式</span>
                          </div>
                          <span className="cm-row-sub">关闭主窗时回收 WebView2 进程，托盘常驻约 45 MB</span>
                        </div>
                        <UiSwitch
                          label="轻量常驻模式"
                          hideLabel
                          checked={lightweightEnabled}
                          disabled={lightweightBusy}
                          onCheckedChange={(v) => void handleToggleLightweight(v)}
                        />
                      </div>
                    )}

                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <div className="cm-row-title">
                          <Keyboard size={14} />
                          <span>全局唤起热键</span>
                          {!shellHotkeySupported && <span className="cm-kbd">{hotkey.combo}</span>}
                        </div>
                      </div>
                      <div className="cm-row-actions">
                        {shellHotkeySupported && (
                          <UiSelect
                            label="全局唤起热键组合"
                            hideLabel
                            portal
                            align="end"
                            value={hotkey.combo}
                            disabled={hotkeyBusy}
                            options={[
                              { value: 'Ctrl+Alt+O', label: 'Ctrl+Alt+O' },
                              { value: 'Ctrl+Shift+O', label: 'Ctrl+Shift+O' },
                              { value: 'Alt+Shift+O', label: 'Alt+Shift+O' },
                              { value: 'Ctrl+Alt+K', label: 'Ctrl+Alt+K' },
                            ]}
                            onValueChange={(v) => void handleChangeHotkeyCombo(v)}
                          />
                        )}
                        <UiSwitch
                          label="全局唤起热键"
                          hideLabel
                          checked={hotkey.enabled}
                          disabled={hotkeyBusy}
                          onCheckedChange={(v) => void handleToggleHotkey(v)}
                        />
                      </div>
                    </div>

                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <div className="cm-row-title">
                          <Sparkles size={14} />
                          <span>桌面快捷方式</span>
                        </div>
                      </div>
                      <UiButton
                        variant="outline"
                        size="sm"
                        loading={shortcutBusy}
                        onClick={() => void handleCreateShortcut()}
                      >
                        创建快捷方式
                      </UiButton>
                    </div>
                  </div>
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">键盘快捷键速查</span>
                  </div>
                  <div className="cm-kbd-grid">
                    {SHORTCUT_ITEMS.map((item) => (
                      <div key={item.keys} className="cm-kbd-item">
                        <span>{item.label}</span>
                        <span className="cm-kbd">{item.keys}</span>
                      </div>
                    ))}
                  </div>
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">版本与更新</span>
                  </div>
                  <div className="ohlao-hairline-list">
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
                                <span>{brandName} v{state?.version || '—'}</span>
                                {hasNew && (
                                  <UiBadge variant="compound" prefix="新版本" mono tone="accent">
                                    v{effUpdate?.latestVersion}
                                  </UiBadge>
                                )}
                              </div>
                              {changelogText && <span className="cm-row-sub">{changelogText}</span>}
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
                  </div>
                </div>
              </>
            )}

            {/* 2. ASSISTANT: Assistant UI Theme & Density */}
            {section === 'appearance' && (
              <div className="cm-section">
                <div className="cm-section-head">
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <span className="cm-section-title">助手界面风格与字体</span>
                    {liveSkinTheme && (
                      <UiBadge variant="compound" prefix="预览中" tone="accent">
                        {liveSkinTheme.name}
                      </UiBadge>
                    )}
                  </div>
                  {liveSkinTheme && (
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        applyLiveSkinTheme(null);
                        pushToast({ text: '已切回助手默认主题', tone: 'ok' });
                      }}
                    >
                      退出预览
                    </UiButton>
                  )}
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

            {/* 3. ASSISTANT: Desktop Pet Controls */}
            {section === 'pet' && (
              <>
                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">桌宠行为</span>
                  </div>
                  <div className="ohlao-hairline-list">
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <span className="cm-row-title">启用桌宠</span>
                      </div>
                      <UiSwitch
                        label="启用桌宠"
                        hideLabel
                        checked={activePet3D}
                        onCheckedChange={(on) =>
                          void handlePetPatch(
                            on
                              ? { mascotEnabled: true, petType: '3d', composerPetDisabled: true }
                              : { mascotEnabled: false, petType: 'off' },
                            on ? '已开启桌宠' : '已关闭桌宠',
                          )
                        }
                      />
                    </div>

                    {shellStateSupported ? (
                      <div className="ohlao-hairline-row">
                        <div className="cm-row-main">
                          <div className="cm-row-title">
                            <MousePointerClick size={14} />
                            <span>空白区点击穿透</span>
                          </div>
                          <span className="cm-row-sub">纯原生透明桌面精灵，空白区域自动穿透不挡操作</span>
                        </div>
                        <UiSwitch
                          label="空白区点击穿透"
                          hideLabel
                          checked={petClickThrough}
                          disabled={petClickThroughBusy || !activePet3D}
                          onCheckedChange={(on) => void handleTogglePetClickThrough(on)}
                        />
                      </div>
                    ) : (
                      <div className="ohlao-hairline-row">
                        <div className="cm-row-main">
                          <span className="cm-row-title">全屏悬浮</span>
                        </div>
                        <UiSwitch
                          label="全屏悬浮"
                          hideLabel
                          checked={Boolean(diy.desktopOverlay)}
                          disabled={!activePet3D}
                          onCheckedChange={(on) =>
                            void handlePetPatch(
                              { desktopOverlay: on },
                              on ? '已切换为全屏悬浮' : '已切回窗口内悬浮',
                            )
                          }
                        />
                      </div>
                    )}

                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <span className="cm-row-title">显示对话气泡</span>
                      </div>
                      <UiSwitch
                        label="显示对话气泡"
                        hideLabel
                        checked={diy.mascotBubble !== false}
                        disabled={!activePet3D}
                        onCheckedChange={(on) => void handlePetPatch({ mascotBubble: on })}
                      />
                    </div>

                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <span className="cm-row-title">桌宠尺寸</span>
                      </div>
                      <div className="cm-seg-row" role="group" aria-label="桌宠尺寸">
                        {[
                          { id: 'compact', label: '紧凑' },
                          { id: 'standard', label: '标准' },
                          { id: 'large', label: '大号' },
                        ].map((sz) => (
                          <button
                            key={sz.id}
                            type="button"
                            className={`cm-seg-btn${(diy.mascotSize || 'standard') === sz.id ? ' active' : ''}`}
                            disabled={!activePet3D}
                            onClick={() => void handlePetPatch({ mascotSize: sz.id })}
                          >
                            {sz.label}
                          </button>
                        ))}
                      </div>
                    </div>
                  </div>
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">选择陪伴角色（AI 天团）</span>
                  </div>
                  <div className="cm-pet-grid">
                    {AI_SQUAD_PERSONAS.map((p) => {
                      const active = (diy.mascotMember || 'hajimi') === p.id && activePet3D;
                      return (
                        <button
                          key={p.id}
                          type="button"
                          className={`cm-pet-card${active ? ' active' : ''}`}
                          onClick={() =>
                            void handlePetPatch(
                              { mascotMember: p.id, mascotEnabled: true, petType: '3d', composerPetDisabled: true },
                              `已切换桌宠角色：${p.name}`,
                            )
                          }
                        >
                          <span className="cm-pet-card-name">{p.name}</span>
                          <span className="cm-pet-card-role">{p.roleTitle.split('·')[0].trim()}</span>
                        </button>
                      );
                    })}
                  </div>
                </div>
              </>
            )}

            {/* 4. CLIENT: Skins, Themes & In-Client Pixel Pets */}
            {section === 'client-skins' && (
              <>
                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">客户端外观与皮肤下发</span>
                  </div>
                  <div className="ohlao-hairline-list">
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <span className="cm-row-title">主题包与壁纸</span>
                      </div>
                      <UiButton
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          closeSettingsModal();
                          openDiyItem('themes');
                        }}
                      >
                        配置主题包
                      </UiButton>
                    </div>
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <span className="cm-row-title">像素精灵</span>
                      </div>
                      <UiButton
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          closeSettingsModal();
                          openDiyItem('pet');
                        }}
                      >
                        管理精灵
                      </UiButton>
                    </div>
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <span className="cm-row-title">开屏与音效</span>
                      </div>
                      <UiButton
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          closeSettingsModal();
                          openDiyItem('splash-sound');
                        }}
                      >
                        去配置
                      </UiButton>
                    </div>
                  </div>
                </div>

                {skinTargets.length > 0 && (
                  <div className="cm-section">
                    <div className="cm-section-head">
                      <span className="cm-section-title">支持外观同步的本机客户端</span>
                      <span className="cm-row-sub">
                        已装 {skinTargets.filter((t) => t.installed).length} / {skinTargets.length}
                      </span>
                    </div>
                    <div className="ohlao-hairline-list">
                      {skinTargets
                        .filter((t) => t.installed)
                        .map((t) => (
                          <div key={t.id} className="ohlao-hairline-row">
                            <div className="cm-row-main">
                              <div className="cm-row-title">
                                <span>{t.name}</span>
                                <UiBadge variant="dot" tone={t.applied ? 'success' : 'neutral'}>
                                  {t.applied ? '已同步皮肤' : '默认外观'}
                                </UiBadge>
                              </div>
                              {t.configPath && <span className="cm-row-sub cm-mono">{t.configPath}</span>}
                            </div>
                          </div>
                        ))}
                    </div>
                  </div>
                )}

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
                          ? `默认：${state.brand.defaultWorkshop}`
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
              </>
            )}

            {/* 5. CLIENT: Client Config Paths & Workspaces */}
            {section === 'client-paths' && (
              <>
                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">各 AI 客户端配置目录</span>
                    <span className="cm-row-sub">已识别 {installedPlatforms.length} 款</span>
                  </div>
                  <div className="ohlao-hairline-list">
                    {installedPlatforms.length === 0 ? (
                      <div className="ohlao-hairline-row">
                        <span className="cm-row-sub">未检测到已装客户端</span>
                      </div>
                    ) : (
                      installedPlatforms.map((plat) => {
                        const busy = pathBusyId.startsWith(`${plat.id}:`);
                        return (
                          <div key={plat.id} className="ohlao-hairline-row">
                            <div className="cm-row-main">
                              <div className="cm-row-title">
                                <PlatformLogo id={plat.id} size={18} />
                                <span>{plat.name}</span>
                                {plat.configured && <UiBadge variant="dot" tone="success">已接入</UiBadge>}
                              </div>
                              <span className="cm-row-sub cm-mono">
                                {plat.configPath || '未检测'}
                              </span>
                            </div>
                            <div className="cm-row-actions">
                              {plat.configPath && (
                                <UiButton
                                  variant="ghost"
                                  size="sm"
                                  disabled={busy}
                                  onClick={() => void handlePlatformDirAction(plat, 'open')}
                                >
                                  <FolderOpen size={13} />
                                  打开
                                </UiButton>
                              )}
                              <UiButton
                                variant="outline"
                                size="sm"
                                disabled={busy}
                                onClick={() => void handlePlatformDirAction(plat, 'pick')}
                              >
                                改目录
                              </UiButton>
                              <UiButton
                                variant="ghost"
                                size="sm"
                                disabled={busy}
                                title="恢复自动扫描路径"
                                onClick={() => void handlePlatformDirAction(plat, 'reset')}
                              >
                                <RefreshCw size={12} />
                              </UiButton>
                            </div>
                          </div>
                        );
                      })
                    )}
                  </div>
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">CLI 默认工作目录</span>
                    <UiButton
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        closeSettingsModal();
                        openUsageTab('insights');
                      }}
                    >
                      会话扫描数据源
                    </UiButton>
                  </div>
                  <div className="ohlao-hairline-list">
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
                            {ws.exists ? '已就绪' : '待初始化'}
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
                              <ConfirmDeleteButton
                                size="xs"
                                disabled={tidyBusy}
                                confirmLabel="确认移除?"
                                title="移除工作目录"
                                ariaLabel={`移除工作目录 ${ws.path}`}
                                onConfirm={() => void handleWorkspaceAction('remove', ws.path)}
                              />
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
                </div>
              </>
            )}

            {/* 6. CLIENT: Relay Sites, Endpoints, Workshop & Cloud Account */}
            {section === 'providers' && (
              <>
                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">中转 API 站点</span>
                    {!state?.brand?.lockOfficialSite && state?.brand?.sponsor?.hidden && (
                      <UiButton variant="ghost" size="sm" loading={sponsorBusy} onClick={() => void handleToggleSponsorHidden(false)}>
                        恢复 Sponsor 推荐
                      </UiButton>
                    )}
                  </div>
                  <div className="ohlao-hairline-list">
                    {state?.brand?.lockOfficialSite && (() => {
                      const defaultSiteActive =
                        !state?.pinnedEndpoint ||
                        officialSites.some(
                          (s) => cleanHost(s).toLowerCase() === cleanHost(state?.endpoint).toLowerCase(),
                        );
                      return (
                        <div className={`ohlao-hairline-row${defaultSiteActive ? ' is-active' : ''}`}>
                          <div className="cm-row-main">
                            <div className="cm-row-title">
                              <span>默认中转站点</span>
                              <UiBadge variant="quiet" tone="neutral">
                                <Lock size={11} style={{ marginRight: 3 }} />
                                内置默认
                              </UiBadge>
                              {defaultSiteActive && (
                                <UiBadge variant="dot" tone="success">当前站点</UiBadge>
                              )}
                            </div>
                            <span className="cm-row-sub cm-mono">
                              {officialSites.map((s) => cleanHost(s)).join(' · ') || cleanHost(state?.endpoint)}
                            </span>
                          </div>
                          <div className="cm-row-actions">
                            {officialSites[0] && !defaultSiteActive && (
                              <UiButton
                                variant="outline"
                                size="sm"
                                disabled={siteBusy}
                                onClick={() => void handleUseSite(officialSites[0])}
                              >
                                切回默认
                              </UiButton>
                            )}
                          </div>
                        </div>
                      );
                    })()}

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
                            <ConfirmDeleteButton
                              size="xs"
                              disabled={siteBusy}
                              confirmLabel="确认删?"
                              title={`删除 ${cleanHost(site)}`}
                              ariaLabel={`删除 ${cleanHost(site)}`}
                              onConfirm={() => void handleRemoveCustomSite(site)}
                            />
                          </div>
                        </div>
                      );
                    })}
                  </div>

                  <form className="cm-inline-form" onSubmit={handleAddCustomSite}>
                    <input
                      type="url"
                      className="cm-input"
                      placeholder="添加自定义 HTTPS API 站点（如 https://api.example.com）"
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
                              {probe && (
                                <UiBadge
                                  variant="quiet"
                                  mono
                                  tone={!probe.ok ? 'danger' : probe.ms < 300 ? 'success' : probe.ms < 800 ? 'warning' : 'danger'}
                                >
                                  {probe.ok ? `${probe.ms} ms` : probe.err || '不可达'}
                                </UiBadge>
                              )}
                            </div>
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
              </>
            )}

            {/* 7. CLIENT: Environment Doctor, Self-Heal & Cache Tidy */}
            {section === 'client-doctor' && (
              <>
                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">环境体检与自愈</span>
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
                        <span className="cm-row-sub">未体检</span>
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
                    <span className="cm-section-title">全端冗余缓存与过期备份清理</span>
                    <div className="cm-row-actions">
                      <UiButton variant="outline" size="sm" loading={tidyBusy} onClick={() => void handleTidyApply(false)}>
                        {!tidyBusy && <Sparkles size={13} />}
                        无损清理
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
                          安装包缓存 {tidy?.summary?.installerCacheFiles ?? 0} 项 · 客户端过期备份{' '}
                          {tidy?.clientHealth?.totalFiles ?? 0} 项（{formatBytes(tidy?.clientHealth?.totalBytes)}）
                        </span>
                      </div>
                    </div>
                  </div>
                  {(tidy?.clientHealth?.clients?.length ?? 0) > 0 && (
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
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
              </>
            )}

            {/* 8. BACKUP: Snapshots, Cross-Device Migration & Factory Reset */}
            {section === 'backup' && (
              <>
                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">多端配置快照</span>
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
                            <ConfirmDeleteButton
                              size="xs"
                              disabled={snapBusy}
                              confirmLabel="确认删?"
                              title="删除快照"
                              ariaLabel="删除快照"
                              onConfirm={() => void handleDeleteSnapshot(snap)}
                            />
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">零密钥跨机迁移</span>
                    <div className="cm-row-actions">
                      <UiButton
                        variant="outline"
                        size="sm"
                        loading={profileBusy}
                        onClick={() => void handleProfileExport()}
                      >
                        {!profileBusy && <Download size={13} />}
                        导出配置包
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
                    <span className="cm-section-title">本机旧工具迁移</span>
                  </div>
                  <div className="ohlao-hairline-list">
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <span className="cm-row-title">Cockpit Tools · Antigravity Tools · CC-Switch</span>
                      </div>
                      <UiButton
                        variant="outline"
                        size="sm"
                        loading={extImportBusy}
                        onClick={async () => {
                          setExtImportBusy(true);
                          try {
                            const res = await apiPost<{
                              ok?: boolean;
                              importedOfficial?: number;
                              importedKeys?: number;
                              error?: string;
                            }>('/api/accounts/external-tools/import', {});
                            if (!res?.ok) throw new Error(res?.error || '导入失败');
                            await refreshState();
                            const tot = (res.importedOfficial ?? 0) + (res.importedKeys ?? 0);
                            pushToast({
                              text:
                                tot > 0
                                  ? `已导入 ${res.importedOfficial ?? 0} 个官方账号、${res.importedKeys ?? 0} 个 API Key`
                                  : '无新增可导入配置',
                              tone: 'ok',
                            });
                          } catch (err) {
                            pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
                          } finally {
                            setExtImportBusy(false);
                          }
                        }}
                      >
                        <Download size={13} />
                        一键扫描导入
                      </UiButton>
                    </div>
                  </div>
                </div>

                <div className="cm-section">
                  <div className="cm-section-head">
                    <span className="cm-section-title">危险操作</span>
                  </div>
                  <div className="ohlao-hairline-list">
                    <div className="ohlao-hairline-row">
                      <div className="cm-row-main">
                        <div className="cm-row-title">
                          <RotateCcw size={14} />
                          <span>还原各端出厂配置</span>
                        </div>
                        <span className="cm-row-sub">保留 .bak-ohlao 备份</span>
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
          </div>
        </div>
      </div>
    </div>
  );
}
