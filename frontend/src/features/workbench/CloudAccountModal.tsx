import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Cloud,
  Download,
  ExternalLink,
  KeyRound,
  LogOut,
  Plus,
  RefreshCw,
  Shield,
  Trash2,
  X,
} from 'lucide-react';
import { UiBadge, UiButton, UiCheckbox, UiEmptyState } from '@ai-design-system/react/core';
import { apiGet, apiPost, cleanHost, openExternalUrl } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type { AccountCloudKey, AccountGroup, AccountState } from '@/shared/types';
import '@/shared/styles/ModalsCommon.css';

interface LoginResp {
  ok: boolean;
  error?: string;
  needCaptcha?: boolean;
  loginUrl?: string;
  requires2FA?: boolean;
  tempToken?: string;
  emailMasked?: string;
  siteUrl?: string;
  state?: AccountState;
}

interface CloudKeyResp extends AccountCloudKey {
  groupName?: string;
  groupPlatform?: string;
  isLocalCurrent?: boolean;
}

export function CloudAccountModal() {
  const {
    state,
    refreshState,
    cloudAccountModal,
    closeCloudAccountModal,
    pushToast,
  } = useApp();

  const [acct, setAcct] = useState<AccountState | null>(null);
  const [groups, setGroups] = useState<AccountGroup[]>([]);
  const [cloudKeys, setCloudKeys] = useState<CloudKeyResp[]>([]);
  const [loading, setLoading] = useState(false);

  // Auth form state
  const [authMode, setAuthMode] = useState<'password' | 'token'>('password');
  const [siteUrl, setSiteUrl] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [token, setToken] = useState('');
  const [authBusy, setAuthBusy] = useState(false);
  const [authErr, setAuthErr] = useState('');
  const [captchaLoginUrl, setCaptchaLoginUrl] = useState('');

  // 2FA challenge state
  const [twoFA, setTwoFA] = useState<{ tempToken: string; emailMasked: string; siteUrl: string } | null>(null);
  const [totpCode, setTotpCode] = useState('');

  // Create key form state
  const [createOpen, setCreateOpen] = useState(false);
  const [newKeyName, setNewKeyName] = useState('');
  const [newKeyGroupId, setNewKeyGroupId] = useState('');
  const [saveLocal, setSaveLocal] = useState(true);
  const [setDefault, setSetDefault] = useState(false);
  const [createBusy, setCreateBusy] = useState(false);
  const [createErr, setCreateErr] = useState('');
  const [importingId, setImportingId] = useState<string | number | null>(null);
  const [updatingKeyId, setUpdatingKeyId] = useState<string | number | null>(null);
  const [deletingKeyId, setDeletingKeyId] = useState<string | number | null>(null);
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | number | null>(null);

  const siteOptions = useMemo(() => {
    const merged: string[] = [];
    const push = (u?: string) => {
      const s = (u ?? '').trim();
      if (s && !merged.includes(s)) merged.push(s);
    };
    for (const s of acct?.allowedSites ?? []) push(s);
    for (const s of state?.allowedSites ?? []) push(s);
    for (const s of state?.officialSites ?? []) push(s);
    for (const s of state?.customSites ?? []) push(s);
    if (state?.registerUrl) push(state.registerUrl);
    return merged;
  }, [acct?.allowedSites, state?.allowedSites, state?.officialSites, state?.customSites, state?.registerUrl]);

  const loadAccountBundle = useCallback(async () => {
    setLoading(true);
    try {
      const st = await apiGet<AccountState>('/api/account/state');
      setAcct(st);
      if (!siteUrl && st.siteUrl) {
        setSiteUrl(st.siteUrl);
      }
      if (st.loggedIn) {
        const [grpRes, keyRes] = await Promise.allSettled([
          apiGet<{ groups?: AccountGroup[] }>('/api/account/groups'),
          apiGet<{ keys?: CloudKeyResp[] }>('/api/account/keys'),
        ]);
        if (grpRes.status === 'fulfilled') {
          const list = grpRes.value.groups ?? [];
          setGroups(list);
          if (!newKeyGroupId && list.length > 0) {
            setNewKeyGroupId(String(list[0].id));
          }
        }
        if (keyRes.status === 'fulfilled') {
          setCloudKeys(keyRes.value.keys ?? []);
        }
      } else {
        setGroups([]);
        setCloudKeys([]);
      }
    } catch (err) {
      setAuthErr(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [siteUrl, newKeyGroupId]);

  useEffect(() => {
    if (!cloudAccountModal.open) return;
    setAuthErr('');
    setCaptchaLoginUrl('');
    setTwoFA(null);
    setTotpCode('');
    void loadAccountBundle();
  }, [cloudAccountModal.open, loadAccountBundle]);

  useEffect(() => {
    if (!siteUrl && siteOptions.length > 0) {
      setSiteUrl(siteOptions[0]);
    }
  }, [siteUrl, siteOptions]);

  if (!cloudAccountModal.open) return null;

  const isLoggedIn = Boolean(acct?.loggedIn);

  const handleLoginSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setAuthErr('');
    setCaptchaLoginUrl('');
    setAuthBusy(true);
    try {
      const payload =
        authMode === 'token'
          ? { siteUrl, token: token.trim() }
          : { siteUrl, email: email.trim(), password };
      const res = await apiPost<LoginResp>('/api/account/login', payload);
      if (res.requires2FA && res.tempToken) {
        setTwoFA({
          tempToken: res.tempToken,
          emailMasked: res.emailMasked || email,
          siteUrl: res.siteUrl || siteUrl,
        });
        return;
      }
      if (res.needCaptcha) {
        setCaptchaLoginUrl(res.loginUrl || (siteUrl ? `${siteUrl.replace(/\/$/, '')}/login` : ''));
        setAuthErr(res.error || '该站点开启了人机验证，请打开官网登录后粘贴个人令牌');
        return;
      }
      if (!res.ok) {
        setAuthErr(res.error || '登录失败');
        return;
      }
      setPassword('');
      setToken('');
      pushToast({ text: '云端账号登录成功', tone: 'ok' });
      await loadAccountBundle();
      await refreshState();
    } catch (err) {
      setAuthErr(err instanceof Error ? err.message : String(err));
    } finally {
      setAuthBusy(false);
    }
  };

  const handleTwoFASubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!twoFA) return;
    setAuthErr('');
    setAuthBusy(true);
    try {
      const res = await apiPost<LoginResp>('/api/account/login-2fa', {
        siteUrl: twoFA.siteUrl,
        tempToken: twoFA.tempToken,
        totpCode: totpCode.trim(),
      });
      if (!res.ok) {
        setAuthErr(res.error || '两步验证失败');
        return;
      }
      setTwoFA(null);
      setTotpCode('');
      setPassword('');
      pushToast({ text: '两步验证通过，已登录', tone: 'ok' });
      await loadAccountBundle();
      await refreshState();
    } catch (err) {
      setAuthErr(err instanceof Error ? err.message : String(err));
    } finally {
      setAuthBusy(false);
    }
  };

  const handleLogout = async () => {
    setAuthBusy(true);
    try {
      await apiPost('/api/account/logout', {});
      setAcct(null);
      setGroups([]);
      setCloudKeys([]);
      setCreateOpen(false);
      await refreshState();
      pushToast({ text: '已退出云端账号', tone: 'default' });
    } catch (err) {
      pushToast({ text: `退出失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setAuthBusy(false);
    }
  };

  const handleCreateKey = async (e: React.FormEvent) => {
    e.preventDefault();
    const name = newKeyName.trim();
    if (!name) {
      setCreateErr('请输入 Key 名称');
      return;
    }
    setCreateErr('');
    setCreateBusy(true);
    try {
      const payload: Record<string, unknown> = {
        name,
        saveLocal,
        setDefault,
      };
      if (newKeyGroupId) {
        payload.groupId = Number(newKeyGroupId);
      }
      const res = await apiPost<{ ok: boolean; savedLocal?: boolean; error?: string }>(
        '/api/account/keys/create',
        payload,
      );
      if (!res.ok) {
        setCreateErr(res.error || '创建失败');
        return;
      }
      setNewKeyName('');
      setCreateOpen(false);
      pushToast({
        text: res.savedLocal ? `已新建「${name}」并加密导入本地库` : `已新建云端 Key「${name}」`,
        tone: 'ok',
      });
      await loadAccountBundle();
      await refreshState();
    } catch (err) {
      setCreateErr(err instanceof Error ? err.message : String(err));
    } finally {
      setCreateBusy(false);
    }
  };

  const handleImportToLocal = async (k: CloudKeyResp) => {
    setImportingId(k.id);
    try {
      const res = await apiPost<{ ok: boolean; label?: string; alreadyExisted?: boolean; error?: string }>(
        '/api/account/keys/import-local',
        { id: k.id, setDefault: false },
      );
      if (!res.ok) {
        pushToast({ text: res.error || '导入失败', tone: 'err' });
        return;
      }
      pushToast({
        text: res.alreadyExisted ? '该 Key 已在本地凭证库中' : `已加密导入「${res.label || k.name}」`,
        tone: 'ok',
      });
      await loadAccountBundle();
      await refreshState();
    } catch (err) {
      pushToast({ text: `导入失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setImportingId(null);
    }
  };

  const handleUpdateKeyGroup = async (k: CloudKeyResp, nextGroupIdStr: string) => {
    const nextGroupId = nextGroupIdStr === '' ? 0 : Number(nextGroupIdStr);
    if (Number.isNaN(nextGroupId) || nextGroupId < 0) return;
    setUpdatingKeyId(k.id);
    try {
      const res = await apiPost<{ ok: boolean; error?: string }>('/api/account/keys/update', {
        id: k.id,
        groupId: nextGroupId,
      });
      if (!res.ok) {
        pushToast({ text: res.error || '修改分组失败', tone: 'err' });
        return;
      }
      pushToast({ text: `已更新「${k.name}」所属分组`, tone: 'ok' });
      await loadAccountBundle();
    } catch (err) {
      pushToast({ text: `修改分组失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setUpdatingKeyId(null);
    }
  };

  const handleDeleteCloudKey = async (k: CloudKeyResp) => {
    if (confirmDeleteId !== k.id) {
      setConfirmDeleteId(k.id);
      return;
    }
    setConfirmDeleteId(null);
    setDeletingKeyId(k.id);
    try {
      const res = await apiPost<{ ok: boolean; error?: string }>('/api/account/keys/delete', {
        id: k.id,
        removeLocal: Boolean(k.inLocalVault),
        localKeyId: k.localKeyId || undefined,
      });
      if (!res.ok) {
        pushToast({ text: res.error || '删除云端 Key 失败', tone: 'err' });
        return;
      }
      pushToast({ text: `已删除云端 Key「${k.name}」`, tone: 'warn' });
      await loadAccountBundle();
      await refreshState();
    } catch (err) {
      pushToast({ text: `删除失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setDeletingKeyId(null);
    }
  };

  return (
    <div
      className={`ohlao-modal-backdrop${isLoggedIn ? ' is-drawer' : ''}`}
      role="dialog"
      aria-modal="true"
      aria-label="云端账号"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) closeCloudAccountModal();
      }}
    >
      <div className={isLoggedIn ? 'ohlao-drawer-sheet sm' : 'ohlao-modal-card cloud-auth'}>
        <div className="ohlao-modal-head">
          <div className="ohlao-modal-title" style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            <Cloud size={16} strokeWidth={1.9} />
            <span>云端账号</span>
          </div>
          <button type="button" className="ohlao-icon-btn" aria-label="关闭" onClick={closeCloudAccountModal}>
            <X size={15} />
          </button>
        </div>

        <div className="ohlao-modal-body">
          {!isLoggedIn ? (
            twoFA ? (
              <form onSubmit={handleTwoFASubmit} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                <div className="cm-ok-box">
                  账号 {twoFA.emailMasked} 已开启两步验证，请输入 6 位动态验证码
                </div>
                <div className="cm-field">
                  <label className="cm-field-label" htmlFor="cloud-totp-input">
                    动态验证码
                  </label>
                  <input
                    id="cloud-totp-input"
                    type="text"
                    inputMode="numeric"
                    autoFocus
                    className="cm-input cm-mono"
                    placeholder="000000"
                    value={totpCode}
                    onChange={(e) => setTotpCode(e.target.value)}
                  />
                </div>
                {authErr && <div className="cm-err-box">{authErr}</div>}
                <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
                  <UiButton type="button" variant="ghost" size="sm" onClick={() => setTwoFA(null)}>
                    返回
                  </UiButton>
                  <UiButton type="submit" variant="primary" size="sm" loading={authBusy}>
                    <Shield size={14} />
                    验证并登录
                  </UiButton>
                </div>
              </form>
            ) : (
              <form onSubmit={handleLoginSubmit} style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                <div className="cm-seg-row" role="tablist" aria-label="登录方式">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={authMode === 'password'}
                    className={`cm-seg-btn${authMode === 'password' ? ' active' : ''}`}
                    style={{ flex: 1, justifyContent: 'center' }}
                    onClick={() => {
                      setAuthMode('password');
                      setAuthErr('');
                    }}
                  >
                    邮箱密码
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={authMode === 'token'}
                    className={`cm-seg-btn${authMode === 'token' ? ' active' : ''}`}
                    style={{ flex: 1, justifyContent: 'center' }}
                    onClick={() => {
                      setAuthMode('token');
                      setAuthErr('');
                    }}
                  >
                    个人令牌直连
                  </button>
                </div>

                {siteOptions.length > 0 && (
                  <div className="cm-field">
                    <label className="cm-field-label" htmlFor="cloud-site-select">
                      站点
                    </label>
                    <select
                      id="cloud-site-select"
                      className="cm-select cm-mono"
                      value={siteUrl}
                      onChange={(e) => setSiteUrl(e.target.value)}
                    >
                      {siteOptions.map((s) => (
                        <option key={s} value={s}>
                          {cleanHost(s)}
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                {authMode === 'password' ? (
                  <>
                    <div className="cm-field">
                      <label className="cm-field-label" htmlFor="cloud-email-input">
                        邮箱
                      </label>
                      <input
                        id="cloud-email-input"
                        type="email"
                        autoFocus
                        className="cm-input"
                        placeholder="name@example.com"
                        value={email}
                        onChange={(e) => setEmail(e.target.value)}
                      />
                    </div>
                    <div className="cm-field">
                      <label className="cm-field-label" htmlFor="cloud-password-input">
                        密码
                      </label>
                      <input
                        id="cloud-password-input"
                        type="password"
                        className="cm-input"
                        placeholder="输入登录密码"
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                      />
                    </div>
                  </>
                ) : (
                  <div className="cm-field">
                    <label className="cm-field-label" htmlFor="cloud-token-input">
                      JWT 或个人访问令牌（uak- / pak-）
                    </label>
                    <input
                      id="cloud-token-input"
                      type="password"
                      autoFocus
                      className="cm-input cm-mono"
                      placeholder="粘贴官网个人令牌"
                      value={token}
                      onChange={(e) => setToken(e.target.value)}
                    />
                  </div>
                )}

                {authErr && (
                  <div className="cm-err-box">
                    <span>{authErr}</span>
                    {captchaLoginUrl && (
                      <UiButton
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => openExternalUrl(captchaLoginUrl)}
                      >
                        <ExternalLink size={12} />
                        打开官网
                      </UiButton>
                    )}
                  </div>
                )}

                <UiButton type="submit" variant="primary" block loading={authBusy}>
                  登录
                </UiButton>
              </form>
            )
          ) : (
            <>
              <div className="cm-account-banner">
                <div className="cm-row-main">
                  <div className="cm-row-title">
                    <span>{acct?.email || acct?.username || '已登录'}</span>
                    <UiBadge variant="dot" tone="success">已连接</UiBadge>
                    {typeof acct?.balance === 'number' && (
                      <UiBadge variant="compound" prefix="余额" mono tone="neutral">
                        ${acct.balance.toFixed(2)}
                      </UiBadge>
                    )}
                  </div>
                  <span className="cm-row-sub cm-mono">{cleanHost(acct?.siteUrl)}</span>
                </div>
                <div className="cm-row-actions">
                  <UiButton variant="ghost" size="sm" loading={loading} onClick={() => void loadAccountBundle()}>
                    {!loading && <RefreshCw size={13} />}
                    刷新
                  </UiButton>
                  <UiButton variant="outline" size="sm" loading={authBusy} onClick={() => void handleLogout()}>
                    {!authBusy && <LogOut size={13} />}
                    退出
                  </UiButton>
                </div>
              </div>

              <div className="cm-section">
                <div className="cm-section-head">
                  <span className="cm-section-title">云端 API Key（{cloudKeys.length}）</span>
                  <UiButton
                    variant={createOpen ? 'ghost' : 'primary'}
                    size="sm"
                    onClick={() => {
                      setCreateOpen((v) => !v);
                      setCreateErr('');
                    }}
                  >
                    <Plus size={14} />
                    {createOpen ? '收起新建' : '新建云端 Key'}
                  </UiButton>
                </div>

                {createOpen && (
                  <form
                    onSubmit={handleCreateKey}
                    className="ohlao-hairline-list"
                    style={{ padding: 14, display: 'flex', flexDirection: 'column', gap: 10 }}
                  >
                    <div className="cm-form-grid">
                      <div className="cm-field">
                        <label className="cm-field-label" htmlFor="cloud-new-key-name">
                          Key 名称
                        </label>
                        <input
                          id="cloud-new-key-name"
                          type="text"
                          autoFocus
                          className="cm-input"
                          placeholder="如：Codex 主力"
                          value={newKeyName}
                          onChange={(e) => setNewKeyName(e.target.value)}
                        />
                      </div>
                      <div className="cm-field">
                        <label className="cm-field-label" htmlFor="cloud-new-key-group">
                          可用分组
                        </label>
                        <select
                          id="cloud-new-key-group"
                          className="cm-select"
                          value={newKeyGroupId}
                          onChange={(e) => setNewKeyGroupId(e.target.value)}
                        >
                          {groups.map((g) => (
                            <option key={String(g.id)} value={String(g.id)}>
                              {g.name}
                              {g.platform ? ` (${g.platform})` : ''}
                              {g.rateMultiplier ? ` · ${g.rateMultiplier}x` : ''}
                            </option>
                          ))}
                        </select>
                      </div>
                    </div>

                    <div style={{ display: 'flex', alignItems: 'center', gap: 16, flexWrap: 'wrap' }}>
                      <UiCheckbox
                        label="同时加密保存到本地库"
                        checked={saveLocal}
                        onCheckedChange={(v) => setSaveLocal(Boolean(v))}
                      />
                      {saveLocal && (
                        <UiCheckbox
                          label="设为默认 Key"
                          checked={setDefault}
                          onCheckedChange={(v) => setSetDefault(Boolean(v))}
                        />
                      )}
                    </div>

                    {createErr && <div className="cm-err-box">{createErr}</div>}

                    <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                      <UiButton type="button" variant="ghost" size="sm" onClick={() => setCreateOpen(false)}>
                        取消
                      </UiButton>
                      <UiButton type="submit" variant="primary" size="sm" loading={createBusy}>
                        <KeyRound size={13} />
                        创建并导入
                      </UiButton>
                    </div>
                  </form>
                )}

                {cloudKeys.length === 0 ? (
                  <UiEmptyState compact title="暂无云端 Key" />
                ) : (
                    <div className="ohlao-hairline-list">
                    {cloudKeys.map((k) => {
                      const isDeleting = deletingKeyId === k.id;
                      const isConfirming = confirmDeleteId === k.id;
                      const isImporting = importingId === k.id;
                      return (
                        <div key={String(k.id)} className={`ohlao-hairline-row${k.isLocalCurrent ? ' is-active' : ''}`}>
                          <div className="cm-row-main">
                            <div className="cm-row-title">
                              <span>{k.name}</span>
                              {k.inLocalVault && <UiBadge variant="dot" tone="success">已入库</UiBadge>}
                            </div>
                            <span className="cm-row-sub cm-mono">
                              {k.keyMask || 'sk-••••'}
                              {k.groupPlatform ? ` · ${k.groupPlatform}` : ''}
                              {typeof k.quotaUsed === 'number' && k.quotaUsed > 0 ? ` · 已用 $${k.quotaUsed.toFixed(2)}` : ''}
                            </span>
                          </div>
                          <div className="cm-row-actions">
                            {groups.length > 0 && (
                              <select
                                aria-label={`更改 ${k.name} 所属分组`}
                                className="cm-select"
                                style={{ height: 28, fontSize: 12, maxWidth: 148 }}
                                value={k.groupId ? String(k.groupId) : ''}
                                disabled={updatingKeyId === k.id || isDeleting}
                                onChange={(e) => void handleUpdateKeyGroup(k, e.target.value)}
                              >
                                <option value="">未分组</option>
                                {groups.map((g) => (
                                  <option key={String(g.id)} value={String(g.id)}>
                                    {g.name}
                                  </option>
                                ))}
                              </select>
                            )}
                            {k.inLocalVault ? (
                              <UiBadge variant="dot" tone="success">
                                本地可用
                              </UiBadge>
                            ) : (
                              <UiButton
                                variant="outline"
                                size="sm"
                                loading={isImporting}
                                disabled={isDeleting}
                                onClick={() => void handleImportToLocal(k)}
                              >
                                {!isImporting && <Download size={13} />}
                                导入本地
                              </UiButton>
                            )}
                            <UiButton
                              variant={isConfirming ? 'danger' : 'ghost'}
                              size="sm"
                              loading={isDeleting}
                              aria-label={isConfirming ? `确认删除 ${k.name}` : `删除 ${k.name}`}
                              onBlur={() => {
                                if (isConfirming) setConfirmDeleteId(null);
                              }}
                              onClick={() => void handleDeleteCloudKey(k)}
                            >
                              {!isDeleting && (isConfirming ? '确认删除' : <Trash2 size={13} />)}
                            </UiButton>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            </>
          )}
        </div>

        <div className="ohlao-modal-foot">
          <UiButton variant="ghost" size="sm" onClick={closeCloudAccountModal}>
            关闭
          </UiButton>
        </div>
      </div>
    </div>
  );
}
