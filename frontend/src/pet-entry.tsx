import React, { useEffect } from 'react';
import { createRoot } from 'react-dom/client';
import '@ai-design-system/react/tokens.css';
import '@/styles/pet-standalone.css';
import { AppProvider } from '@/store/AppContext';
import { FloatingMascot } from '@/features/appearance';

function PetStandaloneApp() {
  useEffect(() => {
    document.documentElement.classList.add('ui-theme', 'ohlao-pet-overlay-html');
    document.body.classList.add('ohlao-pet-overlay-body');
    const mq = window.matchMedia?.('(prefers-color-scheme: dark)');
    const syncMode = () => {
      try {
        const raw = localStorage.getItem('ohlao_ui_appearance_v3');
        const parsed = raw ? (JSON.parse(raw) as { mode?: string; palette?: string }) : null;
        const dark = parsed?.mode === 'dark' || (parsed?.mode === 'system' && mq?.matches);
        document.documentElement.setAttribute('data-ui-mode', dark ? 'dark' : 'light');
        if (parsed?.palette) {
          document.documentElement.setAttribute('data-ui-palette', parsed.palette);
        } else {
          document.documentElement.removeAttribute('data-ui-palette');
        }
      } catch {
        document.documentElement.setAttribute('data-ui-mode', mq?.matches ? 'dark' : 'light');
      }
    };
    syncMode();
    window.addEventListener('storage', syncMode);
    return () => window.removeEventListener('storage', syncMode);
  }, []);

  return (
    <AppProvider shellMode="pet">
      <div className="ohlao-pet-overlay-root">
        <FloatingMascot overlayMode />
      </div>
    </AppProvider>
  );
}

const rootEl = document.getElementById('root');
if (rootEl) {
  createRoot(rootEl).render(
    <React.StrictMode>
      <PetStandaloneApp />
    </React.StrictMode>,
  );
}
