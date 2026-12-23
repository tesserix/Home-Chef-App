import { isGuestBrowsable } from './guest-routes';

type CustomerSession = {
  authenticated: boolean;
  completed: boolean;
  checked: boolean;
};

// The root layout owns post-login routing. A null result preserves the current
// screen, including any edits in progress within the onboarding stack.
export function customerRedirect(segments: string[], session: CustomerSession) {
  const group = segments[0];
  if (!session.authenticated) {
    if (group === '(auth)' || group === '(tabs)' || isGuestBrowsable(segments)) return null;
    return '/(tabs)';
  }
  if (group === 'account-paused') return null;
  if (session.completed) {
    return group === '(auth)' || group === '(onboarding)' ? '/(tabs)' : null;
  }
  if (!session.checked || group === '(onboarding)') return null;
  return '/(onboarding)/user-info';
}
