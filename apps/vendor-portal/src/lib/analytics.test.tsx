// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const ph = vi.hoisted(() => ({
  init: vi.fn(),
  identify: vi.fn(),
  reset: vi.fn(),
  opt_in_capturing: vi.fn(),
  opt_out_capturing: vi.fn(),
}));
vi.mock('posthog-js', () => ({ default: ph }));
vi.mock('posthog-js/dist/web-vitals', () => ({}));
vi.mock('posthog-js/dist/exception-autocapture', () => ({}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const click = (label: string) =>
  act(async () => {
    [...document.querySelectorAll('button')].find((b) => b.textContent === label)!.click();
  });

describe('portal analytics', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.resetModules();
    localStorage.clear();
    document.body.innerHTML = '';
    vi.stubEnv('VITE_POSTHOG_KEY', 'phc_x');
  });

  it('starts only after the banner is accepted, tagged as vendor-web, and stops on withdrawal', async () => {
    const { startAnalytics, AnalyticsConsent } = await import('./analytics');
    startAnalytics();
    const root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root.render(<AnalyticsConsent />));
    expect(ph.init).not.toHaveBeenCalled();

    await click('Allow analytics');
    await vi.waitFor(() => expect(ph.init).toHaveBeenCalled());
    const { before_send } = ph.init.mock.calls[0]![1] as { before_send: (e: unknown) => { properties: object } };
    expect(before_send({event:"$exception",properties:{$current_url:"https://x.test/onboarding",email:"private"}})).toBeNull();
    const sent = before_send({ event: '$pageview', properties: { $current_url: 'https://x.test/a?token=SECRET' } });
    expect(sent.properties).toEqual({ $current_url: 'https://x.test/a', environment: 'production', app: 'vendor-web' });

    await click('Analytics settings');
    await click('No thanks');
    expect(ph.opt_out_capturing).toHaveBeenCalled();
    act(() => root.unmount());
  });
});
