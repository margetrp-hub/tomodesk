import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Blocks,
  Plus,
  RefreshCw,
  Server,
  ShieldCheck,
  Store,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  GuardClientEntry,
  GuardStateResponse,
  McpServerItem,
  McpStateResponse,
  PlatformInfo,
} from '@/shared/types';

const GUARD_DESC: Record<'claude' | 'codex' | 'gemini', string> = {
  claude: 'PreToolUse Hook · 退出码 2 硬拦截高危命令与密钥泄露',
  codex: 'AGENTS.md 无损标记块安全护栏',
  gemini: 'GEMINI.md 无损标记块安全护栏',
};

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

export function ClientZonePluginsTab({
  platform,
  mcpClientId,
  guardClientId,
}: {
  platform: PlatformInfo;
  mcpClientId?: string;
  guardClientId?: 'claude' | 'codex' | 'gemini';
}) {
  const {
    state,
    mcpVersion,
    bumpMcpVersion,
    openMcpModal,
    openPluginSection,
    pushToast,
  } = useApp();

  const [servers, setServers] = useState<McpServerItem[]>([]);
  const [mcpLoading, setMcpLoading] = useState(false);
  const [guardData, setGuardData] = useState<GuardStateResponse | null>(null);
  const [busyKey, setBusyKey] = useState('');

  const loadData = useCallback(async () => {
    setMcpLoading(true);
    try {
      const [mcpRes, guardRes] = await Promise.all([
        mcpClientId ? apiGet<McpStateResponse>('/api/mcp/state') : Promise.resolve(null),
        guardClientId ? apiGet<GuardStateResponse>('/api/guard/state') : Promise.resolve(null),
      ]);
      if (mcpRes?.servers) setServers(mcpRes.servers);
      if (guardRes) setGuardData(guardRes);
    } catch {
      // non-blocking
    } finally {
      setMcpLoading(false);
    }
  }, [mcpClientId, guardClientId]);

  useEffect(() => {
    void loadData();
  }, [loadData, mcpVersion]);

  const handleToggleMcp = async (srv: McpServerItem, next: boolean) => {
    if (!mcpClientId) return;
    const key = `mcp:${srv.name}`;
    setBusyKey(key);
    // 0ms optimistic toggle
    setServers((prev) =>
      prev.map((s) =>
        s.name === srv.name
          ? {
              ...s,
              clients: { ...(s.clients ?? {}), [mcpClientId]: next },
            }
          : s,
      ),
    );
    try {
      await apiPost('/api/mcp/toggle', {
        name: srv.name,
        client: mcpClientId,
        enabled: next,
      });
      bumpMcpVersion();
      pushToast({
        text: `${platform.name} ${next ? '已启用' : '已停用'} MCP「${srv.name}」`,
        tone: 'ok',
        durationMs: 2200,
      });
    } catch (err) {
      await loadData();
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  const handleToggleGuard = async (next: boolean) => {
    if (!guardClientId) return;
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

  const localPlugins = useMemo(
    () => (state?.clientPlugins ?? []).filter((p) => p.clientId === platform.id),
    [state?.clientPlugins, platform.id],
  );

  const syncedSkills = useMemo(
    () =>
      (state?.customSkills ?? []).filter((s) =>
        (s.syncedClients ?? []).some((c) => c.toLowerCase().includes(platform.id.toLowerCase())),
      ),
    [state?.customSkills, platform.id],
  );

  const enabledMcpCount = useMemo(
    () => (mcpClientId ? servers.filter((s) => serverHasClient(s, mcpClientId)).length : 0),
    [servers, mcpClientId],
  );

  const guardEnabled = guardClientId ? isGuardOn(guardData?.clients?.[guardClientId]) : false;

  return (
    <div className="cz-stack">
      {/* Guard card if supported by this client */}
      {guardClientId && (
        <section className="cz-card-bar">
          <div className="cz-card-bar-meta">
            <div className="cz-card-bar-title">
              <ShieldCheck size={15} strokeWidth={1.9} />
              <span>{platform.name} 安全护栏</span>
              <UiBadge variant="dot" tone={guardEnabled ? 'success' : 'neutral'}>
                {guardEnabled ? '已开启' : '未开启'}
              </UiBadge>
            </div>
            <div className="cz-card-bar-sub">{GUARD_DESC[guardClientId]}</div>
          </div>
          <div className="cz-btn-row">
            <UiButton
              variant={guardEnabled ? 'outline' : 'primary'}
              size="sm"
              loading={busyKey === 'guard'}
              onClick={() => void handleToggleGuard(!guardEnabled)}
            >
              {guardEnabled ? '停用护栏' : '一键开启'}
            </UiButton>
            <UiButton variant="ghost" size="sm" onClick={() => openPluginSection('guard')}>
              规则与测试
            </UiButton>
          </div>
        </section>
      )}

      {/* Client-scoped MCP List */}
      {mcpClientId && (
        <section className="cz-section">
          <div className="cz-section-head">
            <div className="cz-section-title">
              <Server size={14} strokeWidth={1.9} />
              <span>{platform.name} 的 MCP 服务器</span>
              <UiBadge variant="quiet" tone="info">
                已启 {enabledMcpCount} / {servers.length}
              </UiBadge>
            </div>
            <div className="cz-btn-row">
              <UiButton variant="ghost" size="sm" loading={mcpLoading} onClick={() => void loadData()}>
                {!mcpLoading && <RefreshCw size={13} />}
              </UiButton>
              <UiButton variant="outline" size="sm" onClick={() => openPluginSection('mcp')}>
                <Store size={13} />
                <span>逛 MCP 市场</span>
              </UiButton>
              <UiButton variant="primary" size="sm" onClick={() => openMcpModal({ mode: 'add' })}>
                <Plus size={13} />
                <span>新增 MCP</span>
              </UiButton>
            </div>
          </div>

          {servers.length === 0 && !mcpLoading ? (
            <UiEmptyState title="尚未添加 MCP 服务器">
              <UiButton variant="primary" size="sm" onClick={() => openPluginSection('mcp')}>
                去 MCP 市场挑选
              </UiButton>
            </UiEmptyState>
          ) : (
            <div className="ohlao-hairline-list">
              {servers.map((srv) => {
                const enabled = serverHasClient(srv, mcpClientId);
                return (
                  <div key={srv.name} className={`ohlao-hairline-row${enabled ? ' is-active' : ''}`}>
                    <div className="wb-row-main">
                      <div className="wb-row-top">
                        <span className={`ohlao-dot${enabled ? ' ok' : ''}`} />
                        <span className="wb-row-title">{srv.name}</span>
                        <span className="wb-inline-pill">{srv.transport || 'stdio'}</span>
                      </div>
                      <div className="wb-row-meta">
                        <span className="wb-mono">
                          {srv.transport === 'http' || srv.transport === 'sse'
                            ? srv.url
                            : [srv.command, ...(srv.args ?? [])].filter(Boolean).join(' ')}
                        </span>
                      </div>
                    </div>
                    <div className="wb-row-acts">
                      <UiButton
                        variant={enabled ? 'outline' : 'primary'}
                        size="sm"
                        loading={busyKey === `mcp:${srv.name}`}
                        onClick={() => void handleToggleMcp(srv, !enabled)}
                      >
                        {enabled ? '已启用' : '启用'}
                      </UiButton>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </section>
      )}

      {/* Client local plugins & skills */}
      <section className="cz-section">
        <div className="cz-section-head">
          <div className="cz-section-title">
            <Blocks size={14} strokeWidth={1.9} />
            <span>本端已装插件与 Skills</span>
            <UiBadge variant="quiet" tone="neutral">{localPlugins.length + syncedSkills.length}</UiBadge>
          </div>
          <UiButton variant="outline" size="sm" onClick={() => openPluginSection('skills')}>
            <Store size={13} />
            <span>Skills 市场</span>
          </UiButton>
        </div>

        {localPlugins.length === 0 && syncedSkills.length === 0 ? (
          <div className="cz-quiet-note">
            当前未扫描到 {platform.name} 专属扩展，可前往「插件库 & 开放工坊」浏览并按端分发。
          </div>
        ) : (
          <div className="ohlao-hairline-list">
            {localPlugins.map((pl) => (
              <div key={pl.id} className="ohlao-hairline-row">
                <div className="wb-row-main">
                  <div className="wb-row-top">
                    <span className="wb-row-title">{pl.name}</span>
                    {pl.version && <span className="wb-inline-pill">v{pl.version}</span>}
                  </div>
                  {pl.desc && <div className="wb-row-meta">{pl.desc}</div>}
                </div>
              </div>
            ))}
            {syncedSkills.map((sk) => (
              <div key={sk.name} className="ohlao-hairline-row">
                <div className="wb-row-main">
                  <div className="wb-row-top">
                    <span className="wb-row-title">{sk.title || sk.name}</span>
                    <span className="wb-inline-pill">Skill</span>
                  </div>
                  {(sk.desc || sk.description) && (
                    <div className="wb-row-meta">{sk.desc || sk.description}</div>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
