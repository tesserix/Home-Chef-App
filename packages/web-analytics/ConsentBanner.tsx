import { useState, type CSSProperties } from 'react';
import { CONSENT_EVENT, CONSENT_KEY } from './client';

const panel: CSSProperties = {
  position: 'fixed', left: 16, right: 16, bottom: 16, zIndex: 1000, maxWidth: 560, padding: 16,
  display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 12,
  background: '#fff', color: '#1f2933', border: '1px solid #d9d9d9', borderRadius: 8, fontSize: 14,
};
const button: CSSProperties = {
  minHeight: 44, padding: '0 16px', border: '1px solid #52606d', borderRadius: 6,
  background: '#fff', color: '#1f2933', cursor: 'pointer',
};
const reopen: CSSProperties = { ...button, position: 'fixed', left: 8, bottom: 8, zIndex: 1000, minHeight: 32, fontSize: 12 };

function decided(): boolean {
  try {
    return localStorage.getItem(CONSENT_KEY) !== null;
  } catch {
    return false;
  }
}

export function ConsentBanner() {
  const [open, setOpen] = useState(() => !decided());

  const choose = (analytics: boolean) => {
    try {
      localStorage.setItem(CONSENT_KEY, JSON.stringify({ analytics, decidedAt: new Date().toISOString() }));
    } catch {
      // Without storage nothing is recorded, so tracking stays off.
    }
    window.dispatchEvent(new Event(CONSENT_EVENT));
    setOpen(false);
  };

  if (!open) {
    return <button type="button" style={reopen} onClick={() => setOpen(true)}>Analytics settings</button>;
  }
  return (
    <div role="dialog" aria-label="Analytics consent" style={panel}>
      <p style={{ flex: '1 1 260px', margin: 0 }}>
        May we use analytics (PostHog, hosted in the EU) to see where this portal fails or confuses?{' '}
        <a href="https://fe3dr.com/cookies" style={{ textDecoration: 'underline' }}>Cookie Policy</a>
      </p>
      <button type="button" style={button} onClick={() => choose(false)}>No thanks</button>
      <button type="button" style={button} onClick={() => choose(true)}>Allow analytics</button>
    </div>
  );
}
