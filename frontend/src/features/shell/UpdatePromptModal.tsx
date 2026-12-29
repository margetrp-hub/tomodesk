import React, { useState } from 'react';
import { ArrowUpCircle, ExternalLink, ShieldCheck, X } from 'lucide-react';
import { UiBadge, UiButton } from '@ai-design-system/react/core';
import { apiPost, openExternalUrl } from '@/lib/api';
import { isTauriShell, shellApplyStagedUpdate } from '@/lib/tauri';
import { useApp } from '@/store/AppContext';
import '@/shared/styles/ModalsCommon.css';

const SKIP_UPDATE_VER_STORAGE = 'ohlao_skip_update_ver';

export function UpdatePromptModal() {
  const { state, updateInfo, updatePromptOpen, setUpdatePromptOpen, pushToast } = useApp();
  const [upgrading, setUpgrading] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  if (!updatePromptOpen || !updateInfo || !(updateInfo.updateAvailable || updateInfo.hasUpdate)) {
    return null;
  }

  const curVer = updateInfo.currentVersion || state?.version || '';
  const latestVer = updateInfo.latestVersion || '';
  const canSelf = updateInfo.canSelfUpgrade !== false;
  const changelogItems = Array.isArray(updateInfo.changelog)
    ? updateInfo.changelog.filter((s) => typeof s === 'string' && s.trim() !== '')
    : typeof updateInfo.changelog === 'string' && updateInfo.changelog.trim()
      ? updateInfo.changelog.split('\n').map((s) => s.trim()).filter(Boolean)
      : [];

  const handleClose = () => {
    if (upgrading) return;
    setErrMsg('');
    setUpdatePromptOpen(false);
  };

  const handleSkipVersion = () => {
    if (upgrading) return;
    try {
      if (latestVer) localStorage.setItem(SKIP_UPDATE_VER_STORAGE, latestVer);
    } catch {
      // ignore storage errors
    }
    setErrMsg('');
    setUpdatePromptOpen(false);
    pushToast({
      text: `已跳过 v${latestVer} 提醒，后续仍可随时从右上角手动升级`,
      tone: 'default',
    });
  };

  const handleConfirmUpgrade = async () => {
    if (upgrading) return;
    setErrMsg('');
    setUpgrading(true);
    try {
      if (isTauriShell()) {
        const staged = await apiPost<{
          ok?: boolean;
          staged?: boolean;
          kind?: 'portable' | 'nsis';
          newVersion?: string;
          stagingDir?: string;
          shellPath?: string;
          corePath?: string;
          installerPath?: string;
          cliUpgraded?: boolean;
          message?: string;
          error?: string;
        }>('/api/app/stage-tauri-update', {});
        if (staged.ok && staged.staged && staged.kind && staged.stagingDir && staged.newVersion) {
          try {
            localStorage.removeItem(SKIP_UPDATE_VER_STORAGE);
          } catch {
            // ignore
          }
          pushToast({
            text: `v${staged.newVersion} SHA-256 校验通过，正在原子更新桌面壳与核心并自动重启…`,
            tone: 'ok',
            durationMs: 7500,
          });
          setUpdatePromptOpen(false);
          await shellApplyStagedUpdate({
            kind: staged.kind,
            newVersion: staged.newVersion,
            stagingDir: staged.stagingDir,
            shellPath: staged.shellPath,
            corePath: staged.corePath,
            installerPath: staged.installerPath,
          });
          return;
        }
        if (staged.ok && !staged.staged) {
          pushToast({ text: staged.message || '当前已是最新版本', tone: 'default' });
          setUpdatePromptOpen(false);
          return;
        }
        setErrMsg(staged.error || '同步升级未能完成，可稍后重试或前往发布页下载');
        return;
      }

      const res = await apiPost<{
        ok?: boolean;
        upgraded?: boolean;
        cliUpgraded?: boolean;
        message?: string;
        error?: string;
      }>('/api/app/upgrade', {});
      if (res.ok && res.upgraded) {
        try {
          localStorage.removeItem(SKIP_UPDATE_VER_STORAGE);
        } catch {
          // ignore
        }
        pushToast({
          text: res.message || `v${latestVer} 校验通过，正在同步更新桌面端与 CLI 并自动重启…`,
          tone: 'ok',
          durationMs: 7500,
        });
        setUpdatePromptOpen(false);
      } else if (res.ok) {
        pushToast({ text: res.message || '当前已是最新版本', tone: 'default' });
        setUpdatePromptOpen(false);
      } else {
        setErrMsg(res.error || '同步升级未能完成，可稍后重试或前往发布页下载');
      }
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setUpgrading(false);
    }
  };

  return (
    <div
      className="ohlao-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="发现新版本确认升级"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) handleClose();
      }}
    >
      <div className="ohlao-modal-card" style={{ maxWidth: 500 }}>
        <div className="ohlao-modal-head">
          <div className="ohlao-modal-title" style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            <ArrowUpCircle size={16} strokeWidth={2} style={{ color: 'var(--ui-accent)' }} />
            <span>发现新版本</span>
            <UiBadge variant="compound" prefix={curVer ? `v${curVer} →` : '新版'} mono tone="accent">
              v{latestVer}
            </UiBadge>
          </div>
          <button
            type="button"
            className="ohlao-icon-btn"
            aria-label="关闭"
            disabled={upgrading}
            onClick={handleClose}
          >
            <X size={15} />
          </button>
        </div>

        <div className="ohlao-modal-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {changelogItems.length > 0 && (
            <div
              style={{
                padding: '10px 12px',
                borderRadius: 'var(--ui-radius-lg, 10px)',
                border: '1px solid var(--ui-border)',
                background: 'var(--ui-soft)',
                display: 'flex',
                flexDirection: 'column',
                gap: 6,
                maxHeight: 220,
                overflowY: 'auto',
              }}
            >
              <div style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--ui-text)' }}>
                v{latestVer} 更新内容
              </div>
              <ul
                style={{
                  margin: 0,
                  paddingLeft: 18,
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 5,
                  fontSize: 12.5,
                  lineHeight: 1.5,
                  color: 'var(--ui-text)',
                }}
              >
                {changelogItems.map((line, i) => (
                  <li key={i}>{line}</li>
                ))}
              </ul>
            </div>
          )}

          <div
            style={{
              display: 'flex',
              alignItems: 'flex-start',
              gap: 8,
              padding: '9px 11px',
              borderRadius: 9,
              border: '1px solid var(--ui-border)',
              background: 'var(--ui-surface)',
              fontSize: 12.5,
              color: 'var(--ui-muted)',
              lineHeight: 1.5,
            }}
          >
            <ShieldCheck size={15} strokeWidth={1.9} style={{ color: 'var(--ui-success)', flexShrink: 0, marginTop: 2 }} />
            <span>
              点击「同意并同步升级」后，助手才会下载安装包、核验 SHA-256 完整性，并同步更新桌面端与 CLI 后自动重启；未经同意绝不会静默覆盖本地程序。
            </span>
          </div>

          {errMsg && (
            <div style={{ fontSize: 12.5, color: 'var(--ui-danger)' }}>{errMsg}</div>
          )}
        </div>

        <div className="ohlao-modal-foot" style={{ justifyContent: 'space-between' }}>
          <UiButton type="button" variant="ghost" size="sm" disabled={upgrading} onClick={handleSkipVersion}>
            跳过此版本
          </UiButton>
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            <UiButton type="button" variant="outline" size="sm" disabled={upgrading} onClick={handleClose}>
              稍后再说
            </UiButton>
            {canSelf ? (
              <UiButton type="button" variant="primary" size="sm" loading={upgrading} onClick={() => void handleConfirmUpgrade()}>
                {!upgrading && <ArrowUpCircle size={13} strokeWidth={2} />}
                <span>{upgrading ? '正在下载并校验…' : '同意并同步升级'}</span>
              </UiButton>
            ) : (
              <UiButton
                type="button"
                variant="primary"
                size="sm"
                onClick={() => openExternalUrl(updateInfo.releaseUrl || state?.brand?.homeUrl || state?.brand?.repoUrl || '')}
              >
                <ExternalLink size={13} />
                <span>前往下载页</span>
              </UiButton>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
