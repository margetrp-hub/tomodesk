import React, { useMemo, useState } from 'react';
import {
  ArrowLeft,
  Bell,
  Image,
  Layers,
  Palette,
  Play,
  RefreshCw,
  Sparkles,
  Type,
  Upload,
} from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { CollapsibleSidebar, type SidebarNavItem } from '@/components/CollapsibleSidebar';
import { CompactTargetPicker, type TargetScopeFilter } from '@/components/diy/CompactTargetPicker';
import { SkinApplyReceiptBar } from '@/components/diy/SkinApplyReceiptBar';
import { WallpapersPanel } from '@/components/diy/WallpapersPanel';
import { PalettesPanel } from '@/components/diy/PalettesPanel';
import { SplashPanel } from '@/components/diy/SplashPanel';
import { EditorFeelPanel } from '@/components/diy/EditorFeelPanel';
import { MascotPanel } from '@/components/diy/MascotPanel';
import { AgThemePanel } from '@/components/diy/AgThemePanel';
import { StatuslineSoundPanel } from '@/components/diy/StatuslineSoundPanel';
import { useSkinsStudio } from '@/components/diy/diyStore';
import { useApp } from '@/store/AppContext';
import './DiyStudioPage.css';

const DIY_NAV_DEFS: Array<{
  id: string;
  label: string;
  sub: string;
  scopeBadge?: string;
  pickerScope?: TargetScopeFilter;
  icon: typeof Image;
}> = [
  { id: 'wallpapers', label: '壁纸与背景', sub: '桌面端与终端', pickerScope: 'wallpaper', icon: Image },
  { id: 'palettes', label: '配色微调', sub: '吸色与自定义色板', pickerScope: 'theme', icon: Palette },
  { id: 'splash', label: '启动动画', sub: '桌面开屏与横幅', pickerScope: 'splash', icon: Play },
  { id: 'editor', label: '字体与光标', sub: 'IDE 与终端', pickerScope: 'editor', icon: Type },
  { id: 'mascot', label: '全端看板娘', sub: '悬浮桌宠与互动', scopeBadge: '全端通用', icon: Sparkles },
  { id: 'statusline', label: '状态栏与提示音', sub: '终端 HUD 与音效', scopeBadge: '终端与音效', icon: Bell },
  { id: 'agtheme', label: '侧栏装饰与导出', sub: 'Antigravity 侧栏与打包', scopeBadge: '仅 Antigravity', icon: Layers },
];

export function DiyStudioPage({ onBack }: { onBack?: () => void }) {
  const {
    diyItem,
    setDiyItem,
    setAppearanceView,
    sidebarCollapsed,
    toggleSidebarCollapsed,
    setWorkshopPublishOpen,
  } = useApp();
  const { skinsState, hooksState, diy, lastReceipt, refreshAll } = useSkinsStudio();
  const [refreshing, setRefreshing] = useState(false);

  const navItems = useMemo<SidebarNavItem[]>(() => {
    const scopes = skinsState?.activeScopes ?? {};
    return DIY_NAV_DEFS.map((def) => {
      const Icon = def.icon;
      let dotTone: SidebarNavItem['dotTone'] = '';
      if (def.id === 'wallpapers' && (skinsState?.activeWallpaperId || diy.wallpaperUrl)) dotTone = 'ok';
      if (def.id === 'palettes' && (scopes.theme || skinsState?.activePack)) dotTone = 'ok';
      if (def.id === 'splash' && (skinsState?.activeSplashId || diy.splashEnabled)) dotTone = 'ok';
      if (def.id === 'editor' && (scopes.editor || diy.fontFamily || diy.smoothCursor)) dotTone = 'ok';
      if (def.id === 'mascot' && diy.mascotEnabled) dotTone = 'ok';
      if (def.id === 'agtheme' && diy.chatColumnStyle && diy.chatColumnStyle !== 'none') dotTone = 'ok';
      if (def.id === 'statusline' && (hooksState?.statusline?.enabled || diy.soundEnabled)) dotTone = 'ok';

      return {
        id: def.id,
        label: def.label,
        sub: def.sub,
        icon: <Icon size={14} strokeWidth={1.9} />,
        dotTone,
      };
    });
  }, [skinsState, hooksState, diy]);

  const activeDef = DIY_NAV_DEFS.find((x) => x.id === diyItem) ?? DIY_NAV_DEFS[0];
  const activePackName = useMemo(() => {
    const id = diy.packId || skinsState?.activePack;
    const found = (skinsState?.packs ?? []).find((p) => p.id === id);
    return found?.name || id || '';
  }, [diy.packId, skinsState?.activePack, skinsState?.packs]);

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      await refreshAll();
    } finally {
      setRefreshing(false);
    }
  };

  const handleBack = () => {
    if (onBack) onBack();
    else setAppearanceView('themes');
  };

  return (
    <div className="ohlao-split">
      <CollapsibleSidebar
        title="DIY 改造"
        countLabel={`${navItems.length} 项`}
        collapsed={sidebarCollapsed}
        onToggleCollapse={toggleSidebarCollapsed}
        items={navItems}
        activeId={activeDef.id}
        onSelect={setDiyItem}
        ariaLabel="DIY 单项改造导航"
        footer={
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            <UiButton
              variant="outline"
              size="sm"
              block={!sidebarCollapsed}
              title="将当前 DIY 配置脱敏投稿至创意工坊"
              onClick={() => setWorkshopPublishOpen(true)}
            >
              <Upload size={13} strokeWidth={1.9} />
              {!sidebarCollapsed && <span>投稿当前配置</span>}
            </UiButton>
          </div>
        }
      />

      <main className="ohlao-inset-pane" aria-label={activeDef.label}>
        <div className="diy-stage-head">
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8, minWidth: 0, flexWrap: 'wrap' }}>
            <UiButton variant="outline" size="sm" onClick={handleBack}>
              <ArrowLeft size={13} strokeWidth={2} />
              <span>返回外观</span>
            </UiButton>
            <h2 className="diy-stage-title">
              <span>{activeDef.label}</span>
              {activeDef.scopeBadge && (
                <UiBadge variant="quiet" tone={activeDef.id === 'agtheme' ? 'info' : 'neutral'}>
                  {activeDef.scopeBadge}
                </UiBadge>
              )}
              {activePackName && activeDef.id !== 'mascot' && activeDef.id !== 'statusline' && (
                <UiBadge variant="quiet" tone="neutral">{activePackName}</UiBadge>
              )}
            </h2>
          </div>
          <UiButton variant="ghost" size="sm" loading={refreshing} onClick={() => void handleRefresh()}>
            {!refreshing && <RefreshCw size={13} strokeWidth={1.9} />}
            <span>刷新状态</span>
          </UiButton>
        </div>

        {activeDef.pickerScope && <CompactTargetPicker scopeFilter={activeDef.pickerScope} />}
        <SkinApplyReceiptBar items={lastReceipt} />

        <div className="diy-stage-body">
          {activeDef.id === 'wallpapers' && <WallpapersPanel />}
          {activeDef.id === 'palettes' && <PalettesPanel />}
          {activeDef.id === 'splash' && <SplashPanel />}
          {activeDef.id === 'editor' && <EditorFeelPanel />}
          {activeDef.id === 'mascot' && <MascotPanel />}
          {activeDef.id === 'statusline' && <StatuslineSoundPanel />}
          {activeDef.id === 'agtheme' && <AgThemePanel />}
        </div>
      </main>
    </div>
  );
}
