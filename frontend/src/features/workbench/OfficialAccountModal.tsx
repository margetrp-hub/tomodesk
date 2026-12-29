import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Check, Copy, ExternalLink, Globe, KeyRound, Laptop, X } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import '@/shared/styles/CredentialModals.css';

const OFFICIAL_PLATFORMS = [
  { id: 'antigravity', name: 'Antigravity', importFile: 'refresh_token / JSON', supportsDirectOAuth: true },
  { id: 'codex', name: 'Codex', importFile: 'auth.json', supportsDirectOAuth: true },
  { id: 'claude', name: 'Claude Code', importFile: '.credentials.json', supportsDirectOAuth: false },
  { id: 'gemini', name: 'Gemini CLI', importFile: 'oauth_creds.json', supportsDirectOAuth: false },
] as const;

type OfficialPlatId = (typeof OFFICIAL_PLATFORMS)[number]['id'];
type ModalMode = 'oauth' | 'import' | 'capture';

interface OAuthStartResp {
  ok?: boolean;
  sessionId?: string;
  authUrl?: string;
  redirectUri?: string;
  callbackListening?: boolean;
  error?: string;
}

interface OAuthStatusResp {
  ok?: boolean;
  status?: 'pending' | 'completed' | 'error' | 'expired';
  email?: string;
  plan?: string;
  error?: string;
}

export function OfficialAccountModal() {
  const { state, officialModal, closeOfficialModal, refreshState, pushToast } = useApp();

  const [platId, setPlatId] = useState<OfficialPlatId>('antigravity');
  const [mode, setMode] = useState<ModalMode>('oauth');
  const [importLabel, setImportLabel] = useState('');
  const [importJson, setImportJson] = useState('');
  const [oauthSessionId, setOauthSessionId] = useState('');
  const [oauthAuthUrl, setOauthAuthUrl] = useState('');
  const [oauthListening, setOauthListening] = useState(false);
  const [oauthCodeInput, setOauthCodeInput] = useState('');
  const [busy, setBusy] = useState<'none' | 'capture' | 'login' | 'copy' | 'exchange' | 'import'>('none');
  const [feedback, setFeedback] = useState<{ text: string; tone: 'ok' | 'err' } | null>(null);
  const pollRef = useRef<ReturnType<typeof setInterval> | null>(null);

  const stopPolling = useCallback(() => {
    if (pollRef.current) {
      clearInterval(pollRef.current);
      pollRef.current = null;
    }
  }, []);

  useEffect(() => {
    if (!officialModal.open) {
      stopPolling();
      return;
    }
    const valid = OFFICIAL_PLATFORMS.some((p) => p.id === officialModal.platformId);
    setPlatId((valid ? officialModal.platformId : 'antigravity') as OfficialPlatId);
    setMode('oauth');
    setImportLabel('');
    setImportJson('');
    setOauthSessionId('');
    setOauthAuthUrl('');
    setOauthListening(false);
    setOauthCodeInput('');
    setFeedback(null);
    return () => stopPolling();
  }, [officialModal.open, officialModal.platformId, stopPolling]);

  const meta = OFFICIAL_PLATFORMS.find((p) => p.id === platId) ?? OFFICIAL_PLATFORMS[0];
  const live = state?.officialLive?.[platId];
  const hasLive = Boolean(live && (live.loggedIn || live.email || live.accountUid));

  const startStatusPolling = useCallback(
    (sid: string, platformName: string) => {
      stopPolling();
      pollRef.current = setInterval(() => {
        void apiGet<OAuthStatusResp>(`/api/official-accounts/oauth/status?sessionId=${encodeURIComponent(sid)}`)
          .then(async (res) => {
            if (res.status === 'completed') {
              stopPolling();
              await refreshState();
              closeOfficialModal();
              pushToast({
                text: `已授权接入 ${platformName} 账号 ${res.email || ''}（${res.plan || '已同步额度'}）`,
                tone: 'ok',
              });
            } else if (res.status === 'error' || res.status === 'expired') {
              stopPolling();
              setFeedback({ text: res.error || '授权未完成，请重试', tone: 'err' });
            }
          })
          .catch(() => {});
      }, 1500);
    },
    [stopPolling, refreshState, closeOfficialModal, pushToast],
  );

  if (!officialModal.open) return null;

  const resetOAuthState = () => {
    stopPolling();
    setOauthSessionId('');
    setOauthAuthUrl('');
    setOauthListening(false);
    setOauthCodeInput('');
    setFeedback(null);
  };

  const triggerAutoQuota = (newId?: string) => {
    if (!newId) return;
    void apiPost('/api/official-accounts/quota', { id: newId })
      .then(() => refreshState())
      .catch(() => {});
  };

  const handleStartOAuth = async (openBrowser: boolean) => {
    setBusy(openBrowser ? 'login' : 'copy');
    setFeedback(null);
    try {
      if (!openBrowser && oauthAuthUrl && oauthSessionId) {
        await navigator.clipboard.writeText(oauthAuthUrl);
        pushToast({ text: '已复制授权链接', tone: 'ok', durationMs: 2200 });
        return;
      }
      const res = await apiPost<OAuthStartResp>('/api/official-accounts/oauth/start', {
        platform: platId,
        openBrowser,
      });
      if (!res.ok || !res.sessionId || !res.authUrl) {
        throw new Error(res.error || '无法生成授权链接');
      }
      setOauthSessionId(res.sessionId);
      setOauthAuthUrl(res.authUrl);
      setOauthListening(Boolean(res.callbackListening));
      if (res.callbackListening) {
        startStatusPolling(res.sessionId, meta.name);
      }
      if (!openBrowser) {
        try {
          await navigator.clipboard.writeText(res.authUrl);
          pushToast({ text: '已复制授权链接，请在浏览器打开完成登录', tone: 'ok' });
        } catch {
          setFeedback({ text: '已生成授权链接，请手动复制或在浏览器打开', tone: 'ok' });
        }
      } else {
        setFeedback({
          text: res.callbackListening
            ? '已在浏览器打开授权页，点击允许后将自动入库并同步实时额度'
            : '已在浏览器打开授权页，完成后请粘贴回调链接或授权码并点击「确认授权」',
          tone: 'ok',
        });
      }
    } catch (err) {
      setFeedback({
        text: err instanceof Error ? err.message : String(err),
        tone: 'err',
      });
    } finally {
      setBusy('none');
    }
  };

  const handleExchangeCode = async () => {
    const raw = oauthCodeInput.trim();
    if (!oauthSessionId) {
      setFeedback({ text: '请先点击「打开浏览器授权」或「复制授权链接」发起会话', tone: 'err' });
      return;
    }
    if (!raw) {
      setFeedback({ text: '请粘贴授权码或完整回调链接', tone: 'err' });
      return;
    }
    setBusy('exchange');
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; email?: string; plan?: string; error?: string }>(
        '/api/official-accounts/oauth/exchange',
        {
          sessionId: oauthSessionId,
          codeOrUrl: raw,
          label: importLabel.trim(),
        },
      );
      if (!res.ok) throw new Error(res.error || '授权交换失败');
      stopPolling();
      await refreshState();
      closeOfficialModal();
      pushToast({
        text: `已成功接入 ${meta.name} 账号 ${res.email || ''}${res.plan ? `（${res.plan}）` : ''}`,
        tone: 'ok',
      });
    } catch (err) {
      setFeedback({
        text: err instanceof Error ? err.message : String(err),
        tone: 'err',
      });
    } finally {
      setBusy('none');
    }
  };

  const handleCliBrowserLogin = async () => {
    setBusy('login');
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; message?: string }>('/api/official-accounts/login', {
        platform: platId,
      });
      setFeedback({
        text: res.message || `已发起 ${meta.name} 官方登录，完成后将自动捕获入库`,
        tone: 'ok',
      });
      setTimeout(() => void refreshState(), 4000);
      setTimeout(() => void refreshState(), 10000);
    } catch (err) {
      setFeedback({
        text: `启动登录失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusy('none');
    }
  };

  const handleCapture = async () => {
    setBusy('capture');
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; id?: string; account?: { id?: string } }>(
        '/api/official-accounts/capture',
        { platform: platId, label: importLabel.trim() },
      );
      const newId = res.id || res.account?.id || '';
      await refreshState();
      closeOfficialModal();
      pushToast({ text: `已捕获 ${meta.name} 官方账号入库，正在同步额度`, tone: 'ok' });
      triggerAutoQuota(newId);
    } catch (err) {
      setFeedback({
        text: `捕获失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusy('none');
    }
  };

  const handleImport = async () => {
    const raw = importJson.trim();
    if (!raw) {
      setFeedback({ text: `请先粘贴 ${meta.importFile} 内容`, tone: 'err' });
      return;
    }
    setBusy('import');
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; id?: string; count?: number; account?: { id?: string }; error?: string }>(
        '/api/official-accounts/import',
        {
          platform: platId,
          label: importLabel.trim(),
          payload: raw,
        },
      );
      if (!res.ok) throw new Error(res.error || '导入失败');
      const newId = res.id || res.account?.id || '';
      await refreshState();
      closeOfficialModal();
      const cnt = res.count && res.count > 1 ? `（共 ${res.count} 个）` : '';
      pushToast({ text: `已导入 ${meta.name} 官方账号${cnt}并同步实时额度`, tone: 'ok' });
      if (platId !== 'antigravity') {
        triggerAutoQuota(newId);
      }
    } catch (err) {
      setFeedback({
        text: `导入失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusy('none');
    }
  };

  return (
    <div
      className="ohlao-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label={`添加 ${meta.name} 官方账号`}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) closeOfficialModal();
      }}
    >
      <div className="ohlao-modal-card" style={{ width: 'min(540px, 94vw)' }}>
        <div className="ohlao-modal-head">
          <div className="ohlao-modal-title">添加官方账号</div>
          <button type="button" className="ohlao-icon-btn" aria-label="关闭" onClick={closeOfficialModal}>
            <X size={15} />
          </button>
        </div>

        <div className="ohlao-modal-body">
          {/* 4-Client Platform Pill Switcher */}
          <div className="cm-field">
            <span className="cm-label">客户端</span>
            <div className="cm-pills" role="radiogroup" aria-label="选择客户端">
              {OFFICIAL_PLATFORMS.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  role="radio"
                  aria-checked={platId === p.id}
                  className={`cm-pill-btn${platId === p.id ? ' active' : ''}`}
                  onClick={() => {
                    setPlatId(p.id);
                    resetOAuthState();
                  }}
                >
                  {p.name}
                </button>
              ))}
            </div>
          </div>

          {/* Unified 3-mode Tabs: OAuth | Token/JSON | Local Capture */}
          <div className="cm-seg-tabs" role="tablist" aria-label="接入方式">
            <button
              type="button"
              role="tab"
              aria-selected={mode === 'oauth'}
              className={`cm-seg-tab${mode === 'oauth' ? ' active' : ''}`}
              onClick={() => {
                setMode('oauth');
                setFeedback(null);
              }}
            >
              <Globe size={13} strokeWidth={1.9} />
              <span>{platId === 'antigravity' ? 'Google 统一授权' : '浏览器授权'}</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={mode === 'import'}
              className={`cm-seg-tab${mode === 'import' ? ' active' : ''}`}
              onClick={() => {
                setMode('import');
                setFeedback(null);
              }}
            >
              <KeyRound size={13} strokeWidth={1.9} />
              <span>Token / JSON</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={mode === 'capture'}
              className={`cm-seg-tab${mode === 'capture' ? ' active' : ''}`}
              onClick={() => {
                setMode('capture');
                setFeedback(null);
              }}
            >
              <Laptop size={13} strokeWidth={1.9} />
              <span>本机捕获</span>
              {hasLive && <span className="ohlao-dot ok" aria-hidden="true" />}
            </button>
          </div>

          {mode === 'oauth' && meta.supportsDirectOAuth && (
            <div className="cm-action-card">
              <div className="cm-oauth-btn-row">
                <UiButton
                  variant="primary"
                  block
                  loading={busy === 'login'}
                  disabled={busy !== 'none'}
                  onClick={() => void handleStartOAuth(true)}
                >
                  <ExternalLink size={14} />
                  <span>打开浏览器授权</span>
                </UiButton>
                <UiButton
                  variant="outline"
                  loading={busy === 'copy'}
                  disabled={busy !== 'none'}
                  onClick={() => void handleStartOAuth(false)}
                >
                  <Copy size={13} />
                  <span>复制授权链接</span>
                </UiButton>
              </div>

              {oauthListening && (
                <div className="cm-oauth-listening">
                  <span className="ohlao-dot ok" />
                  <span>本机回调监听中，浏览器授权完成后将自动入库</span>
                </div>
              )}

              <div className="cm-field" style={{ marginTop: 4 }}>
                <label className="cm-label" htmlFor="off-oauth-code">
                  授权码 / 回调链接（手动兜底）
                </label>
                <input
                  id="off-oauth-code"
                  type="text"
                  className="cm-input mono"
                  value={oauthCodeInput}
                  onChange={(e) => setOauthCodeInput(e.target.value)}
                  placeholder={
                    platId === 'antigravity'
                      ? '粘贴 Google 授权码或 http://localhost:8085/callback?code=...'
                      : '粘贴回调链接或授权码…'
                  }
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && oauthCodeInput.trim()) void handleExchangeCode();
                  }}
                />
              </div>

              <UiButton
                variant="outline"
                block
                loading={busy === 'exchange'}
                disabled={busy !== 'none' || !oauthCodeInput.trim()}
                onClick={() => void handleExchangeCode()}
              >
                <Check size={14} />
                <span>确认授权</span>
              </UiButton>
            </div>
          )}

          {mode === 'oauth' && !meta.supportsDirectOAuth && (
            <div className="cm-action-card">
              <div style={{ fontSize: 13.5, fontWeight: 600 }}>{meta.name} 官方终端授权</div>
              <UiButton
                variant="primary"
                block
                loading={busy === 'login'}
                disabled={busy !== 'none'}
                onClick={() => void handleCliBrowserLogin()}
              >
                <Globe size={14} />
                <span>启动 {meta.name} 官方登录</span>
              </UiButton>
            </div>
          )}

          {mode === 'import' && (
            <div className="cm-action-card">
              <div className="cm-field">
                <label className="cm-label" htmlFor="off-imp-label">
                  账号备注（选填）
                </label>
                <input
                  id="off-imp-label"
                  type="text"
                  className="cm-input"
                  value={importLabel}
                  onChange={(e) => setImportLabel(e.target.value)}
                  placeholder="如：主力 Pro 号 / 备用号"
                  autoComplete="off"
                />
              </div>
              <div className="cm-field">
                <label className="cm-label" htmlFor="off-imp-json">
                  {platId === 'antigravity' ? 'refresh_token 或导出 JSON（支持批量）' : `${meta.importFile} 内容`}
                </label>
                <textarea
                  id="off-imp-json"
                  className="cm-textarea"
                  rows={5}
                  value={importJson}
                  onChange={(e) => setImportJson(e.target.value)}
                  placeholder={
                    platId === 'antigravity'
                      ? '粘贴 1//...（每行一个）或 Cockpit / Antigravity 凭证 JSON / 数组…'
                      : `粘贴 ${meta.importFile} 的 JSON 内容…`
                  }
                  spellCheck={false}
                />
              </div>
              <UiButton
                variant="primary"
                block
                loading={busy === 'import'}
                disabled={busy !== 'none'}
                onClick={() => void handleImport()}
              >
                <span>导入并同步实时额度</span>
              </UiButton>
            </div>
          )}

          {mode === 'capture' && (
            <div className="cm-action-card">
              {hasLive && live ? (
                <div className="cm-live-card" style={{ border: 0, padding: 0, background: 'transparent' }}>
                  <div style={{ minWidth: 0, flex: 1, display: 'flex', flexDirection: 'column', gap: 2 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <span className="ohlao-dot ok" />
                      <span style={{ fontSize: 13, fontWeight: 600 }}>检测到本机官方登录</span>
                      {live.plan && <span className="ohlao-side-count">{live.plan}</span>}
                    </div>
                    <span style={{ fontSize: 12.5, color: 'var(--ui-muted)', wordBreak: 'break-all' }}>
                      {live.email || live.label || '已检测到官方凭据'}
                    </span>
                  </div>
                  <UiButton
                    variant="primary"
                    size="sm"
                    loading={busy === 'capture'}
                    disabled={busy !== 'none'}
                    onClick={() => void handleCapture()}
                  >
                    {live.captured ? '更新快照并刷新' : '捕获入库'}
                  </UiButton>
                </div>
              ) : (
                <div style={{ fontSize: 12.5, color: 'var(--ui-muted)' }}>
                  未检测到本机 {meta.name} 已登录凭据，可切换上方「{platId === 'antigravity' ? 'Google 统一授权' : '浏览器授权'}」或「Token / JSON」直接接入。
                </div>
              )}
            </div>
          )}

          {feedback && (
            <div className={`cm-feedback ${feedback.tone}`} role="status">
              {feedback.text}
            </div>
          )}
        </div>

        <div className="ohlao-modal-foot">
          <UiButton variant="ghost" size="sm" onClick={closeOfficialModal}>
            关闭
          </UiButton>
        </div>
      </div>
    </div>
  );
}
