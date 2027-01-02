import React, { useEffect, useMemo, useState } from 'react';
import {
  Activity,
  Cpu,
  Gauge,
  Link2,
  Play,
  RefreshCw,
  Save,
  ScanSearch,
  SlidersHorizontal,
  Wrench,
} from 'lucide-react';
import { UiButton, UiDialog } from '@ai-design-system/react/core';
import { UiSelect, type UiOption } from '@ai-design-system/react/primitives';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type { KeyEntry, OfficialAccount, PlatformInfo } from '@/shared/types';
import '@/shared/styles/CredentialModals.css';

interface LaunchConfigResp {
  ok?: boolean;
  platform?: string;
  customPath?: string;
  autoDetectedPath?: string;
  executablePath?: string;
  contextWindow?: number;
  protocol?: string;
  defaultModel?: string;
  error?: string;
}

const CONTEXT_PRESETS = [
  { label: '跟随官方', value: 0 },
  { label: '128K', value: 128000 },
  { label: '200K', value: 200000 },
  { label: '400K', value: 400000 },
  { label: '1M', value: 1000000 },
] as const;

function protocolOptionsFor(platformId: string): UiOption[] {
  const pid = platformId.toLowerCase();
  if (pid === 'codex') {
    return [
      { value: 'all', label: '自动（推荐）' },
      { value: 'responses', label: 'Responses 原生' },
      { value: 'openai', label: 'Chat Completions 兼容' },
    ];
  }
  if (pid === 'claude') {
    return [
      { value: 'anthropic', label: 'Anthropic Messages（推荐）' },
      { value: 'openai', label: 'OpenAI Chat 兼容' },
      { value: 'all', label: '自动' },
    ];
  }
  if (pid === 'gemini') {
    return [
      { value: 'gemini', label: 'Gemini 原生（推荐）' },
      { value: 'openai', label: 'OpenAI Chat 兼容' },
      { value: 'all', label: '自动' },
    ];
  }
  return [
    { value: 'all', label: '自动（推荐）' },
    { value: 'responses', label: 'Responses 原生' },
    { value: 'openai', label: 'OpenAI Chat Completions' },
    { value: 'anthropic', label: 'Anthropic Messages' },
    { value: 'gemini', label: 'Gemini 原生' },
  ];
}

function formatContextLabel(tokens: number): string {
  if (!tokens || tokens <= 0) return '跟随官方';
  if (tokens >= 1000000 && tokens % 1000000 === 0) return `${tokens / 1000000}M`;
  if (tokens >= 1000 && tokens % 1000 === 0) return `${tokens / 1000}K`;
  return tokens.toLocaleString('en-US');
}

export interface LaunchPreviewModalProps {
  open: boolean;
  platform: PlatformInfo | null;
  entry: KeyEntry | null;
  fallbackEndpoint?: string;
  linkedOfficial?: OfficialAccount | null;
  onOpenChange: (open: boolean) => void;
  onBindOAuth: (platformId: string) => void;
  onApplyKey: (p: PlatformInfo, k: KeyEntry, opts: { relaunch: boolean }) => Promise<void>;
  onTestConnectivity: (p: PlatformInfo, k: KeyEntry) => Promise<void>;
}

export function LaunchPreviewModal({
  open,
  platform,
  entry,
  fallbackEndpoint,
  linkedOfficial,
  onOpenChange,
  onBindOAuth,
  onApplyKey,
  onTestConnectivity,
}: LaunchPreviewModalProps) {
  const { refreshState, pushToast } = useApp();

  const [protocol, setProtocol] = useState('responses');
  const [contextWindow, setContextWindow] = useState(0);
  const [ctxEditorOpen, setCtxEditorOpen] = useState(false);
  const [customCtxInput, setCustomCtxInput] = useState('');
  const [defaultModel, setDefaultModel] = useState('');
  const [models, setModels] = useState<string[]>([]);
  const [modelsExpanded, setModelsExpanded] = useState(false);
  const [pathInput, setPathInput] = useState('');
  const [savedCustomPath, setSavedCustomPath] = useState('');

  const [fetchingModels, setFetchingModels] = useState(false);
  const [savingField, setSavingField] = useState('');
  const [testing, setTesting] = useState(false);
  const [applyingMode, setApplyingMode] = useState<'none' | 'switch' | 'launch'>('none');
  const [feedback, setFeedback] = useState<{ text: string; tone: 'ok' | 'err' } | null>(null);

  const platId = platform?.id || 'codex';
  const isCodex = platId === 'codex';
  const baseUrlDisplay = (entry?.baseUrl || fallbackEndpoint || '默认中转接口').trim();
  const protoOpts = useMemo(() => protocolOptionsFor(platId), [platId]);

  useEffect(() => {
    if (!open || !platform || !entry) return;
    setFeedback(null);
    setCtxEditorOpen(false);
    setModels([]);
    setModelsExpanded(false);
    setApplyingMode('none');

    let cancelled = false;
    void apiGet<LaunchConfigResp>(
      `/api/platform/launch-config?platform=${encodeURIComponent(platform.id)}`,
    )
      .then((res) => {
        if (cancelled || !res?.ok) return;
        const p = res.protocol || entry.protocol || (platform.id === 'claude' ? 'anthropic' : 'responses');
        setProtocol(p);
        const ctx = Number(res.contextWindow ?? 0);
        setContextWindow(ctx);
        setCustomCtxInput(ctx > 0 ? String(ctx) : '');
        setDefaultModel(res.defaultModel || entry.model || '');
        setSavedCustomPath(res.customPath ?? '');
        setPathInput(res.customPath || res.executablePath || res.autoDetectedPath || '');
      })
      .catch(() => {});

    return () => {
      cancelled = true;
    };
  }, [open, platform, entry]);

  if (!platform || !entry) return null;

  const saveLaunchPatch = async (patch: Record<string, unknown>, fieldKey: string, okMsg: string) => {
    setSavingField(fieldKey);
    setFeedback(null);
    try {
      const res = await apiPost<LaunchConfigResp>('/api/platform/launch-config', {
        platform: platform.id,
        ...patch,
      });
      if (!res?.ok) throw new Error(res?.error || '保存配置失败');
      if (typeof res.contextWindow === 'number') setContextWindow(res.contextWindow);
      if (typeof res.protocol === 'string' && res.protocol) setProtocol(res.protocol);
      if (typeof res.defaultModel === 'string') setDefaultModel(res.defaultModel);
      if (patch.customPath !== undefined) {
        const cp = String(patch.customPath || '');
        setSavedCustomPath(cp);
        if (!cp && res.executablePath) setPathInput(res.executablePath);
      }
      await refreshState();
      setFeedback({ text: okMsg, tone: 'ok' });
    } catch (err) {
      setFeedback({
        text: err instanceof Error ? err.message : '保存配置失败',
        tone: 'err',
      });
    } finally {
      setSavingField('');
    }
  };

  const handleFetchModels = async () => {
    if (fetchingModels) return;
    setFetchingModels(true);
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; models?: string[]; error?: string }>(
        '/api/platform/models',
        {
          platform: platform.id,
          keyId: entry.id,
          ...(entry.baseUrl ? { baseUrl: entry.baseUrl } : {}),
        },
      );
      const list = Array.isArray(res?.models) ? res.models : [];
      setModels(list);
      if (list.length === 0) {
        setFeedback({ text: '供应商未返回可用模型列表', tone: 'err' });
      } else {
        setFeedback({ text: `已实时拉取 ${list.length} 个可用模型，点击可设为默认模型`, tone: 'ok' });
      }
    } catch (err) {
      setFeedback({
        text: `拉取模型失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setFetchingModels(false);
    }
  };

  const handleApply = async (relaunch: boolean) => {
    setApplyingMode(relaunch ? 'launch' : 'switch');
    try {
      onOpenChange(false);
      await onApplyKey(platform, entry, { relaunch });
    } catch (err) {
      pushToast({
        text: `切换失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setApplyingMode('none');
    }
  };

  const handleTest = async () => {
    if (testing) return;
    setTesting(true);
    try {
      await onTestConnectivity(platform, entry);
    } finally {
      setTesting(false);
    }
  };

  const visibleModels = modelsExpanded ? models : models.slice(0, 8);
  const hiddenModelCount = Math.max(0, models.length - visibleModels.length);

  return (
    <UiDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`${platform.name} 启动预览`}
      className="lp-dialog"
      footer={
        <div className="lp-foot">
          <div className="lp-foot-group">
            <UiButton
              variant="outline"
              size="sm"
              loading={testing}
              disabled={applyingMode !== 'none'}
              onClick={() => void handleTest()}
            >
              {!testing && <Activity size={13} />}
              <span>测试连通</span>
            </UiButton>
          </div>
          <div className="lp-foot-group">
            <UiButton variant="ghost" size="sm" onClick={() => onOpenChange(false)}>
              关闭
            </UiButton>
            <UiButton
              variant="outline"
              size="sm"
              loading={applyingMode === 'switch'}
              disabled={applyingMode !== 'none'}
              onClick={() => void handleApply(false)}
            >
              切换
            </UiButton>
            <UiButton
              variant="primary"
              size="sm"
              loading={applyingMode === 'launch'}
              disabled={applyingMode !== 'none'}
              onClick={() => void handleApply(true)}
            >
              {applyingMode !== 'launch' && <Play size={13} />}
              <span>切换并启动</span>
            </UiButton>
          </div>
        </div>
      }
    >
      <div className="lp-body">
        {/* Base URL Header */}
        <div className="lp-head-meta">
          <span className="lp-head-kicker">
            基础地址 · {entry.label || entry.mask}
          </span>
          <span className="lp-head-url">{baseUrlDisplay}</span>
          <span className="lp-head-sub">
            切号及通过 OHLAO 启动时自动写入客户端配置。运行中的客户端需重启后生效。
          </span>
        </div>

        {/* Structured Launch Configuration Rows */}
        <div className="lp-rows">
          {/* 1. Protocol / Wire API */}
          <div className="lp-row">
            <span className="lp-row-ico" aria-hidden="true">
              <SlidersHorizontal size={14} />
            </span>
            <div className="lp-row-main">
              <span className="lp-row-title">接入方式</span>
              <span className="lp-row-desc">
                选择该供应商的协议适配方式；不同方式在模型切换、工具调用与流式输出上存在差异。
              </span>
            </div>
            <div className="lp-row-ctrl" style={{ minWidth: 168 }}>
              <UiSelect
                label="接入方式"
                hideLabel
                portal
                value={protocol}
                options={protoOpts}
                onValueChange={(nextProto) => {
                  setProtocol(nextProto);
                  void saveLaunchPatch({ protocol: nextProto }, 'proto', `已更新协议为 ${nextProto}`);
                }}
              />
            </div>
          </div>

          {/* 2. OAuth Binding Status */}
          <div className="lp-row">
            <span className="lp-row-ico" aria-hidden="true">
              <Link2 size={14} />
            </span>
            <div className="lp-row-main">
              <span className="lp-row-title">OAuth 绑定</span>
              <span className="lp-row-desc">
                绑定官方账号后可实时查看 5h / 周限配额并随时无损切回；当前对话仍由所选 API Key 供应商处理。
              </span>
              <div className="lp-row-badges">
                {linkedOfficial ? (
                  <span className="lp-pill is-ok">
                    已绑定 · {linkedOfficial.email || linkedOfficial.label}
                  </span>
                ) : (
                  <span className="lp-pill">未绑定</span>
                )}
              </div>
            </div>
            <div className="lp-row-ctrl">
              <UiButton
                variant="outline"
                size="sm"
                onClick={() => {
                  onOpenChange(false);
                  onBindOAuth(platform.id);
                }}
              >
                {linkedOfficial ? '管理 OAuth' : '绑定 OAuth'}
              </UiButton>
            </div>
          </div>

          {/* 3. Context Window Override (Codex config.toml model_context_window) */}
          {isCodex && (
            <div className="lp-row">
              <span className="lp-row-ico" aria-hidden="true">
                <Gauge size={14} />
              </span>
              <div className="lp-row-main">
                <span className="lp-row-title">上下文管理</span>
                <span className="lp-row-desc">
                  对当前 Codex 实例生效（写入 config.toml 的 model_context_window），切号后保持不变；可选择跟随官方、预设或自定义。
                </span>
                <div className="lp-row-badges">
                  <span className={`lp-pill${contextWindow > 0 ? ' is-accent' : ''}`}>
                    {formatContextLabel(contextWindow)}
                  </span>
                  {contextWindow > 0 && (
                    <span className="lp-pill">{contextWindow.toLocaleString('en-US')} tokens</span>
                  )}
                </div>

                {ctxEditorOpen && (
                  <div className="lp-ctx-editor">
                    <div className="cm-pills">
                      {CONTEXT_PRESETS.map((p) => (
                        <button
                          key={p.value}
                          type="button"
                          className={`cm-pill-btn${contextWindow === p.value ? ' active' : ''}`}
                          disabled={savingField === 'ctx'}
                          onClick={() => {
                            setCustomCtxInput(p.value > 0 ? String(p.value) : '');
                            void saveLaunchPatch(
                              { contextWindow: p.value },
                              'ctx',
                              p.value > 0
                                ? `已写入 Codex 上下文窗口 ${p.label}`
                                : '已恢复 Codex 上下文窗口为跟随官方',
                            );
                          }}
                        >
                          {p.label}
                        </button>
                      ))}
                    </div>
                    <div className="sc-path-row">
                      <input
                        type="number"
                        className="cm-input mono"
                        min={0}
                        max={2000000}
                        step={1000}
                        value={customCtxInput}
                        onChange={(e) => setCustomCtxInput(e.target.value)}
                        placeholder="自定义 Token 数（如 256000，留空为跟随官方）"
                      />
                      <UiButton
                        variant="outline"
                        size="sm"
                        loading={savingField === 'ctx'}
                        onClick={() => {
                          const n = customCtxInput.trim() ? Number(customCtxInput.trim()) : 0;
                          if (!Number.isFinite(n) || n < 0 || n > 2000000) {
                            setFeedback({ text: '请输入 0 ~ 2000000 之间的有效数值', tone: 'err' });
                            return;
                          }
                          void saveLaunchPatch(
                            { contextWindow: Math.round(n) },
                            'ctx',
                            n > 0
                              ? `已写入自定义上下文窗口 ${Math.round(n).toLocaleString('en-US')}`
                              : '已恢复上下文窗口为跟随官方',
                          );
                        }}
                      >
                        <Save size={12.5} />
                        <span>应用</span>
                      </UiButton>
                    </div>
                  </div>
                )}
              </div>
              <div className="lp-row-ctrl">
                <UiButton
                  variant="outline"
                  size="sm"
                  onClick={() => setCtxEditorOpen((v) => !v)}
                >
                  {ctxEditorOpen ? '收起' : '调整上下文'}
                </UiButton>
              </div>
            </div>
          )}

          {/* 4. Model Management */}
          <div className="lp-row">
            <span className="lp-row-ico" aria-hidden="true">
              <Cpu size={14} />
            </span>
            <div className="lp-row-main">
              <span className="lp-row-title">模型管理</span>
              <span className="lp-row-desc">
                默认跟随当前供应商模型目录；点击右侧拉取实时模型后，可直接点选设为默认启动模型。
              </span>
              <div className="lp-row-badges">
                <span className={`lp-pill${defaultModel ? ' is-accent' : ''}`}>
                  {defaultModel ? `默认：${defaultModel}` : '跟随账号池'}
                </span>
                {models.length > 0 && <span className="lp-pill">{models.length} 个模型</span>}
              </div>

              {models.length > 0 && (
                <div className="lp-model-chips">
                  {visibleModels.map((m) => (
                    <button
                      key={m}
                      type="button"
                      className={`lp-model-chip${defaultModel === m ? ' active' : ''}`}
                      disabled={savingField === 'model'}
                      onClick={() =>
                        void saveLaunchPatch({ defaultModel: m }, 'model', `已设默认模型为 ${m}`)
                      }
                    >
                      {m}
                    </button>
                  ))}
                  {hiddenModelCount > 0 && (
                    <button
                      type="button"
                      className="lp-model-chip"
                      onClick={() => setModelsExpanded(true)}
                    >
                      +{hiddenModelCount}
                    </button>
                  )}
                </div>
              )}
            </div>
            <div className="lp-row-ctrl">
              <UiButton
                variant="outline"
                size="sm"
                loading={fetchingModels}
                onClick={() => void handleFetchModels()}
              >
                {!fetchingModels && <RefreshCw size={12.5} />}
                <span>{models.length > 0 ? '刷新模型' : '拉取模型'}</span>
              </UiButton>
            </div>
          </div>
        </div>

        {/* 5. Collapsible Maintenance & Executable Path */}
        <details className="cm-details">
          <summary>
            <Wrench size={13} />
            <span>维护与启动路径</span>
            <span className="cm-hint">{savedCustomPath ? '已自定义路径' : '自动检测'}</span>
          </summary>
          <div className="cm-details-body">
            <div className="cm-field">
              <label className="cm-label" htmlFor="lp-exec-path">
                {platform.name} 可执行文件路径
              </label>
              <div className="sc-path-row">
                <input
                  id="lp-exec-path"
                  type="text"
                  className="cm-input mono"
                  value={pathInput}
                  onChange={(e) => setPathInput(e.target.value)}
                  placeholder="留空则使用本机自动检测路径"
                  spellCheck={false}
                />
                <UiButton
                  variant="outline"
                  size="sm"
                  disabled={savingField === 'path'}
                  onClick={() =>
                    void saveLaunchPatch({ customPath: '' }, 'path', '已恢复为系统自动检测路径')
                  }
                >
                  <ScanSearch size={12.5} />
                  <span>自动</span>
                </UiButton>
                <UiButton
                  variant="outline"
                  size="sm"
                  loading={savingField === 'path'}
                  onClick={() =>
                    void saveLaunchPatch(
                      { customPath: pathInput.trim() },
                      'path',
                      '已保存自定义启动路径',
                    )
                  }
                >
                  <Save size={12.5} />
                  <span>保存</span>
                </UiButton>
              </div>
            </div>
          </div>
        </details>

        {feedback && (
          <div className={`cm-feedback ${feedback.tone}`} role="status">
            {feedback.text}
          </div>
        )}
      </div>
    </UiDialog>
  );
}
