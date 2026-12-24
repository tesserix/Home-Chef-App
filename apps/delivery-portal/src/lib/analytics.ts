import { useAuthStore } from '@/app/store/auth-store';
import { createAnalytics } from '../../../../packages/web-analytics/client';

export { ConsentBanner as AnalyticsConsent } from '../../../../packages/web-analytics/ConsentBanner';

const analytics = createAnalytics('delivery-web', useAuthStore);

export function startAnalytics(): void {
  analytics.start(import.meta.env.VITE_POSTHOG_KEY);
}
