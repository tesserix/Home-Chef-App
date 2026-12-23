import { describe, it, expect } from 'vitest';

import { resolveAuthErrorMessage } from '../auth/bff-session';

describe('resolveAuthErrorMessage', () => {
  it('maps Cognito errors and browser cancellation without leaking provider details', () => {
    expect(resolveAuthErrorMessage({code:'cognito_state_mismatch', message:'invalid'})).toBe(
      "We couldn't complete the secure sign-in. Please try again.",
    );
    expect(resolveAuthErrorMessage(new Error('cognito_cancelled'))).toBe('Sign-in was cancelled.');
  });

  it('still resolves auto_login_* codes thrown as Error messages', () => {
    expect(resolveAuthErrorMessage(new Error('auto_login_502'))).toBe(
      "We're having a hiccup on our end. Try again in a moment.",
    );
  });

  it('never leaks a raw code for unknown errors', () => {
    const msg = resolveAuthErrorMessage({ code: 'auth/some-new-code', message: 'weird' });
    expect(msg).toBe("We couldn't sign you in. Please try again.");
    expect(msg).not.toContain('auth/');
  });

  it('handles non-error inputs without throwing', () => {
    expect(resolveAuthErrorMessage(null)).toBe("We couldn't sign you in. Please try again.");
    expect(resolveAuthErrorMessage('plain string')).toBe(
      "We couldn't sign you in. Please try again.",
    );
  });
});
