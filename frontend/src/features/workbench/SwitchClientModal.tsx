import React, { useEffect, useMemo, useState } from 'react';
import { Play, RefreshCw, Save, ScanSearch } from 'lucide-react';
import { UiButton, UiDialog } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import {
  formatCompactTierLabel,
  formatPlatformName,
  resolveOfficialTierInfo,
} from '@/shared/ui/AccountCards';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type { OfficialAccount, PlatformInfo } from '@/shared/types';
import '@/shared/styles/CredentialModals.css';

interface LaunchConfigResp {
  ok?: boolean;
  platform?: string;
  customPath?: string;
  autoDetectedPath?: string;
  executablePath?: string;
  error?: string;
}

interface CarrierTab {
  id: string;
  platformId: string;
  label: string;
  logoId: string;
}

function carriersForPlatform(platformId: string): CarrierTab[] {
  const pid = platformId.toLowerCase();
  if (pid === 'antigravity') {
    return [
      { id: 'antigravity-app', platformId: 'antigravity', label: 'Antigravity', logoId: 'antigravity' },
      { id: 'antigravity-cli', platformId: 'antigravity', label: 'Antigravity CLI (agy)', logoId: 'antigravity' },
    ];
  }
  if (pid === 'codex') {
    return [
      { id: 'codex-app', platformId: 'codex', label: 'Codex', logoId: 'codex' },
      { id: 'codex-cli', platformId: 'codex', label: 'Codex CLI', logoId: 'codex' },
    ];
  }
  if (pid === 'claude') {
    return [
      { id: 'claude-code', platformId: 'claude', label: 'Claude Code', logoId: 'claude' },
      { id: 'claude-desktop', platformId: 'claude', label: 'Claude Desktop', logoId: 'claude' },
    ];
  }
  return [
    {
      id: `${pid}-default`,
      platformId: pid,
      label: formatPlatformName(pid),
      logoId: pid,
    },
  ];
}

export interface SwitchClientModalProps {
  open: boolean;
  account: OfficialAccount | null;
  platform: PlatformInfo | null;
  onOpenChange: (open: boolean) => void;
  onSwitchAccount: (
    acc: OfficialAccount,
    opts: { relaunch: boolean; targetPlatform: string },
  ) => Promise<void>;
}

export function SwitchClientModal({
  open,
  account,
  platform,
  onOpenChange,
  onSwitchAccount,
}: SwitchClientModalProps) {
  const { pushToast, refreshState } = useApp();
  const targetPlatId = account?.platform || platform?.id || 'antigravity';
  const carriers = useMemo(() => carriersForPlatform(targetPlatId), [targetPlatId]);

  const [selectedCarrierId, setSelectedCarrierId] = useState(carriers[0]?.id ?? '');
  const [pathInput, setPathInput] = useState('');
  const [autoPath, setAutoPath] = useState('');
  const [savedCustomPath, setSavedCustomPath] = useState('');
  const [loadingCfg, setLoadingCfg] = useState(false);
  const [savingPath, setSavingPath] = useState(false);
  const [switchingMode, setSwitchingMode] = useState<'none' | 'switch' | 'launch'>('none');
  const [feedback, setFeedback] = useState<{ text: string; tone: 'ok' | 'err' } | null>(null);

  const activeCarrier = useMemo(
    () => carriers.find((c) => c.id === selectedCarrierId) ?? carriers[0],
    [carriers, selectedCarrierId],
  );

  const loadConfig = async (pid: string) => {
    setLoadingCfg(true);
    setFeedback(null);
    try {
      const res = await apiGet<LaunchConfigResp>(
        `/api/platform/launch-config?platform=${encodeURIComponent(pid)}`,
      );
      if (res?.ok) {
        const custom = res.customPath ?? '';
        const auto = res.autoDetectedPath ?? '';
        setSavedCustomPath(custom);
        setAutoPath(auto);
        setPathInput(custom || res.executablePath || auto || '');
      }
    } catch {
      // keep existing fallback
    } finally {
      setLoadingCfg(false);
    }
  };

  useEffect(() => {
    if (!open || !account) return;
    setSelectedCarrierId(carriers[0]?.id ?? '');
    setFeedback(null);
    setSwitchingMode('none');
    void loadConfig(targetPlatId);
  }, [open, account, targetPlatId, carriers]);

  if (!account) return null;

  const tierInfo = resolveOfficialTierInfo(account);
  const tierLabel = tierInfo.tier ? formatCompactTierLabel(tierInfo.tier) : '';
  const pathDirty = pathInput.trim() !== (savedCustomPath || autoPath).trim();

  const handleSavePath = async (override?: string) => {
    const val = (override !== undefined ? override : pathInput).trim();
    setSavingPath(true);
    setFeedback(null);
    try {
      const res = await apiPost<LaunchConfigResp>('/api/platform/launch-config', {
        platform: activeCarrier?.platformId || targetPlatId,
        customPath: val,
      });
      if (!res?.ok) throw new Error(res?.error || '保存路径失败');
      setSavedCustomPath(val);
      if (!val && res.executablePath) {
        setPathInput(res.executablePath);
        setAutoPath(res.executablePath);
      }
      await refreshState();
      setFeedback({
        text: val ? '已保存自定义启动路径' : '已恢复为系统自动检测路径',
        tone: 'ok',
      });
    } catch (err) {
      setFeedback({
        text: err instanceof Error ? err.message : '保存路径失败',
        tone: 'err',
      });
    } finally {
      setSavingPath(false);
    }
  };

  const handleExecute = async (relaunch: boolean) => {
    setSwitchingMode(relaunch ? 'launch' : 'switch');
    setFeedback(null);
    try {
      if (pathDirty && pathInput.trim() && pathInput.trim() !== autoPath.trim()) {
        await apiPost<LaunchConfigResp>('/api/platform/launch-config', {
          platform: activeCarrier?.platformId || targetPlatId,
          customPath: pathInput.trim(),
        });
      }
      onOpenChange(false);
      await onSwitchAccount(account, {
        relaunch,
        targetPlatform: activeCarrier?.platformId || targetPlatId,
      });
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      pushToast({ text: `操作失败：${msg}`, tone: 'err' });
      setFeedback({ text: msg, tone: 'err' });
    } finally {
      setSwitchingMode('none');
    }
  };

  return (
    <UiDialog
      open={open}
      onOpenChange={onOpenChange}
      title="选择客户端"
      className="sc-dialog"
      footer={
        <div className="sc-foot">
          <UiButton variant="ghost" size="sm" onClick={() => onOpenChange(false)}>
            取消
          </UiButton>
          <UiButton
            variant="outline"
            size="sm"
            loading={switchingMode === 'switch'}
            disabled={switchingMode !== 'none'}
            onClick={() => void handleExecute(false)}
          >
            仅切号
          </UiButton>
          <UiButton
            variant="primary"
            size="sm"
            loading={switchingMode === 'launch'}
            disabled={switchingMode !== 'none'}
            onClick={() => void handleExecute(true)}
          >
            {switchingMode !== 'launch' && <Play size={13} />}
            <span>切换并启动</span>
          </UiButton>
        </div>
      }
    >
      <div className="sc-body">
        {/* Account Banner */}
        <div className="sc-account-banner">
          <PlatformLogo id={account.platform} size={20} />
          <span className="sc-account-lbl">账号</span>
          <span className="sc-account-id" title={account.email || account.label}>
            {account.email || account.label || formatPlatformName(account.platform)}
          </span>
          {tierLabel && (
            <span className={`ac-badge-tier is-${tierInfo.tone}`} style={{ marginLeft: 'auto' }}>
              {tierLabel}
            </span>
          )}
        </div>

        {/* Target Client Carrier Switcher */}
        {carriers.length > 1 && (
          <div className="sc-carrier-tabs" role="tablist" aria-label="选择目标载体">
            {carriers.map((c) => (
              <button
                key={c.id}
                type="button"
                role="tab"
                aria-selected={activeCarrier?.id === c.id}
                className={`sc-carrier-tab${activeCarrier?.id === c.id ? ' active' : ''}`}
                onClick={() => setSelectedCarrierId(c.id)}
              >
                <PlatformLogo id={c.logoId} size={15} />
                <span>{c.label}</span>
              </button>
            ))}
          </div>
        )}

        <p className="sc-note">
          仅切号会更新登录凭据，不会重启。已打开的客户端可能仍使用原账号。切换并启动会重新打开客户端。
        </p>

        {/* Launch Path Configuration */}
        <div className="cm-field">
          <label className="cm-label" htmlFor="sc-launch-path">
            {activeCarrier?.label || formatPlatformName(targetPlatId)} 启动路径
          </label>
          <div className="sc-path-row">
            <input
              id="sc-launch-path"
              type="text"
              className="cm-input mono"
              value={pathInput}
              onChange={(e) => setPathInput(e.target.value)}
              placeholder={loadingCfg ? '正在检测本机安装路径…' : '输入客户端可执行文件完整路径…'}
              spellCheck={false}
            />
            <UiButton
              variant="outline"
              size="sm"
              loading={loadingCfg}
              disabled={savingPath}
              title="自动检测本机路径"
              onClick={() => void handleSavePath('')}
            >
              {!loadingCfg && <ScanSearch size={13} />}
              <span>自动检测</span>
            </UiButton>
            <UiButton
              variant="outline"
              size="sm"
              loading={savingPath}
              disabled={!pathDirty || savingPath}
              onClick={() => void handleSavePath()}
            >
              {!savingPath && <Save size={13} />}
              <span>保存</span>
            </UiButton>
          </div>
          <div className="sc-path-status">
            {savedCustomPath ? (
              <>
                <span>已配置自定义路径</span>
                <button
                  type="button"
                  className="sc-link-btn"
                  onClick={() => void handleSavePath('')}
                >
                  清除
                </button>
              </>
            ) : autoPath ? (
              <>
                <span>已自动检测本机可执行文件</span>
                <button
                  type="button"
                  className="sc-link-btn"
                  onClick={() => void loadConfig(activeCarrier?.platformId || targetPlatId)}
                >
                  <RefreshCw size={10} style={{ display: 'inline', marginRight: 2 }} />
                  重扫
                </button>
              </>
            ) : (
              <span>未检测到安装路径，可手动粘贴可执行文件绝对路径后保存</span>
            )}
          </div>
        </div>

        {feedback && (
          <div className={`cm-feedback ${feedback.tone}`} role="status">
            {feedback.text}
          </div>
        )}
      </div>
    </UiDialog>
  );
}
