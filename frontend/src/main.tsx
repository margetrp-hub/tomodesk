import React from 'react';
import { createRoot } from 'react-dom/client';
import '@ai-design-system/react/tokens.css';
import '@ai-design-system/react/core.css';
import '@ai-design-system/react/languages.css';
import '@ai-design-system/react/effects.css';
import '@ai-design-system/react/kinetic.css';
import '@ai-design-system/react/desktop-shell.css';
import '@/styles/app.css';
import { App } from '@/App';
import { hydrateUIPrefsFromDisk } from '@/lib/uiPrefsSync';

const rootEl = document.getElementById('root');
if (!rootEl) {
  throw new Error('Root mount element #root not found');
}

void hydrateUIPrefsFromDisk(350).finally(() => {
  createRoot(rootEl).render(
    <React.StrictMode>
      <App />
    </React.StrictMode>,
  );
});
