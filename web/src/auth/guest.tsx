import { createContext, useCallback, useContext, useEffect, useState } from 'react';
import { Link, Outlet } from 'react-router';
import { api, ApiError, GUEST_SIGNED_OUT, tokens } from '../api/client';
import type { GuestMe } from '../api/types';
import { Button } from '../components/Button';
import { Loading } from '../components/Feedback';
import { Doodle } from '../components/Icon';
import { PigeonNapping } from '../components/Mascot';
import { GuestLayout } from '../layouts/GuestLayout';

type State =
  | { status: 'loading' }
  | { status: 'expired' }
  | { status: 'error' }
  | { status: 'in'; data: GuestMe };

interface GuestApi {
  data: GuestMe;
}

const REFRESH_MS = 30_000;

const Ctx = createContext<GuestApi | null>(null);

export function useGuest(): GuestApi {
  const v = useContext(Ctx);
  if (!v) throw new Error('useGuest needs RequireGuest');
  return v;
}

export function RequireGuest() {
  const [state, setState] = useState<State>(() => (tokens.guest() ? { status: 'loading' } : { status: 'expired' }));

  const load = useCallback(async () => {
    if (!tokens.guest()) { setState({ status: 'expired' }); return; }
    try {
      const data = await api<GuestMe>('guest', 'GET', '/v1/me');
      setState({ status: 'in', data });
    } catch (e) {
      setState(e instanceof ApiError && e.status === 401 ? { status: 'expired' } : { status: 'error' });
    }
  }, []);

  // Picks up the draw and the unlock on a page left open. A failed refresh keeps the page as it is, since the guest may
  // be recording or uploading; only an expired link (GUEST_SIGNED_OUT) replaces it.
  const refresh = useCallback(async () => {
    if (!tokens.guest() || document.visibilityState !== 'visible') return;
    try {
      const data = await api<GuestMe>('guest', 'GET', '/v1/me');
      setState((s) => (s.status === 'in' && JSON.stringify(s.data) === JSON.stringify(data) ? s : { status: 'in', data }));
    } catch {}
  }, []);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => {
    const timer = window.setInterval(() => void refresh(), REFRESH_MS);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [refresh]);
  useEffect(() => {
    const out = () => setState({ status: 'expired' });
    window.addEventListener(GUEST_SIGNED_OUT, out);
    return () => window.removeEventListener(GUEST_SIGNED_OUT, out);
  }, []);

  if (state.status === 'loading') return <GuestLayout showTabs={false}><Loading /></GuestLayout>;
  if (state.status === 'expired') return <ExpiredLink />;
  if (state.status === 'error') {
    return (
      <GuestLayout showTabs={false}>
        <div role="alert" className="flex flex-1 flex-col items-center justify-center gap-4 text-center">
          <p className="m-0 text-[16px] font-extrabold">We couldn't reach Flockmas. Check your connection.</p>
          <Button variant="secondary" onClick={() => { setState({ status: 'loading' }); void load(); }}>Try again</Button>
        </div>
      </GuestLayout>
    );
  }
  // Opening another event's link in a second tab changes who this tab is signed in as, so the pages start over.
  return <Ctx.Provider key={state.data.me.participantId} value={{ data: state.data }}><Outlet /></Ctx.Provider>;
}

export function ExpiredLink() {
  return (
    <GuestLayout showTabs={false} className="items-center justify-center gap-4 px-[22px] py-7 text-center">
      <Doodle name="snowflake" size={24} rotate={10} at={{ left: '8%', top: '8%' }} />
      <Doodle name="star" size={22} rotate={-14} at={{ left: '84%', top: '12%' }} />
      <PigeonNapping size={170} label="The pigeon napping on a wrapped gift" />
      <h1 className="m-0 font-head text-[24px] font-semibold">This link has expired</h1>
      <p className="m-0 text-[16px] leading-normal text-muted">Personal links stop working when the host sends a fresh one. Ask your host for a new link.</p>
      <p className="m-0 text-[14px] leading-normal text-muted">Got a newer email from Flockmas? Open the link in that one.</p>
      <Link to="/" className="inline-flex min-h-12 items-center rounded-btn2 border-2 border-ink bg-surface px-[22px] font-head text-[16px] font-semibold text-ink no-underline">
        What is Flockmas?
      </Link>
    </GuestLayout>
  );
}
