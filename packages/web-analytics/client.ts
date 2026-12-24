import type { CaptureResult, PostHog } from 'posthog-js';

export const CONSENT_KEY = 'cookie-consent-v2';
export const CONSENT_EVENT = 'fe3dr:cookie-consent';
const USER_KEY = 'fe3dr.analytics-user';

interface AuthSnapshot {
  user: { id: string } | null;
  isLoading: boolean;
}

export interface AuthStore {
  getState: () => AuthSnapshot;
  subscribe: (listener: (state: AuthSnapshot, previous: AuthSnapshot) => void) => () => void;
}

function consented(): boolean {
  try {
    return JSON.parse(localStorage.getItem(CONSENT_KEY) ?? '{}').analytics === true;
  } catch {
    return false;
  }
}

// Queries, fragments and invite tokens can carry secrets, so no URL keeps them.
function scrub(value: unknown): unknown {
  if (typeof value === 'string') {
    if (!/^(https?:\/\/|\/)/.test(value)) return value;
    return value.replace(/[?#].*$/, '').replace(/\/group\/[^/]+/, '/group/:token');
  }
  if (Array.isArray(value)) return value.map(scrub);
  if (value && typeof value === 'object' && !(value instanceof Date)) {
    return Object.fromEntries(Object.entries(value).map(([key, inner]) => [key, scrub(inner)]));
  }
  return value;
}

export function createAnalytics(app: string, auth: AuthStore) {
  let client: PostHog | null = null;

  // The stored id lets a session that ended while the site was closed still be reset.
  function identify(signedOut = false): void {
    const { user, isLoading } = auth.getState();
    if (!client || (!user && isLoading && !signedOut)) return;
    const previous = localStorage.getItem(USER_KEY);
    if (previous && previous !== user?.id) client.reset();
    if (!user) {
      localStorage.removeItem(USER_KEY);
      return;
    }
    localStorage.setItem(USER_KEY, user.id);
    if (consented()) client.identify(user.id);
  }

  async function applyConsent(key: string): Promise<void> {
    if (!consented()) {
      client?.opt_out_capturing();
      return;
    }
    if (!client) {
      const [{ default: posthog }] = await Promise.all([
        import('posthog-js'),
        import('posthog-js/dist/web-vitals'),
        import('posthog-js/dist/exception-autocapture'),
      ]);
      // Consent can be withdrawn while the library is still downloading.
      if (!consented()) return;
      const environment = 'production';
      posthog.init(key, {
        api_host: 'https://eu.i.posthog.com',
        person_profiles: 'identified_only',
        autocapture: false,
        capture_pageview: 'history_change',
        capture_pageleave: true,
        capture_exceptions: true,
        capture_performance: true,
        disable_session_recording: true,
        disable_surveys: true,
        disable_external_dependency_loading: true,
        opt_out_capturing_by_default: true,
        before_send: (event) =>
          // reset() forgets the SDK's opt-out, so our stored choice is the gate.
          event && consented() &&
          !/\/(?:onboarding|staff|auth)(?:[/?#]|$)/i.test(location.pathname) &&
          !/\/(?:onboarding|staff|auth)(?:[/?#]|$)/i.test(String(event.properties?.$current_url ?? ''))
            ? ({
              ...event,
              properties: { ...(scrub(event.properties) as object), environment, app },
              $set: scrub(event.$set),
              $set_once: scrub(event.$set_once),
            } as CaptureResult)
            : null,
      });
      client = posthog;
    }
    client.opt_in_capturing({ captureEventName: false });
    identify();
  }

  return {
    start(key: string | undefined): void {
      if (!key) return;
      window.addEventListener(CONSENT_EVENT, () => void applyConsent(key));
      window.addEventListener('storage', (event) => {
        if (event.key === CONSENT_KEY) void applyConsent(key);
      });
      auth.subscribe((state, previous) => {
        if (state.user?.id !== previous.user?.id || state.isLoading !== previous.isLoading) identify(!!previous.user && !state.user);
      });
      void applyConsent(key);
    },
    capture(event: string, properties?: Record<string, unknown>): void {
      client?.capture(event, properties);
    },
  };
}
