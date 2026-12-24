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

// Only an explicit false from this session may open the wizard.
export async function readSetupStatus(
  read: () => Promise<unknown>,
  pause = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms)),
  current = () => true,
): Promise<boolean> {
  for (let attempt = 0; ; attempt++) {
    if (!current()) throw new Error('Session changed');
    try {
      const body = await read();
      const completed = (body as { onboardingCompleted?: unknown } | null)?.onboardingCompleted;
      if (typeof completed !== 'boolean') throw new Error('Missing onboarding status');
      return completed;
    } catch (error) {
      const status = (error as { response?: { status?: number } } | null)?.response?.status;
      if (!current() || attempt >= 2 || (status && status >= 400 && status < 500)) throw error;
      await pause(500 * 2 ** attempt);
    }
  }
}
