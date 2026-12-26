import React, { useEffect, useMemo, useRef } from 'react';
import {
  UiBottomNav,
  UiTheme,
  UiToastProvider,
  type BottomNavItem,
  type BottomNavKineticVariant,
} from '@ai-design-system/react/core';
import { observeScrollPause } from '@ai-design-system/effects';
import { AppProvider, useApp } from '@/store/AppContext';
import type { AppearancePrefs, TopTabId } from '@/shared/types';
import { TitleBar } from '@/components/TitleBar';
import { MainRailSidebar } from '@/components/MainRailSidebar';
import { StatusBar } from '@/components/StatusBar';
import { ToastHost } from '@/components/ToastHost';
import { FloatingMascot } from '@/components/FloatingMascot';
import { WorkbenchPage } from '@/pages/WorkbenchPage';
import { UsageQuotaPage } from '@/pages/UsageQuotaPage';
import { PluginsPage } from '@/pages/PluginsPage';
import { MemoryPage } from '@/pages/MemoryPage';
import { AppearancePage } from '@/pages/AppearancePage';
import { CcsKeyModal } from '@/components/modals/CcsKeyModal';
import { CostAuditModal } from '@/components/modals/CostAuditModal';
import { OfficialAccountModal } from '@/components/modals/OfficialAccountModal';
import { McpServerModal } from '@/components/modals/McpServerModal';
import { CloudAccountModal } from '@/components/modals/CloudAccountModal';
import { InstallAppsModal } from '@/components/modals/InstallAppsModal';
import { SettingsModal } from '@/components/modals/SettingsModal';
import { CommandPaletteModal } from '@/components/modals/CommandPaletteModal';
import { SessionReplayModal } from '@/components/modals/SessionReplayModal';
import { WorkshopPublishModal } from '@/components/modals/WorkshopPublishModal';
import { UpdatePromptModal } from '@/components/modals/UpdatePromptModal';
import { DeeplinkModal } from '@/components/modals/DeeplinkModal';

const COMPACT_NAV_ITEMS: ReadonlyArray<BottomNavItem> = [
  { id: 'main', label: '工作台', icon: 'home' },
  { id: 'usage', label: '用量', icon: 'chart' },
  { id: 'plugins', label: '插件', icon: 'layers' },
  { id: 'memory', label: '记忆', icon: 'bookmark' },
  { id: 'enhance', label: '外观', icon: 'sparkles' },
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
    usageSubTab,
    memorySection,
    appearanceView,
    setAppearanceView,
    appearance,
    resolvedMode,
    liveWallpaper,
  } = useApp();
  const mainStageRef = useRef<HTMLDivElement | null>(null);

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

  const fontScale = Number((appearance.fontSize / 15).toFixed(3));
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
      className={`ohlao-root${liveWallpaper?.src ? ' has-live-wallpaper' : ''}`}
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
      <UiToastProvider>
        <TitleBar />

        <div ref={mainStageRef} className="ohlao-main-stage">
          <div className="ohlao-split ohlao-shell-split">
            <MainRailSidebar />
            <div className="ohlao-shell-content">
              {activeTab === 'main' && <WorkbenchPage />}
              {activeTab === 'usage' && <UsageQuotaPage />}
              {activeTab === 'plugins' && <PluginsPage />}
              {activeTab === 'memory' && <MemoryPage />}
              {activeTab === 'enhance' && <AppearancePage />}
            </div>
          </div>
        </div>

        <div className="ohlao-compact-dock">
          <UiBottomNav
            className="ohlao-compact-dock-nav"
            value={activeTab}
            onValueChange={(next) => {
              const tab = next as TopTabId;
              if (tab === 'enhance') setAppearanceView('themes');
              setActiveTab(tab);
            }}
            items={COMPACT_NAV_ITEMS}
            variant={compactDockVariant}
            label="主工作区导航"
          />
        </div>

        <StatusBar />
        <FloatingMascot />
        <ToastHost />

        {/* Global Overlays */}
        <CcsKeyModal />
        <CostAuditModal />
        <OfficialAccountModal />
        <McpServerModal />
        <CloudAccountModal />
        <InstallAppsModal />
        <SettingsModal />
        <CommandPaletteModal />
        <SessionReplayModal />
        <WorkshopPublishModal />
        <UpdatePromptModal />
        <DeeplinkModal />
      </UiToastProvider>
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
      <FloatingMascot overlayMode />
    </UiTheme>
  );
}

export function App() {
  const isPetOverlay = useMemo(() => {
    try {
      return new URLSearchParams(window.location.search).get('petOverlay') === '1';
    } catch {
      return false;
    }
  }, []);

  return (
    <AppProvider>
      {isPetOverlay ? <PetOverlayShell /> : <ShellView />}
    </AppProvider>
  );
}
