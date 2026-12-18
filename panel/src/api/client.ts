import createClient from "openapi-fetch";
import type { paths, components } from "./schema";

export type Schemas = components["schemas"];

let accessToken: string | null = null;
export const setAccessToken = (t: string | null) => { accessToken = t; };
export const getAccessToken = () => accessToken;

/** Called when the session cannot be renewed (refresh cookie missing or revoked). */
let onSessionLost: () => void = () => {};
export const setSessionLostHandler = (fn: () => void) => { onSessionLost = fn; };

let refreshing: Promise<boolean> | null = null;

/** Exchanges the HttpOnly refresh cookie for a new access token (single-flight). */
export function refreshSession(): Promise<boolean> {
  refreshing ??= (async () => {
    try {
      const r = await fetch("/api/v1/auth/refresh", { method: "POST", credentials: "same-origin" });
      if (!r.ok) return false;
      const body = (await r.json()) as Schemas["TokenResponse"];
      accessToken = body.access_token ?? null;
      sessionListeners.forEach((l) => l(body));
      return true;
    } catch {
      return false;
    } finally {
      refreshing = null; // concurrent callers already hold the promise
    }
  })();
  return refreshing;
}

const sessionListeners = new Set<(t: Schemas["TokenResponse"]) => void>();
export const onTokenRefreshed = (fn: (t: Schemas["TokenResponse"]) => void) => {
  sessionListeners.add(fn);
  return () => { sessionListeners.delete(fn); };
};

async function authFetch(req: Request): Promise<Response> {
  const retry = req.clone(); // a request body can be read only once
  if (accessToken) req.headers.set("Authorization", `Bearer ${accessToken}`);
  const first = await fetch(req);
  if (first.status !== 401 || req.url.includes("/auth/")) return first;
  if (await refreshSession()) {
    if (accessToken) retry.headers.set("Authorization", `Bearer ${accessToken}`);
    return fetch(retry);
  }
  onSessionLost();
  return first;
}

export const api = createClient<paths>({ baseUrl: "/api/v1", fetch: authFetch });

/** Error raised for non-2xx API answers; carries the unified error envelope. */
export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public details?: Record<string, string>) {
    super(message);
  }
}

/** Unwraps an openapi-fetch result: returns data or throws ApiError. */
export async function unwrap<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  const { data, error, response } = await p;
  if (error !== undefined || !response.ok) {
    const e = (error as { error?: { code?: string; message?: string; details?: Record<string, string> } } | undefined)?.error;
    throw new ApiError(response.status, e?.code ?? "UNKNOWN", e?.message ?? response.statusText, e?.details);
  }
  return data as T;
}
