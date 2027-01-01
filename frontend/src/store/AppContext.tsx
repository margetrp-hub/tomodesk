import React from 'react';
import {
  AppDataProvider,
  useAppData,
  type AppDataContextValue,
  type ShellRuntimeMode,
} from '@/app/providers/AppDataProvider';
import { NavigationProvider, useNavigation, type NavigationContextValue } from '@/app/providers/NavigationProvider';
import {
  OverlayFeedbackProvider,
  useOverlayFeedback,
  type CcsKeyModalState,
  type CostAuditModalState,
  type CloudAccountModalState,
  type McpModalState,
  type OfficialModalState,
  type OverlayFeedbackContextValue,
  type SessionReplayItemRef,
  type SessionReplayModalState,
  type SettingsModalState,
  type ToastItem,
} from '@/app/providers/OverlayFeedbackProvider';
import {
  ThemeAppearanceProvider,
  useThemeAppearance,
  type ThemeAppearanceContextValue,
} from '@/app/providers/ThemeAppearanceProvider';

export type {
  ToastItem,
  CcsKeyModalState,
  CostAuditModalState,
  OfficialModalState,
  CloudAccountModalState,
  SettingsModalState,
  SessionReplayItemRef,
  SessionReplayModalState,
  McpModalState,
};

export { useAppData, useNavigation, useOverlayFeedback, useThemeAppearance };

export type AppContextValue = NavigationContextValue &
  ThemeAppearanceContextValue &
  OverlayFeedbackContextValue &
  AppDataContextValue;

/**
 * Composes the 4 decoupled domain providers (Theme -> Navigation -> OverlayFeedback -> AppData).
 * Components can subscribe to granular hooks (`useNavigation`, `useThemeAppearance`,
 * `useOverlayFeedback`, `useAppData`) or use the `useApp` facade.
 */
export function AppProvider({
  children,
  shellMode = 'main',
}: {
  children: React.ReactNode;
  shellMode?: ShellRuntimeMode;
}) {
  return (
    <ThemeAppearanceProvider>
      <NavigationProvider>
        <OverlayFeedbackProvider>
          <AppDataProvider shellMode={shellMode}>{children}</AppDataProvider>
        </OverlayFeedbackProvider>
      </NavigationProvider>
    </ThemeAppearanceProvider>
  );
}

export function useApp(): AppContextValue {
  const nav = useNavigation();
  const theme = useThemeAppearance();
  const overlay = useOverlayFeedback();
  const data = useAppData();
  return { ...nav, ...theme, ...overlay, ...data };
}
