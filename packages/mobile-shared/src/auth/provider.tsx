import React, { createContext, useContext, useEffect, useState, ReactNode } from "react";
import {
  autoLogin,
  clearStoredSession,
  fetchSessionUser,
  logoutBFF,
  setSessionRefresher,
} from "./bff-session";
import { clearCognitoSession, getCognitoIdToken, hasCognitoSession } from "./cognito";
import { setTokens } from "../utils/storage";
import { useAuthStore } from "../hooks/useAuth";

export interface AuthUser {
  id: string;
  email: string;
  role: string;
  pool: string;
}

interface AuthContextValue {
  user: AuthUser | null;
  loading: boolean;
  completeSignIn: () => Promise<void>;
  signOut: () => Promise<void>;
}

const Ctx = createContext<AuthContextValue | undefined>(undefined);

export interface AuthProviderProps {
  children: ReactNode;
  bffUrl: string;
  /** Auth pool this app signs into: customer | business | internal. */
  pool: string;
}

export function AuthProvider({ children, bffUrl, pool }: AuthProviderProps) {
  if (!bffUrl) {
    throw new Error(
      "AuthProvider: bffUrl prop is empty. Set EXPO_PUBLIC_BFF_URL in your .env.local or EAS build profile."
    );
  }
  if (!pool) {
    throw new Error(
      "AuthProvider: pool prop is empty. Set EXPO_PUBLIC_AUTH_POOL in your .env.local or EAS build profile."
    );
  }

  const [user, setUser] = useState<AuthUser | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    const restore = async () => {
      if (!(await hasCognitoSession())) {
        if (!cancelled) await clearStoredSession();
        return;
      }
      const session = await fetchSessionUser(bffUrl);
      if (session && !cancelled) {
        setUser({ id: session.user_id, email: session.email, role: session.role, pool: session.pool });
      }
    };
    restore().catch(() => {
      // A network failure must not erase the stored refresh token.
    }).finally(() => {
      if (!cancelled) setLoading(false);
    });
    return () => { cancelled = true; };
  }, [bffUrl, pool]);

  useEffect(() => {
    setSessionRefresher(async () => {
      const idToken = await getCognitoIdToken();
      if (!idToken) return null;
      const body = await autoLogin(bffUrl, idToken, pool);
      const token = body.session_token;
      await setTokens({ accessToken: token });
      useAuthStore.setState({ accessToken: token, isAuthenticated: true });
      setUser({
        id: body.user.id,
        email: body.user.email,
        role: body.user.role,
        pool: body.user.pool,
      });
      return token;
    });
    return () => setSessionRefresher(null);
  }, [bffUrl, pool]);

  const completeSignIn = async () => {
    // The hosted-login screens call autoLogin() themselves, so a BFF session
    // usually already exists — mirror it rather than minting a second one.
    const s = await fetchSessionUser(bffUrl);
    if (s) {
      setUser({ id: s.user_id, email: s.email, role: s.role, pool: s.pool });
      return;
    }
    throw new Error("session_unavailable");
  };

  const signOut = async () => {
    try {
      await logoutBFF(bffUrl);
    } catch {
      // best-effort
    }
    await clearCognitoSession();
    setUser(null);
  };

  return <Ctx.Provider value={{ user, loading, completeSignIn, signOut }}>{children}</Ctx.Provider>;
}

export function useAuth(): AuthContextValue {
  const c = useContext(Ctx);
  if (!c) throw new Error("useAuth must be used inside <AuthProvider>");
  return c;
}
