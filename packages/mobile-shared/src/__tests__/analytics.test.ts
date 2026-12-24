import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createAnalytics } from '../analytics/client';

const sdk = {
  identify: vi.fn(),
  reset: vi.fn(),
  screen: vi.fn(),
  capture: vi.fn(),
  optIn: vi.fn(),
  optOut: vi.fn(),
};
const ctor = vi.fn();
class PostHog {
  constructor(key: string, options: unknown) {
    ctor(key, options);
    return sdk as never;
  }
}

const stored = new Map<string, string>();
const storage = {
  getItem: async (k: string) => stored.get(k) ?? null,
  setItem: async (k: string, v: string) => void stored.set(k, v),
  removeItem: async (k: string) => void stored.delete(k),
};

const make = (key: string | undefined = 'phc_x') =>
  createAnalytics({ PostHog: PostHog as never, storage, key, app: 'customer', platform: 'ios', version: '1.2.3' });

beforeEach(() => {
  vi.clearAllMocks();
  stored.clear();
});

describe('mobile analytics', () => {
  it('does nothing without a key', async () => {
    const analytics = make('');
    analytics.capture('cart_item_added');
    await analytics.setEnabled(true);
    expect(ctor).not.toHaveBeenCalled();
  });

  it('identifies by id and resets only after a sign-out', async () => {
    const analytics = make();
    await analytics.identify(null);
    expect(sdk.reset).not.toHaveBeenCalled();
    await analytics.identify('u1');
    expect(sdk.identify).toHaveBeenCalledWith('u1');
    await analytics.identify(null);
    expect(sdk.reset).toHaveBeenCalledTimes(1);
  });

  it('tags every event and drops launch links', () => {
    make().capture('x');
    return vi.waitFor(() => {
      const { before_send } = ctor.mock.calls[0]![1] as { before_send: (e: object) => { properties: object } };
      const link = 'fe3dr://auth?code=SECRET';
      const sent = before_send({ event: 'Application Opened', properties: { url: link, $current_url: link, $referrer: link } });
      expect(JSON.stringify(sent)).not.toContain('SECRET');
      expect(sent.properties).toEqual({ environment: 'production', app: 'customer', platform: 'ios', app_version: '1.2.3' });
    });
  });

  it('never starts when the user has opted out', async () => {
    stored.set('fe3dr.analytics-opt-out', '1');
    const analytics = make();
    await analytics.identify('u1');
    await analytics.screen('orders');
    expect(ctor).not.toHaveBeenCalled();
    expect(await analytics.isEnabled()).toBe(false);
  });

  it('turns off, stays off after restart, and turns back on', async () => {
    const analytics = make();
    await analytics.identify('u1');
    await analytics.setEnabled(false);
    expect(sdk.optOut).toHaveBeenCalled();
    expect(await make().isEnabled()).toBe(false);
    const { before_send } = ctor.mock.calls[0]![1] as { before_send: (e: object) => unknown };
    expect(before_send({ event: 'x', properties: {} })).toBeNull();
    await analytics.setEnabled(true);
    expect(sdk.optIn).toHaveBeenCalled();
    expect(sdk.identify).toHaveBeenLastCalledWith('u1');
  });

  it('ignores a loading session and resets one that ended while the app was closed', async () => {
    await make().identify('u1');
    vi.clearAllMocks();
    const restarted = make();
    await restarted.identify(undefined);
    expect(sdk.reset).not.toHaveBeenCalled();
    await restarted.identify(null);
    expect(sdk.reset).toHaveBeenCalledTimes(1);
  });
});

it('excludes all onboarding and staff invitation screens', async () => {
  const analytics = make();
  for (const screen of ['(onboarding)/kitchen-details','(onboarding)/preferences','(onboarding)/vehicle','staff/index','(auth)/login']) await analytics.screen(screen);
  expect(sdk.screen).not.toHaveBeenCalled();
});
