import React, { Suspense, lazy, useEffect, useMemo, useRef } from 'react';
import {
  UiBottomNav,
  UiTheme,
  type BottomNavItem,
  type BottomNavKineticVariant,
} from '@ai-design-system/react/core';
import { observeScrollPause } from '@ai-design-system/effects';
import { installFloatingViewportGuard } from '@/lib/floatingViewportGuard';
import { AppProvider, useApp } from '@/store/AppContext';
import { isWarmDesktopSurface } from '@/app/providers/ThemeAppearanceProvider';
import type { AppearancePrefs, TopTabId } from '@/shared/types';
import {
  CommandPaletteModal,
  DeeplinkModal,
  MainRailSidebar,
  MiniCockpitView,
  SettingsModal,
  StatusBar,
  TitleBar,
  ToastHost,
  TrayPopover,
  UpdatePromptModal,
} from '@/features/shell';
import {
  AgentHomePage,
  CcsKeyModal,
  CloudAccountModal,
  InstallAppsModal,
  OfficialAccountModal,
  ProvidersPage,
  WorkbenchPage,
} from '@/features/workbench';

// Lazy-split heavy feature barrels so initial boot & tray/pet WebViews never parse unused pages
const UsageQuotaPage = lazy(() =>
  import('@/features/usage').then((m) => ({ default: m.UsageQuotaPage })),
);
const LocalProxyDrawer = lazy(() =>
  import('@/features/usage').then((m) => ({ default: m.LocalProxyDrawer })),
);
const SessionReplayModal = lazy(() =>
  import('@/features/usage').then((m) => ({ default: m.SessionReplayModal })),
);
const PluginsPage = lazy(() =>
  import('@/features/plugins').then((m) => ({ default: m.PluginsPage })),
);
const McpServerModal = lazy(() =>
  import('@/features/plugins').then((m) => ({ default: m.McpServerModal })),
);
const MemoryPage = lazy(() =>
  import('@/features/memory').then((m) => ({ default: m.MemoryPage })),
);
const AppearancePage = lazy(() =>
  import('@/features/appearance').then((m) => ({ default: m.AppearancePage })),
);
const FloatingMascot = lazy(() =>
  import('@/features/appearance').then((m) => ({ default: m.FloatingMascot })),
);
const WorkshopPublishModal = lazy(() =>
  import('@/features/appearance').then((m) => ({ default: m.WorkshopPublishModal })),
);
const CostAuditModal = lazy(() =>
  import('@/features/costaudit').then((m) => ({ default: m.CostAuditModal })),
);

// Same IA as desktop sidebar: 应用 / 供应商 / 用量 / 扩展 / 设置
const COMPACT_NAV_ITEMS: ReadonlyArray<BottomNavItem> = [
  { id: 'main', label: '应用', icon: 'home' },
  { id: 'providers', label: '供应商', icon: 'sparkles' },
  { id: 'usage', label: '用量', icon: 'chart' },
  { id: 'plugins', label: '扩展', icon: 'layers' },
  { id: 'settings', label: '设置', icon: 'settings' },
];

function resolveCompactDockVariant(appearance: AppearancePrefs): BottomNavKineticVariant {
  if (appearance.design === 'ios') return 'frosted-lens';
  if (appearance.pack === 'frost-gold' || appearance.palette === 'black-gold') return 'spotlight';
  if (appearance.design === 'obsidian') return 'notch-island';
  if (
    appearance.design === 'astryx' ||
    appearance.design === 'bento' ||
    appearance.design === 'atelier'
  ) {
    return 'expand-pill';
  }
  return 'elastic-line';
}

function ShellView() {
  const {
    activeTab,
    setActiveTab,
    agentView,
    openAgentHome,
    openClientZone,
    usageSubTab,
    memorySection,
    appearanceView,
    setAppearanceView,
    openDiyItem,
    openSettingsModal,
    settingsModal,
    commandPaletteOpen,
    installAppsOpen,
    ccsKeyModal,
    costAuditModal,
    officialModal,
    mcpModal,
    cloudAccountModal,
    sessionReplayModal,
    workshopPublishOpen,
    updatePromptOpen,
    localProxyDrawerOpen,
    miniMode,
    appearance,
    resolvedMode,
    liveWallpaper,
  } = useApp();
  const mainStageRef = useRef<HTMLDivElement | null>(null);

  // Idle-preload primary route chunks right after first paint so tab switching is 0ms instant
  useEffect(() => {
    const preload = () => {
      void import('@/features/workbench');
      void import('@/features/usage');
      void import('@/features/memory');
      void import('@/features/plugins');
      void import('@/features/appearance');
    };
    const w = window as unknown as {
      requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number;
      cancelIdleCallback?: (id: number) => void;
    };
    if (typeof w.requestIdleCallback === 'function') {
      const id = w.requestIdleCallback(preload, { timeout: 1800 });
      return () => w.cancelIdleCallback?.(id);
    }
    const timer = window.setTimeout(preload, 900);
    return () => window.clearTimeout(timer);
  }, []);

  useEffect(() => {
    const onTrayNav = (ev: Event) => {
      const detail = (ev as CustomEvent<{ tab?: string; platformId?: string; openSettings?: boolean; diyItem?: string }>).detail;
      if (!detail) return;
      if (detail.openSettings) {
        openSettingsModal('general');
        return;
      }
      if (detail.platformId) {
        openClientZone(detail.platformId);
        return;
      }
      if (detail.tab === 'providers' || detail.tab === 'usage' || detail.tab === 'plugins' || detail.tab === 'memory' || detail.tab === 'enhance') {
        if (detail.tab === 'enhance' && detail.diyItem) {
          openDiyItem(detail.diyItem);
          return;
        }
        setActiveTab(detail.tab);
      } else if (detail.tab === 'main') {
        openAgentHome();
      }
    };
    window.addEventListener('ohlao:tray-nav', onTrayNav);
    return () => window.removeEventListener('ohlao:tray-nav', onTrayNav);
  }, [openSettingsModal, openClientZone, setActiveTab, openAgentHome, openDiyItem]);

  useEffect(() => installFloatingViewportGuard(), []);

  useEffect(() => {
    const cleanups: Array<() => void> = [observeScrollPause(window)];
    const stage = mainStageRef.current;
    if (stage) {
      cleanups.push(observeScrollPause(stage));
      const scrollContainers = stage.querySelectorAll<HTMLElement>(
        '.ohlao-inset-pane, .ohlao-page-scroll, .ins-scroll',
      );
      scrollContainers.forEach((el) => {
        cleanups.push(observeScrollPause(el));
      });
    }
    return () => {
      for (const stop of cleanups) stop();
    };
  }, [activeTab, usageSubTab, memorySection, appearanceView]);

  const fontScale = Number((appearance.fontSize / 14).toFixed(3));
  const compactDockVariant = resolveCompactDockVariant(appearance);

  return (
    <UiTheme
      design={appearance.design as never}
      mode={resolvedMode}
      palette={appearance.palette as never}
      material={appearance.material}
      glassVariant={appearance.glassVariant}
      transparency={appearance.transparency}
      decoration={appearance.decoration as never}
      font={appearance.font as never}
      headingFont={appearance.headingFont as never}
      density={appearance.density}
      buttonFeel={appearance.buttonFeel as never}
      motion={appearance.motion as never}
      scale={fontScale}
      locale="zh-CN"
      data-ui-pack={appearance.pack || undefined}
      data-ui-glass-variant={appearance.glassVariant}
      data-ui-desktop-surface={isWarmDesktopSurface(appearance) ? 'warm-paper' : undefined}
      className={`ohlao-root ohlao-desk-shell${liveWallpaper?.src ? ' has-live-wallpaper' : ''}`}
    >
      {liveWallpaper?.src && (
        <div className="ohlao-live-wp-layer" aria-hidden="true">
          <img
            src={liveWallpaper.src}
            alt=""
            className="ohlao-live-wp-img"
            style={{
              objectFit: (liveWallpaper.fit === 'contain' ? 'contain' : 'cover'),
              opacity: Math.max(0.14, Math.min(0.45, (100 - (liveWallpaper.opacity ?? 82)) / 100 + 0.18)),
            }}
          />
          <div className="ohlao-live-wp-scrim" />
        </div>
      )}
      {miniMode ? (
        <MiniCockpitView />
      ) : (
        <>
          <div ref={mainStageRef} className="ohlao-main-stage">
            <div className="ohlao-split ohlao-shell-split">
              <MainRailSidebar />
              <div className="ohlao-desk-right">
                <TitleBar />
                <div className="ohlao-shell-content ohlao-desk-island">
                  <Suspense fallback={null}>
                    {activeTab === 'main' && (agentView === 'home' ? <AgentHomePage /> : <WorkbenchPage />)}
                    {activeTab === 'providers' && <ProvidersPage />}
                    {activeTab === 'usage' && <UsageQuotaPage />}
                    {activeTab === 'plugins' && <PluginsPage />}
                    {activeTab === 'memory' && <MemoryPage />}
                    {activeTab === 'enhance' && <AppearancePage />}
                  </Suspense>
                </div>
              </div>
            </div>
          </div>

          <div className="ohlao-compact-dock">
            <UiBottomNav
              className="ohlao-compact-dock-nav"
              value={activeTab}
              onValueChange={(next) => {
                if (next === 'settings') {
                  openSettingsModal('general');
                  return;
                }
                const tab = next as TopTabId;
                if (tab === 'main') {
                  openAgentHome();
                  return;
                }
                if (tab === 'enhance') setAppearanceView('themes');
                setActiveTab(tab);
              }}
              items={COMPACT_NAV_ITEMS}
              variant={compactDockVariant}
              label="主工作区导航"
            />
          </div>
        </>
      )}

        <StatusBar />
        <Suspense fallback={null}>
          <FloatingMascot />
        </Suspense>
        <ToastHost />

        {/* On-Demand Lazy Global Overlays (zero mount/RAM overhead when closed) */}
        <Suspense fallback={null}>
          {ccsKeyModal.open && <CcsKeyModal />}
          {costAuditModal.open && <CostAuditModal />}
          {officialModal.open && <OfficialAccountModal />}
          {mcpModal.open && <McpServerModal />}
          {cloudAccountModal.open && <CloudAccountModal />}
          {installAppsOpen && <InstallAppsModal />}
          {settingsModal.open && <SettingsModal />}
          {commandPaletteOpen && <CommandPaletteModal />}
          {sessionReplayModal.open && <SessionReplayModal />}
          {workshopPublishOpen && <WorkshopPublishModal />}
          {updatePromptOpen && <UpdatePromptModal />}
          {localProxyDrawerOpen && <LocalProxyDrawer />}
        </Suspense>
        <DeeplinkModal />
    </UiTheme>
  );
}

function PetOverlayShell() {
  const { appearance, resolvedMode } = useApp();

  useEffect(() => {
    document.documentElement.classList.add('ohlao-pet-overlay-html');
    document.body.classList.add('ohlao-pet-overlay-body');
    return () => {
      document.documentElement.classList.remove('ohlao-pet-overlay-html');
      document.body.classList.remove('ohlao-pet-overlay-body');
    };
  }, []);

  const fontScale = Number((appearance.fontSize / 15).toFixed(3));

  return (
    <UiTheme
      design={appearance.design as never}
      mode={resolvedMode}
      palette={appearance.palette as never}
      material="solid"
      glassVariant="clear"
      transparency={100}
      decoration="none"
      font={appearance.font as never}
      headingFont={appearance.headingFont as never}
      density={appearance.density}
      buttonFeel={appearance.buttonFeel as never}
      motion={appearance.motion as never}
      scale={fontScale}
      locale="zh-CN"
      className="ohlao-pet-overlay-root"
    >
      <Suspense fallback={null}>
        <FloatingMascot overlayMode />
      </Suspense>
    </UiTheme>
  );
}

function TrayPopoverShell() {
  const { appearance, resolvedMode } = useApp();

  useEffect(() => {
    document.documentElement.classList.add('ohlao-pet-overlay-html');
    document.body.classList.add('ohlao-pet-overlay-body');
    return () => {
      document.documentElement.classList.remove('ohlao-pet-overlay-html');
      document.body.classList.remove('ohlao-pet-overlay-body');
    };
  }, []);

  const fontScale = Number((appearance.fontSize / 15).toFixed(3));

  return (
    <UiTheme
      design={appearance.design as never}
      mode={resolvedMode}
      palette={appearance.palette as never}
      material="solid"
      glassVariant="clear"
      transparency={100}
      decoration="none"
      font={appearance.font as never}
      headingFont={appearance.headingFont as never}
      density={appearance.density}
      buttonFeel={appearance.buttonFeel as never}
      motion={appearance.motion as never}
      scale={fontScale}
      locale="zh-CN"
      data-ui-desktop-surface={isWarmDesktopSurface(appearance) ? 'warm-paper' : undefined}
      className="ohlao-tray-popover-root"
    >
      <Suspense fallback={null}>
        <TrayPopover />
      </Suspense>
    </UiTheme>
  );
}

export function App() {
  const shellMode = useMemo<'pet' | 'tray' | 'main'>(() => {
    try {
      const qs = new URLSearchParams(window.location.search);
      if (qs.get('petOverlay') === '1') return 'pet';
      if (qs.get('trayPopover') === '1') return 'tray';
      return 'main';
    } catch {
      return 'main';
    }
  }, []);

  return (
    <AppProvider shellMode={shellMode}>
      {shellMode === 'pet' ? (
        <PetOverlayShell />
      ) : shellMode === 'tray' ? (
        <TrayPopoverShell />
      ) : (
        <ShellView />
      )}
    </AppProvider>
  );
}
