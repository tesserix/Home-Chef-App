import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './app/App';
import { AnalyticsConsent, startAnalytics } from './lib/analytics';
import './styles/globals.css';

const rootElement = document.getElementById('root');

if (!rootElement) {
  throw new Error('Root element not found');
}

startAnalytics();

createRoot(rootElement).render(
  <StrictMode>
    <App />
    <AnalyticsConsent />
  </StrictMode>
);
