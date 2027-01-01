import React, { useMemo, useState } from 'react';
import { Network } from 'lucide-react';
import { UiTabs, type UiTabItem } from '@ai-design-system/react/primitives';
import { InsightsPage } from './InsightsPage';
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

  const tabItems = useMemo<UiTabItem[]>(
    () => [
      { value: 'insights', label: '本地会话' },
      ...(showRelayTab ? [{ value: 'relay', label: '中转用量' }] : []),
      { value: 'audit', label: '费用核验' },
    ],
    [showRelayTab],
  );

  return (
    <main
      className="ohlao-inset-pane uq-shell"
      style={{ padding: 0, overflow: 'hidden' }}
      aria-label="用量"
    >
      <div className="uq-subbar">
        <div className="uq-subbar-left">
          <h2 className="uq-title">用量</h2>
          <UiTabs
            variant="segment"
            size="sm"
            hidePanels
            label="用量视图切换"
            value={effectiveTab}
            onValueChange={(v) => setUsageSubTab(v as 'insights' | 'relay' | 'audit')}
            items={tabItems}
          />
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
              <span>本地网关 :{state?.brand?.localProxyDefaultPort || 8317}</span>
            </button>
          )}
        </div>
      </div>

      <div className="uq-body">
        {effectiveTab === 'insights' && <InsightsPage headerSlot={headerSlotEl} />}
        {effectiveTab === 'relay' && <RelayUsagePanel headerSlot={headerSlotEl} />}
        {effectiveTab === 'audit' && <CostReconciliationPanel headerSlot={headerSlotEl} />}
      </div>
    </main>
  );
}
