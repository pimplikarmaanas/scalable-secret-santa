import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Event, Participant } from '../api/types';
import { Button, ButtonLink } from '../components/Button';
import { EmptyState, Loading, Notice } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { PigeonNapping } from '../components/Mascot';
import { PageHeading } from '../components/Text';
import { errorText, useToast } from '../components/Toast';
import { checkDraft, draftFromEvent, draftToInput, EventFields, type DraftErrors, type EventDraft } from '../events/EventFields';
import { HostLayout } from '../layouts/HostLayout';
import { HostNav } from '../layouts/HostNav';
import { useAsync } from '../lib/useAsync';
import type { SavedState } from './Dashboard';
import { BackLink, DeleteEvent } from '../events/DeleteEvent';

// Additions C: the event details, before or after the draw. People are
// managed on the dashboard. Save sends the whole form as one PATCH, so each
// guest gets at most one "details changed" email.
export default function EditEvent() {
  const { eventId = '' } = useParams();
  const navigate = useNavigate();
  const toast = useToast();
  const formRef = useRef<HTMLFormElement>(null);
  const data = useAsync(() => api<{ event: Event; participants: Participant[] }>('host', 'GET', `/v1/events/${eventId}`), [eventId]);
  const [draft, setDraft] = useState<EventDraft | null>(null);
  const [errors, setErrors] = useState<DraftErrors>({});
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => { if (data.data && !draft) setDraft(draftFromEvent(data.data.event)); }, [data.data, draft]);

  const back = `/events/${eventId}`;
  if (data.error instanceof ApiError && data.error.code === 'NOT_FOUND') {
    return (
      <HostLayout right={<HostNav />} width="narrow">
        <EmptyState className="mt-10 bg-surface py-10" art={<PigeonNapping label="The pigeon napping on a gift" />} level={1} title="We couldn't find that event"
          action={<ButtonLink to="/events" className="mt-2">Back to my events</ButtonLink>}>
          It may have been deleted, or it belongs to another host.
        </EmptyState>
      </HostLayout>
    );
  }
  if (!data.data || !draft) {
    return (
      <HostLayout right={<HostNav />} width="narrow">
        {data.error !== undefined ? (
          <div className="flex flex-col items-start gap-3">
            <Notice tone="red">{errorText(data.error).title} {errorText(data.error).detail}</Notice>
            <Button variant="secondary" size="sm" icon="refresh" onClick={() => void data.reload()}>Try again</Button>
          </div>
        ) : <Loading label="Loading your event…" />}
      </HostLayout>
    );
  }

  const { event, participants } = data.data;
  const drawn = event.status === 'assigned';
  const anyInvited = participants.some((p) => p.invitedAt);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    const errs = checkDraft(draft, event.date);
    setErrors(errs);
    setFormError('');
    if (Object.keys(errs).length) {
      requestAnimationFrame(() => formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus());
      return;
    }
    setSaving(true);
    try {
      const r = await api<{ event: Event; emailsQueued: number }>('host', 'PATCH', `/v1/events/${eventId}`, draftToInput(draft));
      const saved: SavedState = { saved: { emailsQueued: r.emailsQueued } };
      navigate(back, { state: saved });
    } catch (err) {
      setSaving(false);
      if (err instanceof ApiError && err.code === 'VALIDATION_ERROR') setFormError(errorText(err).title);
      else if (err instanceof ApiError && err.code === 'INTERNAL') {
        // The API saves the edit even when the emails can't be queued.
        toast.show({ title: "Saved, but the emails didn't send.", detail: 'Press Save again to resend them.' });
      } else toast.show(err);
    }
  };

  return (
    <HostLayout right={<HostNav />} width="narrow">
      <BackLink to={back}>{`Back to ${event.name}`}</BackLink>
      <PageHeading eyebrow="tweak the details">Edit {event.name}</PageHeading>
      {drawn && (
        <Notice tone="gold"><strong>Names are already drawn.</strong> Editing the details never changes who has whom, messages or videos.</Notice>
      )}
      <form ref={formRef} noValidate onSubmit={(e) => void save(e)} aria-busy={saving} className="flex flex-col gap-5">
        <EventFields value={draft} errors={errors} savedDate={event.date}
          onChange={(p) => { setDraft((d) => (d ? { ...d, ...p } : d)); setErrors({}); }} />
        {formError && <Notice tone="red">{formError}</Notice>}
        <div className="flex flex-wrap items-center gap-3.5">
          <Button type="submit" busy={saving}>{saving ? 'Saving…' : 'Save changes'}</Button>
          <ButtonLink to={back} variant="secondary">Cancel</ButtonLink>
        </div>
        {anyInvited && (
          <p className="-mt-2 mb-0 flex items-start gap-2 text-[14px] leading-[1.45] text-muted">
            <Icon name="mail" size={16} className="mt-0.5" />
            <span>If you change the date, time, place, call link or budget, everyone you've invited gets one email with the new details. Name and notes changes don't send email.</span>
          </p>
        )}
      </form>
      <DeleteEvent event={event} />
    </HostLayout>
  );
}
