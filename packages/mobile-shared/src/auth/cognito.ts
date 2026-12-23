import { Platform } from "react-native";
import * as Crypto from "expo-crypto";
import * as SecureStore from "expo-secure-store";
import * as WebBrowser from "expo-web-browser";

const DEFAULT_ISSUER = process.env.EXPO_PUBLIC_COGNITO_DOMAIN ?? "";
const STORE_KEY = "hc_cognito_auth";
// AFTER_FIRST_UNLOCK for the same reason as the BFF session token (#428):
// a background/push launch before first unlock must not read null.
const KEYCHAIN_OPTIONS: SecureStore.SecureStoreOptions = {
  keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK,
};

interface StoredCognitoAuth {
  refreshToken: string;
  clientId: string;
  issuer: string;
}

// In-memory fallback mirrors bff-session.ts: unsigned simulator builds have no
// keychain entitlement, so SecureStore throws — hold the tokens in process
// memory for the app's lifetime instead of failing sign-in.
let memoryAuth: StoredCognitoAuth | null = null;

async function writeAuth(auth: StoredCognitoAuth): Promise<void> {
  try {
    await SecureStore.setItemAsync(STORE_KEY, JSON.stringify(auth), KEYCHAIN_OPTIONS);
    memoryAuth = null;
  } catch {
    memoryAuth = auth;
  }
}

async function readAuth(): Promise<StoredCognitoAuth | null> {
  try {
    const raw = await SecureStore.getItemAsync(STORE_KEY);
    if (raw != null) return JSON.parse(raw) as StoredCognitoAuth;
  } catch {
    /* Keychain unavailable or corrupt entry — fall through. */
  }
  return memoryAuth;
}

export async function clearCognitoSession(): Promise<void> {
  memoryAuth = null;
  try {
    await SecureStore.deleteItemAsync(STORE_KEY);
  } catch {
    /* Keychain unavailable — the in-memory copy is already cleared. */
  }
}

/** True when a Cognito refresh token is stored (used to keep the session alive). */
export async function hasCognitoSession(): Promise<boolean> {
  return (await readAuth()) !== null;
}

const B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

function bytesToBase64(bytes: Uint8Array): string {
  let out = "";
  for (let i = 0; i < bytes.length; i += 3) {
    const b0 = bytes[i] ?? 0;
    const b1 = bytes[i + 1];
    const b2 = bytes[i + 2];
    out += B64.charAt(b0 >> 2);
    out += B64.charAt(((b0 & 3) << 4) | ((b1 ?? 0) >> 4));
    out += b1 === undefined ? "=" : B64.charAt(((b1 & 15) << 2) | ((b2 ?? 0) >> 6));
    out += b2 === undefined ? "=" : B64.charAt(b2 & 63);
  }
  return out;
}

function toUrlSafe(base64: string): string {
  return base64.replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** Query params from a callback URL. Hand-rolled: Hermes' URL is partial. */
export function parseCallbackParams(url: string): Record<string, string> {
  const query = (url.split("#")[0] ?? "").split("?")[1] ?? "";
  const out: Record<string, string> = {};
  for (const pair of query.split("&")) {
    if (!pair) continue;
    const eq = pair.indexOf("=");
    const key = decodeURIComponent(eq === -1 ? pair : pair.slice(0, eq));
    out[key] = eq === -1 ? "" : decodeURIComponent(pair.slice(eq + 1));
  }
  return out;
}

interface TokenResponse {
  id_token?: string;
  refresh_token?: string;
  error?: string;
}

async function tokenRequest(
  issuer: string,
  form: Record<string, string>
): Promise<TokenResponse> {
  const body = Object.entries(form)
    .map(([k, v]) => `${encodeURIComponent(k)}=${encodeURIComponent(v)}`)
    .join("&");
  const r = await fetch(`${issuer}/oauth2/token`, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body,
  });
  let parsed: TokenResponse = {};
  try {
    parsed = (await r.json()) as TokenResponse;
  } catch {
    /* non-JSON error body */
  }
  if (!r.ok) throw new Error(`cognito_token_${parsed.error ?? r.status}`);
  return parsed;
}

export interface CognitoSignInOptions {
  /** Public Cognito app client ID. */
  clientId: string;
  /** App scheme, e.g. "homechef-customer" — redirect is `${scheme}:/auth/callback`. */
  scheme: string;

  provider?: "Google" | "SignInWithApple";
  issuer?: string;

}

/**
 * Run the hosted-login round trip in the system browser and return the
 * id_token for the BFF's /auth/auto-login. Stores the refresh token so
 * getCognitoIdToken() can silently re-mint sessions later.
 */
export async function signInWithCognito(
  opts: CognitoSignInOptions
): Promise<{ idToken: string }> {
  const issuer = (opts.issuer ?? DEFAULT_ISSUER).replace(/\/$/, "");
  if (!opts.clientId || !/^https:\/\/[a-z0-9.-]+$/i.test(issuer)) {
    throw new Error("cognito_not_configured");
  }
  const provider = opts.provider ?? "Google";
  if (provider !== "Google" && !(Platform.OS === "ios" && provider === "SignInWithApple")) {
    throw new Error("provider_unavailable");
  }
  const redirectUri = `${opts.scheme}:/auth/callback`;
  const verifier = toUrlSafe(bytesToBase64(Crypto.getRandomBytes(32)));
  const state = toUrlSafe(bytesToBase64(Crypto.getRandomBytes(16)));
  const challenge = toUrlSafe(
    await Crypto.digestStringAsync(Crypto.CryptoDigestAlgorithm.SHA256, verifier, {
      encoding: Crypto.CryptoEncoding.BASE64,
    })
  );
  const params: Record<string, string> = {
    client_id: opts.clientId,
    redirect_uri: redirectUri,
    response_type: "code",
    scope: "openid email profile",
    identity_provider: provider,
    state,
    code_challenge: challenge,
    code_challenge_method: "S256",
  };
  const qs = Object.entries(params)
    .map(([k, v]) => `${k}=${encodeURIComponent(v)}`)
    .join("&");

  // Only the browser entry point redirects. Exchange and refresh directly on Cognito.
  const entry = issuer === "https://login.fe3dr.com" ? ({
    "homechef-admin": "https://admin-login.fe3dr.com",
    "homechef-vendor": "https://vendor-login.fe3dr.com",
  } as Record<string, string>)[opts.scheme] ?? issuer : issuer;
  const result = await WebBrowser.openAuthSessionAsync(
    `${entry}/oauth2/authorize?${qs}`,
    redirectUri
  );
  if (result.type !== "success" || !result.url) {
    throw new Error(
      result.type === "cancel" || result.type === "dismiss"
        ? "cognito_cancelled"
        : "cognito_browser_failed"
    );
  }
  const cb = parseCallbackParams(result.url);
  if (cb.error) throw new Error(`cognito_${cb.error}`);
  if (cb.state !== state) throw new Error("cognito_state_mismatch");
  if (!cb.code) throw new Error("cognito_no_code");

  const tokens = await tokenRequest(issuer, {
    grant_type: "authorization_code",
    code: cb.code,
    redirect_uri: redirectUri,
    client_id: opts.clientId,
    code_verifier: verifier,
  });
  if (!tokens.id_token) throw new Error("cognito_no_id_token");
  if (tokens.refresh_token) {
    await writeAuth({ refreshToken: tokens.refresh_token, clientId: opts.clientId, issuer });
  }
  return { idToken: tokens.id_token };
}

/**
 * Mint a fresh id_token from the stored refresh token, or null when there is
 * none (legacy-GIP install or signed out). An invalid_grant clears the stored
 * token so the app falls back to interactive sign-in instead of looping.
 */
export async function getCognitoIdToken(): Promise<string | null> {
  const auth = await readAuth();
  if (!auth) return null;
  try {
    const tokens = await tokenRequest(auth.issuer, {
      grant_type: "refresh_token",
      refresh_token: auth.refreshToken,
      client_id: auth.clientId,
    });
    if (tokens.refresh_token && tokens.refresh_token !== auth.refreshToken) {
      await writeAuth({ ...auth, refreshToken: tokens.refresh_token });
    }
    return tokens.id_token ?? null;
  } catch (err) {
    if (err instanceof Error && err.message.includes("invalid_grant")) {
      await clearCognitoSession();
    }
    return null;
  }
}
