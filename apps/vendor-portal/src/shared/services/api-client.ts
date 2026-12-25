import { scoped } from './kitchen-scope';
import { getDeviceToken, emitMFARequired, parseMFARequired } from './mfa';
import type { ApiError } from '@/shared/types';

// API calls go through the BFF proxy which handles session auth (cookies → JWT)
const BFF_URL = (() => { const env = import.meta.env.VITE_BFF_URL; if (env) return env; if (typeof window !== "undefined" && window.location.hostname !== "localhost") { return `${window.location.origin}/bff`; } return "/bff"; })();
const API_URL = `${BFF_URL}/api/v1`;

interface RequestOptions extends RequestInit {
  params?: Record<string, string | number | boolean | undefined>;
  /** Return the raw Blob instead of parsing the body as JSON (PDF downloads). */
  raw?: boolean;
}

class ApiClient {
  private baseUrl: string;

  constructor(baseUrl: string) {
    this.baseUrl = baseUrl;
  }

  private async getAuthState(): Promise<{ csrfToken: string | null; accessToken: string | null }> {
    const { useAuthStore } = await import('@/app/store/auth-store');
    const state = useAuthStore.getState();
    return { csrfToken: state.csrfToken, accessToken: state.accessToken };
  }

  private buildUrl(endpoint: string, params?: RequestOptions['params']): string {
    const url = new URL(`${this.baseUrl}${endpoint}`, typeof window === "undefined" ? undefined : window.location.origin);

    if (params) {
      Object.entries(params).forEach(([key, value]) => {
        if (value !== undefined) {
          url.searchParams.append(key, String(value));
        }
      });
    }

    return url.toString();
  }

  private async request<T>(
    method: string,
    endpoint: string,
    options: RequestOptions = {}
  ): Promise<T> {
    const { params, ...fetchOptions } = options;
    const url = this.buildUrl(scoped(endpoint), params);

    const { csrfToken, accessToken } = await this.getAuthState();

    // Only advertise JSON content when we're actually sending a body.
    // The auth-bff in front is Fastify-based and rejects
    // (FST_ERR_CTP_EMPTY_JSON_BODY / 400) any POST that claims
    // Content-Type: application/json but arrives empty.
    // FormData must NOT be labelled application/json — the browser has to set
    // its own multipart Content-Type including the boundary, and overriding it
    // yields a body the server cannot parse.
    const isFormData =
      typeof FormData !== 'undefined' && fetchOptions.body instanceof FormData;
    const hasBody = fetchOptions.body !== undefined && fetchOptions.body !== null;
    const headers: HeadersInit = {
      ...(hasBody && !isFormData ? { 'Content-Type': 'application/json' } : {}),
      ...options.headers,
    };

    // Add Bearer token for API-issued JWT auth (email/password login)
    if (accessToken) {
      (headers as Record<string, string>)['X-Auth-Token'] = accessToken;
    }

    // Include CSRF token for state-changing requests
    if (csrfToken && method !== 'GET') {
      (headers as Record<string, string>)['X-CSRF-Token'] = csrfToken;
    }

    // Two-factor: name the app so device trust stays scoped to the vendor
    // portal, and present the remembered-device token so a trusted browser
    // skips the challenge.
    (headers as Record<string, string>)['X-Client-App'] = 'vendor';
    const deviceToken = getDeviceToken();
    if (deviceToken) {
      (headers as Record<string, string>)['X-Device-Token'] = deviceToken;
    }

    const response = await fetch(url, {
      method,
      headers,
      credentials: 'include', // Send session cookies with all requests
      ...fetchOptions,
    });

    // Handle 401 - session expired
    if (response.status === 401) {
      const { useAuthStore } = await import('@/app/store/auth-store');
      useAuthStore.getState().clearAuth();
      // Don't hard-redirect here — the route guards (ProtectedRoute) will
      // detect isAuthenticated=false and redirect to /login, avoiding loops.
      throw { success: false, error: { code: 'SESSION_EXPIRED', message: 'Session expired' } };
    }

    // 403 mfa_required — every protected request 403s until the challenge is
    // answered, so it has to route to the challenge rather than surfacing as a
    // generic error on whichever screen happened to fire first.
    if (response.status === 403) {
      const body = await response.clone().json().catch(() => null);
      const challenge = parseMFARequired(body);
      if (challenge) {
        emitMFARequired(challenge);
      }
    }

    if (!response.ok) {
      const error: ApiError = await response.json().catch(() => ({
        success: false,
        error: {
          code: 'UNKNOWN_ERROR',
          message: response.statusText || 'An error occurred',
        },
      }));
      // Surface the HTTP status so callers can branch on it (e.g. 409 conflict
      // for already-submitted onboarding). The body shape varies between
      // endpoints, so the status is the only reliable discriminator.
      (error as ApiError & { httpStatus: number }).httpStatus = response.status;
      throw error;
    }

    // Binary endpoints (generated PDFs) opt out of JSON parsing — calling
    // .json() on a PDF throws, which is why these had to bypass the client
    // entirely before.
    if (options.raw) {
      return (await response.blob()) as T;
    }

    // The Go API is mixed: some endpoints return raw JSON, others wrap
    // in { data: T, pagination: {...} }. Auto-detect and unwrap when needed.
    const json = await response.json();
    if (json && typeof json === 'object' && 'data' in json && 'pagination' in json) {
      return json.data;
    }
    return json;
  }

  async get<T>(endpoint: string, params?: RequestOptions['params']): Promise<T> {
    return this.request<T>('GET', endpoint, { params });
  }

  /**
   * GET a binary response (a generated PDF) as a Blob.
   *
   * These endpoints sit behind the same session auth as everything else, so a
   * plain `<a href>` or `window.open` would arrive unauthenticated and land the
   * chef on a 401 instead of a file. This reuses `request`'s auth, CSRF, MFA and
   * 401-handling by asking it not to parse the body as JSON.
   */
  async getBlob(endpoint: string, params?: RequestOptions['params']): Promise<Blob> {
    return this.request<Blob>('GET', endpoint, { params, raw: true });
  }

  async post<T>(endpoint: string, body?: unknown, options?: RequestOptions): Promise<T> {
    return this.request<T>('POST', endpoint, {
      ...options,
      body: body ? JSON.stringify(body) : undefined,
    });
  }

  /**
   * POST multipart form data (file uploads).
   *
   * Separate from `post` because that JSON-serializes the body and sets
   * Content-Type: application/json. For FormData the header must be left
   * unset so the browser can add its own multipart boundary — setting it by
   * hand produces a body the server cannot parse.
   */
  async postForm<T>(endpoint: string, form: FormData, options?: RequestOptions): Promise<T> {
    return this.request<T>('POST', endpoint, { ...options, body: form });
  }

  async put<T>(endpoint: string, body?: unknown, options?: RequestOptions): Promise<T> {
    return this.request<T>('PUT', endpoint, {
      ...options,
      body: body ? JSON.stringify(body) : undefined,
    });
  }

  async patch<T>(endpoint: string, body?: unknown, options?: RequestOptions): Promise<T> {
    return this.request<T>('PATCH', endpoint, {
      ...options,
      body: body ? JSON.stringify(body) : undefined,
    });
  }

  async delete<T>(endpoint: string, options?: RequestOptions): Promise<T> {
    return this.request<T>('DELETE', endpoint, options);
  }
}

export const apiClient = new ApiClient(API_URL);
