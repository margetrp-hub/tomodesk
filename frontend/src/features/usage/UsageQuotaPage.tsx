import React, { useState } from 'react';
import { BarChart3, Network, Server, ShieldCheck } from 'lucide-react';
import { InsightsPage } from './InsightsPage';
import { LocalProxyDrawer } from './LocalProxyDrawer';
import { RelayUsagePanel } from './RelayUsagePanel';
import { CostReconciliationPanel } from '@/features/costaudit';
import { useApp } from '@/store/AppContext';
import './UsageQuotaPage.css';

export function UsageQuotaPage() {
  const { state, usageSubTab, setUsageSubTab, setLocalProxyDrawerOpen } = useApp();
  const [headerSlotEl, setHeaderSlotEl] = useState<HTMLDivElement | null>(null);
  const localProxyEnabled = Boolean(state?.brand?.localProxyEnabled);
  const isOhlao = Boolean(state?.brand?.edition === 'ohlao' || state?.brand?.lockOfficialSite);
  const showRelayTab = isOhlao || (state?.keys?.length ?? 0) > 0;
  const effectiveTab =
    usageSubTab === 'audit'
      ? 'audit'
      : usageSubTab === 'relay' && showRelayTab
        ? 'relay'
        : 'insights';

  return (
    <main
      className="ohlao-inset-pane uq-shell"
      style={{ padding: 0, overflow: 'hidden' }}
      aria-label="用量"
    >
      <div className="uq-subbar">
        <div className="uq-subbar-left">
          <h2 className="uq-title">用量</h2>
          <div className="uq-tabs" role="tablist" aria-label="用量视图切换">
            <button
              type="button"
              role="tab"
              aria-selected={effectiveTab === 'insights'}
              className={`uq-tab${effectiveTab === 'insights' ? ' active' : ''}`}
              onClick={() => setUsageSubTab('insights')}
            >
              <BarChart3 size={14} strokeWidth={1.9} />
              <span>本地会话</span>
            </button>
            {showRelayTab && (
              <button
                type="button"
                role="tab"
                aria-selected={effectiveTab === 'relay'}
                className={`uq-tab${effectiveTab === 'relay' ? ' active' : ''}`}
                onClick={() => setUsageSubTab('relay')}
              >
                <Server size={14} strokeWidth={1.9} />
                <span>中转用量</span>
              </button>
            )}
            <button
              type="button"
              role="tab"
              aria-selected={effectiveTab === 'audit'}
              className={`uq-tab${effectiveTab === 'audit' ? ' active' : ''}`}
              onClick={() => setUsageSubTab('audit')}
            >
              <ShieldCheck size={14} strokeWidth={1.9} />
              <span>费用核验</span>
            </button>
          </div>
        </div>
        <div className="uq-subbar-right">
          <div className="uq-header-slot" ref={setHeaderSlotEl} />
          {localProxyEnabled && (
            <button
              type="button"
              className="ohlao-toolbox-btn"
              data-testid="open-local-proxy-btn"
              onClick={() => setLocalProxyDrawerOpen(true)}
            >
              <Network size={13} strokeWidth={1.9} />
              <span>本地代理 :{state?.brand?.localProxyDefaultPort || 8317}</span>
            </button>
          )}
        </div>
      </div>

      <div className="uq-body">
        {effectiveTab === 'insights' && <InsightsPage headerSlot={headerSlotEl} />}
        {effectiveTab === 'relay' && <RelayUsagePanel headerSlot={headerSlotEl} />}
        {effectiveTab === 'audit' && <CostReconciliationPanel headerSlot={headerSlotEl} />}
      </div>
      <LocalProxyDrawer />
    </main>
  );
}
