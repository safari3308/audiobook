import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from './i18n';
import './index.css';
import App from './App';
import { registerServiceWorker } from './lib/pwa';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <I18nProvider i18n={i18n}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </I18nProvider>
  </StrictMode>
);

// Only the Hosting reader needs offline support; Studio runs on the loopback and has no use for it.
void fetch('/api/info')
  .then((r) => r.json() as Promise<{ mode?: string }>)
  .then((info) => (info.mode === 'hosting' ? registerServiceWorker() : undefined))
  .catch(() => {});
