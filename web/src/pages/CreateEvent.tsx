import { useId, useRef, useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Event, Participant } from '../api/types';
import { useHost } from '../auth/host';
import { Button } from '../components/Button';
import { StepHeading } from '../components/Card';
import { Notice } from '../components/Feedback';
import { Doodle, Icon } from '../components/Icon';
import { inputClass } from '../components/Form';
import { PigeonMailbox } from '../components/Mascot';
import { PageHeading } from '../components/Text';
import { errorText, useToast } from '../components/Toast';
import { checkDraft, draftToInput, emptyDraft, EventFields, type DraftErrors, type EventDraft } from '../events/EventFields';
import { HostLayout } from '../layouts/HostLayout';
import { HostNav } from '../layouts/HostNav';
import { BackLink } from '../events/DeleteEvent';
import { cn } from '../lib/cn';
import { eventDay, firstName, people as peopleLabel, whenLabel } from '../lib/format';

// CreateEvent.dc.html + Additions B. Creates the event, adds people one at a
// time (there's no bulk endpoint), then, for "Create event & get links",
// emails everyone their invite. "Save draft" stops before the invites.

const MAX_PEOPLE = 99;
const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

interface Row { id: number; name: string; email: string }
type RowErrors = Record<number, { name?: string; email?: string }>;

/** Passed to the dashboard, which shows what happened. */
export interface CreatedState {
  created: { mode: 'links' | 'draft'; invited: boolean; added: number; failed: Array<{ name: string; reason: string }> };
}

let nextRow = 1;
const newRow = (): Row => ({ id: nextRow++, name: '', email: '' });

export default function CreateEvent() {
  const { state } = useHost();
  const host = state.status === 'in' ? state.host : undefined;
  const navigate = useNavigate();
  const toast = useToast();
  const formRef = useRef<HTMLFormElement>(null);
  const peopleId = useId();

  const [draft, setDraft] = useState<EventDraft>(emptyDraft);
  const [includeMe, setIncludeMe] = useState(true);
  const [rows, setRows] = useState<Row[]>(() => [newRow(), newRow(), newRow()]);
  const [errors, setErrors] = useState<DraftErrors>({});
  const [rowErrors, setRowErrors] = useState<RowErrors>({});
  const [formError, setFormError] = useState('');
  const [progress, setProgress] = useState<{ mode: 'links' | 'draft'; label: string } | null>(null);

  const filled = rows.filter((r) => r.name.trim() || r.email.trim());
  const total = filled.length + (includeMe && host ? 1 : 0);
  const countLabel = peopleLabel(total);
  const busy = progress !== null;

  const patch = (p: Partial<EventDraft>) => {
    setDraft((d) => ({ ...d, ...p }));
    setErrors((e) => {
      const next = { ...e };
      for (const k of Object.keys(p)) delete next[k as keyof DraftErrors];
      if ('time' in p || 'date' in p) delete next.date;
      return next;
    });
  };
  const editRow = (id: number, p: Partial<Row>) => {
    setRows((rs) => rs.map((r) => (r.id === id ? { ...r, ...p } : r)));
    setRowErrors((e) => ({ ...e, [id]: {} }));
  };

  /** Checks every row: both fields or neither, a real address, no repeats. */
  const checkRows = (): RowErrors => {
    const errs: RowErrors = {};
    const seen = new Set<string>(includeMe && host ? [host.email.toLowerCase()] : []);
    for (const r of filled) {
      const e: { name?: string; email?: string } = {};
      const email = r.email.trim().toLowerCase();
      if (!r.name.trim()) e.name = 'Add a name.';
      if (!email) e.email = 'Add an email.';
      else if (!EMAIL.test(email)) e.email = "That doesn't look like an email address.";
      else if (seen.has(email)) e.email = host && email === host.email.toLowerCase() ? "That's you. Tick “Include me” instead." : 'Already in the list.';
      seen.add(email);
      if (e.name || e.email) errs[r.id] = e;
    }
    return errs;
  };

  const submit = async (mode: 'links' | 'draft', e?: FormEvent) => {
    e?.preventDefault();
    if (busy) return;
    const ev = checkDraft(draft);
    const re = checkRows();
    setErrors(ev);
    setRowErrors(re);
    setFormError('');
    if (Object.keys(ev).length || Object.keys(re).length) {
      // Take the host to the first problem.
      requestAnimationFrame(() => formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus());
      return;
    }
    if (mode === 'links' && total === 0) {
      setFormError('Add at least one person to send links to, or save it as a draft.');
      return;
    }

    setProgress({ mode, label: 'Creating…' });
    let event: Event;
    try {
      event = (await api<{ event: Event }>('host', 'POST', '/v1/events', draftToInput(draft))).event;
    } catch (err) {
      setProgress(null);
      if (err instanceof ApiError && err.code === 'VALIDATION_ERROR') setFormError(errorText(err).title);
      else toast.show(err);
      return;
    }

    // From here the event exists, so carry on and report anything that failed.
    const toAdd = [
      ...(includeMe && host ? [{ name: host.name ?? firstName(host.email), email: host.email }] : []),
      ...filled.map((r) => ({ name: r.name.trim(), email: r.email.trim() })),
    ];
    const failed: Array<{ name: string; reason: string }> = [];
    for (let i = 0; i < toAdd.length; i++) {
      setProgress({ mode, label: `Adding people (${i + 1} of ${toAdd.length})…` });
      try {
        await api<{ participant: Participant }>('host', 'POST', `/v1/events/${event.eventId}/participants`, toAdd[i]);
      } catch (err) {
        failed.push({ name: toAdd[i].name, reason: errorText(err).title });
      }
    }
    const added = toAdd.length - failed.length;
    let invited = false;
    if (mode === 'links' && added > 0) {
      setProgress({ mode, label: 'Sending invites…' });
      try {
        await api('host', 'POST', `/v1/events/${event.eventId}/invites`, {});
        invited = true;
      } catch {
        // The dashboard offers "Send invites" for anyone not yet invited.
      }
    }
    const created: CreatedState = { created: { mode, invited, added, failed } };
    navigate(`/events/${event.eventId}`, { replace: true, state: created });
  };

  const when = whenLabel(draft);
  const summary = [draft.name.trim() || 'Your event', when?.main ?? eventDay(draft), draft.budget.trim() && `up to ${draft.budget.trim()}`]
    .filter(Boolean).join(' · ');

  return (
    <HostLayout right={<HostNav />}>
      <Doodle name="holly" size={34} rotate={8} at={{ left: 'calc(100% - 80px)', top: 28 }} />
      <Doodle name="snowflake" size={20} rotate={-10} at={{ left: 'calc(100% - 130px)', top: 70 }} />
      <BackLink to="/events">My events</BackLink>
      <PageHeading eyebrow="let's gather the flock">Create your event</PageHeading>

      <div className="flex flex-wrap items-start gap-7">
        <form ref={formRef} noValidate onSubmit={(e) => void submit('links', e)} aria-busy={busy}
          className="flex min-w-0 flex-[999_1_560px] flex-col gap-5">
          <EventFields value={draft} onChange={patch} errors={errors} />

          <section aria-labelledby={peopleId} className="flex flex-col gap-[18px] rounded-card border-2 border-card-border bg-surface p-6">
            <div className="flex flex-col gap-1">
              <StepHeading n={3} id={peopleId}>Your flock</StepHeading>
              <p className="m-0 text-[15px] text-muted">Add everyone by name and email. They each get their own link, no sign-up needed.</p>
            </div>
            {host && (
              <label className="flex min-h-11 cursor-pointer items-center gap-3 text-[16px] font-bold">
                <input type="checkbox" checked={includeMe} onChange={(e) => setIncludeMe(e.target.checked)} className="size-[22px] accent-primary" />
                Include me ({firstName(host.name ?? host.email)}) in the draw
              </label>
            )}
            <ol aria-label="People" className="m-0 flex list-none flex-col gap-2.5 p-0">
              {includeMe && host && (
                <li className="flex items-center gap-2.5 border-b border-dashed border-line pb-2.5">
                  <span aria-hidden="true" className="flex min-h-[50px] w-7 shrink-0 items-center font-head text-[16px] font-semibold text-muted">1</span>
                  <div className="flex min-w-0 flex-1 flex-wrap gap-x-2.5 gap-y-0.5">
                    <span className="flex-[1_1_160px] font-extrabold">{host.name ?? host.email} <span className="font-bold text-muted">(you)</span></span>
                    <span className="min-w-0 flex-[2_1_220px] truncate text-muted">{host.email}</span>
                  </div>
                  <span className="w-[50px] shrink-0" />
                </li>
              )}
              {rows.map((r, i) => (
                <PersonRow key={r.id} row={r} n={i + 1 + (includeMe && host ? 1 : 0)} errors={rowErrors[r.id] ?? {}}
                  onChange={(p) => editRow(r.id, p)}
                  onRemove={rows.length > 1 ? () => setRows((rs) => rs.filter((x) => x.id !== r.id)) : undefined} />
              ))}
            </ol>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <Button variant="secondary" size="sm" icon="plus" className="min-h-[50px] px-5"
                disabled={rows.length + (includeMe ? 1 : 0) >= MAX_PEOPLE}
                onClick={() => {
                  const r = newRow();
                  setRows((rs) => [...rs, r]);
                  requestAnimationFrame(() => document.getElementById(`person-${r.id}-name`)?.focus());
                }}>
                Add person
              </Button>
              <span className="text-[15px] font-bold text-muted" aria-live="polite">{countLabel}</span>
            </div>
          </section>

          {formError && <Notice tone="red">{formError}</Notice>}
          <div className="flex flex-wrap items-center gap-3">
            <Button type="submit" icon="link" busy={progress?.mode === 'links'} disabled={busy} className="min-h-[58px] px-7 text-[19px]">
              {progress?.mode === 'links' ? progress.label : 'Create event & get links'}
            </Button>
            <Button variant="secondary" size="sm" busy={progress?.mode === 'draft'} disabled={busy} className="min-h-[58px] px-6"
              onClick={() => void submit('draft')}>
              {progress?.mode === 'draft' ? progress.label : 'Save draft'}
            </Button>
            <span className="text-[14px] text-muted">You can add or remove people any time, even after the draw.</span>
          </div>
        </form>

        <aside aria-label="Summary" className="flex min-w-0 flex-[1_1_280px] flex-col gap-4">
          <div className="relative flex flex-col gap-2.5 overflow-hidden rounded-card border-2 border-night-border bg-night p-[22px] text-night-ink">
            <PigeonMailbox label="The pigeon waving from a mailbox, ready to send invites" className="self-center" />
            <span className="font-hand text-[26px] leading-none font-bold text-night-gold">invites go out to</span>
            <span className="font-head text-[34px] leading-none font-semibold">{countLabel}</span>
            <span className="text-[15px] leading-normal text-night-muted">{summary}</span>
          </div>
          <div className="flex flex-col gap-3 rounded-card border-2 border-card-border bg-surface p-[18px]">
            <h2 className="m-0 flex items-center gap-2 font-head text-[20px] font-semibold"><Icon name="eye" />What you'll see as host</h2>
            <ul className="m-0 flex flex-col gap-1.5 pl-5 text-[15px] leading-[1.45]">
              <li>Who opened their link</li>
              <li>Which santees have a video waiting</li>
              <li>A resend button for anyone's invite</li>
            </ul>
            <h3 className="mt-1 mb-0 flex items-center gap-2 text-[16px] font-extrabold"><Icon name="lock" size={18} />What you won't see</h3>
            <p className="m-0 text-[15px] leading-[1.45] text-muted">
              Who drew whom, until you reveal the pairs at the party. Until then each person sees only their own santee, you included.
            </p>
          </div>
        </aside>
      </div>
    </HostLayout>
  );
}

function PersonRow({ row, n, errors, onChange, onRemove }: {
  row: Row;
  n: number;
  errors: { name?: string; email?: string };
  onChange: (p: Partial<Row>) => void;
  onRemove?: () => void;
}) {
  const nameId = `person-${row.id}-name`;
  const emailId = `person-${row.id}-email`;
  const who = row.name.trim() || `person ${n}`;
  return (
    <li className="flex items-start gap-2.5 border-b border-dashed border-line pb-2.5">
      <span aria-hidden="true" className="mt-[22px] flex min-h-[50px] w-7 shrink-0 items-center font-head text-[16px] font-semibold text-muted">{n}</span>
      <div className="flex min-w-0 flex-1 flex-wrap gap-2.5">
      <div className="flex min-w-0 flex-[1_1_160px] flex-col gap-1">
        <label htmlFor={nameId} className="text-[13px] font-extrabold text-muted">Name</label>
        <input id={nameId} value={row.name} maxLength={100} autoComplete="off" onChange={(e) => onChange({ name: e.target.value })}
          aria-invalid={errors.name ? true : undefined} aria-describedby={errors.name ? `${nameId}-err` : undefined} className={inputClass} />
        {errors.name && <span id={`${nameId}-err`} className="text-[14px] font-extrabold text-primary-text">{errors.name}</span>}
      </div>
      <div className="flex min-w-0 flex-[2_1_220px] flex-col gap-1">
        <label htmlFor={emailId} className="text-[13px] font-extrabold text-muted">Email</label>
        <input id={emailId} type="email" inputMode="email" value={row.email} autoComplete="off" onChange={(e) => onChange({ email: e.target.value })}
          aria-invalid={errors.email ? true : undefined} aria-describedby={errors.email ? `${emailId}-err` : undefined} className={inputClass} />
        {errors.email && <span id={`${emailId}-err`} className="text-[14px] font-extrabold text-primary-text">{errors.email}</span>}
      </div>
      </div>
      <button type="button" onClick={onRemove} disabled={!onRemove} aria-label={`Remove ${who}`}
        className={cn('mt-[22px] flex size-[50px] shrink-0 items-center justify-center rounded-xl border-2 border-transparent text-primary-text', !onRemove && 'invisible')}>
        <Icon name="trash" />
      </button>
    </li>
  );
}
