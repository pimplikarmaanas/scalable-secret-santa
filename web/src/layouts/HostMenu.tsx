import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router';
import { api } from '../api/client';
import type { Host } from '../api/types';
import { useHost } from '../auth/host';
import { Avatar } from '../components/Avatar';
import { Button } from '../components/Button';
import { Dialog } from '../components/Dialog';
import { TextField } from '../components/Form';
import { Icon } from '../components/Icon';
import { errorText } from '../components/Toast';

/**
 * The right side of the My events header (Events.dc.html + Additions A): the
 * host's name, which opens a dialog to change it, and Sign out.
 */
export function HostMenu() {
  const { state, setHost, signOut } = useHost();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  if (state.status !== 'in') return null;
  const host = state.host;
  const shown = host.name ?? host.email;

  const save = async (e?: FormEvent) => {
    e?.preventDefault();
    if (!name.trim()) { setError('Enter the name your guests know you by.'); return; }
    setSaving(true);
    setError('');
    try {
      const r = await api<{ host: Host }>('host', 'PATCH', '/v1/auth/me', { name: name.trim() });
      setHost(r.host);
      setOpen(false);
    } catch (err) {
      setError(errorText(err).title);
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <button type="button" onClick={() => { setName(host.name ?? ''); setError(''); setOpen(true); }}
        className="flex min-h-11 items-center gap-2 rounded-full pr-1 text-ink">
        <Avatar name={shown} />
        <span className="sr-only sm:not-sr-only sm:text-[15px] sm:font-extrabold">{shown}</span>
        <span className="sr-only">, change your name</span>
        <Icon name="pencil" size={16} className="text-muted" />
      </button>
      <Button variant="link" className="px-1" onClick={() => { navigate('/'); void signOut(); }}>Sign out</Button>

      <Dialog open={open} onClose={() => setOpen(false)} busy={saving} title="Change your name"
        actions={<>
          <Button variant="secondary" size="sm" onClick={() => setOpen(false)} disabled={saving}>Cancel</Button>
          <Button size="sm" busy={saving} onClick={() => void save()}>{saving ? 'Saving…' : 'Save'}</Button>
        </>}>
        <form onSubmit={save} noValidate className="flex flex-col gap-3">
          <p className="m-0 text-muted">Your flock sees this on their invite and their home page, like “hosted by Priya”.</p>
          <TextField label="Your name" autoComplete="name" value={name} maxLength={100} autoFocus
            onChange={(e) => setName(e.target.value)} error={error || undefined} />
          <p className="m-0 text-[14px] text-muted">Signed in as {host.email}</p>
        </form>
      </Dialog>
    </>
  );
}
