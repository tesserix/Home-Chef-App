import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const ph = vi.hoisted(() => ({
  init: vi.fn(),
  identify: vi.fn(),
  reset: vi.fn(),
  capture: vi.fn(),
  opt_in_capturing: vi.fn(),
  opt_out_capturing: vi.fn(),
}));
vi.mock('posthog-js', () => ({ default: ph }));
vi.mock('posthog-js/dist/web-vitals', () => ({}));
vi.mock('posthog-js/dist/exception-autocapture', () => ({}));

async function load(key = 'phc_x') {
  vi.resetModules();
  vi.stubEnv('VITE_POSTHOG_KEY', key);
  vi.stubEnv('VITE_POSTHOG_ENVIRONMENT', 'production');
  const posthog = await import('./posthog');
  const { useAuthStore } = await import('@/app/store/auth-store');
  posthog.startPostHog();
  return { posthog, useAuthStore };
}

function consent(analytics: boolean) {
  localStorage.setItem('cookie-consent-v2', JSON.stringify({ analytics }));
  window.dispatchEvent(new Event('fe3dr:cookie-consent'));
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const user = { id: 'u1', email: 'a@b.test' };

describe('posthog', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
  });
  const listen = vi.spyOn(window, 'addEventListener');
  afterEach(() => {
    vi.unstubAllEnvs();
    for (const [type, listener] of listen.mock.calls) window.removeEventListener(type, listener);
    listen.mockClear();
  });

  it('loads nothing without consent', async () => {
    await load();
    consent(false);
    await settle();
    expect(ph.init).not.toHaveBeenCalled();
  });

  it('does not count consent given under the old banner', async () => {
    localStorage.setItem('cookie-consent', JSON.stringify({ analytics: true }));
    await load();
    await settle();
    expect(ph.init).not.toHaveBeenCalled();
  });

  it('loads nothing without a key', async () => {
    await load('');
    consent(true);
    await settle();
    expect(ph.init).not.toHaveBeenCalled();
  });

  it('starts once consent is given and identifies by user id only', async () => {
    const { useAuthStore } = await load();
    useAuthStore.getState().setSession(user as never);
    consent(true);
    await vi.waitFor(() => expect(ph.identify).toHaveBeenCalledWith('u1'));
    expect(ph.init).toHaveBeenCalledWith(
      'phc_x',
      expect.objectContaining({ api_host: 'https://eu.i.posthog.com', autocapture: false, disable_session_recording: true })
    );
    useAuthStore.getState().clearAuth();
    expect(ph.reset).toHaveBeenCalled();
  });

  it('stops when consent is withdrawn', async () => {
    await load();
    consent(true);
    await vi.waitFor(() => expect(ph.init).toHaveBeenCalled());
    consent(false);
    expect(ph.opt_out_capturing).toHaveBeenCalled();
  });

  it('tags events and strips query strings and invite tokens', async () => {
    await load();
    consent(true);
    await vi.waitFor(() => expect(ph.init).toHaveBeenCalled());
    const { before_send } = ph.init.mock.calls[0]![1] as { before_send: (e: unknown) => { properties: Record<string, unknown> } };
    const sent = before_send({
      event: '$pageview',
      properties: {
        $current_url: 'https://fe3dr.com/group/SECRET?code=SECRET#SECRET',
        $pathname: '/group/SECRET',
        $referrer: 'https://x.test/a?email=SECRET',
        $set_once: { $initial_current_url: 'https://fe3dr.com/?token=SECRET' },
      },
      $set: { $current_url: 'https://fe3dr.com/?token=SECRET' },
      $set_once: { $initial_pathname: '/group/SECRET' },
    });
    expect(JSON.stringify(sent)).not.toContain('SECRET');
    expect(sent.properties).toMatchObject({ environment: 'production', app: 'web', $pathname: '/group/:token' });
  });

  it('resets an identity whose session ended while the site was closed', async () => {
    localStorage.setItem('fe3dr.analytics-user', 'u1');
    consent(true);
    const { useAuthStore } = await load();
    await vi.waitFor(() => expect(ph.init).toHaveBeenCalled());
    expect(ph.reset).not.toHaveBeenCalled();
    useAuthStore.getState().clearAuth();
    useAuthStore.getState().setLoading(false);
    expect(ph.reset).toHaveBeenCalledTimes(1);
  });

  it('applies a withdrawal made in another tab', async () => {
    await load();
    consent(true);
    await vi.waitFor(() => expect(ph.init).toHaveBeenCalled());
    localStorage.setItem('cookie-consent-v2', JSON.stringify({ analytics: false }));
    window.dispatchEvent(new StorageEvent('storage', { key: 'cookie-consent-v2' }));
    expect(ph.opt_out_capturing).toHaveBeenCalled();
  });

  it('stays silent after withdrawal, even across sign-out and sign-in', async () => {
    const { useAuthStore } = await load();
    useAuthStore.getState().setSession(user as never);
    consent(true);
    await vi.waitFor(() => expect(ph.identify).toHaveBeenCalled());
    consent(false);
    ph.identify.mockClear();
    useAuthStore.getState().clearAuth();
    useAuthStore.getState().setSession({ id: 'u2', email: 'c@d.test' } as never);
    expect(ph.identify).not.toHaveBeenCalled();
    const { before_send } = ph.init.mock.calls[0]![1] as { before_send: (e: unknown) => unknown };
    expect(before_send({ event: 'x', properties: {} })).toBeNull();
  });

  it('does not start if consent is withdrawn while loading', async () => {
    await load();
    consent(true);
    consent(false);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(ph.init).not.toHaveBeenCalled();
  });
});
