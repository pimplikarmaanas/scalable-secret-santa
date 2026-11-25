import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react';
import { Navigate, Outlet, useLocation } from 'react-router';
import { api, ApiError, HOST_SIGNED_OUT, tokens } from '../api/client';
import type { Host } from '../api/types';
import { Loading } from '../components/Feedback';
import { Button } from '../components/Button';

// Who the host is. Both sign-in methods end with a 30-day ses_ token, saved in
// localStorage; GET /v1/auth/me turns it back into the host on each visit.

type State =
  | { status: 'loading' }
  | { status: 'out' }
  | { status: 'in'; host: Host }
  | { status: 'error'; retry: () => void };

interface HostApi {
  state: State;
  /** After a sign-in: keep the session and the host. */
  signedIn: (sessionToken: string, host: Host) => void;
  /** After the host changes, e.g. sets their name. */
  setHost: (host: Host) => void;
  signOut: () => Promise<void>;
}

const Ctx = createContext<HostApi | null>(null);

export function useHost(): HostApi {
  const v = useContext(Ctx);
  if (!v) throw new Error('useHost needs a HostProvider');
  return v;
}

export function HostProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<State>(() => (tokens.host() ? { status: 'loading' } : { status: 'out' }));

  const load = useCallback(async () => {
    if (!tokens.host()) { setState({ status: 'out' }); return; }
    setState({ status: 'loading' });
    try {
      const { host } = await api<{ host: Host }>('host', 'GET', '/v1/auth/me');
      setState({ status: 'in', host });
    } catch (e) {
      // A 401 already dropped the token (see api()); anything else may pass.
      setState(e instanceof ApiError && e.status === 401 ? { status: 'out' } : { status: 'error', retry: () => void load() });
    }
  }, []);

  useEffect(() => { void load(); }, [load]);

  useEffect(() => {
    const out = () => setState({ status: 'out' });
    window.addEventListener(HOST_SIGNED_OUT, out);
    return () => window.removeEventListener(HOST_SIGNED_OUT, out);
  }, []);

  const signedIn = useCallback((sessionToken: string, host: Host) => {
    tokens.setHost(sessionToken);
    setState({ status: 'in', host });
  }, []);

  const setHost = useCallback((host: Host) => setState({ status: 'in', host }), []);

  const signOut = useCallback(async () => {
    try {
      await api('host', 'POST', '/v1/auth/signout');
    } catch {
      // Signing out locally is what matters; the session expires on its own.
    }
    tokens.setHost(null);
    setState({ status: 'out' });
  }, []);

  return <Ctx.Provider value={{ state, signedIn, setHost, signOut }}>{children}</Ctx.Provider>;
}

/** Only lets an in-app path through, so ?next= can't send someone off-site. */
export function safeNext(next: string | null | undefined, fallback = '/events'): string {
  return next && next.startsWith('/') && !next.startsWith('//') ? next : fallback;
}

/** Where to go after signing in: the name step first if the host has no name. */
export function afterSignIn(host: Host, next: string): string {
  return host.name ? next : `/signin/name?next=${encodeURIComponent(next)}`;
}

/**
 * Wraps the host's pages: sends signed-out visitors to sign in (and back
 * afterwards), and hosts with no name to the name step.
 */
export function RequireHost({ allowNoName = false }: { allowNoName?: boolean }) {
  const { state } = useHost();
  const { pathname, search } = useLocation();
  const here = pathname + search;

  if (state.status === 'loading') return <Loading className="min-h-screen" />;
  if (state.status === 'error') {
    return (
      <div role="alert" className="paper flex min-h-screen flex-col items-center justify-center gap-4 p-6 text-center">
        <p className="m-0 text-[16px] font-extrabold">We couldn't reach Flockmas. Check your connection.</p>
        <Button variant="secondary" onClick={state.retry}>Try again</Button>
      </div>
    );
  }
  if (state.status === 'out') return <Navigate to={`/signin?next=${encodeURIComponent(here)}`} replace />;
  if (!state.host.name && !allowNoName) return <Navigate to={afterSignIn(state.host, here)} replace />;
  return <Outlet />;
}
