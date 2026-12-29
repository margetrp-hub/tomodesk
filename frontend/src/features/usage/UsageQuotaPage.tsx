import React from 'react';
import { BarChart3, Gauge, Network, ShieldCheck } from 'lucide-react';
import { InsightsPage } from './InsightsPage';
import { QuotaBoardPage } from './QuotaBoardPage';
import { LocalProxyDrawer } from './LocalProxyDrawer';
import { CostReconciliationPanel } from '@/features/costaudit';
import { useApp } from '@/store/AppContext';
import './UsageQuotaPage.css';

export function UsageQuotaPage() {
  const { state, usageSubTab, setUsageSubTab, setLocalProxyDrawerOpen } = useApp();
  const localProxyEnabled = Boolean(state?.brand?.localProxyEnabled);
  const effectiveTab =
    usageSubTab === 'audit' ? 'audit' : usageSubTab === 'insights' ? 'insights' : 'quota';

  return (
    <main
      className="ohlao-inset-pane uq-shell"
      style={{ padding: 0, overflow: 'hidden' }}
      aria-label={localProxyEnabled ? '额度与代理' : '额度与洞察'}
    >
      <div className="uq-subbar">
        <div className="uq-subbar-left">
          <h2 className="uq-title">{localProxyEnabled ? '额度与代理' : '额度与洞察'}</h2>
          <div className="uq-tabs" role="tablist" aria-label="额度与洞察视图切换">
            <button
              type="button"
              role="tab"
              aria-selected={effectiveTab === 'quota'}
              className={`uq-tab${effectiveTab === 'quota' ? ' active' : ''}`}
              onClick={() => setUsageSubTab('quota')}
            >
              <Gauge size={14} strokeWidth={1.9} />
              <span>账号额度一览</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={effectiveTab === 'audit'}
              className={`uq-tab${effectiveTab === 'audit' ? ' active' : ''}`}
              onClick={() => setUsageSubTab('audit')}
            >
              <ShieldCheck size={14} strokeWidth={1.9} />
              <span>实扣与验真</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={effectiveTab === 'insights'}
              className={`uq-tab${effectiveTab === 'insights' ? ' active' : ''}`}
              onClick={() => setUsageSubTab('insights')}
            >
              <BarChart3 size={14} strokeWidth={1.9} />
              <span>用量洞察</span>
            </button>
          </div>
        </div>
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

      <div className="uq-body">
        {effectiveTab === 'quota' && <QuotaBoardPage embedded />}
        {effectiveTab === 'audit' && <CostReconciliationPanel />}
        {effectiveTab === 'insights' && <InsightsPage />}
      </div>
      <LocalProxyDrawer />
    </main>
  );
}
