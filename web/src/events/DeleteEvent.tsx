import { useState } from 'react';
import { Link, useNavigate } from 'react-router';
import { api } from '../api/client';
import type { Event } from '../api/types';
import { Button } from '../components/Button';
import { Dialog, DialogItem, DialogList } from '../components/Dialog';
import { Icon } from '../components/Icon';
import { useToast } from '../components/Toast';
import { cn } from '../lib/cn';

/** Handed to My events after a delete, for its notice. */
export interface DeletedState { deleted: { name: string } }

/** "← My events" (or another page) above a page title. */
export function BackLink({ to, children }: { to: string; children: string }) {
  return (
    <Link to={to} className="-mb-3 inline-flex min-h-11 items-center gap-1.5 self-start text-[15px] font-extrabold text-muted no-underline hover:text-ink">
      <Icon name="arrowLeft" size={18} />{children}
    </Link>
  );
}

/**
 * Delete an event for good, after a confirmation that says what goes with it.
 * `look` is a quiet text link (dashboard) or a full section (Edit event).
 */
export function DeleteEvent({ event, look }: { event: Event; look: 'link' | 'section' }) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const navigate = useNavigate();
  const toast = useToast();

  const remove = async () => {
    setBusy(true);
    try {
      await api('host', 'DELETE', `/v1/events/${event.eventId}`);
      const state: DeletedState = { deleted: { name: event.name } };
      navigate('/events', { replace: true, state });
    } catch (err) {
      toast.show(err);
      setBusy(false);
    }
  };

  const trigger = (
    <button type="button" onClick={() => setOpen(true)}
      className={cn('inline-flex min-h-11 items-center gap-2 font-extrabold text-primary-text',
        look === 'link' ? 'self-center px-2 text-[14px] underline' : 'self-start rounded-btn2 border-2 border-primary px-5 text-[16px]')}>
      <Icon name="trash" size={18} />Delete this event
    </button>
  );

  return (
    <>
      {look === 'section' ? (
        <section aria-labelledby="delete-h" className="mt-4 flex flex-col gap-2 border-t border-dashed border-line pt-6">
          <h2 id="delete-h" className="m-0 font-head text-[20px] font-semibold">Delete this event</h2>
          <p className="m-0 text-[15px] leading-normal text-muted">Removes everyone in it, their links, notes, pairs and videos. Guests aren't emailed.</p>
          {trigger}
        </section>
      ) : trigger}

      <Dialog open={open} alert busy={busy} onClose={() => setOpen(false)} title={`Delete ${event.name}?`}
        actions={<>
          <Button variant="secondary" size="sm" onClick={() => setOpen(false)} disabled={busy}>Keep the event</Button>
          <Button size="sm" busy={busy} onClick={() => void remove()}>{busy ? 'Deleting…' : 'Delete event'}</Button>
        </>}>
        <DialogList>
          <DialogItem icon={<Icon name="lock" className="mt-0.5 text-primary-text" />}>
            {event.participantCount === 1 ? "The guest's link stops working" : `All ${event.participantCount} guests' links stop working`} right away.
          </DialogItem>
          <DialogItem icon={<Icon name="trash" className="mt-0.5 text-primary-text" />}>
            {event.status === 'assigned' ? 'The pairs, notes and videos are deleted for good.' : 'Everyone in it is removed for good.'}
          </DialogItem>
          <DialogItem icon={<Icon name="mail" className="mt-0.5 text-gold-text" />}>Guests aren't emailed, so let them know yourself.</DialogItem>
        </DialogList>
        <p className="m-0 font-extrabold">This can't be undone.</p>
      </Dialog>
    </>
  );
}
