import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Blocks,
  Brain,
  ChevronRight,
  ShieldCheck,
  Sparkles,
} from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { apiGet, apiPost } from '@/lib/api';
import { AI_SQUAD_PERSONAS, useSkinsStudio } from '@/features/appearance';
import type { ClientCapabilities } from '@/lib/platformOrder';
import { useApp } from '@/store/AppContext';
import type {
  GuardClientEntry,
  GuardStateResponse,
  McpServerItem,
  McpStateResponse,
  PlatformInfo,
} from '@/shared/types';

function isGuardOn(entry: GuardClientEntry | undefined): boolean {
  if (typeof entry === 'boolean') return entry;
  return Boolean(entry?.enabled);
}

function serverHasClient(srv: McpServerItem, clientId: string): boolean {
  if (srv.clients && typeof srv.clients[clientId] === 'boolean') {
    return srv.clients[clientId];
  }
  return Array.isArray(srv.enabledClients) && srv.enabledClients.includes(clientId);
}

export function ClientZoneSummaryStrip({
  platform,
  caps,
}: {
  platform: PlatformInfo;
  caps: ClientCapabilities;
}) {
  const {
    state,
    mcpVersion,
    bumpMcpVersion,
    openPluginSection,
    openMemorySection,
    openDiyItem,
    liveSkinTheme,
    pushToast,
  } = useApp();
  const { skinsState, diy } = useSkinsStudio();

  const [servers, setServers] = useState<McpServerItem[]>([]);
  const [guardData, setGuardData] = useState<GuardStateResponse | null>(null);
  const [busyKey, setBusyKey] = useState('');

  const mcpClientId = caps.mcpClientId;
  const guardClientId = caps.guardClientId;

  const loadPluginState = useCallback(async () => {
    if (!mcpClientId && !guardClientId) return;
    try {
      const [mcpRes, guardRes] = await Promise.all([
        mcpClientId ? apiGet<McpStateResponse>('/api/mcp/state') : Promise.resolve(null),
        guardClientId ? apiGet<GuardStateResponse>('/api/guard/state') : Promise.resolve(null),
      ]);
      if (mcpRes?.servers) setServers(mcpRes.servers);
      if (guardRes) setGuardData(guardRes);
    } catch {
      // non-blocking
    }
  }, [mcpClientId, guardClientId]);

  useEffect(() => {
    void loadPluginState();
  }, [loadPluginState, mcpVersion]);

  const handleToggleMcp = async (srv: McpServerItem, next: boolean) => {
    if (!mcpClientId || busyKey) return;
    setBusyKey(`mcp:${srv.name}`);
    setServers((prev) =>
      prev.map((s) =>
        s.name === srv.name
          ? { ...s, clients: { ...(s.clients ?? {}), [mcpClientId]: next } }
          : s,
      ),
    );
    try {
      await apiPost('/api/mcp/toggle', { name: srv.name, client: mcpClientId, enabled: next });
      bumpMcpVersion();
      pushToast({
        text: `${platform.name} ${next ? '已启用' : '已停用'} ${srv.name}`,
        tone: 'ok',
        durationMs: 2200,
      });
    } catch (err) {
      await loadPluginState();
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  const handleToggleGuard = async (next: boolean) => {
    if (!guardClientId || busyKey) return;
    setBusyKey('guard');
    try {
      const res = await apiPost<GuardStateResponse>('/api/guard/toggle', {
        target: guardClientId,
        enabled: next,
      });
      if (res) setGuardData((prev) => ({ ...(prev ?? {}), ...res }));
      pushToast({
        text: `${platform.name} 安全护栏${next ? '已开启' : '已关闭'}`,
        tone: 'ok',
      });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  const enabledMcpCount = useMemo(
    () => (mcpClientId ? servers.filter((s) => serverHasClient(s, mcpClientId)).length : 0),
    [servers, mcpClientId],
  );

  const syncedSkillsCount = useMemo(
    () =>
      (state?.customSkills ?? []).filter((s) =>
        (s.syncedClients ?? []).some((c) => c.toLowerCase().includes(platform.id.toLowerCase())),
      ).length,
    [state?.customSkills, platform.id],
  );

  const guardEnabled = guardClientId ? isGuardOn(guardData?.clients?.[guardClientId]) : false;

  const activeThemeName = useMemo(() => {
    if (liveSkinTheme?.name) return liveSkinTheme.name;
    const packId = diy.packId || skinsState?.activePack;
    if (!packId) return '默认主题';
    const found = (skinsState?.packs ?? []).find((p) => p.id === packId);
    return found?.name || packId;
  }, [liveSkinTheme?.name, diy.packId, skinsState?.activePack, skinsState?.packs]);

  const activePetName = useMemo(() => {
    if (diy.petType === 'pixel') return '像素桌宠';
    if (diy.petType === 'off' || !diy.mascotEnabled) return '未启用';
    const member = AI_SQUAD_PERSONAS.find((p) => p.id === diy.mascotMember);
    return `3D · ${member?.name || diy.mascotMember || '哈吉米'}`;
  }, [diy.petType, diy.mascotEnabled, diy.mascotMember]);

  const previewServers = servers.slice(0, 5);
  const extraServersCount = Math.max(0, servers.length - previewServers.length);

  return (
    <section className="ohlao-hairline-list wb-summary-strip" aria-label={`${platform.name} 关联能力速览`}>
      {(mcpClientId || guardClientId) && (
        <div className="ohlao-hairline-row wb-summary-row">
          <div className="wb-summary-left">
            <span className="wb-summary-label">
              <Blocks size={14} strokeWidth={1.9} />
              <span>插件与护栏</span>
            </span>
            <div className="wb-summary-chips">
              {mcpClientId && (
                <span className="wb-inline-pill">
                  MCP {enabledMcpCount}/{servers.length}
                </span>
              )}
              {mcpClientId &&
                previewServers.map((srv) => {
                  const on = serverHasClient(srv, mcpClientId);
                  return (
                    <button
                      key={srv.name}
                      type="button"
                      className={`wb-quick-chip${on ? ' is-on' : ''}`}
                      disabled={busyKey === `mcp:${srv.name}`}
                      title={`点击为 ${platform.name} ${on ? '停用' : '启用'} ${srv.name}`}
                      onClick={() => void handleToggleMcp(srv, !on)}
                    >
                      <span className={`ohlao-dot${on ? ' ok' : ''}`} />
                      <span>{srv.name}</span>
                    </button>
                  );
                })}
              {extraServersCount > 0 && (
                <button
                  type="button"
                  className="wb-quick-chip"
                  onClick={() => openPluginSection('mcp')}
                >
                  +{extraServersCount}
                </button>
              )}
              {guardClientId && (
                <button
                  type="button"
                  className={`wb-quick-chip${guardEnabled ? ' is-on' : ''}`}
                  disabled={busyKey === 'guard'}
                  title={`点击${guardEnabled ? '关闭' : '开启'} ${platform.name} 安全护栏`}
                  onClick={() => void handleToggleGuard(!guardEnabled)}
                >
                  <ShieldCheck size={12} strokeWidth={2} />
                  <span>{guardEnabled ? '护栏已开' : '护栏未开'}</span>
                </button>
              )}
              {syncedSkillsCount > 0 && (
                <span className="wb-inline-pill">技能 {syncedSkillsCount}</span>
              )}
            </div>
          </div>
          <div className="wb-summary-acts">
            <UiButton variant="ghost" size="sm" onClick={() => openPluginSection('mcp')}>
              <span>插件库</span>
              <ChevronRight size={13} />
            </UiButton>
          </div>
        </div>
      )}

      {caps.memoryClientId && (
        <div className="ohlao-hairline-row wb-summary-row">
          <div className="wb-summary-left">
            <span className="wb-summary-label">
              <Brain size={14} strokeWidth={1.9} />
              <span>规则与记忆</span>
            </span>
            <div className="wb-summary-chips">
              <span className="wb-inline-pill">统一跨端规则与知识图谱</span>
            </div>
          </div>
          <div className="wb-summary-acts">
            <UiButton variant="ghost" size="sm" onClick={() => openMemorySection('rules')}>
              <span>编辑规则</span>
            </UiButton>
            <UiButton variant="ghost" size="sm" onClick={() => openMemorySection('graph')}>
              <span>记忆图谱</span>
              <ChevronRight size={13} />
            </UiButton>
          </div>
        </div>
      )}

      <div className="ohlao-hairline-row wb-summary-row">
        <div className="wb-summary-left">
          <span className="wb-summary-label">
            <Sparkles size={14} strokeWidth={1.9} />
            <span>装扮与桌宠</span>
          </span>
          <div className="wb-summary-chips">
            <span className="wb-inline-pill">{activeThemeName}</span>
            <span className={`wb-inline-pill${activePetName !== '未启用' ? ' ok' : ''}`}>
              {activePetName}
            </span>
          </div>
        </div>
        <div className="wb-summary-acts">
          {(caps.hasCodexPets || caps.hasAgPixelPets) && (
            <UiButton variant="ghost" size="sm" onClick={() => openDiyItem('pet')}>
              <span>桌宠</span>
            </UiButton>
          )}
          {(caps.hasClaudeHudAndBuddy || caps.hasTerminalHud) && (
            <UiButton variant="ghost" size="sm" onClick={() => openDiyItem('cli-hud')}>
              <span>状态栏</span>
            </UiButton>
          )}
          {caps.hasAgThemeAndSidebar && (
            <UiButton variant="ghost" size="sm" onClick={() => openDiyItem('ag-sidebar')}>
              <span>侧栏</span>
            </UiButton>
          )}
          <UiButton variant="ghost" size="sm" onClick={() => openDiyItem('themes')}>
            <span>外观中心</span>
            <ChevronRight size={13} />
          </UiButton>
        </div>
      </div>
    </section>
  );
}
