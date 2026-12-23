import { useId, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { api } from '../api/client';
import type { WishInput, WishItem } from '../api/types';
import { useGuest } from '../auth/guest';
import { Button, IconButton } from '../components/Button';
import { Dialog } from '../components/Dialog';
import { EmptyState, Loading, Notice } from '../components/Feedback';
import { TextAreaField, TextField } from '../components/Form';
import { LoadFailed } from '../components/LoadFailed';
import { PigeonGiftTag } from '../components/Mascot';
import { PageHeading } from '../components/Text';
import { useToast } from '../components/Toast';
import { WishCard } from '../components/WishCard';
import { GuestLayout } from '../layouts/GuestLayout';
import { useAsync } from '../lib/useAsync';

const MAX_ITEMS = 50;
const empty: WishInput = { title: '', url: '', price: '', note: '' };

function withScheme(url: string): string {
  const u = url.trim();
  return u && !/^[a-z][a-z0-9+.-]*:/i.test(u) ? `https://${u}` : u;
}

function cleaned(v: WishInput): WishInput {
  return { title: v.title.trim(), url: withScheme(v.url ?? ''), price: v.price?.trim(), note: v.note?.trim() };
}

export default function Wishlist() {
  const { data } = useGuest();
  const { event, me } = data;
  const toast = useToast();
  const list = useAsync(() => api<{ wishlist: WishItem[] }>('guest', 'GET', '/v1/me/wishlist').then((r) => r.wishlist), []);
  const [adding, setAdding] = useState(false);
  const [formKey, setFormKey] = useState(0);
  const [editing, setEditing] = useState<WishItem>();
  const [saving, setSaving] = useState(false);
  const [deleting, setDeleting] = useState<WishItem>();
  const [busyDelete, setBusyDelete] = useState(false);
  const editFormId = useId();

  const items = list.data;
  // The list as it is now, for requests that finish after it has changed again.
  const latest = useRef<WishItem[]>([]);
  latest.current = items ?? [];
  const update = (change: (ws: WishItem[]) => WishItem[]) => {
    latest.current = change(latest.current);
    list.setData(latest.current);
  };
  const order = useRef({ saving: false, changed: false });

  const add = async (v: WishInput) => {
    setAdding(true);
    try {
      const r = await api<{ item: WishItem }>('guest', 'POST', '/v1/me/wishlist', cleaned(v));
      update((ws) => [...ws, r.item]);
      setFormKey((k) => k + 1);
    } catch (err) {
      toast.show(err);
    } finally {
      setAdding(false);
    }
  };

  const save = async (v: WishInput) => {
    if (!editing) return;
    setSaving(true);
    try {
      const r = await api<{ item: WishItem }>('guest', 'PUT', `/v1/me/wishlist/${editing.itemId}`, cleaned(v));
      update((ws) => ws.map((w) => (w.itemId === r.item.itemId ? r.item : w)));
      setEditing(undefined);
    } catch (err) {
      toast.show(err);
    } finally {
      setSaving(false);
    }
  };

  const remove = async () => {
    if (!deleting) return;
    setBusyDelete(true);
    try {
      await api('guest', 'DELETE', `/v1/me/wishlist/${deleting.itemId}`);
      update((ws) => ws.filter((w) => w.itemId !== deleting.itemId));
      setDeleting(undefined);
    } catch (err) {
      toast.show(err);
    } finally {
      setBusyDelete(false);
    }
  };

  // One save at a time: moves made during a save go out together in the next one, so the last order always wins.
  const move = async (from: number, to: number) => {
    update((ws) => {
      const next = [...ws];
      const [it] = next.splice(from, 1);
      next.splice(to, 0, it);
      return next;
    });
    const o = order.current;
    o.changed = true;
    if (o.saving) return;
    o.saving = true;
    try {
      while (o.changed) {
        o.changed = false;
        await api('guest', 'PUT', '/v1/me/wishlist/order', { itemIds: latest.current.map((w) => w.itemId) });
      }
    } catch (err) {
      o.changed = false;
      toast.show(err);
      void list.reload();
    } finally {
      o.saving = false;
    }
  };

  const count = items?.length ?? 0;
  const countLabel = count === 1 ? '1 idea' : `${count} ideas`;

  return (
    <GuestLayout name={me.name}>
      <div className="flex flex-col gap-1">
        <PageHeading small>My wishlist</PageHeading>
        {items && <p className="m-0 text-[15px] font-bold text-muted">{countLabel}{event.budget && ` · budget up to ${event.budget}`}</p>}
      </div>

      <Notice tone="plain" icon="eye" className="px-3.5 text-[14px]">
        <strong>Your Secret Santa can see this list.</strong> You won't find out who's shopping for you.
      </Notice>

      {list.error !== undefined && !items ? (
        <LoadFailed error={list.error} retry={() => void list.reload()} retrying={list.loading} />
      ) : !items ? <Loading label="Loading your wishlist…" /> : (
        <>
          <section aria-labelledby="add-h" className="flex flex-col gap-3 rounded-card border-2 border-card-border bg-surface p-5">
            <h2 id="add-h" className="m-0 font-head text-[20px] font-semibold">Add an idea</h2>
            {count >= MAX_ITEMS ? (
              <Notice>Your list is full at {MAX_ITEMS} ideas. Delete one to add another.</Notice>
            ) : (
              <WishForm key={formKey} initial={empty} onSubmit={add}
                actions={<Button type="submit" size="xs" icon="plus" busy={adding}>Add to my list</Button>} />
            )}
          </section>

          <section aria-labelledby="list-h" className="flex flex-col gap-3">
            <div className="flex flex-col gap-1">
              <h2 id="list-h" className="m-0 font-head text-[20px] font-semibold">Your ideas, favorite first</h2>
              {count > 1 && <p className="m-0 text-[14px] text-muted">Number 1 is what you'd like most. Use the arrows to change the order.</p>}
            </div>
            {count === 0 ? (
              <EmptyState art={<PigeonGiftTag size={120} label="The pigeon holding a gift tag in its beak" />} title="Nothing here yet">
                Add an idea above. Three to five ideas gives your Secret Santa room to surprise you.
              </EmptyState>
            ) : (
              <ol className="m-0 flex list-none flex-col gap-3 p-0">
                {items.map((w, i) => (
                  <WishCard key={w.itemId} item={w} index={i} budget={event.budget} actions={
                    <div className="flex items-center">
                      <IconButton icon="chevronUp" label={`Move ${w.title} up`} disabled={i === 0}
                        className="disabled:opacity-35" onClick={() => void move(i, i - 1)} />
                      <IconButton icon="chevronDown" label={`Move ${w.title} down`} disabled={i === count - 1}
                        className="disabled:opacity-35" onClick={() => void move(i, i + 1)} />
                      <IconButton icon="pencil" size={19} label={`Edit ${w.title}`} onClick={() => setEditing(w)} />
                      <IconButton icon="trash" size={19} label={`Delete ${w.title}`} onClick={() => setDeleting(w)} />
                    </div>
                  } />
                ))}
              </ol>
            )}
          </section>
        </>
      )}

      <Dialog open={!!editing} onClose={() => setEditing(undefined)} title="Edit idea" busy={saving}
        actions={<>
          <Button variant="secondary" size="xs" disabled={saving} onClick={() => setEditing(undefined)}>Cancel</Button>
          <Button type="submit" form={editFormId} size="xs" busy={saving}>Save</Button>
        </>}>
        {editing && <WishForm id={editFormId} initial={editing} onSubmit={save} />}
      </Dialog>

      <Dialog open={!!deleting} onClose={() => setDeleting(undefined)} title="Delete this idea?" alert busy={busyDelete}
        actions={<>
          <Button variant="secondary" size="xs" disabled={busyDelete} onClick={() => setDeleting(undefined)}>Keep it</Button>
          <Button size="xs" icon="trash" busy={busyDelete} onClick={() => void remove()}>Delete</Button>
        </>}>
        <p className="m-0">“{deleting?.title}” comes off your list.</p>
      </Dialog>
    </GuestLayout>
  );
}

function WishForm({ id, initial, onSubmit, actions }: {
  id?: string;
  initial: WishInput;
  onSubmit: (v: WishInput) => void | Promise<void>;
  actions?: ReactNode;
}) {
  const [v, setV] = useState<WishInput>({ ...empty, ...initial });
  const [error, setError] = useState<string>();
  const set = (k: keyof WishInput) => (e: { target: { value: string } }) => setV((cur) => ({ ...cur, [k]: e.target.value }));

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!v.title.trim()) {
      setError('Give it a name');
      return;
    }
    setError(undefined);
    void onSubmit(v);
  };

  return (
    <form id={id} onSubmit={submit} noValidate className="flex flex-col gap-3">
      <TextField label="Item name" value={v.title} onChange={set('title')} maxLength={120} error={error}
        placeholder="Wool beanie, forest green" autoComplete="off" />
      <TextField label="Link" optional type="url" inputMode="url" value={v.url} onChange={set('url')} maxLength={2000}
        placeholder="https://…" autoComplete="off" />
      <TextField label="Price" optional inputMode="decimal" value={v.price} onChange={set('price')} maxLength={30}
        placeholder="$24" autoComplete="off" className="max-w-[180px]" />
      <TextAreaField label="Note" optional value={v.note} onChange={set('note')} maxLength={200} rows={2}
        placeholder="Size, color, or anything that helps" />
      {actions && <div className="flex justify-end">{actions}</div>}
    </form>
  );
}