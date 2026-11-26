// Calls the Flockmas API (docs/API.md). Every error comes back as an ApiError
// with the API's code, so screens can pick their copy by code.

const base: string =
  import.meta.env.VITE_API_URL ?? (import.meta.env.DEV ? '' : window.FLOCKMAS?.apiUrl ?? '');

export type ErrorCode =
  | 'VALIDATION_ERROR'
  | 'UNAUTHORIZED'
  | 'NOT_FOUND'
  | 'DUPLICATE_EMAIL'
  | 'EVENT_FULL'
  | 'EVENT_LOCKED'
  | 'NOT_ASSIGNED'
  | 'REVEAL_DONE'
  | 'CONFLICT'
  | 'VIDEOS_UNLOCKED'
  | 'RATE_LIMITED' // 429 from API Gateway's throttle, after retrying
  | 'INTERNAL'
  | 'NETWORK'; // no response at all

export class ApiError extends Error {
  readonly status: number;
  readonly code: ErrorCode;
  constructor(status: number, code: ErrorCode, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

// Who is calling. Hosts and guests keep separate tokens, so one browser can be both.
const HOST_KEY = 'flockmas.hostToken';
const GUEST_KEY = 'flockmas.guestToken';
export type Who = 'host' | 'guest' | 'public';

/** Fired when a host request comes back 401 and the saved session is dropped. */
export const HOST_SIGNED_OUT = 'flockmas:host-signed-out';
/** Fired when a guest request comes back 401: their link was replaced or the guest removed. */
export const GUEST_SIGNED_OUT = 'flockmas:guest-signed-out';

export const tokens = {
  host: () => localStorage.getItem(HOST_KEY),
  guest: () => localStorage.getItem(GUEST_KEY),
  setHost: (t: string | null) => (t ? localStorage.setItem(HOST_KEY, t) : localStorage.removeItem(HOST_KEY)),
  setGuest: (t: string | null) => (t ? localStorage.setItem(GUEST_KEY, t) : localStorage.removeItem(GUEST_KEY)),
};

// A 429 comes from API Gateway's throttle, before the request reaches the API,
// so any method is safe to send again. Waits about 0.5s, 1s, then 2s.
const RATE_LIMIT_RETRIES = 3;
const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

export async function api<T>(
  who: Who,
  method: 'GET' | 'POST' | 'PATCH' | 'DELETE',
  path: string,
  body?: unknown,
): Promise<T> {
  const headers: Record<string, string> = {};
  const token = who === 'host' ? tokens.host() : who === 'guest' ? tokens.guest() : null;
  if (token) headers.Authorization = `Bearer ${token}`;
  if (body !== undefined) headers['Content-Type'] = 'application/json';

  let res: Response;
  for (let attempt = 0; ; attempt++) {
    try {
      res = await fetch(base + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
    } catch {
      throw new ApiError(0, 'NETWORK', "Couldn't reach Flockmas. Check your connection.");
    }
    if (res.status !== 429) break;
    if (attempt === RATE_LIMIT_RETRIES) throw new ApiError(429, 'RATE_LIMITED', 'Too many requests');
    await sleep(500 * 2 ** attempt * (0.75 + Math.random() / 2));
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    if (res.status === 401 && who === 'host' && token) {
      // The session ended (expired or signed out elsewhere): forget it, and let
      // the sign-in state send the host back to sign in.
      tokens.setHost(null);
      window.dispatchEvent(new Event(HOST_SIGNED_OUT));
    }
    if (res.status === 401 && who === 'guest' && token) {
      tokens.setGuest(null);
      window.dispatchEvent(new Event(GUEST_SIGNED_OUT));
    }
    const e = data?.error;
    throw new ApiError(res.status, e?.code ?? 'INTERNAL', e?.message ?? `Request failed (${res.status})`);
  }
  return data as T;
}
