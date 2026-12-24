import { useAuthStore } from '@/app/store/auth-store';
import { createAnalytics } from '../../../../packages/web-analytics/client';

export { CONSENT_EVENT, CONSENT_KEY } from '../../../../packages/web-analytics/client';

const analytics = createAnalytics('web', useAuthStore);

export function startPostHog(): void {
  analytics.start(import.meta.env.VITE_POSTHOG_KEY);
}

export const capture = analytics.capture;
