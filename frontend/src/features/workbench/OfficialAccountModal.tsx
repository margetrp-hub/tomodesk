import React, { useEffect, useState } from 'react';
import { Globe, X } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import '@/shared/styles/CredentialModals.css';

const OFFICIAL_PLATFORMS = [
  { id: 'antigravity', name: 'Antigravity', importFile: '' },
  { id: 'codex', name: 'Codex', importFile: 'auth.json' },
  { id: 'claude', name: 'Claude Code', importFile: '.credentials.json' },
  { id: 'gemini', name: 'Gemini CLI', importFile: 'oauth_creds.json' },
] as const;

type OfficialPlatId = (typeof OFFICIAL_PLATFORMS)[number]['id'];

export function OfficialAccountModal() {
  const { state, officialModal, closeOfficialModal, refreshState, pushToast } = useApp();

  const [platId, setPlatId] = useState<OfficialPlatId>('codex');
  const [importLabel, setImportLabel] = useState('');
  const [importJson, setImportJson] = useState('');
  const [busy, setBusy] = useState<'none' | 'capture' | 'login' | 'import'>('none');
  const [feedback, setFeedback] = useState<{ text: string; tone: 'ok' | 'err' } | null>(null);

  useEffect(() => {
    if (!officialModal.open) return;
    const valid = OFFICIAL_PLATFORMS.some((p) => p.id === officialModal.platformId);
    setPlatId((valid ? officialModal.platformId : 'codex') as OfficialPlatId);
    setImportLabel('');
    setImportJson('');
    setFeedback(null);
  }, [officialModal.open, officialModal.platformId]);

  if (!officialModal.open) return null;

  const meta = OFFICIAL_PLATFORMS.find((p) => p.id === platId) ?? OFFICIAL_PLATFORMS[1];
  const live = state?.officialLive?.[platId];
  const hasLive = Boolean(live && (live.loggedIn || live.email || live.accountUid));

  const triggerAutoQuota = (newId?: string) => {
    if (!newId) return;
    void apiPost('/api/official-accounts/quota', { id: newId })
      .then(() => refreshState())
      .catch(() => {});
  };

  const handleCapture = async () => {
    setBusy('capture');
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; id?: string; account?: { id?: string } }>(
        '/api/official-accounts/capture',
        { platform: platId, label: '' },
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

  const handleBrowserLogin = async () => {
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

  const handleImport = async () => {
    const raw = importJson.trim();
    if (!raw) {
      setFeedback({ text: `请先粘贴 ${meta.importFile} 内容`, tone: 'err' });
      return;
    }
    setBusy('import');
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; id?: string; account?: { id?: string } }>(
        '/api/official-accounts/import',
        {
          platform: platId,
          label: importLabel.trim(),
          payload: raw,
        },
      );
      const newId = res.id || res.account?.id || '';
      await refreshState();
      closeOfficialModal();
      pushToast({ text: `已导入 ${meta.name} 官方账号，正在同步额度`, tone: 'ok' });
      triggerAutoQuota(newId);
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
      <div className="ohlao-modal-card" style={{ width: 'min(500px, 94vw)' }}>
        <div className="ohlao-modal-head">
          <div className="ohlao-modal-title">添加 {meta.name} 官方账号</div>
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
                    setFeedback(null);
                  }}
                >
                  {p.name}
                </button>
              ))}
            </div>
          </div>

          {/* Live Detected Official Login Capture Card */}
          {hasLive && live && (
            <div className="cm-live-card">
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
                {live.captured ? '更新已入库快照' : '捕获当前登录入库'}
              </UiButton>
            </div>
          )}

          {/* Browser Official OAuth Login Card */}
          <div className="cm-action-card">
            <div style={{ fontSize: 13.5, fontWeight: 600 }}>浏览器登录新官方账号</div>
            <div style={{ fontSize: 12.5, color: 'var(--ui-muted)', lineHeight: 1.45 }}>
              {platId === 'antigravity'
                ? '登录前自动备份当前账号；切回官方模式完成 Google 登录后，点上方即可捕获入库。'
                : `登录前自动备份旧号防丢；完成 ${meta.name} 官方浏览器授权后自动入库并同步额度。`}
            </div>
            <UiButton
              variant="primary"
              block
              loading={busy === 'login'}
              disabled={busy !== 'none'}
              onClick={() => void handleBrowserLogin()}
            >
              <Globe size={14} />
              <span>浏览器登录新官方账号</span>
            </UiButton>
          </div>

          {/* Collapsible Official Credential JSON Import (Codex / Claude / Gemini) */}
          {meta.importFile && (
            <details className="cm-details">
              <summary>
                <span>导入官方凭证 JSON（{meta.importFile}）</span>
                <span className="cm-hint">可选</span>
              </summary>
              <div className="cm-details-body">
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
                    placeholder="如：主力 Plus 号 / 公司账号"
                    autoComplete="off"
                  />
                </div>
                <div className="cm-field">
                  <label className="cm-label" htmlFor="off-imp-json">
                    {meta.importFile} 内容
                  </label>
                  <textarea
                    id="off-imp-json"
                    className="cm-textarea"
                    value={importJson}
                    onChange={(e) => setImportJson(e.target.value)}
                    placeholder={`粘贴 ${meta.importFile} 的 JSON 内容…`}
                    spellCheck={false}
                  />
                </div>
                <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                  <UiButton
                    variant="outline"
                    size="sm"
                    loading={busy === 'import'}
                    disabled={busy !== 'none'}
                    onClick={() => void handleImport()}
                  >
                    导入入库
                  </UiButton>
                </div>
              </div>
            </details>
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
