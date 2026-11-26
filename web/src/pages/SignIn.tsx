import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Host } from '../api/types';
import { afterSignIn, safeNext, useHost } from '../auth/host';
import { renderGoogleButton } from '../auth/google';
import { isDark } from '../lib/theme';
import { Button } from '../components/Button';
import { Notice } from '../components/Feedback';
import { TextField } from '../components/Form';
import { PigeonMailbox, PigeonNapping } from '../components/Mascot';
import { Eyebrow } from '../components/Text';
import { Brand } from '../layouts/Brand';
import { SENDER } from '../lib/email';
import { ThemeToggle } from '../components/ThemeToggle';
import { Doodle } from '../components/Icon';

// SignIn.dc.html (start, sent, verifying, expired). Hosts only: guests come in
// through their invite link.

interface SessionResponse { sessionToken: string; expiresAt: string; host: Host }

// Remembered across the trip to the inbox: the address (to fill in the
// expired screen) and where the host was headed.
const LAST_EMAIL = 'flockmas.signinEmail';
const NEXT = 'flockmas.signinNext';
const RESEND_AFTER = 60; // the API sends at most one link a minute per address

// Each sign-in link works once. React runs effects twice in development, so
// verify each token once and share the result.
const verifying = new Map<string, Promise<SessionResponse>>();
function verifyOnce(token: string) {
  let p = verifying.get(token);
  if (!p) {
    p = api<SessionResponse>('public', 'POST', '/v1/auth/email/verify', { token });
    verifying.set(token, p);
  }
  return p;
}

type Step = 'start' | 'sent' | 'verifying' | 'expired';

export default function SignIn() {
  const [params] = useSearchParams();
  const token = params.get('token');
  const next = safeNext(params.get('next') ?? localStorage.getItem(NEXT));
  const { state, signedIn } = useHost();
  const navigate = useNavigate();

  const [step, setStep] = useState<Step>(token ? 'verifying' : 'start');
  const [email, setEmail] = useState(() => localStorage.getItem(LAST_EMAIL) ?? '');
  const [sentTo, setSentTo] = useState('');
  const [sending, setSending] = useState(false);
  const [error, setError] = useState('');
  const [verifyFailed, setVerifyFailed] = useState(false);
  const [resendIn, setResendIn] = useState(0);

  const finish = (s: SessionResponse) => {
    localStorage.removeItem(NEXT);
    signedIn(s.sessionToken, s.host);
    navigate(afterSignIn(s.host, next), { replace: true });
  };

  // Opened from the email: check the link.
  useEffect(() => {
    if (!token) return;
    let live = true;
    verifyOnce(token).then(
      (s) => { if (live) finish(s); },
      (e) => {
        if (!live) return;
        if (e instanceof ApiError && e.status === 401) setStep('expired');
        else setVerifyFailed(true);
      },
    );
    return () => { live = false; };
  }, [token]);

  // "Resend in 0:42"
  useEffect(() => {
    if (resendIn <= 0) return;
    const t = setTimeout(() => setResendIn((n) => n - 1), 1000);
    return () => clearTimeout(t);
  }, [resendIn]);

  // Already signed in and not here to use a link: carry on.
  if (state.status === 'in' && !token) return <Navigate to={afterSignIn(state.host, next)} replace />;

  const send = async (e?: FormEvent) => {
    e?.preventDefault();
    const address = email.trim();
    if (!address) { setError('Enter your email address.'); return; }
    setSending(true);
    setError('');
    try {
      await api('public', 'POST', '/v1/auth/email/start', { email: address });
      localStorage.setItem(LAST_EMAIL, address);
      localStorage.setItem(NEXT, next);
      setSentTo(address);
      setResendIn(RESEND_AFTER);
      setStep('sent');
    } catch (err) {
      setError(err instanceof ApiError && err.code === 'VALIDATION_ERROR'
        ? "That doesn't look like an email address."
        : "We couldn't send the link. Check your connection and try again.");
    } finally {
      setSending(false);
    }
  };

  const google = async (idToken: string) => {
    setError('');
    try {
      finish(await api<SessionResponse>('public', 'POST', '/v1/auth/google', { idToken }));
    } catch {
      setError("Google sign-in didn't work. Try again, or use your email.");
    }
  };

  return (
    <div className="paper flex min-h-screen flex-col">
      <header className="border-b border-line bg-surface">
        <div className="mx-auto flex max-w-[1120px] flex-wrap items-center justify-between gap-3 px-6 py-3">
          <Brand />
          <div className="flex items-center gap-3">
            <ThemeToggle />
            <Link to="/" className="inline-flex min-h-11 items-center text-[15px] font-extrabold">Back to home</Link>
          </div>
        </div>
      </header>
      <main className="relative flex flex-1 items-start justify-center px-4 pt-14 pb-[72px]">
        <Doodle name="star" size={24} rotate={-10} at={{ left: '12%', top: 60 }} />
        <Doodle name="snowflake" size={20} rotate={8} at={{ right: '14%', top: 120 }} />
        <Doodle name="holly" size={30} rotate={6} at={{ left: '16%', bottom: 60 }} />
        <Doodle name="squiggle" size={32} at={{ right: '12%', bottom: 90 }} />
        <div className="flex w-full max-w-[460px] flex-col gap-[18px] rounded-card border-2 border-card-border bg-surface px-7 py-8 shadow-card">
          {step === 'start' && (
            <>
              <div className="flex flex-col gap-1.5">
                <Eyebrow>welcome back, host</Eyebrow>
                <h1 className="m-0 font-head text-[34px] leading-[1.1] font-semibold">Sign in to Flockmas</h1>
                <p className="m-0 text-[15px] leading-normal text-muted">Only hosts sign in. Guests join from the link in their invite email.</p>
              </div>
              <GoogleButton onCredential={google} />
              <div className="flex items-center gap-3 text-[14px] font-extrabold text-muted">
                <div className="h-0.5 flex-1 bg-line" />or use your email<div className="h-0.5 flex-1 bg-line" />
              </div>
              <EmailForm email={email} setEmail={setEmail} error={error} sending={sending} onSubmit={send} label="Email me a sign-in link" />
              <p className="m-0 text-[14px] leading-[1.45] text-muted">
                No passwords. The link works once, for 15 minutes. Google and email reach the same account if the address matches.
              </p>
            </>
          )}

          {step === 'sent' && (
            <>
              <PigeonMailbox size={140} label="The pigeon waiting by the mailbox" className="self-center" />
              <div className="flex flex-col gap-2 text-center">
                <h1 className="m-0 font-head text-[32px] leading-[1.1] font-semibold">Check your inbox</h1>
                <p className="m-0 text-[16px] leading-normal">If {sentTo} can sign in, a link is on its way. It works once, for 15 minutes.</p>
                <p className="m-0 text-[14px] leading-normal text-muted">Don't see it? Check your spam or junk folder, or search your email for <strong className="text-ink">{SENDER}</strong>. You can ask for another in a minute.</p>
              </div>
              {error && <Notice tone="red">{error}</Notice>}
              <Button variant="secondary" size="sm" disabled={resendIn > 0} busy={sending} onClick={() => void send()}>
                {resendIn > 0 ? `Resend in 0:${String(resendIn).padStart(2, '0')}` : 'Resend the link'}
              </Button>
              <Button variant="link" onClick={() => { setError(''); setStep('start'); }}>Use a different email</Button>
            </>
          )}

          {step === 'verifying' && (
            <div role="status" className="flex flex-col items-center gap-4 py-6 text-center">
              {verifyFailed ? (
                <>
                  <h1 className="m-0 font-head text-[28px] font-semibold">We couldn't check your link</h1>
                  <p className="m-0 text-[15px] text-muted">Check your connection, then try again. The link still works if it's under 15 minutes old.</p>
                  <Button variant="secondary" size="sm" onClick={() => { verifying.delete(token ?? ''); window.location.reload(); }}>Try again</Button>
                </>
              ) : (
                <>
                  <span aria-hidden="true" className="size-12 animate-spin rounded-full border-4 border-line border-t-primary" />
                  <h1 className="m-0 font-head text-[28px] font-semibold">Signing you in…</h1>
                  <p className="m-0 text-[15px] text-muted">Checking your link. This only takes a moment.</p>
                </>
              )}
            </div>
          )}

          {step === 'expired' && (
            <>
              <PigeonNapping label="The pigeon napping on a gift" className="self-center" />
              <div className="flex flex-col gap-2 text-center">
                <h1 className="m-0 font-head text-[30px] leading-[1.1] font-semibold">That link has expired</h1>
                <p className="m-0 text-[16px] leading-normal">Sign-in links work once, for 15 minutes. This one has been used or is too old. Get a fresh one below.</p>
              </div>
              <EmailForm email={email} setEmail={setEmail} error={error} sending={sending} onSubmit={send} label="Email me a new link" />
              <button type="button" className="min-h-11 text-[15px] font-extrabold" onClick={() => { setError(''); setStep('start'); }}>Or continue with Google</button>
            </>
          )}
        </div>
      </main>
    </div>
  );
}

function EmailForm({ email, setEmail, error, sending, onSubmit, label }: {
  email: string;
  setEmail: (v: string) => void;
  error: string;
  sending: boolean;
  onSubmit: (e: FormEvent) => void;
  label: string;
}) {
  return (
    <form onSubmit={onSubmit} noValidate className="flex flex-col gap-[18px]">
      <TextField label="Email" type="email" autoComplete="email" inputMode="email" value={email}
        onChange={(e) => setEmail(e.target.value)} error={error || undefined} className="[&_input]:min-h-[52px]" />
      <Button type="submit" busy={sending} className="min-h-14">{label}</Button>
    </form>
  );
}

/** Google's button, or a note when Google can't be used on this site. */
function GoogleButton({ onCredential }: { onCredential: (idToken: string) => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const [ok, setOk] = useState<boolean | null>(null);
  const cb = useRef(onCredential);
  cb.current = onCredential;

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    let live = true;
    renderGoogleButton(el, { width: el.clientWidth, dark: isDark(), onCredential: (t) => cb.current(t) }).then((r) => { if (live) setOk(r); });
    return () => { live = false; };
  }, []);

  return (
    <div className="flex flex-col items-center gap-2">
      <div ref={ref} className="flex min-h-11 w-full justify-center" hidden={ok === false} />
      {ok === false && (
        <p className="m-0 w-full rounded-2xl bg-surface2 px-4 py-3 text-center text-[14px] font-bold text-muted">
          Google sign-in isn't available on this site yet. Use your email below.
        </p>
      )}
    </div>
  );
}
