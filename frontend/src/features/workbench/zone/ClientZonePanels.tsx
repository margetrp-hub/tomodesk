import React, { useCallback, useEffect, useState } from 'react';
import {
  Blocks,
  FileCode2,
  FolderOpen,
  Plus,
  RefreshCw,
  Save,
  ShieldCheck,
  Sparkles,
} from 'lucide-react';
import { UiButton, UiEmptyState, UiSwitch } from '@ai-design-system/react/core';
import { apiGet, apiPost } from '@/lib/api';
import { describeMcpServer } from '@/lib/mcpFriendly';
import { useApp } from '@/store/AppContext';
import type {
  GuardStateResponse,
  McpServerItem,
  McpStateResponse,
  MemoryRuleTargetReadResponse,
  PlatformInfo,
} from '@/shared/types';
import type { ClientCapabilities } from '@/lib/platformOrder';

const MCP_SUPPORTED = new Set(['claude', 'codex', 'antigravity', 'gemini', 'cursor', 'opencode']);
const GUARD_SUPPORTED = new Set(['claude', 'codex', 'antigravity', 'gemini', 'opencode', 'cursor']);

export function ClientZoneMcpPanel({ platform }: { platform: PlatformInfo }) {
  const { openMcpModal, openPluginSection, pushToast } = useApp();
  const [loading, setLoading] = useState(true);
  const [servers, setServers] = useState<McpServerItem[]>([]);
  const [busyName, setBusyName] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiGet<McpStateResponse>('/api/mcp/state');
      setServers(res.servers ?? []);
    } catch {
      setServers([]);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load, platform.id]);

  const isEnabledForThis = (srv: McpServerItem) => {
    if (srv.clients && typeof srv.clients[platform.id] === 'boolean') {
      return srv.clients[platform.id];
    }
    return Array.isArray(srv.enabledClients) && srv.enabledClients.includes(platform.id);
  };

  const handleToggle = async (srv: McpServerItem, nextEnabled: boolean) => {
    setBusyName(srv.name);
    setServers((prev) =>
      prev.map((item) =>
        item.name === srv.name
          ? { ...item, clients: { ...(item.clients ?? {}), [platform.id]: nextEnabled } }
          : item,
      ),
    );
    try {
      await apiPost('/api/mcp/toggle', {
        name: srv.name,
        client: platform.id,
        enabled: nextEnabled,
      });
      pushToast({
        text: `${nextEnabled ? '已启用' : '已停用'} ${platform.name} 的 ${srv.name}`,
        tone: 'ok',
        durationMs: 2200,
      });
    } catch (err) {
      await load();
      pushToast({ text: `切换失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusyName('');
    }
  };

  if (!MCP_SUPPORTED.has(platform.id)) {
    return (
      <UiEmptyState title={`${platform.name} 暂不支持 MCP 托管`}>
        <UiButton variant="outline" size="sm" onClick={() => openPluginSection('mcp')}>
          前往 MCP 市场
        </UiButton>
      </UiEmptyState>
    );
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <span className="wb-inline-pill ok">
            已启用 {servers.filter((s) => isEnabledForThis(s)).length} / {servers.length}
          </span>
          <span className="wb-inline-pill">{platform.name} 专属开关</span>
        </div>
        <div style={{ display: 'inline-flex', gap: 6 }}>
          <UiButton variant="outline" size="sm" loading={loading} onClick={() => void load()}>
            {!loading && <RefreshCw size={13} />}
            <span>刷新</span>
          </UiButton>
          <UiButton variant="outline" size="sm" onClick={() => openPluginSection('mcp')}>
            <Blocks size={13} />
            <span>MCP 市场</span>
          </UiButton>
          <UiButton variant="primary" size="sm" onClick={() => openMcpModal({ mode: 'add' })}>
            <Plus size={13} />
            <span>添加 MCP</span>
          </UiButton>
        </div>
      </div>

      {servers.length === 0 && !loading ? (
        <UiEmptyState title="尚未装配任何 MCP 工具">
          <UiButton variant="primary" size="sm" onClick={() => openPluginSection('mcp')}>
            去精选市场一键装
          </UiButton>
        </UiEmptyState>
      ) : (
        <div className="wb-list">
          {[...servers]
            .sort((a, b) => {
              const aOn = isEnabledForThis(a) ? 1 : 0;
              const bOn = isEnabledForThis(b) ? 1 : 0;
              if (bOn !== aOn) return bOn - aOn;
              return a.name.localeCompare(b.name);
            })
            .map((srv) => {
              const on = isEnabledForThis(srv);
              const friendly = describeMcpServer(srv);
              return (
                <div key={srv.name} className={`wb-row${on ? ' is-active' : ''}`}>
                  <div className="wb-row-main">
                    <div className="wb-row-top">
                      <span className={`ohlao-dot${on ? ' ok' : ''}`} />
                      <span className="wb-row-title">{friendly.title}</span>
                      <span className="wb-inline-pill">{friendly.kindLabel}</span>
                    </div>
                    <div className="wb-row-meta">{friendly.desc}</div>
                  </div>
                  <div className="wb-row-acts">
                    <UiButton
                      variant="outline"
                      size="sm"
                      onClick={() => openMcpModal({ mode: 'edit', server: srv })}
                    >
                      编辑
                    </UiButton>
                    <UiSwitch
                      label={on ? '已开启' : '未开启'}
                      checked={on}
                      disabled={busyName === srv.name}
                      onCheckedChange={(checked) => void handleToggle(srv, checked)}
                      aria-label={`切换 ${friendly.title}`}
                    />
                  </div>
                </div>
              );
            })}
        </div>
      )}
    </div>
  );
}

export function ClientZoneRulesPanel({ platform }: { platform: PlatformInfo }) {
  const { openPluginSection, openMemorySection, pushToast } = useApp();
  const [loading, setLoading] = useState(true);
  const [ruleData, setRuleData] = useState<MemoryRuleTargetReadResponse | null>(null);
  const [draft, setDraft] = useState('');
  const [saving, setSaving] = useState(false);
  const [guardOn, setGuardOn] = useState(false);
  const [guardBusy, setGuardBusy] = useState(false);

  const hasGuard = GUARD_SUPPORTED.has(platform.id);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiGet<MemoryRuleTargetReadResponse>(
        `/api/memory/rules/read?target=${encodeURIComponent(platform.id)}`,
      );
      if (res && res.ok !== false) {
        setRuleData(res);
        setDraft(res.rawContent ?? '');
      }
      if (hasGuard) {
        const gs = await apiGet<GuardStateResponse>('/api/guard/state');
        const entry = gs.clients?.[platform.id];
        setGuardOn(typeof entry === 'boolean' ? entry : Boolean(entry?.enabled));
      }
    } catch {
      setRuleData(null);
    } finally {
      setLoading(false);
    }
  }, [platform.id, hasGuard]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleSaveRule = async () => {
    setSaving(true);
    try {
      await apiPost('/api/memory/rules/write-target', {
        target: platform.id,
        content: draft,
      });
      pushToast({ text: `已保存 ${platform.name} 本地规则文件`, tone: 'ok' });
      await load();
    } catch (err) {
      pushToast({ text: `保存失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setSaving(false);
    }
  };

  const handleToggleGuard = async (next: boolean) => {
    setGuardBusy(true);
    setGuardOn(next);
    try {
      await apiPost('/api/guard/toggle', { target: platform.id, enabled: next });
      pushToast({
        text: `${next ? '已开启' : '已关闭'} ${platform.name} 高危命令安全护栏`,
        tone: 'ok',
      });
    } catch (err) {
      setGuardOn(!next);
      pushToast({ text: `切换失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setGuardBusy(false);
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
      {hasGuard && (
        <div className="wb-row">
          <div className="wb-row-main">
            <div className="wb-row-top">
              <ShieldCheck size={14} style={{ color: guardOn ? 'var(--ui-success)' : 'var(--ui-muted)' }} />
              <span className="wb-row-title">高危命令安全护栏</span>
              <span className={`wb-inline-pill${guardOn ? ' ok' : ''}`}>{guardOn ? '防护中' : '未开启'}</span>
            </div>
            <div className="wb-row-meta">拦截 rm -rf / git push --force / DROP DATABASE 等破坏性操作</div>
          </div>
          <div className="wb-row-acts">
            <UiSwitch
              label={guardOn ? '已开启' : '未开启'}
              checked={guardOn}
              disabled={guardBusy}
              onCheckedChange={(v) => void handleToggleGuard(v)}
              aria-label="安全护栏开关"
            />
          </div>
        </div>
      )}

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12.5, color: 'var(--ui-muted)' }}>
          <FileCode2 size={14} />
          <span className="wb-mono">{ruleData?.path || `${platform.name} 规则文件`}</span>
        </div>
        <div style={{ display: 'inline-flex', gap: 6 }}>
          {ruleData?.path && (
            <UiButton
              variant="outline"
              size="sm"
              onClick={() => void apiPost('/api/memory/rules/open', { target: platform.id })}
            >
              <FolderOpen size={13} />
              <span>打开位置</span>
            </UiButton>
          )}
          <UiButton variant="primary" size="sm" loading={saving} disabled={loading} onClick={() => void handleSaveRule()}>
            {!saving && <Save size={13} />}
            <span>保存规则</span>
          </UiButton>
        </div>
      </div>

      <textarea
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        placeholder={`直接编写 ${platform.name} 的长期协作规则（保存后立即生效）…`}
        style={{
          width: '100%',
          minHeight: 280,
          resize: 'vertical',
          padding: '12px 14px',
          borderRadius: 10,
          border: '1px solid var(--ui-border)',
          background: 'var(--ui-surface)',
          color: 'var(--ui-text)',
          fontFamily: "ui-monospace, 'Cascadia Mono', Consolas, monospace",
          fontSize: 12.5,
          lineHeight: 1.6,
          boxSizing: 'border-box',
        }}
      />
    </div>
  );
}

export function ClientZoneCustomizePanel({
  platform,
  caps,
}: {
  platform: PlatformInfo;
  caps: ClientCapabilities;
}) {
  const { openDiyItem } = useApp();

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      <div className="wb-row">
        <div className="wb-row-main">
          <div className="wb-row-top">
            <Sparkles size={14} style={{ color: 'var(--ui-accent)' }} />
            <span className="wb-row-title">全屏桌宠与主题配色</span>
          </div>
          <div className="wb-row-meta">
            为 {platform.name} 统一下发配色主题、字体光标，或切换 3D / 像素桌宠
          </div>
        </div>
        <div className="wb-row-acts">
          <UiButton variant="outline" size="sm" onClick={() => openDiyItem('themes')}>
            切换主题
          </UiButton>
          <UiButton variant="primary" size="sm" onClick={() => openDiyItem('pet')}>
            桌宠设置
          </UiButton>
        </div>
      </div>

      {platform.id === 'antigravity' && (
        <div className="wb-row">
          <div className="wb-row-main">
            <div className="wb-row-top">
              <span className="wb-row-title">Antigravity 专属侧栏与 .agtheme</span>
            </div>
            <div className="wb-row-meta">定制 Antigravity 动态侧栏、主题包导出与投稿</div>
          </div>
          <div className="wb-row-acts">
            <UiButton variant="outline" size="sm" onClick={() => openDiyItem('ag-sidebar')}>
              打开侧栏定制
            </UiButton>
          </div>
        </div>
      )}

      {(caps.hasTerminalHud || caps.hasClaudeHudAndBuddy) && (
        <div className="wb-row">
          <div className="wb-row-main">
            <div className="wb-row-top">
              <span className="wb-row-title">终端状态栏 HUD</span>
            </div>
            <div className="wb-row-meta">在终端底部实时展示余额、模型与上下文进度</div>
          </div>
          <div className="wb-row-acts">
            <UiButton variant="outline" size="sm" onClick={() => openDiyItem('cli-hud')}>
              配置状态栏
            </UiButton>
          </div>
        </div>
      )}
    </div>
  );
}
