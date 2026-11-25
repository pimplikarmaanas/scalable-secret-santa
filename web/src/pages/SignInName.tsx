import { useState, type FormEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router';
import { api } from '../api/client';
import type { Host } from '../api/types';
import { safeNext, useHost } from '../auth/host';
import { Button } from '../components/Button';
import { TextField } from '../components/Form';
import { Eyebrow } from '../components/Text';
import { errorText } from '../components/Toast';
import { Brand } from '../layouts/Brand';
import { ThemeToggle } from '../components/ThemeToggle';
import { Doodle } from '../components/Icon';

// Additions A: asked after sign-in when the host has no name yet (every new
// email host). Google hosts start with Google's name and skip it.
export default function SignInName() {
  const { state, setHost, signOut } = useHost();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const host = state.status === 'in' ? state.host : undefined;
  const [name, setName] = useState(host?.name ?? '');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  if (!host) return null; // RequireHost has already handled signed-out visitors

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim()) { setError('Enter the name your guests know you by.'); return; }
    setSaving(true);
    setError('');
    try {
      const r = await api<{ host: Host }>('host', 'PATCH', '/v1/auth/me', { name: name.trim() });
      setHost(r.host);
      navigate(safeNext(params.get('next')), { replace: true });
    } catch (err) {
      setError(errorText(err).title);
      setSaving(false);
    }
  };

  return (
    <div className="paper flex min-h-screen flex-col">
      <header className="border-b border-line bg-surface">
        <div className="mx-auto flex max-w-[1120px] flex-wrap items-center justify-between gap-3 px-6 py-3">
          <Brand />
          <div className="flex items-center gap-3">
            <ThemeToggle />
            <Button variant="link" className="px-0" onClick={() => void signOut()}>Sign out</Button>
          </div>
        </div>
      </header>
      <main className="relative flex flex-1 items-start justify-center px-4 pt-14 pb-[72px]">
        <Doodle name="star" size={24} rotate={-10} at={{ left: '12%', top: 60 }} />
        <Doodle name="snowflake" size={20} rotate={8} at={{ right: '14%', top: 120 }} />
        <Doodle name="holly" size={30} rotate={6} at={{ left: '16%', bottom: 60 }} />
        <Doodle name="squiggle" size={32} at={{ right: '12%', bottom: 90 }} />
        <form onSubmit={save} noValidate
          className="flex w-full max-w-[460px] flex-col gap-[18px] rounded-card border-2 border-card-border bg-surface px-7 py-8 shadow-card">
          <div className="flex flex-col gap-1.5">
            <Eyebrow>nice to meet you</Eyebrow>
            <h1 className="m-0 font-head text-[34px] leading-[1.1] font-semibold">What should guests call you?</h1>
            <p className="m-0 text-[15px] leading-normal text-muted">
              Your flock sees this on their invite and their home page, like “hosted by Priya”. They never see your email.
            </p>
          </div>
          <TextField label="Your name" autoComplete="name" value={name} maxLength={100} autoFocus
            onChange={(e) => setName(e.target.value)} error={error || undefined} />
          <Button type="submit" busy={saving} className="min-h-14">Continue</Button>
          <p className="m-0 text-[14px] leading-[1.45] text-muted">
            Signed in as {host.email}. You can change your name any time from My events.
          </p>
        </form>
      </main>
    </div>
  );
}
