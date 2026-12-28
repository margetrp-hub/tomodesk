import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Bell, CheckCheck, ChevronDown, ChevronUp, RefreshCw, Settings2 } from 'lucide-react';
import { UiButton, UiSwitch } from '@ai-design-system/react/core';
import { apiGet, apiPost, apiPut } from '@/lib/api';
import { shellNotify } from '@/lib/tauri';
import { useApp } from '@/store/AppContext';
import type {
  AlertNotification,
  AlertSettings,
  AlertSettingsResp,
  AlertsListResp,
} from '@/shared/types';
import './NotificationCenter.css';

// Notification center (stage 2): titlebar bell + unread badge + panel.
// The core evaluates alert rules on a 30-minute loop and stores
// notifications; this component polls /api/alerts (30s + window focus)
// and, when a genuinely new unread notification appears, raises a
// system notification via the Tauri shell (shell_notify). Outside the
// shell it degrades to an in-app toast. First load only sets the
// baseline so old unread items never re-notify on startup.

const POLL_MS = 30_000;

function formatTime(unixSec: number): string {
  if (!unixSec) return '';
  const d = new Date(unixSec * 1000);
  const today = new Date();
  const sameDay =
    d.getFullYear() === today.getFullYear() &&
    d.getMonth() === today.getMonth() &&
    d.getDate() === today.getDate();
  return sameDay
    ? d.toLocaleTimeString('zh-CN', { hour12: false, hour: '2-digit', minute: '2-digit' })
    : d.toLocaleString('zh-CN', { hour12: false, month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' });
}

const SEVERITY_LABEL: Record<string, string> = {
  critical: '严重',
  warning: '警告',
  info: '提醒',
};

export function NotificationCenter() {
  const {
    pushToast,
    openCloudAccountModal,
    setInstallAppsOpen,
    openSettingsModal,
    openUsageTab,
  } = useApp();

  const [open, setOpen] = useState(false);
  const [items, setItems] = useState<AlertNotification[]>([]);
  const [unread, setUnread] = useState(0);
  const [warning, setWarning] = useState('');
  const [loading, setLoading] = useState(false);
  const [evaluating, setEvaluating] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [settings, setSettings] = useState<AlertSettings | null>(null);
  const [settingsBusy, setSettingsBusy] = useState(false);

  const seenIdsRef = useRef<Set<string> | null>(null);
  const openRef = useRef(open);
  openRef.current = open;
  const panelRef = useRef<HTMLDivElement | null>(null);

  const notifyNew = useCallback(
    async (fresh: AlertNotification[]) => {
      if (fresh.length === 0) return;
      // Panel open and window focused: the user is already looking at it.
      if (openRef.current && document.hasFocus()) return;
      for (const n of fresh.slice(0, 3)) {
        const delivered = await shellNotify(n.title, n.body);
        if (!delivered) {
          pushToast({
            text: n.title,
            tone: n.severity === 'critical' ? 'err' : n.severity === 'warning' ? 'warn' : 'default',
            durationMs: 6000,
          });
        }
      }
    },
    [pushToast],
  );

  const refresh = useCallback(async () => {
    try {
      const res = await apiGet<AlertsListResp>('/api/alerts?limit=50');
      const list = res.notifications ?? [];
      setItems(list);
      setUnread(res.unreadCount ?? list.filter((n) => !n.readAt).length);
      setWarning(res.warning ?? '');
      if (seenIdsRef.current === null) {
        seenIdsRef.current = new Set(list.map((n) => n.id));
      } else {
        const fresh = list.filter((n) => !n.readAt && !seenIdsRef.current!.has(n.id));
        for (const n of list) seenIdsRef.current.add(n.id);
        if (fresh.length > 0) void notifyNew(fresh);
      }
    } catch {
      // Core not ready / older core without alerts: stay quiet, badge hidden.
    }
  }, [notifyNew]);

  useEffect(() => {
    void refresh();
    const timer = window.setInterval(() => void refresh(), POLL_MS);
    const onFocus = () => void refresh();
    const onVisible = () => {
      if (document.visibilityState === 'visible') void refresh();
    };
    window.addEventListener('focus', onFocus);
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('focus', onFocus);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [refresh]);

  // Close on outside click / Escape.
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      const t = e.target as Node | null;
      if (t && panelRef.current && !panelRef.current.contains(t)) {
        const bell = (e.target as HTMLElement).closest?.('[data-testid="notification-bell"]');
        if (!bell) setOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const loadSettings = useCallback(async () => {
    try {
      const res = await apiGet<AlertSettingsResp>('/api/alerts/settings');
      setSettings(res.settings);
      if (res.warning) setWarning(res.warning);
    } catch (err) {
      pushToast({ text: `读取预警设置失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  }, [pushToast]);

  const togglePanel = () => {
    const next = !open;
    setOpen(next);
    if (next) {
      setLoading(true);
      void refresh().finally(() => setLoading(false));
      if (!settings) void loadSettings();
    }
  };

  // Core action hints → existing frontend destinations (one function,
  // one entry): balance/key alerts land on the account & key manager,
  // client-update on settings maintenance, installer on install modal.
  const runAction = useCallback(
    (action?: string) => {
      switch ((action ?? '').trim()) {
        case '/account':
          openCloudAccountModal('cloud');
          break;
        case '/installer':
          setInstallAppsOpen(true);
          break;
        case '/usage':
          openUsageTab('summary');
          break;
        case '/doctor':
        case '/settings':
        default:
          openSettingsModal('env');
          break;
      }
    },
    [openCloudAccountModal, setInstallAppsOpen, openUsageTab, openSettingsModal],
  );

  const handleItemClick = async (n: AlertNotification) => {
    if (!n.readAt) {
      try {
        const res = await apiPost<{ unreadCount?: number }>('/api/alerts/read', { id: n.id });
        setItems((prev) =>
          prev.map((x) => (x.id === n.id ? { ...x, readAt: Math.floor(Date.now() / 1000) } : x)),
        );
        if (typeof res.unreadCount === 'number') setUnread(res.unreadCount);
      } catch {
        // navigation still proceeds; read state resyncs on next poll
      }
    }
    setOpen(false);
    runAction(n.action);
  };

  const handleReadAll = async () => {
    try {
      await apiPost('/api/alerts/read', { all: true });
      setItems((prev) => prev.map((x) => ({ ...x, readAt: x.readAt ?? Math.floor(Date.now() / 1000) })));
      setUnread(0);
    } catch (err) {
      pushToast({ text: `全部已读失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    }
  };

  const handleEvaluate = async () => {
    setEvaluating(true);
    try {
      const res = await apiPost<{ created?: AlertNotification[]; unreadCount?: number }>(
        '/api/alerts/evaluate',
        {},
      );
      await refresh();
      const created = res.created?.length ?? 0;
      pushToast({
        text: created > 0 ? `检查完成，新增 ${created} 条预警通知` : '检查完成，暂无新的预警',
        tone: created > 0 ? 'warn' : 'ok',
      });
    } catch (err) {
      pushToast({ text: `预警检查失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setEvaluating(false);
    }
  };

  const saveSettings = async () => {
    if (!settings) return;
    setSettingsBusy(true);
    try {
      const res = await apiPut<AlertSettingsResp>('/api/alerts/settings', settings);
      setSettings(res.settings);
      pushToast({ text: '预警阈值已保存', tone: 'ok' });
    } catch (err) {
      pushToast({ text: `保存失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' });
    } finally {
      setSettingsBusy(false);
    }
  };

  const numField = (
    label: string,
    key: keyof AlertSettings,
    step: string,
    min: string,
  ) => (
    <label className="nc-field">
      <span>{label}</span>
      <input
        type="number"
        step={step}
        min={min}
        value={settings ? String(settings[key]) : ''}
        disabled={!settings}
        onChange={(e) => {
          const v = Number(e.target.value);
          setSettings((prev) => (prev ? { ...prev, [key]: Number.isNaN(v) ? 0 : v } : prev));
        }}
      />
    </label>
  );

  return (
    <>
      <span className="nc-bell-wrap">
        <button
          type="button"
          className={`ohlao-icon-btn${open ? ' active' : ''}`}
          title={unread > 0 ? `通知中心（${unread} 条未读）` : '通知中心'}
          aria-label="通知中心"
          data-testid="notification-bell"
          onClick={togglePanel}
        >
          <Bell size={15} strokeWidth={1.85} />
        </button>
        {unread > 0 && <span className="nc-badge">{unread > 99 ? '99+' : unread}</span>}
      </span>

      {open && (
        <div ref={panelRef} className="nc-panel" role="dialog" aria-label="通知中心" data-testid="notification-panel">
          <div className="nc-head">
            <span className="nc-title">
              <Bell size={15} />
              通知中心
              {unread > 0 && <span className="nc-item-meta">{unread} 条未读</span>}
            </span>
            <span className="nc-head-acts">
              <UiButton variant="ghost" size="sm" loading={evaluating} onClick={() => void handleEvaluate()}>
                {!evaluating && <RefreshCw size={13} />}
                立即检查
              </UiButton>
              <UiButton variant="ghost" size="sm" disabled={unread === 0} onClick={() => void handleReadAll()}>
                <CheckCheck size={13} />
                全部已读
              </UiButton>
            </span>
          </div>

          <div className="nc-list">
            {warning && <div className="nc-warn" style={{ padding: '6px 10px' }}>{warning}</div>}
            {items.length === 0 ? (
              <div className="nc-empty">
                {loading ? '正在读取通知…' : '暂无通知。余额偏低、Key 即将过期或有新版本时，这里会出现预警。'}
              </div>
            ) : (
              items.map((n) => (
                <button
                  key={n.id}
                  type="button"
                  className={`nc-item ${n.readAt ? 'is-read' : 'is-unread'}`}
                  onClick={() => void handleItemClick(n)}
                >
                  <span className={`nc-sev ${n.severity}`} aria-hidden="true" />
                  <span className="nc-item-main">
                    <span className="nc-item-title">{n.title}</span>
                    <span className="nc-item-body">{n.body}</span>
                    <span className="nc-item-meta">
                      <span>{SEVERITY_LABEL[n.severity] ?? n.severity}</span>
                      <span>{formatTime(n.createdAt)}</span>
                      {!n.readAt && <span>未读 · 点击处理</span>}
                    </span>
                  </span>
                </button>
              ))
            )}
          </div>

          <button
            type="button"
            className="nc-settings-toggle"
            aria-expanded={settingsOpen}
            onClick={() => {
              setSettingsOpen((v) => !v);
              if (!settings) void loadSettings();
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <Settings2 size={13} />
              预警阈值设置
            </span>
            {settingsOpen ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
          </button>

          {settingsOpen && (
            <div className="nc-settings">
              <div className="nc-switch-row">
                <span>启用余额 / Key 过期预警</span>
                <UiSwitch
                  label="启用预警"
                  hideLabel
                  checked={Boolean(settings?.enabled)}
                  disabled={!settings}
                  onCheckedChange={(v) =>
                    setSettings((prev) => (prev ? { ...prev, enabled: Boolean(v) } : prev))
                  }
                />
              </div>
              <div className="nc-field-grid">
                {numField('余额警告阈值（USD）', 'balanceWarnUsd', '0.5', '0')}
                {numField('余额严重阈值（USD）', 'balanceCriticalUsd', '0.5', '0')}
                {numField('Key 过期警告（天）', 'keyExpiryWarnDays', '1', '0')}
                {numField('Key 过期严重（天）', 'keyExpiryCriticalDays', '1', '0')}
                {numField('同类预警冷却（小时）', 'cooldownHours', '1', '0')}
              </div>
              <div className="nc-switch-row">
                <span>客户端新版本提醒</span>
                <UiSwitch
                  label="客户端新版本提醒"
                  hideLabel
                  checked={Boolean(settings?.notifyClientUpdate)}
                  disabled={!settings}
                  onCheckedChange={(v) =>
                    setSettings((prev) => (prev ? { ...prev, notifyClientUpdate: Boolean(v) } : prev))
                  }
                />
              </div>
              <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                <UiButton
                  variant="primary"
                  size="sm"
                  loading={settingsBusy}
                  disabled={!settings}
                  onClick={() => void saveSettings()}
                >
                  保存阈值
                </UiButton>
              </div>
            </div>
          )}
        </div>
      )}
    </>
  );
}
