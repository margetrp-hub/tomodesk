import React, { useCallback, useEffect, useState } from 'react';
import { Check, Download, Link2, Palette, ShieldAlert } from 'lucide-react';
import { UiBadge, UiButton, UiCheckbox, UiDialog } from '@ai-design-system/react/core';
import { apiGet, apiPost, cleanHost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import '@/shared/styles/ModalsCommon.css';

interface PendingConnectPayload {
  scheme?: string;
  keyMask?: string;
  keySource?: string;
  needsKeyInput?: boolean;
  receivedAt?: number;
  label?: string;
  endpoint?: string;
  host?: string;
  apps?: string[];
  model?: string;
  trusted?: boolean;
  trustNote?: string;
}

interface PendingAGThemePayload {
  action?: string;
  downloadUrl?: string;
  repoUrl?: string;
  sha256?: string;
  pluginId?: string;
  name?: string;
}

interface DeeplinkPendingResp {
  scheme?: string;
  pending?: PendingConnectPayload | null;
  pendingProfile?: string;
  pendingAgTheme?: PendingAGThemePayload | null;
}

export function DeeplinkModal() {
  const { refreshState, pushToast, state } = useApp();

  const [pendingConnect, setPendingConnect] = useState<PendingConnectPayload | null>(null);
  const [pendingProfile, setPendingProfile] = useState<string>('');
  const [pendingAgTheme, setPendingAgTheme] = useState<PendingAGThemePayload | null>(null);
  const [allowUntrusted, setAllowUntrusted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [scheme, setScheme] = useState('');
  const [apiKeyInput, setApiKeyInput] = useState('');
  const pendingIdentityRef = React.useRef('');

  const pollPending = useCallback(async () => {
    try {
      const res = await apiGet<DeeplinkPendingResp>('/api/deeplink/pending');
      const pending = res.pending ?? null;
      setScheme((res.scheme ?? pending?.scheme ?? '').trim());
      setPendingConnect(pending);
      setPendingProfile((res.pendingProfile ?? '').trim());
      setPendingAgTheme(res.pendingAgTheme ?? null);
      // Only reset per-request inputs when a *new* pending request
      // arrives; polling must not wipe a key the user is typing.
      const identity = pending
        ? `connect:${pending.receivedAt ?? ''}:${pending.label ?? ''}:${pending.endpoint ?? ''}`
        : res.pendingProfile
          ? `profile:${res.pendingProfile}`
          : res.pendingAgTheme
            ? `agtheme:${res.pendingAgTheme.name ?? ''}:${res.pendingAgTheme.downloadUrl ?? ''}`
            : '';
      if (identity !== pendingIdentityRef.current) {
        pendingIdentityRef.current = identity;
        setAllowUntrusted(false);
        setApiKeyInput('');
      }
    } catch {
      // non-blocking
    }
  }, []);

  // Deeplinks can arrive while the window already exists (shell
  // forwards to the running core): poll + focus/visibility checks so
  // the confirmation dialog appears promptly instead of only on load.
  useEffect(() => {
    void pollPending();
    const timer = window.setInterval(() => void pollPending(), 3000);
    const onFocus = () => void pollPending();
    const onVisible = () => {
      if (document.visibilityState === 'visible') void pollPending();
    };
    window.addEventListener('focus', onFocus);
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('focus', onFocus);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [pollPending]);

  // Also re-check when backend state signals a new pending deeplink
  useEffect(() => {
    if (state?.pendingConnect || state?.pendingProfileImport || state?.pendingAgTheme) {
      void pollPending();
    }
  }, [state?.pendingConnect, state?.pendingProfileImport, state?.pendingAgTheme, pollPending]);

  const activeKind: 'connect' | 'profile' | 'agtheme' | null = pendingConnect
    ? 'connect'
    : pendingProfile
      ? 'profile'
      : pendingAgTheme
        ? 'agtheme'
        : null;

  const handleDismiss = async () => {
    if (!activeKind) return;
    setBusy(true);
    try {
      await apiPost('/api/deeplink/dismiss', { kind: activeKind });
      if (activeKind === 'connect') setPendingConnect(null);
      else if (activeKind === 'profile') setPendingProfile('');
      else setPendingAgTheme(null);
    } catch (err) {
      pushToast({ text: `忽略失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  const handleConfirm = async () => {
    if (!activeKind) return;
    setBusy(true);
    try {
      if (activeKind === 'connect' && pendingConnect) {
        if (!pendingConnect.trusted && !allowUntrusted) {
          pushToast({ text: '请先勾选确认信任该第三方节点域名', tone: 'warn' });
          setBusy(false);
          return;
        }
        if (pendingConnect.needsKeyInput && !apiKeyInput.trim()) {
          pushToast({ text: '请先填写 API Key（链接本身不携带密钥）', tone: 'warn' });
          setBusy(false);
          return;
        }
        const res = await apiPost<{ ok?: boolean; applied?: string[]; errors?: string[] }>(
          '/api/deeplink/confirm',
          {
            apps: pendingConnect.apps ?? [],
            setAsPrimary: true,
            useEndpoint: Boolean(pendingConnect.trusted || allowUntrusted),
            allowUntrusted,
            apiKey: pendingConnect.needsKeyInput ? apiKeyInput.trim() : undefined,
          },
        );
        setApiKeyInput('');
        setPendingConnect(null);
        await refreshState();
        pushToast({
          text:
            res.applied && res.applied.length > 0
              ? `已导入并同步 ${res.applied.join(' / ')}`
              : '已导入凭证至加密库',
          tone: res.ok === false ? 'warn' : 'ok',
        });
      } else if (activeKind === 'profile' && pendingProfile) {
        const res = await apiPost<{ ok?: boolean; profileName?: string; undoToken?: string; error?: string }>(
          '/api/profile/import',
          { uri: pendingProfile },
        );
        await apiPost('/api/deeplink/dismiss', { kind: 'profile' }).catch(() => {});
        setPendingProfile('');
        await refreshState();
        const undoTok = res.undoToken;
        pushToast({
          text: `已导入跨机配置「${res.profileName || '快照'}」`,
          tone: 'ok',
          undoLabel: undoTok ? '撤销' : undefined,
          onUndo: undoTok
            ? async () => {
                await apiPost('/api/profile/undo', { undoToken: undoTok });
                await refreshState();
              }
            : undefined,
        });
      } else if (activeKind === 'agtheme' && pendingAgTheme) {
        if (pendingAgTheme.repoUrl) {
          await apiPost('/api/skins/agtheme/install-github', { url: pendingAgTheme.repoUrl });
        } else if (pendingAgTheme.downloadUrl) {
          await apiPost('/api/skins/agtheme/import-url', {
            url: pendingAgTheme.downloadUrl,
            sha256: pendingAgTheme.sha256 || '',
          });
        }
        await apiPost('/api/deeplink/dismiss', { kind: 'agtheme' }).catch(() => {});
        setPendingAgTheme(null);
        await refreshState();
        pushToast({ text: `已安装主题包「${pendingAgTheme.name || '主题'}」`, tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: `执行失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setBusy(false);
    }
  };

  if (!activeKind) return null;

  const effectiveScheme = scheme || pendingConnect?.scheme || state?.brand?.deepLinkScheme || 'tomodesk';
  const title =
    activeKind === 'connect'
      ? `确认 ${effectiveScheme}:// 快捷连接`
      : activeKind === 'profile'
        ? '确认导入跨机配置快照'
        : '确认安装外部主题包';

  return (
    <UiDialog
      open={Boolean(activeKind)}
      onOpenChange={(open) => {
        if (!open && !busy) void handleDismiss();
      }}
      title={title}
      footer={
        <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
          <UiButton variant="ghost" size="sm" disabled={busy} onClick={() => void handleDismiss()}>
            忽略
          </UiButton>
          <UiButton
            variant="primary"
            size="sm"
            loading={busy}
            disabled={
              activeKind === 'connect' &&
              ((!pendingConnect?.trusted && !allowUntrusted) ||
                (Boolean(pendingConnect?.needsKeyInput) && !apiKeyInput.trim()))
            }
            onClick={() => void handleConfirm()}
          >
            {!busy && <Check size={13} />}
            确认执行
          </UiButton>
        </div>
      }
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        {activeKind === 'connect' && pendingConnect && (
          <>
            <div className="ohlao-hairline-list">
              <div className="ohlao-hairline-row">
                <div className="cm-row-main">
                  <div className="cm-row-title">
                    <Link2 size={14} />
                    <span>{pendingConnect.label || '快捷凭证'}</span>
                    <UiBadge variant="dot" tone={pendingConnect.trusted ? 'success' : 'warning'}>
                      {pendingConnect.trusted ? '官方可信' : '外部节点'}
                    </UiBadge>
                  </div>
                  <span className="cm-row-sub cm-mono">
                    {pendingConnect.needsKeyInput
                      ? `本地保险库未找到匹配凭证 · ${cleanHost(pendingConnect.endpoint) || pendingConnect.host || ''}`
                      : `${pendingConnect.keyMask || '已匹配本地凭证'} · ${cleanHost(pendingConnect.endpoint) || pendingConnect.host || ''}`}
                  </span>
                </div>
              </div>
              {pendingConnect.apps && pendingConnect.apps.length > 0 && (
                <div className="ohlao-hairline-row">
                  <span className="cm-row-sub">同步目标：{pendingConnect.apps.join(' / ')}</span>
                </div>
              )}
            </div>
            {pendingConnect.needsKeyInput && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                <label htmlFor="deeplink-api-key" className="cm-row-sub">
                  API Key（链接不携带密钥，请在此填写；仅存入本地加密保险库）
                </label>
                <input
                  id="deeplink-api-key"
                  type="password"
                  className="cm-input cm-mono"
                  placeholder="sk-…"
                  autoComplete="off"
                  value={apiKeyInput}
                  onChange={(e) => setApiKeyInput(e.target.value)}
                />
              </div>
            )}
            {!pendingConnect.trusted && (
              <div className="cm-err-box" style={{ flexDirection: 'column', alignItems: 'flex-start' }}>
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                  <ShieldAlert size={14} />
                  {pendingConnect.trustNote || '非官方白名单域名，请确认来源可靠'}
                </span>
                <UiCheckbox
                  label="我已核实该第三方节点域名并允许导入"
                  checked={allowUntrusted}
                  onCheckedChange={(v) => setAllowUntrusted(Boolean(v))}
                />
              </div>
            )}
          </>
        )}

        {activeKind === 'profile' && (
          <div className="ohlao-hairline-list">
            <div className="ohlao-hairline-row">
              <div className="cm-row-main">
                <div className="cm-row-title">
                  <Download size={14} />
                  <span>{effectiveScheme}://import-profile 零密钥配置快照</span>
                </div>
                <span className="cm-row-sub">导入前会自动生成当前环境快照，支持一键撤销</span>
              </div>
            </div>
          </div>
        )}

        {activeKind === 'agtheme' && pendingAgTheme && (
          <div className="ohlao-hairline-list">
            <div className="ohlao-hairline-row">
              <div className="cm-row-main">
                <div className="cm-row-title">
                  <Palette size={14} />
                  <span>{pendingAgTheme.name || pendingAgTheme.pluginId || '外部主题包'}</span>
                </div>
                <span className="cm-row-sub cm-mono">
                  {pendingAgTheme.repoUrl || pendingAgTheme.downloadUrl}
                </span>
              </div>
            </div>
          </div>
        )}
      </div>
    </UiDialog>
  );
}
