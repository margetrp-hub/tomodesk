import React, { useEffect, useMemo, useState } from 'react';
import { Check, ChevronDown, ChevronRight, Eye, EyeOff, Plus, Sparkles, Trash2 } from 'lucide-react';
import { UiButton, UiDialog } from '@ai-design-system/react/core';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type { McpClientMeta, McpStateResponse } from '@/shared/types';
import '@/shared/styles/CredentialModals.css';
import './McpServerModal.css';

interface EnvPair {
  id: number;
  key: string;
  value: string;
  hadSecret?: boolean;
  revealed?: boolean;
}

const DEFAULT_CLIENTS: McpClientMeta[] = [
  { id: 'claude', name: 'Claude Code', shortName: 'Claude' },
  { id: 'codex', name: 'Codex', shortName: 'Codex' },
  { id: 'antigravity', name: 'Antigravity', shortName: 'AG' },
  { id: 'gemini', name: 'Gemini CLI', shortName: 'Gemini' },
  { id: 'cursor', name: 'Cursor', shortName: 'Cursor' },
  { id: 'opencode', name: 'OpenCode', shortName: 'OpenCode' },
];

const MCP_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
const SECRET_KW_RE = /(KEY|TOKEN|SECRET|PASS|AUTH|CRED)/i;

function isSecretKey(k: string): boolean {
  return SECRET_KW_RE.test(k.trim());
}

function parseArgsText(raw: string): string[] {
  const trimmed = raw.trim();
  if (!trimmed) return [];
  if (trimmed.includes('\n')) {
    return trimmed
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
  }
  const out: string[] = [];
  let cur = '';
  let quote: '"' | "'" | '' = '';
  for (let i = 0; i < trimmed.length; i++) {
    const ch = trimmed[i];
    if (quote) {
      if (ch === quote) quote = '';
      else cur += ch;
    } else if (ch === '"' || ch === "'") {
      quote = ch;
    } else if (/\s/.test(ch)) {
      if (cur) {
        out.push(cur);
        cur = '';
      }
    } else {
      cur += ch;
    }
  }
  if (cur) out.push(cur);
  return out;
}

function deriveSafeName(raw: string, fallback = 'custom-mcp'): string {
  const cleaned = raw
    .trim()
    .toLowerCase()
    .replace(/^@[^/]+\//, '')
    .replace(/@(latest|[0-9].*)$/, '')
    .replace(/^mcp-server-/, '')
    .replace(/-mcp$/, '')
    .replace(/[^a-z0-9._-]+/g, '-')
    .replace(/^[^a-z0-9]+|[-_.]+$/g, '')
    .slice(0, 40);
  return cleaned && MCP_NAME_RE.test(cleaned) ? cleaned : fallback;
}

interface ParsedSmartMcp {
  name?: string;
  transport: 'stdio' | 'http' | 'sse';
  command?: string;
  args?: string[];
  url?: string;
  env?: Record<string, string>;
  summary: string;
}

function parseSmartMcpInput(rawInput: string): ParsedSmartMcp | null {
  const raw = rawInput.trim();
  if (!raw) return null;

  // 1. JSON paste (supports { mcpServers: { foo: {...} } }, { foo: {...} }, or flat { command/url })
  if (raw.startsWith('{')) {
    try {
      const obj = JSON.parse(raw) as Record<string, unknown>;
      let serverName = '';
      let cfg: Record<string, unknown> | null = null;

      if (obj.mcpServers && typeof obj.mcpServers === 'object' && !Array.isArray(obj.mcpServers)) {
        const entries = Object.entries(obj.mcpServers as Record<string, unknown>);
        if (entries.length > 0 && entries[0][1] && typeof entries[0][1] === 'object') {
          serverName = entries[0][0];
          cfg = entries[0][1] as Record<string, unknown>;
        }
      } else if (typeof obj.command === 'string' || typeof obj.url === 'string' || typeof obj.serverUrl === 'string') {
        cfg = obj;
      } else {
        const entries = Object.entries(obj);
        if (entries.length === 1 && entries[0][1] && typeof entries[0][1] === 'object') {
          serverName = entries[0][0];
          cfg = entries[0][1] as Record<string, unknown>;
        }
      }

      if (cfg) {
        const env: Record<string, string> = {};
        if (cfg.env && typeof cfg.env === 'object' && !Array.isArray(cfg.env)) {
          for (const [k, v] of Object.entries(cfg.env as Record<string, unknown>)) {
            env[k] = String(v ?? '');
          }
        }
        const remoteUrl = String(cfg.url ?? cfg.serverUrl ?? '').trim();
        if (remoteUrl) {
          const typeStr = String(cfg.type ?? cfg.transport ?? '').toLowerCase();
          const tr: 'http' | 'sse' = typeStr === 'sse' || remoteUrl.toLowerCase().includes('/sse') ? 'sse' : 'http';
          const nm = serverName ? deriveSafeName(serverName) : deriveSafeName(new URL(remoteUrl).hostname.split('.')[0]);
          return {
            name: nm,
            transport: tr,
            url: remoteUrl,
            env: Object.keys(env).length > 0 ? env : undefined,
            summary: `${nm} · 远程 ${tr.toUpperCase()}`,
          };
        }
        const cmd = String(cfg.command ?? '').trim();
        if (cmd) {
          const args = Array.isArray(cfg.args) ? cfg.args.map((x) => String(x)) : [];
          const pkgArg = args.find((a) => !a.startsWith('-')) || cmd;
          const nm = serverName ? deriveSafeName(serverName) : deriveSafeName(pkgArg);
          return {
            name: nm,
            transport: 'stdio',
            command: cmd,
            args,
            env: Object.keys(env).length > 0 ? env : undefined,
            summary: `${nm} · 本地命令 ${cmd}`,
          };
        }
      }
    } catch {
      return null;
    }
  }

  // 2. Direct HTTPS / localhost URL
  if (/^https?:\/\//i.test(raw)) {
    try {
      const u = new URL(raw);
      const tr: 'http' | 'sse' = u.pathname.toLowerCase().includes('sse') ? 'sse' : 'http';
      const nm = deriveSafeName(u.hostname.replace(/^www\./, '').split('.')[0]);
      return {
        name: nm,
        transport: tr,
        url: raw,
        summary: `${nm} · 远程 ${tr.toUpperCase()}`,
      };
    } catch {
      return null;
    }
  }

  // 3. Single-line CLI command (e.g. npx -y @upstash/context7-mcp@latest)
  const parts = parseArgsText(raw);
  if (parts.length >= 1) {
    const [cmd, ...args] = parts;
    const pkgArg = args.find((a) => !a.startsWith('-')) || cmd;
    const nm = deriveSafeName(pkgArg);
    return {
      name: nm,
      transport: 'stdio',
      command: cmd,
      args,
      summary: `${nm} · 本地命令 ${cmd}${args.length ? ` (${args.length} 项参数)` : ''}`,
    };
  }
  return null;
}

function validateRemoteUrl(raw: string): string | null {
  const s = raw.trim();
  if (!s) return '请填写远程服务地址';
  try {
    const u = new URL(s);
    const proto = u.protocol.toLowerCase();
    const host = u.hostname.toLowerCase();
    if (proto === 'https:') {
      if (host === '169.254.169.254') return '不允许指向云元数据地址';
      return null;
    }
    if (proto === 'http:' && (host === '127.0.0.1' || host === 'localhost' || host === '::1')) {
      return null;
    }
    return '仅允许 https:// 公网地址或本机 http://127.0.0.1 / localhost';
  } catch {
    return 'URL 格式无效';
  }
}

export function McpServerModal() {
  const { mcpModal, closeMcpModal, bumpMcpVersion, pushToast } = useApp();

  const isEdit = mcpModal.mode === 'edit' && Boolean(mcpModal.server);
  const prefill = mcpModal.server ?? null;

  const [clientsMeta, setClientsMeta] = useState<McpClientMeta[]>(DEFAULT_CLIENTS);
  const [smartInput, setSmartInput] = useState('');
  const [smartHint, setSmartHint] = useState<string>('');
  const [advancedOpen, setAdvancedOpen] = useState(false);

  const [name, setName] = useState('');
  const [transport, setTransport] = useState<'stdio' | 'http' | 'sse'>('stdio');
  const [command, setCommand] = useState('');
  const [argsText, setArgsText] = useState('');
  const [url, setUrl] = useState('');
  const [envRows, setEnvRows] = useState<EnvPair[]>([]);
  const [selectedClients, setSelectedClients] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const [feedback, setFeedback] = useState<string | null>(null);

  const nextEnvIdRef = React.useRef(1);

  useEffect(() => {
    if (!mcpModal.open) return;
    let alive = true;
    setFeedback(null);
    setSaving(false);
    setSmartInput('');
    setSmartHint('');

    const hasPrefill = Boolean(prefill && (prefill.name || prefill.command || prefill.url));
    setAdvancedOpen(isEdit || hasPrefill);

    const initTransport =
      prefill?.transport === 'http' || prefill?.transport === 'sse' ? prefill.transport : 'stdio';
    setName(prefill?.name ?? '');
    setTransport(initTransport);
    setCommand(prefill?.command ?? '');
    setArgsText(Array.isArray(prefill?.args) ? prefill.args.join(' ') : '');
    setUrl(prefill?.url ?? '');

    const initialEnv: EnvPair[] = [];
    if (prefill?.envKeys?.length) {
      for (const key of prefill.envKeys) {
        const masked = prefill.envMasked?.[key];
        const secret = isSecretKey(key) || masked === '•••已配置';
        initialEnv.push({
          id: nextEnvIdRef.current++,
          key,
          value: secret ? '' : masked ?? '',
          hadSecret: secret,
          revealed: false,
        });
      }
    } else if (prefill?.envHints?.length) {
      for (const key of prefill.envHints) {
        initialEnv.push({
          id: nextEnvIdRef.current++,
          key,
          value: '',
          hadSecret: false,
          revealed: false,
        });
      }
    }
    setEnvRows(initialEnv);

    const applyClients = (meta: McpClientMeta[]) => {
      if (!alive) return;
      setClientsMeta(meta);
      if (isEdit && prefill?.clients) {
        setSelectedClients(meta.filter((c) => prefill.clients?.[c.id]).map((c) => c.id));
      } else {
        const installed = meta.filter((c) => c.installed).map((c) => c.id);
        setSelectedClients(installed.length > 0 ? installed : meta.map((c) => c.id));
      }
    };

    applyClients(DEFAULT_CLIENTS);

    void apiGet<McpStateResponse>('/api/mcp/state')
      .then((res) => {
        if (res?.clients?.length) applyClients(res.clients);
      })
      .catch(() => {});

    return () => {
      alive = false;
    };
  }, [mcpModal.open, mcpModal.mode, prefill, isEdit]);

  const handleSmartChange = (val: string) => {
    setSmartInput(val);
    setFeedback(null);
    const parsed = parseSmartMcpInput(val);
    if (!parsed) {
      setSmartHint('');
      return;
    }
    if (parsed.name && !isEdit) setName(parsed.name);
    setTransport(parsed.transport);
    if (parsed.transport === 'stdio') {
      setCommand(parsed.command ?? '');
      setArgsText((parsed.args ?? []).join(' '));
      setUrl('');
    } else {
      setUrl(parsed.url ?? '');
      setCommand('');
      setArgsText('');
    }
    if (parsed.env && Object.keys(parsed.env).length > 0) {
      setEnvRows(
        Object.entries(parsed.env).map(([k, v]) => ({
          id: nextEnvIdRef.current++,
          key: k,
          value: v,
          hadSecret: false,
          revealed: false,
        })),
      );
    }
    setSmartHint(`已识别：${parsed.summary}`);
  };

  const selectedSet = useMemo(() => new Set(selectedClients), [selectedClients]);

  const toggleClient = (cid: string) => {
    setSelectedClients((prev) =>
      prev.includes(cid) ? prev.filter((x) => x !== cid) : [...prev, cid],
    );
  };

  const addEnvRow = () => {
    setEnvRows((prev) => [
      ...prev,
      { id: nextEnvIdRef.current++, key: '', value: '', hadSecret: false, revealed: false },
    ]);
  };

  const updateEnvRow = (id: number, patch: Partial<EnvPair>) => {
    setEnvRows((prev) => prev.map((r) => (r.id === id ? { ...r, ...patch } : r)));
  };

  const removeEnvRow = (id: number) => {
    setEnvRows((prev) => prev.filter((r) => r.id !== id));
  };

  const handleSubmit = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (saving) return;
    setFeedback(null);

    const trimmedName = name.trim();
    if (!MCP_NAME_RE.test(trimmedName) || trimmedName.includes('..')) {
      setAdvancedOpen(true);
      setFeedback('请先粘贴命令 / JSON，或在下方填写合法的名称（字母/数字/短横线）');
      return;
    }

    if (transport === 'stdio') {
      if (!command.trim()) {
        setAdvancedOpen(true);
        setFeedback('请填写启动命令（如 npx / uvx / node）');
        return;
      }
    } else {
      const urlErr = validateRemoteUrl(url);
      if (urlErr) {
        setAdvancedOpen(true);
        setFeedback(urlErr);
        return;
      }
    }

    if (selectedClients.length === 0) {
      setFeedback('请至少选择 1 个目标客户端');
      return;
    }

    const envMap: Record<string, string> = {};
    for (const row of envRows) {
      const k = row.key.trim();
      if (!k) continue;
      if (!/^[A-Za-z_][A-Za-z0-9_.-]{0,127}$/.test(k)) {
        setFeedback(`环境变量名格式无效：${k}`);
        return;
      }
      if (row.value.trim() !== '') envMap[k] = row.value;
      else if (row.hadSecret) envMap[k] = '';
    }

    setSaving(true);
    try {
      const body: Record<string, unknown> = {
        name: trimmedName,
        transport,
        clients: selectedClients,
      };
      if (transport === 'stdio') {
        body.command = command.trim();
        body.args = parseArgsText(argsText);
      } else {
        body.url = url.trim();
      }
      if (Object.keys(envMap).length > 0) body.env = envMap;

      await apiPost('/api/mcp/upsert', body);
      bumpMcpVersion();
      closeMcpModal();
      pushToast({
        text: `${isEdit ? '已更新' : '已装配'} MCP「${trimmedName}」并同步至 ${selectedClients.length} 端`,
        tone: 'ok',
      });
    } catch (err) {
      setFeedback(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <UiDialog
      open={mcpModal.open}
      onOpenChange={(next) => {
        if (!next && !saving) closeMcpModal();
      }}
      title={isEdit ? `编辑 MCP · ${prefill?.name ?? ''}` : '添加 MCP 工具'}
      className="mcp-dialog"
      footer={
        <div className="mcp-footer-bar">
          <UiButton variant="ghost" size="sm" disabled={saving} onClick={closeMcpModal}>
            取消
          </UiButton>
          <UiButton variant="primary" size="sm" loading={saving} onClick={() => void handleSubmit()}>
            {isEdit ? '保存并同步' : '一键装配'}
          </UiButton>
        </div>
      }
    >
      <form className="mcp-form" onSubmit={(e) => void handleSubmit(e)}>
        {/* Primary Simple Path: Paste 1 line (JSON / npx command / URL) */}
        {!isEdit && (
          <div className="cm-field">
            <div className="cm-field-head">
              <label className="cm-label" htmlFor="mcp-smart-inp">
                粘贴即识别（支持 JSON / npx 命令 / 远程地址）
              </label>
            </div>
            <textarea
              id="mcp-smart-inp"
              className="mcp-smart-textarea"
              value={smartInput}
              onChange={(e) => handleSmartChange(e.target.value)}
              placeholder={'直接粘贴任意一种即可：\n• npx -y @upstash/context7-mcp@latest\n• https://mcp.example.com/sse\n• { "mcpServers": { "github": { ... } } }'}
              spellCheck={false}
            />
            {smartHint && (
              <div className="mcp-smart-ok">
                <Sparkles size={13} />
                <span>{smartHint}</span>
              </div>
            )}
          </div>
        )}

        {/* Sync Target Clients (Always visible, auto-selects installed) */}
        <div className="cm-field">
          <div className="cm-field-head">
            <span className="cm-label">同步到客户端</span>
            <span className="cm-hint">已选 {selectedClients.length} / {clientsMeta.length}</span>
          </div>
          <div className="mcp-clients-grid" role="group" aria-label="目标客户端列表">
            {clientsMeta.map((c) => {
              const checked = selectedSet.has(c.id);
              return (
                <button
                  key={c.id}
                  type="button"
                  className={`mcp-client-opt${checked ? ' selected' : ''}`}
                  aria-pressed={checked}
                  onClick={() => toggleClient(c.id)}
                >
                  <span className="mcp-client-opt-left">
                    {checked && <Check size={12} strokeWidth={2.4} />}
                    <span>{c.shortName || c.name}</span>
                  </span>
                  {c.installed && <span className="mcp-client-tag">已装</span>}
                </button>
              );
            })}
          </div>
        </div>

        {/* Progressive Disclosure: Manual Form (Collapsed by default when adding via paste) */}
        <div className="mcp-adv-wrap">
          <button
            type="button"
            className="mcp-adv-toggle"
            aria-expanded={advancedOpen}
            onClick={() => setAdvancedOpen((v) => !v)}
          >
            {advancedOpen ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
            <span>手动调整参数（名称 / 命令 / 环境变量）</span>
          </button>

          {advancedOpen && (
            <div className="mcp-adv-body">
              <div className="mcp-row-2col">
                <div className="cm-field">
                  <label className="cm-label" htmlFor="mcp-name-inp">名称</label>
                  <input
                    id="mcp-name-inp"
                    type="text"
                    className="cm-input mono"
                    value={name}
                    disabled={isEdit}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="context7"
                    autoComplete="off"
                    spellCheck={false}
                  />
                </div>
                <div className="cm-field">
                  <label className="cm-label" htmlFor="mcp-tr-sel">连接方式</label>
                  <select
                    id="mcp-tr-sel"
                    className="cm-input"
                    value={transport}
                    onChange={(e) => setTransport(e.target.value as 'stdio' | 'http' | 'sse')}
                  >
                    <option value="stdio">本地命令 (stdio)</option>
                    <option value="http">远程 HTTP</option>
                    <option value="sse">远程 SSE</option>
                  </select>
                </div>
              </div>

              {transport === 'stdio' ? (
                <>
                  <div className="mcp-row-cmd">
                    <div className="cm-field">
                      <label className="cm-label" htmlFor="mcp-cmd-inp">命令</label>
                      <input
                        id="mcp-cmd-inp"
                        type="text"
                        className="cm-input mono"
                        value={command}
                        onChange={(e) => setCommand(e.target.value)}
                        placeholder="npx"
                        spellCheck={false}
                      />
                    </div>
                    <div className="cm-field">
                      <label className="cm-label" htmlFor="mcp-args-inp">参数</label>
                      <input
                        id="mcp-args-inp"
                        type="text"
                        className="cm-input mono"
                        value={argsText}
                        onChange={(e) => setArgsText(e.target.value)}
                        placeholder="-y @upstash/context7-mcp@latest"
                        spellCheck={false}
                      />
                    </div>
                  </div>

                  <div className="cm-field">
                    <div className="cm-field-head">
                      <span className="cm-label">环境变量（可选）</span>
                      <UiButton variant="ghost" size="sm" onClick={addEnvRow}>
                        <Plus size={12} />
                        <span>添加变量</span>
                      </UiButton>
                    </div>
                    {envRows.length > 0 && (
                      <div className="mcp-env-list">
                        {envRows.map((row) => {
                          const secret = isSecretKey(row.key) || Boolean(row.hadSecret);
                          const masked = secret && !row.revealed;
                          return (
                            <div key={row.id} className="mcp-env-row">
                              <input
                                type="text"
                                className="cm-input mono"
                                value={row.key}
                                onChange={(e) => updateEnvRow(row.id, { key: e.target.value })}
                                placeholder="KEY_NAME"
                                aria-label="环境变量名"
                                spellCheck={false}
                              />
                              <div className="cm-input-wrap">
                                <input
                                  type={masked ? 'password' : 'text'}
                                  className={`cm-input mono${secret ? ' with-eye' : ''}`}
                                  value={row.value}
                                  onChange={(e) => updateEnvRow(row.id, { value: e.target.value })}
                                  placeholder={row.hadSecret ? '留空保持原值' : '输入变量值'}
                                  aria-label={`环境变量 ${row.key || ''} 的值`}
                                  autoComplete="new-password"
                                  spellCheck={false}
                                />
                                {secret && (
                                  <button
                                    type="button"
                                    className="cm-eye-btn"
                                    aria-label={row.revealed ? '隐藏值' : '显示值'}
                                    onClick={() => updateEnvRow(row.id, { revealed: !row.revealed })}
                                  >
                                    {row.revealed ? <EyeOff size={13} /> : <Eye size={13} />}
                                  </button>
                                )}
                              </div>
                              <button
                                type="button"
                                className="mcp-env-del"
                                aria-label="删除环境变量"
                                onClick={() => removeEnvRow(row.id)}
                              >
                                <Trash2 size={13} />
                              </button>
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </div>
                </>
              ) : (
                <div className="cm-field">
                  <label className="cm-label" htmlFor="mcp-url-inp">远程地址 (URL)</label>
                  <input
                    id="mcp-url-inp"
                    type="url"
                    className="cm-input mono"
                    value={url}
                    onChange={(e) => setUrl(e.target.value)}
                    placeholder="https://mcp.example.com/sse"
                    spellCheck={false}
                  />
                </div>
              )}
            </div>
          )}
        </div>

        {feedback && (
          <div className="cm-feedback err" role="alert">
            {feedback}
          </div>
        )}
      </form>
    </UiDialog>
  );
}
