import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronDown,
  ChevronUp,
  Gamepad2,
  MessageCircle,
  Monitor,
  Plus,
  Power,
  Radio,
  RefreshCw,
  Sparkles,
  Store,
  Trash2,
  Upload,
  Zap,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { apiGet, apiPost, authedUrl } from '@/lib/api';
import { AI_SQUAD_PERSONAS } from '../FloatingMascot';
import { CodexPetsPanel } from './CodexPetsPanel';
import { useApp } from '@/store/AppContext';
import {
  type AgThemeCatalogResp,
  type AgThemeCommunityItem,
  type AgThemeInstalledPlugin,
  CORE_MASCOT_IDS,
  type PetStatusResp,
  type WorkshopItemFull,
  type WorkshopListResp,
  getInstalledMascotIdSet,
  refreshMascotPack,
  useCustomMascots,
  useMascotPack,
  useSkinsStudio,
} from './diyStore';
import './DiyPanels.css';

type PetTab = '3d' | 'pixel' | 'workshop';

const MASCOT_SIZES = [
  { id: 'compact', label: '小巧', sub: '70px' },
  { id: 'standard', label: '标准', sub: '90px' },
  { id: 'large', label: '放大', sub: '108px' },
];

const SIM_EVENTS = [
  { kind: 'task_done', label: '任务完成', title: '任务已完成', message: '来自桌面助手的测试事件' },
  { kind: 'cache_drop', label: '缓存掉线', title: '缓存命中偏低', message: '检测到单轮缓存命中率回落' },
  { kind: 'low_balance', label: '余额预警', title: '额度偏低提醒', message: '主力 API Key 余额进入关注阈值' },
  { kind: 'tier_fast', label: '高优档位', title: '极速通道就绪', message: '已切换至低延迟节点' },
];

export function MascotPanel() {
  const { state, pushToast, appendLog, refreshState, setWorkshopPublishOpen, openDiyItem } = useApp();
  const [pixelClientSub, setPixelClientSub] = useState<'codex' | 'antigravity'>('codex');
  const [brokenCoverIds, setBrokenCoverIds] = useState<Record<string, boolean>>({});
  const { skinsState, diy, patchDiyDraft, saveDiyScopes, refreshSkins, readFileAsBase64, workshopRevision } = useSkinsStudio();
  const portraitPack = useMascotPack();
  const packCustomMascots = useCustomMascots();

  const [petTab, setPetTab] = useState<PetTab>(() => {
    if (diy.petType === 'pixel') return 'pixel';
    return '3d';
  });
  const [busy, setBusy] = useState(false);
  const [installingPatch, setInstallingPatch] = useState(false);
  const [petStatus, setPetStatus] = useState<PetStatusResp | null>(null);
  const [emittingKind, setEmittingKind] = useState('');
  const [diagOpen, setDiagOpen] = useState(false);
  const [customFormOpen, setCustomFormOpen] = useState(false);
  const [cmName, setCmName] = useState('');
  const [cmRole, setCmRole] = useState('');
  const [cmGreeting, setCmGreeting] = useState('');
  const [cmAccent, setCmAccent] = useState('#0EA5E9');
  const [cmPreview, setCmPreview] = useState('');
  const [cmIsVideo, setCmIsVideo] = useState(false);
  const [cmSaving, setCmSaving] = useState(false);
  const cmFileRef = useRef<HTMLInputElement>(null);

  const [agCatalog, setAgCatalog] = useState<AgThemeCatalogResp | null>(null);
  const [pixelBusyId, setPixelBusyId] = useState('');
  const [workshopPets, setWorkshopPets] = useState<WorkshopItemFull[]>([]);
  const [workshopLoading, setWorkshopLoading] = useState(false);

  const customMascots = packCustomMascots.length > 0 ? packCustomMascots : (skinsState?.customMascots ?? []);
  const coreMascotSet = useMemo(
    () => new Set<string>(skinsState?.coreMascotIds?.length ? skinsState.coreMascotIds : CORE_MASCOT_IDS),
    [skinsState?.coreMascotIds],
  );
  const installedMascotSet = useMemo(() => getInstalledMascotIdSet(skinsState), [skinsState]);
  const installedSquadPersonas = useMemo(
    () => AI_SQUAD_PERSONAS.filter((h) => installedMascotSet.has(h.id)),
    [installedMascotSet],
  );
  const activePetType = diy.petType || (diy.mascotEnabled ? '3d' : 'off');
  const is3DActive = activePetType === '3d' && Boolean(diy.mascotEnabled);
  const isPixelActive = activePetType === 'pixel';
  const agPatchReady = Boolean(state?.theme);

  const loadPetStatus = useCallback(async () => {
    try {
      const res = await apiGet<PetStatusResp>('/api/pet/status?limit=12');
      setPetStatus(res);
    } catch {
      // non-blocking
    }
  }, []);

  const loadPixelCatalog = useCallback(async () => {
    try {
      const res = await apiGet<AgThemeCatalogResp>('/api/skins/agtheme/catalog');
      setAgCatalog(res);
    } catch {
      // non-blocking
    }
  }, []);

  const loadWorkshopPets = useCallback(async () => {
    setWorkshopLoading(true);
    try {
      const res = await apiGet<WorkshopListResp>('/api/workshop/items?app=pet');
      setWorkshopPets(Array.isArray(res?.items) ? res.items : []);
    } catch {
      setWorkshopPets([]);
    } finally {
      setWorkshopLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadPetStatus();
    void loadPixelCatalog();
  }, [loadPetStatus, loadPixelCatalog]);

  useEffect(() => {
    if (petTab === 'workshop') {
      void loadWorkshopPets();
    }
  }, [petTab, workshopRevision, loadWorkshopPets]);

  const pixelInstalled = useMemo(
    () => (agCatalog?.installed ?? []).filter((pl) => pl.hasComposerPet && !pl.isOhlaoManaged),
    [agCatalog?.installed],
  );
  const pixelInstalledIds = useMemo(
    () => new Set(pixelInstalled.map((p) => p.pluginId)),
    [pixelInstalled],
  );
  const pixelCommunity = useMemo(
    () => (agCatalog?.community ?? []).filter((it) => it.hasComposerPet),
    [agCatalog?.community],
  );

  const persistMascotPatch = async (patch: Partial<typeof diy>, toastText?: string) => {
    patchDiyDraft(patch);
    setBusy(true);
    try {
      const needsClientApply = 'pixelPetPluginId' in patch || 'composerPetDisabled' in patch;
      await saveDiyScopes({
        diyPatch: patch,
        scopes: ['mascot'],
        applyNow: needsClientApply,
      });
      if (toastText) {
        appendLog(toastText, 'ok');
        pushToast({ text: toastText, tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleTurnOffAllPets = async () => {
    await persistMascotPatch(
      {
        petType: 'off',
        mascotEnabled: false,
        desktopOverlay: false,
        composerPetDisabled: true,
        pixelPetPluginId: '',
      },
      '已关闭所有桌宠（3D 动态与像素伴游均已停用）',
    );
  };

  const handleToggleDesktopOverlay = async (next: boolean) => {
    await persistMascotPatch(
      {
        desktopOverlay: next,
        petType: next && activePetType === 'pixel' ? '3d' : activePetType,
        mascotEnabled: next ? true : diy.mascotEnabled,
        composerPetDisabled: next ? true : diy.composerPetDisabled,
      },
      next
        ? '已开启全电脑屏幕悬浮桌宠（跨应用置顶，透明区域自动鼠标穿透）'
        : '已切回窗口内悬浮模式',
    );
  };

  const handleSelect3DHero = async (heroId: string, heroName: string, greeting?: string) => {
    await persistMascotPatch(
      {
        petType: '3d',
        mascotMember: heroId,
        mascotEnabled: true,
        composerPetDisabled: true,
        pixelPetPluginId: '',
      },
      `已切换为 3D 动态桌宠「${heroName}」（已自动互斥关闭像素桌宠）`,
    );
    void apiPost('/api/pet/emit', {
      kind: 'task_done',
      title: '全绿值班中',
      message: greeting || `${heroName} 报道！`,
    }).catch(() => {});
  };

  const handleActivatePixelPet = async (pl: AgThemeInstalledPlugin) => {
    setPixelBusyId(pl.pluginId);
    try {
      await persistMascotPatch(
        {
          petType: 'pixel',
          pixelPetPluginId: pl.pluginId,
          mascotEnabled: false,
          composerPetDisabled: false,
        },
        `已切换为像素桌宠「${pl.displayName || pl.name}」（仅 Antigravity · 已自动关闭 3D 桌宠）`,
      );
      const firstVar = pl.variants?.[0];
      if (firstVar) {
        await apiPost('/api/skins/agtheme/activate', {
          pluginId: pl.pluginId,
          variantId: firstVar.id,
          syncOthers: false,
        });
      }
      await loadPixelCatalog();
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setPixelBusyId('');
    }
  };

  const handleInstallAndActivatePixelPet = async (item: AgThemeCommunityItem) => {
    setPixelBusyId(item.id);
    try {
      const res = await apiPost<{ ok?: boolean; pluginId?: string; error?: string }>(
        '/api/skins/agtheme/install-remote',
        {
          id: item.id,
          downloadUrl: item.downloadUrl,
          fallbackUrl: item.fallbackUrl,
          sha256: item.sha256,
          pluginId: item.pluginId,
        },
      );
      if (!res.ok) throw new Error(res.error || '安装像素桌宠失败');
      const fresh = await apiGet<AgThemeCatalogResp>('/api/skins/agtheme/catalog');
      setAgCatalog(fresh);
      const installed = fresh.installed?.find((p) => p.pluginId === (res.pluginId || item.pluginId));
      if (installed) {
        await handleActivatePixelPet(installed);
      } else {
        await persistMascotPatch({
          petType: 'pixel',
          pixelPetPluginId: item.pluginId,
          mascotEnabled: false,
          composerPetDisabled: false,
        });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setPixelBusyId('');
    }
  };

  const handleWaveHello = async () => {
    if (!is3DActive) {
      await persistMascotPatch({ petType: '3d', mascotEnabled: true, composerPetDisabled: true });
    }
    setEmittingKind('hello');
    try {
      const p = AI_SQUAD_PERSONAS.find((h) => h.id === diy.mascotMember) ?? AI_SQUAD_PERSONAS[0];
      await apiPost('/api/pet/emit', {
        kind: 'task_done',
        title: '全绿值班中',
        message: p.idle[0],
      });
      await loadPetStatus();
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setEmittingKind('');
    }
  };

  const handleInstallAgEmbed = async () => {
    setInstallingPatch(true);
    try {
      await apiPost('/api/theme', {
        modules: ['mascotPet', 'quota', 'splash'],
        installNode: true,
      });
      pushToast({ text: '正在安装 Antigravity 窗口内嵌引擎，请稍候查看右下角日志…', tone: 'ok' });
      window.setTimeout(() => void refreshState(), 3500);
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setInstallingPatch(false);
    }
  };

  const handlePickCustomMedia = async (file: File) => {
    const isVid = file.type.startsWith('video/') || /\.(mp4|webm)$/i.test(file.name);
    const maxBytes = isVid ? 8 * 1024 * 1024 : 2 * 1024 * 1024;
    if (file.size > maxBytes) {
      pushToast({
        text: isVid ? '动态视频不能超过 8 MB（建议循环短视频）' : '静态头像不能超过 2 MB',
        tone: 'warn',
      });
      return;
    }
    try {
      const dataUrl = await readFileAsBase64(file);
      setCmPreview(dataUrl);
      setCmIsVideo(isVid);
    } catch {
      pushToast({ text: '读取媒体失败', tone: 'err' });
    }
  };

  const handleSaveCustomMascot = async () => {
    const cleanName = cmName.trim();
    if (!cleanName) {
      pushToast({ text: '请先填写角色昵称', tone: 'warn' });
      return;
    }
    if (!cmPreview) {
      pushToast({ text: '请先上传 MP4/WebM 动态视频或 PNG/JPG/WebP 立绘', tone: 'warn' });
      return;
    }
    setCmSaving(true);
    try {
      const res = await apiPost<{ ok?: boolean; mascot?: { id: string; name: string; greeting?: string }; error?: string }>(
        '/api/pet/custom-mascot',
        {
          action: 'add',
          name: cleanName,
          roleTitle: cmRole.trim() || (cmIsVideo ? '自定义 3D 动态桌宠' : '自定义 3D 桌宠'),
          accent: cmAccent,
          greeting: cmGreeting.trim() || `你好呀，我是 ${cleanName}，随时待命~`,
          petType: '3d',
          mediaBase64: cmPreview,
        },
      );
      if (!res.ok || !res.mascot) throw new Error(res.error || '导入自定义桌宠失败');
      await Promise.all([refreshMascotPack(), refreshSkins()]);
      setCmName('');
      setCmRole('');
      setCmGreeting('');
      setCmPreview('');
      setCmIsVideo(false);
      setCustomFormOpen(false);
      await handleSelect3DHero(res.mascot.id, res.mascot.name, res.mascot.greeting);
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setCmSaving(false);
    }
  };

  const handleUninstallWorkshopMascot = async (id: string, name: string) => {
    setBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/workshop/uninstall', {
        id: `mascot-pack:${id}`,
      });
      if (!res.ok) throw new Error(res.error || '卸载失败');
      await refreshSkins();
      pushToast({ text: `已卸载桌宠「${name}」（随时可从工坊重新安装）`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleInstallWorkshopMascot = async (item: WorkshopItemFull) => {
    setBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/workshop/install', {
        id: item.id,
        applyNow: true,
      });
      if (!res.ok) throw new Error(res.error || '安装失败');
      await Promise.all([refreshMascotPack(), refreshSkins(), loadWorkshopPets()]);
      pushToast({ text: `已安装并启用桌宠「${item.name}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteCustomMascot = async (id: string, name: string) => {
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/pet/custom-mascot', {
        action: 'delete',
        id,
      });
      if (!res.ok) throw new Error(res.error || '删除失败');
      if (diy.mascotMember === id) {
        await persistMascotPatch({ mascotMember: 'hajimi' });
      }
      await Promise.all([refreshMascotPack(), refreshSkins()]);
      pushToast({ text: `已删除自定义桌宠「${name}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const handleEmitTest = async (ev: (typeof SIM_EVENTS)[number]) => {
    setEmittingKind(ev.kind);
    try {
      const res = await apiPost<{ ok?: boolean; soundPlayed?: boolean; error?: string }>('/api/pet/emit', {
        kind: ev.kind,
        title: ev.title,
        message: ev.message,
      });
      if (!res.ok) throw new Error(res.error || '发送测试事件失败');
      pushToast({
        text: `已发送「${ev.label}」气泡${res.soundPlayed ? '并播放提示音' : ''}`,
        tone: 'ok',
      });
      await loadPetStatus();
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setEmittingKind('');
    }
  };

  return (
    <div className="diy-panel">
      <section className="diy-section">
        {/* Single compact top toolbar: engine tabs left, live controls right */}
        <div className="diy-section-hd">
          <div className="app-tab-group" role="tablist" aria-label="桌宠类型">
            <button
              type="button"
              role="tab"
              aria-selected={petTab === '3d'}
              className={`app-tab-btn${petTab === '3d' ? ' active' : ''}`}
              onClick={() => setPetTab('3d')}
            >
              <Sparkles size={13} strokeWidth={1.9} />
              <span>已装 3D 桌宠 ({installedSquadPersonas.length + customMascots.length})</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={petTab === 'pixel'}
              className={`app-tab-btn${petTab === 'pixel' ? ' active' : ''}`}
              onClick={() => setPetTab('pixel')}
            >
              <Gamepad2 size={13} strokeWidth={1.9} />
              <span>像素精灵 ({pixelCommunity.length || pixelInstalled.length})</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={petTab === 'workshop'}
              className={`app-tab-btn${petTab === 'workshop' ? ' active' : ''}`}
              onClick={() => setPetTab('workshop')}
            >
              <Store size={13} strokeWidth={1.9} />
              <span>桌宠工坊</span>
            </button>
          </div>

          <div className="diy-actions-row">
            <label
              className="diy-check-label mascot-overlay-toggle"
              title="开启后作为独立透明置顶桌宠漂浮在全屏幕任意应用上方，可自由拖动"
            >
              <input
                type="checkbox"
                checked={Boolean(diy.desktopOverlay)}
                disabled={busy}
                onChange={(e) => void handleToggleDesktopOverlay(e.target.checked)}
              />
              <Monitor size={13} strokeWidth={1.9} />
              <span>全屏悬浮</span>
            </label>
            {is3DActive && (
              <UiButton variant="outline" size="sm" loading={emittingKind === 'hello'} onClick={() => void handleWaveHello()}>
                {emittingKind !== 'hello' && <MessageCircle size={13} strokeWidth={1.9} />}
                <span>互动</span>
              </UiButton>
            )}
            {!agPatchReady && (
              <UiButton
                variant="outline"
                size="sm"
                className="agtheme-nowrap-btn"
                loading={installingPatch}
                onClick={() => void handleInstallAgEmbed()}
              >
                同步到 AG
              </UiButton>
            )}
            {activePetType !== 'off' && (
              <UiButton variant="ghost" size="sm" loading={busy} onClick={() => void handleTurnOffAllPets()}>
                {!busy && <Power size={13} strokeWidth={1.9} />}
                <span>关闭</span>
              </UiButton>
            )}
          </div>
        </div>

        {/* Tab 1: 3D 动态（仅展示内置 2 核心 + 工坊已装 + 自定义） */}
        {petTab === '3d' && (
          <>
            <div className="diy-hero-grid">
              {installedSquadPersonas.map((h) => {
                const avatarSrc = portraitPack[h.id]?.avatar;
                const selected = is3DActive && diy.mascotMember === h.id;
                const canUninstall = !coreMascotSet.has(h.id);
                return (
                  <div
                    key={h.id}
                    role="button"
                    tabIndex={0}
                    className={`diy-hero-card${selected ? ' is-active' : ''}`}
                    style={{ position: 'relative' }}
                    onClick={() => void handleSelect3DHero(h.id, h.name, h.idle[0])}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        void handleSelect3DHero(h.id, h.name, h.idle[0]);
                      }
                    }}
                  >
                    {avatarSrc ? (
                      <img
                        src={avatarSrc}
                        alt={h.name}
                        className="diy-hero-avatar-img"
                        style={{ borderColor: h.accent }}
                      />
                    ) : (
                      <span className="diy-hero-avatar" style={{ background: h.accent }}>
                        {h.name.slice(0, 1)}
                      </span>
                    )}
                    <div className="diy-hero-info">
                      <div className="diy-hero-name-row">
                        <span className="diy-hero-name">{h.name}</span>
                        {selected && <span className="ohlao-dot ok" title="使用中" />}
                      </div>
                      <div className="diy-hero-role" title={h.roleTitle}>
                        {h.roleTitle}
                      </div>
                    </div>
                    {canUninstall && (
                      <button
                        type="button"
                        className="ohlao-icon-btn"
                        style={{ width: 22, height: 22, flexShrink: 0 }}
                        title={`卸载 ${h.name}（可随时在工坊重装）`}
                        aria-label={`卸载 ${h.name}`}
                        onClick={(e) => {
                          e.stopPropagation();
                          void handleUninstallWorkshopMascot(h.id, h.name);
                        }}
                      >
                        <Trash2 size={12} />
                      </button>
                    )}
                  </div>
                );
              })}

              {customMascots.map((cm) => {
                const cmImg = portraitPack[cm.id]?.avatar || cm.avatar;
                const cmVid = cm.videoUrl ? authedUrl(cm.videoUrl) : '';
                const selected = is3DActive && diy.mascotMember === cm.id;
                return (
                  <div
                    key={cm.id}
                    role="button"
                    tabIndex={0}
                    className={`diy-hero-card${selected ? ' is-active' : ''}`}
                    style={{ position: 'relative' }}
                    onClick={() => void handleSelect3DHero(cm.id, cm.name, cm.greeting)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        void handleSelect3DHero(cm.id, cm.name, cm.greeting);
                      }
                    }}
                  >
                    {cmVid ? (
                      <video
                        src={cmVid}
                        autoPlay
                        loop
                        muted
                        playsInline
                        className="diy-hero-avatar-img"
                        style={{ borderColor: cm.accent || 'var(--ui-accent)' }}
                      />
                    ) : cmImg ? (
                      <img
                        src={cmImg}
                        alt={cm.name}
                        className="diy-hero-avatar-img"
                        style={{ borderColor: cm.accent || 'var(--ui-accent)' }}
                      />
                    ) : (
                      <span className="diy-hero-avatar" style={{ background: cm.accent || 'var(--ui-accent)' }}>
                        {cm.name.slice(0, 1)}
                      </span>
                    )}
                    <div className="diy-hero-info">
                      <div className="diy-hero-name-row">
                        <span className="diy-hero-name">{cm.name}</span>
                        {selected && <span className="ohlao-dot ok" title="使用中" />}
                      </div>
                      <div className="diy-hero-role" title={cm.roleTitle || '自定义角色'}>
                        {cm.roleTitle || '自定义角色'}
                      </div>
                    </div>
                    <button
                      type="button"
                      className="ohlao-icon-btn"
                      style={{ width: 22, height: 22, flexShrink: 0 }}
                      title={`删除 ${cm.name}`}
                      aria-label={`删除 ${cm.name}`}
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleDeleteCustomMascot(cm.id, cm.name);
                      }}
                    >
                      <Trash2 size={12} />
                    </button>
                  </div>
                );
              })}

              <button
                type="button"
                className="diy-hero-card diy-hero-card-add"
                onClick={() => setPetTab('workshop')}
              >
                <span className="diy-hero-add-ico">
                  <Store size={15} strokeWidth={2} />
                </span>
                <div className="diy-hero-info">
                  <div className="diy-hero-name-row">
                    <span className="diy-hero-name">从工坊获取更多</span>
                  </div>
                  <div className="diy-hero-role">C 妹 / 大肥鱼 / 红后等</div>
                </div>
              </button>

              <button
                type="button"
                className={`diy-hero-card diy-hero-card-add${customFormOpen ? ' is-active' : ''}`}
                onClick={() => setCustomFormOpen((v) => !v)}
              >
                <span className="diy-hero-add-ico">
                  <Plus size={16} strokeWidth={2} />
                </span>
                <div className="diy-hero-info">
                  <div className="diy-hero-name-row">
                    <span className="diy-hero-name">{customFormOpen ? '收起导入表单' : '导入自定义'}</span>
                  </div>
                  <div className="diy-hero-role">MP4 / WebM / 立绘</div>
                </div>
              </button>
            </div>

            {customFormOpen && (
              <div className="mascot-custom-form">
                <input
                  ref={cmFileRef}
                  type="file"
                  accept="video/mp4,video/webm,image/png,image/jpeg,image/webp"
                  style={{ display: 'none' }}
                  onChange={(e) => {
                    const f = e.target.files?.[0];
                    if (f) void handlePickCustomMedia(f);
                    e.target.value = '';
                  }}
                />
                <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
                  <button
                    type="button"
                    className="mascot-custom-pick"
                    onClick={() => cmFileRef.current?.click()}
                    title="上传 MP4/WebM 动态视频（≤ 8 MB）或 PNG/JPG/WebP 立绘（≤ 2 MB）"
                  >
                    {cmPreview ? (
                      cmIsVideo ? (
                        <video
                          src={cmPreview}
                          autoPlay
                          loop
                          muted
                          playsInline
                          className="diy-hero-avatar-img"
                          style={{ width: 52, height: 52, borderColor: cmAccent }}
                        />
                      ) : (
                        <img
                          src={cmPreview}
                          alt="预览"
                          className="diy-hero-avatar-img"
                          style={{ width: 52, height: 52, borderColor: cmAccent }}
                        />
                      )
                    ) : (
                      <span className="mascot-custom-pick-empty">
                        <Upload size={15} />
                        <span>视频/图</span>
                      </span>
                    )}
                  </button>
                  <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(145px, 1fr))', gap: 8, flex: 1 }}>
                    <input
                      type="text"
                      className="diy-input"
                      maxLength={24}
                      placeholder="角色昵称（必填）"
                      value={cmName}
                      onChange={(e) => setCmName(e.target.value)}
                    />
                    <input
                      type="text"
                      className="diy-input"
                      maxLength={36}
                      placeholder="称号（如：3D 专属搭档）"
                      value={cmRole}
                      onChange={(e) => setCmRole(e.target.value)}
                    />
                    <input
                      type="text"
                      className="diy-input"
                      maxLength={120}
                      placeholder="开场台词（选填）"
                      value={cmGreeting}
                      onChange={(e) => setCmGreeting(e.target.value)}
                    />
                  </div>
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                    <input
                      type="color"
                      value={cmAccent}
                      title="气泡强调色"
                      style={{ width: 28, height: 28, border: 'none', background: 'transparent', cursor: 'pointer' }}
                      onChange={(e) => setCmAccent(e.target.value)}
                    />
                    <UiButton variant="primary" size="sm" loading={cmSaving} onClick={() => void handleSaveCustomMascot()}>
                      保存并启用
                    </UiButton>
                  </div>
                </div>
              </div>
            )}

            <div className="diy-field">
              <span className="diy-field-label">3D 桌宠尺寸与交互</span>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
                <div className="diy-seg-group" role="radiogroup" aria-label="桌宠尺寸">
                  {MASCOT_SIZES.map((s) => (
                    <button
                      key={s.id}
                      type="button"
                      className={`diy-seg-btn${(diy.mascotSize || 'standard') === s.id ? ' active' : ''}`}
                      onClick={() => void persistMascotPatch({ mascotSize: s.id })}
                    >
                      {s.label} · {s.sub}
                    </button>
                  ))}
                </div>
                <div className="diy-actions-row">
                  <label className="diy-check-label">
                    <input
                      type="checkbox"
                      checked={diy.mascotBubble !== false}
                      onChange={(e) => void persistMascotPatch({ mascotBubble: e.target.checked })}
                    />
                    <span>云朵气泡</span>
                  </label>
                  <label className="diy-check-label">
                    <input
                      type="checkbox"
                      checked={diy.mascotHoverBar !== false}
                      onChange={(e) => void persistMascotPatch({ mascotHoverBar: e.target.checked })}
                    />
                    <span>悬浮快捷条</span>
                  </label>
                  <label className="diy-check-label">
                    <input
                      type="checkbox"
                      checked={diy.mascotQuickSwitch !== false}
                      onChange={(e) => void persistMascotPatch({ mascotQuickSwitch: e.target.checked })}
                    />
                    <span>AI 天团切换</span>
                  </label>
                </div>
              </div>
            </div>
          </>
        )}

        {/* Tab 2: 多端原生像素宠（Codex 官方宠物 + Antigravity 输入框像素宠） */}
        {petTab === 'pixel' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div className="cz-customize-bar">
              <div className="cz-seg-pills" role="tablist" aria-label="原生像素宠客户端切换">
                <button
                  type="button"
                  role="tab"
                  aria-selected={pixelClientSub === 'codex'}
                  className={`cz-seg-pill${pixelClientSub === 'codex' ? ' active' : ''}`}
                  onClick={() => setPixelClientSub('codex')}
                >
                  <span>Codex 精灵</span>
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={pixelClientSub === 'antigravity'}
                  className={`cz-seg-pill${pixelClientSub === 'antigravity' ? ' active' : ''}`}
                  onClick={() => setPixelClientSub('antigravity')}
                >
                  <span>Antigravity 精灵 ({pixelCommunity.length})</span>
                </button>
              </div>
              <div className="cz-btn-row">
                <UiButton variant="ghost" size="sm" onClick={() => openDiyItem('cli-hud')}>
                  Claude 状态栏与 /buddy
                </UiButton>
              </div>
            </div>

            {pixelClientSub === 'codex' ? (
              <CodexPetsPanel />
            ) : pixelCommunity.length === 0 && pixelInstalled.length === 0 ? (
              <UiEmptyState title="暂未加载到 Antigravity 像素桌宠包">
                <UiButton variant="outline" size="sm" onClick={() => void loadPixelCatalog()}>
                  刷新目录
                </UiButton>
              </UiEmptyState>
            ) : (
              <div className="app-gallery-grid">
                {pixelCommunity.map((item) => {
                  const inst = pixelInstalled.find((p) => p.pluginId === item.pluginId);
                  const active = isPixelActive && diy.pixelPetPluginId === item.pluginId;
                  const cover = inst?.coverUrl || item.coverUrl || item.coverDarkUrl || item.coverLightUrl;
                  const broken = Boolean(brokenCoverIds[item.id]);
                  const bg0 = item.swatches?.[0] || 'var(--ui-soft)';
                  const bg1 = item.swatches?.[2] || 'var(--ui-border)';
                  const acc = item.swatches?.[1] || 'var(--ui-accent)';
                  return (
                    <article key={item.id} className={`app-item-card${active ? ' is-installed' : ''}`}>
                      <div className="app-card-media">
                        {cover && !broken ? (
                          <img
                            src={cover.startsWith('/api/') ? authedUrl(cover) : cover}
                            alt={item.displayName || item.name}
                            className={`app-real-cover${item.coverRendering === 'pixelated' ? ' is-pixelated' : ''}`}
                            onError={() => setBrokenCoverIds((prev) => ({ ...prev, [item.id]: true }))}
                          />
                        ) : (
                          <div
                            className="cz-swatch-fallback"
                            style={{ background: `linear-gradient(135deg, ${bg0} 0%, ${bg1} 100%)` }}
                          >
                            <div className="cz-swatch-dots">
                              <span style={{ background: acc }} />
                              <span style={{ background: item.swatches?.[3] || acc, opacity: 0.7 }} />
                            </div>
                            <span className="cz-swatch-label">{item.displayName || item.name}</span>
                          </div>
                        )}
                        <div className="app-card-media-badges">
                          <UiBadge variant="compound" prefix="像素" tone="info">
                            Antigravity
                          </UiBadge>
                          {active && <UiBadge variant="dot" tone="success">使用中</UiBadge>}
                        </div>
                      </div>
                      <div className="app-card-body">
                        <div className="app-card-title-row">
                          <span className="app-card-name">{item.displayName || item.name}</span>
                          {pixelInstalledIds.has(item.pluginId) && !active && (
                            <UiBadge variant="quiet" tone="neutral">已安装</UiBadge>
                          )}
                        </div>
                        {item.description && <div className="app-card-summary">{item.description}</div>}
                        <div className="app-card-foot">
                          <span className="app-card-meta">作者：{item.authorName || '开源社区'}</span>
                          {inst ? (
                            <UiButton
                              variant={active ? 'outline' : 'primary'}
                              size="sm"
                              loading={pixelBusyId === inst.pluginId}
                              onClick={() => void handleActivatePixelPet(inst)}
                            >
                              {active ? '当前使用中' : '切换为此像素宠'}
                            </UiButton>
                          ) : (
                            <UiButton
                              variant="primary"
                              size="sm"
                              loading={pixelBusyId === item.id}
                              onClick={() => void handleInstallAndActivatePixelPet(item)}
                            >
                              安装并切换
                            </UiButton>
                          )}
                        </div>
                      </div>
                    </article>
                  );
                })}
              </div>
            )}
          </div>
        )}

        {/* Tab 3: 创意工坊社区桌宠 */}
        {petTab === 'workshop' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div className="diy-actions-row" style={{ justifyContent: 'space-between' }}>
              <span className="diy-field-meta">
                浏览并安装社区创作者上传的 3D 动态、像素与 Live2D 桌宠包
              </span>
              <UiButton variant="ghost" size="sm" loading={workshopLoading} onClick={() => void loadWorkshopPets()}>
                {!workshopLoading && <RefreshCw size={13} strokeWidth={1.9} />}
                <span>刷新工坊</span>
              </UiButton>
            </div>
            {workshopPets.length === 0 && !workshopLoading ? (
              <UiEmptyState title="创意工坊暂无社区桌宠投稿">
                <UiButton variant="primary" size="sm" onClick={() => setWorkshopPublishOpen(true)}>
                  成为首位桌宠创作者
                </UiButton>
              </UiEmptyState>
            ) : (
              <div className="app-gallery-grid">
                {workshopPets.map((item) => {
                  const mid = item.mascotId || (item.id.startsWith('mascot-pack:') ? item.id.slice(12) : '');
                  const pAvatar = mid ? portraitPack[mid]?.avatar : '';
                  const isInst = Boolean(item.installed) || (mid ? installedMascotSet.has(mid) : false);
                  const isCur = Boolean(mid && is3DActive && diy.mascotMember === mid);
                  return (
                    <article key={item.id} className={`app-item-card${isInst ? ' is-installed' : ''}`}>
                      <div className="app-card-media">
                        {pAvatar ? (
                          <div
                            className="cz-swatch-fallback"
                            style={{
                              background: `linear-gradient(135deg, ${item.swatches?.[0] || '#131722'} 0%, ${item.swatches?.[1] || '#1C2333'} 100%)`,
                            }}
                          >
                            <img
                              src={pAvatar}
                              alt={item.name}
                              className="diy-hero-avatar-img"
                              style={{ width: 64, height: 64, borderColor: item.swatches?.[2] || 'var(--ui-accent)' }}
                            />
                          </div>
                        ) : item.wallpaperPreview ? (
                          <img src={item.wallpaperPreview} alt={item.name} className="app-real-cover" />
                        ) : (
                          <div
                            className="cz-swatch-fallback"
                            style={{
                              background: `linear-gradient(135deg, ${item.swatches?.[0] || '#131722'} 0%, ${item.swatches?.[2] || '#38BDF8'} 100%)`,
                            }}
                          >
                            <span className="cz-swatch-label">{item.name}</span>
                          </div>
                        )}
                        <div className="app-card-media-badges">
                          <UiBadge variant="compound" prefix="3D 桌宠" tone="info">
                            {item.author === 'OHLAO 官方角色' ? '官方角色' : '社区'}
                          </UiBadge>
                          {isCur ? (
                            <UiBadge variant="dot" tone="success">使用中</UiBadge>
                          ) : isInst ? (
                            <UiBadge variant="quiet" tone="neutral">已安装</UiBadge>
                          ) : null}
                        </div>
                      </div>
                      <div className="app-card-body">
                        <div className="app-card-title-row">
                          <span className="app-card-name">{item.name}</span>
                        </div>
                        {item.summary && <div className="app-card-summary">{item.summary}</div>}
                        <div className="app-card-foot">
                          <span className="app-card-meta">作者：{item.author || '社区创作者'}</span>
                          <div style={{ display: 'inline-flex', gap: 6 }}>
                            {isInst && mid && !coreMascotSet.has(mid) && (
                              <UiButton
                                variant="ghost"
                                size="sm"
                                title="卸载"
                                disabled={busy}
                                onClick={() => void handleUninstallWorkshopMascot(mid, item.name)}
                              >
                                <Trash2 size={13} />
                              </UiButton>
                            )}
                            {isInst && mid ? (
                              <UiButton
                                variant={isCur ? 'outline' : 'primary'}
                                size="sm"
                                disabled={busy}
                                onClick={() => void handleSelect3DHero(mid, item.name, item.summary)}
                              >
                                {isCur ? '使用中' : '启用'}
                              </UiButton>
                            ) : (
                              <UiButton
                                variant="primary"
                                size="sm"
                                disabled={busy}
                                onClick={() => void handleInstallWorkshopMascot(item)}
                              >
                                安装并启用
                              </UiButton>
                            )}
                          </div>
                        </div>
                      </div>
                    </article>
                  );
                })}
              </div>
            )}
          </div>
        )}
      </section>

      <div className="diy-disclosure">
        <button
          type="button"
          className="diy-disclosure-sum"
          aria-expanded={diagOpen}
          onClick={() => setDiagOpen((v) => !v)}
        >
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            <Radio size={14} strokeWidth={1.9} />
            <span>事件桥诊断与模拟测试（进阶）</span>
            <UiBadge variant="compound" prefix="订阅端" mono tone="neutral">{petStatus?.subscribers ?? 0}</UiBadge>
          </span>
          {diagOpen ? <ChevronUp size={15} /> : <ChevronDown size={15} />}
        </button>

        {diagOpen && (
          <div className="diy-disclosure-body">
            <div className="diy-actions-row" style={{ justifyContent: 'space-between' }}>
              <div className="diy-actions-row">
                {SIM_EVENTS.map((ev) => (
                  <UiButton
                    key={ev.kind}
                    variant="outline"
                    size="sm"
                    loading={emittingKind === ev.kind}
                    onClick={() => void handleEmitTest(ev)}
                  >
                    {emittingKind !== ev.kind && <Zap size={13} strokeWidth={1.9} />}
                    <span>测试 · {ev.label}</span>
                  </UiButton>
                ))}
              </div>
              <UiButton variant="ghost" size="sm" onClick={() => void loadPetStatus()}>
                <RefreshCw size={13} strokeWidth={1.9} />
                <span>刷新</span>
              </UiButton>
            </div>

            <div className="diy-event-feed">
              {(petStatus?.recentEvents ?? []).length === 0 ? (
                <div style={{ fontSize: 12.5, color: 'var(--ui-muted)', padding: '6px 2px' }}>
                  暂无近期事件，点击上方按钮可实时测试桌宠气泡
                </div>
              ) : (
                [...(petStatus?.recentEvents ?? [])].reverse().map((ev, idx) => (
                  <div key={ev.id || idx} className="diy-event-row">
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                      <UiBadge variant="quiet" mono tone="neutral">{ev.kind}</UiBadge>
                      <span style={{ fontWeight: 550, color: 'var(--ui-text)' }}>{ev.title || ev.kind}</span>
                      {ev.message && (
                        <span style={{ color: 'var(--ui-muted)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                          {ev.message}
                        </span>
                      )}
                    </div>
                    <span className="diy-field-meta" style={{ flexShrink: 0 }}>
                      {ev.time || (ev.ts ? new Date(ev.ts).toLocaleTimeString('zh-CN', { hour12: false }) : '')}
                    </span>
                  </div>
                ))
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
