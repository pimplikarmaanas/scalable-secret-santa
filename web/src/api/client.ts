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
  | 'CONFLICT'
  | 'VIDEOS_UNLOCKED'
  | 'WISHLIST_FULL'
  | 'VIDEOS_LOCKED'
  | 'REVEAL_NOT_DONE'
  | 'TOO_MANY_GUESTS'
  | 'NO_CLIPS'
  | 'VIDEOS_CONVERTING'
  | 'SUPERCUT_BUSY'
  | 'SUPERCUT_DONE'
  | 'SUPERCUT_LIMIT'
  | 'NOT_AVAILABLE'
  | 'RATE_LIMITED'
  | 'EMAILS_NOT_SENT'
  | 'INTERNAL'
  | 'NETWORK';

export class ApiError extends Error {
  readonly status: number;
  readonly code: ErrorCode;
  constructor(status: number, code: ErrorCode, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

const HOST_KEY = 'flockmas.hostToken';
const GUEST_KEY = 'flockmas.guestToken';
export type Who = 'host' | 'guest' | 'public';

export const HOST_SIGNED_OUT = 'flockmas:host-signed-out';
export const GUEST_SIGNED_OUT = 'flockmas:guest-signed-out';

export const tokens = {
  host: () => localStorage.getItem(HOST_KEY),
  guest: () => localStorage.getItem(GUEST_KEY),
  setHost: (t: string | null) => (t ? localStorage.setItem(HOST_KEY, t) : localStorage.removeItem(HOST_KEY)),
  setGuest: (t: string | null) => (t ? localStorage.setItem(GUEST_KEY, t) : localStorage.removeItem(GUEST_KEY)),
};

const RATE_LIMIT_RETRIES = 3;
const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

export async function api<T>(
  who: Who,
  method: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE',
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
    // API Gateway's own 429 has no error code and is worth retrying. One from the API is a limit that a retry would only
    // use up further.
    const limited = (await res.json().catch(() => null))?.error;
    if (limited?.code) throw new ApiError(429, limited.code, limited.message);
    if (attempt === RATE_LIMIT_RETRIES) throw new ApiError(429, 'RATE_LIMITED', 'Too many requests');
    await sleep(500 * 2 ** attempt * (0.75 + Math.random() / 2));
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    if (res.status === 401 && who === 'host' && token) {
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
