import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Check, Copy, ExternalLink, FileUp, Globe, KeyRound, Laptop, X } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import '@/shared/styles/CredentialModals.css';

const OFFICIAL_PLATFORMS = [
  {
    id: 'antigravity',
    name: 'Antigravity',
    oauthTabLabel: 'Google 授权',
    codeLabel: '授权码 / 回调链接',
    codePlaceholder: '粘贴 Google 授权码或 http://localhost:8085/callback?code=...',
    importLabel: 'refresh_token 或导出 JSON（支持批量）',
    importPlaceholder: '粘贴 1//...（每行一个）或 Antigravity / Cockpit 导出的 JSON / 数组…',
    hasLoopback: true,
  },
  {
    id: 'codex',
    name: 'Codex',
    oauthTabLabel: 'ChatGPT 授权',
    codeLabel: '授权码 / 回调链接',
    codePlaceholder: '粘贴回调链接 http://localhost:1455/auth/callback?code=... 或授权码',
    importLabel: 'auth.json 或 refresh_token（支持批量）',
    importPlaceholder: '粘贴 ~/.codex/auth.json、refresh_token（每行一个）或账号 JSON 数组…',
    hasLoopback: true,
  },
  {
    id: 'claude',
    name: 'Claude Code',
    oauthTabLabel: 'Claude 授权',
    codeLabel: '授权码 / 回调链接',
    codePlaceholder: '粘贴回调链接 http://localhost:54545/callback?code=... 或 code#state',
    importLabel: '.credentials.json 或 refresh_token（支持批量）',
    importPlaceholder: '粘贴 ~/.claude/.credentials.json、sk-ant-ort01-...（每行一个）或 JSON 数组…',
    hasLoopback: true,
  },
  {
    id: 'gemini',
    name: 'Gemini CLI',
    oauthTabLabel: 'Google 授权',
    codeLabel: 'Google 授权码',
    codePlaceholder: '浏览器允许后复制 codeassist.google.com 页面显示的授权码粘贴到此…',
    importLabel: 'oauth_creds.json 或 refresh_token（支持批量）',
    importPlaceholder: '粘贴 ~/.gemini/oauth_creds.json、1//...（每行一个）或 JSON 数组…',
    hasLoopback: false,
  },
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

interface ExitIPResp {
  ok?: boolean;
  ip?: string;
  loc?: string;
  colo?: string;
  warp?: string;
  tls?: string;
  host?: string;
  latencyMs?: number;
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
  const [busy, setBusy] = useState<'none' | 'capture' | 'captureAll' | 'external' | 'login' | 'copy' | 'exchange' | 'import'>('none');
  const [feedback, setFeedback] = useState<{ text: string; tone: 'ok' | 'err' } | null>(null);
  const [extSources, setExtSources] = useState<Array<{ id: string; name: string; newCount: number; officialCount: number; keyCount: number }>>([]);
  const [extTotalNew, setExtTotalNew] = useState(0);
  const [exitIp, setExitIp] = useState<ExitIPResp | null>(null);
  const [checkingIp, setCheckingIp] = useState(false);
  const pollRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const activeOAuthRef = useRef<{ sessionId: string; platform: string } | null>(null);

  const reauthAccountId = officialModal.targetAccountId || '';
  const reauthEmail = officialModal.expectedEmail || '';
  const isReauth = Boolean(reauthAccountId);
  const isPlatformLocked = Boolean(officialModal.lockPlatform) || isReauth;

  const pollCleanupRef = useRef<(() => void) | null>(null);

  const stopPolling = useCallback(() => {
    if (pollRef.current) {
      clearInterval(pollRef.current);
      pollRef.current = null;
    }
    if (pollCleanupRef.current) {
      pollCleanupRef.current();
      pollCleanupRef.current = null;
    }
  }, []);

  const cancelActiveOAuth = useCallback(() => {
    const active = activeOAuthRef.current;
    if (!active) return;
    activeOAuthRef.current = null;
    void apiPost('/api/official-accounts/oauth/cancel', {
      sessionId: active.sessionId,
      platform: active.platform,
    }).catch(() => {});
  }, []);

  useEffect(() => {
    if (!officialModal.open) {
      stopPolling();
      cancelActiveOAuth();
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
    setExitIp(null);
    setCheckingIp(false);
    void apiGet<{
      ok?: boolean;
      sources?: Array<{ id: string; name: string; newCount: number; officialCount: number; keyCount: number }>;
      totalNew?: number;
    }>('/api/accounts/external-tools')
      .then((res) => {
        if (res?.ok) {
          setExtSources(res.sources ?? []);
          setExtTotalNew(res.totalNew ?? 0);
        }
      })
      .catch(() => {});
    return () => {
      stopPolling();
      cancelActiveOAuth();
    };
  }, [officialModal.open, officialModal.platformId, officialModal.targetAccountId, stopPolling, cancelActiveOAuth]);

  const meta = OFFICIAL_PLATFORMS.find((p) => p.id === platId) ?? OFFICIAL_PLATFORMS[0];
  const liveMap = state?.officialLive ?? {};

  const allLiveDetected = useMemo(
    () =>
      OFFICIAL_PLATFORMS.filter((p) => {
        const lv = liveMap[p.id];
        return Boolean(lv && (lv.loggedIn || lv.email || lv.accountUid));
      }),
    [liveMap],
  );

  const scopedLiveDetected = useMemo(
    () =>
      isPlatformLocked
        ? allLiveDetected.filter((p) => p.id === platId)
        : allLiveDetected,
    [allLiveDetected, isPlatformLocked, platId],
  );

  const startStatusPolling = useCallback(
    (sid: string, platformName: string) => {
      stopPolling();
      let inflight = false;
      let errCount = 0;
      const pollOnce = () => {
        if (inflight) return;
        inflight = true;
        void apiGet<OAuthStatusResp>(`/api/official-accounts/oauth/status?sessionId=${encodeURIComponent(sid)}`)
          .then(async (res) => {
            errCount = 0;
            if (res.status === 'completed') {
              stopPolling();
              activeOAuthRef.current = null;
              await refreshState();
              closeOfficialModal();
              pushToast({
                text: `已授权接入 ${platformName} 账号 ${res.email || ''}${res.plan ? `（${res.plan}）` : ''}`,
                tone: 'ok',
              });
            } else if (res.status === 'error' || res.status === 'expired') {
              stopPolling();
              activeOAuthRef.current = null;
              setFeedback({ text: res.error || '授权未完成，请重试', tone: 'err' });
            }
          })
          .catch((err) => {
            errCount += 1;
            if (errCount === 3) {
              setFeedback({
                text: `轮询回调状态异常：${err instanceof Error ? err.message : String(err)}`,
                tone: 'err',
              });
            }
          })
          .finally(() => {
            inflight = false;
          });
      };
      pollRef.current = setInterval(pollOnce, 850);
      const onFocus = () => pollOnce();
      const onVis = () => {
        if (document.visibilityState === 'visible') pollOnce();
      };
      window.addEventListener('focus', onFocus);
      document.addEventListener('visibilitychange', onVis);
      pollCleanupRef.current = () => {
        window.removeEventListener('focus', onFocus);
        document.removeEventListener('visibilitychange', onVis);
      };
    },
    [stopPolling, refreshState, closeOfficialModal, pushToast],
  );

  if (!officialModal.open) return null;

  const resetOAuthState = () => {
    stopPolling();
    cancelActiveOAuth();
    setOauthSessionId('');
    setOauthAuthUrl('');
    setOauthListening(false);
    setOauthCodeInput('');
    setFeedback(null);
    setExitIp(null);
    setCheckingIp(false);
  };

  const handleClose = () => {
    stopPolling();
    cancelActiveOAuth();
    closeOfficialModal();
  };

  const handleCheckExitIp = async () => {
    if (checkingIp) return;
    setCheckingIp(true);
    try {
      const res = await apiGet<ExitIPResp>(
        `/api/official-accounts/exit-ip?platform=${encodeURIComponent(platId)}`,
      );
      setExitIp(res);
    } catch (err) {
      setExitIp({
        ok: false,
        error: err instanceof Error ? err.message : '出口 IP 探测失败',
      });
    } finally {
      setCheckingIp(false);
    }
  };

  const triggerAutoQuota = (platform: string, newId?: string) => {
    const body = newId ? { id: newId } : { platform };
    void apiPost('/api/official-accounts/quota', body)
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
        ...(reauthAccountId ? { targetAccountId: reauthAccountId } : {}),
      });
      if (!res.ok || !res.sessionId || !res.authUrl) {
        throw new Error(res.error || '无法生成授权链接');
      }
      activeOAuthRef.current = { sessionId: res.sessionId, platform: platId };
      setOauthSessionId(res.sessionId);
      setOauthAuthUrl(res.authUrl);
      setOauthListening(Boolean(res.callbackListening));
      if (res.callbackListening) {
        startStatusPolling(res.sessionId, meta.name);
      }
      if (!openBrowser) {
        try {
          await navigator.clipboard.writeText(res.authUrl);
          pushToast({ text: `已复制 ${meta.name} 授权链接`, tone: 'ok' });
        } catch {
          setFeedback({ text: '已生成授权链接，请手动复制后在浏览器打开', tone: 'ok' });
        }
      } else {
        setFeedback({
          text: res.callbackListening
            ? '已在浏览器打开授权页，点击允许后将自动入库并同步实时额度'
            : '已在浏览器打开授权页，完成后复制页面显示的授权码粘贴到下方并点「确认授权」',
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
      setFeedback({ text: '请先点击「打开浏览器授权」或「复制授权链接」发起本次授权', tone: 'err' });
      return;
    }
    if (!raw) {
      setFeedback({ text: `请粘贴 ${meta.codeLabel}`, tone: 'err' });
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
      activeOAuthRef.current = null;
      await refreshState();
      closeOfficialModal();
      pushToast({
        text: `已接入 ${meta.name} 账号 ${res.email || ''}${res.plan ? `（${res.plan}）` : ''}`,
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

  const handlePickImportFile = async (file: File) => {
    try {
      const txt = await file.text();
      setImportJson(txt);
      pushToast({ text: `已载入 ${file.name}`, tone: 'ok', durationMs: 2000 });
    } catch (err) {
      setFeedback({ text: `读取文件失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleImport = async () => {
    const raw = importJson.trim();
    if (!raw) {
      setFeedback({ text: `请先粘贴或选择凭证文件`, tone: 'err' });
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
      pushToast({ text: `已导入 ${meta.name} 官方账号${cnt}，正在同步额度`, tone: 'ok' });
      if (platId !== 'antigravity') {
        triggerAutoQuota(platId, res.count && res.count > 1 ? undefined : newId);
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

  const handleCaptureOne = async (targetPlat: OfficialPlatId) => {
    setBusy('capture');
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; id?: string; account?: { id?: string } }>(
        '/api/official-accounts/capture',
        { platform: targetPlat, label: targetPlat === platId ? importLabel.trim() : '' },
      );
      const newId = res.id || res.account?.id || '';
      await refreshState();
      const targetName = OFFICIAL_PLATFORMS.find((x) => x.id === targetPlat)?.name ?? targetPlat;
      closeOfficialModal();
      pushToast({ text: `已捕获 ${targetName} 本机登录并同步实时额度`, tone: 'ok' });
      triggerAutoQuota(targetPlat, newId);
    } catch (err) {
      setFeedback({
        text: `捕获失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setBusy('none');
    }
  };

  const handleCaptureAllDetected = async () => {
    if (allLiveDetected.length === 0) return;
    setBusy('captureAll');
    setFeedback(null);
    let okCount = 0;
    for (const p of allLiveDetected) {
      try {
        await apiPost('/api/official-accounts/capture', { platform: p.id, label: '' });
        okCount += 1;
      } catch {
        // continue capturing other detected clients
      }
    }
    await refreshState();
    setBusy('none');
    if (okCount > 0) {
      closeOfficialModal();
      pushToast({ text: `已一键捕获 ${okCount} 个本机官方账号，正在同步额度`, tone: 'ok' });
      void apiPost('/api/official-accounts/quota', {})
        .then(() => refreshState())
        .catch(() => {});
    } else {
      setFeedback({ text: '未能捕获任何本机登录凭证', tone: 'err' });
    }
  };

  return (
    <div
      className="ohlao-modal-backdrop is-top-anchored"
      role="dialog"
      aria-modal="true"
      aria-label={`${isReauth ? '重新授权' : '添加'} ${meta.name} 官方账号`}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) handleClose();
      }}
    >
      <div className="ohlao-modal-card" style={{ width: 'min(548px, 94vw)' }}>
        <div className="ohlao-modal-head">
          <div className="ohlao-modal-title" style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            {isPlatformLocked && <PlatformLogo id={platId} size={18} />}
            <span>
              {isReauth
                ? `重新授权 ${meta.name} 账号`
                : isPlatformLocked
                  ? `添加 ${meta.name} 官方账号`
                  : '添加官方账号'}
            </span>
          </div>
          <button type="button" className="ohlao-icon-btn" aria-label="关闭" onClick={handleClose}>
            <X size={15} />
          </button>
        </div>

        <div className="ohlao-modal-body">
          {isReauth ? (
            <div className="cm-reauth-banner">
              <div className="cm-reauth-id">
                <PlatformLogo id={platId} size={18} />
                <span className="cm-reauth-email" title={reauthEmail}>
                  {reauthEmail || `${meta.name} 目标账号`}
                </span>
              </div>
              <span className="cm-reauth-tag">同号校验</span>
            </div>
          ) : (
            <>
              {/* 4-Client Platform Pill Switcher — shown ONLY when opened from global pages (unlocked) */}
              {!isPlatformLocked && (
                <div className="cm-field">
                  <span className="cm-label">客户端</span>
                  <div className="cm-pills" role="radiogroup" aria-label="选择客户端">
                    {OFFICIAL_PLATFORMS.map((p) => {
                      const lv = liveMap[p.id];
                      const detected = Boolean(lv && (lv.loggedIn || lv.email || lv.accountUid));
                      return (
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
                          <PlatformLogo id={p.id} size={15} />
                          <span>{p.name}</span>
                          {detected && <span className="ohlao-dot ok" aria-hidden="true" />}
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}

              {/* Unified 3-Mode Cockpit Tabs across ALL 4 Clients */}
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
                  <span>{meta.oauthTabLabel}</span>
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
                  {scopedLiveDetected.length > 0 && <span className="ohlao-dot ok" aria-hidden="true" />}
                </button>
              </div>
            </>
          )}

          {/* Privacy-safe Cloudflare Exit IP Probe Bar (zero credentials sent) */}
          {(mode === 'oauth' || mode === 'import') && (
            <div className="cm-exit-ip-bar">
              <UiButton
                variant="outline"
                size="sm"
                loading={checkingIp}
                onClick={() => void handleCheckExitIp()}
              >
                {!checkingIp && <Globe size={13} />}
                <span>查看出口 IP</span>
              </UiButton>
              <div className="cm-exit-ip-copy">
                {exitIp ? (
                  exitIp.ok && exitIp.ip ? (
                    <div className="cm-exit-ip-result">
                      <span className="cm-exit-ip-addr">{exitIp.ip}</span>
                      {(exitIp.loc || exitIp.colo) && (
                        <span className="cm-exit-ip-pill">
                          {[exitIp.loc, exitIp.colo].filter(Boolean).join(' · ')}
                        </span>
                      )}
                      {exitIp.warp && exitIp.warp !== 'off' && (
                        <span className="cm-exit-ip-pill">WARP {exitIp.warp}</span>
                      )}
                      {typeof exitIp.latencyMs === 'number' && (
                        <span className="cm-exit-ip-meta">{exitIp.latencyMs}ms</span>
                      )}
                    </div>
                  ) : (
                    <span className="cm-exit-ip-err">{exitIp.error || '出口探测失败，请检查网络代理'}</span>
                  )
                ) : (
                  <span>
                    点击后向 claude.ai（Cloudflare）查询，不发送账号信息、Cookie 或授权凭据。结果仅代表本次检测。
                  </span>
                )}
              </div>
            </div>
          )}

          {/* Tab 1: Unified Browser OAuth for ALL 4 Clients */}
          {mode === 'oauth' && (
            <div className="cm-action-card">
              <div className="cm-oauth-btn-row">
                <UiButton
                  variant={oauthCodeInput.trim() ? 'outline' : 'primary'}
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
                  <span>等待浏览器授权回调…</span>
                </div>
              )}

              <div className="cm-field" style={{ marginTop: 4 }}>
                <div className="cm-field-head">
                  <label className="cm-label" htmlFor="off-oauth-code">
                    {meta.codeLabel}
                  </label>
                  <span className="cm-hint">{meta.hasLoopback ? '手动兜底' : '授权后复制粘贴'}</span>
                </div>
                <input
                  id="off-oauth-code"
                  type="text"
                  className="cm-input mono"
                  value={oauthCodeInput}
                  onChange={(e) => setOauthCodeInput(e.target.value)}
                  placeholder={meta.codePlaceholder}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && oauthCodeInput.trim()) void handleExchangeCode();
                  }}
                />
              </div>

              <UiButton
                variant={oauthCodeInput.trim() ? 'primary' : 'outline'}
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

          {/* Tab 2: Token / JSON / File Import for ALL 4 Clients */}
          {mode === 'import' && (
            <div className="cm-action-card">
              <input
                ref={fileInputRef}
                type="file"
                accept=".json,.txt,application/json,text/plain"
                style={{ display: 'none' }}
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) void handlePickImportFile(f);
                  e.target.value = '';
                }}
              />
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
                  placeholder="如：主力 Pro 号 / 公司账号"
                  autoComplete="off"
                />
              </div>
              <div className="cm-field">
                <div className="cm-field-head">
                  <label className="cm-label" htmlFor="off-imp-json">
                    {meta.importLabel}
                  </label>
                  <UiButton
                    variant="ghost"
                    size="sm"
                    style={{ height: 24, padding: '0 8px' }}
                    onClick={() => fileInputRef.current?.click()}
                  >
                    <FileUp size={12} />
                    <span>选择文件</span>
                  </UiButton>
                </div>
                <textarea
                  id="off-imp-json"
                  className="cm-textarea"
                  rows={5}
                  value={importJson}
                  onChange={(e) => setImportJson(e.target.value)}
                  placeholder={meta.importPlaceholder}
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
                <span>导入并同步额度</span>
              </UiButton>
            </div>
          )}

          {/* Tab 3: Local Capture across ALL 4 Clients + External Tools Migration */}
          {mode === 'capture' && (
            <div className="cm-action-card">
              {extSources.length > 0 && (
                <div className="cm-capture-row">
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <span style={{ fontSize: 13, fontWeight: 600 }}>旧工具配置迁移</span>
                      {extSources.map((s) => (
                        <span key={s.id} className="ohlao-side-count">
                          {s.name} {s.newCount > 0 ? `+${s.newCount}` : `${s.officialCount + s.keyCount}`}
                        </span>
                      ))}
                    </div>
                  </div>
                  <UiButton
                    variant="primary"
                    size="sm"
                    loading={busy === 'external'}
                    disabled={busy !== 'none'}
                    onClick={async () => {
                      setBusy('external');
                      setFeedback(null);
                      try {
                        const res = await apiPost<{
                          ok?: boolean;
                          importedOfficial?: number;
                          importedKeys?: number;
                          error?: string;
                        }>('/api/accounts/external-tools/import', {});
                        if (!res?.ok) throw new Error(res?.error || '导入失败');
                        await refreshState();
                        closeOfficialModal();
                        const tot = (res.importedOfficial ?? 0) + (res.importedKeys ?? 0);
                        pushToast({
                          text:
                            tot > 0
                              ? `已导入 ${res.importedOfficial ?? 0} 个官方账号、${res.importedKeys ?? 0} 个 API Key`
                              : '无新增可导入账号',
                          tone: 'ok',
                        });
                        if ((res.importedOfficial ?? 0) > 0) {
                          void apiPost('/api/official-accounts/quota', {})
                            .then(() => refreshState())
                            .catch(() => {});
                        }
                      } catch (err) {
                        setFeedback({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
                      } finally {
                        setBusy('none');
                      }
                    }}
                  >
                    {extTotalNew > 0 ? `一键导入 (${extTotalNew})` : '重新扫描导入'}
                  </UiButton>
                </div>
              )}

              {scopedLiveDetected.length === 0 ? (
                extSources.length === 0 && (
                  <div style={{ fontSize: 12.5, color: 'var(--ui-muted)' }}>
                    {isPlatformLocked
                      ? `未检测到本机 ${meta.name} 登录凭证，可先在客户端登录或使用浏览器授权 / Token 导入`
                      : '未检测到本机登录凭证'}
                  </div>
                )
              ) : (
                <div className="cm-capture-list">
                  {scopedLiveDetected.map((p) => {
                    const lv = liveMap[p.id];
                    return (
                      <div key={p.id} className="cm-capture-row">
                        <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flex: 1 }}>
                          <PlatformLogo id={p.id} size={22} />
                          <div style={{ minWidth: 0, flex: 1 }}>
                            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                              <span style={{ fontSize: 13, fontWeight: 600 }}>{p.name}</span>
                              {lv?.plan && <span className="ohlao-side-count">{lv.plan}</span>}
                            </div>
                            <div
                              style={{
                                fontSize: 12,
                                color: 'var(--ui-muted)',
                                whiteSpace: 'nowrap',
                                overflow: 'hidden',
                                textOverflow: 'ellipsis',
                              }}
                            >
                              {lv?.email || lv?.label || '已登录'}
                            </div>
                          </div>
                        </div>
                        <UiButton
                          variant={p.id === platId ? 'primary' : 'outline'}
                          size="sm"
                          loading={busy === 'capture' && p.id === platId}
                          disabled={busy !== 'none'}
                          onClick={() => void handleCaptureOne(p.id)}
                        >
                          {lv?.captured ? '更新快照' : '捕获入库'}
                        </UiButton>
                      </div>
                    );
                  })}

                  {scopedLiveDetected.length > 1 && (
                    <UiButton
                      variant="outline"
                      block
                      loading={busy === 'captureAll'}
                      disabled={busy !== 'none'}
                      onClick={() => void handleCaptureAllDetected()}
                    >
                      <span>一键捕获全部（{scopedLiveDetected.length} 端）</span>
                    </UiButton>
                  )}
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
          <UiButton variant="ghost" size="sm" onClick={handleClose}>
            关闭
          </UiButton>
        </div>
      </div>
    </div>
  );
}
