import { Platform } from 'react-native';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as WebBrowser from 'expo-web-browser';
import {
  clearCognitoSession,
  getCognitoIdToken,
  hasCognitoSession,
  parseCallbackParams,
  signInWithCognito,
} from '../auth/cognito';

type MockBrowser = typeof WebBrowser & {
  __setAuthSessionHandler: (
    h: ((url: string, redirectUri: string) => { type: string; url?: string }) | null
  ) => void;
  __lastAuthRequest: { url: string; redirectUri: string } | null;
};
const browser = WebBrowser as unknown as MockBrowser;

function tokenFetchMock(body: Record<string, unknown>, ok = true) {
  return vi.fn(async () => ({
    ok,
    status: ok ? 200 : 400,
    json: async () => body,
  })) as unknown as typeof fetch;
}

beforeEach(async () => {
  await clearCognitoSession();
  browser.__setAuthSessionHandler(null);
  vi.unstubAllGlobals();
});

describe('parseCallbackParams', () => {
  it('extracts query params and ignores fragments', () => {
    expect(
      parseCallbackParams('homechef-customer:/auth/callback?code=abc%2F1&state=xyz#frag')
    ).toEqual({ code: 'abc/1', state: 'xyz' });
  });

  it('returns empty object when there is no query', () => {
    expect(parseCallbackParams('homechef-customer:/auth/callback')).toEqual({});
  });
});

describe('signInWithCognito', () => {
  const opts = { issuer: 'https://fe3dr.auth.ap-south-1.amazoncognito.com', clientId: 'client-1', scheme: 'homechef-customer' };

  it('completes the code+PKCE round trip and stores the refresh token', async () => {
    browser.__setAuthSessionHandler((url, redirectUri) => {
      const state = /[?&]state=([^&]+)/.exec(url)?.[1] ?? '';
      expect(redirectUri).toBe('homechef-customer:/auth/callback');
      expect(url).toContain('code_challenge_method=S256');
      const request = new URL(url);
      expect(request.origin + request.pathname).toBe(opts.issuer + '/oauth2/authorize');
      expect(request.searchParams.get('identity_provider')).toBe('Google');
      expect(request.searchParams.get('scope')).toBe('openid email profile');
      return { type: 'success', url: `${redirectUri}?code=c1&state=${state}` };
    });
    vi.stubGlobal('fetch', tokenFetchMock({ id_token: 'idt', refresh_token: 'rt1' }));

    const { idToken } = await signInWithCognito(opts);
    expect(idToken).toBe('idt');
    expect(await hasCognitoSession()).toBe(true);
  });

  it('selects Sign in with Apple on iOS and prevents it on Android', async () => {
    browser.__setAuthSessionHandler((url) => {
      expect(new URL(url).searchParams.get('identity_provider')).toBe('SignInWithApple');
      return {type: 'cancel'};
    });
    const apple = { ...opts, provider: 'SignInWithApple' as const };
    await expect(signInWithCognito(apple)).rejects.toThrow('cognito_cancelled');
    const original = Platform.OS;
    try {
      Object.assign(Platform, { OS: 'android' });
      await expect(signInWithCognito(apple)).rejects.toThrow('provider_unavailable');
    } finally {
      Object.assign(Platform, { OS: original });
    }
  });

  it('rejects a tampered state', async () => {
    browser.__setAuthSessionHandler((_url, redirectUri) => ({
      type: 'success',
      url: `${redirectUri}?code=c1&state=evil`,
    }));
    await expect(signInWithCognito(opts)).rejects.toThrow('cognito_state_mismatch');
    expect(await hasCognitoSession()).toBe(false);
  });

  it('maps a browser cancel to cognito_cancelled', async () => {
    browser.__setAuthSessionHandler(() => ({ type: 'cancel' }));
    await expect(signInWithCognito(opts)).rejects.toThrow('cognito_cancelled');
  });

  it('surfaces an OAuth error from the callback', async () => {
    browser.__setAuthSessionHandler((_url, redirectUri) => ({
      type: 'success',
      url: `${redirectUri}?error=access_denied`,
    }));
    await expect(signInWithCognito(opts)).rejects.toThrow('cognito_access_denied');
  });
});

describe('getCognitoIdToken', () => {
  it('returns null without a stored refresh token', async () => {
    expect(await getCognitoIdToken()).toBeNull();
  });

  it('refreshes and rotates the stored refresh token', async () => {
    browser.__setAuthSessionHandler((url, redirectUri) => {
      const state = /[?&]state=([^&]+)/.exec(url)?.[1] ?? '';
      return { type: 'success', url: `${redirectUri}?code=c1&state=${state}` };
    });
    vi.stubGlobal('fetch', tokenFetchMock({ id_token: 'idt', refresh_token: 'rt1' }));
    await signInWithCognito({ issuer: 'https://fe3dr.auth.ap-south-1.amazoncognito.com', clientId: 'client-1', scheme: 'homechef-customer' });

    const refresh = tokenFetchMock({ id_token: 'idt2', refresh_token: 'rt2' });
    vi.stubGlobal('fetch', refresh);
    expect(await getCognitoIdToken()).toBe('idt2');
    const call = (refresh as unknown as ReturnType<typeof vi.fn>).mock.calls[0] as unknown[];
    expect(String(call[0])).toContain('/oauth2/token');

    // invalid_grant clears the session so the app falls back to sign-in
    vi.stubGlobal('fetch', tokenFetchMock({ error: 'invalid_grant' }, false));
    expect(await getCognitoIdToken()).toBeNull();
    expect(await hasCognitoSession()).toBe(false);
  });
});

it.each(['admin','vendor'])('starts %s on its own host and exchanges the code on Cognito', async app => {
  const fetchMock = tokenFetchMock({id_token:'id',refresh_token:'refresh'});
  vi.stubGlobal('fetch',fetchMock);
  browser.__setAuthSessionHandler((url, redirect) => {
    const request=new URL(url);
    expect(request.origin).toBe('https://'+app+'-login.fe3dr.com');
    return {type:'success',url:redirect+'?code=ok&state='+request.searchParams.get('state')};
  });
  await signInWithCognito({issuer:'https://login.fe3dr.com',clientId:app,scheme:'homechef-'+app});
  expect(vi.mocked(fetchMock).mock.calls[0][0]).toBe('https://login.fe3dr.com/oauth2/token');
});
