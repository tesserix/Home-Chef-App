import type { CaptureResult, PostHog } from 'posthog-js';
import { useAuthStore } from '@/app/store/auth-store';

export const CONSENT_KEY = 'cookie-consent-v2';
export const CONSENT_EVENT = 'fe3dr:cookie-consent';

let client: PostHog | null = null;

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

function identify(): void {
  const id = useAuthStore.getState().user?.id;
  if (id) client?.identify(id);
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
    const environment = import.meta.env.VITE_POSTHOG_ENVIRONMENT || 'development';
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
      before_send: (event) =>
        event && ({ ...event, properties: { ...(scrub(event.properties) as object), environment, app: 'web' } } as CaptureResult),
    });
    client = posthog;
  }
  client.opt_in_capturing({ captureEventName: false });
  identify();
}

export function startPostHog(): void {
  const key = import.meta.env.VITE_POSTHOG_KEY;
  if (!key) return;
  window.addEventListener(CONSENT_EVENT, () => void applyConsent(key));
  useAuthStore.subscribe((state, previous) => {
    if (state.user?.id === previous.user?.id) return;
    if (previous.user?.id) client?.reset();
    identify();
  });
  void applyConsent(key);
}

export function capture(event: string, properties?: Record<string, unknown>): void {
  client?.capture(event, properties);
}
