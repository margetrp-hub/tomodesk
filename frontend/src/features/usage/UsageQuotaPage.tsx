import React from 'react';
import { BarChart3, Gauge, LayoutGrid, ShieldCheck } from 'lucide-react';
import { QuotaBoardPage } from './QuotaBoardPage';
import { InsightsPage } from './InsightsPage';
import { CostReconciliationPanel } from '@/features/costaudit';
import { UsageSummaryPanel } from './UsageSummaryPanel';
import { useApp } from '@/store/AppContext';
import './UsageQuotaPage.css';

export function UsageQuotaPage() {
  const { usageSubTab, setUsageSubTab } = useApp();

  return (
    <main className="ohlao-inset-pane uq-shell" style={{ padding: 0, overflow: 'hidden' }} aria-label="用量与额度">
      <div className="uq-subbar">
        <div className="uq-subbar-left">
          <h2 className="uq-title">用量与额度</h2>
          <div className="uq-tabs" role="tablist" aria-label="用量与额度视图切换">
            <button
              type="button"
              role="tab"
              aria-selected={usageSubTab === 'summary'}
              className={`uq-tab${usageSubTab === 'summary' ? ' active' : ''}`}
              onClick={() => setUsageSubTab('summary')}
            >
              <LayoutGrid size={14} strokeWidth={1.9} />
              <span>19 端总览</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={usageSubTab === 'quota'}
              className={`uq-tab${usageSubTab === 'quota' ? ' active' : ''}`}
              onClick={() => setUsageSubTab('quota')}
            >
              <Gauge size={14} strokeWidth={1.9} />
              <span>官方额度</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={usageSubTab === 'insights'}
              className={`uq-tab${usageSubTab === 'insights' ? ' active' : ''}`}
              onClick={() => setUsageSubTab('insights')}
            >
              <BarChart3 size={14} strokeWidth={1.9} />
              <span>会话用量</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={usageSubTab === 'audit'}
              className={`uq-tab${usageSubTab === 'audit' ? ' active' : ''}`}
              onClick={() => setUsageSubTab('audit')}
            >
              <ShieldCheck size={14} strokeWidth={1.9} />
              <span>实扣与巡检</span>
            </button>
          </div>
        </div>
      </div>

      <div className="uq-body">
        {usageSubTab === 'summary' && <UsageSummaryPanel />}
        {usageSubTab === 'quota' && <QuotaBoardPage embedded />}
        {usageSubTab === 'insights' && <InsightsPage />}
        {usageSubTab === 'audit' && <CostReconciliationPanel />}
      </div>
    </main>
  );
}
